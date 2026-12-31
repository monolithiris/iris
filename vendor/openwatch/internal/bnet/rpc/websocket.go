// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

// The WebSocket server side: the opening handshake and the frames of RFC 6455 that a client of the RPC uses.
//
// The handshake is an HTTP/1.1 GET of a path, with a Host, no body, and the headers Upgrade: websocket,
// Connection: Upgrade, Sec-WebSocket-Version: 13 and one Sec-WebSocket-Key; it is answered with 101 and the
// accepted key (the key and a fixed GUID, hashed with SHA-1 and written in base64). A client that offers the
// RPC subprotocol gets it back; one that offers none of ours is served without one, and no extension is taken.
// An Origin header, when there is one, must name the same host as the Host header, as a browser's request
// from another site does not.
//
// A frame is a first byte (FIN, three reserved bits that must be 0, a 4-bit opcode), a second byte (a mask bit
// and a 7-bit length, 126 for a 16-bit length next and 127 for a 64-bit one), the 4-byte masking key, and the
// payload. A client masks every frame and a server none. The opcodes are 0 continuation, 1 text, 2 binary,
// 8 close, 9 ping and 10 pong; a control frame is not fragmented and carries at most 125 bytes.

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// Subprotocol is the WebSocket subprotocol of BGS RPC.
	Subprotocol       = "v1.rpc.battle.net"
	handshakeGUID     = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxHeaderBytes    = 16 << 10
	maxControlSize    = 125
	maxWSFragments    = 64
	maxWSControlBurst = 64
)

const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xA
)

// Close codes.
const (
	closeNormal   = 1000
	closeProtocol = 1002
	closeBadData  = 1007
	closePolicy   = 1008
	closeTooBig   = 1009
)

// errClosed ends a connection whose peer closed in order, or answered the server's close.
var errClosed = errors.New("rpc: the connection closed")

// acceptKey returns the Sec-WebSocket-Accept value for a client's key.
func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + handshakeGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// tokens returns the comma separated items of a header's values.
func tokens(values []string) []string {
	var out []string
	for _, value := range values {
		for _, item := range strings.Split(value, ",") {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	}
	return out
}

func hasToken(values []string, token string) bool {
	for _, item := range tokens(values) {
		if strings.EqualFold(item, token) {
			return true
		}
	}
	return false
}

// handshakeError says why a request is not a WebSocket opening handshake the server takes.
func handshakeError(r *http.Request) (status int, text string) {
	switch {
	case r.Method != http.MethodGet:
		return http.StatusMethodNotAllowed, "method not allowed"
	case !r.ProtoAtLeast(1, 1):
		return http.StatusUpgradeRequired, "HTTP/1.1 is required"
	case !hasToken(r.Header.Values("Connection"), "upgrade"):
		return http.StatusBadRequest, "missing or wrong Connection header"
	case !hasToken(r.Header.Values("Upgrade"), "websocket"):
		return http.StatusBadRequest, "missing or wrong Upgrade header"
	case r.Header.Get("Sec-WebSocket-Version") != "13":
		return http.StatusUpgradeRequired, "wrong version"
	case r.ContentLength != 0 || len(r.TransferEncoding) > 0:
		return http.StatusBadRequest, "a handshake has no body"
	case r.Host == "" || r.URL.Host != "" || !validHost(r.Host):
		return http.StatusBadRequest, "missing or malformed Host header, or a target with a host"
	}
	keys := r.Header.Values("Sec-WebSocket-Key")
	if len(keys) != 1 {
		return http.StatusBadRequest, "missing or repeated Sec-WebSocket-Key header"
	}
	if key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(keys[0])); err != nil || len(key) != 16 {
		return http.StatusBadRequest, "invalid Sec-WebSocket-Key header"
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return http.StatusForbidden, "the origin is not this server"
		}
	}
	return 0, ""
}

// validHost reports whether a Host header holds only the bytes an HTTP server takes in one.
func validHost(host string) bool {
	for i := 0; i < len(host); i++ {
		b := host[i]
		if !('0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || strings.IndexByte("!$%&'()*+,-.:;=[]_~", b) >= 0) {
			return false
		}
	}
	return true
}

// selectSubprotocol returns the client's spelling of the RPC subprotocol, or "" when it offers none.
func selectSubprotocol(r *http.Request) string {
	for _, item := range tokens(r.Header.Values("Sec-WebSocket-Protocol")) {
		if strings.EqualFold(item, Subprotocol) {
			return item
		}
	}
	return ""
}

// limitedReader reads at most n bytes, then fails: the handshake request's size limit.
type limitedReader struct {
	r io.Reader
	n int64
}

// The handshake's failures. None quotes the request: what a client sends is never logged.
var (
	errHeaderTooLarge = errors.New("rpc: the handshake request is too large")
	errHandshakeEOF   = errors.New("rpc: the connection closed during its handshake")
	errHandshakeSlow  = errors.New("rpc: the handshake took too long")
	errHandshakeBad   = errors.New("rpc: a malformed handshake request")
)

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errHeaderTooLarge
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	return n, err
}

// upgrade reads the opening handshake from conn before the deadline and answers it. A request the server does
// not take is answered with an error status and returned as an error.
func upgrade(conn net.Conn, deadline time.Time) (*http.Request, *bufio.Reader, error) {
	limit := &limitedReader{r: conn, n: maxHeaderBytes}
	br := bufio.NewReader(limit)
	if err := conn.SetReadDeadline(deadline); err != nil {
		return nil, nil, err
	}
	r, err := http.ReadRequest(br)
	if err != nil {
		var timeout net.Error
		switch {
		case errors.Is(err, errHeaderTooLarge):
			writeRefusal(conn, deadline, http.StatusRequestHeaderFieldsTooLarge, "request too large", false)
			return nil, nil, errHeaderTooLarge
		case errors.As(err, &timeout) && timeout.Timeout():
			return nil, nil, errHandshakeSlow
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
			return nil, nil, errHandshakeEOF
		}
		writeRefusal(conn, deadline, http.StatusBadRequest, "malformed request", false)
		return nil, nil, errHandshakeBad
	}
	if status, text := handshakeError(r); status != 0 {
		writeRefusal(conn, deadline, status, text, status == http.StatusUpgradeRequired)
		return nil, nil, fmt.Errorf("rpc: handshake refused: %s", text)
	}
	limit.n = 1<<63 - 1
	response := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + acceptKey(strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))) + "\r\n"
	if sub := selectSubprotocol(r); sub != "" {
		response += "Sec-WebSocket-Protocol: " + sub + "\r\n"
	}
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return nil, nil, err
	}
	if _, err := io.WriteString(conn, response+"\r\n"); err != nil {
		return nil, nil, err
	}
	return r, br, nil
}

func writeRefusal(conn net.Conn, deadline time.Time, status int, text string, version bool) {
	body := text + "\n"
	head := fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nConnection: close\r\nContent-Length: %d\r\n",
		status, http.StatusText(status), len(body))
	if version {
		head += "Sec-WebSocket-Version: 13\r\n"
	}
	_ = conn.SetWriteDeadline(deadline)
	_, _ = io.WriteString(conn, head+"\r\n"+body)
}

// webSocket is a connection after the handshake.
type webSocket struct {
	conn         net.Conn
	r            *bufio.Reader
	maxMessage   int
	writeTimeout time.Duration

	mu     sync.Mutex // one frame at a time; guards closed
	closed bool       // a close frame was sent: no frame follows it
}

var errSendClosed = errors.New("rpc: the connection is closing")

// writeFrame writes one unfragmented frame.
func (ws *webSocket) writeFrame(opcode byte, payload []byte) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.closed {
		return errSendClosed
	}
	return ws.write(opcode, payload)
}

func (ws *webSocket) write(opcode byte, payload []byte) error {
	header := []byte{0x80 | opcode}
	switch n := len(payload); {
	case n < 126:
		header = append(header, byte(n))
	case n <= 0xFFFF:
		header = binary.BigEndian.AppendUint16(append(header, 126), uint16(n))
	default:
		header = binary.BigEndian.AppendUint64(append(header, 127), uint64(n))
	}
	if err := ws.conn.SetWriteDeadline(time.Now().Add(ws.writeTimeout)); err != nil {
		return err
	}
	_, err := ws.conn.Write(append(header, payload...))
	return err
}

// sendClose sends a close frame with a code, once; it reports whether this call sent it.
func (ws *webSocket) sendClose(code int, reason string) bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.closed {
		return false
	}
	ws.closed = true
	payload := append(binary.BigEndian.AppendUint16(nil, uint16(code)), reason...)
	if len(payload) > maxControlSize {
		payload = payload[:maxControlSize]
	}
	_ = ws.write(opClose, payload) // the peer may be gone already
	return true
}

func (ws *webSocket) isClosed() bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.closed
}

// fail closes the connection with a code and returns the reason as an error.
func (ws *webSocket) fail(code int, format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	ws.sendClose(code, err.Error())
	return err
}

type frame struct {
	fin     bool
	opcode  byte
	payload []byte
}

// readFrame reads one frame whose payload may be at most limit bytes, and unmasks it.
func (ws *webSocket) readFrame(limit int) (frame, error) {
	var head [2]byte
	if _, err := io.ReadFull(ws.r, head[:]); err != nil {
		return frame{}, err
	}
	f := frame{fin: head[0]&0x80 != 0, opcode: head[0] & 0x0F}
	if head[0]&0x70 != 0 {
		return f, ws.fail(closeProtocol, "reserved bits are set")
	}
	if head[1]&0x80 == 0 {
		return f, ws.fail(closeProtocol, "a client frame is not masked")
	}
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var n [2]byte
		if _, err := io.ReadFull(ws.r, n[:]); err != nil {
			return f, err
		}
		length = uint64(binary.BigEndian.Uint16(n[:]))
	case 127:
		var n [8]byte
		if _, err := io.ReadFull(ws.r, n[:]); err != nil {
			return f, err
		}
		if length = binary.BigEndian.Uint64(n[:]); length>>63 != 0 {
			return f, ws.fail(closeProtocol, "a frame length has its top bit set")
		}
	}
	if f.opcode >= opClose && (length > maxControlSize || !f.fin) {
		return f, ws.fail(closeProtocol, "a control frame is too long or fragmented")
	}
	if length > uint64(limit) {
		return f, ws.fail(closeTooBig, "the message is over the size limit")
	}
	var key [4]byte
	if _, err := io.ReadFull(ws.r, key[:]); err != nil {
		return f, err
	}
	payload, err := readGrowing(ws.r, int(length))
	if err != nil {
		return f, err
	}
	f.payload = payload
	for i := range f.payload {
		f.payload[i] ^= key[i%4]
	}
	return f, nil
}

// readStep is how much of a payload is read at a time: the buffer grows as the bytes arrive, so a frame that only
// declares a length costs no more than this.
const readStep = 64 << 10

// readGrowing reads n bytes, growing its buffer by what has arrived rather than allocating n at once.
func readGrowing(r io.Reader, n int) ([]byte, error) {
	buf := make([]byte, 0, min(n, readStep))
	for len(buf) < n {
		step := min(n-len(buf), readStep)
		buf = slices.Grow(buf, step)
		got, err := io.ReadFull(r, buf[len(buf):len(buf)+step])
		buf = buf[:len(buf)+got]
		if err != nil {
			return buf, err
		}
	}
	return buf, nil
}

// readMessage returns the next text or binary message, answering pings on the way. It returns errClosed when
// the client closed in order, or answered the server's close.
func (ws *webSocket) readMessage() (text bool, payload []byte, err error) {
	var message []byte
	var messageText, inMessage bool
	fragments := 0
	controls := 0
	for {
		limit := maxControlSize
		if ws.maxMessage-len(message) > limit {
			limit = ws.maxMessage - len(message)
		}
		f, err := ws.readFrame(limit)
		if err != nil {
			return false, nil, err
		}
		if f.opcode < opClose && len(message)+len(f.payload) > ws.maxMessage {
			return false, nil, ws.fail(closeTooBig, "the message is over the size limit")
		}
		switch f.opcode {
		case opPing:
			controls++
			if controls > maxWSControlBurst {
				return false, nil, ws.fail(closePolicy, "too many consecutive control frames")
			}
			if err := ws.writeFrame(opPong, f.payload); err != nil && !errors.Is(err, errSendClosed) {
				return false, nil, err
			}
			continue
		case opPong:
			controls++
			if controls > maxWSControlBurst {
				return false, nil, ws.fail(closePolicy, "too many consecutive control frames")
			}
			continue
		case opClose:
			return false, nil, ws.answerClose(f.payload)
		case opText, opBinary:
			if inMessage {
				return false, nil, ws.fail(closeProtocol, "a new message starts inside another")
			}
			controls = 0
			fragments = 1
			messageText, inMessage = f.opcode == opText, true
		case opContinuation:
			if !inMessage {
				return false, nil, ws.fail(closeProtocol, "a continuation without a message")
			}
			controls = 0
			fragments++
			if fragments > maxWSFragments {
				return false, nil, ws.fail(closePolicy, "message has too many fragments")
			}
		default:
			return false, nil, ws.fail(closeProtocol, "unknown opcode %d", f.opcode)
		}
		message = append(message, f.payload...)
		if f.fin {
			if messageText && !utf8.Valid(message) {
				return false, nil, ws.fail(closeBadData, "a text message is not UTF-8")
			}
			return messageText, message, nil
		}
	}
}

// answerClose replies to a close frame, unless it answers the server's own, and returns errClosed, or the
// reason a close frame is wrong.
func (ws *webSocket) answerClose(payload []byte) error {
	code := closeNormal
	switch {
	case len(payload) == 1:
		return ws.fail(closeProtocol, "a close frame has one byte")
	case len(payload) >= 2:
		code = int(binary.BigEndian.Uint16(payload))
		if !validCloseCode(code) {
			return ws.fail(closeProtocol, "close code %d is not valid", code)
		}
		if !utf8.Valid(payload[2:]) {
			return ws.fail(closeBadData, "the close reason is not UTF-8")
		}
	}
	ws.sendClose(code, "")
	return errClosed
}

func validCloseCode(code int) bool {
	switch {
	case code >= 3000 && code < 5000:
		return true
	case code >= 1000 && code <= 1011:
		return code != 1004 && code != 1005 && code != 1006
	}
	return false
}
