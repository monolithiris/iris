// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/aimsheet"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/vec"
)

// Catches: a Deflect or a barrier that counts for a shot only from the frame its shooter's client had, so a player who raised it in time
// was hit through it for the shooter's round trip, and one lowered on the server that kept stopping shots. What another body has on is
// the server's present for every shot (combat deflectionOn); only the places are rewound. The shooter's client had no frame from
// after the change in either case, and its view is at that frame. The second case also proves the same shots reach the body.
// Fails when the on or off is taken from the shooter's frames.
func TestAShotMeetsAShieldAsItIsOnTheServer(t *testing.T) {
	t.Parallel()
	const settle = 1.5 // s
	for _, c := range []struct {
		shooter, target string
		pitch           int
		button          int
		seconds         float64 // short: at the end of a long one the client views a frame from after the change
	}{
		{"Soldier: 76", "Genji", 250, btnAbility2, 0.2}, // a little down, at the chest
		{"Soldier: 76", "Reinhardt", 0, btnSecondary, 0.2},
		{"Soldier: 76", "Brigitte", 250, btnSecondary, 0.2}, // a little down: the lines the raised barrier covers that meet her behind it
		{"Roadhog", "Reinhardt", 0, btnSecondary, 0.2},
		{"Zarya", "Reinhardt", 0, btnSecondary, 0.4},
	} {
		for _, raised := range []bool{true, false} {
			name := c.shooter + " at " + c.target + ", ended"
			if raised {
				name = c.shooter + " at " + c.target + ", raised"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
					sceneHero{"Alpha", heroNamed(t, c.shooter), 0}, sceneHero{"Bravo", heroNamed(t, c.target), 1})
				a, b := s.order[0], s.order[1]
				s.placeFrom(a, a, [3]float64{0, 0, 30})
				s.placeFrom(b, a, [3]float64{0, 0, 8})
				aim := input{yaw: hk20Yaw(a, b), pitch: c.pitch}
				face := input{yaw: hk20Yaw(b, a)}
				shield := face
				shield.buttons, shield.held = c.button, true
				on := func() bool {
					if len(b.Script().DeflectBoxes()) > 0 {
						return true
					}
					for _, target := range (arena{m: s.a.m}).MadeTargets(guidname.FilterDefaultShot, a.body) {
						if e := s.a.m.made.Get(target.Entity); e != nil && madeMeetsCasts(e) {
							return true
						}
					}
					return false
				}
				until := func(want bool, in input) {
					for range 200 {
						s.drive(0.016, actor{a, steady(aim)}, actor{b, steady(in)})
						if on() == want {
							return
						}
					}
					t.Fatalf("the shield did not turn on (%v)", want)
				}
				s.drive(settle, actor{a, steady(aim)}, actor{b, steady(face)})
				until(true, shield)
				holds := shield
				if !raised {
					until(false, face)
					holds = face
				}
				a.ackedFrame = s.a.tick - 1
				health := healthOf(s, b)
				fire := aim
				fire.buttons, fire.held = btnPrimary, true
				s.drive(c.seconds, actor{a, heldView(s, a, fire)}, actor{b, steady(holds)})
				switch lost := health - healthOf(s, b); {
				case raised && lost != 0:
					t.Errorf("%s lost %.0f behind a shield that was on", c.target, lost)
				case !raised && lost <= 0:
					t.Errorf("%s lost %.0f with the shield off, want a hit", c.target, lost)
				}
			})
		}
	}
}

// Catches: a statescript cast of a player's own command (madeHit under Match.seenAt) that meets a barrier the server no longer has
// because the player's client had not yet the frame it went in, where a shot of the same command passes.
func TestACastOfACommandMeetsABarrierAsItIsOnTheServer(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Brigitte", "Reinhardt"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Soldier", guidname.HeroSoldier76, 0}, sceneHero{hero, heroNamed(t, hero), 1})
			so, b := s.order[0], s.order[1]
			s.placeFrom(so, so, [3]float64{0, 0, 30})
			s.placeFrom(b, so, [3]float64{0, 0, 8})
			aim := input{yaw: hk20Yaw(so, b)}
			face := input{yaw: hk20Yaw(b, so)}
			raise := face
			raise.buttons, raise.held = btnSecondary, true
			s.drive(1.5, actor{so, steady(aim)}, actor{b, steady(raise)})
			m := s.a.m
			from := [3]float64{so.mover.Position[0], so.mover.Position[1] + 1.5, so.mover.Position[2]}
			to := [3]float64{b.mover.Position[0], b.mover.Position[1] + 1, b.mover.Position[2]}
			facts, _ := searchWorld{m}.Facts(so.body)
			cast := func() bool {
				m.seenAt = &seenView{tick: float64(so.ackedFrame), self: so.body, viewer: so}
				defer func() { m.seenAt = nil }()
				_, _, met := m.madeHit(from, vec.Normalize(vec.Sub(to, from)), vec.Length(vec.Sub(to, from)), collision.Shots,
					guidname.FilterDefaultShot, facts, func(uint32) bool { return false })
				return met
			}
			targets := (arena{m: m}).MadeTargets(guidname.FilterDefaultShot, so.body)
			if len(targets) != 1 || !cast() {
				t.Fatalf("%d cast targets with the barrier raised, want 1 that the cast meets", len(targets))
			}
			barrier := m.made.Get(targets[0].Entity)
			for range 60 {
				s.drive(0.016, actor{so, steady(aim)}, actor{b, steady(face)})
				if barrier.Gone() || !madeMeetsCasts(barrier) {
					so.ackedFrame = s.a.tick - 1
					if cast() {
						t.Error("a cast met the barrier after it went")
					}
					return
				}
			}
			t.Fatal("the barrier was neither lowered nor gone")
		})
	}
}

// Catches: a projectile, its blast or a beam that a barrier Reinhardt has lowered still stops, because it still stands in the shooter's
// view. The shooter's view is 150 ms back and he fires all the time while the barrier goes up and down: hits must land in the ticks
// after a drop in which he still sees it. Fails when a projectile's step, its blast's sight (Pharah) or a statescript ray (Zarya)
// asks for the barriers of the shooter's frames: no hit lands then.
func TestALoweredBarrierStopsNothingItsShooterStillSeesItStop(t *testing.T) {
	t.Parallel()
	const delay, view = 150, 9 // ms, the whole ticks of it
	const past = 1             // ticks: a shuriken (60 m/s) between the barrier and him when it goes up still hits
	for _, hero := range []string{"Roadhog", "Genji", "Pharah", "Zarya"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			cycle := 46 // ticks: 27 with the barrier up; other lengths can miss a slow gun's shots
			if hero == "Zarya" {
				cycle = 60 // long enough down for a hit after its drop
			}
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
				d.Collision = modelFloorLibrary(t, practice([2]int{1, 1}))
				d.AimSheets = aimsheet.New(d.Collision.GameRoot, d.Graphs)
				d.AimSheets.Block = true
			}, sceneHero{"Alpha", heroNamed(t, hero), 0}, sceneHero{"Bravo", guidname.HeroReinhardt, 1})
			a, r := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(r, a, [3]float64{0, 0, 6})
			fire := input{yaw: hk20Yaw(a, r), pitch: 350, delay: delay, buttons: btnPrimary, held: true}
			face := input{yaw: hk20Yaw(r, a)}
			raise := face
			raise.buttons, raise.held = btnSecondary, true
			s.drive(1.2, actor{a, steady(input{yaw: fire.yaw, delay: delay})}, actor{r, steady(raise)})
			full := s.a.m.combat.Vitals(r.body)
			up := map[int]bool{} // by tick: the barrier stood at its end
			seen, raised := 0, 0 // raised: the tick the barrier last went up
			for i := range 500 {
				rein := raise
				if i%cycle > 26 {
					rein = face
				}
				full.SetTotal(full.MostTotal())
				for _, e := range s.madeOf(guidname.EntityBarrierField) {
					if v := s.a.m.combat.Vitals(e.ID); v != nil {
						v.SetTotal(v.MostTotal()) // it never breaks
					}
				}
				s.drive(0.016, actor{a, steady(fire)}, actor{r, steady(rein)})
				tick := s.a.tick
				for _, e := range s.madeOf(guidname.EntityBarrierField) {
					up[tick] = up[tick] || madeMeetsCasts(e)
				}
				if up[tick] && !up[tick-1] {
					raised = tick
				}
				switch hit := full.Total() < full.MostTotal(); {
				case hit && up[tick] && tick-raised > past:
					t.Errorf("a hit on Reinhardt %d ticks after his barrier went up", tick-raised)
				case hit && !up[tick] && up[tick-view+2]: // two ticks short: the view tick falls between two
					seen++
				}
			}
			if seen == 0 {
				t.Error("no hit on Reinhardt while his lowered barrier still stood in the shooter's view")
			}
		})
	}
}

// Catches: a shot stopped by Brigitte's barrier while it is phased. The lower begins a Phase Out on it at once (0x0EE4 n29's false
// branch, n38) and turns its shapes off a few ticks later (its pose category): a shot in between passes it as it passes a phased
// body (combat meetableMade). Fails without phasedTo there: the barrier stops the shots and is spared their damage.
func TestAShotPassesAPhasedBarrierWhoseShapesAreStillOn(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Soldier", guidname.HeroSoldier76, 0}, sceneHero{"Brigitte", heroNamed(t, "Brigitte"), 1})
	so, b := s.order[0], s.order[1]
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(b, so, [3]float64{0, 0, 8})
	aim := input{yaw: hk20Yaw(so, b), pitch: 250} // a little down: the lines the raised barrier covers that meet her behind it
	face := input{yaw: hk20Yaw(b, so)}
	raise := face
	raise.buttons, raise.held = btnSecondary, true
	s.drive(1.5, actor{so, steady(aim)}, actor{b, steady(raise)})
	targets := (arena{m: s.a.m}).MadeTargets(guidname.FilterDefaultShot, so.body)
	if len(targets) != 1 {
		t.Fatalf("%d cast targets with the barrier raised, want 1", len(targets))
	}
	barrier := s.a.m.made.Get(targets[0].Entity)
	phased := func() bool { p, _ := nodes.PhasedOut(barrier.Component(), s.a.m.deps.Names); return p }
	if phased() {
		t.Fatal("the raised barrier is phased")
	}
	for i := 0; !phased(); i++ {
		if i == 60 {
			t.Fatal("the barrier was not phased by the lower")
		}
		s.drive(0.016, actor{so, steady(aim)}, actor{b, steady(face)})
	}
	health, pool := healthOf(s, b), s.a.m.combat.Vitals(barrier.ID).Total()
	fire := aim
	fire.buttons, fire.held = btnPrimary, true
	ticks := 0
	for ; phased() && madeMeetsCasts(barrier) && healthOf(s, b) == health; ticks++ {
		s.drive(0.016, actor{so, steady(fire)}, actor{b, steady(face)})
	}
	if ticks == 0 || !phased() || !madeMeetsCasts(barrier) || healthOf(s, b) >= health {
		t.Errorf("Brigitte lost %.0f in %d ticks with the barrier phased and its shapes on (phased %v, on %v), want a hit", health-healthOf(s, b), ticks,
			phased(), madeMeetsCasts(barrier))
	}
	if took := pool - s.a.m.combat.Vitals(barrier.ID).Total(); took != 0 {
		t.Errorf("the phased barrier lost %.0f, want 0", took)
	}
}
