// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
)

// A match's lookup of a map with no collision looks on the disk at most once per missCheckEvery, and a cache file that appears is still
// taken at the first look after it: the lookups run many times per tick on the server's goroutine.
func TestAMatchLooksForAMissingCacheFileOnceASecond(t *testing.T) {
	dir := t.TempDir()
	loads := 0
	l := missLibrary(dir, func(path string, _ map[uint64]bool) (*World, error) {
		loads++
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
		return &World{}, nil
	})
	clock := time.Unix(1000, 0)
	l.now = func() time.Time { return clock }
	const m = uint64(guidname.MapKingsRow)
	lookup := func() *World {
		w := l.WorldWhenReady(m, "King's Row", nil)
		l.Wait()
		return w
	}
	lookup() // starts the load, which finds nothing
	if w := lookup(); w != nil || loads != 1 {
		t.Fatalf("the remembered miss: world %v, loads %d", w, loads)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(l.CachePath(m))), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(missCheckEvery - time.Millisecond)
	if w := lookup(); w != nil || loads != 1 {
		t.Fatalf("within the second after the last look: world %v, loads %d", w, loads)
	}
	clock = clock.Add(time.Millisecond)
	lookup() // the look that finds the file starts its load
	if w := lookup(); w == nil || loads != 2 {
		t.Fatalf("a second after the last look: world %v, loads %d", w, loads)
	}
}

// The key a game mode's lookups use is the key its identifier set gives, on every map and for no mode, after the first lookup too.
func TestAModesKeptKeyIsTheKeyOfItsIdentifiers(t *testing.T) {
	p := &props.Data{Modes: map[string][]string{
		"0x0000000000000011": {"0x20", "0x10", "0x30"},
		"0x0000000000000012": {},
		"0x0000000000000013": {"not a number", "0x7"},
	}}
	l := missLibrary(t.TempDir(), nil)
	l.props = p
	for _, m := range []uint64{1, 2} {
		for round := 0; round < 2; round++ {
			if got, want := l.keyForMode(m, nil), keyOf(m, l.identifierSet(nil)); got != want {
				t.Fatalf("no mode on %d: %v, want %v", m, got, want)
			}
			for _, mode := range []uint64{0x11, 0x12, 0x13, 0x14} {
				if got, want := l.keyForMode(m, &mode), keyOf(m, l.identifierSet(&mode)); got != want {
					t.Fatalf("mode %#x on %d: %v, want %v", mode, m, got, want)
				}
			}
		}
	}
	mode := uint64(0x11)
	if got := l.keyForMode(1, &mode).identifiers; got != "10,20,30," {
		t.Fatalf("identifiers %q", got)
	}
}
