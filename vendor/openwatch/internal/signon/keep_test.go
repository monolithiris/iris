// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// keepServer serves the account Tester (password hunter2) on addr ("" picks a port) and echoes channels.
func keepServer(t *testing.T, addr string, now func() time.Time) (s *Server, at string, stop func()) {
	t.Helper()
	u := &testSignUps{made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "Tester", []byte("hunter2"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["Tester"] = v
	s, err = NewServer(Config{
		Records: u, Welcome: func(string, string) Welcome {
			return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730", Name: "test"}
		},
		Channel: func(_ string, ch *Channel) { _, _ = io.Copy(ch, ch) },
		Now:     now, FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	var l net.Listener
	for range 50 { // the port of a server just stopped may take a moment to be free again
		if l, err = net.Listen("tcp4", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, l) }()
	return s, l.Addr().String(), func() { cancel(); <-served }
}

// echo opens a channel of sess and checks it carries a message both ways, then closes it.
func echo(t *testing.T, sess *Session) error {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	ch, err := sess.Channel(ctx)
	if err != nil {
		return err
	}
	defer ch.Close()
	if _, err := ch.Write([]byte("ping")); err != nil {
		return err
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(ch, got); err != nil {
		return err
	}
	if string(got) != "ping" {
		t.Fatalf("echo %q", got)
	}
	return nil
}

// TestClosedChannelsLeaveRoom: a game that loses its Battle.net stream again and again signs in again over the same
// session each time; only the channels open at once are capped at ChannelsPerSession.
func TestClosedChannelsLeaveRoom(t *testing.T) {
	s, addr, stop := keepServer(t, "", nil)
	defer stop()
	sess := signInTester(t, addr)
	for i := range 3 * DefaultChannelsPerSession {
		if err := echo(t, sess); err != nil {
			t.Fatalf("channel %d, after %d closed ones: %v", i, i, err)
		}
		waitOpen(t, s, 0)
	}
	ctx := context.Background()
	var open []net.Conn
	for i := range DefaultChannelsPerSession {
		ch, err := sess.Channel(ctx)
		if err != nil {
			t.Fatalf("open channel %d: %v", i, err)
		}
		if _, err := ch.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadFull(ch, make([]byte, 1))
		open = append(open, ch)
	}
	if err := echo(t, sess); err == nil {
		t.Fatalf("a channel over %d open ones: %v, want refused", DefaultChannelsPerSession, err)
	}
	for _, ch := range open {
		ch.Close()
	}
}

// waitOpen waits until the server holds n open channels.
func waitOpen(t *testing.T, s *Server, n int) {
	t.Helper()
	for range 200 {
		s.mu.Lock()
		got := len(s.channels)
		s.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the server did not get to %d open channels", n)
}

// TestKeptSessionsOutliveARestart: the stopped server keeps its live sessions in a private file, the next start takes
// them and removes the file, and the launcher's session opens channels again with no new sign-in; a channel index
// used before the stop stays used.
func TestKeptSessionsOutliveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signon_sessions.json")
	first, addr, stop := keepServer(t, "", nil)
	sess := signInTester(t, addr)
	if err := echo(t, sess); err != nil {
		t.Fatal(err)
	}
	stop()
	if n, err := first.Keep(path); err != nil || n != 1 {
		t.Fatalf("Keep: %d, %v; want 1", n, err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("kept file mode %v, %v; want 0600", info.Mode().Perm(), err)
		}
	}

	// Without the kept sessions the server refuses the launcher: the dead LOGIN button before this change.
	cold, _, stopCold := keepServer(t, addr, nil)
	if err := echo(t, sess); !errors.Is(err, ErrChannelRefused) {
		t.Fatalf("a server that took no kept sessions: %v, want ErrChannelRefused", err)
	}
	_ = cold
	stopCold()

	second, _, stop2 := keepServer(t, addr, nil)
	defer stop2()
	if n, err := second.Restore(path); err != nil || n != 1 {
		t.Fatalf("Restore: %d, %v; want 1", n, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the kept file is still there after the start: %v", err)
	}
	if err := echo(t, sess); err != nil {
		t.Fatalf("a channel after the restart: %v", err)
	}
	sess.next.Store(0) // an opening recorded before the stop, sent again
	if err := echo(t, sess); !errors.Is(err, ErrChannelRefused) {
		t.Fatalf("a used channel index after the restart: %v, want ErrChannelRefused", err)
	}
}

// TestRestoreTakesOnlyLiveSessions: a session whose life ended while the server was stopped is not taken, nor one
// that ended (a kick), and a missing file is no sessions.
func TestRestoreTakesOnlyLiveSessions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kept.json")
	clock := time.Now()
	now := func() time.Time { return clock }
	first, addr, stop := keepServer(t, "", now)
	sess := signInTester(t, addr)
	_ = sess
	if n := first.End("Tester"); n != 1 {
		t.Fatalf("End: %d", n)
	}
	stop()
	if n, err := first.Keep(path); err != nil || n != 0 {
		t.Fatalf("Keep after a kick: %d, %v; want 0", n, err)
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), `"key"`) { // it keeps the address used (Server.used)
		t.Fatalf("the file after a kick holds a session, or is not there: %v", err)
	}

	again, addr2, stop2 := keepServer(t, "", now)
	signInTester(t, addr2)
	stop2()
	if n, err := again.Keep(path); err != nil || n != 1 {
		t.Fatalf("Keep: %d, %v", n, err)
	}
	clock = clock.Add(DefaultSessionLife + time.Minute)
	later, _, stop3 := keepServer(t, "", now)
	defer stop3()
	if n, err := later.Restore(path); err != nil || n != 0 {
		t.Fatalf("Restore of an expired session: %d, %v; want 0", n, err)
	}
	if n, err := later.Restore(path); err != nil || n != 0 {
		t.Fatalf("Restore with no file: %d, %v", n, err)
	}
}

// TestAKickedAccountWaitsBeforeItSignsInAgain: right after End the game's own redial is refused, so a kicked game stops
// at its login screen; once the hold is over, LOGIN signs in again.
func TestAKickedAccountWaitsBeforeItSignsInAgain(t *testing.T) {
	s, addr, stop := keepServer(t, "", nil)
	defer stop()
	signInTester(t, addr)
	if n := s.End("Tester"); n != 1 {
		t.Fatalf("End: %d", n)
	}
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	if _, err := SignIn(ctx, addr, "Tester", []byte("hunter2"), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations))); !errors.Is(err, ErrSignInFailed) {
		t.Fatalf("a sign-in right after the kick: %v, want ErrSignInFailed", err)
	}
	s.mu.Lock()
	s.ended["Tester"] = time.Now().Add(-kickHold)
	s.mu.Unlock()
	signInTester(t, addr)
}

// Catches: a server that refuses everyone once closed launchers' sessions fill it (#702), and one that ends a session in use.
func TestAFullServerEndsItsOldestIdleSession(t *testing.T) {
	now := time.Unix(1e9, 0)
	s, err := NewServer(Config{
		Records: &testSignUps{}, Welcome: func(string, string) Welcome { return Welcome{} }, Channel: func(string, *Channel) {},
		Now: func() time.Time { return now }, MaxSessions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	add := func(account string) ([idLen]byte, error) {
		now = now.Add(time.Second)
		return s.newSession(account, "", nil, nil, now)
	}
	use := func(id [idLen]byte) { s.sessions[id].channels[&Channel{}] = struct{}{} }
	var ids [][idLen]byte
	for _, account := range []string{"playing", "closed", "newer"} {
		id, err := add(account)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	use(ids[0])
	late, err := add("late")
	if err != nil {
		t.Fatalf("a full server with idle sessions refused a sign-in: %v", err)
	}
	if s.sessions[ids[0]] == nil || s.sessions[ids[1]] != nil || s.sessions[ids[2]] == nil || s.Sessions() != 3 {
		t.Fatal("want the oldest session with no channel gone, and the one in use and the newer one kept")
	}
	use(ids[2])
	use(late)
	if _, err := add("refused"); err == nil || s.Sessions() != 3 {
		t.Fatal("a server whose sessions are all in use took one more")
	}
}
