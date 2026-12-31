// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openwatch/internal/signon"
)

func TestIntegrityConsentStoreRoundTripAndRevoke(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := integrityConsentPath(dir)

	store, err := loadIntegrityConsents(path)
	if err != nil {
		t.Fatalf("load missing store: %v", err)
	}
	if len(store.list()) != 0 {
		t.Fatalf("empty store has %d entries", len(store.list()))
	}

	d1 := signon.IntegrityDisclosure{
		Version: 1,
		Mode:    "enforce",
		Digest:  strings.Repeat("ab", 32),
	}
	at := time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	store.accept("Example.ORG", d1, at)
	if err := store.save(path); err != nil {
		t.Fatalf("save store: %v", err)
	}

	reloaded, err := loadIntegrityConsents(path)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	if !reloaded.hasConsent("example.org:13726", d1.Digest) {
		t.Fatal("normalized server consent did not match after reload")
	}
	if reloaded.hasConsent("example.org:13726", strings.Repeat("cd", 32)) {
		t.Fatal("changed digest must invalidate prior consent")
	}
	entries := reloaded.list()
	if len(entries) != 1 || entries[0].Server != "example.org:13726" || entries[0].Record.Mode != "enforce" {
		t.Fatalf("unexpected entries: %+v", entries)
	}

	if !reloaded.revoke("EXAMPLE.ORG:13726") {
		t.Fatal("revoke returned false for stored server")
	}
	if err := reloaded.save(path); err != nil {
		t.Fatalf("save after revoke: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected empty consent file to be removed, stat err = %v", err)
	}
}

func TestReadFileSHA256(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "openwatch.dll")
	payload := []byte("cleanroom-test-dll-bytes")
	if err := os.WriteFile(p, payload, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFileSHA256(p)
	if err != nil {
		t.Fatalf("ReadFileSHA256: %v", err)
	}
	sum := sha256.Sum256(payload)
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("SHA256 = %q, want %q", got, want)
	}
}

func TestDescribeIntegrityScopeListsOnlyActiveChecksAndHighlightsElevated(t *testing.T) {
	t.Parallel()
	basic := signon.IntegrityDisclosure{
		Version:     1,
		Mode:        "log",
		PollSeconds: 60,
		Digest:      strings.Repeat("1", 64),
		Scope: signon.IntegrityScope{
			CleanInstall: true,
			Modules:      true,
			Attestation:  true,
		},
	}
	items := describeIntegrityScope(basic.Scope)
	if len(items) != 3 {
		t.Fatalf("basic scope items = %d, want 3", len(items))
	}
	if hasElevatedIntegrityScope(basic.Scope) {
		t.Fatal("basic in-process scope reported elevated")
	}
	text := formatIntegrityDisclosure("play.example:13726", basic)
	if strings.Contains(text, "WARNING") || strings.Contains(text, "handle scan") || strings.Contains(text, "window title") {
		t.Fatalf("basic scope summary must omit inactive elevated checks:\n%s", text)
	}

	elevated := signon.IntegrityDisclosure{
		Version:       1,
		Mode:          "enforce",
		PollSeconds:   45,
		RetentionDays: 14,
		Digest:        strings.Repeat("2", 64),
		Scope: signon.IntegrityScope{
			Modules:      true,
			Handles:      true,
			WindowHashes: true,
		},
	}
	if !hasElevatedIntegrityScope(elevated.Scope) {
		t.Fatal("elevated scope with Handles/WindowHashes not detected")
	}
	elevText := formatIntegrityDisclosure("play.example:13726", elevated)
	if !strings.Contains(elevText, "WARNING") || !strings.Contains(elevText, "hashed locally") || !strings.Contains(elevText, "never sent in plaintext") {
		t.Fatalf("elevated scope summary missing required warnings:\n%s", elevText)
	}
}

func TestMatchIntegrityDigestFlag(t *testing.T) {
	t.Parallel()
	digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if !matchIntegrityDigestFlag(digest, digest) {
		t.Fatal("exact digest should match")
	}
	if !matchIntegrityDigestFlag("0123456789AB", digest) {
		t.Fatal("12-char case-insensitive prefix should match")
	}
	if matchIntegrityDigestFlag("0123456789a", digest) {
		t.Fatal("11-char prefix must be rejected as too short")
	}
	if matchIntegrityDigestFlag("yes", digest) {
		t.Fatal("'yes' must not match as a digest")
	}
	if matchIntegrityDigestFlag("ffffffffffff", digest) {
		t.Fatal("mismatched prefix must not match")
	}
}
