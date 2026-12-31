// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/srp"
)

func integrityServer(t *testing.T, addr string, disc *IntegrityDisclosure, onChannel func(*Channel)) (s *Server, at string, stop func()) {
	t.Helper()
	u := &testSignUps{made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "Tester", []byte("hunter2"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["Tester"] = v
	s, err = NewServer(Config{
		Records: u,
		Welcome: func(string, string) Welcome {
			return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730", Name: "integrity-test"}
		},
		Channel: func(_ string, ch *Channel) {
			if onChannel != nil {
				onChannel(ch)
			}
			_, _ = io.Copy(ch, ch)
		},
		Integrity:      disc,
		FailuresToLock: 100,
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
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, l) }()
	return s, l.Addr().String(), func() { cancel(); <-served }
}

func TestIntegrityDisclosureDigestAndWelcomeHelper(t *testing.T) {
	d1 := &IntegrityDisclosure{
		Version:       IntegrityDisclosureVersion,
		Mode:          "log",
		Scope:         IntegrityScope{Modules: true, FileCompare: true, MemoryChecks: true, Attestation: true},
		PollSeconds:   60,
		RetentionDays: 30,
	}
	d2 := &IntegrityDisclosure{
		Version:       IntegrityDisclosureVersion,
		Mode:          "log",
		Scope:         IntegrityScope{Modules: true, FileCompare: true, MemoryChecks: true, Attestation: true},
		PollSeconds:   30, // PollSeconds and PolicyHash do not change the consent digest
		RetentionDays: 30,
		PolicyHash:    strings.Repeat("a", 64),
	}
	if d1.ComputeDigest() == "" || len(d1.ComputeDigest()) != 64 {
		t.Fatalf("unexpected digest %q", d1.ComputeDigest())
	}
	if d1.ComputeDigest() != d2.ComputeDigest() {
		t.Fatalf("digest changed on non-digest fields: %q vs %q", d1.ComputeDigest(), d2.ComputeDigest())
	}
	d3 := *d1
	d3.Scope.Handles = true
	if d3.ComputeDigest() == d1.ComputeDigest() {
		t.Fatal("adding Handles scope did not change digest")
	}
	d4 := *d1
	d4.Mode = "enforce"
	if d4.ComputeDigest() == d1.ComputeDigest() {
		t.Fatal("changing Mode did not change digest")
	}

	if (Welcome{}).RequiresIntegrityConsent() {
		t.Fatal("empty welcome should not require consent")
	}
	if (Welcome{Integrity: &IntegrityDisclosure{Mode: "off"}}).RequiresIntegrityConsent() {
		t.Fatal("mode off should not require consent")
	}
	if !(Welcome{Integrity: d1}).RequiresIntegrityConsent() {
		t.Fatal("mode log should require consent")
	}
}

func TestIntegrityConsentGatesChannelsAndVerifiesMACAndDigest(t *testing.T) {
	disc := &IntegrityDisclosure{
		Version:       IntegrityDisclosureVersion,
		Mode:          "enforce",
		Scope:         IntegrityScope{Modules: true, FileCompare: true, MemoryChecks: true, Attestation: true, WindowHashes: true},
		PollSeconds:   60,
		RetentionDays: 30,
	}
	var mu sync.Mutex
	var gotDigest, gotDLL string
	srv, addr, stop := integrityServer(t, "", disc, func(ch *Channel) {
		mu.Lock()
		gotDigest, gotDLL = ch.ConsentDigest(), ch.OwnDLLSHA256()
		mu.Unlock()
	})
	defer stop()

	sess := signInTester(t, addr)
	if !sess.Welcome.RequiresIntegrityConsent() || sess.Welcome.Integrity == nil {
		t.Fatalf("welcome missing integrity disclosure: %+v", sess.Welcome)
	}
	wantDigest := disc.ComputeDigest()
	if sess.Welcome.Integrity.Digest != wantDigest {
		t.Fatalf("welcome digest = %q, want %q", sess.Welcome.Integrity.Digest, wantDigest)
	}

	ctx := context.Background()
	// Opening a channel before consent must fail with ErrIntegrityConsentRequired.
	if err := echo(t, sess); err == nil || !errors.Is(err, ErrChannelRefused) || !errors.Is(err, ErrIntegrityConsentRequired) ||
		!strings.Contains(err.Error(), "integrity consent required for current server policy") {
		t.Fatalf("channel before consent: %v, want ErrIntegrityConsentRequired", err)
	}

	// Wrong digest is refused.
	if err := sess.SendIntegrityConsent(ctx, IntegrityConsent{Digest: strings.Repeat("0", 64)}); !errors.Is(err, ErrIntegrityConsentRefused) {
		t.Fatalf("wrong digest: %v, want ErrIntegrityConsentRefused", err)
	}

	// Forged MAC (wrong key) is refused.
	forged := &Session{Welcome: sess.Welcome, addr: addr, id: sess.id, key: bytes.Repeat([]byte{9}, 32), transcript: sess.transcript}
	if err := forged.SendIntegrityConsent(ctx, IntegrityConsent{Digest: wantDigest}); !errors.Is(err, ErrIntegrityConsentRefused) {
		t.Fatalf("forged MAC: %v, want ErrIntegrityConsentRefused", err)
	}

	// Invalid own_dll_sha256 format is refused.
	if err := sess.SendIntegrityConsent(ctx, IntegrityConsent{Digest: wantDigest, OwnDLLSHA256: "not-a-sha"}); !errors.Is(err, ErrIntegrityConsentRefused) {
		t.Fatalf("bad dll hash: %v, want ErrIntegrityConsentRefused", err)
	}

	// Valid signed consent succeeds and unlocks channel opening with metadata exposed.
	dllHash := strings.Repeat("ab", 32)
	if err := sess.SendIntegrityConsent(ctx, IntegrityConsent{
		Digest:         wantDigest,
		CleanInstallOK: true,
		LauncherCommit: "test123",
		OwnDLLSHA256:   strings.ToUpper(dllHash),
	}); err != nil {
		t.Fatalf("SendIntegrityConsent: %v", err)
	}
	if d, h, ok := srv.IntegrityConsent("Tester"); !ok || d != wantDigest || h != dllHash {
		t.Fatalf("server IntegrityConsent = (%q, %q, %v), want (%q, %q, true)", d, h, ok, wantDigest, dllHash)
	}
	if err := echo(t, sess); err != nil {
		t.Fatalf("channel after consent: %v", err)
	}
	mu.Lock()
	if gotDigest != wantDigest || gotDLL != dllHash {
		t.Fatalf("channel metadata = (%q, %q), want (%q, %q)", gotDigest, gotDLL, wantDigest, dllHash)
	}
	mu.Unlock()

	// Policy rotation invalidates old consent until launcher consents to the new digest.
	rotated := *disc
	rotated.Scope.Handles = true
	rotated.Digest = rotated.ComputeDigest()
	srv.SetIntegrity(&rotated)
	if err := echo(t, sess); !errors.Is(err, ErrChannelRefused) {
		t.Fatalf("channel after policy rotation: %v, want ErrChannelRefused", err)
	}
	if err := sess.SendIntegrityConsent(ctx, IntegrityConsent{Digest: rotated.Digest}); err != nil {
		t.Fatalf("re-consent after policy rotation: %v", err)
	}
	if err := echo(t, sess); err != nil {
		t.Fatalf("channel after re-consent: %v", err)
	}
}

func TestIntegrityConsentPersistsAcrossKeepAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signon_sessions.json")
	disc := &IntegrityDisclosure{
		Version:       IntegrityDisclosureVersion,
		Mode:          "log",
		Scope:         IntegrityScope{Modules: true, MemoryChecks: true, Attestation: true},
		RetentionDays: 30,
	}
	disc.Digest = disc.ComputeDigest()

	first, addr, stop := integrityServer(t, "", disc, nil)
	sess := signInTester(t, addr)
	dllHash := strings.Repeat("cd", 32)
	if err := sess.SendIntegrityConsent(context.Background(), IntegrityConsent{Digest: disc.Digest, OwnDLLSHA256: dllHash}); err != nil {
		t.Fatal(err)
	}
	stop()
	if n, err := first.Keep(path); err != nil || n != 1 {
		t.Fatalf("Keep: %d, %v", n, err)
	}

	// Restore with same policy: consent persists and channel opens immediately.
	second, _, stop2 := integrityServer(t, addr, disc, nil)
	if n, err := second.Restore(path); err != nil || n != 1 {
		stop2()
		t.Fatalf("Restore: %d, %v", n, err)
	}
	if d, h, ok := second.IntegrityConsent("Tester"); !ok || d != disc.Digest || h != dllHash {
		stop2()
		t.Fatalf("restored consent = (%q, %q, %v)", d, h, ok)
	}
	if err := echo(t, sess); err != nil {
		stop2()
		t.Fatalf("channel after restore with same policy: %v", err)
	}
	stop2()

	// Keep again and restore under a changed policy: old consent digest must be rejected.
	if n, err := second.Keep(path); err != nil || n != 1 {
		t.Fatalf("second Keep: %d, %v", n, err)
	}
	changed := *disc
	changed.Mode = "enforce"
	changed.Digest = changed.ComputeDigest()
	third, _, stop3 := integrityServer(t, addr, &changed, nil)
	defer stop3()
	if n, err := third.Restore(path); err != nil || n != 1 {
		t.Fatalf("third Restore: %d, %v", n, err)
	}
	if err := echo(t, sess); !errors.Is(err, ErrChannelRefused) {
		t.Fatalf("channel after restore with changed policy: %v, want ErrChannelRefused", err)
	}
}

func TestIntegrityDisclosureValidationAndStaleServerConsent(t *testing.T) {
	valid := &IntegrityDisclosure{
		Version:       IntegrityDisclosureVersion,
		Mode:          "log",
		Scope:         IntegrityScope{Modules: true, MemoryChecks: true},
		RetentionDays: 30,
	}
	valid.Digest = valid.ComputeDigest()
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid disclosure failed Validate: %v", err)
	}

	// Forged digest (e.g., server hides Handles=true behind a benign digest) must be rejected.
	forged := *valid
	forged.Scope.Handles = true
	if err := forged.Validate(); err == nil {
		t.Fatal("forged disclosure digest passed Validate")
	}
	badMode := *valid
	badMode.Mode = "silent"
	badMode.Digest = badMode.ComputeDigest()
	if err := badMode.Validate(); err == nil {
		t.Fatal("invalid mode passed Validate")
	}
	badVersion := *valid
	badVersion.Version = 2
	badVersion.Digest = badVersion.ComputeDigest()
	if err := badVersion.Validate(); err == nil {
		t.Fatal("invalid version passed Validate")
	}

	// Live SignIn must reject a server whose Welcome advertises a tampered IntegrityDisclosure digest.
	_, addr, stop := integrityServer(t, "", &forged, nil)
	defer stop()
	if _, err := SignIn(context.Background(), addr, "Tester", []byte("secret-pass"),
		WithSRP(srp.WithMinIterations(srp.AbsoluteMinIterations))); err == nil {
		t.Fatal("SignIn accepted a server Welcome with a forged Integrity.Digest")
	}

	// Server.IntegrityConsent must return false after policy rotates away from consented digest.
	srv, addr2, stop2 := integrityServer(t, "", valid, nil)
	defer stop2()
	sess := signInTester(t, addr2)
	if err := sess.SendIntegrityConsent(context.Background(), IntegrityConsent{Digest: valid.Digest}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := srv.IntegrityConsent("Tester"); !ok {
		t.Fatal("expected active consent before rotation")
	}
	rotated := *valid
	rotated.Scope.WindowHashes = true
	rotated.Digest = rotated.ComputeDigest()
	srv.SetIntegrity(&rotated)
	if d, _, ok := srv.IntegrityConsent("Tester"); ok || d != "" {
		t.Fatalf("stale consent returned after policy rotation: (%q, %v)", d, ok)
	}
}
