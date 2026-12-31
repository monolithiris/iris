// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// testSignUps is a store of accounts that takes sign-ups under a code and answers sign-ins with what it holds.
type testSignUps struct {
	mu    sync.Mutex
	code  string
	made  map[string]srp.Verifier
	calls int
}

func (u *testSignUps) Code() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.code
}

func (u *testSignUps) Create(name string, v srp.Verifier) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	if _, ok := u.made[name]; ok {
		return ErrNameTaken
	}
	if name == "Badword" {
		return ErrNameNotAllowed
	}
	u.made[name] = v
	return nil
}

func (u *testSignUps) FirstReply(name string) (srp.Verifier, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if v, ok := u.made[name]; ok {
		return v, nil
	}
	return srp.FakeVerifier([]byte("0123456789abcdef0123456789abcdef"), name, srp.AbsoluteMinIterations)
}

// TestASignUpMakesTheAccountOnlyWithTheHostsCode: closed sign-ups and a wrong code are refused and make nothing, the
// right code makes the account the launcher then signs in to, and a second sign-up of the name is told it is taken.
func TestASignUpMakesTheAccountOnlyWithTheHostsCode(t *testing.T) {
	u := &testSignUps{made: map[string]srp.Verifier{}}
	content := make(chan [32]byte, 2)
	s, err := NewServer(Config{
		Records: u, SignUps: u, Welcome: func(string, string) Welcome { return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730"} },
		Channel: func(_ string, ch *Channel) { content <- ch.PackageID() }, FailuresToLock: 100,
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
	defer func() { cancel(); <-served }()
	addr := l.Addr().String()
	password := []byte("hunter2")
	v, err := srp.NewVerifier(rand.Reader, "Tester", password, srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	try := func(code string) error {
		ctx, done := context.WithTimeout(ctx, 20*time.Second)
		defer done()
		return SignUp(ctx, addr, "Tester", v, code)
	}

	if err := try("open sesame"); !errors.Is(err, ErrSignUpRefused) {
		t.Fatalf("closed sign-ups: %v, want ErrSignUpRefused", err)
	}
	u.mu.Lock()
	u.code = "open sesame"
	u.mu.Unlock()
	if err := try("wrong"); !errors.Is(err, ErrSignUpRefused) {
		t.Fatalf("a wrong code: %v, want ErrSignUpRefused", err)
	}
	if u.calls != 0 {
		t.Fatalf("refused sign-ups reached Create %d times", u.calls)
	}
	if err := try("open sesame"); err != nil {
		t.Fatalf("the right code: %v", err)
	}
	if err := try("open sesame"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("the name again: %v, want ErrNameTaken", err)
	}
	if err := SignUp(ctx, addr, "Badword", v, "open sesame"); !errors.Is(err, ErrNameNotAllowed) {
		t.Fatalf("a name that is not allowed: %v, want ErrNameNotAllowed", err)
	}
	sess, err := SignIn(ctx, addr, "Tester", password, WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations)))
	if err != nil {
		t.Fatalf("signing in to the account made: %v", err)
	}
	if sess.Welcome.Lobby != "192.0.2.1:13724" {
		t.Fatalf("welcome %+v", sess.Welcome)
	}
	for _, want := range [][32]byte{{}, {0x42}} {
		conn, err := sess.ChannelWithPackageID(ctx, want)
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
		select {
		case got := <-content:
			if got != want {
				t.Fatalf("content ID %x, want %x", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("server did not accept the authenticated content ID")
		}
	}
}
