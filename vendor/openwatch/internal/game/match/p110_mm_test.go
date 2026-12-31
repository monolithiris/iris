// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// gaTarget is #536 of Mercy's Guardian Angel graph (0x6E) instance: the ally n110 flies her to.
func gaTarget(p *Player) uint32 {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x6E {
			if v := inst.FindVar(expr.InstanceScope, 536, false); v != nil {
				return expr.ToEntity(v.Value())
			}
		}
	}
	return 0
}

// trainingShot is the Practice Range training bots' shot (003:1476): a made entity with no health component and no team of
// its own, so the client's filter word of it (component 26, which its create does not carry) is 0.
const trainingShot = guidname.EntityTrainingBotShot

// p110_mm (live 1103, Boi; autotest 20261103-174000-p110_mm-run at 100 ms): Guardian Angel cast at a Practice Range Friendly Bot
// (client #536 = C0001010) was corrected 137 ms later to the server's #536 = A0040060, a made entity (a training bot's shot
// flying by), and the client flew to the shot's place: "you can change Guardian Angel's target mid-flight". The client's
// TrackTargets tests each candidate's filter word and a made entity's word is
// what its component 26 gave (FilterWord), 0 here: the search's all-of mask (0x6E n15: m_requiresBitmask = 1) refuses it. The server's
// search read a word of 0 as unknown and fell back on the legacy fields (no relation asked: anything but itself), so the shot
// passed. Played at a 230 ms round trip (ackDelay): the server's target is the one the client's corrections carry.
func TestGuardianAngelPassesOverAShotWithNoFilterWord(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Mercy", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	drive := ackedDrive(s, p)
	s.a.ackDelay(p, pingTrip, nil)
	drive(1, nil)
	mv := p.mover
	m := s.a.m
	var ally, foe *bots.Bot
	for _, b := range m.bots {
		switch {
		case b.Dead:
		case ally == nil && m.friendlyBot(p, b):
			ally = b
		case foe == nil && !m.friendlyBot(p, b):
			foe = b
		}
	}
	if ally == nil || foe == nil {
		t.Fatal("no Friendly Bot or training bot in the data")
	}
	for _, b := range m.bots { // the others out of the way
		if b != ally {
			b.Place([3]float64{mv.Position[0] + 50, mv.Position[1], mv.Position[2] - 50}, [3]float64{}, 0, m.tick)
		}
	}
	ally.Place([3]float64{mv.Position[0] + 1, mv.Position[1], mv.Position[2] + 12}, [3]float64{}, 0, m.tick) // yaw 0: forward is +z
	drive(0.1, nil)
	at := expr.Vec3{X: mv.Position[0], Y: mv.Position[1] + 1.6, Z: mv.Position[2] + 8} // on the crosshair, 8 m ahead
	shot, ok := m.madeSet().MakeEntity(nodes.Making{Maker: foe.Entity, Definition: trainingShot, Position: at})
	if !ok {
		t.Fatal("the training bot's shot was not made")
	}
	e := m.made.Get(shot)
	t.Logf("shot %X word %X team %d", shot, e.FilterWord(), m.madeTeam(e))
	var picked uint32
	for i := range 6 {
		in := input{}
		if i < 2 {
			in.buttons = 0x08 // Shift
		}
		if e := m.made.Get(shot); e != nil { // the shot stays on the crosshair while the search runs
			e.Position = at
		}
		drive(0.016, &in)
		if target := gaTarget(p); target != 0 && picked == 0 {
			picked = target
		}
	}
	gap := math.Hypot(ally.Position[0]-mv.Position[0], ally.Position[2]-mv.Position[2])
	t.Logf("Guardian Angel's target %X (ally %X, shot %X), %.2f m from the ally", picked, ally.Entity, shot, gap)
	if picked != ally.Entity {
		t.Errorf("Guardian Angel took %X, not the Friendly Bot %X: a made entity whose filter word is 0 passed its search (the client's test refuses it)", picked, ally.Entity)
	}
}

// p110_mm (live 1103, Boi): Moira's Biotic Grasp "targets nothing for a split second sometimes". Its lock (0xF76 n208 ->
// #375, filter kinds 64, enemies) is the same search: a word-less made entity of no team (an enemy's shot crossing the beam)
// counted as an enemy of any kind under the legacy reading, so the lock took the shot and was empty when the shot went. The
// client's test refuses a word of 0 (no kind bit 64). Moira holds the beam straight ahead with the shot on it 5 m out while
// the enemy stands 3 m to the side (off the 0.5 m beam); then he steps onto the line: the beam must never hold the shot.
func TestBioticGraspNeverHoldsAShotWithNoFilterWord(t *testing.T) {
	t.Parallel()
	var moira uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Moira" {
			moira = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", moira, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.a.ackDelay(a, pingTrip, nil)
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{3, 0, 8})
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	m := s.a.m
	yaw, pitch, _ := toward(a, [3]float64{a.mover.Position[0], a.mover.Position[1] + 1.6, a.mover.Position[2] + 8})
	var shot uint32
	var at expr.Vec3
	onShot, onFoe := 0, 0
	for i := range 90 {
		if i == 0 {
			eye := a.mover.Position
			at = expr.Vec3{X: eye[0], Y: eye[1] + 1.6, Z: eye[2] + 5}
			var ok bool
			if shot, ok = m.madeSet().MakeEntity(nodes.Making{Maker: foe.body, Definition: trainingShot, Position: at}); !ok {
				t.Fatal("the shot was not made")
			}
			t.Logf("shot %X word %X at %.3v", shot, m.made.Get(shot).FilterWord(), at)
		}
		if i == 45 {
			s.placeFrom(foe, a, [3]float64{0, 0, 8})
		}
		if e := m.made.Get(shot); e != nil {
			e.Position = at
		}
		s.drive(0.016, actor{a, steady(input{buttons: btnSecondary, held: true, yaw: yaw, pitch: pitch})}, actor{foe, steady(input{})})
		if l := graspTargets(a); len(l) > 0 {
			switch expr.ToEntity(l[0]) {
			case shot:
				onShot++
			case foe.body:
				onFoe++
			}
		}
	}
	t.Logf("the beam held the shot %d ticks, the enemy %d", onShot, onFoe)
	if onShot > 0 {
		t.Errorf("Biotic Grasp held the shot %X (filter word 0) for %d ticks: the client's lock refuses it", shot, onShot)
	}
	if onFoe == 0 {
		t.Errorf("Biotic Grasp never held the enemy once he stood on the beam")
	}
}

// gaAbilityOn reports which of Guardian Angel's two Ability states (0x6E n41, Shift held: the hold mode; n46, the toggle mode)
// is active.
func gaAbilityOn(p *Player) (hold, toggle bool) {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph == nil || inst.Graph.Index != 0x6E {
			continue
		}
		for _, s := range inst.States() {
			switch {
			case !s.Active || s.Node == nil:
			case s.Node.Pos == 41:
				hold = true
			case s.Node.Pos == 46:
				toggle = true
			}
		}
	}
	return hold, toggle
}

// p110_mm: Guardian Angel's hold mode (the control #7780 "Toggle Guardian Angel" off: 0x6E n47 #7780 || STUConfigVarIsEntityAIBot() false
// takes n41, the Ability on logical button 35 held) was never tested. Mercy holds Shift at ally A 15 m ahead, turns to ally B
// at her right mid-flight and keeps holding: she must arrive at A, at a 230 ms round trip (ackDelay).
func TestGuardianAngelInHoldModeKeepsItsTargetWhenMercyTurnsMidFlight(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{3, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p, a, b := s.a.join(1, "Mercy", 0), s.a.join(2, "A", 0), s.a.join(3, "B", 0)
	s.order = append(s.order, p, a, b)
	for _, q := range []*Player{p, a, b} {
		s.a.spawn(q)
	}
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	s.a.pick(a, heroGUID(t, deps, "Soldier: 76"))
	s.a.pick(b, heroGUID(t, deps, "Soldier: 76"))
	drive := ackedDrive(s, p)
	s.a.ackDelay(p, pingTrip, nil)
	drive(1, nil)
	p.bodyScript.Comp.Set(7780, false) // Toggle Guardian Angel off
	mv := p.mover
	a.mover.Relocate([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 15})
	b.mover.Relocate([3]float64{mv.Position[0] + 15, mv.Position[1], mv.Position[2]})
	drive(0.1, nil)
	gap := func(q *Player) float64 {
		return math.Hypot(q.mover.Position[0]-mv.Position[0], q.mover.Position[2]-mv.Position[2])
	}
	sawHold, sawToggle := false, false
	for i := range 90 {
		in := input{buttons: 0x08, held: true}
		if i >= 8 {
			in.yaw = 16384 // a quarter turn: facing +x, at B
		}
		drive(0.016, &in)
		hold, toggle := gaAbilityOn(p)
		sawHold, sawToggle = sawHold || hold, sawToggle || toggle
		if target := gaTarget(p); target != 0 && target != a.body {
			t.Fatalf("tick %d: Guardian Angel's target is %X, not A (%X)", i, target, a.body)
		}
	}
	t.Logf("hold state seen %v, toggle state seen %v; %.2f m from A, %.2f m from B", sawHold, sawToggle, gap(a), gap(b))
	if !sawHold || sawToggle {
		t.Errorf("with Toggle Guardian Angel off the hold Ability n41 must run (seen %v) and n46 not (seen %v)", sawHold, sawToggle)
	}
	if ga, gb := gap(a), gap(b); ga > 5 || gb < ga {
		t.Errorf("Mercy ended %.2f m from A (cast at) and %.2f m from B (turned to): the target changed mid-flight", ga, gb)
	}
}
