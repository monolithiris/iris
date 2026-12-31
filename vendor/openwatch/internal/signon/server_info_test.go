// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"openwatch/internal/srp"
)

func TestDiscoverServerInfoReportsMetadataAndLegacyFallback(t *testing.T) {
	t.Parallel()
	server, err := NewServer(Config{
		Records:        &testSignUps{},
		Welcome:        func(string, string) Welcome { return Welcome{} },
		Channel:        func(string, *Channel) {},
		LobbyPort:      14605,
		ServerVersion:  "v1.2.3",
		ServerCommit:   "abc123def456",
		ServerProtocol: CurrentServerProtocol,
	})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, listener) }()
	defer func() { cancel(); <-done }()

	lobby, info, err := DiscoverServerInfo(ctx, listener.Addr().String())
	if err != nil {
		t.Fatalf("DiscoverServerInfo failed: %v", err)
	}
	if lobby != "127.0.0.1:14605" || info.Version != "v1.2.3" || info.Commit != "abc123def456" || info.Protocol != CurrentServerProtocol {
		t.Fatalf("unexpected server info: lobby=%q info=%+v", lobby, info)
	}
	// Existing kindLobbyPort discovery must continue working for older launchers.
	legacyLobby, err := DiscoverLobby(ctx, listener.Addr().String())
	if err != nil || legacyLobby != "127.0.0.1:14605" {
		t.Fatalf("DiscoverLobby broke: %q, %v", legacyLobby, err)
	}
}

func TestDiscoverServerInfoSanitizesAndRejectsOversized(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var req [len(magic) + 1]byte
		_, _ = readFull(conn, len(req))
		payload, _ := json.Marshal(ServerInfo{
			LobbyPort: 13724,
			Version:   "v1.0.0\x00\n" + strings.Repeat("x", 80),
			Commit:    "bad\r\ncommit",
			Protocol:  -5,
		})
		reply := append([]byte(magic), kindServerInfo)
		reply = appendU16(reply, uint16(len(payload)))
		reply = append(reply, payload...)
		_, _ = conn.Write(reply)
	}()
	lobby, info, err := DiscoverServerInfo(context.Background(), ln.Addr().String())
	if err != nil {
		t.Fatalf("DiscoverServerInfo failed: %v", err)
	}
	if lobby != "127.0.0.1:13724" || strings.ContainsAny(info.Version, "\x00\n") || len([]rune(info.Version)) > maxInfoFieldRunes {
		t.Fatalf("version not sanitized/clamped: lobby=%q info=%+v", lobby, info)
	}
	if strings.ContainsAny(info.Commit, "\r\n") || info.Protocol != 0 {
		t.Fatalf("commit/protocol not sanitized: %+v", info)
	}

	// Oversized reply (> maxServerInfoJSON) must be rejected.
	ln2, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	go func() {
		conn, err := ln2.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = readFull(conn, len(magic)+1)
		reply := append([]byte(magic), kindServerInfo)
		reply = appendU16(reply, maxServerInfoJSON+1)
		_, _ = conn.Write(reply)
	}()
	if _, _, err := DiscoverServerInfo(context.Background(), ln2.Addr().String()); err == nil {
		t.Fatal("oversized server info reply was accepted")
	}
}

type singleAccountRecord struct {
	account string
	v       srp.Verifier
}

func (r singleAccountRecord) FirstReply(name string) (srp.Verifier, error) {
	return r.v, nil
}

func TestSignInWelcomeIncludesMACProtectedServerVersion(t *testing.T) {
	t.Parallel()
	const user = "VersionTester"
	pass := []byte("test-pass-123")
	v, err := srp.NewVerifier(rand.Reader, user, pass, srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(Config{
		Records:        singleAccountRecord{account: user, v: v},
		Welcome:        func(string, string) Welcome { return Welcome{Lobby: "127.0.0.1:13724", Game: "127.0.0.1:13730"} },
		Channel:        func(string, *Channel) {},
		ServerVersion:  "v1.0.1",
		ServerCommit:   "deadbeef1234",
		ServerProtocol: CurrentServerProtocol,
	})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, ln) }()
	defer func() { cancel(); <-done }()

	sess, err := SignIn(ctx, ln.Addr().String(), user, pass, WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatalf("SignIn failed: %v", err)
	}
	if sess.Welcome.ServerVersion != "v1.0.1" || sess.Welcome.ServerCommit != "deadbeef1234" || sess.Welcome.ServerProtocol != CurrentServerProtocol {
		t.Fatalf("welcome missing server version metadata: %+v", sess.Welcome)
	}
}
