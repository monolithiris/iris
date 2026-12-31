// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// unstickGraph is the AI's authored unstick behaviour, in 16 of the 17 unit controllers (unit AI specification, C1).
const unstickGraph = 0x0C83

// unstickRun runs 0x0C83 of the data on a controller whose pawn stands at the fake navigation's place, with failed searches
// counted by its engine, for the seconds given: the most its count #9211 reached and the move keys its press-button states
// pressed on the pawn.
func unstickRun(t *testing.T, n *fakeNav, failures int, navigation bool, seconds float64) (most float64, pressed map[int]bool) {
	t.Helper()
	store := gamedatatest.Graphs(t)
	names := scripttest.Names().AI()
	n.engine = driver.NewAIEngine(names)
	n.engine.Request(nodes.AIState{Kind: names.Move, Key: [3]int{99, 1, 1}, Fields: map[string]expr.Value{}, Event: func(int) {}}, true)
	for range failures {
		n.engine.Failed()
	}
	hooks := driver.AIHooks{Request: n.engine.Request, Engine: n.engine, Controller: navController,
		Place: func(entity uint32) (expr.Vec3, bool) {
			at, _, ok := n.Stand(entity)
			return at, ok
		},
		Pools: func(entity uint32) (driver.Pools, bool) {
			if entity != navPawn {
				return driver.Pools{}, false
			}
			return driver.WholePools([3]float64{200}, [3]float64{200}), true
		},
	}
	if navigation {
		hooks.Navigation = n
	}
	script, err := driver.New(driver.Config{
		Entity: navController, Quanta: world.TickMicroseconds, Initial: []int{unstickGraph}, Graphs: store, Names: scripttest.Names(),
		NoOwner: true, CatchUp: driver.ServerCatchUp,
		Wire: func(s *driver.BodyScript) {
			s.World.AI = hooks
			s.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
				if entity == navController {
					return driver.EntityFacts{Player: true, Pawn: navPawn, Controlled: navPawn, Controller: navController, Bot: true}, true
				}
				return driver.EntityFacts{}, false
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	inst := script.Comp.Running(unstickGraph)
	if inst == nil {
		t.Fatal("0x0C83 does not run")
	}
	pressed = map[int]bool{}
	for frame := 1; float64(frame)*world.TickSeconds <= seconds; frame++ {
		script.Run(driver.Command{Frame: frame})
		n.engine.Choose()
		if v := inst.FindVar(expr.InstanceScope, 9211, false); v != nil {
			most = max(most, expr.Float(v.Value()))
		}
		for _, p := range n.engine.ButtonPresses() {
			if p.Entity == navPawn {
				pressed[p.Button] = true
			}
		}
	}
	return most, pressed
}

// Catches: the AI's unstick behaviour 0x0C83 never beginning for a unit that is truly stuck (unit AI specification, D1): its count #9211
// grows by one each 0.5 s only while n17 holds (AICantBeClassifiedToPathArea of the pawn, or AITestNoPathStuckOnSmallIsland from it with
// 12), and n3 (utility 0.99) presses move keys by AIFindDirectionToMainPathIsland past 6. With both facts null (no navigation) the count
// is zeroed every 0.5 s. A pawn on Retribution's island of 3 nodes with two failed searches is stuck: the count passes 6 and a move
// key (FORWARD 7, BACK 8, LEFT 9 or RIGHT 10) is pressed; a pawn on the main floor, or one with no failed search, is not.
func TestTheUnstickBehaviourRunsForAUnitStuckOnASmallIsland(t *testing.T) {
	n := newFakeNav(t, guidname.MapRialtoArchives)
	for _, tc := range []struct {
		name       string
		stand      expr.Vec3
		failures   int
		navigation bool
		stuck      bool
	}{
		{"on 3 nodes, three failed searches", rialtoSmall, 3, true, true},
		{"on 3 nodes, no navigation", rialtoSmall, 3, false, false},
		{"on the main floor, three failed searches", rialtoMain, 3, true, false},
		{"on 3 nodes, no failed search", rialtoSmall, 0, true, false},
	} {
		n.stand, n.yaw = tc.stand, 0
		most, pressed := unstickRun(t, n, tc.failures, tc.navigation, 5)
		t.Logf("%s: #9211 most %v, pressed %v", tc.name, most, pressed)
		moved := pressed[7] || pressed[8] || pressed[9] || pressed[10]
		if tc.stuck && (most <= 6 || !moved) {
			t.Errorf("%s: #9211 reached %v and pressed %v, want past 6 and a move key", tc.name, most, pressed)
		}
		if !tc.stuck && (most != 0 || moved) {
			t.Errorf("%s: #9211 reached %v and pressed %v, want 0 and no move key", tc.name, most, pressed)
		}
	}
}
