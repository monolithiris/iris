// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
	"time"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

const (
	airlockGraph      = 0xF24 // the airlock doors: 0x834 held -> #2016 Triggered; each new trigger plays the open, then the close clip
	airlockPadGraph   = 0xFCB // the pad: n9 finds the bodies 1 m round it inside the volume tagged 0x408, n23 holds 0x834 on the world
	airlockTrigger    = 2016  // Triggered, a sync var of 0xF24
	airlockPhase      = 59    // Phase, 0xF24's own clock (0 shut, 1 opening, 2 open, 3 open untriggered, 4 closing, 5 shut triggered)
	airlockOpenState  = 1     // 0xF24 n2 (state 1): the Anim state of the open clip 014:11
	airlockCloseState = 2     // 0xF24 n3 (state 2): the Anim state of the close clip 014:15
)

// Horizon Lunar Colony's airlock (community list: "doors to the outside are not opening"). The pads 0x5BF/0x5CB (definition 1BD4,
// graphs 0xF24 + 0xFCB, at -18.56 7.98 -6.54) search the bodies within 1 m of themselves (0xFCB n9, m_radius 1) that stand inside the
// volume of 0x800001BA (n5: the entities tagged 0x408; a 2.8 m box round the pads); while one does, n23 holds 0x834 on the world, and
// every 0xF24 door (the pads and the outer door 0x1B9, definition 1BB6 with four hulls) takes it as #2016 Triggered: each new trigger
// toggles the doors, the open clip 014:11 then the close clip 014:15, 8 s each. The map objects' search measured a body at one point,
// 1 m over its feet: a body on the pad (feet 2 cm over its origin) was 1.02 m away, so nothing ever opened. It is measured as the
// base search measures it: the nearest point of its capsule, less its radius. Checked: the
// pad stepped on from four sides, in the setup, the live round and after point A falls; each step toggles Triggered on the server
// and on the client (clientview), the client has the toggle's Anim state on, and the outer door's hulls leave their rest box on
// each odd toggle and come back to it on each even one (open -> close -> open -> close -> open -> close; solid.shut). And the spawn
// doors (0xD32): the attackers' first spawn's open at the round's start, the forward spawn's when A falls.
func TestS87HorizonAirlockOpensForABodyOnItsPadFromEverySide(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	game, ok := deps.Maps.Find(guidname.MapHorizonLunarColony, guidname.ModeAssault, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Horizon Lunar Colony Assault in the map list")
	}
	mode := game.ModeGUID
	for i := 0; library.WorldWhenReady(guidname.MapHorizonLunarColony, game.Name, &mode) == nil; i++ {
		if i > 3000 {
			t.Fatal("no collision for Horizon")
		}
		time.Sleep(100 * time.Millisecond)
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	views := []*clientview.Client{viewOf(t, a, ps[0]), viewOf(t, a, ps[1])}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	attacking := expr.ToInt(modeVar(a.m.modePlay.mode, modeAttacking), 1)
	attacker, view := ps[attacking], views[attacking]

	var pads []*mapobjs.Runner
	var outer *solid
	for _, r := range a.m.objects.Runners {
		if r.Instance(airlockPadGraph) != nil {
			pads = append(pads, r)
		}
	}
	for i := range a.m.solids {
		if s := &a.m.solids[i]; s.runner != nil && s.runner.Instance(airlockGraph) != nil && s.runner.Instance(airlockPadGraph) == nil {
			outer = s
		}
	}
	if len(pads) == 0 || outer == nil {
		t.Fatalf("Horizon: %d airlock pads, outer door found %v", len(pads), outer != nil)
	}
	pad := pads[0].Position
	doorOpened := map[uint32]bool{}
	seen := map[*Player]int{}
	ack := func() {
		for _, p := range ps {
			box := a.boxes[p]
			for ; seen[p] < len(box.entities); seen[p]++ {
				u := box.entities[seen[p]]
				if ack, ok := u.Stream.(interface{ Arrived(int) }); ok {
					ack.Arrived(u.ChunkLast)
				}
			}
		}
	}
	var hold *[3]float64 // where the attacker is kept this tick
	a.onTick = func() {
		if hold != nil && attacker.hasBody {
			attacker.mover.Relocate(*hold)
		}
	}
	step := func() {
		a.step()
		ack()
		for _, k := range a.m.doors {
			if sd := &a.m.solids[k]; !sd.shut() {
				doorOpened[sd.object.Entity()] = true
			}
		}
	}
	triggered := func() (server, client bool) {
		return expr.Truthy(outer.runner.Var(airlockTrigger)), expr.Truthy(view.Var(outer.object.Entity(), airlockGraph, airlockTrigger))
	}
	away := [3]float64{pad[0] + 6, pad[1], pad[2]}
	toggles := 0
	// visit stands the attacker on the pad from one side for 1 s and then 6 m off it for 9 s: the doors toggle once
	visit := func(when string, side [3]float64) {
		at := [3]float64{pad[0] + side[0], pad[1] + 0.02, pad[2] + side[2]}
		hold = &at
		var onServer, onClient bool
		for range 62 {
			step()
			s, c := triggered()
			onServer, onClient = onServer || s, onClient || c
		}
		if !onServer || !onClient {
			t.Errorf("%s: a body on the pad (offset %.1f %.1f) triggered the airlock on the server %v, on the client %v", when, side[0], side[2], onServer, onClient)
			hold = nil
			return
		}
		toggles++
		opening := toggles%2 == 1 // each trigger toggles the doors: the odd ones open them, the even ones close them
		hold = &away
		played := false // the client has the toggle's Anim state on (0xF24 s1 the open clip 014:11, s2 the close clip 014:15)
		for range 62 * 9 {
			step()
			played = played || view.State(outer.object.Entity(), airlockGraph, map[bool]int{true: airlockOpenState, false: airlockCloseState}[opening])
		}
		if s, c := triggered(); s || c {
			t.Errorf("%s: the airlock is still triggered 9 s after the body left the pad (server %v, client %v)", when, s, c)
		}
		phase := expr.ToInt(outer.runner.Var(airlockPhase), -1)
		if !played {
			t.Errorf("%s: toggle %d (opening %v): the client never had the airlock's Anim state on", when, toggles, opening)
		}
		if opening && outer.shut() {
			t.Errorf("%s: toggle %d opened the airlock but the outer door's hulls are still shut (phase %d)", when, toggles, phase)
		}
		if !opening && !outer.shut() {
			t.Errorf("%s: toggle %d closed the airlock but the outer door's hulls are not back where it stands shut (phase %d, box %v, rest %v)",
				when, toggles, phase, outer.low, outer.slide.restLow)
		}
		hold = nil
	}
	sides := [][3]float64{{0.9, 0, 0}, {-0.9, 0, 0}, {0, 0, 0.9}, {0, 0, -0.9}}

	for i := 0; i < 62*120 && modeStage(a) != stageSetup && modeStage(a) != stageRound; i++ {
		a.skipIdle(ps[0], 0, 1)
		step()
	}
	if modeStage(a) == stageSetup {
		visit("setup", sides[0])
	}
	for i := 0; i < 62*120 && modeStage(a) != stageRound; i++ {
		a.skipIdle(ps[0], stageSetup)
		step()
	}
	if modeStage(a) != stageRound {
		t.Fatalf("no live round in 120 s (stage %d)", modeStage(a))
	}
	for _, side := range sides {
		visit("round live", side)
	}
	if len(doorOpened) == 0 {
		t.Error("no spawn door opened at the round's start")
	}

	// point A: the attacker stands on it until the phase end names the next point
	first, _ := modeVar(a.m.modePlay.mode, modePhaseEnd).(expr.Entity)
	var stand [3]float64
	for _, r := range controlPoints(a) {
		if r.Entity() == first.ID {
			stand = pointGoal(r)
		}
	}
	hold = &stand
	fell := false
	for i := 0; i < 62*300 && !a.m.Finished() && !fell; i++ {
		step()
		end, _ := modeVar(a.m.modePlay.mode, modePhaseEnd).(expr.Entity)
		fell = end.ID != first.ID
	}
	hold = nil
	if !fell {
		t.Fatal("point A did not fall in 300 s")
	}
	for range 62 * 2 {
		step()
	}
	for _, k := range a.m.doors {
		if e := a.m.solids[k].object.Entity(); !doorOpened[e] && a.m.solids[k].runner.Instance(airlockGraph) == nil {
			t.Errorf("spawn door %X never opened by the time A fell", e)
		}
	}
	visit("after A", sides[1])
}
