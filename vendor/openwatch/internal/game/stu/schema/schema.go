// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package schema holds the STU type definitions of the 1.74 client: for each class its hash, parent, size and fields
// (hash, name, type, how it is read, offset), and the enums. It is the knowledge the format reader needs to turn the
// bytes of an STU asset into typed values; the format itself is package stu.
//
// The definitions come with the program (types_174.json.gz) because the install holds none that can be read. The executable has no
// class or field name in it: STUStatescriptComponent, STUEntityDefinition and m_graph are in it neither as ASCII nor as UTF-16. Nor
// does it hold the class hashes as data: of 5,255 only 12 occur as an aligned 32-bit word, and of 200 sampled ones 1 occurs at
// any place. The names are the community's: vm-casc-parser (LeSqueed) made the table from OWLib's type definitions, so nothing read
// from the executable can take its place. HYPOTHESIS: the client registers its types by code when it starts; a registry found as a
// table in the executable would refute that.
package schema

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"openwatch/internal/settle"
)

// Reader says how a field's value sits in the asset.
type Reader uint8

// The readers.
const (
	Default  Reader = iota // a primitive, a string, an enum, a struct, an asset reference, a hash map
	Embedded               // an index of another instance of the asset
	Inline                 // an instance written in place
)

// Field is one STU field of a class.
type Field struct {
	Hash   uint32 `json:"h"`
	Name   string `json:"n"`
	Type   string `json:"t"` // the type as written: "float", "STUConfigVar", "teStructuredDataAssetRef<STUAnimation>"
	Array  bool   `json:"a,omitempty"`
	Reader Reader `json:"r,omitempty"`
	Offset uint32 `json:"o,omitempty"`
	// Default is the value the field holds when the asset does not set it: a number, a hex string for a GUID or a
	// 64-bit integer, a list of numbers for a vector or a colour. Absent: the type's zero value.
	Default any `json:"d,omitempty"`
}

// Class is an STU class.
type Class struct {
	Hash   uint32  `json:"h"`
	Name   string  `json:"n"`
	Size   uint32  `json:"s"`
	Parent string  `json:"p,omitempty"`
	Fields []Field `json:"f,omitempty"` // declared by this class, in order

	all    []Field          // the parents' fields first, then this class's (Index fills it)
	byHash map[uint32]Field // all, by field hash
}

// Member is an enum member.
type Member struct {
	Name  string `json:"n"`
	Value int64  `json:"v"`
}

// Enum is an STU enum.
type Enum struct {
	Name    string   `json:"n"`
	Base    string   `json:"b"`
	Members []Member `json:"m,omitempty"`
}

// Registry is every class and enum of the client.
type Registry struct {
	Classes []*Class `json:"classes"`
	Enums   []*Enum  `json:"enums"`

	byHash map[uint32]*Class
	byName map[string]*Class
	enums  map[string]*Enum
	paths  map[uint32]map[uint32][]byte // PathDefault's table, by class hash then path hash
	held   map[uint32]map[uint32][]byte // PathHolds' table, the same way
}

// Index makes the lookups and each class's full list of fields. From then on the registry is only read, and any number of readers
// can share it.
func (r *Registry) Index() {
	r.byHash = make(map[uint32]*Class, len(r.Classes))
	r.byName = make(map[string]*Class, len(r.Classes))
	for _, c := range r.Classes {
		r.byHash[c.Hash] = c
		r.byName[c.Name] = c
	}
	r.enums = make(map[string]*Enum, len(r.Enums))
	for _, e := range r.Enums {
		r.enums[e.Name] = e
	}
	for _, c := range r.Classes {
		c.all = r.collect(c, 0)
		c.byHash = make(map[uint32]Field, len(c.all))
		for _, f := range c.all {
			c.byHash[f.Hash] = f
		}
	}
}

// collect is a class's fields, its parents' first; a parent chain deeper than 64 (a loop in the data) stops there.
func (r *Registry) collect(c *Class, depth int) []Field {
	var out []Field
	if p, ok := r.byName[c.Parent]; ok && p != c && depth < 64 {
		out = append(out, r.collect(p, depth+1)...)
	}
	out = append(out, c.Fields...)
	if out == nil {
		out = []Field{}
	}
	return out
}

// ByHash is the class with this STU hash.
func (r *Registry) ByHash(hash uint32) (*Class, bool) { c, ok := r.byHash[hash]; return c, ok }

// ByName is the class with this name.
func (r *Registry) ByName(name string) (*Class, bool) { c, ok := r.byName[name]; return c, ok }

// Enum is the enum with this type name.
func (r *Registry) Enum(name string) (*Enum, bool) { e, ok := r.enums[name]; return e, ok }

// Fields are all the fields of a class: those of its parents first (the base class's first), then its own.
func (r *Registry) Fields(c *Class) []Field {
	if c.all == nil { // a class that is not in this registry's Classes
		return r.collect(c, 0)
	}
	return c.all
}

// Field is the field of a class (its own or a parent's) with this hash.
func (r *Registry) Field(c *Class, hash uint32) (Field, bool) {
	if c.byHash == nil {
		for _, f := range r.Fields(c) {
			if f.Hash == hash {
				return f, true
			}
		}
		return Field{}, false
	}
	f, ok := c.byHash[hash]
	return f, ok
}

// IsA reports whether the class is the named class or derives from it.
func (r *Registry) IsA(c *Class, name string) bool {
	for depth := 0; c != nil && depth < 64; depth++ {
		if c.Name == name {
			return true
		}
		c = r.byName[c.Parent]
	}
	return false
}

// Encode is the compact form a registry is shipped in: JSON, gzipped.
func (r *Registry) Encode() ([]byte, error) {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err := json.NewEncoder(zw).Encode(r); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode reads what Encode wrote.
func Decode(raw []byte) (*Registry, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	body, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	var r Registry
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	r.Index()
	return &r, nil
}

//go:embed types_174.json.gz
var embedded []byte

var (
	once    sync.Once
	builtin *Registry
	loadErr error
)

// pathDefaults is the client's defaults for fields of nested instances (pathdefaults_174.json.gz): {class hash: {path
// hash: the bytes the class's default function writes}}, all hex. Each class record of the client carries a default function
// (record+0x70; STUConfigVarFloat's record 0x30021a0, STUStatescriptStateGamePadVibration's 0x316b380). When the loader
// (0x1be5e30) finds a field the asset does not hold, 0x1be59c0 -> 0x1beaf00 asks, from the outermost instance of the
// field's owner chain inwards, each owner's default function for PathHash(the field hashes below that owner); the first
// that answers writes the value, else the field's type zero-fills it (float: 0x1bde950, a memset). Direct field defaults
// are the schema's Field.Default (all 1,018 float ones agree with the client's); this table holds the nested ones, 1,043
// entries in 226 classes, read from the client dump by running each default function (Unicorn) on every 32-bit immediate in
// its body and its ancestors' bodies (tools/stu_pathdefaults.py). 328 of them are asset references, 16 bytes with the GUID
// at +8 and nothing written at +0 (STUConfigVarGetHeroIcon's portrait id 0x40C9, 294 identifiers among them). Left out: 7
// paths whose function answers without writing at the field (strings), which keep the type's zero.
//
//go:embed pathdefaults_174.json.gz
var embeddedPaths []byte

// pathClasses is {class hash: {path hash: the class the default function of that class wants held there}}.
//
//go:embed pathclasses_174.json.gz
var embeddedPathClasses []byte

// PathHash is the hash the client's loader (0x1beaf00) asks an owner's default function for: the field hashes from the
// owner's field down to the absent field, the i-th shifted left by i, XORed.
func PathHash(fields []uint32) uint32 {
	var h uint32
	for i, f := range fields {
		h ^= f << uint(i)
	}
	return h
}

// PathDefault is the bytes the client's default function of class c writes for the nested field at path hash h (PathHash),
// nil when it has none. The caller reads as many bytes as the field's type holds.
func (r *Registry) PathDefault(c *Class, h uint32) []byte {
	if c == nil || r.paths == nil {
		return nil
	}
	return r.paths[c.Hash][h]
}

// PathHolds reports whether the path defaults of class c hold below an instance of class held at path hash h. CODE: before it asks
// an owner's default function the loader (0x1beaf00, at 0x1beaffa) asks the owner's check (record+0x78) at each step of the path,
// and leaves the owner out when one says no. The volley's (0x1633460) wants an STUConfigVarFloat as m_projectileRange, so an
// STUConfigVarInt there with no m_value is 0.
func (r *Registry) PathHolds(c *Class, h uint32, held *Class) bool {
	if c == nil || held == nil {
		return false
	}
	want := r.held[c.Hash][h]
	return want == nil || binary.BigEndian.Uint32(want) == held.Hash
}

func decodePaths(raw []byte) (map[uint32]map[uint32][]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var table map[string]map[string]string
	if err := json.NewDecoder(zr).Decode(&table); err != nil {
		return nil, err
	}
	out := make(map[uint32]map[uint32][]byte, len(table))
	for ch, entries := range table {
		var c uint32
		if _, err := fmt.Sscanf(ch, "%x", &c); err != nil {
			return nil, err
		}
		m := make(map[uint32][]byte, len(entries))
		for ph, val := range entries {
			var h uint32
			if _, err := fmt.Sscanf(ph, "%x", &h); err != nil {
				return nil, err
			}
			b, err := hex.DecodeString(val)
			if err != nil {
				return nil, err
			}
			m[h] = b
		}
		out[c] = m
	}
	return out, nil
}

// Builtin is the shipped registry of the 1.74 client.
func Builtin() (*Registry, error) {
	once.Do(func() {
		builtin, loadErr = Decode(embedded)
		if loadErr == nil {
			builtin.paths, loadErr = decodePaths(embeddedPaths)
		}
		if loadErr == nil {
			builtin.held, loadErr = decodePaths(embeddedPathClasses)
			builtin = settle.Data(builtin)
		}
	})
	return builtin, loadErr
}
