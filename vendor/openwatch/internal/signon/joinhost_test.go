// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/srp"
)

func TestSignInWelcomeUsesTheDialedJoinHost(t *testing.T) {
	u := &testSignUps{made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "player", []byte("password"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["player"] = v
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	srv, err := NewServer(Config{
		Records: u,
		Welcome: func(_ string, joinHost string) Welcome {
			return Welcome{Lobby: joinHost + ":13724", Game: joinHost + ":13730", Replay: "http://" + joinHost + ":13728/"}
		},
		Channel:        func(string, *Channel) {},
		FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, l) }()

	addr := l.Addr().String()
	sess, err := SignIn(ctx, addr, "player", []byte("password"), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Welcome.Lobby != host+":13724" || sess.Welcome.Game != host+":13730" || sess.Welcome.Replay != "http://"+host+":13728/" {
		t.Fatalf("welcome %+v", sess.Welcome)
	}
	if got := srv.JoinHost("player"); got != host {
		t.Fatalf("JoinHost %q, want %q", got, host)
	}
}

// VoiceTunnel goes in the welcome only when set, and a welcome without it (an older server's) reads as false; a
// launcher older than the field reads the welcome as before (JSON fields it does not know are left alone).
func TestTheWelcomesVoiceTunnelFlagIsReadBothWays(t *testing.T) {
	raw, err := Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730", VoiceTunnel: true}.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var back Welcome
	if err := json.Unmarshal(raw, &back); err != nil || !back.VoiceTunnel {
		t.Fatalf("%s read back as %+v, %v", raw, back, err)
	}
	var older struct {
		Lobby string `json:"lobby"`
		Game  string `json:"game"`
	}
	if err := json.Unmarshal(raw, &older); err != nil || older.Lobby != "192.0.2.1:13724" {
		t.Fatalf("an older launcher reads %s as %+v, %v", raw, older, err)
	}
	if raw, _ := (Welcome{Lobby: "192.0.2.1:13724"}).Bytes(); strings.Contains(string(raw), "voice_tunnel") {
		t.Fatalf("an unset flag is written: %s", raw)
	}
	back = Welcome{}
	if err := json.Unmarshal([]byte(`{"lobby":"192.0.2.1:13724","game":"192.0.2.1:13730"}`), &back); err != nil || back.VoiceTunnel {
		t.Fatalf("an older server's welcome reads as %+v, %v", back, err)
	}
}

func TestSignInJoinHostUsesReachedIPv4ForDNSName(t *testing.T) {
	u := &testSignUps{made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "player", []byte("password"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["player"] = v
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	srv, err := NewServer(Config{
		Records: u,
		Welcome: func(_ string, joinHost string) Welcome {
			return Welcome{Lobby: joinHost + ":13724", Game: joinHost + ":13730"}
		},
		Channel:        func(string, *Channel) {},
		FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, l) }()

	sess, err := SignIn(ctx, net.JoinHostPort("localhost", strconv.Itoa(port)), "player", []byte("password"),
		WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatal(err)
	}
	if sess.Welcome.Lobby != "127.0.0.1:13724" || sess.Welcome.Game != "127.0.0.1:13730" {
		t.Fatalf("welcome %+v", sess.Welcome)
	}
	if got := srv.JoinHost("player"); got != "127.0.0.1" {
		t.Fatalf("JoinHost %q, want 127.0.0.1", got)
	}
}

func TestJoinHostPrefersNewestSession(t *testing.T) {
	srv, err := NewServer(Config{
		Records:        &testSignUps{made: map[string]srp.Verifier{}},
		Welcome:        func(string, string) Welcome { return Welcome{} },
		Channel:        func(string, *Channel) {},
		FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	srv.sessions[[idLen]byte{1}] = &session{account: "player", joinHost: "192.168.1.130", created: now.Add(-time.Hour)}
	srv.sessions[[idLen]byte{2}] = &session{account: "player", joinHost: "198.51.100.48", created: now}
	if got := srv.JoinHost("player"); got != "198.51.100.48" {
		t.Fatalf("JoinHost %q, want 198.51.100.48", got)
	}
}

func TestValidJoinHost(t *testing.T) {
	for _, host := range []string{"192.168.1.1", "openwatch.example", "localhost"} {
		if !validJoinHost(host) {
			t.Fatalf("%q", host)
		}
	}
	for _, host := range []string{"", "a:b", "a/b", "host:13726"} {
		if validJoinHost(host) {
			t.Fatalf("accepted %q", host)
		}
	}
}
