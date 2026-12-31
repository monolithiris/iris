// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
)

// TestS125bTheMeteorAndPiledriverWavesAreLevelGroundWaves: the install's Meteor Strike impact wave (Doomfist, 0C51 n15) and
// Piledriver wave (Wrecking Ball, 160A n21) are the fields query's TestS125bTheMeteorAndPiledriverWavesFindByLevelDistanceAndTheirWalk
// searches with: Shockwaves that are not ticked (m_useNewShockwave) nor instant (m_instantTravel), all around (m_coneWidthInDegrees 360), with no
// sight test (m_lineOfSightRequired 0) and the ground walk's height, rise and drop (m_targetMaxHeightOffGround, m_maxStepUpHeight, m_maxStepDownHeight) 3; and Reinhardt's
// Earthshatter (00BE n1) is the one ticked wave and the one with a front width (m_thickness).
func TestS125bTheMeteorAndPiledriverWavesAreLevelGroundWaves(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	value := func(f any) any {
		o := data.Obj(f)
		if o == nil {
			return nil
		}
		return o["m_value"]
	}
	for _, w := range []struct {
		name        string
		graph, node int
	}{{"Meteor Strike impact", 0xC51, 15}, {"Piledriver", 0x160A, 21}} {
		g := store.Graph(w.graph)
		if g == nil || g.Node(w.node) == nil || g.Node(w.node).Class != "STUStatescriptStateShockwave" {
			t.Fatalf("%s: %04X n%d is no Shockwave", w.name, w.graph, w.node)
		}
		n := g.Node(w.node)
		if n.Field("m_useNewShockwave") != nil || n.Field("m_instantTravel") != nil || n.Field("m_thickness") != nil {
			t.Errorf("%s: ticked %v, instant %v, width %v; want none", w.name, n.Field("m_useNewShockwave"), n.Field("m_instantTravel"), n.Field("m_thickness"))
		}
		if c := data.Float(value(n.Field("m_coneWidthInDegrees"))); c != 360 {
			t.Errorf("%s: cone %v, want 360", w.name, c)
		}
		if s := data.Float(value(n.Field("m_lineOfSightRequired"))); s != 0 {
			t.Errorf("%s: sight %v, want 0", w.name, s)
		}
		for _, k := range []string{"m_targetMaxHeightOffGround", "m_maxStepUpHeight", "m_maxStepDownHeight"} {
			if v := data.Float(value(n.Field(k))); v != 3 {
				t.Errorf("%s: %s %v, want 3", w.name, k, v)
			}
		}
	}
	rein := store.Graph(0xBE).Node(1)
	if rein == nil || rein.Class != "STUStatescriptStateShockwave" || data.Float(value(rein.Field("m_useNewShockwave"))) != 1 || rein.Field("m_thickness") == nil {
		t.Errorf("00BE n1 is not Earthshatter's ticked wave with a width")
	}
}
