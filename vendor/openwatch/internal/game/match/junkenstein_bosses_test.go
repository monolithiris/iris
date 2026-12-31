// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

const (
	nextWaveMessage = 0x02400000000006C5 // 0xCB3 n145 to n151 and n160: the wave that runs ends
	reaperHero      = guidname.TypeHero | 0x2
	witchHero       = guidname.TypeHero | 0x4
	summonerHero    = guidname.TypeHero | 0x16
	monsterHero     = guidname.TypeHero | 0x40
)

// junkensteinBench is Junkenstein's Revenge of a Standard card in play, with four defenders before the door; world: on the map's
// collision and navigation.
func junkensteinBench(t *testing.T, card uint64, world bool) (*bench, []*Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, guidname.ModeJunkensteinsRevenge, "Junkenstein's Revenge", false, []int{4})
	if !ok {
		t.Fatal("Junkenstein's Revenge is unavailable")
	}
	a := newBenchCard(t, game, guidname.TypeCard|card, serverOnly(func(d *Deps) {
		d.Rand = expr.NewRand(1)
		if world {
			lib := gameModels(t)
			mode := game.ModeGUID
			lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
			lib.Wait()
			lib.NavigationNow(game.MapGUID)
			d.Collision = lib
		}
	}))
	if world && a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	var players []*Player
	for i, hero := range []uint64{guidname.HeroCassidy, guidname.HeroAna, guidname.HeroHanzo, guidname.HeroSoldier76} {
		p := a.join(uint64(i+1), string(rune('A'+i)), 0)
		a.spawn(p)
		a.pick(p, hero)
		players = append(players, p)
	}
	for waited := 0.0; a.m.stage() < 2; waited += 0.5 {
		if waited > 60 {
			t.Fatalf("the mode graph is at stage %d", a.m.stage())
		}
		a.run(0.5)
	}
	return a, players
}

// defend runs the match for seconds, or until done, with the defenders kept alive at the door and every common unit gone after 8 s.
func (a *bench) defend(players []*Player, seconds float64, done func() bool) bool {
	a.t.Helper()
	posts := [][3]float64{{86, 13.2, -74}, {91, 13.2, -73}, {84, 13.2, -69}, {93, 13.2, -68}}
	born := map[uint32]float64{}
	for end := a.now + seconds; a.now < end; {
		a.keepAlive(players)
		for i, p := range players {
			if across(p.mover.Position, posts[i]) > 3 {
				p.mover.Relocate(posts[i])
			}
		}
		for _, u := range a.uprisingUnits() {
			if _, seen := born[u.ID]; !seen {
				born[u.ID] = a.now
			}
			if ctrl, _ := a.m.made.ControllerOf(u.ID); a.now-born[u.ID] > 8 && a.m.made.Get(ctrl).Definition&0xFFFF <= 0x171D && a.m.made.Get(ctrl).Definition&0xFFFF != 0x16FB {
				a.takeUnit(u)
			}
		}
		a.run(0.1)
		if done() {
			return true
		}
	}
	return false
}

func (a *bench) nextWaves(count int) {
	for range count {
		a.run(0.3)
		a.m.modeMessage(nextWaveMessage, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	}
}

// bossOf is the living made body of a hero; nil for none.
func (a *bench) bossOf(hero uint64) *entities.Entity {
	for _, u := range a.uprisingUnits() {
		if u.Hero == hero {
			return u
		}
	}
	return nil
}

// Catches: the units destroyed at their own spawn walls (0x0254), which stand in the map's out-of-world solids on its main path:
// most of a wave never came (live report 2026-12-30, "Junkensteins revenge might be lacking").
func TestJunkensteinsUnitsComeOutOfTheirSpawnRooms(t *testing.T) {
	a, players := junkensteinBench(t, 0x3C, true)
	door := expr.ToEntity(a.m.modePlay.mode.EntityVar(GameModeEntity, 8439))
	at := a.placeOf(door)
	last := map[uint32]float64{}
	for end := a.now + 28; a.now < end; {
		a.keepAlive(players)
		a.run(0.1)
		for _, u := range a.uprisingUnits() {
			last[u.ID] = math.Hypot(u.Position.X-at[0], u.Position.Z-at[2])
		}
	}
	lost := 0
	for id, d := range last {
		if e := a.m.made.Get(id); (e == nil || e.Died()) && d > 10 {
			lost++
			t.Logf("unit %08X ended %.1f m from the door", id, d)
		}
	}
	if len(last) < 14 || lost > 0 { // 0xCB3 n67, n3 and n2: 5, 4 and 5 Zomnics in the first 22 s
		t.Errorf("%d of %d units died on their way with nobody shooting, want none of 14", lost, len(last))
	}
}

// Catches: a controller with a target for one fire-control slot alone. The Summoner aims in slots 0 and 1 (0x185D n46 and n31) and
// walks by slot 0's target (0x06FE n45): she stood at her spawn for ever. The Witch aims at a foe in slot 0 and at an ally in slot 1
// (0x0CD2 n38 and n37), whose filters are slot 1's own (n29) and take a friendly body: she stood too, and healed nobody.
func TestJunkensteinsWitchAndSummonerPlayBothTheirTargetSlots(t *testing.T) {
	a, players := junkensteinBench(t, 0x3E, true)
	a.nextWaves(7)
	if _, err := a.m.SetRemainingTime(players[0], 0.5); err != nil {
		t.Fatal(err)
	}
	a.defend(players, 12, func() bool { return a.m.stage() == 3 && a.bossOf(summonerHero) != nil && a.bossOf(monsterHero) != nil })
	witch, summoner, monster := a.bossOf(witchHero), a.bossOf(summonerHero), a.bossOf(monsterHero)
	if witch == nil || summoner == nil || monster == nil {
		t.Fatalf("stage %d: the final wave has no Witch, Summoner or Monster", a.m.stage())
	}
	from := map[*entities.Entity]expr.Vec3{witch: witch.Position, summoner: summoner.Position}
	moved := func(e *entities.Entity) float64 { return math.Hypot(e.Position.X-from[e].X, e.Position.Z-from[e].Z) }
	if !a.defend(players, 40, func() bool { return moved(witch) > 5 && moved(summoner) > 5 }) {
		t.Errorf("the Witch went %.1f m and the Summoner %.1f m from where they came, want both on their way", moved(witch), moved(summoner))
	}
	controller, _ := a.m.made.ControllerOf(witch.ID)
	if foe := expr.ToEntity(a.m.made.Get(controller).Component().EntityVar(1650, true).Value()); a.m.playerByEntity(foe) == nil {
		t.Errorf("the Witch's attack target (slot 0) is %08X, want a defender", foe)
	}
	a.m.combat.ScriptHealthFrom(monster.ID, 0, -500, true) // too little for his own Take a Breather (0x0BCA n2)
	a.run(0.1)
	wounded := monster.PoolsNow()[0]
	if !a.defend(players, 30, func() bool { return monster.PoolsNow()[0] > wounded+300 }) {
		t.Errorf("the wounded Monster went from %.0f to %.0f health beside the Witch, want her staff to heal him", wounded, monster.PoolsNow()[0])
	}
}

// Catches: a unit whose graphs never hear the damage it deals (message 0x12), so that the Reaper's ultimate (0x0AAA n22) waits on
// the passive charge alone (0x0B8B n4, 5 a second), and a unit with no aim hard point that aims from its feet over its target.
func TestJunkensteinsReaperChargesHisUltimateAndAimsAtHisTarget(t *testing.T) {
	a, players := junkensteinBench(t, 0x3C, true)
	a.nextWaves(2)
	if !a.defend(players, 20, func() bool { return a.bossOf(reaperHero) != nil }) {
		t.Fatal("no Reaper came in the third wave")
	}
	reaper := a.bossOf(reaperHero)
	over, aimed := 0, 0
	used := a.defend(players, 30, func() bool {
		target, _, _, _ := a.m.made.ShooterAim(reaper.ID)
		if place, _, ok := (madeHost{a.m}).Place(target); ok && len(reaper.ButtonsHeld()) > 0 {
			mv := reaper.Mover()
			d := math.Hypot(place.X-reaper.Position.X, place.Z-reaper.Position.Z)
			height := reaper.Position.Y + mv.EyeHeight() - d*math.Tan(float64(mv.Pitch)*2*math.Pi/65536) - place.Y
			sent := a.m.madeAimPoints(reaper)[0][1] // what the clients draw his guns by
			head := -math.Sin(float64(mv.Pitch) * 2 * math.Pi / 65536)
			if aimed++; d < 6 && (height > 2 || sent > head+0.35) {
				over++
			}
		}
		return expr.Truthy(reaper.Script().Comp.EntityVar(842, true).Value()) // his ultimate runs
	})
	if !used {
		t.Errorf("the Reaper fired for 30 s without his ultimate: charge %v of %v", reaper.Script().Comp.EntityVar(342, true).Value(), reaper.Script().Comp.EntityVar(338, true).Value())
	}
	if aimed == 0 || over > aimed/10 {
		t.Errorf("the Reaper, or his guns on the clients, aimed over his target's head in %d of %d looks", over, aimed)
	}
}

// Catches: an NPC of .hero, .bot or .pocket dying in the doors the mode's own units come through, or a hero who no longer does.
func TestAPlayersNPCLivesInTheUnitsDoors(t *testing.T) {
	a, players := junkensteinBench(t, 0x3C, true)
	door := [3]float64{99.2, 0, -101.3}
	solid, found := a.m.baseWorld().OutOfWorld([3]float64{door[0], 10, door[2]})
	if !found {
		t.Fatal("the door has no out-of-world solid")
	}
	for y := solid.Min[1]; y < solid.Max[1] && !a.m.solidOnMainPath(door); y += 0.25 {
		door[1] = y
	}
	hero, npc := players[0], players[1]
	a.m.switchHero(npc, mustSpawnable(t, guidname.TypeHero|0x175))
	for _, p := range []*Player{hero, npc} {
		p.mover.Relocate(door)
	}
	a.run(0.5)
	if !a.m.combat.IsDead(hero) || a.m.combat.IsDead(npc) {
		t.Errorf("in the door at %v the hero is dead: %v, the Zomnic: %v", door, a.m.combat.IsDead(hero), a.m.combat.IsDead(npc))
	}
}

func mustSpawnable(t *testing.T, guid uint64) catalog.GameHero {
	t.Helper()
	hero, ok := testDeps(t).Spawnable.Get(guid)
	if !ok {
		t.Fatalf("no hero %016X", guid)
	}
	return hero
}

// Catches: a boss's arrival slowing the clients (0x0CE0 n3 on the boss's own body, 0.05) but not the server's ticks.
func TestJunkensteinsBossSlowsTheGameAsItComes(t *testing.T) {
	a, _ := junkensteinBench(t, 0x3C, false)
	a.nextWaves(2)
	slowest := 1.0
	for end := a.now + 22; a.now < end; a.step() {
		slowest = min(slowest, a.m.TickRate())
	}
	if slowest > 0.051 {
		t.Errorf("the game ran at %.3f of its speed at the slowest while the Reaper came, want 0.05", slowest)
	}
}
