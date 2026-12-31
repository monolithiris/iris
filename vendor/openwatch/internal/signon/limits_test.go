// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// Catches: every player behind a tunnel refused as one source ("too many sign-ins from the source"
// for a shared tunnel address), or a relay that lets an account's password be guessed past its lock. Only an address the operator
// named (Config.Relays) is a relay; any other keeps the limits of its source.
func TestARelaysSignInsAreLimitedPerAccountNotPerSource(t *testing.T) {
	for _, tc := range []struct {
		name, relays string
		relay        bool
	}{
		{"named relay", "192.0.2.7, 127.0.0.1", true},
		{"ordinary address", "tunnel, 192.0.2.7 10.0.0.1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := &testSignUps{made: map[string]srp.Verifier{}}
			for _, name := range []string{"p0", "p1", "p2", "p3", "victim"} {
				v, err := srp.NewVerifier(rand.Reader, name, []byte("password"), srp.AbsoluteMinIterations)
				if err != nil {
					t.Fatal(err)
				}
				u.made[name] = v
			}
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			srv, err := NewServer(Config{
				Records: u, Welcome: func(string, string) Welcome { return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730"} },
				Channel: func(string, *Channel) {}, StartsPerSource: 2, FailuresToLock: 2,
				Relays: func() string { return tc.relays },
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() { _ = srv.Serve(ctx, l) }()
			signIn := func(name, password string) error {
				_, err := SignIn(ctx, l.Addr().String(), name, []byte(password), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
				return err
			}

			if !tc.relay {
				for _, name := range []string{"p0", "p1"} {
					if err := signIn(name, "password"); err != nil {
						t.Fatalf("%s: %v", name, err)
					}
				}
				if err := signIn("p2", "password"); !errors.Is(err, ErrSignInFailed) {
					t.Fatalf("a third account from one source in the window: %v, want refused", err)
				}
				return
			}
			for _, name := range []string{"p0", "p1", "p2", "p3"} {
				if err := signIn(name, "password"); err != nil {
					t.Fatalf("%s through the relay, past the source's limit of 2: %v", name, err)
				}
			}
			for i := 0; i < 2; i++ {
				if err := signIn("victim", "guess"); !errors.Is(err, ErrSignInFailed) {
					t.Fatalf("wrong password %d: %v", i, err)
				}
			}
			if err := signIn("victim", "password"); !errors.Is(err, ErrSignInFailed) {
				t.Fatalf("the right password after the account's lock: %v, want refused", err)
			}
			if err := signIn("p0", "password"); err != nil {
				t.Fatalf("another account through the relay while one is locked: %v", err)
			}
		})
	}
}

// Catches: a source locked out by one name's failures. Every remote player of a hosted game came in from the tunnel's one
// address, and five wrong passwords of one of them locked out all of them for five minutes (live 2026-11-27).
func TestOneNameFailuresLockTheNameNotTheSource(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newLimits(Config{Now: func() time.Time { return now }}.withDefaults())
	const tunnel = "192.0.2.30"
	for i := 0; i < DefaultFailuresToLock; i++ {
		l.failed(tunnel, "typo")
	}
	if ok, why := l.start(tunnel, "typo"); ok || why != "the account is locked out" {
		t.Fatalf("the failing name starts again: %v %q, want refused as the account locked out", ok, why)
	}
	if ok, why := l.start(tunnel, "friend"); !ok {
		t.Fatalf("another name from the same source is refused: %q", why)
	}
}

// Catches: a source that sprays guesses over many names never locked. It locks at sourceFailureShare times a name's limit.
func TestManyNamesFailuresLockTheSource(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newLimits(Config{Now: func() time.Time { return now }}.withDefaults())
	const source = "10.0.0.9"
	limit := DefaultFailuresToLock * sourceFailureShare
	for i := 0; i < limit-1; i++ {
		l.failed(source, fmt.Sprint("name", i))
	}
	if ok, why := l.start(source, "fresh"); !ok {
		t.Fatalf("refused one failure before the source's limit: %q", why)
	}
	l.done(source)
	l.failed(source, "last")
	if ok, why := l.start(source, "fresh2"); ok || why != "the source is locked out" {
		t.Fatalf("at the source's limit: %v %q, want refused as the source locked out", ok, why)
	}
}

// Verifies filling maxKeys with bogus accounts/sources evicts oldest buckets rather than globally locking out legitimate players (R2-H6).
func TestMaxKeysFloodDoesNotGloballyLockOutLegitimatePlayers(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newLimits(Config{Now: func() time.Time { return now }}.withDefaults())
	// Lock a known attacker account first and verify its lock survives start-table eviction.
	for i := 0; i < DefaultFailuresToLock; i++ {
		l.failed("198.51.100.1", "lockedtarget")
	}
	for i := 0; i < maxKeys+500; i++ {
		now = now.Add(time.Millisecond)
		src := fmt.Sprintf("203.0.113.%d", i%250+1)
		name := fmt.Sprintf("bot%d", i)
		if ok, _ := l.start(src, name); ok {
			l.done(src)
		}
	}
	if ok, why := l.start("192.0.2.55", "legitplayer"); !ok {
		t.Fatalf("legitimate player blocked after maxKeys flood: %q", why)
	}
	l.done("192.0.2.55")
	if ok, why := l.start("198.51.100.2", "lockedtarget"); ok || why != "the account is locked out" {
		t.Fatalf("lockedtarget lock lost after flood: ok=%v why=%q", ok, why)
	}
	// IPv6 non-loopback addresses share a /48 bucket.
	k1 := sourceKey("[2001:db8:abcd:1::1]:1234")
	k2 := sourceKey("[2001:db8:abcd:9999::2]:5678")
	if k1 != k2 || k1 != "2001:db8:abcd::/48" {
		t.Fatalf("IPv6 sourceKeys = (%q, %q), want identical /48 prefix", k1, k2)
	}
}
