// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/testutil"
)

// tf3: a test's stage is a world of its own in a folder of its own, but what the library reads from the data and the game
// install (the props' table, the models, the packed navigation) does not depend on the stage: every library of one kind stands
// Beside the first of that kind and that is read once in the process, as the live server's one library reads it once for all its
// matches. It cut 40% of the CPU of a test on a stage and the ~230 MB each one's install held.
var (
	besideBases   = map[besideKey]*collision.Library{}
	besideBasesMu sync.Mutex
	besideDir     string // the bases' folder, removed by TestMain
)

type besideKey struct {
	game   bool
	graphs *graph.Store
}

// libraryBeside is the library over the .col files in dir: with game set it reads the models from the install, with graphs it
// has the props' looks and the entities' models.
func libraryBeside(t testing.TB, dir string, game bool, graphs *graph.Store) *collision.Library {
	t.Helper()
	besideBasesMu.Lock()
	defer besideBasesMu.Unlock()
	key := besideKey{game, graphs}
	base := besideBases[key]
	if base == nil {
		if besideDir == "" {
			made, err := os.MkdirTemp("", "beside")
			if err != nil {
				t.Fatal(err)
			}
			besideDir = made
		}
		own, err := os.MkdirTemp(besideDir, "base")
		if err != nil {
			t.Fatal(err)
		}
		gamePath := ""
		if game {
			gamePath = filepath.Join(own, "game_path.txt")
			if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if base, err = collision.NewLibrary(testutil.DataDir(t), own, gamePath, graphs, quiet{}); err != nil {
			t.Fatal(err)
		}
		besideBases[key] = base
	}
	return base.Beside(dir)
}
