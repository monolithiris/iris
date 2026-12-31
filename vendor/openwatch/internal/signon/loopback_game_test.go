// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/logx"
	"openwatch/internal/srp"
)

// A launcher that proves its session's key moves only its matches' game server to loopback: the lobby and voice keep
// the dialed host. A request with the right id and a wrong proof is refused and moves nothing.
// Catches: a server that takes the session id alone, so one who saw it could cut the player off their game server.
func TestLoopbackGameMovesOnlyTheGameHostAndNeedsTheSessionsKey(t *testing.T) {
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
	log := &lockedBuffer{}
	game := "127.0.0.1:13730"
	srv, err := NewServer(Config{
		Log:            logx.New(log),
		Records:        u,
		Welcome:        func(string, string) Welcome { return Welcome{Game: game} },
		Channel:        func(string, *Channel) {},
		FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, l) }()
	_, err = SignIn(ctx, l.Addr().String(), "player", []byte("password"), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.GameHost("player"); got != "127.0.0.1" {
		t.Fatalf("GameHost %q with the game on the dialed host, want it", got)
	}
	// A welcome that names a relay of the game's own (#709) moves the game's host and no other.
	game = "198.51.100.9:13730"
	sess, err := SignIn(ctx, l.Addr().String(), "player", []byte("password"), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatal(err)
	}
	if got, joined := srv.GameHost("player"), srv.JoinHost("player"); got != "198.51.100.9" || joined != "127.0.0.1" || sess.Welcome.Game != game {
		t.Fatalf("GameHost %q, JoinHost %q, welcome %q: want the game alone at the relay", got, joined, sess.Welcome.Game)
	}
	const dialed = "203.0.113.7" // as if the launcher had dialed a server abroad
	srv.mu.Lock()
	srv.sessions[sess.id].joinHost, srv.sessions[sess.id].gameHost = dialed, ""
	srv.mu.Unlock()

	forged := &Session{addr: sess.addr, id: sess.id, key: append([]byte(nil), sess.key...), transcript: sess.transcript}
	forged.key[0] ^= 1
	if err := forged.LoopbackGame(ctx, RouteReport{}); !errors.Is(err, ErrNoLoopbackGame) {
		t.Fatalf("a wrong proof: %v, want ErrNoLoopbackGame", err)
	}
	if got := srv.GameHost("player"); got != dialed {
		t.Fatalf("after a wrong proof GameHost %q, want the dialed %q", got, dialed)
	}
	if err := sess.LoopbackGame(ctx, RouteReport{Median: 336, P90: 340, Middle: 334, Slowest: 337, Routes: 8}); err != nil {
		t.Fatal(err)
	}
	if got := srv.GameHost("player"); got != LoopbackGameHost {
		t.Fatalf("GameHost %q, want %q", got, LoopbackGameHost)
	}
	if got := srv.JoinHost("player"); got != dialed {
		t.Fatalf("JoinHost %q, want the dialed %q kept for the lobby and voice", got, dialed)
	}
	const want = "player's launcher carries the game on the best of 8 routes: 33.6 ms (p90 34.0, 0% lost); the routes' medians: middle 33.4, slowest 33.7"
	if !strings.Contains(log.String(), want) {
		t.Fatalf("the log has no route report %q:\n%s", want, log.String())
	}
	// Verify per-session DefaultLoopbackGamesPerSession cap refuses excess reports.
	for i := 1; i < DefaultLoopbackGamesPerSession; i++ {
		if err := sess.LoopbackGame(ctx, RouteReport{}); err != nil {
			t.Fatalf("call %d within cap failed: %v", i+1, err)
		}
	}
	if err := sess.LoopbackGame(ctx, RouteReport{}); !errors.Is(err, ErrNoLoopbackGame) {
		t.Fatalf("call past DefaultLoopbackGamesPerSession: %v, want ErrNoLoopbackGame", err)
	}

	// The report is under the proof: one who changes it on the way is refused.
	report := RouteReport{Median: 336, Routes: 8}.bytes()
	mac, err := loopbackGameMAC(sess.key, sess.transcript, sess.id, report)
	if err != nil {
		t.Fatal(err)
	}
	report[0] ^= 1
	conn, err := net.Dial("tcp", sess.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	req := append(append(append([]byte(magic), kindLoopbackGame), sess.id[:]...), report...)
	if _, err := conn.Write(append(req, mac...)); err != nil {
		t.Fatal(err)
	}
	if status, err := readByte(conn); err != nil || status != statusRefuse {
		t.Fatalf("a changed report: status %d, %v; want refused", status, err)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }
