// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/admin"
	"openwatch/internal/audit"
	"openwatch/internal/lobby"
	"openwatch/internal/logx"
	"openwatch/internal/passwords"
	"openwatch/internal/signin"
	"openwatch/internal/signon"
	"openwatch/internal/srp"
	"openwatch/internal/switches"
)

// signUpServer is a Server with the password records, the audit log and the accounts a sign-up uses, in a temp folder.
func signUpServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	store, err := passwords.Open(filepath.Join(dir, "passwords.json"), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	l, err := audit.Open(filepath.Join(dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	registry, err := accounts.NewRegistry(filepath.Join(dir, "profiles"), filepath.Join(dir, "no-template"), nil)
	if err != nil {
		t.Fatal(err)
	}
	log := logx.New(io.Discard)
	return &Server{
		security: &security{passwords: store, audit: l, headFile: filepath.Join(dir, "audit.head"), log: log},
		lobby:    &lobby.Server{Accounts: registry},
		log:      log,
	}
}

// A player signs up with a name a retail BattleTag could have: 3 to 12 letters and digits, starting with a letter.
func TestASignUpTakesOnlyABattleTagName(t *testing.T) {
	u := &signUps{srv: signUpServer(t)}
	v, err := srp.NewVerifier(rand.Reader, "x", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Ana", "Tracer", "Génjimain", "ZeRgRuSh", "Mercy2", "abcdefghijkl"} {
		if err := u.Create(name, v); err != nil {
			t.Errorf("%q is refused: %v", name, err)
		}
	}
	for _, name := range []string{"ab", "abcdefghijklm", "TestLongNameAccount1", "two words", "2fast", "Jeff-6691", "Jeff_6691", "Jeff!", "\u3164\u3164\u3164", "Je\u0640ff", "\uFF21bc"} {
		if err := u.Create(name, v); err == nil {
			t.Errorf("%q is made an account", name)
		}
	}
}

// Catches: an account with a slur or a curse word as its name made at a sign-up, or refused with no word why (#744).
func TestASignUpWithABadWordInTheNameIsToldSo(t *testing.T) {
	srv := signUpServer(t)
	u := &signUps{srv: srv}
	v, err := srp.NewVerifier(rand.Reader, "x", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Fuckface", "xXN1ggaXx"} {
		if err := u.Create(name, v); !errors.Is(err, signon.ErrNameNotAllowed) {
			t.Errorf("%q: %v, want ErrNameNotAllowed", name, err)
		}
		if len(srv.security.passwords.Spellings(name)) > 0 {
			t.Errorf("%q has an account", name)
		}
	}
	// A profile from before the rule, kept when its password record went, can be given a password again.
	if _, err := srv.lobby.Accounts.Get("Fuckface"); err != nil {
		t.Fatal(err)
	}
	if err := u.Create("fuckface", v); err != nil {
		t.Errorf("the saved profile takes no password: %v", err)
	}
}

// A profile saved from before the rule, kept when its password record went, takes a password again under its old name;
// a taken old name is still told it is taken.
func TestAnOldProfileWithoutAPasswordCanSignUpAgain(t *testing.T) {
	srv := signUpServer(t)
	u := &signUps{srv: srv}
	v, err := srp.NewVerifier(rand.Reader, "x", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.lobby.Accounts.Get("TestLongNameAccount1"); err != nil {
		t.Fatal(err)
	}
	if err := u.Create("TestLongNameAccount1", v); err != nil {
		t.Fatalf("the old profile takes no password: %v", err)
	}
	if err := u.Create("testlongnameaccount1", v); !errors.Is(err, signon.ErrNameTaken) {
		t.Errorf("a taken old name is told %v, not that it is taken", err)
	}
}

func TestPasswordSpellingsPreventDuplicateAccountCreationAndShareAdminCheck(t *testing.T) {
	srv := signUpServer(t)
	srv.switches = switches.New([]string{SignUpSwitch})
	srv.store = signin.New(signin.Config{})
	dir := filepath.Dir(srv.security.headFile)
	as := admin.NewServer(admin.Config{Dir: dir, Log: srv.log})
	srv.registerActs(as)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done, err := as.Start(ctx, l)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); <-done }()

	v, err := srp.NewVerifier(rand.Reader, "Alice", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	vArgs := func(name string) map[string]string {
		return map[string]string{
			"name":       name,
			"new":        "1",
			"salt":       hex.EncodeToString(v.Salt),
			"verifier":   hex.EncodeToString(v.V),
			"iterations": strconv.Itoa(int(v.Iterations)),
		}
	}
	if _, err := admin.Call(dir, "account.set", vArgs("Alice")); err != nil {
		t.Fatalf("account.set Alice failed: %v", err)
	}
	if _, err := admin.Call(dir, "account.set", vArgs("alice")); err == nil {
		t.Fatal("account.set allowed duplicate case-variant spelling alice")
	}
	if _, err := admin.Call(dir, "account.set", vArgs(" Bob ")); err == nil {
		t.Fatal("account.set allowed leading/trailing spaces")
	}
	if _, err := admin.Call(dir, "account.delete", map[string]string{"name": "alice"}); err == nil {
		t.Fatal("account.delete with wrong case succeeded instead of returning ErrUnknown")
	}
	if _, err := admin.Call(dir, "account.admin", map[string]string{"name": "Alice", "on": "true"}); err != nil {
		t.Fatalf("account.admin failed: %v", err)
	}
	// Wire the same ChatCommands rule as serve.go and verify case-variant lookup inherits admin.
	srv.lobby.ChatCommands = func(a *accounts.Account) bool {
		if srv.security.passwords.Admin(a.Name) {
			return true
		}
		for _, sp := range srv.security.passwords.Spellings(a.Name) {
			if srv.security.passwords.Admin(sp) {
				return true
			}
		}
		return false
	}
	if !srv.lobby.ChatCommands(&accounts.Account{Name: "alice"}) {
		t.Fatal("ChatCommands did not grant admin to case-variant spelling")
	}
}
