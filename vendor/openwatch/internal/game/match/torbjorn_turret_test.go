// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// torbTurretOf is Torbjörn's turret (004:28B7, the landing entity of his shift volley 0x16C5 n3); nil when none stands.
func torbTurretOf(s *scene) *entities.Entity {
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x28B7 && !e.Died() {
			return e
		}
	}
	return nil
}

// torbScene is Torbjörn 30 m from his spawn on a floor (y = 1) with an enemy 6 m ahead, his shift pressed looking down; it
// answers the turret after seconds (nil when none), its health then (now, most) and the enemy's health lost.
func torbScene(t *testing.T, seconds float64, trace func(s *scene, turret *entities.Entity, at float64)) (turret *entities.Entity, now, most, lost float64) {
	t.Helper()
	return torbSceneOn(t, seconds, nil, trace)
}

// torbSceneOn is torbScene on the stage floor with the blocks a function gives for the place Torbjörn stands at (a first scene
// on the bench floor finds it); the bench floor when blocks is nil.
func torbSceneOn(t *testing.T, seconds float64, blocks func(torb [3]float64) []block, trace func(s *scene, turret *entities.Entity, at float64)) (turret *entities.Entity, now, most, lost float64) {
	t.Helper()
	return torbSceneFull(t, seconds, blocks, trace, 6, -1, btnShift)
}

// torbSceneThen is torbScene with the enemy 200 m behind and the shift pressed again (0.1 s) at again seconds.
func torbSceneThen(t *testing.T, seconds float64, trace func(s *scene, turret *entities.Entity, at float64), again float64) {
	t.Helper()
	torbSceneFull(t, seconds, nil, trace, -200, again, btnShift)
}

// torbSceneThenButton is torbSceneThen with another button pressed at again.
func torbSceneThenButton(t *testing.T, seconds float64, trace func(s *scene, turret *entities.Entity, at float64), again float64, button int) {
	t.Helper()
	torbSceneFull(t, seconds, nil, trace, -200, again, button)
}

func torbSceneFull(t *testing.T, seconds float64, blocks func(torb [3]float64) []block, trace func(s *scene, turret *entities.Entity, at float64), foeZ, again float64, button int) (turret *entities.Entity, now, most, lost float64) {
	t.Helper()
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	lib := floorLibrary(t, practice([2]int{1, 1}))
	if blocks != nil {
		first := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = lib }, sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", tankHero, 1})
		first.placeFrom(first.order[0], first.order[0], [3]float64{0, 0, 30})
		lib = stageLibrary(t, practice([2]int{1, 1}), blocks(first.order[0].mover.Position)...)
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = lib },
		sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, foeZ})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	for at := 0.0; at < seconds; at += 0.5 {
		if at == again {
			second := press
			second.buttons = button
			s.drive(0.1, actor{a, steady(second)}, actor{foe, steady(input{})})
			s.drive(0.4, actor{a, steady(look)}, actor{foe, steady(input{})})
		} else {
			s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
		}
		if trace != nil {
			trace(s, torbTurretOf(s), at+0.5)
		}
	}
	turret = torbTurretOf(s)
	if turret != nil {
		if v := s.a.m.combat.Vitals(turret.ID); v != nil {
			now, most = v.Total(), v.MostTotal()
		}
	}
	return turret, now, most, before - healthOf(s, foe)
}

// Catches: Torbjörn's turret controller (0x0070 on 012B) that never saw its turret built. n65/n68 watch the pawn's variables
// (STUConfigVarGetPrimaryPossessedEntity().id(888)/.id(639); 639 is the build progress 1688 n28 chases to 2) and n35 (#639 >= 1) / n8 (#639 < 3) gate the
// fire control on the copy; a made entity's world answered every other entity's variable with null, so #639 stayed null and
// the live turret (w59, 2026-10-29) "never fired". Fails without entities.entityWorld.EntityVar.
func TestTorbjornsTurretControllerSeesItsTurretBuilt(t *testing.T) {
	t.Parallel()
	var copied expr.Value
	turret, now, most, _ := torbScene(t, 4, func(s *scene, e *entities.Entity, at float64) {
		for _, x := range s.madeAll() {
			if e == nil || x.Pawn != e.ID || x.Component() == nil {
				continue
			}
			for _, inst := range x.Component().Instances() {
				for _, v := range inst.Vars() {
					if inst.Graph.Index == 0x70 && v.ID == 639 {
						copied = v.Value()
					}
				}
			}
		}
	})
	if turret == nil {
		t.Fatalf("no turret 4 s after Torbjörn's shift")
	}
	if most <= 0 || now < most-1e-6 { // its build heal comes in 0.2 s updates: a sum of shares
		t.Fatalf("the turret has %g of %g health 4 s after landing, want built to full", now, most)
	}
	if expr.Float(copied) < 2 {
		t.Fatalf("the turret controller's copy of its pawn's build progress #639 is %v 4 s after landing, want 2", copied)
	}
}

// Catches: Torbjörn's turret that pressed its fire control and ran its volley (1689 n28 -> n3/n6, 15 a shot: m_projectileImpact
// m_physicsImpulse) but hurt nobody, as a made entity's volley shots had no consumer (only players' and bots' were resolved; lv5).
// The enemy 6 m ahead must lose health to whole shots once the turret is built. Fails without match.madeShots.
func TestTorbjornsTurretShootsAnEnemyInRange(t *testing.T) {
	t.Parallel()
	var losses []float64
	var amount expr.Value
	last := -1.0
	turret, _, _, lost := torbScene(t, 7, func(s *scene, e *entities.Entity, at float64) {
		h := healthOf(s, s.order[1])
		if last >= 0 && h < last {
			losses = append(losses, last-h)
		}
		last = h
		if e != nil && e.Component() != nil {
			for _, inst := range e.Component().Instances() {
				for _, v := range inst.Vars() {
					if inst.Graph.Index == 0x1689 && v.ID == 476 {
						amount = v.Value()
					}
				}
			}
		}
	})
	if turret == nil {
		t.Fatalf("no turret 7 s after Torbjörn's shift")
	}
	if lost <= 0 {
		t.Fatalf("the enemy 6 m from Torbjörn's turret lost no health in 7 s, want the turret's shots")
	}
	// 1689 n3: numShotsPerSecond 4, one projectile a shot, ModifyHealth amount #476: two shots each half second
	want := 2 * expr.Float(amount)
	if want <= 0 || len(losses) < 4 {
		t.Fatalf("the turret's #476 is %v and the enemy lost health in %d half seconds (%v), want a shot amount and steady fire", amount, len(losses), losses)
	}
	for _, l := range losses[1 : len(losses)-1] {
		if l != want {
			t.Fatalf("the enemy lost %v per half second (%v), want 2 shots of #476 = %g", l, losses, want)
		}
	}
}

// Catches: Torbjörn's turret that shot an enemy behind a wall (user, live w156: "it is trying to shoot through walls"): a made
// controller's engage (entities.Set.engage, the target message 0x0070 n23 writes into its target variable) took the nearest foe
// within the engage distance with no sight ray, as a filler bot's engage does (match.visibleFoe). A wall 4 m ahead of
// Torbjörn hides the enemy 6 m ahead: the turret must not hurt it. Fails without entities.SightHost.
func TestTorbjornsTurretDoesNotShootAnEnemyBehindAWall(t *testing.T) {
	t.Parallel()
	wall := func(at [3]float64) []block {
		return []block{{at[0] - 20, at[0] + 20, 1, 12, at[2] + 3.6, at[2] + 4.2}}
	}
	var held uint32
	turret, _, _, lost := torbSceneOn(t, 7, wall, func(s *scene, e *entities.Entity, at float64) {
		if e != nil && held == 0 {
			held, _, _, _ = s.a.m.made.ShooterAim(e.ID)
		}
	})
	if turret == nil {
		t.Fatalf("no turret 7 s after Torbjörn's shift")
	}
	if held != 0 {
		t.Fatalf("Torbjörn's turret (at %v) engaged entity %08X behind a wall, want no target", turret.Position, held)
	}
	if lost > 0 {
		t.Fatalf("the enemy behind a wall lost %g health to Torbjörn's turret (at %v), want none: the turret sees no foe", lost, turret.Position)
	}
}

func TestTorbjornsTurretKeepsFireOverLowCoverOnlyWithAClearMuzzle(t *testing.T) {
	wall := func(at [3]float64) []block {
		return []block{{at[0] - 20, at[0] + 20, 1, 1.96, at[2] + 3.6, at[2] + 4.2}}
	}
	var blocked, fired bool
	turret, _, _, lost := torbSceneOn(t, 7, wall, func(s *scene, e *entities.Entity, elapsed float64) {
		if e == nil || elapsed < 3 {
			return
		}
		m := s.a.m
		foe := s.order[1].feet()
		foe[1] += zoneHeight
		for _, point := range [...]uint64{0x0DC0000000000005, 0x0DC0000000000007} {
			muzzle, ok := (searchWorld{m}).HardPoint(e.ID, point)
			blocked = blocked || (ok && !m.lineClear(muzzle, foe, m.deps.castCategory(m.deps.Names.SightFilter())))
		}
		_, _, heard := m.combat.LastWeaponSound(e.ID)
		fired = fired || heard
	})
	if turret == nil || !blocked {
		t.Fatal("the turret's muzzle never stood behind the low cover")
	}
	if fired || lost != 0 {
		t.Fatalf("turret behind low cover fired=%v and dealt %g damage", fired, lost)
	}
}

// Catches: Torbjörn's thrown kit (volley 0x16C5 n3: stick with fuse 0, no graphs of its own) drawn next to the turret it
// leaves. The attach finishes a fuse-0 stick (Projectile_Stop: finished byte +0xD4, the system's finish
// +0xB0, as at an expiry), so the drawn shot ends at the stop; it was left to its bound, and the client kept the kit (entxf
// A00C0000) standing 18 s by the turret (tt14, "turret drawn twice"). Fails without combat.stick's fuse-0 end of the shot or without RunsGraphs skipping a NoGraph entry (the kit 004:2931 has one).
func TestTorbjornsKitGoesWhenItsTurretStands(t *testing.T) {
	t.Parallel()
	var live int
	turret, _, _, _ := torbScene(t, 1.5, func(s *scene, e *entities.Entity, at float64) {
		if at == 1.5 {
			live = len(s.a.m.combat.Projectiles().Shots())
		}
	})
	if turret == nil {
		t.Fatal("no turret stands")
	}
	if live != 0 {
		t.Fatalf("%d drawn shots still live 1.5 s after the throw with the turret standing, want the kit's ended", live)
	}
}

// TestTheTurretDoesNotWearTheDuplicateLook: graph 0x25B4 (MirroredHeroes) on Torbjorn's turret switches at n4 on
// "#27 IsClone || pawn IsClone || STUConfigVarGetHeroGameplayEntityDef(HeroOf(pawn)) == Echo's entity 004:2593"; its true side (s8, s10 -> CO s9 ->
// effect 030:3398, EMCE material 026:3C3) is Echo's duplicate voxel look the client drew on every turret. STUConfigVarGetHeroGameplayEntityDef
// answers the hero record's m_gameplayEntity; a made entity's world that held no roster answered true,
// and true == an asset is true, so the server held the true side and synced it.
func TestTheTurretDoesNotWearTheDuplicateLook(t *testing.T) {
	t.Parallel()
	var seen bool
	torbScene(t, 4, func(s *scene, e *entities.Entity, at float64) {
		if e == nil || at != 4 {
			return
		}
		for _, inst := range e.Component().Instances() {
			if inst.Graph.Index != 0x25B4 {
				continue
			}
			for _, st := range inst.States() {
				switch st.Node.Pos {
				case 4:
					seen = seen || st.Active
				case 12, 14:
					if st.Active {
						t.Errorf("25B4 n%d (s%d) active on the standing turret: the duplicate look's side", st.Node.Pos, st.Index)
					}
				}
			}
		}
	})
	if !seen {
		t.Fatal("the turret runs no 0x25B4 switch n4")
	}
}

// turretVolleyOn reports whether the turret's fire graph 0x1689 holds its fire button pressed (n1, the pressed side of LogicalButton n28 that runs the volleys n3/n6).
func turretVolleyOn(e *entities.Entity) bool {
	if e == nil || e.Component() == nil {
		return false
	}
	for _, inst := range e.Component().Instances() {
		if inst.Graph.Index != 0x1689 {
			continue
		}
		for _, st := range inst.States() {
			if st.Node.Pos == 1 && st.Active {
				return true
			}
		}
	}
	return false
}

// Catches: Torbjörn's turret that never stopped shooting (user, live: "did not stop shooting when it had no more targets").
// Once the enemy it fires at leaves its 40 m engage distance (0x0070 n4 m_maxRange) or dies, the controller must drop its
// target (ShooterAim 0) and release the pawn's fire button, so 0x1689's volleys (n3/n6 under LogicalButton n28) end.
func TestTorbjornsTurretStopsFiringWithoutATarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		gone func(s *scene)
	}{
		{"out of range", func(s *scene) { s.placeFrom(s.order[1], s.order[0], [3]float64{0, 0, 70}) }},
		{"dead", func(s *scene) { s.a.m.combat.Kill(s.order[1], nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var firedBefore, firingAfter bool
			var heldAfter uint32
			torbScene(t, 6, func(s *scene, e *entities.Entity, at float64) {
				switch {
				case at == 3.5:
					firedBefore = turretVolleyOn(e)
					tc.gone(s)
				case at >= 5 && e != nil:
					firingAfter = firingAfter || turretVolleyOn(e)
					if h, _, _, _ := s.a.m.made.ShooterAim(e.ID); h != 0 {
						heldAfter = h
					}
				}
			})
			if !firedBefore {
				t.Fatalf("the turret ran no volley 3.5 s after the throw with the enemy 6 m ahead")
			}
			if heldAfter != 0 || firingAfter {
				t.Fatalf("1.5 s after the enemy is %s the turret holds target %08X and runs a volley %v, want no target and no volley", tc.name, heldAfter, firingAfter)
			}
		})
	}
}

// Torbjörn redeploys while his turret stands (dd3): 16C5 n27 (Deploy Turret) starts on #6300e == 0 (the cooldown) and
// !#10467e, which n41 holds only while n48 is true: the turret alive (#679e.id(253) > 0) AND engaged (#795: 1689 n4 holds it
// true under n18, the 1 s Wait that n6's volley begin starts), hurt lately (#2143) or 0 < #1769 < 3. An idle, unhurt turret
// does not block it; the second turret stands and the keep limit (1688 n0 #478) kills the first. Guards the dd2 report
// "no second turret while one stands" (a live placement, not a server rule: this passed on the dd2 build too).
func TestTorbjornRedeploysWhileAnIdleTurretStands(t *testing.T) {
	t.Parallel()
	var first, second *entities.Entity
	var standing int
	torbSceneThen(t, 13, func(s *scene, e *entities.Entity, at float64) {
		if at == 1 {
			first = e
		}
		standing = 0
		for _, x := range s.madeAll() {
			if x.Definition&0xFFFF == 0x28B7 && !x.Died() {
				standing++
			}
		}
		second = e
	}, 11.5)
	if first == nil || second == nil || second == first {
		t.Fatalf("turrets: first %v, after the second press %v: want a new turret", first, second)
	}
	if standing != 1 || !first.Died() {
		t.Fatalf("%d turrets stand after the redeploy (first died %v), want 1: the keep limit kills the first", standing, first.Died())
	}
}

// Torbjorn's Interact (logical button 30, 16C5 n50 -> n51: the turret alive and not #1884 -> n44 sends 0x3F to #375) destroys his
// turret; 1688 n140 takes the message. Fails if the press does not reach the turret or its graph does not end it.
func TestTorbjornsInteractDestroysHisTurret(t *testing.T) {
	t.Parallel()
	var built, after *entities.Entity
	destroyed := false
	torbSceneThenButton(t, 8, func(s *scene, e *entities.Entity, at float64) {
		if at == 5 {
			built = e
		}
		after = e
		if built != nil && at > 5 && built.Died() {
			destroyed = true
		}
	}, 5.5, btnInteract)
	if built == nil {
		t.Fatal("no turret stood after 5 s")
	}
	if !destroyed {
		t.Fatalf("the turret %08X outlived Interact (standing now: %v)", built.ID, after)
	}
}

// TestATurretsMasterIsItsPetMaster: Torbjörn's turret (28B7, a STUPetComponent definition) is his pet for the observers'
// private effects, not the enemy's, and his
// own entity is no pet of the enemy. Catches: an effect parented to a turret withheld from its master's client.
func TestATurretsMasterIsItsPetMaster(t *testing.T) {
	t.Parallel()
	checked := false
	torbScene(t, 3, func(s *scene, turret *entities.Entity, _ float64) {
		if turret == nil || checked {
			return
		}
		checked = true
		torb, foe := s.order[0], s.order[1]
		if !torb.MastersPet(turret.ID) || foe.MastersPet(turret.ID) || foe.MastersPet(torb.body) {
			t.Errorf("pet masters: Torbjörn of his turret %v, the enemy of it %v, the enemy of Torbjörn %v, want true, false, false",
				torb.MastersPet(turret.ID), foe.MastersPet(turret.ID), foe.MastersPet(torb.body))
		}
		master := turret.Master
		turret.Master = foe.entity // a pet his body made that another masters: the client checks the master alone
		if torb.MastersPet(turret.ID) || !foe.MastersPet(turret.ID) {
			t.Errorf("a turret Torbjörn's body made, mastered by the enemy: Torbjörn %v, the enemy %v, want false, true",
				torb.MastersPet(turret.ID), foe.MastersPet(turret.ID))
		}
		turret.Master = master
	})
	if !checked {
		t.Fatal("no turret after 3 s")
	}
}

// Torbjörn's turret tells him it is gone twice, on its health at 0 (1688 n139) and on its dead flag (n2), and 16C5 n60 sets the
// deploy cooldown to the full 10 s (#15787e) when the turret counted as engaged (#10467e), half of it otherwise. Fails while the
// dead flag reaches the turret's graphs a tick after its health: the second message then finds it no longer engaged (5 s).
func TestTorbjornWaitsTenSecondsAfterHisTurretIsDestroyedInAFight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		foeZ     float64
		destroy  func(s *scene, a, foe *Player, turret *entities.Entity)
		min, max float64
	}{
		{"shot down", 8, shootDown, 9.5, 11},
		{"destroyed with Interact in a fight", 8, pressInteract, 9.5, 11},
		{"destroyed with Interact while idle", -200, pressInteract, 4.5, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := torbRedeployAfter(t, tc.foeZ, tc.destroy); got < tc.min || got > tc.max {
				t.Fatalf("a new turret stood %.2f s after the first was %s, want %.0f s", got, tc.name, (tc.min+tc.max)/2)
			}
		})
	}
}

var torbLook = input{pitch: 4000, held: true}

func shootDown(s *scene, a, foe *Player, turret *entities.Entity) {
	shoot := func(int) input {
		yaw, pitch := aimAt(eyeOf(foe), [3]float64{turret.Position.X, turret.Position.Y + 0.6, turret.Position.Z})
		return input{buttons: btnPrimary, held: true, yaw: wrapYaw(int(math.Round(yaw))), pitch: int(math.Round(pitch))}
	}
	for end := 8.0; end > 0 && !turret.Died(); end -= 0.05 {
		s.drive(0.05, actor{a, steady(torbLook)}, actor{foe, shoot})
	}
}

func pressInteract(s *scene, a, foe *Player, turret *entities.Entity) {
	press := torbLook
	press.buttons = btnInteract
	s.drive(0.1, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(0.2, actor{a, steady(torbLook)}, actor{foe, steady(input{})})
}

// torbRedeployAfter is the seconds from the destroy of Torbjörn's first turret (3.5 s after its throw, a Soldier foeZ m ahead)
// to the next one his shift, pressed every 0.25 s, puts down.
func torbRedeployAfter(t *testing.T, foeZ float64, destroy func(s *scene, a, foe *Player, turret *entities.Entity)) float64 {
	t.Helper()
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", guidname.HeroSoldier76, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, foeZ})
	press := torbLook
	press.buttons = btnShift
	s.drive(0.3, actor{a, steady(torbLook)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(3.5, actor{a, steady(torbLook)}, actor{foe, steady(input{})})
	first := torbTurretOf(s)
	if first == nil {
		t.Fatal("no turret 3.5 s after the throw")
	}
	if fighting := turretVolleyOn(first); fighting != (foeZ > 0) {
		t.Fatalf("the turret fights %v with the enemy %.0f m ahead", fighting, foeZ)
	}
	destroy(s, a, foe, first)
	if !first.Died() {
		t.Fatalf("the turret %08X outlived its destroy (health %.0f)", first.ID, s.a.m.combat.Vitals(first.ID).Total())
	}
	for elapsed := 0.25; elapsed <= 12; elapsed += 0.25 {
		s.drive(0.1, actor{a, steady(press)}, actor{foe, steady(input{})})
		s.drive(0.15, actor{a, steady(torbLook)}, actor{foe, steady(input{})})
		if e := torbTurretOf(s); e != nil && e != first {
			return elapsed
		}
	}
	t.Fatal("no new turret 12 s after the first was destroyed")
	return 0
}
