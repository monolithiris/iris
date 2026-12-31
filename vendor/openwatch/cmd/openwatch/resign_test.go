// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/logx"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
)

// records knows Tester (password hunter2) while allow says so; otherwise every sign-in fails, as for a banned account.
type records struct {
	v     srp.Verifier
	allow atomic.Bool
}

func (r *records) FirstReply(string) (srp.Verifier, error) {
	if !r.allow.Load() {
		return srp.Verifier{}, errors.New("not allowed")
	}
	return r.v, nil
}

// serveSignOn runs a sign-in server that echoes channels on addr ("" picks a port), as a restarted server would.
func serveSignOn(t *testing.T, addr string, r *records) (string, func()) {
	t.Helper()
	s, err := signon.NewServer(signon.Config{
		Records: r, Welcome: func(string, string) signon.Welcome {
			return signon.Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730"}
		},
		Channel: func(_ string, ch *signon.Channel) { _, _ = io.Copy(ch, ch) }, FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	var l net.Listener
	for range 50 {
		if l, err = net.Listen("tcp4", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Serve(ctx, l); close(done) }()
	return l.Addr().String(), func() { cancel(); <-done }
}

func signInAt(ctx context.Context, addr string) (*signon.Session, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return signon.SignIn(ctx, addr, "Tester", []byte("hunter2"), signon.WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
}

func echoOver(t *testing.T, c channels) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := c.Channel(ctx)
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
	return nil
}

// TestTheForwarderSignsInAgainWhenTheServerForgotItsSession: the server restarts and no longer knows the launcher's
// session; the next login stream of the game (its LOGIN button) signs in again once and goes through. A server
// that refuses the account then (a ban) leaves the stream refused and makes no second try.
func TestTheForwarderSignsInAgainWhenTheServerForgotItsSession(t *testing.T) {
	r := &records{}
	var err error
	if r.v, err = srp.NewVerifier(rand.Reader, "Tester", []byte("hunter2"), srp.AbsoluteMinIterations); err != nil {
		t.Fatal(err)
	}
	r.allow.Store(true)
	addr, stop := serveSignOn(t, "", r)
	first, err := signInAt(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	var signIns atomic.Int32
	c := newResigning(first, func(ctx context.Context) (*signon.Session, error) {
		signIns.Add(1)
		return signInAt(ctx, addr)
	}, logx.New(io.Discard))
	if err := echoOver(t, c); err != nil || signIns.Load() != 0 {
		t.Fatalf("before the restart: %v, %d new sign-ins", err, signIns.Load())
	}
	stop()

	_, stop = serveSignOn(t, addr, r) // restarted, its sessions gone
	if err := echoOver(t, c); err != nil || signIns.Load() != 1 {
		t.Fatalf("after the restart: %v, %d new sign-ins; want through after 1", err, signIns.Load())
	}
	if err := echoOver(t, c); err != nil || signIns.Load() != 1 {
		t.Fatalf("the next stream: %v, %d new sign-ins; want the new session used", err, signIns.Load())
	}
	stop()

	r.allow.Store(false)
	_, stop = serveSignOn(t, addr, r)
	defer stop()
	if err := echoOver(t, c); !errors.Is(err, signon.ErrChannelRefused) || signIns.Load() != 2 {
		t.Fatalf("a banned account after a restart: %v, %d sign-ins; want refused after one try", err, signIns.Load())
	}
}
