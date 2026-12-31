// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"container/list"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/logx"
)

// missLibrary is a library over dir whose load is the given one.
func missLibrary(dir string, load func(string, map[uint64]bool) (*World, error)) *Library {
	return &Library{cacheDir: dir, worlds: map[worldKey]*list.Element{}, order: list.New(), pending: map[worldKey]bool{}, loadWorld: load, log: logx.New(io.Discard)}
}

// A cache file that exists and cannot be loaded leaves the map without collision (WorldWhenReady's doc), once: the file it failed
// on is not read again at every later lookup of the match, and it is read again when it changes (a data build while the server runs).
func TestACacheFileThatFailedToLoadIsNotLoadedAgainUntilItChanges(t *testing.T) {
	dir := t.TempDir()
	loads := 0
	fail := true
	l := missLibrary(dir, func(string, map[uint64]bool) (*World, error) {
		loads++
		if fail {
			return nil, errors.New("refused")
		}
		return &World{}, nil
	})
	const m = uint64(guidname.MapKingsRow)
	path := filepath.Join(dir, filepath.Base(l.CachePath(m)))
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if w := l.WorldFor(m, "King's Row", false, nil); w != nil {
			t.Fatalf("world from a refused file: %v", w)
		}
	}
	if loads != 1 {
		t.Fatalf("a refused file was loaded %d times by 5 lookups", loads)
	}
	for i := 0; i < 5; i++ {
		if w := l.WorldWhenReady(m, "King's Row", nil); w != nil {
			t.Fatalf("world from a refused file: %v", w)
		}
		l.Wait()
	}
	if loads != 1 {
		t.Fatalf("a refused file was loaded %d times after WorldWhenReady", loads)
	}
	fail = false
	if err := os.WriteFile(path, []byte("xy"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, e := range l.worlds { // the second has passed
		e.Value.(*worldEntry).checked = e.Value.(*worldEntry).checked.Add(-missCheckEvery)
	}
	if w := l.WorldFor(m, "King's Row", false, nil); w == nil || loads != 2 {
		t.Fatalf("after the file changed: world %v, loads %d", w, loads)
	}
}

// Loading is true while the load that WorldWhenReady started runs, and false once it ends, with a world or without one (a failed
// load leaves the map without collision, and a match then keeps its flat floor).
func TestLoadingIsTrueOnlyWhileTheLoadRuns(t *testing.T) {
	for _, fails := range []bool{false, true} {
		dir := t.TempDir()
		release := make(chan struct{})
		l := missLibrary(dir, func(string, map[uint64]bool) (*World, error) {
			<-release
			if fails {
				return nil, errors.New("refused")
			}
			return &World{}, nil
		})
		const m = uint64(guidname.MapKingsRow)
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(l.CachePath(m))), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if l.Loading(m, nil) {
			t.Fatal("loading before any ask")
		}
		if w := l.WorldWhenReady(m, "King's Row", nil); w != nil {
			t.Fatal("a world before the load ran")
		}
		if !l.Loading(m, nil) {
			t.Fatalf("fails %v: not loading while the load runs", fails)
		}
		close(release)
		l.Wait()
		if l.Loading(m, nil) {
			t.Fatalf("fails %v: still loading after the load ended", fails)
		}
		if w := l.WorldWhenReady(m, "King's Row", nil); (w == nil) != fails {
			t.Fatalf("fails %v: world %v after the load", fails, w)
		}
	}
}
