// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"encoding/binary"
	"net/http"
	"testing"

	"openwatch/internal/bnet/protocol"
)

func TestTheHandshake(t *testing.T) {
	h := start(t, nil)
	c := h.dialRaw()
	response := c.handshake(upgradeRequest("Sec-WebSocket-Protocol: other, " + Subprotocol))
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", response.StatusCode)
	}
	// RFC 6455's own example.
	if got := response.Header.Get("Sec-WebSocket-Accept"); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("accept %q", got)
	}
	if got := response.Header.Get("Sec-WebSocket-Protocol"); got != Subprotocol {
		t.Errorf("subprotocol %q", got)
	}
	if got := response.Header.Get("Sec-WebSocket-Extensions"); got != "" {
		t.Errorf("an extension was taken: %q", got)
	}

	c.send(0x89, []byte("hi")) // a ping
	if opcode, payload, err := c.read(); err != nil || opcode != opPong || string(payload) != "hi" {
		t.Errorf("got opcode %d %q %v, want a pong", opcode, payload, err)
	}
	c.send(0x81, []byte("text")) // a text message is ignored
	c.send(0x8A, nil)            // and so is a pong

	// A message in two frames, with a ping between them.
	frame := protocol.RequestFrame(protocol.ConnectionService, protocol.KeepAlive, 9, nil)
	c.send(0x02, frame[:3])
	c.send(0x89, nil)
	c.send(0x80, frame[3:])
	if opcode, _, err := c.read(); err != nil || opcode != opPong {
		t.Fatalf("got opcode %d %v, want the pong first", opcode, err)
	}
	c.response(9)

	c.send(0x88, binary.BigEndian.AppendUint16(nil, 1000))
	if opcode, payload, err := c.read(); err != nil || opcode != opClose || binary16(payload) != 1000 {
		t.Fatalf("got opcode %d %x %v, want the close answered", opcode, payload, err)
	}
	if _, _, err := c.read(); err == nil {
		t.Fatal("the connection goes on after the close")
	}
}
