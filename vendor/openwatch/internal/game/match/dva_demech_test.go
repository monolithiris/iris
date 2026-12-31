// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/binary"
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// Catches: D.Va's mech blowing up on every client in the frame its health ran out. Its graph holds it at zero
// (0x276 n22) for its breakdown, ejects the pilot at 1 s and lets go after it, but the zero that went out made the client count it
// dead at once (live 2026-12-02: no breakdown, no eject seen, the wreck at the hit).
// Built as mechVersus is, but the foe's view is made before the spawn, so that it has the mech's create.
func TestDVasMechBreaksDownBeforeItDies(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	sizes := [2]int{1, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	a, foe := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
	s.order = []*Player{a, foe}
	view := viewOf(t, s.a, foe)
	s.a.spawn(a)
	s.a.spawn(foe)
	s.a.pick(a, dva)
	s.a.pick(foe, tankHero)
	s.a.run(1)
	for i := 0; i < 20 && a.handingOver(); i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	d := a.driven()
	if d == nil {
		t.Fatal("D.Va's controls never reached the mech")
	}
	mech := d.pet.ID
	s.drive(0.1, actor{a, steady(input{})})
	s.placeFrom(a, a, [3]float64{0, 0, 30}) // clear of the spawn room
	s.placeFrom(foe, a, [3]float64{0, 0, 10})
	s.drive(0.5, actor{a, steady(input{})})
	if now, ok := healthOnly(view, mech); !ok || now <= noHealth {
		t.Fatalf("the foe's client shows the mech at %v (known %v) before the hit", now, ok)
	}
	at := combat.Vec(d.mover.Position)
	at[1]++
	s.a.m.combat.Explode(foe, at, func(float64) float64 { return 5000 }, 3)
	const tick = 0.016
	ejected, died := -1.0, -1.0
	for i := range 250 {
		s.drive(tick, actor{a, steady(input{})})
		t0 := float64(i+1) * tick
		if ejected < 0 && a.driving == nil {
			ejected = t0
		}
		now, _ := healthOnly(view, mech)
		if died < 0 && (now <= noHealth || !view.Exists(mech)) {
			died = t0
		}
		if now >= 0.5 {
			t.Fatalf("the foe's client shows the broken mech at %v health %.2f s after the hit: a HUD would show it above 0", now, t0)
		}
	}
	if ejected < 0.9 || ejected > 1.2 {
		t.Errorf("the pilot was ejected %.2f s after the hit, want about 1 s (0x276 n15 to n5)", ejected)
	}
	if died < ejected+0.1 || died > 2 {
		t.Errorf("the foe's client counted the mech dead %.2f s after the hit, the pilot ejected at %.2f s: want it after the eject, when n22 lets go", died, ejected)
	}
}

// Catches: D.Va driving her broken mech on until the eject (#799). 0x276 n11 stops it with an entry on #33, which the HUD graph's own
// entry (0x1CF n25, on #253 <= 0) covered while the mech's graphs were told a health they take for 0.
func TestDVasBrokenMechStandsStill(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	for _, tc := range []struct {
		name            string
		before, buttons int
	}{{"walking", 0, 0}, {"boosting", btnShift, 0}, {"boosting after the hit", 0, btnShift}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes)) },
				sceneHero{"Alpha", heroGUID(t, testDeps(t), "D.Va"), 0}, sceneHero{"Bravo", tankHero, 1})
			s.acked = map[*Player]int{} // the controls go over once her client took the mech
			a, foe := s.order[0], s.order[1]
			for i := 0; i < 20 && a.handingOver(); i++ {
				s.drive(0.1, actor{a, steady(input{})})
			}
			d := a.driven()
			if d == nil {
				t.Fatal("D.Va's controls never reached the mech")
			}
			s.placeFrom(a, a, [3]float64{0, 0, 30}) // clear of the spawn room
			s.placeFrom(foe, a, [3]float64{8, 0, 0})
			from := d.mover.Position
			s.drive(0.5, actor{a, steady(input{forward: 127, buttons: tc.before, held: true})})
			if went := planar(from, d.mover.Position); went < 1 {
				t.Fatalf("the whole mech moved %.2f m in 0.5 s", went)
			}
			at := combat.Vec(d.mover.Position)
			at[1]++
			s.a.m.combat.Explode(foe, at, func(float64) float64 { return 5000 }, 3)
			s.drive(0.2, actor{a, steady(input{forward: 127, buttons: tc.buttons, held: true})}) // it slows down
			from = d.mover.Position
			s.drive(0.6, actor{a, steady(input{forward: 127, buttons: tc.buttons, held: true})})
			if a.driving == nil {
				t.Fatal("the pilot was ejected before the breakdown was over")
			}
			if went := planar(from, d.mover.Position); went > 0.05 {
				t.Errorf("the broken mech moved %.2f m in 0.6 s", went)
			}
			s.drive(1.5, actor{a, steady(input{})})
			if dead := d.script.Comp.EntityVar(0xFD, false); dead == nil || expr.Float(dead.Value()) != 0 {
				t.Errorf("the graphs of the exploded mech read the health %v, want 0", dead.Value())
			}
		})
	}
}

// Catches: D.Va's destroyed mech still taking WASD and Jump inputs across the 1 s breakdown before pilot eject.
// When heldHealth sat below expr.Epsilon (or #253 was written as 0), 0x1CF n24 (#253 <= 0) pushed priority 99 onto
// #33 and preempted 0x276 n11 (priority 25), preventing 0x276 n10 (MovementMod locking inputs while keeping momentum)
// from running.
func TestDVasDestroyedMechBlocksMovementInputsWhileKeepingMomentum(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		moving bool
	}{
		{"stationary", false},
		{"moving", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dva := heroGUID(t, testDeps(t), "D.Va")
			sizes := [2]int{1, 1}
			s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
				d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, practice(sizes))
			}), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
			a, foe := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
			s.order = []*Player{a, foe}
			s.a.spawn(a)
			s.a.spawn(foe)
			s.a.pick(a, dva)
			s.a.pick(foe, tankHero)
			s.a.run(1)
			for i := 0; i < 20 && a.handingOver(); i++ {
				s.drive(0.1, actor{a, steady(input{})})
			}
			d := a.driven()
			if d == nil {
				t.Fatal("D.Va's controls never reached the mech")
			}
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(foe, a, [3]float64{0, 0, 10})
			s.drive(0.4, actor{a, steady(input{})})
			if tc.moving {
				s.drive(0.4, actor{a, steady(input{forward: 127})})
				if d.mover.Velocity[2] < 4.5 {
					t.Fatalf("moving mech only reached %.2f m/s before destruction", d.mover.Velocity[2])
				}
			}
			at := combat.Vec(d.mover.Position)
			at[1]++
			s.a.m.combat.Explode(foe, at, func(float64) float64 { return 5000 }, 3)
			// Let the tick's scripts process depletion before feeding post-destruction movement inputs.
			s.drive(0.016, actor{a, steady(input{})})
			afterDepletePos := d.mover.Position
			afterDepleteVel := d.mover.Velocity
			if tc.moving && afterDepleteVel[2] <= 0.5 {
				t.Fatalf("moving mech lost its momentum immediately on depletion (vel=%.2f)", afterDepleteVel[2])
			}
			var hasLockMod, hasDeathStack bool
			for _, inst := range d.script.Comp.Instances() {
				if inst.Stopped {
					continue
				}
				if inst.Graph.Index == 0x276 && inst.State(5).Active {
					hasLockMod = true
				}
				if inst.Graph.Index == 0x1CF && inst.State(14).Active {
					hasDeathStack = true
				}
			}
			if !hasLockMod {
				t.Fatalf("0x276 movement lock state (s=5) did not start on mech depletion")
			}
			if hasDeathStack {
				t.Fatalf("0x1CF death stack (s=14) preempted 0x276 breakdown while mech is heldAtZero")
			}
			// Hold forward + strafe right + jump throughout the entire breakdown until pilot ejects.
			holdIn := steady(input{forward: 127, side: 127, buttons: btnJump})
			ejected := false
			for tick := 1; tick <= 80; tick++ {
				s.drive(0.016, actor{a, holdIn})
				if a.driving == nil {
					ejected = true
					break
				}
				if thr := d.mover.Throttles(); thr[0] != 0 || thr[1] != 0 {
					t.Fatalf("tick %d: destroyed mech accepted throttles %v", tick, thr)
				}
				if math.Abs(d.mover.Velocity[0]) > 1e-3 {
					t.Fatalf("tick %d: destroyed mech strafed laterally (vx=%.4f)", tick, d.mover.Velocity[0])
				}
				if d.mover.Velocity[1] > 0.1 {
					t.Fatalf("tick %d: destroyed mech jumped during breakdown (vy=%.3f)", tick, d.mover.Velocity[1])
				}
			}
			if !ejected {
				t.Fatal("pilot did not eject after mech breakdown")
			}
			if !tc.moving {
				moved := math.Hypot(d.mover.Position[0]-afterDepletePos[0], d.mover.Position[2]-afterDepletePos[2])
				if moved > 1e-3 {
					t.Errorf("stationary destroyed mech moved %.4f m under W+D+Jump, want 0", moved)
				}
			} else if d.mover.Velocity[2] > 0.5 {
				t.Errorf("moving destroyed mech kept running at %.2f m/s at eject instead of decaying its initial momentum", d.mover.Velocity[2])
			}
		})
	}
}

func planar(a, b [3]float64) float64 { return math.Hypot(a[0]-b[0], a[2]-b[2]) }

// noHealth is the client's dead test on a body's health pools.
const noHealth = 1.1920929e-07

// healthOnly is the sum of the current amounts of an entity's health pools (type 0) as its client has them: what the client's
// dead test reads, without armour and shields (clientview.Health adds those).
func healthOnly(c *clientview.Client, entity uint32) (now float64, known bool) {
	e := c.Entity(entity)
	if e == nil {
		return 0, false
	}
	for k, part := range e.Pools {
		if part == nil || k >= world.PoolsPerKind {
			continue
		}
		known = true
		if binary.LittleEndian.Uint32(part[0:]) != 0 {
			now += float64(math.Float32frombits(binary.LittleEndian.Uint32(part[8:])))
		}
	}
	return now, known
}
