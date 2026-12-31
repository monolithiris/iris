// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package cleanpolicy

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestLoadCacheMissingAndSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "clean_cache.json")

	c, err := LoadCache(path)
	if err != nil || c == nil {
		t.Fatalf("LoadCache missing: (%v, %v)", c, err)
	}
	if len(c.Entries) != 0 {
		t.Fatalf("expected empty cache, got %+v", c.Entries)
	}

	c.set("_retail_/app.exe", CacheEntry{Size: 123, MtimeNS: 456789, SHA256: sum("abc")})
	if err := c.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("cache mode = %v, %v; want 0600", info.Mode().Perm(), err)
		}
	}

	reloaded, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache reloaded: %v", err)
	}
	got, ok := reloaded.get("_retail_/app.exe")
	if !ok || got.Size != 123 || got.MtimeNS != 456789 || got.SHA256 != sum("abc") {
		t.Fatalf("reloaded entry = %+v, ok=%v", got, ok)
	}
}

func TestVerifyCachedSkipsUnchangedAndInvalidatesOnChange(t *testing.T) {
	root := install(t)
	write(t, root, "helper.exe", "helper")
	p, err := Generate(root, "helper.exe")
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var hashed []string
	oldHook := hashFileHook
	hashFileHook = func(rel string) {
		mu.Lock()
		hashed = append(hashed, rel)
		mu.Unlock()
	}
	t.Cleanup(func() { hashFileHook = oldHook })

	cachePath := filepath.Join(t.TempDir(), "cache.json")
	cache, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}

	// First run hashes every code, data, and optional file.
	if err := VerifyCached(root, p, cache); err != nil {
		t.Fatalf("first VerifyCached: %v", err)
	}
	if len(hashed) != 6 {
		t.Fatalf("first run hashed %d files (%v), want 6", len(hashed), hashed)
	}
	if err := cache.Save(cachePath); err != nil {
		t.Fatal(err)
	}

	// Reload and verify again: zero files should be re-hashed.
	cache2, err := LoadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	hashed = nil
	if err := VerifyCached(root, p, cache2); err != nil {
		t.Fatalf("warm VerifyCached: %v", err)
	}
	if len(hashed) != 0 {
		t.Fatalf("warm run re-hashed files: %v", hashed)
	}

	// Same size but different mtime invalidates cache and detects tampering.
	appPath := filepath.Join(root, "_retail_", "app.exe")
	beforeInfo, err := os.Stat(appPath)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "_retail_/app.exe", "EXE")
	newTime := beforeInfo.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(appPath, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	hashed = nil
	err = VerifyCached(root, p, cache2)
	var ve *VerifyError
	if !errors.As(err, &ve) || !slices.Equal(ve.Diffs, []string{"changed: _retail_/app.exe"}) {
		t.Fatalf("after mtime change: err=%v, want changed _retail_/app.exe", err)
	}
	if !slices.Equal(hashed, []string{"_retail_/app.exe"}) {
		t.Fatalf("re-hashed = %v, want only _retail_/app.exe", hashed)
	}

	// Restore original content and mtime -> clean again after one re-hash.
	write(t, root, "_retail_/app.exe", "exe")
	if err := os.Chtimes(appPath, beforeInfo.ModTime(), beforeInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCached(root, p, cache2); err != nil {
		t.Fatalf("after restore: %v", err)
	}

	// Size change with identical mtime still invalidates cache.
	dataPath := filepath.Join(root, "data", "casc", "data", "data.000")
	dataInfo, err := os.Stat(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "data/casc/data/data.000", "short")
	if err := os.Chtimes(dataPath, dataInfo.ModTime(), dataInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	hashed = nil
	err = VerifyCached(root, p, cache2)
	if !errors.As(err, &ve) || !slices.Equal(ve.Diffs, []string{"changed: data/casc/data/data.000 (5 bytes, should be 10)"}) {
		t.Fatalf("after size change: err=%v", err)
	}
	if !slices.Equal(hashed, []string{"data/casc/data/data.000"}) {
		t.Fatalf("size change re-hashed %v", hashed)
	}

	// Restore data file and verify stray executable detection still runs with a warm cache.
	write(t, root, "data/casc/data/data.000", "0123456789")
	write(t, root, "_retail_/stray.dll", "hook")
	err = VerifyCached(root, p, cache2)
	if !errors.As(err, &ve) || !slices.Equal(ve.Diffs, []string{"stray executable, not part of the game: _retail_/stray.dll"}) {
		t.Fatalf("stray executable on warm cache: err=%v", err)
	}
	_ = os.Remove(filepath.Join(root, "_retail_", "stray.dll"))

	// Nil cache falls back cleanly.
	hashed = nil
	if err := VerifyCached(root, p, nil); err != nil {
		t.Fatalf("nil cache VerifyCached: %v", err)
	}
	if len(hashed) != 6 {
		t.Fatalf("nil cache hashed %d files, want 6", len(hashed))
	}
}

func TestPolicySHA256(t *testing.T) {
	got := PolicySHA256([]byte(`{"version":3}`))
	want := sum(`{"version":3}`)
	if got != want || len(got) != 64 {
		t.Fatalf("PolicySHA256 = %q, want %q", got, want)
	}
}
