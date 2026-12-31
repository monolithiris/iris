// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

// A small XML element tree for XMPP stanzas: enough to read what the 1.74 client's voice library (vivoxsdk 5.18,
// libstrophe inside) sends, log it, and write answers. encoding/xml resolves namespaces, so an element
// carries its namespace URL in Space; String writes xmlns only where it differs from the parent's.
//
// What one stanza may cost is bounded twice: stanzaReader caps the bytes the decoder reads for it, and
// readStanza caps the tree those bytes build (64 KiB of "<a/>" grew to 1.7 MB of elements, measured 2026-11-07, so
// 64 connections could take 100 MB on bytes alone).

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
)

// stanzaReader is what the XML decoder reads from: it counts the bytes taken since reset and fails past max.
// The decoder reads byte by byte through ReadByte when its reader has one (encoding/xml does not buffer on top
// of an io.ByteReader), so the count is exact and nothing past max is ever read for one stanza.
type stanzaReader struct {
	r   *bufio.Reader
	n   int
	max int
}

// errStanzaTooBig ends a connection whose stanza passes the cap.
type errStanzaTooBig struct{ max int }

func (e errStanzaTooBig) Error() string { return fmt.Sprintf("stanza over %d bytes", e.max) }

// reset starts the count for the next top-level element, allowing max bytes.
func (s *stanzaReader) reset(max int) { s.n, s.max = 0, max }

func (s *stanzaReader) ReadByte() (byte, error) {
	if s.n >= s.max {
		return 0, errStanzaTooBig{s.max}
	}
	s.n++
	return s.r.ReadByte()
}

func (s *stanzaReader) Read(p []byte) (int, error) {
	if s.n >= s.max {
		return 0, errStanzaTooBig{s.max}
	}
	if len(p) > s.max-s.n {
		p = p[:s.max-s.n]
	}
	n, err := s.r.Read(p)
	s.n += n
	return n, err
}

// The tree one stanza may build: far above any stanza the library sends (a presence with its Vivox payload, an
// invite with its SDP: under 20 elements, 3 levels).
const (
	maxStanzaElems = 256
	maxStanzaAttrs = 256
	maxStanzaDepth = 16
)

var errStanzaShape = errors.New("stanza has too many elements, attributes or levels")

// budget counts what one stanza has built so far.
type budget struct{ elems, attrs int }

type elem struct {
	Space string
	Local string
	Attr  []xml.Attr // without xmlns declarations
	Kids  []*elem
	Text  string
}

// readStanza reads the rest of a stanza from a client whose start the decoder just returned, within maxStanzaElems,
// maxStanzaAttrs and maxStanzaDepth.
func readStanza(dec *xml.Decoder, start xml.StartElement) (*elem, error) {
	return readTree(dec, start, &budget{}, 1)
}

func readTree(dec *xml.Decoder, start xml.StartElement, b *budget, depth int) (*elem, error) {
	if b != nil {
		b.elems++
		b.attrs += len(start.Attr)
		if b.elems > maxStanzaElems || b.attrs > maxStanzaAttrs || depth > maxStanzaDepth {
			return nil, errStanzaShape
		}
	}
	e := &elem{Space: start.Name.Space, Local: start.Name.Local}
	for _, a := range start.Attr {
		if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
			continue
		}
		e.Attr = append(e.Attr, a)
	}
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			kid, err := readTree(dec, t, b, depth+1)
			if err != nil {
				return nil, err
			}
			e.Kids = append(e.Kids, kid)
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			e.Text = text.String()
			return e, nil
		}
	}
}

// attr is the value of an attribute by local name ("" when absent).
func (e *elem) attr(name string) string {
	if e == nil {
		return ""
	}
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// child is the first child with this local name (any namespace), nil when absent.
func (e *elem) child(local string) *elem {
	if e == nil {
		return nil
	}
	for _, k := range e.Kids {
		if k.Local == local {
			return k
		}
	}
	return nil
}

// childNS is the first child with this local name and namespace.
func (e *elem) childNS(local, space string) *elem {
	if e == nil {
		return nil
	}
	for _, k := range e.Kids {
		if k.Local == local && k.Space == space {
			return k
		}
	}
	return nil
}

func (e *elem) String() string {
	var b strings.Builder
	e.write(&b, "jabber:client")
	return b.String()
}

func (e *elem) write(b *strings.Builder, parentSpace string) {
	b.WriteString("<" + e.Local)
	if e.Space != "" && e.Space != parentSpace {
		b.WriteString(" xmlns='" + esc(e.Space) + "'")
	}
	for _, a := range e.Attr {
		name := a.Name.Local
		if a.Name.Space == "http://www.w3.org/XML/1998/namespace" {
			name = "xml:" + name
		}
		b.WriteString(" " + name + "='" + esc(a.Value) + "'")
	}
	if len(e.Kids) == 0 && e.Text == "" {
		b.WriteString("/>")
		return
	}
	b.WriteString(">")
	b.WriteString(esc(e.Text))
	space := e.Space
	if space == "" {
		space = parentSpace
	}
	for _, k := range e.Kids {
		k.write(b, space)
	}
	b.WriteString("</" + e.Local + ">")
}

// esc escapes text and attribute values (both quote kinds, so either quoting works).
func esc(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return strings.ReplaceAll(b.String(), "'", "&#39;")
}
