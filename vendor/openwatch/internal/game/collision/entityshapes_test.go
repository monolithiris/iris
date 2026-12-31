// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision_test

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// The entity a graph makes is met at its model's shapes, the moving parts' among them: a barrier's body is no static part
// (MEASURED, the install: the dome 0x...1C3 has one shape, none of them static).
func TestAMadeEntityHasItsModelsMovingShapes(t *testing.T) {
	t.Parallel()
	// the game path file names the install castest found: a worktree has no local/game_path.txt of its own, and without it
	// the library reads no model (0 shapes) when no data pack holds the dome's rig
	gamePath := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), gamePath, graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const dome = guidname.EntityBarrierProjector
	if all, static := library.EntityShapes(dome), library.ObjectShapes(dome); len(all) == 0 || len(static) != 0 {
		t.Fatalf("the dome has %d shapes, %d of them static; want some, none static", len(all), len(static))
	}
}
