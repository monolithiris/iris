// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// policyServer serves the account Tester (password hunter2) with policy as its Config.Policy, and echoes channels.
func policyServer(t *testing.T, policy func(string) ([]byte, error)) (addr string, stop func()) {
	t.Helper()
	u := &testSignUps{made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "Tester", []byte("hunter2"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["Tester"] = v
	s, err := NewServer(Config{
		Records: u, Welcome: func(string, string) Welcome {
			return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730", Name: "test"}
		},
		Channel: func(_ string, ch *Channel) { _, _ = io.Copy(ch, ch) },
		Policy:  policy, FailuresToLock: 100,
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
	go func() { served <- s.Serve(ctx, l) }()
	return l.Addr().String(), func() { cancel(); <-served }
}

func signInTester(t *testing.T, addr string) *Session {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	sess, err := SignIn(ctx, addr, "Tester", []byte("hunter2"), WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// TestPolicyIsOfferedInTheWelcomeAndSentToItsSession: a server with a policy says so in the welcome and sends the exact
// JSON, MAC-checked, up to PoliciesPerSession times; one with none offers none and the welcome has no "policy" field, as
// an older launcher's.
func TestPolicyIsOfferedInTheWelcomeAndSentToItsSession(t *testing.T) {
	want := []byte(`{"version":1,"build":"1.74.0.0.104319","files":[],"allow_extra":[],"data":"index"}`)
	addr, stop := policyServer(t, func(string) ([]byte, error) { return want, nil })
	defer stop()
	sess := signInTester(t, addr)
	if sess.Welcome.Policy != PolicyVersion {
		t.Fatalf("welcome %+v offers no policy", sess.Welcome)
	}
	ctx := context.Background()
	for i := range DefaultPoliciesPerSession {
		got, err := sess.Policy(ctx)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("request %d: %q, %v", i, got, err)
		}
	}
	if _, err := sess.Policy(ctx); !errors.Is(err, ErrNoPolicy) {
		t.Fatalf("a request over the limit: %v, want ErrNoPolicy", err)
	}
	fresh := signInTester(t, addr)
	forged := &Session{Welcome: fresh.Welcome, addr: addr, id: fresh.id, key: bytes.Repeat([]byte{1}, 32), transcript: fresh.transcript}
	if _, err := forged.Policy(ctx); err == nil || errors.Is(err, ErrNoPolicy) {
		t.Fatalf("a policy under another key: %v, want a MAC failure", err)
	}

	none, stopNone := policyServer(t, nil)
	defer stopNone()
	plain := signInTester(t, none)
	if plain.Welcome.Policy != 0 {
		t.Fatalf("a server with no policy offers %d", plain.Welcome.Policy)
	}
	if raw, _ := plain.Welcome.Bytes(); bytes.Contains(raw, []byte("policy")) {
		t.Fatalf("the welcome of a server with no policy names one: %s", raw)
	}
	plain.Welcome.Policy = PolicyVersion // a launcher that asks anyway is refused
	if _, err := plain.Policy(ctx); !errors.Is(err, ErrNoPolicy) {
		t.Fatalf("asking a server with none: %v, want ErrNoPolicy", err)
	}
}

// TestInteropHelperServer is the Go end of rw-launcher's interop test, not a test of its own: with SIGNON_INTEROP_DIR
// set it serves the account Tester (password hunter2, 1000 iterations) on a loopback port written to DIR/addr, echoes
// every channel after writing its package id back first, sends DIR/policy.json (when there) as the policy, takes
// sign-ups with the code letmein, and stops when DIR/stop appears or after two minutes.
func TestInteropHelperServer(t *testing.T) {
	dir := os.Getenv("SIGNON_INTEROP_DIR")
	if dir == "" {
		t.Skip("SIGNON_INTEROP_DIR is not set")
	}
	policy := func(string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, "policy.json")) }
	u := &testSignUps{code: "letmein", made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "Tester", []byte("hunter2"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["Tester"] = v
	s, err := NewServer(Config{
		Records: u, Welcome: func(string, string) Welcome {
			return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730", Name: "interop"}
		},
		Channel: func(_ string, ch *Channel) {
			id := ch.PackageID()
			if _, err := ch.Write(id[:]); err == nil {
				_, _ = io.Copy(ch, ch)
			}
		},
		Policy: policy, FailuresToLock: 100, SignUps: u,
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, l) }()
	if err := os.WriteFile(filepath.Join(dir, "addr"), []byte(l.Addr().String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	<-served
}

// The welcome's voice part goes and comes back whole within the welcome's limit; a welcome from a server older than it
// reads as no voice.
func TestTheWelcomeCarriesTheVoiceSettings(t *testing.T) {
	w := Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730", Voice: &VoiceWelcome{Provider: "builtin",
		Host: "192.0.2.1"}}
	raw, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var back Welcome
	if err := json.Unmarshal(raw, &back); err != nil || back.Voice == nil || !reflect.DeepEqual(*back.Voice, *w.Voice) {
		t.Fatalf("%s: %+v, %v", raw, back.Voice, err)
	}
	var old Welcome
	if err := json.Unmarshal([]byte(`{"lobby":"192.0.2.1:13724","game":"192.0.2.1:13730"}`), &old); err != nil || old.Voice != nil {
		t.Fatalf("an old welcome: %+v, %v", old.Voice, err)
	}
	if raw, _ := (Welcome{Lobby: "192.0.2.1:13724"}).Bytes(); bytes.Contains(raw, []byte("voice")) {
		t.Fatalf("a welcome without voice names it: %s", raw)
	}
}

// A session keeps the address its sign-in's connection reached, which the launcher trusts over what a name it was given
// resolves to later.
func TestASessionKnowsTheAddressItsSignInReached(t *testing.T) {
	addr, stop := policyServer(t, func(string) ([]byte, error) { return nil, ErrNoPolicy })
	defer stop()
	sess := signInTester(t, addr)
	want := netip.MustParseAddrPort(addr).Addr()
	if got := sess.Reached(); got != want {
		t.Fatalf("reached %v, want %v", got, want)
	}
}

// TestPolicyPendingDoesNotSpendPolicyLimitAndSucceedsOnceReady: while the server is still hashing its install,
// policy requests answer ErrPolicyPending without burning PoliciesPerSession, and return the MAC-checked policy once ready.
func TestPolicyPendingDoesNotSpendPolicyLimitAndSucceedsOnceReady(t *testing.T) {
	want := []byte(`{"version":3,"build":"1.74.0.0.104319","code":[],"data":"hash","data_files":[],"no_stray_executables":true,"allow_extra":[]}`)
	var calls atomic.Int32
	pendingCount := int32(DefaultPoliciesPerSession + 3)
	addr, stop := policyServer(t, func(string) ([]byte, error) {
		if calls.Add(1) <= pendingCount {
			return nil, ErrPolicyPending
		}
		return want, nil
	})
	defer stop()

	sess := signInTester(t, addr)
	ctx := context.Background()
	for i := range int(pendingCount) {
		if _, err := sess.Policy(ctx); !errors.Is(err, ErrPolicyPending) {
			t.Fatalf("pending poll %d: got %v, want ErrPolicyPending", i, err)
		}
	}
	for i := range DefaultPoliciesPerSession {
		got, err := sess.Policy(ctx)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("completed request %d: %q, %v", i, got, err)
		}
	}
	if _, err := sess.Policy(ctx); !errors.Is(err, ErrNoPolicy) {
		t.Fatalf("request over completed limit: got %v, want ErrNoPolicy", err)
	}
}
