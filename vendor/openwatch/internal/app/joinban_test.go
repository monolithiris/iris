// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet/protocol"
	"openwatch/internal/bnet/rpc"
	"openwatch/internal/fakeclient"
	"openwatch/internal/passwords"
	"openwatch/internal/signin"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
)

// joinedChain is a password store with Ana (password "correct horse"), the password sign-in on it and the Battle.net
// RPC of joined games behind it, wired as startJoining wires them. It returns the server that holds the store and the test bans,
// and the sign-in's address.
func joinedChain(t *testing.T) (*Server, string) {
	t.Helper()
	store, err := passwords.Open(filepath.Join(t.TempDir(), "passwords.json"), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	v, err := srp.NewVerifier(rand.Reader, "Ana", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetVerifier("Ana", v); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{security: &security{passwords: store}}
	channels := newChannelListener(l.Addr())
	joined, err := rpc.New(rpc.Config{
		LobbyPort: 13724,
		JoinHost:  func(rpc.Peer) string { return "192.0.2.1" },
		Store:     signin.New(signin.Config{}),
		Identify:  refuseBanned(srv.refuseTestBanned(channelAccount), store),
		Profile: func(string) (rpc.Profile, error) {
			return rpc.Profile{AccountID: 1, GameAccountID: 2, BattleTag: "Ana#1"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sign, err := signon.NewServer(signon.Config{
		Records: store,
		Welcome: func(string, string) signon.Welcome {
			return signon.Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730"}
		},
		Channel: func(_ string, ch *signon.Channel) { channels.hand(ch) },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{}, 2)
	go func() { _ = joined.Serve(ctx, channels); served <- struct{}{} }()
	go func() { _ = sign.Serve(ctx, l); served <- struct{}{} }()
	t.Cleanup(func() { cancel(); <-served; <-served })
	return srv, l.Addr().String()
}

// logonOf signs Ana in with the password and returns the code of her game's Battle.net logon: 0 for a logon that
// passed, else the code the client is shown. A refused password sign-in is its error.
func logonOf(t *testing.T, addr, password string) (uint32, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sess, err := signon.SignIn(ctx, addr, "Ana", []byte(password), signon.WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		return 0, err
	}
	ch, err := sess.Channel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	b, err := fakeclient.BattleNetOver(ch, "127.0.0.1:1119")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	_, err = b.Logon()
	if err == nil {
		return 0, nil
	}
	for _, code := range []uint32{protocol.ErrorAccountBanned, protocol.ErrorAccountSuspended} {
		if strings.Contains(err.Error(), fmt.Sprintf("the logon failed with code %d", code)) {
			return code, nil
		}
	}
	t.Fatalf("the logon: %v", err)
	return 0, nil
}

// A joined game of a banned or suspended account whose launcher proves the right password reaches the server's
// Battle.net logon, which is refused with the code of the client's own login screen for it (D46); after a suspension,
// and for an account with no sanction, it signs in. A wrong password, and an unknown name, are refused at the proof as
// before, after a failed proof's delay, whatever the account's sanction.
func TestASanctionedJoinedGameIsShownItsLoginScreen(t *testing.T) {
	for _, c := range []struct {
		name     string
		sanction func(*passwords.Store) error
		want     uint32
	}{
		{"no sanction", func(*passwords.Store) error { return nil }, 0},
		{"banned", func(s *passwords.Store) error { return s.SetBanned("Ana", true, "cheats") }, protocol.ErrorAccountBanned},
		{"suspended", func(s *passwords.Store) error { return s.SetSuspended("Ana", time.Now().Add(time.Hour), "spam") },
			protocol.ErrorAccountSuspended},
		{"suspension over", func(s *passwords.Store) error { return s.SetSuspended("Ana", time.Now().Add(-time.Minute), "spam") }, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, addr := joinedChain(t)
			if err := c.sanction(srv.security.passwords); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			if _, err := logonOf(t, addr, "wrong horse"); !errors.Is(err, signon.ErrSignInFailed) {
				t.Errorf("a wrong password: %v, want ErrSignInFailed", err)
			}
			if took := time.Since(began); took < 250*time.Millisecond { // a failed proof's first delay
				t.Errorf("a wrong password was refused after %v, before a failed proof's delay", took)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, err := signon.SignIn(ctx, addr, "Nobody", []byte("correct horse"), signon.WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations))); !errors.Is(err, signon.ErrSignInFailed) {
				t.Errorf("an unknown name: %v, want ErrSignInFailed", err)
			}
			code, err := logonOf(t, addr, "correct horse")
			if err != nil || code != c.want {
				t.Errorf("the right password: logon code 0x%X, %v; want 0x%X", code, err, c.want)
			}
		})
	}
}

// A test ban shows the login screen of a banned account at one logon, whatever spelling it was given in, and the next logon
// signs in. A wrong password does not use it up. Catches: a test ban that holds on, or one a failed password spends.
func TestATestBanRefusesOneLogon(t *testing.T) {
	srv, addr := joinedChain(t)
	srv.testBans.Store(accounts.ID("ANA"), true)
	if _, err := logonOf(t, addr, "wrong horse"); !errors.Is(err, signon.ErrSignInFailed) {
		t.Errorf("a wrong password: %v, want ErrSignInFailed", err)
	}
	for i, want := range []uint32{protocol.ErrorAccountBanned, 0, 0} {
		if code, err := logonOf(t, addr, "correct horse"); err != nil || code != want {
			t.Errorf("logon %d: code 0x%X, %v; want 0x%X", i+1, code, err, want)
		}
	}
}

// The login RPC of joined games takes as many games as the password sign-in lets in, not the RPC's default of
// 32, past which the 33rd game online was hung up on with no word.
func TestTheJoinedRPCTakesMoreThan32Games(t *testing.T) {
	if joinedMaxConns <= rpc.DefaultMaxConns || joinedMaxConns < signon.DefaultMaxSessions {
		t.Fatalf("the joined RPC takes %d connections, want more than %d and at least the %d sign-in sessions",
			joinedMaxConns, rpc.DefaultMaxConns, signon.DefaultMaxSessions)
	}
}
