// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// Catches: a way down through the floor the walker stands on. The deck's collision has ground at every metre to the floor under it, and
// nothing in the way at the knee, which was all a bridge asked.
func TestAWayDownDoesNotGoThroughItsFloor(t *testing.T) {
	sizes := [2]int{1, 0}
	library := stageLibrary(t, practice(sizes), block{-4, 4, 5.75, 6, -4, 4})
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library }, sceneHero{"Walker", guidname.HeroTracer, 0})
	f := floor{w: s.a.m.baseWorld()}
	if f.gap([3]float32{0, 6, 0}, [3]float32{2, 1, 0}) {
		t.Error("a walker in the middle of the deck drops to the floor under it")
	}
	if !f.gap([3]float32{3.5, 6, 0}, [3]float32{5, 1, 0}) {
		t.Error("a walker at the deck's edge does not drop off it")
	}
}

// Catches: a filler that stops to fight and walks on by turns when its target stands at its reach.
func TestAFillerKeepsFightingATargetAtTheEdgeOfItsReach(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 1}, serverOnly(nil),
		sceneHero{"Filler", strikeHero, 0}, sceneHero{"Enemy", tankHero, 1})
	bot, enemy, m := s.order[0], s.order[1], s.a.m
	s.placeFrom(bot, bot, [3]float64{0, 0, 30})
	s.placeFrom(enemy, bot, [3]float64{0, 0, 10})
	bot.bot = &heroBot{fill: true, level: 3}
	for i := 0; i < 120 && (bot.bot.brain == nil || bot.bot.brain.target != enemy.body); i++ {
		s.a.step()
	}
	if bot.bot.brain == nil || bot.bot.brain.target != enemy.body {
		t.Fatal("the filler took no target")
	}
	base := bot.mover.Position
	reach := func(stood uint32) float64 {
		for d := 2.0; d < 80; d += 0.25 {
			enemy.mover.Relocate([3]float64{base[0], base[1], base[2] + d})
			m.mindOf(bot).stoodAt = stood
			if !m.stopsToFight(bot, false) {
				return d
			}
		}
		return 80
	}
	fresh, held := reach(0), reach(enemy.body)
	if fresh >= 80 || held < fresh*1.1 {
		t.Errorf("it stops within %.2f m and walks on past %.2f m, want some room between", fresh, held)
	}
}

// Catches, on Busan: a control point's middle over a bot's head, and fillers that turn in one tick as they walk out.
func TestBusansFillersWalkOutAndTurnAsTheyWalk(t *testing.T) {
	t.Parallel()
	a, p := busanToSetup(t, func(deps *Deps, game catalog.GameMap) *collision.Library {
		library := simLibrary(t, deps)
		testutil.WaitFor(t, "Busan's collision and navigation", func() bool {
			return library.WorldWhenReady(game.MapGUID, game.Name, &game.ModeGUID) != nil && library.NavigationNow(game.MapGUID) != nil
		})
		return library
	})
	for i := 0; i < 300*62 && modeStage(a) != stageRound; i++ {
		a.skipIdle(p, stageSetup)
		a.step()
	}
	fillers := append(botsOf(a.m, 0), botsOf(a.m, 1)...)
	if len(fillers) == 0 {
		t.Fatal("no fillers")
	}
	if at, ok := a.m.objectivePoint(fillers[0]); !ok {
		t.Error("a filler has no objective")
	} else if _, on := (floor{w: a.m.baseWorld()}).Ground(at[0], at[2], at[1]+0.5, at[1]-0.5); !on {
		t.Errorf("the objective %.1f stands on no floor", at)
	}
	type was struct {
		body    uint32
		yaw     int
		stepped bool // that body took a command: a respawned one's last is the dead body's
	}
	last, from := map[*Player]was{}, map[*Player][3]float64{}
	walked := map[*Player]bool{}
	for range 62 * 12 {
		a.step()
		for _, b := range fillers {
			mv, _ := b.steered()
			if !b.hasBody || mv == nil || b.lastCommand == nil || a.m.combat.IsDead(b) {
				delete(last, b)
				continue
			}
			if at, ok := from[b]; !ok {
				from[b] = mv.Position
			} else if flat(at, mv.Position) > 8 {
				walked[b] = true
			}
			l := last[b]
			if l.stepped && l.body == b.steeredBody() {
				if turn := math.Abs(float64(wrapYaw(b.lastCommand.Yaw-l.yaw))) * 360 / 65536; turn > 20 { // level 3 turns 9.6 degrees a tick
					t.Errorf("%s turned %.0f degrees in a tick", b.hero.Name, turn)
				}
			}
			last[b] = was{b.steeredBody(), b.lastCommand.Yaw, l.body == b.steeredBody()}
		}
	}
	if len(walked) < len(fillers)*3/4 {
		t.Errorf("%d of %d fillers walked out of their room in 12 s", len(walked), len(fillers))
	}
}

// Catches: a filler that had nothing to turn to for a while and then turns 60 degrees in one tick (D.Va on Busan).
func TestAFillerThatLookedNowhereTurnsNoFaster(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"One", strikeHero, 0})
	one, m := s.order[0], s.a.m
	one.bot = &heroBot{fill: true, level: 3}
	mi := m.mindOf(one)
	s.a.run(20)
	turn := func() float64 {
		at := one.mover.Position
		behind := float64(one.mover.Yaw)*2*math.Pi/65536 + 3
		var c commands.Command
		mi.aimed = 0
		m.turnTo(one, &c, one.bot.skill(), [3]float64{at[0] + 10*math.Sin(behind), at[1] + eyeHeight(one), at[2] + 10*math.Cos(behind)})
		return math.Abs(float64(wrapYaw(c.Yaw-one.mover.Yaw))) * 360 / 65536
	}
	if got := turn(); got < 5 || got > 10 {
		t.Errorf("after a tick it turned %.0f degrees, want the 9.6 of level 3", got)
	}
	m.tick += 4 // ticks a server under load left out
	if got := turn(); got < 30 || got > 50 {
		t.Errorf("after 4 ticks left out it turned %.0f degrees, want about 4 ticks' turning", got)
	}
}

// Catches: bots on one way walking inside each other, and one pushed at a wall to make room.
func TestFillersOnOneWayBearOffFromEachOther(t *testing.T) {
	sizes := [2]int{2, 1}
	library := stageLibrary(t, practice(sizes), block{1, 2, 0, 5, 36, 44}) // a wall 0.9 m beside the second place
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library },
		sceneHero{"One", strikeHero, 0}, sceneHero{"Two", strikeHero, 0})
	one, two, m := s.order[0], s.order[1], s.a.m
	one.bot, two.bot = &heroBot{fill: true, level: 3}, &heroBot{fill: true, level: 3}
	walk := func(p *Player, at, mate [3]float64) commands.Command {
		p.mover.Relocate(at)
		for _, e := range []*Player{one, two} {
			if e != p {
				e.mover.Relocate(mate)
			}
		}
		c := commands.Command{Forward: 127}
		m.keepApart(p, &c)
		return c
	}
	floorY := one.mover.Position[1]
	at := func(x, z float64) [3]float64 { return [3]float64{x, floorY, z} }
	a, b := walk(one, at(0, 0), at(0, 1)), walk(two, at(0, 1), at(0, 0))
	if a.Right*b.Right >= 0 || a.Forward <= 0 || b.Forward <= 0 {
		t.Errorf("in line they walk %d,%d and %d,%d, want one to each side and both on", a.Forward, a.Right, b.Forward, b.Right)
	}
	if c := walk(one, at(0, 0), at(0, 4)); c.Forward != 127 || c.Right != 0 {
		t.Errorf("with a team mate 4 m off it walks %d,%d, want straight on", c.Forward, c.Right)
	}
	if c := walk(one, at(0.1, 40), at(-0.6, 40)); c.Forward != 127 || c.Right != 0 {
		t.Errorf("beside a wall it walks %d,%d, want straight on", c.Forward, c.Right)
	}
}

// Catches: fillers spreading out before a narrow bridge or door, from where the straight line to their waypoint goes over the edge or into the
// wall beside it; and one that bears off in a jump of its AI graphs' own walk.
func TestAFillerBearsOffOnlyWhereItsWayGoesOn(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 1}
	library := stageLibrary(t, practice(sizes),
		block{-6, 6, 4, 5, 94, 100}, block{-0.6, 0.6, 4, 5, 100, 110}, block{-6, 6, 4, 5, 110, 116}, // two decks and a bridge
		block{-6, -0.7, 1, 5, 140, 140.4}, block{0.7, 6, 1, 5, 140, 140.4}) // a door
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library },
		sceneHero{"One", strikeHero, 0}, sceneHero{"Two", strikeHero, 0})
	one, two, m := s.order[0], s.order[1], s.a.m
	two.bot = &heroBot{fill: true, level: 3}
	for _, c := range []struct {
		name   string
		at, to [3]float64
		bot    heroBot
		bears  bool
	}{
		{name: "before the bridge", at: [3]float64{0, 5, 98}, to: [3]float64{0, 5, 112}},
		{name: "on the deck", at: [3]float64{0, 5, 96}, to: [3]float64{0, 5, 99.5}, bears: true},
		{name: "before the door", at: [3]float64{0, 1, 138}, to: [3]float64{0, 1, 142}},
		{name: "on open ground", at: [3]float64{0, 1, 120}, to: [3]float64{0, 1, 135}, bears: true},
		{name: "in a graph walk's jump", at: [3]float64{0, 1, 120}, to: [3]float64{0, 1, 135},
			bot: heroBot{graphWalk: heroGraphWalk{ownsMove: true, drive: &botDrive{hopFrom: 1}}}},
		{name: "in a graph walk after a jump of the server's", at: [3]float64{0, 1, 120}, to: [3]float64{0, 1, 135}, bears: true,
			bot: heroBot{graphWalk: heroGraphWalk{ownsMove: true, drive: &botDrive{}}, drive: &botDrive{hopFrom: 1}}},
	} {
		b := c.bot
		b.fill, b.level = true, 3
		if b.drive == nil && b.graphWalk.drive == nil {
			b.drive = &botDrive{way: [][3]float64{c.to}}
		}
		one.bot = &b
		one.mover.Relocate(c.at)
		two.mover.Relocate([3]float64{c.at[0], c.at[1], c.at[2] + 1})
		cmd := commands.Command{Forward: 127}
		if m.keepApart(one, &cmd); (cmd.Right != 0) != c.bears {
			t.Errorf("%s it walks %d,%d, want it to bear off: %v", c.name, cmd.Forward, cmd.Right, c.bears)
		}
	}
}

// Catches: a filler between two near walls turning at one, stepping, and turning at the other.
func TestAFillerBetweenTwoNearWallsDoesNotTurnBackAtOnce(t *testing.T) {
	sizes := [2]int{1, 1}
	library := stageLibrary(t, practice(sizes), block{1.2, 2, 0, 5, -4, 4}, block{-2, -1.2, 0, 5, -4, 4})
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library }, sceneHero{"Filler", strikeHero, 0})
	p, m := s.order[0], s.a.m
	p.bot = &heroBot{fill: true, level: 3}
	mi, skill, y := m.mindOf(p), p.bot.skill(), p.mover.Position[1]
	mi.strafeUntil, mi.strafeTurned = m.tick+10000, m.tick-1000
	mi.strafeRight = 127 // at yaw 0 its right is -x
	p.mover.Relocate([3]float64{-0.5, y, 0})
	if got := m.strafeSide(p, mi, 0, skill); got != -127 {
		t.Fatalf("at the wall on its right it strafes %d, want -127", got)
	}
	p.mover.Relocate([3]float64{0.5, y, 0})
	if got := m.strafeSide(p, mi, 0, skill); got != 0 {
		t.Errorf("at the other wall on the same tick it strafes %d, want 0", got)
	}
	mi.strafeTurned -= strafeTurn
	if got := m.strafeSide(p, mi, 0, skill); got != 127 {
		t.Errorf("%d ticks later it strafes %d, want 127", strafeTurn, got)
	}
}

// Catches: a team plan with one place for the whole team where a prop stands on the objective (Hanamura's point A).
func TestHanamurasFirstPointHasPlacesForATeam(t *testing.T) {
	deps := testDeps(t)
	library := simLibrary(t, deps)
	game, ok := deps.Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{6, 6})
	if !ok {
		t.Skip("no Hanamura")
	}
	w, grid := library.WorldFor(game.MapGUID, game.Name, false, &game.ModeGUID), library.NavigationNow(game.MapGUID)
	if w == nil || grid == nil {
		t.Skip("no collision")
	}
	f := floor{w: w, nav: grid, radius: spotFlood, mapOnly: true}
	if _, spots := lookAtGround(f, [3]float64{-3.9, 1.2, 1}, deps.castCategory(deps.Names.SightFilter())); len(spots) < 12 {
		t.Errorf("point A has %d places, want one for each of both teams at least", len(spots))
	}
}

// Catches: a melee filler that stood in its swing's reach standing on up to 1.2 times that far away, where it swings at nothing.
func TestAMeleeFillerStandsOnlyWhereItsSwingReaches(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 1}, serverOnly(nil),
		sceneHero{"Filler", heroGUID(t, testDeps(t), "Brigitte"), 0}, sceneHero{"Enemy", tankHero, 1})
	bot, enemy, m := s.order[0], s.order[1], s.a.m
	s.placeFrom(bot, bot, [3]float64{0, 0, 30})
	s.placeFrom(enemy, bot, [3]float64{0, 0, 10})
	bot.bot = &heroBot{fill: true, level: 3}
	for i := 0; i < 120 && (bot.bot.brain == nil || bot.bot.brain.target != enemy.body); i++ {
		s.a.step()
	}
	if bot.bot.brain == nil || bot.bot.brain.target != enemy.body {
		t.Fatal("the filler took no target")
	}
	base := bot.mover.Position
	for _, d := range []float64{meleeReach - 0.5, meleeReach + 0.5} {
		enemy.mover.Relocate([3]float64{base[0], base[1], base[2] + d})
		m.mindOf(bot).stoodAt = enemy.body
		if got, want := m.stopsToFight(bot, false), d < meleeReach; got != want {
			t.Errorf("%.1f m away, with a swing of %.1f m: it stands %v, want %v", d, meleeReach, got, want)
		}
	}
}

// Catches: a filler that strafes off its place in a fight walking back at once, and by turns: it keeps the place for strafeRoom further.
func TestAStrafingFillerKeepsItsPlaceForTheStrafesRoom(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 1}, serverOnly(nil),
		sceneHero{"Filler", strikeHero, 0}, sceneHero{"Enemy", tankHero, 1})
	bot, enemy, m := s.order[0], s.order[1], s.a.m
	s.placeFrom(bot, bot, [3]float64{0, 0, 30})
	s.placeFrom(enemy, bot, [3]float64{0, 0, 30})
	bot.bot = &heroBot{fill: true, level: 3}
	mi := m.mindOf(bot)
	fights := func(stood bool, at [3]float64) bool {
		bot.mover.Relocate(at)
		mi.plan, mi.nextPlan, mi.wasDead, mi.fightsAt = planFight, m.tick+100, false, stood
		m.drive(bot, &commands.Command{}, m.tick)
		return mi.fightsAt
	}
	fights(false, bot.mover.Position)
	goal, arrive := mi.walkingTo, mi.walkingArrive
	if !mi.walkingOK || arrive <= 0 {
		t.Fatal("the filler has nowhere to go")
	}
	for _, c := range []struct {
		stood      bool
		past       float64
		keepsPlace bool
	}{{false, -0.1, true}, {false, 1, false}, {true, 1, true}, {true, strafeRoom + 0.5, false}} {
		if got := fights(c.stood, [3]float64{goal[0], goal[1], goal[2] - arrive - c.past}); got != c.keepsPlace {
			t.Errorf("%.1f m past its place, fought there before %v: it fights there %v, want %v", c.past, c.stood, got, c.keepsPlace)
		}
	}
}
