// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
)

// A world comes with its cast engine built. MEASURED (run 20261103-011625-nt_reinsom2, Practice Range): built on the first sweep,
// Sombra's first Translocator took one match tick 462 ms (profile: CastEngine under probePlace.searchStep): every client of the
// match got no frames for 27 ticks, and hers flew the beacon on its own and teleported to where the server's was not.
func TestALoadedWorldHasItsCastEngineBuilt(t *testing.T) {
	dir := t.TempDir()
	world := FlatWorld(0, 10)
	l := missLibrary(dir, func(string, map[uint64]bool) (*World, error) { return world, nil })
	const m = uint64(guidname.MapKingsRow)
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(l.CachePath(m))), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := l.WorldFor(m, "King's Row", false, nil); got == nil {
		t.Fatal("no world")
	} else if got.castEngine == nil {
		t.Fatal("the world was handed out with its cast engine still to build")
	} else if other := l.WorldFor(m, "King's Row", false, nil).WithOverlay(nil); other.CastEngine() != got.CastEngine() {
		t.Fatal("a second match on the map got an engine of its own")
	}
}
