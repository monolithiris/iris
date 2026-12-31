// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"openwatch/internal/jamcipher"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
)

func testGatingSchemas(t *testing.T) *jamcodec.Schemas {
	t.Helper()
	// OutConnect (21800 LoginMessage), ChatOut (20400 ordinary), GameRequest (24012 bulk, 24013 workshop).
	raw := fmt.Sprintf(`{
		"%08X": {
			"21800": [{"type": 12, "off": 120, "size": 1, "count": 1, "array": false}]
		},
		"%08X": {
			"20400": [{"type": 12, "off": 120, "size": 1, "count": 1, "array": false}]
		},
		"%08X": {
			"24000": [{"type": 12, "off": 120, "size": 1, "count": 1, "array": false}],
			"24012": [{"type": 12, "off": 120, "size": 1, "count": 1, "array": false}],
			"24013": [{"type": 12, "off": 120, "size": 1, "count": 1, "array": false}]
		}
	}`, jamgroups.OutConnect, jamgroups.ChatOut, jamgroups.GameRequest)
	s, err := jamcodec.Load([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPreLoginRejectsNonLoginBeforeDecode(t *testing.T) {
	schemas := testGatingSchemas(t)
	log := &recLog{}
	srv := New(Settings{}, Deps{Schemas: schemas, Log: log})
	chatCalled := false
	srv.Router.Add(jamgroups.ChatOut, 20400, func(*Session, jamcodec.Message) { chatCalled = true })

	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	s := NewSession(srv, a, &jamhandshake.Channel{}, 1)
	s.Announce([]uint32{jamgroups.OutConnect, jamgroups.ChatOut, jamgroups.GameRequest})

	// Deliberately undecodable / bomb body on ChatOut (wire 2, offset 0 -> 20400) before login.
	// Because pre-login gating runs BEFORE Schemas.Decode, the log must show "rejected before login"
	// and never "undecodable".
	s.dispatch(2, 0, []byte{0xFF, 0xFF, 0xFF})
	if chatCalled {
		t.Fatal("chat handler ran before login")
	}
	joined := strings.Join(log.lines, "\n")
	if !strings.Contains(joined, "rejected before login") {
		t.Fatalf("expected pre-login rejection log, got: %s", joined)
	}
	if strings.Contains(joined, "undecodable") {
		t.Fatalf("Schemas.Decode ran before pre-login check: %s", joined)
	}
}

func TestPreLoginFrameCapEnforcedOnWire(t *testing.T) {
	schemas := testGatingSchemas(t)
	srv := New(Settings{LoginTimeout: 2 * time.Second}, Deps{Schemas: schemas, Log: &recLog{}})

	key := make([]byte, 32)
	tx, err := jamcipher.New(key)
	if err != nil {
		t.Fatal(err)
	}
	rx, err := jamcipher.New(key)
	if err != nil {
		t.Fatal(err)
	}
	clientTx, err := jamcipher.New(key)
	if err != nil {
		t.Fatal(err)
	}

	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	s := NewSession(srv, a, &jamhandshake.Channel{Tx: tx, Rx: rx}, 2)

	errCh := make(chan error, 1)
	go func() { errCh <- s.receiveLoop() }()

	// Send an oversized frame (> DefaultPreLoginMaxFrame) before login; receiveLoop must fail with ErrFrameTooLong.
	oversized := make([]byte, DefaultPreLoginMaxFrame+1)
	oversized[0] = 1
	oversized[1] = 0
	frame, err := jamframe.Encode(clientTx, oversized)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = b.Write(frame)
		b.Close()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, jamframe.ErrFrameTooLong) {
			t.Fatalf("receiveLoop returned %v, want ErrFrameTooLong", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("receiveLoop timed out on oversized pre-login frame")
	}
}

func TestOrdinaryMessagesUseSmallerFrameCapWhileWorkshopAllowsLarge(t *testing.T) {
	schemas := testGatingSchemas(t)
	log := &recLog{}
	srv := New(Settings{}, Deps{Schemas: schemas, Log: log})

	chatCalled, bulkCalled, workshopCalled := false, false, false
	srv.Router.Add(jamgroups.ChatOut, 20400, func(*Session, jamcodec.Message) { chatCalled = true })
	srv.Router.AddBulk(jamgroups.GameRequest, 24012, func(*Session, jamcodec.Message) { bulkCalled = true })
	srv.Router.AddFanOut(jamgroups.GameRequest, 24013, func(*Session, jamcodec.Message) { workshopCalled = true })

	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	s := NewSession(srv, a, &jamhandshake.Channel{}, 3)
	s.Announce([]uint32{jamgroups.OutConnect, jamgroups.ChatOut, jamgroups.GameRequest})
	s.SetLoggedIn(true)

	// Valid string payload larger than DefaultOrdinaryMaxFrame (64 KiB) but under DefaultMaxFrame (1 MiB).
	largeBody := append(bytes.Repeat([]byte("A"), DefaultOrdinaryMaxFrame+128), 0)

	// 1. Ordinary message (ChatOut/20400) must be dropped before decode.
	s.dispatch(2, 0, largeBody)
	if chatCalled {
		t.Fatal("ordinary message above DefaultOrdinaryMaxFrame was handled")
	}
	if !strings.Contains(strings.Join(log.lines, "\n"), "exceeds ordinary frame limit") {
		t.Fatalf("expected ordinary frame limit warning, got: %v", log.lines)
	}

	// 2. Bulk Workshop message (GameRequest/24012) must succeed.
	s.dispatch(3, 12, largeBody)
	if !bulkCalled {
		t.Fatal("bulk Workshop message above DefaultOrdinaryMaxFrame was rejected")
	}

	// 3. Workshop upload message (GameRequest/24013) must succeed.
	s.dispatch(3, 13, largeBody)
	if !workshopCalled {
		t.Fatal("Workshop upload message above DefaultOrdinaryMaxFrame was rejected")
	}
}
