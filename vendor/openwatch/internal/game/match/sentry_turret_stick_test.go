// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// turretOf is Symmetra's Sentry Turret (004:2658, the projectile entity of her shift volley 0x157E n30); nil when none stands.
func turretOf(s *scene) *entities.Entity {
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x2658 {
			return e
		}
	}
	return nil
}

// turretScene is Symmetra 30 m from her spawn on a floor (y = 1) with an enemy 5 m ahead, her shift pressed looking down; it
// answers the turret 0.5 s and seconds after the press (nil when gone), its place then, the enemy's health lost and the shot
// records (ch2 of her body) her own client was queued in the 0.5 s after the press, and whether her client was queued a create
// of the turret that stands at the end.
func turretScene(t *testing.T, seconds float64) (early, late *entities.Entity, at [3]float64, lost float64, records int, created bool) {
	t.Helper()
	var symmetra uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Symmetra" {
			symmetra = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", symmetra, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	box := a.out.(*reelTap).out.(*testBox)
	queued := len(box.entities)
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(0.45, actor{a, steady(look)}, actor{foe, steady(input{})})
	early = turretOf(s)
	for _, u := range box.entities[queued:] {
		if u.Entity == a.Body() && u.Ch2 != nil {
			records++
		}
	}
	s.drive(seconds, actor{a, steady(look)}, actor{foe, steady(input{})})
	late = turretOf(s)
	if late != nil {
		at = [3]float64{late.Position.X, late.Position.Y, late.Position.Z}
		for _, u := range box.entities[queued:] {
			created = created || (u.Entity == late.ID && u.Op == world.OpCreate)
		}
	}
	return early, late, at, before - healthOf(s, foe), records, created
}

// Catches: the Sentry Turret taken away the moment it sticks. Its volley's stick block (0x157E n30 m_projectileSticky) sticks on every
// surface with fuse m_maxLifetimeOnceStuck = 0 (Projectile_Stop) and pauses the lifetime while stuck (m_pauseLifetimeWhileStuck = 1, hold m_stickDuration =
// 999); the stop finished the projectile AND ended its entity, which is the turret itself (graphs 0x157F/0x1590), so nothing
// stayed on the floor. Fails without combat's stop keeping an own-graph entity.
func TestSymmetrasSentryTurretStaysWhereItSticks(t *testing.T) {
	t.Parallel()
	early, late, at, _, _, _ := turretScene(t, 3)
	if early == nil {
		t.Fatalf("no turret 0.5 s after Symmetra's shift")
	}
	if late == nil || late.ID != early.ID {
		t.Fatalf("the turret %d is gone 3.5 s after the shift (now %v)", early.ID, late)
	}
	if math.Abs(at[1]-1) > 0.1 {
		t.Fatalf("the turret stands at %v 3.5 s after the shift, want on the floor (y = 1)", at)
	}
}

// Catches: a stuck Sentry Turret that never hurts an enemy in its range. The beam 0x1590 (n23 button 20 -> n1 -> n7 -> n4 ->
// n9 TrackRay n10 #535 n3 ModifyHealth #476 = 40 a second, n22) stacks its target #536 from STUConfigVarGetAITarget (: the
// fire-control slot of F7262B36(self), the controller 0x0256), which had no evaluator and no made-pawn controller; n9 runs from
// the turret's hard point 0x06 to the target's 0x01, which the server did not place, and the made entity's world cast no ray.
// Fails without each (0 health lost). The beam runs only once the turret is fully deployed (the controller's fire hint
// 0x0191 n8 ends when #639 >= 1: stick, Wait 0.5 s, ChaseVar 0x157F n7; TestSymmetrasSentryTurretHoldsFireUntilDeployed), about
// 1.6 s after the shift, so about 1.85 s of the 3.45 s: 40/s gives ~74.
func TestSymmetrasSentryTurretDamagesAnEnemyInRange(t *testing.T) {
	t.Parallel()
	_, late, _, lost, _, _ := turretScene(t, 3)
	if late == nil {
		t.Fatalf("no turret 3.5 s after Symmetra's shift")
	}
	if lost < 40*1.5 || lost > 40*2.3 {
		t.Fatalf("the enemy 5 m ahead lost %g health in 3.45 s beside the turret, want 40 a second from deploy, about 1.85 s (60..92)", lost)
	}
}

// Catches: the stock client never seeing the Sentry Turret. Its volley 0x157E n30 resolves to ShotsOnly (lifetime 0: sync
// LET_GAME_DECIDE 2) and does not predict (m_localPrediction 0), so no client runs it (runs a volley on its owner only for
// sync 3 or prediction) and no projectile entity carries it: its shot record is all a client draws it from. launch sent none for
// a ShotsOnly projectile volley, and ShotSeen skipped the owner. Fails without both.
func TestSymmetrasSentryTurretShotIsSentToHerClient(t *testing.T) {
	t.Parallel()
	_, _, _, _, records, _ := turretScene(t, 0)
	if records == 0 {
		t.Fatalf("Symmetra's client was queued no shot record of her body in the 0.5 s after her shift")
	}
}

// Catches: the live Sentry Turret (w59, 2026-10-29: "damages on impact, never sticks, no turret") that stood and fired on the
// server alone. Its entity 0x2658 was made Unshown, as a flown projectile's is (the clients make their own from the shot), but
// a ShotsOnly volley's record carries no projectile entity, so no client had one: the stock client drew the shot's tracer and
// the hit marks (25001) of a turret it was never told of. Fails without combat's stop showing the entity that stays.
func TestSymmetrasSentryTurretIsShownToHerClientWhenItSticks(t *testing.T) {
	t.Parallel()
	_, late, _, _, _, created := turretScene(t, 1)
	if late == nil {
		t.Fatalf("no turret 1.5 s after Symmetra's shift")
	}
	if !created {
		t.Fatalf("the turret %08X stands 1.5 s after the shift but Symmetra's client was queued no create of it", late.ID)
	}
}

// Catches: the live Sentry Turret drawn at the map's origin (w86, 2026-10-29: "turrets spawn on the map's 0,0,0 point rather
// than where you aim"). Its definition has the heroes' movement component (STUMirroredAnimComponent): the client draws such an entity from
// that component's state, as it draws a door (hasMovement), and the server sent its create alone, no movement record. The
// headless tests read the server's place, which was right. Fails without madeMovements.
func TestSymmetrasSentryTurretHasAMovementRecordWhereItStands(t *testing.T) {
	t.Parallel()
	var symmetra uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Symmetra" {
			symmetra = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", symmetra, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(1.45, actor{a, steady(look)}, actor{foe, steady(input{})})
	turret := turretOf(s)
	if turret == nil {
		t.Fatalf("no turret 1.5 s after Symmetra's shift")
	}
	for _, u := range s.a.m.RemoteMovements(a) {
		if u.Entity == turret.ID && u.Movement != nil {
			p := u.Movement.Position
			if math.Hypot(p[0]-turret.Position.X, p[2]-turret.Position.Z) > 0.01 || math.Abs(p[1]-turret.Position.Y) > 0.01 {
				t.Fatalf("the turret's record places it at %v, the server has it at %v", p, turret.Position)
			}
			return
		}
	}
	t.Fatalf("the turret %08X stands at %v but Symmetra's client got no movement record of it", turret.ID, turret.Position)
}
