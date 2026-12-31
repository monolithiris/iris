// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"openwatch/internal/logx"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
)

// TestAFailedJoinSignsUpWithTheCodeAndThePasswordAgain: the player types the code and the same password, the sign-up
// carries the code and a verifier of that password, and the sign-in follows; no code, or another password, makes nothing.
func TestAFailedJoinSignsUpWithTheCodeAndThePasswordAgain(t *testing.T) {
	oldRead, oldUp, oldIn := readPassword, signUp, signIn
	defer func() { readPassword, signUp, signIn = oldRead, oldUp, oldIn }()
	opts := joinOptions{server: "192.0.2.1:13726", account: "Tester"}
	for _, c := range []struct {
		name    string
		typed   []string
		signsUp bool
	}{
		{"code and same password", []string{"open sesame", "hunter2"}, true},
		{"no code", []string{}, false},
		{"another password", []string{"open sesame", "hunter3"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			typed := c.typed
			readPassword = func(string, bool, io.Reader, io.Writer) ([]byte, error) {
				if len(typed) == 0 {
					return nil, errors.New("no password was given")
				}
				line := typed[0]
				typed = typed[1:]
				return []byte(line), nil
			}
			var gotCode string
			signUp = func(_ context.Context, _, account string, v srp.Verifier, code string) error {
				gotCode = code
				if account != "Tester" || len(v.V) == 0 {
					t.Errorf("sign-up of %q with verifier of %d bytes", account, len(v.V))
				}
				return nil
			}
			signedIn := false
			signIn = func(context.Context, string, string, []byte, ...signon.ClientOption) (*signon.Session, error) {
				signedIn = true
				return &signon.Session{}, nil
			}
			_, err := signUpAndIn(context.Background(), opts, []byte("hunter2"), signon.WithPackageID([32]byte{}), nil, io.Discard, logx.New(io.Discard))
			if c.signsUp {
				if err != nil || gotCode != "open sesame" || !signedIn {
					t.Fatalf("err %v, code %q, signed in %v", err, gotCode, signedIn)
				}
				return
			}
			if err == nil || gotCode != "" || signedIn {
				t.Fatalf("err %v, code %q, signed in %v: want nothing made", err, gotCode, signedIn)
			}
		})
	}
}

// Catches: a name no server takes sent to sign up, whose refusal reads as a wrong code (live 2026-11-27: "Mudkip!!!").
// The player is told what is wrong with the name and asked for no code.
func TestAJoinWithABadNameAsksForNoCode(t *testing.T) {
	oldRead, oldUp := readPassword, signUp
	defer func() { readPassword, signUp = oldRead, oldUp }()
	readPassword = func(string, bool, io.Reader, io.Writer) ([]byte, error) {
		t.Fatal("asked for a code or password")
		return nil, nil
	}
	signUp = func(context.Context, string, string, srp.Verifier, string) error {
		t.Fatal("sent a sign-up")
		return nil
	}
	var out strings.Builder
	opts := joinOptions{server: "192.0.2.1:13726", account: "Mudkip!!!"}
	_, err := signUpAndIn(context.Background(), opts, []byte("hunter2"), signon.WithPackageID([32]byte{}), nil, &out, logx.New(io.Discard))
	if !errors.Is(err, signon.ErrSignInFailed) || !strings.Contains(out.String(), "cannot be a new account name") {
		t.Fatalf("err %v, told %q: want the sign-in's refusal and the name's problem", err, out.String())
	}
}

// Catches: a name an account made before the account-handle rule keeps ("TestLongNameAccount1", "Jeff-6691") stopped in the
// launcher, so a profile the host kept without its password can never take one again. The name goes on to the server,
// and its refusal tells the player the name may be the reason, not only the code.
func TestAnOldFormNameStillAsksTheServer(t *testing.T) {
	oldRead, oldUp, oldIn := readPassword, signUp, signIn
	defer func() { readPassword, signUp, signIn = oldRead, oldUp, oldIn }()
	signIn = func(context.Context, string, string, []byte, ...signon.ClientOption) (*signon.Session, error) {
		return &signon.Session{}, nil
	}
	for _, c := range []struct {
		account string
		refused error
	}{
		{"TestLongNameAccount1", nil},
		{"Jeff-6691", signon.ErrSignUpRefused},
	} {
		t.Run(c.account, func(t *testing.T) {
			typed := []string{"open sesame", "hunter2"}
			readPassword = func(string, bool, io.Reader, io.Writer) ([]byte, error) {
				line := typed[0]
				typed = typed[1:]
				return []byte(line), nil
			}
			sent := false
			signUp = func(context.Context, string, string, srp.Verifier, string) error {
				sent = true
				return c.refused
			}
			var out, log strings.Builder
			opts := joinOptions{server: "192.0.2.1:13726", account: c.account}
			_, err := signUpAndIn(context.Background(), opts, []byte("hunter2"), signon.WithPackageID([32]byte{}), nil, &out, logx.New(&log))
			if !sent || !strings.Contains(out.String(), "only an account made before that rule") {
				t.Fatalf("sent %v, told %q: want the sign-up sent and the name's rule noted", sent, out.String())
			}
			if c.refused == nil && err != nil {
				t.Fatalf("the sign-up of an old name fails: %v", err)
			}
			if c.refused != nil && (!errors.Is(err, signon.ErrSignInFailed) || !strings.Contains(log.String(), "not 3 to 12 letters")) {
				t.Fatalf("err %v, logged %q: want the refusal to name the name's rule", err, log.String())
			}
		})
	}
}
