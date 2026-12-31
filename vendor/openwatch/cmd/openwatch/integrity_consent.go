// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/fileutil"
	"openwatch/internal/signon"
	"openwatch/internal/sshtunnel"
)

const (
	integrityConsentFileName = "integrity-consent.json"
	minIntegrityDigestPrefix = 12
)

// integrityConsentRecord stores explicit player consent for one server's
// integrity disclosure digest. Any change in server scope produces a new
// digest and requires renewed consent.
type integrityConsentRecord struct {
	Digest     string    `json:"digest"`
	Mode       string    `json:"mode"`
	AcceptedAt time.Time `json:"accepted_at"`
}

type integrityConsentEntry struct {
	Server string
	Record integrityConsentRecord
}

type integrityConsentFile struct {
	Version int                               `json:"version"`
	Servers map[string]integrityConsentRecord `json:"servers"`
}

type integrityConsentStore struct {
	records map[string]integrityConsentRecord
}

func integrityConsentPath(base string) string {
	return filepath.Join(base, integrityConsentFileName)
}

func normalizeConsentServer(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if s, ok, err := sshtunnel.Parse(trimmed); ok && err == nil {
		return s.String()
	}
	if !strings.Contains(trimmed, ":") {
		trimmed = net.JoinHostPort(trimmed, strconv.Itoa(signon.DefaultPort))
	}
	if host, port, err := net.SplitHostPort(trimmed); err == nil && host != "" && port != "" {
		return net.JoinHostPort(strings.ToLower(host), port)
	}
	return strings.ToLower(trimmed)
}

func newIntegrityConsentStore() *integrityConsentStore {
	return &integrityConsentStore{records: make(map[string]integrityConsentRecord)}
}

func loadIntegrityConsents(path string) (*integrityConsentStore, error) {
	store := newIntegrityConsentStore()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return store, err
	}
	var wrapped integrityConsentFile
	if err := json.Unmarshal(raw, &wrapped); err == nil && wrapped.Servers != nil {
		for addr, rec := range wrapped.Servers {
			store.putNormalized(addr, rec)
		}
		return store, nil
	}
	var flat map[string]integrityConsentRecord
	if err := json.Unmarshal(raw, &flat); err != nil {
		return store, err
	}
	for addr, rec := range flat {
		store.putNormalized(addr, rec)
	}
	return store, nil
}

func (s *integrityConsentStore) putNormalized(server string, rec integrityConsentRecord) {
	key := normalizeConsentServer(server)
	digest := strings.ToLower(strings.TrimSpace(rec.Digest))
	if key == "" || digest == "" {
		return
	}
	rec.Digest = digest
	rec.Mode = strings.TrimSpace(rec.Mode)
	s.records[key] = rec
}

func (s *integrityConsentStore) save(path string) error {
	if s == nil || len(s.records) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	payload := integrityConsentFile{
		Version: 1,
		Servers: s.records,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return fileutil.WriteAtomic(path, raw, 0600)
}

func (s *integrityConsentStore) hasConsent(server, digest string) bool {
	if s == nil {
		return false
	}
	digest = strings.ToLower(strings.TrimSpace(digest))
	if digest == "" {
		return false
	}
	rec, ok := s.records[normalizeConsentServer(server)]
	return ok && rec.Digest != "" && rec.Digest == digest
}

func (s *integrityConsentStore) get(server string) (integrityConsentRecord, bool) {
	if s == nil {
		return integrityConsentRecord{}, false
	}
	rec, ok := s.records[normalizeConsentServer(server)]
	return rec, ok
}

func (s *integrityConsentStore) accept(server string, d signon.IntegrityDisclosure, at time.Time) {
	if s == nil {
		return
	}
	if s.records == nil {
		s.records = make(map[string]integrityConsentRecord)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	s.putNormalized(server, integrityConsentRecord{
		Digest:     d.Digest,
		Mode:       d.Mode,
		AcceptedAt: at.UTC(),
	})
}

func (s *integrityConsentStore) revoke(server string) bool {
	if s == nil {
		return false
	}
	key := normalizeConsentServer(server)
	if _, ok := s.records[key]; !ok {
		return false
	}
	delete(s.records, key)
	return true
}

func (s *integrityConsentStore) list() []integrityConsentEntry {
	if s == nil || len(s.records) == 0 {
		return nil
	}
	entries := make([]integrityConsentEntry, 0, len(s.records))
	for server, rec := range s.records {
		entries = append(entries, integrityConsentEntry{Server: server, Record: rec})
	}
	slices.SortFunc(entries, func(a, b integrityConsentEntry) int {
		return strings.Compare(a.Server, b.Server)
	})
	return entries
}

// ReadFileSHA256 computes the lowercase hex SHA-256 digest of the file at path.
func ReadFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// integrityScopeItem is a client-authored description of one active integrity
// check. Descriptions are strictly client-owned so a server cannot disguise
// elevated inspection scope with arbitrary prose.
type integrityScopeItem struct {
	Key         string
	Title       string
	Description string
	Elevated    bool
}

func describeIntegrityScope(scope signon.IntegrityScope) []integrityScopeItem {
	var items []integrityScopeItem
	if scope.CleanInstall {
		items = append(items, integrityScopeItem{
			Key:         "clean_install",
			Title:       "Unmodified game files",
			Description: "Checks locally on your PC that your Overwatch game folder has not been modified before launch. Your files are never uploaded.",
		})
	}
	if scope.Modules {
		items = append(items, integrityScopeItem{
			Key:         "modules",
			Title:       "DLLs loaded inside Overwatch",
			Description: "Checks which DLLs are loaded inside the game process itself, just like standard Overwatch anti-cheat.",
		})
	}
	if scope.FileCompare {
		items = append(items, integrityScopeItem{
			Key:         "file_compare",
			Title:       "Game code check",
			Description: "Verifies that Overwatch's running game code matches the files on disk to catch memory tampering.",
		})
	}
	if scope.MemoryChecks {
		items = append(items, integrityScopeItem{
			Key:         "memory_checks",
			Title:       "Built-in Overwatch anti-cheat",
			Description: "Runs Overwatch's own built-in in-process checks while you play. Only inspects the game process itself.",
		})
	}
	if scope.Attestation {
		items = append(items, integrityScopeItem{
			Key:         "attestation",
			Title:       "Launcher check",
			Description: "Confirms your OpenWatch Launcher version and openwatch.dll hash with the server.",
		})
	}
	if scope.Handles {
		items = append(items, integrityScopeItem{
			Key:         "handles",
			Title:       "External process handle scan (PC-wide)",
			Description: "Checks if another running program has an open handle attached to the game process and flags matches against the server's cheat list.",
			Elevated:    true,
		})
	}
	if scope.WindowHashes {
		items = append(items, integrityScopeItem{
			Key:         "window_hashes",
			Title:       "Open window title scan (PC-wide, hashed locally)",
			Description: "Checks open desktop windows against the server's rules. Window titles are hashed locally on your PC and are never sent in plaintext.",
			Elevated:    true,
		})
	}
	return items
}

func hasElevatedIntegrityScope(scope signon.IntegrityScope) bool {
	return scope.Handles || scope.WindowHashes
}

func integrityModeDescription(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "enforce":
		return "Active protection: disconnects the session if tampering is detected (never auto-bans accounts)."
	case "log":
		return "Log only: records findings for the server host without kicking players."
	default:
		return strings.TrimSpace(mode)
	}
}

func shortDigest(digest string) string {
	d := strings.TrimSpace(digest)
	if len(d) > 16 {
		return d[:16]
	}
	return d
}

// formatIntegrityDisclosure produces a client-owned, human-readable summary of
// a server's disclosed integrity policy for CLI prompts and logs.
func formatIntegrityDisclosure(server string, d signon.IntegrityDisclosure) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Server integrity checks required by %s\n", server)
	fmt.Fprintf(&b, "  Mode: %s\n", integrityModeDescription(d.Mode))
	if d.PollSeconds > 0 {
		fmt.Fprintf(&b, "  Poll cadence: approximately every %d seconds\n", d.PollSeconds)
	}
	if d.RetentionDays > 0 {
		fmt.Fprintf(&b, "  Server log retention: %d days\n", d.RetentionDays)
	}
	if d.PolicyHash != "" {
		fmt.Fprintf(&b, "  Clean-install policy SHA-256: %s\n", d.PolicyHash)
	}
	fmt.Fprintf(&b, "  Disclosure digest: %s\n", d.Digest)

	items := describeIntegrityScope(d.Scope)
	var standard, elevated []integrityScopeItem
	for _, it := range items {
		if it.Elevated {
			elevated = append(elevated, it)
		} else {
			standard = append(standard, it)
		}
	}
	if len(standard) > 0 {
		b.WriteString("\nIn-process and launch checks:\n")
		for _, it := range standard {
			fmt.Fprintf(&b, "  - %s: %s\n", it.Title, it.Description)
		}
	}
	if len(elevated) > 0 {
		b.WriteString("\nWARNING — Elevated PC-wide checks enabled by this server:\n")
		for _, it := range elevated {
			fmt.Fprintf(&b, "  ! %s: %s\n", it.Title, it.Description)
		}
	}
	return b.String()
}

func isLowerHex(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// matchIntegrityDigestFlag validates a non-interactive --accept-integrity value
// against the server's disclosure digest (exact digest or hex prefix >= 12 chars).
func matchIntegrityDigestFlag(flagValue, digest string) bool {
	want := strings.ToLower(strings.TrimSpace(digest))
	got := strings.ToLower(strings.TrimSpace(flagValue))
	if len(want) < minIntegrityDigestPrefix || len(got) < minIntegrityDigestPrefix || len(got) > len(want) {
		return false
	}
	if !isLowerHex(got) {
		return false
	}
	return strings.HasPrefix(want, got)
}
