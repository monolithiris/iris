// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

const boardingGraph = 0x1457

// aboard is where a test stands a player to board the extraction's dropship: the centre of the map's box of the point tagged
// 0x53C, the area "Get in the Dropship" 0x1457 counts the players in (n20, n6: the landed ship's cabin). The marker itself,
// archives.Extraction, is 2.95 m west of that box, so a player on it is not aboard.
var aboard = [3]float64{211.6, 7.2, -20.36}

// jumpToPhase restarts the objective graph's phase driver (0x105C n1) at a phase, as its checkpoint message 0xAB8 does
// through #13546 (n216, n217).
func (a *bench) jumpToPhase(phase int) {
	a.t.Helper()
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	if obj == nil {
		a.t.Fatal("the objective graph does not run")
	}
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 13546}, true, phase) // n1 watches its index
	a.run(0.1)
	if got := a.m.objectivePhase(a.m.waves); got != phase {
		a.t.Fatalf("phase %d, want %d", got, phase)
	}
}

// Catches (round 30, item 1, round 29: "lift-off is sent only after Get in the Dropship counts all players aboard"): the
// server ended the mission itself as one living player came within 10 m of the dropship prop, before 0x1457 counted anyone,
// so 0x105C's lift-off 0xA18 (n78 -> n79 on #13988e) was never sent. Now 0x1457 counts the players in its zone, the marker
// tagged 0x53C (its #11103 from 0x105C n13's tag spec), needs every living player (#10088 from 0x1457 n11's filter), and
// 0x105C's own end wins the mission (n98 -> n3, 0x71B with success true). The zone is the map's box of that point (its
// STUConfigVarIsPointInArea), not a reach round the marker: a player on the marker, 2.95 m west of the box, is not aboard.
func TestARetributionsDropshipLiftsOffWhenEveryPlayerIsAboard(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(2, p, q)
	sends := map[uint64]bool{}
	a.m.mode.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Graph.Index == archives.ObjectiveGraph {
			sends[node.MessageID()] = true
		}
	}
	a.jumpToPhase(archives.PhaseDropship)
	for end := a.now + 60; a.now < end && a.m.mode.Comp.Running(boardingGraph) == nil; {
		a.live(0.5, p, q) // "DROPSHIP INCOMING" (0x1467) first
	}
	if a.m.mode.Comp.Running(boardingGraph) == nil {
		t.Fatal("Get in the Dropship's count 0x1457 did not begin")
	}
	p.mover.Position = aboard
	q.mover.Position = archives.Extraction // the marker itself, 2.95 m west of its area
	a.live(4, p, q)
	if a.m.over() || sends[guidname.MessageDropshipLiftOff] {
		t.Fatalf("one of two players aboard: over %v, lift-off %v", a.m.over(), sends[guidname.MessageDropshipLiftOff])
	}
	q.mover.Position = aboard
	a.live(4, p, q)
	if !sends[guidname.MessageDropshipLiftOff] {
		t.Error("the dropship's lift-off 0xA18 was not sent with both players aboard")
	}
	if !a.m.over() {
		t.Fatal("the mission did not end with both players aboard")
	}
	if team, named := a.m.wonBy(); !named || team != 0 {
		t.Fatalf("winner %d (named %v), want the players", team, named)
	}
	// the dropship took 0xA18: its clip identifier #13043 is the lift-off's 0x32F8 (0x146E n6 -> n7, then n13/n14 and 0x235C)
	for _, r := range a.m.objects.Runners {
		for _, root := range r.Roots {
			if root.Graph.Index != 0x146E {
				continue
			}
			if v := root.FindVar(expr.InstanceScope, 13043, false); v == nil || !expr.Equal(v.Value(), expr.Asset{GUID: guidname.IdentifierTakingOff}) {
				t.Errorf("the dropship's clip #13043 = %v, want the lift-off 0x32F8", v)
			}
			return
		}
	}
	t.Error("the dropship 0x146E does not run")
}
