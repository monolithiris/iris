// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// fogStage is a match with the fog on (off for on = false) on a floor with one face across x 20 to 21 and z -10 to 10, 10 m high, of
// the given categories: a viewer at the origin and a body 40 m off on the x axis (past fogHear) have it between them.
func fogStage(t *testing.T, on bool, face uint16) (a *bench, viewer, enemy, mate *Player) {
	t.Helper()
	s := fogStageOf(t, on, face, strikeHero, strikeHero)
	return s.a, s.order[0], s.order[2], s.order[1]
}

// fogStageOf is fogStage with the viewer's and the enemy's hero; the order is the viewer, its mate and the enemy.
func fogStageOf(t *testing.T, on bool, face uint16, viewerHero, enemyHero uint64) *scene {
	t.Helper()
	game := practice([2]int{2, 1})
	var triangles []collision.Triangle9
	var masks []uint16
	for _, b := range []struct {
		block
		mask uint16
	}{{stageFloor, collision.Kept | collision.Sightline}, {block{20, 21, 0, 11, -10, 10}, face}} {
		for _, tri := range blockTriangles(b.block) {
			triangles, masks = append(triangles, tri), append(masks, b.mask)
		}
	}
	library := stageLibraryOf(t, game, triangles, masks, make([]uint16, len(triangles)))
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) {
		d.Collision = library
		if on {
			d.Settings.Body = switchLookup(map[string]string{bodyscript.EnvFog: "on"})
		}
	}, sceneHero{"Viewer", viewerHero, 0}, sceneHero{"Mate", strikeHero, 0}, sceneHero{"Enemy", enemyHero, 1})
	s.acked = map[*Player]int{} // the clients answer, as a possession waits for
	viewer, mate, enemy := s.order[0], s.order[1], s.order[2]
	viewer.mover.Relocate([3]float64{0, 1, 0})
	enemy.mover.Relocate(fogBehindIt)
	mate.mover.Relocate([3]float64{40, 1, -2})
	return s
}

// inMech lets D.Va take her mech's controls and puts both at a place.
func inMech(t *testing.T, s *scene, dva *Player, at [3]float64) uint32 {
	t.Helper()
	idle := steady(input{})
	s.drive(2, actor{s.order[0], idle}, actor{s.order[1], idle}, actor{s.order[2], idle})
	d := dva.driven()
	if d == nil {
		t.Fatal("D.Va has no mech")
	}
	d.mover.Relocate(at)
	dva.mover.Relocate(at)
	return d.pet.ID
}

const fogWall = collision.Kept | collision.Sightline

var (
	fogBehindIt = [3]float64{40, 1, 0}
	fogInSight  = [3]float64{40, 1, 30}
)

// told runs the ticks and reports whether the viewer's client got a movement record of the body in the last of them.
func (a *bench) told(viewer *Player, body uint32, ticks int) bool {
	var updates []*world.EntityUpdate
	for range ticks {
		a.step()
		updates = a.m.RemoteMovements(viewer)
	}
	for _, u := range updates {
		if u.Entity == body && u.Movement != nil {
			return true
		}
	}
	return false
}

// An enemy behind a wall and out of hearing gets no record on the viewer's client, and one in the frame it comes into sight. Its
// teammate behind the same wall gets one all along.
func TestTheFogKeepsAnEnemyBehindAWallFromTheClient(t *testing.T) {
	a, viewer, enemy, mate := fogStage(t, true, fogWall)
	if a.told(viewer, enemy.body, fogHold+10) {
		t.Error("the enemy behind the wall had its record sent")
	}
	if !a.told(viewer, mate.body, 1) {
		t.Error("the teammate behind the wall had none")
	}
	enemy.mover.Relocate(fogInSight)
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the enemy that came into sight had none in that frame")
	}
}

// By default everyone's record goes, and so does an enemy's behind a window, which stops the shots and not the sight.
func TestTheFogHidesNobodyByDefaultNorBehindAWindow(t *testing.T) {
	a, viewer, enemy, _ := fogStage(t, false, fogWall)
	if !a.told(viewer, enemy.body, fogHold+10) {
		t.Error("the switch is not set and the enemy had no record")
	}
	a, viewer, enemy, _ = fogStage(t, true, collision.Kept)
	if !a.told(viewer, enemy.body, fogHold+10) {
		t.Error("the enemy behind a window had no record")
	}
}

// Who shoots or uses an ability is heard, who is revealed is seen by everyone, and a viewer without a living body is told everything.
func TestTheFogShowsWhoIsHeardOrRevealed(t *testing.T) {
	a, viewer, enemy, _ := fogStage(t, true, fogWall)
	hidden := func(when string) {
		t.Helper()
		if a.told(viewer, enemy.body, fogLoud+fogHold+10) {
			t.Fatalf("%s: the enemy behind the wall had its record sent", when)
		}
	}
	hidden("at first")
	a.m.fogHeard(enemy, abilityOne)
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the enemy that used an ability had no record")
	}
	hidden("long after the ability")
	enemy.bodyScript.Comp.EntityVar(fogRevealed, true).SetBase(true)
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the revealed enemy had no record")
	}
	enemy.bodyScript.Comp.EntityVar(fogRevealed, true).SetBase(false)
	hidden("after the reveal")
	a.m.deps.Comms = &comms.Tables{Tags: map[uint64][]uint64{viewer.ownBodyGUID(): {fogTracker}}}
	hidden("unhurt, from a viewer who tracks the hurt")
	health := &a.m.combat.Vitals(enemy.body).Now[world.HealthPool]
	whole := *health
	*health = 0.4 * whole
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the hurt enemy had no record on the client that outlines it")
	}
	*health = whole
	hidden("healed")
	near := enemy.mover.Position
	near[0] = fogHear - 1
	enemy.mover.Relocate(near)
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the enemy whose steps are heard had no record")
	}
}

// The client still has a hidden enemy where it was last shown. When the viewer comes to see that place it is told where the enemy is.
func TestTheFogLeavesNoBodyWhereNobodyIs(t *testing.T) {
	a, viewer, enemy, _ := fogStage(t, true, fogWall)
	if a.told(viewer, enemy.body, fogHold+10) {
		t.Fatal("the enemy behind the wall had its record sent")
	}
	enemy.mover.Relocate([3]float64{25, 1, -9})
	if a.told(viewer, enemy.body, 10) {
		t.Fatal("the enemy that moved behind the wall had its record sent")
	}
	viewer.mover.Relocate([3]float64{5, 1, 35}) // sees past the wall's end the place the enemy left, and not the enemy
	if !a.told(viewer, enemy.body, 2) {
		t.Error("the viewer sees the place the enemy left and was not told where it is")
	}
}

// What the client is not told still goes to the reels and to the hit tests' ring.
func TestTheFogKeepsTheRecordsForTheReelsAndTheHitTests(t *testing.T) {
	a, viewer, enemy, _ := fogStage(t, true, fogWall)
	if a.told(viewer, enemy.body, fogHold+10) {
		t.Fatal("the enemy behind the wall had its record sent")
	}
	kept := false
	for _, u := range a.m.reels.Records(viewer.reelKey(), a.m.tick, a.m.tick) {
		kept = kept || u.Entity == enemy.body && u.Movement != nil
	}
	if !kept {
		t.Error("the viewer's reel has no record of the enemy")
	}
	ring := viewer.bodyViews[enemy.body].ring
	if newest := ring[len(ring)-1].tick; newest < a.m.tick-1 {
		t.Errorf("the hit tests' newest record is of tick %d, now is %d", newest, a.m.tick)
	}
}

// Catches: the pilot's record, which tells where the hidden mech is, or a hurt mech that its unhurt pilot speaks for.
func TestTheFogHidesThePilotWithHerMech(t *testing.T) {
	s := fogStageOf(t, true, fogWall, strikeHero, guidname.HeroDVa)
	a, viewer, dva := s.a, s.order[0], s.order[2]
	mech := inMech(t, s, dva, fogBehindIt)
	if a.told(viewer, mech, fogLoud+fogHold+10) || a.told(viewer, dva.body, 1) {
		t.Error("the mech behind the wall, or the pilot in it, had its record sent")
	}
	a.m.deps.Comms = &comms.Tables{Tags: map[uint64][]uint64{viewer.ownBodyGUID(): {fogTracker}}}
	health := &a.m.combat.Vitals(mech).Now
	whole := *health
	for i := range health {
		health[i] *= 0.4
	}
	if !a.told(viewer, mech, 1) {
		t.Error("the hurt mech had no record on the client that outlines it")
	}
	*health = whole
	if a.told(viewer, mech, fogHold+10) {
		t.Fatal("the healed mech behind the wall had its record sent")
	}
	dva.driven().mover.Relocate(fogInSight)
	dva.mover.Relocate(fogInSight)
	if !a.told(viewer, mech, 1) || !a.told(viewer, dva.body, 1) {
		t.Error("the mech in sight, or the pilot in it, had no record")
	}
}

// Catches: a viewer whose client outlines the hurt by the body it steers (Echo's copy of Sombra) judged by its own body.
func TestTheFogAsksTheSteeredBodyWhoItTracks(t *testing.T) {
	s := fogStageOf(t, true, fogWall, guidname.HeroDVa, strikeHero)
	a, viewer, enemy := s.a, s.order[0], s.order[2]
	inMech(t, s, viewer, [3]float64{0, 1, 0})
	enemy.mover.Relocate(fogBehindIt)
	a.m.deps.Comms = &comms.Tables{Tags: map[uint64][]uint64{viewer.bodyGUID(): {fogTracker}}}
	if a.told(viewer, enemy.body, fogLoud+fogHold+10) {
		t.Fatal("the unhurt enemy behind the wall had its record sent")
	}
	a.m.combat.Vitals(enemy.body).Now[world.HealthPool] *= 0.4
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the hurt enemy had no record on the client that outlines it")
	}
}

// Catches: a player who looks down from above (Meteor Strike) shown the enemies where they were before.
func TestTheFogShowsEveryoneFromAbove(t *testing.T) {
	s := fogStageOf(t, true, fogWall, guidname.HeroDoomfist, strikeHero)
	a, viewer, enemy := s.a, s.order[0], s.order[2]
	if a.told(viewer, enemy.body, fogHold+10) {
		t.Fatal("the enemy behind the wall had its record sent")
	}
	if _, err := a.m.FillUltimate(viewer, 1); err != nil {
		t.Fatal(err)
	}
	idle := actor{enemy, steady(input{})}
	s.drive(0.05, actor{viewer, steady(input{held: true, buttons: btnUltimate})}, idle)
	for i := 0; i < 200 && !viewer.mover.TopDown(); i++ {
		s.drive(0.016, actor{viewer, steady(input{})}, idle)
	}
	if !viewer.mover.TopDown() {
		t.Fatal("no view from above 3 s after the press")
	}
	if !a.told(viewer, enemy.body, 1) {
		t.Error("the enemy had no record for the viewer above")
	}
}
