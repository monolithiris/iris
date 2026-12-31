// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/props"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

// pf2: with a data pack's rigs the library never opens the player's install for a model, not even for a definition the pack
// lacks (it failed in the pack's build): an open install stays in the heap (~230 MB: CASC build + resource graph) and starved
// the collector under the 1 GiB limit (pf1, Torbjorn's turret: 625 -> 56 ticks). Without rigs the install is read, once.
func TestPackedRigsKeepTheInstallClosed(t *testing.T) {
	t.Parallel()
	gamePath := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := NewLibrary(testutil.DataDir(t), t.TempDir(), gamePath, nil, logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	var packed, missing uint64
	for text := range l.props.Defs {
		definition, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			continue
		}
		if _, ok := l.props.ModelKey(definition); !ok {
			continue
		}
		if packed == 0 {
			packed = definition
		} else if missing == 0 && definition != packed {
			missing = definition
			break
		}
	}
	if packed == 0 || missing == 0 {
		t.Fatal("the collision props name fewer than two models")
	}
	rig := props.Rig{}
	l.UseRigs(map[uint64]props.Rig{packed: rig})
	l.ObjectShapes(packed)
	l.ObjectShapes(missing)
	l.EntityShapes(missing)
	l.ObjectShapes(missing)
	if l.install != nil {
		t.Fatal("the install was opened although the pack's rigs are in use")
	}
	if _, cached := l.objectShapes[missing]; !cached {
		t.Fatal("a definition the pack lacks is not remembered: it would be looked up at every placement")
	}
}
