// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package datapack_test

import (
	"io"
	"testing"
	"time"

	"openwatch/internal/game/datapack"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

// pf2: a server that made its graph data from the install makes the rigs once at the start and keeps them in the pack's
// folder (app.newGame), so a match placing a made entity reads no model from the install. The file reads back whole.
func TestMakeRigsWritesThePacksModels(t *testing.T) {
	t.Parallel()
	game := gamedatatest.Game(t)
	graphs := gamedatatest.Graphs(t)
	pack := datapack.At(t.TempDir())
	const build = 104319
	started := time.Now()
	rigs, err := datapack.MakeRigs(game, pack, build, graphs, testutil.DataDir(t), logx.New(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d rigs in %.1f s", len(rigs), time.Since(started).Seconds())
	if len(rigs) < len(graphs.ModelDefinitions())/2 {
		t.Fatalf("%d rigs for %d graph models", len(rigs), len(graphs.ModelDefinitions()))
	}
	back, err := pack.Rigs(build)
	if err != nil || len(back) != len(rigs) {
		t.Fatalf("the pack reads back %d rigs (%v), want %d", len(back), err, len(rigs))
	}
}
