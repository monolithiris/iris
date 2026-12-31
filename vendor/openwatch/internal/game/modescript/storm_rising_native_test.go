// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"os"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Exercises the original entry and authored map objects using an installed
// copy of 1.74. The loader starts its three configured graphs itself.
func TestInstalledStormRisingNativeLoaderStartsConfiguredGraphs(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect local game data")
	}
	const modeGUID, mapGUID = 0x0230000000000043, 0x0800000000000AFE
	store := scripttest.Graphs(t)
	mode, ok := store.Mode(modeGUID)
	if !ok {
		t.Fatal("native mode record is missing")
	}
	first, ok := store.FirstEntity(mapGUID)
	if !ok {
		t.Fatal("map entity base is missing")
	}
	run, err := Start(Config{
		Graphs: store, Names: scripttest.Names(), Mode: modeGUID, Entity: 1,
		Objects: MapObjects(store, scripttest.Names(), mode, mapGUID, first),
		Points:  MapPoints(store, mode, mapGUID, first), Rules: map[int]expr.Value{0x3741: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	for frame := 0; frame < 120; frame++ {
		run.Step(frame)
	}
	resource := run.Inst.FindVar(expr.InstanceScope, 0x464B, false)
	if resource == nil || resource.Value() != (expr.Asset{GUID: 0x0308000000000001}) {
		t.Fatalf("original C50 loader did not receive the map's mission definition: %v; unanswered %v", resource, run.Unanswered())
	}
	for _, index := range []int{0x197B, 0x194D, 0x1954} {
		if run.Comp.Running(index) == nil {
			t.Errorf("configured graph %04X did not start; unanswered %v", index, run.Unanswered())
		}
	}
}
