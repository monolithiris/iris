// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

func TestEscortDefenderReadsTheActivePayload(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mapID, mode uint64
		active      bool
	}{
		{"Gibraltar Escort", guidname.MapWatchpointGibraltar, guidname.ModeEscort, true},
		{"King's Row before capture", guidname.MapKingsRow, guidname.ModeHybrid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, ok := testDeps(t).Maps.Find(tc.mapID, tc.mode, "", false, []int{1, 1})
			if !ok {
				t.Fatalf("no %s in the map list", tc.name)
			}
			game.AI = []catalog.AITeam{{Team: 0, Level: 1}}
			a := newBenchWith(t, game, serverOnly(nil))
			human := a.join(1, "attacker", 1)
			a.run(2)
			a.spawn(human)
			a.pick(human, strikeHero)
			untilControl(t, a, human)
			a.step()
			fillers := botsOf(a.m, 0)
			if len(fillers) != 1 || fillers[0].bot.brain == nil {
				t.Fatalf("no defender brain: %d fillers", len(fillers))
			}
			heroAI := fillers[0].bot.brain.script.Comp.Running(0x0456)
			if heroAI == nil {
				t.Fatal("the defender is not running hero AI 0x0456")
			}
			// UID 52 reads GetAISquadPayload for the defender's cart contest check.
			node := slices.IndexFunc(heroAI.Graph.Nodes, func(n *graph.Node) bool { return n != nil && n.UID == 52 })
			if node < 0 {
				t.Fatal("hero AI 0x0456 has no payload reader")
			}
			field := heroAI.Graph.Nodes[node].Field("m_value")
			if !tc.active {
				objective, pointKnown := a.m.objectivePoint(fillers[0])
				goal, _, known := a.m.driveGoal(fillers[0])
				if !pointKnown || !known || goal != objective {
					t.Fatalf("fallback goal before capture = %v, want the point at %v", goal, objective)
				}
				if got := heroAI.Evaluate(field, nil); got != nil {
					t.Fatalf("payload before the capture is %v", got)
				}
				return
			}
			for i := 0; i < 62*2; i++ {
				for _, r := range a.m.objects.Runners {
					if hasGraph(r.Object, 0x1225) && r.Following() {
						cart, _, _ := r.Pose()
						goal, _, known := a.m.driveGoal(fillers[0])
						if !known || goal != cart {
							t.Fatalf("fallback goal = %v, want the active cart at %v", goal, cart)
						}
						if got := heroAI.Evaluate(field, nil); got != (expr.Entity{ID: r.Entity()}) {
							t.Fatalf("payload read = %v, want the active cart %X", got, r.Entity())
						}
						return
					}
				}
				a.step()
			}
			t.Fatal("no active payload after the Escort round began")
		})
	}
}
