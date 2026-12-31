// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/signin"
)

// recordLog keeps every line logged.
type recordLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *recordLog) add(line string) {
	l.mu.Lock()
	l.lines = append(l.lines, line)
	l.mu.Unlock()
}

func (l *recordLog) Infof(format string, args ...any) { l.add(fmt.Sprintf(format, args...)) }
func (l *recordLog) Warnf(format string, args ...any) { l.add("! " + fmt.Sprintf(format, args...)) }

var (
	testLobbyPort = 3724
	testProfile   = Profile{AccountID: 0x2A, GameAccountID: 0x2B, BattleTag: "Player#1234"}
	testNow       = time.UnixMilli(1700000000123)
)

func testConfig(store *signin.Store, log *recordLog) Config {
	return Config{
		LobbyPort: testLobbyPort,
		JoinHost:  func(Peer) string { return "127.0.0.1" },
		Store:     store,
		Identify:  func(Peer) (string, error) { return "player", nil },
		Profile:   func(string) (Profile, error) { return testProfile, nil },
		Log:       log,
		Now:       func() time.Time { return testNow },
		Uptime:    func() uint32 { return 4242 },
	}
}

// harness is a server on a loopback port of its own.
type harness struct {
	t      *testing.T
	addr   string
	store  *signin.Store
	log    *recordLog
	server *Server
	stop   func()
}

func start(t *testing.T, adjust func(*Config)) *harness {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, addr: l.Addr().String(), store: signin.New(signin.Config{}), log: &recordLog{}}
	cfg := testConfig(h.store, h.log)
	if adjust != nil {
		adjust(&cfg)
	}
	if cfg.Store != h.store {
		h.store = cfg.Store
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.server = s
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, l) }()
	var once sync.Once
	h.stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Serve: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Error("Serve did not return")
			}
		})
	}
	t.Cleanup(h.stop)
	return h
}

// client is the scripted client: a WebSocket of its own over a TCP connection.
type client struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func (h *harness) dialRaw() *client {
	h.t.Helper()
	conn, err := net.Dial("tcp", h.addr)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		h.t.Fatal(err)
	}
	return &client{t: h.t, conn: conn, r: bufio.NewReader(conn)}
}

const testKey = "dGhlIHNhbXBsZSBub25jZQ==" // RFC 6455's example key

func upgradeRequest(headers ...string) string {
	return "GET / HTTP/1.1\r\nHost: v1.rpc.battle.net\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + testKey + "\r\n" + strings.Join(append(headers, ""), "\r\n") + "\r\n"
}

func (c *client) handshake(request string) *http.Response {
	c.t.Helper()
	if _, err := io.WriteString(c.conn, request); err != nil {
		c.t.Fatal(err)
	}
	response, err := http.ReadResponse(c.r, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	return response
}

// send writes a masked frame.
func (c *client) send(first byte, payload []byte) {
	c.t.Helper()
	frame := []byte{first}
	switch n := len(payload); {
	case n < 126:
		frame = append(frame, 0x80|byte(n))
	case n <= 0xFFFF:
		frame = binary.BigEndian.AppendUint16(append(frame, 0x80|126), uint16(n))
	default:
		frame = binary.BigEndian.AppendUint64(append(frame, 0x80|127), uint64(n))
	}
	key := []byte{1, 2, 3, 4}
	frame = append(frame, key...)
	for i, b := range payload {
		frame = append(frame, b^key[i%4])
	}
	if _, err := c.conn.Write(frame); err != nil {
		c.t.Fatal(err)
	}
}

// read returns the next frame the server wrote.
func (c *client) read() (opcode byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(c.r, head[:]); err != nil {
		return 0, nil, err
	}
	if head[1]&0x80 != 0 {
		return 0, nil, errors.New("a server frame is masked")
	}
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var n [2]byte
		if _, err := io.ReadFull(c.r, n[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(n[:]))
	case 127:
		var n [8]byte
		if _, err := io.ReadFull(c.r, n[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(n[:])
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(c.r, payload); err != nil {
		return 0, nil, err
	}
	return head[0] & 0x0F, payload, nil
}

// next returns the next RPC frame, decoded.
func (c *client) next() (protocol.Header, []byte) {
	c.t.Helper()
	opcode, payload, err := c.read()
	if err != nil || opcode != opBinary {
		c.t.Fatalf("read opcode %d %x: %v, want a binary frame", opcode, payload, err)
	}
	h, body, err := protocol.DecodeFrame(payload)
	if err != nil {
		c.t.Fatal(err)
	}
	return h, body
}

// response reads the answer to a request: service id 254 and the request's token.
func (c *client) response(token uint32) []byte {
	c.t.Helper()
	h, body := c.next()
	if h.ServiceID != protocol.ResponseServiceID || h.Token != token || h.MethodID != 0 {
		c.t.Fatalf("header %+v, want a response to token %d", h, token)
	}
	return body
}
