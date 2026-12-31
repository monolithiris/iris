// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"container/list"
	"io"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/logx"
)

// A map whose cache file was missing at the first lookup is looked up again once the file exists (a data build
// made while the server runs), instead of the remembered miss standing until a restart.
func TestAMissingWorldIsLoadedOnceItsCacheFileExists(t *testing.T) {
	dir := t.TempDir()
	loads := 0
	l := &Library{cacheDir: dir, worlds: map[worldKey]*list.Element{}, order: list.New(), pending: map[worldKey]bool{}}
	l.loadWorld = func(path string, _ map[uint64]bool) (*World, error) {
		loads++
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
		return &World{}, nil
	}
	l.log = logx.New(io.Discard)
	const m = uint64(guidname.MapKingsRow)
	if w := l.WorldFor(m, "King's Row", false, nil); w != nil {
		t.Fatalf("world before the cache file exists: %v", w)
	}
	if w := l.WorldFor(m, "King's Row", false, nil); w != nil || loads != 1 {
		t.Fatalf("the remembered miss is used while the file is missing: world %v, loads %d", w, loads)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(l.CachePath(m))), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := l.WorldFor(m, "King's Row", false, nil); w != nil || loads != 1 {
		t.Fatalf("within the second of the last look: world %v, loads %d", w, loads)
	}
	for _, e := range l.worlds { // the second has passed
		e.Value.(*worldEntry).checked = e.Value.(*worldEntry).checked.Add(-missCheckEvery)
	}
	if w := l.WorldFor(m, "King's Row", false, nil); w == nil || loads != 2 {
		t.Fatalf("after the cache file appears: world %v, loads %d", w, loads)
	}
}
