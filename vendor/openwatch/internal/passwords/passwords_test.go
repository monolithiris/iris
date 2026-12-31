// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package passwords

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// newStore is a store in a folder of the test's own with one account, Ana, whose verifier it returns.
func newStore(t *testing.T) (*Store, string, srp.Verifier) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "passwords.json")
	s, err := Open(path, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	v, err := srp.NewVerifier(rand.Reader, "Ana", []byte("correct horse"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetVerifier("Ana", v); err != nil {
		t.Fatal(err)
	}
	return s, path, v
}

// ownRecord reports whether the sign-in's first reply for the name is its own record, not a fake one.
func ownRecord(t *testing.T, s *Store, name string, own srp.Verifier) bool {
	t.Helper()
	got, err := s.FirstReply(name)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(got.V, own.V)
}

// A suspension holds until its time, for every spelling of the name, and is kept in the file with its reason; once its
// time is over the account signs in again with nothing changed.
func TestASuspensionHoldsUntilItsTimeAndIsKept(t *testing.T) {
	s, path, own := newStore(t)
	now := time.Now()
	until := now.Add(7 * 24 * time.Hour)
	if err := s.SetSuspended("Ana", until, "spam"); err != nil {
		t.Fatal(err)
	}
	if !ownRecord(t, s, "Ana", own) {
		t.Error("a suspended account does not get its own record at the sign-in: its right password would fail at the proof")
	}
	reopened, err := Open(path, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	got, held := reopened.SanctionAnySpelling(" ana ", now)
	if !held || got.Banned || got.Reason != "spam" || !got.Until.Equal(until.UTC().Truncate(time.Second)) {
		t.Fatalf("after a restart: %+v held %v, want the suspension until %v", got, held, until)
	}
	if _, held := reopened.Sanction("Ana", until.Add(time.Second)); held {
		t.Error("the suspension holds after its time")
	}
	if err := s.SetSuspended("Ana", now.Add(-time.Minute), "over"); err != nil {
		t.Fatal(err)
	}
	if !ownRecord(t, s, "Ana", own) {
		t.Error("an account whose suspension is over does not get its own record")
	}
	if err := s.SetSuspended("Ana", time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte("suspended_until")) || bytes.Contains(raw, []byte("reason")) {
		t.Errorf("a lifted suspension stays in the file:\n%s", raw)
	}
	if err := s.SetSuspended("Bob", until, ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("a name with no record: %v, want ErrUnknown", err)
	}
}

// A ban replaces a suspension and takes its reason; a banned account cannot be suspended, and lifting the ban lifts its
// reason. A reason too long for the file is refused before anything changes.
func TestABanReplacesASuspension(t *testing.T) {
	s, _, own := newStore(t)
	now := time.Now()
	if err := s.SetSuspended("Ana", now.Add(time.Hour), "spam"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBanned("Ana", true, "cheats"); err != nil {
		t.Fatal(err)
	}
	if got, held := s.Sanction("Ana", now); !held || !got.Banned || got.Reason != "cheats" || !got.Until.IsZero() {
		t.Fatalf("after the ban: %+v held %v", got, held)
	}
	if err := s.SetSuspended("Ana", now.Add(time.Hour), "spam"); !errors.Is(err, ErrBanned) {
		t.Errorf("a suspension of a banned account: %v, want ErrBanned", err)
	}
	if err := s.SetBanned("Ana", false, ""); err != nil {
		t.Fatal(err)
	}
	if got, held := s.Sanction("Ana", now); held {
		t.Errorf("after the unban: %+v", got)
	}
	if !ownRecord(t, s, "Ana", own) {
		t.Error("an unbanned account does not get its own record")
	}
	if err := s.SetBanned("Ana", true, strings.Repeat("x", MaxReasonLen+1)); err == nil || s.Banned("Ana") {
		t.Errorf("a reason past %d bytes: %v, banned %v", MaxReasonLen, err, s.Banned("Ana"))
	}
}

// An admin is one under any spelling of its name, until the act is taken back.
func TestAnAdminIsOneInAnySpelling(t *testing.T) {
	s, _, _ := newStore(t)
	for _, admin := range []bool{true, false} {
		if err := s.SetAdmin("Ana", admin); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]bool{"Ana": admin, "ANA": admin, " ana ": admin, "Anna": false, "": false} {
			if got := s.AdminAnySpelling(name); got != want {
				t.Errorf("%q with Ana's admin %v: %v, want %v", name, admin, got, want)
			}
		}
	}
}

// A file a server before suspensions wrote, without suspended_until and reason, reads as before.
func TestAFileWithoutSuspensionsReads(t *testing.T) {
	s, path, _ := newStore(t)
	if err := s.SetBanned("Ana", true, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("suspended_until")) || bytes.Contains(raw, []byte("reason")) {
		t.Fatalf("a ban without a reason writes the new keys:\n%s", raw)
	}
	reopened, err := Open(path, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if got, held := reopened.Sanction("Ana", time.Now()); !held || !got.Banned || got.Reason != "" {
		t.Errorf("%+v held %v, want the ban", got, held)
	}
}

// A ban or a suspension changes nothing of the sign-in's first reply (D46): the account's own record, so the right
// password passes the proof and its game's logon is refused, and a wrong one fails at the proof as for every name. An
// unknown name gets the fake, with the shape of a record.
func TestASanctionedAccountGetsItsOwnRecord(t *testing.T) {
	s, _, own := newStore(t)
	before, err := s.FirstReply("Ana")
	if err != nil {
		t.Fatal(err)
	}
	same := func(when string) {
		t.Helper()
		got, err := s.FirstReply("Ana")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Salt, before.Salt) || !bytes.Equal(got.V, own.V) || got.Iterations != before.Iterations {
			t.Errorf("%s: the first reply differs from the one before the sanction", when)
		}
	}
	if err := s.SetSuspended("Ana", time.Now().Add(time.Hour), "spam"); err != nil {
		t.Fatal(err)
	}
	same("suspended")
	if err := s.SetBanned("Ana", true, "cheats"); err != nil {
		t.Fatal(err)
	}
	same("banned")
	fake, err := s.FirstReply("Bob")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(fake.V, own.V) || len(fake.V) != len(own.V) || fake.Iterations != own.Iterations {
		t.Errorf("an unknown name's reply is not a fake of a record's shape: %d bytes, %d iterations", len(fake.V), fake.Iterations)
	}
}
