// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Catches: a boost command that puts no aura on the hero or the wrong one, one lost at the death or that stays after it is used
// again, and a Nano Boost whose glow (0xB9F #672) fades while the boost is on.
func TestABoostCommandKeepsItsAuraUntilItIsUsedAgain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		boost        gamehost.Boost
		dealt, taken float64
	}{{gamehost.BoostNano, 1.5, 0.5}, {gamehost.BoostDamage, 1.3, 1}, {gamehost.BoostSupercharge, 1.5, 1}} {
		t.Run(string(c.boost), func(t *testing.T) {
			t.Parallel()
			s, p := botScene(t, strikeHero)
			m, idle := s.a.m, actor{p, steady(input{})}
			want := func(when string, dealt, taken float64) {
				t.Helper()
				if f := hk20Factors(p); math.Abs(f[0]-dealt) > 1e-6 || math.Abs(f[1]-taken) > 1e-6 {
					t.Errorf("%s: damage dealt x%.2f and taken x%.2f, want x%.2f and x%.2f", when, f[0], f[1], dealt, taken)
				}
			}
			s.drive(0.5, idle)
			want("before", 1, 1)
			if got, err := m.ToggleBoost(p, c.boost, ""); err != nil || !got.On || got.Player != "Alpha" {
				t.Fatalf("ToggleBoost: %+v, %v", got, err)
			}
			s.drive(12, idle)
			want("after 12 s", c.dealt, c.taken)
			if c.boost == gamehost.BoostNano {
				glow := -1.0
				for _, inst := range p.bodyScript.Comp.Instances() {
					if inst.Graph.Index == 0xB9F {
						// n25 shows the sender the caster's view of the boost in place of the effect
						if from := inst.FindVar(expr.InstanceScope, 40, false); from != nil && expr.ToEntity(from.Value()) == p.body {
							t.Error("the boosted player is the boost's sender")
						}
						if v := inst.FindVar(expr.InstanceScope, 672, false); v != nil {
							glow = expr.Float(v.Value())
						}
					}
				}
				if glow != 1 {
					t.Errorf("the glow after 12 s is %v, want 1", glow)
				}
			}
			body := p.body
			if !m.combat.KillByWorld(p) {
				t.Fatal("the world's kill did not land")
			}
			for i := 0; i < 25*62 && (p.body == body || m.combat.IsDead(p)); i++ {
				s.drive(0.016, idle)
			}
			s.drive(0.5, idle)
			want("after the respawn", c.dealt, c.taken)
			if got, err := m.ToggleBoost(p, c.boost, ""); err != nil || got.On {
				t.Fatalf("the second ToggleBoost: %+v, %v", got, err)
			}
			s.drive(0.5, idle)
			want("after it is off", 1, 1)
		})
	}
}

// Catches: a boost for a named player that goes to the one who asks, and an unknown name that pretends to work.
func TestABoostGoesToTheNamedPlayer(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{2, 1}, nil, sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", chargeHero, 0})
	a, b := s.order[0], s.order[1]
	if _, err := s.a.m.ToggleBoost(a, gamehost.BoostNano, "Nobody"); !errors.Is(err, gamehost.ErrNoPlayer) {
		t.Fatalf("an unknown name: %v, want ErrNoPlayer", err)
	}
	if got, err := s.a.m.ToggleBoost(a, gamehost.BoostNano, "bravo#1234"); err != nil || got.Player != "Bravo" {
		t.Fatalf("ToggleBoost of bravo: %+v, %v", got, err)
	}
	s.drive(kitWait+0.5, actor{a, steady(input{})}, actor{b, steady(input{})})
	if mine, theirs := hk20Factors(a)[0], hk20Factors(b)[0]; mine != 1 || theirs != 1.5 {
		t.Errorf("damage dealt: Alpha x%.2f and Bravo x%.2f, want x1 and x1.5", mine, theirs)
	}
}

// Catches, live: a boost that shows on nobody's screen, as no client has loaded the files of the hero who gives it. Every client is told to load
// them, once, and the boost waits for that, but not with such a hero in the match.
func TestABoostHasEveryClientLoadItsEffects(t *testing.T) {
	t.Parallel()
	for _, there := range []bool{false, true} {
		who := []sceneHero{{"Alpha", strikeHero, 0}, {"Bravo", chargeHero, 0}}
		if there {
			who[1].hero = guidname.HeroAna
		}
		s := newSceneTuned(t, [2]int{2, 1}, nil, who...)
		a, b := s.order[0], s.order[1]
		both := []actor{{a, steady(input{})}, {b, steady(input{})}}
		s.drive(0.5, both...)
		if _, err := s.a.m.ToggleBoost(a, gamehost.BoostNano, ""); err != nil {
			t.Fatal(err)
		}
		s.drive(1, both...)
		if on := hk20Factors(a)[0] == 1.5; on != there {
			t.Errorf("an Ana in the match: %v; the boost is on after 1 s: %v", there, on)
		}
		s.drive(kitWait, both...)
		if f := hk20Factors(a)[0]; f != 1.5 {
			t.Errorf("an Ana in the match: %v; the boost deals x%.2f in the end", there, f)
		}
		for _, p := range s.order {
			var heroes []uint64
			for _, m := range s.a.boxes[p].sent {
				if m.id == reel.HeroPreloadID {
					heroes = append(heroes, jamcodec.UintAt(jamcodec.MessageAt(m.value, "+0x78"), "+0x0"))
				}
			}
			if !slices.Equal(heroes, []uint64{guidname.HeroAna}) {
				t.Errorf("%s's client was told to load %X, want Ana once", p.name, heroes)
			}
		}
	}
}

// Catches: an admin in GM mode whose own match card has the plain name, which takes the mark off its own chat lines, or whose mark reaches others.
func TestThePlayersOwnCardHasItsOwnTag(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{2, 1}), serverOnly(nil))
	p, q := a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	p.ownTag = "<b>Alpha#1234"
	a.spawn(p)
	a.spawn(q)
	a.run(5)
	names := func(viewer *Player) map[string]bool {
		out := map[string]bool{}
		for _, m := range a.boxes[viewer].sent {
			if m.id == messages.PlayerCardID {
				if card := jamcodec.MessageAt(m.value, "+0x80"); jamcodec.UintAt(jamcodec.MessageAt(card, "+0x0"), "+0x0") == p.account {
					out[jamcodec.StringAt(card, "+0x40")] = true
				}
			}
		}
		return out
	}
	if own := names(p); len(own) != 1 || !own[p.ownTag] {
		t.Errorf("the player's own client got its card as %v", own)
	}
	if theirs := names(q); len(theirs) == 0 || theirs[p.ownTag] {
		t.Errorf("the other client got the card as %v", theirs)
	}
}

// Catches: a lamp that changes no shot, that changes hitscan or projectiles alone, or that stays on.
func TestTheLampDoublesTheShots(t *testing.T) {
	t.Parallel()
	for name, hero := range map[string]uint64{"hitscan": guidname.HeroSoldier76, "projectile": strikeHero} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			library := floorLibrary(t, practice([2]int{1, 1}))
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", hero, 0})
			p, m := s.order[0], s.a.m
			foe := spawnBotOf(t, s, p, guidname.HeroRoadhog, gamehost.BotOptions{Passive: true})
			s.drive(1, actor{p, steady(input{})})
			s.placeFrom(p, p, [3]float64{0, 0, 30})
			s.placeFrom(foe, p, [3]float64{0, 0, 4})
			yaw := hk20Yaw(p, foe)
			burst := func() float64 {
				s.drive(1.5, actor{p, steady(input{yaw: yaw})})
				m.combat.HealEntity(foe.body, 1000)
				v := m.combat.Vitals(foe.body)
				before := v.Total()
				s.drive(0.05, actor{p, steady(input{yaw: yaw, buttons: btnPrimary, held: true})})
				s.drive(0.8, actor{p, steady(input{yaw: yaw})})
				return before - v.Total()
			}
			plain := burst()
			if _, err := m.ToggleBoost(p, gamehost.BoostLamp, ""); err != nil {
				t.Fatal(err)
			}
			lamp := burst()
			if _, err := m.ToggleBoost(p, gamehost.BoostLamp, ""); err != nil {
				t.Fatal(err)
			}
			after := burst()
			t.Logf("LAMP %s: %.1f, with the lamp %.1f, after it %.1f", name, plain, lamp, after)
			if plain <= 0 || math.Abs(lamp-2*plain) > 0.02*plain || math.Abs(after-plain) > 0.02*plain {
				t.Errorf("a burst took %.1f, %.1f with the lamp and %.1f after it: want it doubled with the lamp alone", plain, lamp, after)
			}
		})
	}
}

// boostScene is a player out of the spawn room, 8 m from a foe that stands.
func boostScene(t *testing.T, hero string) (*scene, *Player, int) {
	t.Helper()
	library := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", heroGUID(t, testDeps(t), hero), 0})
	p := s.order[0]
	foe := spawnBotOf(t, s, p, guidname.HeroRoadhog, gamehost.BotOptions{Passive: true})
	s.drive(1, actor{p, steady(input{})})
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(foe, p, [3]float64{0, 0, 8})
	yaw := hk20Yaw(p, foe)
	s.drive(0.5, actor{p, steady(input{yaw: yaw})})
	return s, p, yaw
}

// Catches: an ability that still cools down under .nocd, or charges that run out (Tracer's Blink).
func TestNoCooldownsLetAnAbilityRunAgainAtOnce(t *testing.T) {
	t.Parallel()
	for hero, least := range map[string]int{"Genji": 10, "Tracer": 0} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, p, yaw := boostScene(t, hero)
			if _, err := s.a.m.ToggleBoost(p, gamehost.BoostNoCooldown, ""); err != nil {
				t.Fatal(err)
			}
			runs, charges := 0, math.Inf(1)
			count := func() (n int) {
				for _, inst := range p.bodyScript.Comp.Instances() {
					for _, st := range inst.States() {
						if a, ok := st.H.(*nodes.Ability); ok && a.OnButton(35) {
							n += a.MatrixStarts()
							if left, has := a.MatrixCharges(); has && st.Active {
								charges = left
							}
						}
					}
				}
				return n
			}
			before := count()
			for i := 0; i < 8*62; i++ {
				in := input{yaw: yaw}
				if i%30 < 5 {
					in.buttons, in.held = btnShift, true
				}
				s.drive(0.016, actor{p, steady(in)})
			}
			s.drive(0.2, actor{p, steady(input{yaw: yaw})})
			runs = count() - before
			t.Logf("NOCD %s: %d runs in 8 s, charges %v", hero, runs, charges)
			if runs < least {
				t.Errorf("the ability ran %d times in 8 s, want at least %d", runs, least)
			}
			if hero == "Tracer" && charges != 3 {
				t.Errorf("%v charges of Blink left, want 3", charges)
			}
		})
	}
}

// Catches: an ultimate that runs out under .infult, one that never ends once it is off, a strike whose own lock is held (Reinhardt),
// and a charge that is not full again after it.
func TestAnInfiniteUltimateRunsUntilItIsOff(t *testing.T) {
	t.Parallel()
	for hero, lasts := range map[string]bool{"Roadhog": true, "Reaper": true, "Bastion": true, "Soldier: 76": true, "Reinhardt": false} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, p, yaw := boostScene(t, hero)
			m := s.a.m
			if _, err := m.FillUltimate(p, 1); err != nil {
				t.Fatal(err)
			}
			if _, err := m.ToggleBoost(p, gamehost.BoostUltimate, ""); err != nil {
				t.Fatal(err)
			}
			runs := func() bool {
				v := p.bodyScript.Comp.EntityVar(ultRuns, false)
				return v != nil && expr.Truthy(v.Value())
			}
			s.drive(0.1, actor{p, steady(input{yaw: yaw, buttons: btnUltimate, held: true})})
			s.drive(20, actor{p, steady(input{yaw: yaw})})
			if runs() != lasts {
				t.Fatalf("after 20 s the ultimate runs: %v, want %v", runs(), lasts)
			}
			if !lasts {
				if got, cost := ultCharge(p.bodyScript), p.bodyScript.UltCost(); got < cost {
					t.Errorf("the charge is %.0f of %.0f after the strike, want it full", got, cost)
				}
				return
			}
			if _, err := m.ToggleBoost(p, gamehost.BoostUltimate, ""); err != nil {
				t.Fatal(err)
			}
			s.drive(12, actor{p, steady(input{yaw: yaw})})
			if runs() {
				t.Error("the ultimate still runs 12 s after the command is off")
			}
		})
	}
}

// Catches: .infammo that leaves a shot taking a round (Cassidy's rule, Zarya's orb, the Trooper's gun without the rule), a rule the
// owner's client is not told of, or a clip that stays full once it is off.
func TestInfiniteAmmoTakesNoRoundUntilItIsOff(t *testing.T) {
	t.Parallel()
	for _, gun := range []struct {
		hero   string
		button int
	}{{"Cassidy", btnPrimary}, {"Cassidy", btnSecondary}, {"Soldier: 76", btnPrimary}, {"Zarya", btnSecondary}, {"Trooper", btnPrimary}} {
		t.Run(gun.hero, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) }, sceneHero{"Alpha", chargeHero, 0})
			p, m := s.order[0], s.a.m
			view, drive := viewOf(t, s.a, p), ackedDrive(s, p)
			for _, h := range testDeps(t).Spawnable.All() {
				if h.Name == gun.hero {
					m.SwitchHero(p, h.GUID)
				}
			}
			drive(1.5, nil)
			if p.hero.Name != gun.hero {
				t.Fatalf("plays %s", p.hero.Name)
			}
			s.placeFrom(p, p, [3]float64{0, 0, 30})
			var weapon *runtime.Instance
			for _, inst := range p.bodyScript.Comp.Instances() {
				if firesRounds(inst.Graph) && inst.FindVar(expr.InstanceScope, maxAmmoVar, false) != nil {
					weapon = inst
				}
			}
			if weapon == nil {
				t.Fatal("no gun")
			}
			rounds := func(id int) float64 { return expr.Float(weapon.FindVar(expr.InstanceScope, id, false).Value()) }
			fire := func(seconds float64) (least float64) {
				least = math.Inf(1)
				for i := 0; i < int(seconds*62); i++ {
					in := input{buttons: gun.button, held: true}
					if i%60 >= 55 {
						in = input{}
					}
					drive(0.016, &in)
					least = min(least, rounds(ammoVar))
				}
				return least
			}
			clip := rounds(maxAmmoVar)
			told := func() bool { // what the client's own weapon graph reads
				if weapon.FindVar(expr.InstanceScope, noAmmoVar, false) == nil {
					return expr.Float(view.Var(p.body, weapon.Graph.Index, maxAmmoVar)) == infiniteClip
				}
				return expr.Truthy(view.Eval(p.body, weapon.Graph.Index, data.Object{"$": "STUConfigVarDynamic", "m_global": 1, "m_identifier": noAmmoRule}, nil))
			}
			toggle := func() {
				if _, err := m.ToggleBoost(p, gamehost.BoostAmmo, ""); err != nil {
					t.Fatal(err)
				}
				drive(0.5, nil)
			}
			toggle()
			if least := fire(8); least < clip-1 {
				t.Errorf("the clip of %.0f went down to %.0f", clip, least)
			}
			if !told() {
				t.Error("the owner's client is not told that shots take no round")
			}
			toggle()
			if rounds(maxAmmoVar) != clip {
				t.Errorf("off, the clip is %.0f, want %.0f", rounds(maxAmmoVar), clip)
			}
			if least := fire(3); least >= clip-1 {
				t.Errorf("off, 3 s of fire left %.0f of %.0f rounds", least, clip)
			}
			if told() {
				t.Error("off, the owner's client still has shots take no round")
			}
		})
	}
}

// Catches: a boost that changes a match everyone's SR moves by.
func TestNoBoostInACompetitiveMatch(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Tracer"), 0})
	p := s.order[0]
	p.rank = &gamehost.Rank{}
	for _, boost := range gamehost.Boosts {
		if _, err := s.a.m.ToggleBoost(p, boost, ""); !errors.Is(err, gamehost.ErrRanked) || p.boosts[boost] {
			t.Errorf("%s: %v", boost, err)
		}
	}
}
