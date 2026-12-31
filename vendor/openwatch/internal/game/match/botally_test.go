// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"testing"
	"time"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/testutil"
)

// allyScene is pocketScene with an ally that roams, and its foe off metres ahead of the player.
func allyScene(t *testing.T, hero string, off float64) (s *scene, p, ally, foe *Player) {
	t.Helper()
	deps := testDeps(t)
	guid := uint64(0)
	for _, h := range deps.Spawnable.All() {
		if h.Name == hero {
			guid = h.GUID
		}
	}
	library := floorLibrary(t, practice([2]int{1, 1}))
	s = newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision, d.Log = library, quiet{} }, sceneHero{"Alpha", strikeHero, 0})
	p = s.order[0]
	ally = spawnBotOf(t, s, p, guid, gamehost.BotOptions{Ally: true})
	foe = spawnBotOf(t, s, p, heroGUID(t, deps, "Roadhog"), gamehost.BotOptions{Passive: true})
	s.drive(1, actor{p, steady(input{})})
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	s.placeFrom(ally, p, [3]float64{-3, 0, 0})
	s.placeFrom(foe, p, [3]float64{0, 0, off})
	return s, p, ally, foe
}

// Catches: an ally that keeps a bodyguard's leash: its foe is far out of its reach, and the player stands still.
func TestAnAllyGoesAfterAFoeFarFromItsPlayer(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Soldier: 76", "Reinhardt", "Genji", "Trooper", "Enforcer", "Slicer"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, p, ally, foe := allyScene(t, hero, 45)
			m := s.a.m
			last, took, far := m.combat.VitalsOf(foe).Total(), 0.0, 0.0
			for i := 0; i < 20*62 && took < 200; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				if i%8 == 0 {
					time.Sleep(time.Millisecond)
				}
				now := m.combat.VitalsOf(foe).Total()
				took, last = took+max(0, last-now), now
				far = max(far, flat(ally.mover.Position, p.mover.Position))
			}
			t.Logf("ALLY %-12s hurt the foe by %.0f, up to %.1f m from the player", hero, took, far)
			if ally.team != p.team {
				t.Errorf("the ally is on team %d, the player on %d", ally.team, p.team)
			}
			if took < 200 {
				t.Errorf("the ally hurt a foe 45 m off by %.0f in 20 s, want 200", took)
			}
			if far <= chargeLeash {
				t.Errorf("the ally was never more than %.1f m from the player", far)
			}
		})
	}
}

// Catches: a support ally that shoots while a team mate needs it, or that heals only who stands beside it.
func TestASupportAllyGoesToWhoIsHurtBeforeItFights(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Mercy", "Ana", "Moira", "Brigitte"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, p, ally, _ := allyScene(t, hero, 12)
			m := s.a.m
			mate := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Team: gamehost.BotSelf, Passive: true})
			s.placeFrom(mate, p, [3]float64{35, 0, 10})
			s.drive(1, actor{p, steady(input{})})
			v := m.combat.VitalsOf(mate)
			v.Damage(0.5 * v.MostTotal())
			if m.inServedRoom(mate.team, mate.mover.Position) {
				t.Fatal("the mate stands in its own spawn room, which heals it")
			}
			healed := 0.0
			for i := 0; i < 20*62 && healed == 0; i++ {
				s.drive(0.016, actor{p, steady(input{})})
				if i%8 == 0 {
					time.Sleep(time.Millisecond)
				}
				if m.healthOf(mate) >= healBelow {
					healed = float64(i+1) * 0.016
				}
			}
			t.Logf("ALLY %-10s has the mate 35 m off at %.0f %% after %.1f s, %.1f m from it", hero, 100*m.healthOf(mate), healed, flat(ally.mover.Position, mate.mover.Position))
			if healed == 0 {
				t.Errorf("the mate 35 m off is at %.0f %% after 20 s", 100*m.healthOf(mate))
			}
		})
	}
}

// Catches: allies in a mission that wait by the player while units live, or that leave a downed player lying.
func TestAlliesInAMissionHuntAndRevive(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, p := collisionBench(t, guidname.CardRetributionAllHeroesNormal)
	a.placeBreach(p)
	p.mover.Relocate(p.mover.Position)
	var allies []*Player
	for i, hero := range []string{"Soldier: 76", "Reaper", "Mercy"} {
		if _, err := a.m.SpawnBot(p, heroGUID(t, testDeps(t), hero), gamehost.BotOptions{Ally: true, Place: &gamehost.BotPlace{Ahead: 2, Right: float64(i) - 1}}); err != nil {
			t.Fatalf("%s: %v", hero, err)
		}
		bots := a.m.heroBots()
		allies = append(allies, bots[len(bots)-1])
	}
	far := 0.0
	for end := a.now + 60; a.now < end && !a.m.over(); {
		a.combatHeal(p)
		a.live(0.25, p)
		for _, b := range allies {
			if b.hasBody && !a.m.combat.IsDead(b) {
				far = max(far, flat(b.mover.Position, p.mover.Position))
			}
		}
	}
	dealt := 0.0
	for _, b := range allies {
		d := b.Stats().Value(guidname.StatAllDamage)
		dealt += d
		t.Logf("%s: damage %.0f, final blows %v, dead %v, %.1f m off", b.hero.Name, d, b.Stats().Value(guidname.StatFinalBlows), a.m.combat.IsDead(b), flat(b.mover.Position, p.mover.Position))
	}
	t.Logf("60 s: %.0f damage, up to %.1f m from the player", dealt, far)
	if dealt == 0 {
		t.Error("the allies hurt no unit in 60 s")
	}
	if far <= chargeLeash {
		t.Errorf("the allies were never more than %.1f m from the player", far)
	}
	a.m.combat.Kill(p, nil)
	for end := a.now + 30; a.now < end && a.m.combat.IsDead(p) && !a.m.over(); {
		for _, b := range allies {
			a.combatHeal(b)
		}
		a.live(0.1, p)
	}
	if a.m.combat.IsDead(p) {
		t.Fatalf("no ally raised the downed player in 30 s (over %v)", a.m.over())
	}
}

// Catches, live: bots that stop at the terrace's edge or on the quay below, or that come back from a death behind the shut doors, so the ship,
// which waits for everyone, never leaves.
func TestAlliesAndBodyguardsBoardTheEscapeShip(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, p := collisionBench(t, guidname.CardRetributionAllHeroesNormal)
	a.placeBreach(p)
	p.mover.Relocate(p.mover.Position)
	for i, option := range []gamehost.BotOptions{{Ally: true}, {Ally: true}, {Pocket: true}} {
		option.Place = &gamehost.BotPlace{Ahead: 2, Right: float64(i) - 1}
		if _, err := a.m.SpawnBot(p, heroGUID(t, testDeps(t), []string{"Soldier: 76", "Mercy", "Reinhardt"}[i]), option); err != nil {
			t.Fatal(err)
		}
	}
	a.live(2, p)
	a.jumpToPhase(archives.PhaseDropship)
	street := [3]float64{185, -1.2, -20}
	last := a.m.heroBots()[0]
	a.m.combat.Kill(last, nil) // where it was made, in the first street: nobody is there to raise it, and the doors are shut
	for i, b := range a.m.heroBots()[1:] {
		b.mover.Relocate([3]float64{street[0], street[1], street[2] + float64(2*i)})
	}
	a.stormMake(guidname.HeroTrooper, [3]float64{180, -1.2, -20}, street)
	for end := a.now + 60; a.now < end && !a.m.over(); {
		if stand := archives.Extraction; !a.m.shipDown() {
			p.mover.Relocate(stand)
		} else if flat(p.mover.Position, archives.Cabin) > 2 {
			p.mover.Relocate([3]float64{archives.Cabin[0], archives.Cabin[1] - 1, archives.Cabin[2]})
		}
		for _, b := range append([]*Player{p}, a.m.heroBots()...) {
			if !a.m.combat.IsDead(b) {
				a.combatHeal(b)
			}
		}
		a.live(0.25, p)
	}
	if team, named := a.m.wonBy(); !a.m.over() || !named || team != 0 {
		t.Errorf("60 s after the ship's phase began: over %v, won by %d (%v); the player is at %.1f", a.m.over(), team, named, p.mover.Position)
		for _, b := range a.m.heroBots() {
			t.Errorf("%s is at %.1f, %.1f m from the cabin", b.hero.Name, b.mover.Position, flat(b.mover.Position, archives.Cabin))
		}
	}
	stood := map[*Player][3]float64{}
	for end := a.now + 5; a.now < end; {
		a.live(0.1, p)
		for _, b := range a.m.heroBots() {
			at, was := b.mover.Local(), stood[b]
			if stood[b] = at; !a.m.flown(b.mover.Parent()) {
				t.Fatalf("%s left the ship in its flight: it is at %.1f", b.hero.Name, b.mover.Position)
			}
			if d := flat(at, was); was != ([3]float64{}) && d > 0.15 {
				t.Fatalf("%s walks %.2f m in 0.1 s in the cabin while the ship flies", b.hero.Name, d)
			}
		}
	}
}

// Catches: an ally in an objective mode that stands by the player instead of on the point.
func TestAnAllyPlaysTheObjective(t *testing.T) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapVolskayaIndustries, guidname.ModeAssault, "", false, []int{6, 6})
	if !ok {
		t.Fatal("Volskaya Industries Assault is missing")
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), os.Getenv("OW_COLLISION_CACHE"), "", deps.Graphs, parentRuleLog{t})
	if err != nil {
		t.Fatal(err)
	}
	library.WorldFor(game.MapGUID, game.Name, false, &game.ModeGUID)
	library.NavigationNow(game.MapGUID)
	a := newBenchCard(t, game, 0x70, serverOnly(func(d *Deps) { d.Collision = library }))
	p, q := a.join(1, "one", 0), a.join(2, "two", 1)
	for _, o := range []*Player{p, q} {
		a.spawn(o)
		a.pick(o, strikeHero)
	}
	untilControl(t, a, p)
	defend, _ := a.m.sideTeam(gamehost.SideDefend)
	owner := p
	if defend != p.team {
		owner = q
	}
	if _, err := a.m.SpawnBot(owner, heroGUID(t, deps, "Reinhardt"), gamehost.BotOptions{Ally: true}); err != nil {
		t.Fatal(err)
	}
	bots := a.m.heroBots()
	ally := bots[len(bots)-1]
	point, found := a.m.objectiveGoal(ally)
	if !found {
		t.Fatal("no objective")
	}
	first := flat(ally.mover.Position, point)
	left := first
	for end := a.now + 40; a.now < end && left > 8; {
		a.live(0.25, p, q)
		time.Sleep(time.Millisecond)
		left = flat(ally.mover.Position, point)
	}
	t.Logf("the ally walked from %.0f to %.0f m off the point; its player is %.0f m off it", first, left, flat(owner.mover.Position, point))
	if left > 8 {
		t.Errorf("the ally is still %.0f m from the point after 40 s (first %.0f)", left, first)
	}
}
