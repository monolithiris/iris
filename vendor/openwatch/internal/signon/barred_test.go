// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// fromListener gives every connection the address in from.
type fromListener struct {
	net.Listener
	from *atomic.Value // string
}

type fromConn struct {
	net.Conn
	addr net.Addr
}

func (c fromConn) RemoteAddr() net.Addr { return c.addr }

func (l fromListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	at := netip.AddrPortFrom(netip.MustParseAddr(l.from.Load().(string)), 50000)
	return fromConn{c, net.TCPAddrFromAddrPort(at)}, nil
}

// Catches (#756, live): two banned players made new accounts from the same addresses within two minutes and played on. A ban bars
// the address: no sign-up, no sign-in and no channel of another account, also after a restart, until the ban is lifted. The banned
// account itself still reaches the game's own ban screen, a ban of the account alone bars no address, and an address many players share is never barred.
func TestABannedAccountsAddressMakesNoNewAccount(t *testing.T) {
	const cheater, other, moved, relay = "203.0.113.7", "203.0.113.8", "198.51.100.9", "192.0.2.44"
	u := &testSignUps{made: map[string]srp.Verifier{}, code: "code"}
	verifier := func(name string) srp.Verifier {
		v, err := srp.NewVerifier(rand.Reader, name, []byte("hunter2"), srp.AbsoluteMinIterations)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var banned, from atomic.Value
	banned.Store("")
	from.Store(cheater)
	path := filepath.Join(t.TempDir(), "barred.json")
	serve := func() (*Server, string, func()) {
		s, err := NewServer(Config{
			Records: u, SignUps: u, Welcome: func(string, string) Welcome {
				return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730"}
			},
			Channel: func(_ string, ch *Channel) { _, _ = io.Copy(ch, ch) },
			Banned:  func(name string) bool { return name == banned.Load() }, BarredPath: path,
			Relays:         func() string { return relay },
			FailuresToLock: 100, StartsPerSource: 100, StartsPerAccount: 100,
		})
		if err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		served := make(chan error, 1)
		go func() { served <- s.Serve(ctx, fromListener{l, &from}) }()
		return s, l.Addr().String(), func() { cancel(); <-served }
	}
	s, addr, stop := serve()
	ctx, done := context.WithTimeout(context.Background(), 60*time.Second)
	defer done()
	signUp := func(name string) error { return SignUp(ctx, addr, name, verifier(name), "code") }
	signIn := func(name string) (*Session, error) {
		return SignIn(ctx, addr, name, []byte("hunter2"), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	for _, name := range []string{"Cheater", "Alt"} {
		must("the sign-up before the ban", signUp(name))
	}
	_, err := signIn("Cheater")
	must("the sign-in before the ban", err)
	alt, err := signIn("Alt")
	must("the other account's sign-in before the ban", err)

	banned.Store("Cheater")
	_, err = signIn("Cheater")
	must("the sign-in of an account banned alone", err)
	_, err = signIn("Alt")
	must("another account's sign-in from the address of an account banned alone", err)
	// Catches: a ban that knows live sign-ins only. The player is kicked first, and the server restarts before the ban.
	s.End("Cheater")
	stop()
	kept := filepath.Join(t.TempDir(), "kept.json")
	_, err = s.Keep(kept)
	must("the stop", err)
	s, addr, stop = serve()
	_, err = s.Restore(kept)
	must("the start", err)
	alt.addr = addr
	must("the other account's sign-in after the restart", echo(t, alt))
	if n, err := s.Bar("Cheater"); n != 1 || err != nil {
		t.Fatalf("the ban barred %d addresses (%v), want 1", n, err)
	}
	refused := func(when string) {
		t.Helper()
		calls := u.calls
		if err := signUp("Again"); !errors.Is(err, ErrSignUpRefused) || u.calls != calls {
			t.Errorf("%s: a new account from the banned address: %v, want ErrSignUpRefused", when, err)
		}
		if _, err := signIn("Alt"); err == nil {
			t.Errorf("%s: another account signs in from the banned address", when)
		}
	}
	refused("after the ban")
	if err := echo(t, alt); err == nil {
		t.Error("a sign-in from before the ban still opens a channel from the banned address")
	}
	from.Store(other)
	must("a sign-up from another address", signUp("Neighbor"))

	stop()
	s, addr, stop = serve()
	defer func() { stop() }()
	from.Store(cheater)
	refused("after a restart")
	from.Store(moved)
	_, err = signIn("Cheater")
	must("the banned account's own sign-in, which shows the game's ban screen", err)
	refused("from the address the banned account signed in from later")

	for _, shared := range []string{"127.0.0.1", "10.77.0.1", "100.64.3.2", relay} {
		if err := s.BarAddress("Cheater", shared); err == nil {
			t.Errorf("%s is barred, but many players share it", shared)
		}
	}
	from.Store(relay)
	_, err = signIn("Cheater")
	must("the banned account through a relay", err)
	must("a sign-up through the relay the banned account used", signUp("Relayed"))

	banned.Store("")
	if n, err := s.Unbar("Cheater"); n != 2 || err != nil {
		t.Errorf("lifting the ban lifted %d addresses (%v), want 2", n, err)
	}
	from.Store(cheater)
	must("a sign-up once the ban is lifted", signUp("Again"))
	banned.Store("Cheater")
	_, err = signIn("Cheater")
	must("the sign-in of the account banned alone after its first ban was lifted", err)
	must("a sign-up from its address", signUp("Later"))
}

// Catches: an address barred long after the account last used it, and one a player used lately pushed out by older ones.
func TestABanBarsTheAddressesUsedLately(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	s, err := NewServer(Config{Records: &testSignUps{}, Welcome: func(string, string) Welcome { return Welcome{} },
		Channel: func(string, *Channel) {}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	address := func(i int) string { return netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}).String() }
	s.usedFrom("Cheater", address(200))
	now = now.Add(usedFor)
	for i := range maxBarred + 1 {
		now = now.Add(time.Second)
		s.usedFrom("Cheater", address(i))
	}
	if n, err := s.Bar("Cheater"); n != maxBarred || err != nil {
		t.Errorf("the ban barred %d addresses (%v), want %d", n, err, maxBarred)
	}
	if s.bars.has(address(200)) || s.bars.has(address(0)) || !s.bars.has(address(maxBarred)) {
		t.Error("the ban barred an old address in place of the newest")
	}
	s.usedFrom("Gone", address(201))
	now = now.Add(usedFor)
	if n, err := s.Bar("Gone"); n != 0 || err != nil {
		t.Errorf("an address last used %v ago is barred (%d, %v)", usedFor, n, err)
	}
}

// Two banned accounts of one address: lifting one ban leaves the address barred for the other's. One account bars at most
// maxBarred addresses.
func TestAnAddressStaysBarredForEachBannedAccount(t *testing.T) {
	b, err := openBars("")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "B"} {
		if n, err := b.add(name, "203.0.113.7"); n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	if _, err := b.remove("A"); err != nil || !b.has("203.0.113.7") {
		t.Errorf("the address is free while B is banned (%v)", err)
	}
	if _, err := b.remove("B"); err != nil || b.has("203.0.113.7") {
		t.Errorf("the address is barred with no banned account (%v)", err)
	}
	total := 0
	for i := range maxBarred + 5 {
		n, _ := b.add("C", netip.AddrFrom4([4]byte{203, 0, 113, byte(i)}).String())
		total += n
	}
	if total != maxBarred {
		t.Errorf("one account barred %d addresses, want %d", total, maxBarred)
	}
}
