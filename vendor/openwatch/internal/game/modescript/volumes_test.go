// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// Catches: the mode world not a nodes.VolumeWorld, or not asking the host for the map's tactical volumes (Config.Volumes): the wave
// point finder's TacticalVisibility goal (Uprising's 0x0D1C n61) then falls back to line traces on a map that holds its volumes'
// visibility. With no navigation loaded the host's volumes are empty and the world has none.
func TestTheModeWorldAsksTheHostForTheMapsVolumes(t *testing.T) {
	t.Parallel()
	asked := 0
	store := madeGraphs(t, nil)
	r, err := Start(Config{Graphs: store, Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: twoTeams(),
		Volumes: func() driver.Volumes { asked++; return driver.Volumes{} }})
	if err != nil {
		t.Fatal(err)
	}
	w, ok := r.Inst.Comp.World.(nodes.VolumeWorld)
	if !ok {
		t.Fatal("the mode world is not a nodes.VolumeWorld")
	}
	if w.HasVolumes() || asked == 0 {
		t.Errorf("volumes %v, the host asked %d times; want none, asked", w.HasVolumes(), asked)
	}
	if _, in := w.TacticalVolumeID(expr.Vec3{}); in {
		t.Error("a place in a volume of a map with none")
	}
}
