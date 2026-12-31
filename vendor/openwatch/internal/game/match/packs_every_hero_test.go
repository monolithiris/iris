// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
)

// packHeroes are the heroes a pack is tried on: every class of body (health only, armour, shields, D.Va's mech).
var packHeroes = []struct {
	name string
	hero uint64
}{
	{"Soldier76", guidname.HeroSoldier76}, {"Torbjorn", guidname.HeroTorbjorn}, {"DVa", guidname.HeroDVa},
	{"Reinhardt", guidname.HeroReinhardt}, {"Doomfist", guidname.HeroDoomfist}, {"Zenyatta", guidname.HeroZenyatta},
	{"Widowmaker", guidname.HeroWidowmaker}, {"Sombra", guidname.HeroSombra}, {"WreckingBall", guidname.HeroWreckingBall},
	{"Bastion", guidname.HeroBastion}, {"Orisa", guidname.HeroOrisa}, {"Sigma", guidname.HeroSigma},
}

// eichenwaldeHalloween is the map of the free-for-all cases: Deathmatch plays there with small packs.
const eichenwaldeHalloween = 0x08000000000007F4

// packModes are a team mode and the free-for-all one.
func packModes() map[string]func(t *testing.T) *bench {
	return map[string]func(t *testing.T) *bench{
		"Team": func(t *testing.T) *bench { return newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil)) },
		"FFA": func(t *testing.T) *bench {
			game, ok := testDeps(t).Maps.Find(eichenwaldeHalloween, guidname.ModeDeathmatch, "Deathmatch", true, []int{2})
			if !ok {
				t.Fatal("no Eichenwalde (Halloween) Deathmatch")
			}
			return newBenchCard(t, game, 7, nil)
		},
	}
}

// A hurt hero of every class standing on a small pack is healed by it (its 75) and the pack goes, in a team mode (the Practice
// Range) and in free-for-all (Deathmatch): the pack's 0x46 n12 volume has no team there and 0x33 n29 asks only that the body be
// hurt, a hero (filter accept 1) and not dead (reject 16). D.Va is her mech.
func TestAHurtHeroOfEveryClassIsHealedByAPack(t *testing.T) {
	t.Parallel()
	for mode, newBench := range packModes() {
		for _, h := range packHeroes {
			t.Run(mode+"/"+h.name, func(t *testing.T) {
				t.Parallel()
				a := newBench(t)
				p := a.join(1, "A", 0)
				a.spawn(p)
				a.pick(p, h.hero)
				for sec := 0; sec < 90 && mode == "FFA" && modeStage(a) < stageRound; sec++ {
					a.run(1)
				}
				a.run(3)
				if !p.hasBody {
					t.Fatal("no body")
				}
				var pad *mapobjs.Runner
				for _, r := range padsOf(a) {
					if _, small := r.Runs(packs.SmallRoot); small && packs.Here(r) {
						pad = r
						break
					}
				}
				if pad == nil {
					t.Fatal("no small pack")
				}
				at, _, _ := pad.Pose()
				a.onTick = func() { p.mover.Relocate(at) }
				a.run(0.2)
				if !packs.Here(pad) {
					t.Fatal("a body at full health took the pack")
				}
				hurtBody(a, p, 100)
				sub, _ := a.m.combat.Resolve(p.body)
				before := sub.Vitals.Total()
				a.run(1)
				got := sub.Vitals.Total() - before
				if got <= 0 || packs.Here(pad) {
					t.Fatalf("healed %.0f (from %.0f of %.0f), pack present %t, team %d", got, before, sub.Vitals.MostTotal(), packs.Here(pad), p.team)
				}
				t.Logf("healed %.0f from %.0f of %.0f at pad %.2f,%.2f,%.2f", got, before, sub.Vitals.MostTotal(), at[0], at[1], at[2])
			})
		}
	}
}

// D.Va driving her mech (the two-entity model: the controls drive the mech pet, her own body is parked in it) is healed by a
// pack the mech stands on, in a team mode and in free-for-all: the mech's own graph runs the pickup finder (0x33 n30) and the
// pack's heal (0x46 n0) names it. Players: "d.va with Meka can't heal with a healthPack".
func TestADrivenMechIsHealedByAPack(t *testing.T) {
	t.Parallel()
	benches := map[string]func(t *testing.T) *bench{ // the scene's client acknowledges, and a floor holds the mech: the handover waits for both
		"Team": func(t *testing.T) *bench {
			game := practice([2]int{1, 0})
			return newBenchWith(t, game, func(d *Deps) { d.Collision = floorLibrary(t, game) })
		},
		"FFA": func(t *testing.T) *bench {
			game, ok := testDeps(t).Maps.Find(eichenwaldeHalloween, guidname.ModeDeathmatch, "Deathmatch", true, []int{2})
			if !ok {
				t.Fatal("no Eichenwalde (Halloween) Deathmatch")
			}
			return newBenchCard(t, game, 7, func(d *Deps) { d.Collision = floorLibrary(t, game) })
		},
	}
	for mode, newBench := range benches {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s := &scene{t: t, a: newBench(t), frames: map[*Player]uint32{}, acked: map[*Player]int{}}
			a := s.a
			p := a.join(1, "A", 0)
			s.order = []*Player{p}
			a.spawn(p)
			a.pick(p, guidname.HeroDVa)
			a.run(1)
			for sec := 0; sec < 90 && mode == "FFA" && modeStage(a) < stageRound; sec++ {
				s.drive(1, actor{p, steady(input{})})
			}
			for i := 0; i < 40 && p.driven() == nil; i++ {
				s.drive(0.1, actor{p, steady(input{})})
			}
			d := p.driven()
			if d == nil {
				t.Fatal("D.Va's controls never reached the mech")
			}
			mech := d.pet.ID
			var pad *mapobjs.Runner
			for _, r := range padsOf(a) {
				if _, small := r.Runs(packs.SmallRoot); small && packs.Here(r) {
					pad = r
					break
				}
			}
			if pad == nil {
				t.Fatal("no small pack")
			}
			at, _, _ := pad.Pose()
			a.onTick = func() {
				if d := p.driven(); d != nil {
					d.mover.Relocate(at)
				}
			}
			s.drive(0.3, actor{p, steady(input{})})
			if !packs.Here(pad) {
				t.Fatal("a mech at full health took the pack")
			}
			a.m.combat.LowerTo(mech, 0.4)
			sub, _ := a.m.combat.Resolve(mech)
			before := sub.Vitals.Total()
			s.drive(1.2, actor{p, steady(input{})})
			got := sub.Vitals.Total() - before
			if got != 75 || packs.Here(pad) {
				t.Fatalf("the mech healed %.0f (from %.0f of %.0f), pack present %t; want 75 and the pack taken", got, before, sub.Vitals.MostTotal(), packs.Here(pad))
			}
		})
	}
}
