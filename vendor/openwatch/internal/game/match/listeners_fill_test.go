// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
)

// runWorkshopActionBench runs a rule with action on every spawned player of an Elimination bench and returns the bench once
// the action named name ran and 0.5 s more passed.
func runWorkshopActionBench(t *testing.T, action, name string) *bench {
	t.Helper()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	deps := testDeps(t)
	game, ok := deps.Maps.Find(ecopointMap, eliminationMode, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(abilityStateScript(action))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.run(1)
	a.pick(p, strikeHero)
	for step := 0; step < 900 && x.Ran[names.Actions[name]] < 1; step++ {
		a.run(0.1)
	}
	if x.Ran[names.Actions[name]] < 1 {
		t.Fatalf("%s never ran (graphs started %v)", name, x.Ran)
	}
	a.run(0.5)
	return a
}

// Catches: the match-phase graph 0xCBB's slow-motion listener n116 (!#0x2385e && SlowMotionScale 0x513E < 1) left without a
// producer. Its producer is data: the Workshop's Set Slow Motion (action 77, graph 0x1D56) sends 0xE13 to the settings (mode)
// entity with the speed percent * 0.01 as param 0A4:6A, and 0xCBB n111 takes that param into SlowMotionScale (an entry's
// params[i].out_Var is a writer). Set Slow Motion(50) on Elimination: 0xCBB's SlowMotionScale is 0.5 and its game-speed state
// n112 or n113 (STUStatescriptStateScaleTime under n116 -> n114) is on.
func TestTheWorkshopsSetSlowMotionFillsTheMatchPhaseGraphsSlowMotionScale(t *testing.T) {
	t.Parallel()
	a := runWorkshopActionBench(t, "Set Slow Motion(50)", "Set Slow Motion")
	inst := a.m.modePlay.mode.Comp.Running(0xCBB)
	if inst == nil {
		t.Fatal("the mode runs no 0xCBB")
	}
	v := inst.FindVar(0, 0x513E, false)
	if v == nil || math.Abs(expr.ToFloat(v.Value(), -1)-0.5) > 1e-6 {
		var got expr.Value
		if v != nil {
			got = v.Value()
		}
		t.Fatalf("0xCBB SlowMotionScale 0x513E = %v, want 0.5 (Set Slow Motion 50 sends 0xE13 with 0.5)", got)
	}
	on := map[int]bool{}
	for _, s := range inst.States() {
		if s.Active && s.Node != nil {
			on[s.Node.Pos] = true
		}
	}
	if !on[116] || !(on[112] || on[113]) {
		t.Fatalf("0xCBB states on %v: want n116 and the game speed n112 or n113", a.stepStates(0xCBB))
	}
}

// Catches: the Tutorial guide's speaker marker (the speech bubble with a checkmark above her) missing on the client, or shown
// on a line that does not direct the player. The marker is not a voice-line effect: it is begun per line by the step graph.
// Only six of 0xB55's fourteen VoiceLine states link a 0x57E send to their onBegin (n45 4AE -> n38, n48 4AF -> n34, n49 4B1 ->
// n35, n52 4B3 -> n12, n53 4B4 and n54 51E -> n8), and 0x57E has no other sender but the same in 0xB56. The guide's graph
// 0x956 n23 takes 0x57E into a 4.5 s Wait n24 whose subgraph n30 (!Teleporting 0x11C9) runs the UXPresenter n44 into the
// settings entity's InWorldRoot 0x377E, the in-world HUD root the HUD graph 0xCB6 shows (n13, client-only) and shares (n44
// Group -> n45 Share). On the client view of step 1: n44 (state 21) stays off through the plain lines n43, n44, n46 and n116
// (no 0x57E), comes on within half a second of the directing line n45's begin, and 0xCB6's Share n45 (state 21) is on.
func TestTheTutorialGuidesSpeakerMarkerIsOnInTheClientsViewWhileHerLinePlays(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	view := viewOf(t, a, p)
	a.m.MapLoaded(p, a.now)
	plain := map[int]bool{43: true, 44: true, 46: true, 116: true}
	directing := 45
	begun := map[int]int{}     // a B55 line's first tick on
	markerAt := map[int]bool{} // ticks the client had the marker on
	plainWithMarker := map[int]bool{}
	shared := false
	seen := 0
	for waited := 0.0; waited < 45; waited += 0.25 {
		a.run(0.25)
		// the client acknowledges every update, as the transport does: a made entity's frames wait for its create's ack
		box := a.boxes[p]
		for ; seen < len(box.entities); seen++ {
			if ack, ok := box.entities[seen].Stream.(interface{ Arrived(int) }); ok {
				ack.Arrived(box.entities[seen].ChunkLast)
			}
		}
		marker := false
		if g := a.tutorialGuide(); g != nil {
			marker = view.State(g.ID, 0x956, 21)
		}
		if marker {
			markerAt[a.tick] = true
		}
		if inst := a.m.modePlay.mode.Comp.Running(0xB55); inst != nil {
			for pos := range plain {
				if s := inst.NodeState(inst.Graph.Node(pos)); s != nil && s.Active {
					if _, ok := begun[pos]; !ok {
						begun[pos] = a.tick
					}
					if marker {
						plainWithMarker[pos] = true
					}
				}
			}
			if s := inst.NodeState(inst.Graph.Node(directing)); s != nil && s.Active {
				if _, ok := begun[directing]; !ok {
					begun[directing] = a.tick
				}
			}
		}
		shared = shared || view.State(GameModeEntity, 0xCB6, 21)
		if at, ok := begun[directing]; ok && a.tick > at+64 {
			break
		}
	}
	for pos := range plain {
		if _, ok := begun[pos]; !ok {
			t.Errorf("0xB55's plain line n%d never played in step 1 (lines begun: %v)", pos, begun)
		}
		if plainWithMarker[pos] {
			t.Errorf("the client had the guide's marker on while the plain line n%d played (it sends no 0x57E)", pos)
		}
	}
	at, ok := begun[directing]
	if !ok {
		t.Fatalf("0xB55's directing line n45 never played in step 1 (lines begun: %v)", begun)
	}
	on := false
	for tick := range markerAt {
		if tick >= at && tick <= at+32 {
			on = true
		}
	}
	if !on {
		t.Errorf("the client did not have the guide's 0x956 n44 marker on within 0.5 s of the directing line n45 (begun at tick %d; marker on at %v)", at, markerAt)
	}
	if !shared {
		t.Errorf("the client never had 0xCB6's InWorldRoot share n45 on on the mode entity (instance %d)", view.Instance(GameModeEntity, 0xCB6))
	}
}
