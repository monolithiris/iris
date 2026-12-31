// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
	"openwatch/internal/game/world"
)

func TestAHeroBotKeepsSightOfZaryaThroughHerParticleBarrier(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	wall := block{44, 49, 1, 8, 44, 45}
	s := newSceneTuned(t, sizes, serverOnly(func(d *Deps) {
		d.Collision = solidLibraryWith(t, practice(sizes), blockTriangles(wall), installedGamePathFile(t), gamedatatest.Graphs(t))
	}), sceneHero{"Soldier", guidname.HeroSoldier76, 0}, sceneHero{"Zarya", guidname.HeroZarya, 1})
	bot, zarya := s.order[0], s.order[1]
	m := s.a.m
	m.players = s.order
	bot.bot = &heroBot{owner: zarya, scripted: bot.body}
	bot.mover.Relocate([3]float64{40, 1, 40})
	zarya.mover.Relocate([3]float64{40, 1, 48})
	play := func(seconds float64, buttons int) {
		s.drive(seconds, actor{zarya, steady(input{buttons: buttons})})
	}
	play(0.8, 0)
	brain := bot.bot.brain
	if brain == nil || brain.target != zarya.body || !brain.engine.Sees(zarya.body) {
		t.Fatal("the bot did not engage Zarya before her barrier")
	}
	play(0.032, btnShift)
	bubbles := s.madeOf(guidname.EntityParticleBarrier)
	if len(bubbles) != 1 {
		t.Fatalf("after Shift there are %d Particle Barriers", len(bubbles))
	}
	bubble := bubbles[0]
	feet := zarya.feet()
	ray := query.SightRay{From: eyeOf(bot), To: [3]float64{feet[0], feet[1] + zoneHeight, feet[2]}, Caster: bot.body, Target: zarya.body}
	if (searchWorld{m}).Clear(ray) {
		t.Fatal("the ability search ray did not meet the Particle Barrier")
	}
	ray.Filter = perceptionSightFilter
	if !(searchWorld{m}).Clear(ray) {
		t.Fatal("the AI perception filter did not pass the Particle Barrier")
	}
	before := healthOf(s, zarya)
	play(0.25, 0)
	if brain.target != zarya.body || !brain.engine.Sees(zarya.body) {
		t.Fatalf("with the barrier up, the bot holds %X and sees Zarya %v", brain.target, brain.engine.Sees(zarya.body))
	}
	if got := healthOf(s, zarya); got != before {
		t.Fatalf("the bot's fire took Zarya from %.0f to %.0f through her barrier", before, got)
	}
	if v := m.combat.Vitals(bubble.ID); v == nil || v.Total() >= 200 {
		t.Fatalf("the bot's fire did not damage the barrier: %v", v)
	}
	for i := 0; i < 145 && (m.made.Get(bubble.ID) != nil || healthOf(s, zarya) >= before); i++ {
		play(0.016, 0)
	}
	if len(s.madeOf(guidname.EntityParticleBarrier)) != 0 || brain.target != zarya.body || !brain.engine.Sees(zarya.body) {
		t.Fatal("the barrier did not end or the bot lost Zarya after it ended")
	}
	if got := healthOf(s, zarya); got >= before {
		t.Fatalf("the bot's fire did not damage Zarya after the barrier ended: %.0f", got)
	}
	zarya.mover.Relocate([3]float64{51, 1, 48})
	play(0.15, 0)
	if brain.engine.Sees(zarya.body) {
		t.Fatal("the bot saw Zarya through the wall")
	}
}

// A respawned training bot plays its spawn clip (bots.spawn_clip) with its target hard point 6.66 m over its feet: an AI that took
// it then aimed high at nothing (user, w170, Torbjorn's turret). It is no target until the clip ends, and then it is one at
// its real place. Fails without Match.botSpawning.
func TestNoAIMakesASpawningBotItsTarget(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	p := a.join(1, "Player", 1)
	a.run(1)
	var victim *bots.Bot
	for _, b := range m.bots {
		at := b.Position
		at[1] += 1
		if m.combat.Explode(p, at, func(d float64) float64 {
			if d < 0.5 {
				return 1e6
			}
			return 0
		}, 0.5) > 0 && b.Dead {
			victim = b
			break
		}
	}
	if victim == nil {
		t.Skip("no enemy training bot could be killed")
	}
	var fresh *bots.Bot
	sawSpawning, taken := false, false
	for i := 0; i < 80 && !taken; i++ {
		a.run(0.1)
		if fresh == nil && !slices.Contains(m.bots, victim) {
			for _, b := range m.bots {
				if b.NoticeEntity == victim.NoticeEntity && b.Entity != victim.Entity {
					fresh = b
				}
			}
		}
		if fresh == nil {
			continue
		}
		taken = slices.Contains((madeHost{m}).Foes(p.entity), fresh.Entity)
		if !taken {
			sawSpawning = true
			continue
		}
		at, ok := (searchWorld{m}).HardPoint(fresh.Entity, guidname.HardPointTarget)
		if !ok || math.Abs(at[1]-fresh.Position[1]) > 2.5 {
			t.Fatalf("taken with its hard point at %v (%v), its feet at %v", at, ok, fresh.Position)
		}
	}
	if fresh == nil || !sawSpawning || !taken {
		t.Fatalf("fresh %v, left out while spawning %v, taken after %v", fresh, sawSpawning, taken)
	}
}

// Catches: B.O.B. firing with his body facing where he was thrown (Ashe's ult, user w170). A body has no head pose: his mover turns
// at the rates his controller 0x153A names (n4: 36 and 36), so the record the clients draw faces the target, and never faster.
func TestBobTurnsHisBodyAtHisControllersRate(t *testing.T) {
	t.Parallel()
	var ashe uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Ashe" {
			ashe = h.GUID
		}
	}
	s, a, foe := pair(t, ashe, [3]float64{-12, 0, 58}) // beside where his 4 s charge ends: his reach is 40 m
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{foe, steady(input{})})
	s.drive(0.1, actor{a, steady(input{buttons: btnUltimate})}, actor{foe, steady(input{})})
	bob := bobOf(s)
	if bob == nil {
		t.Fatal("no B.O.B. after Ashe's ultimate")
	}
	m := s.a.m
	points, targeted, facing, steps := m.made.FireControlPoints(bob.ID), false, false, 0.0
	last := bob.Yaw
	for at := 0.0; at < 7; at += world.TickSeconds * 3 {
		s.drive(world.TickSeconds*3, actor{a, steady(input{})}, actor{foe, steady(input{})})
		driven := m.pawnDriven(bob)
		if !driven {
			steps = max(steps, math.Abs(math.Remainder(bob.Yaw-last, 2*math.Pi)))
		}
		last = bob.Yaw
		target, _, _, _ := m.made.ShooterAim(bob.ID)
		if target == 0 {
			continue
		}
		targeted = true
		if place, _, ok := (madeHost{m}).Place(target); ok && !driven {
			want := math.Atan2(place.X-bob.Position.X, place.Z-bob.Position.Z)
			facing = facing || math.Abs(math.Remainder(bob.Yaw-want, 2*math.Pi)) < 0.05
		}
	}
	t.Logf("fire control points %x, biggest turn in 3 ticks %v", points, steps)
	if !targeted || !facing {
		t.Fatalf("B.O.B. held a target %v, faced it %v", targeted, facing)
	}
	if limit := 36*3*world.TickSeconds + 0.01; steps > limit {
		t.Fatalf("B.O.B. turned %v in 3 ticks, over the rate's %v", steps, limit)
	}
}

// Catches: a filler bot snapping onto its target in one command (botengage.go aimEngaged). While it holds a target it turns at the
// rates its AI's engage state names, as a made pawn's head does (madeHead).
func TestVsAIFillersTurnAtTheirAIsRates(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	untilControl(t, a, p)
	last, was := map[*Player]int{}, map[*Player][3]float64{}
	frames, worst := 0, 0.0
	for i := 0; i < 62*40; i++ {
		a.step()
		for team := 0; team < 2; team++ {
			for _, b := range botsOf(a.m, team) {
				br := b.bot.brain
				if !b.hasBody || br == nil || b.mover == nil {
					continue
				}
				yaw, pitch, named := br.engine.AimRates(true)
				on := br.target != 0 && named && !br.intent.HasAim && yaw < 100 && pitch < 100
				at := b.mover.Position
				before, seen := was[b]
				// the frame it takes the target counts: that is the snap; a respawn's new place and facing does not
				if on && seen && math.Hypot(at[0]-before[0], at[2]-before[2]) < 1 {
					frames++
					turned := math.Abs(math.Remainder(float64(b.mover.Yaw-last[b])*2*math.Pi/65536, 2*math.Pi))
					worst = max(worst, turned/yaw)
				}
				last[b], was[b] = b.mover.Yaw, at
			}
		}
	}
	if frames == 0 {
		t.Skip("no filler held a target under a limiting rate in 40 s")
	}
	if limit := 2.5 * world.TickSeconds; worst > limit { // a frame may step two of its commands
		t.Fatalf("over %d frames a filler turned %v of its rate's second in a frame, want at most %v", frames, worst, limit)
	}
	t.Logf("%d frames, worst %v of a second's rate", frames, worst)
}

// Catches: a turret that swapped targets whenever another foe came nearer (user, w170: "erratic, constantly switching targets"):
// engage took the nearest foe every frame. With two foes in view it holds the first (STUStatescriptStateTargetSelectorScriptedBonus on its target variable,
// driver.AIEngine.KeepsTarget) when the other walks closer, and takes the other only when the wall hides the first. Fails without
// KeepsTarget.
func TestAMadePawnHoldsItsTargetUntilItLosesSight(t *testing.T) {
	t.Parallel()
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	who := []sceneHero{{"Alpha", torb, 0}, {"Bravo", tankHero, 1}, {"Charlie", tankHero, 1}}
	first := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 2})) }, who...)
	first.placeFrom(first.order[0], first.order[0], [3]float64{0, 0, 30})
	at := first.order[0].mover.Position
	// a wall left of the turret's line from 6 m to 7 m ahead, 4 m to 12 m to the side: the far foe goes behind it
	wall := block{at[0] + 3, at[0] + 12, 1, 12, at[2] + 6, at[2] + 7}
	lib := stageLibrary(t, practice([2]int{1, 2}), wall)
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = lib }, who...)
	a, b, c := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, [3]float64{-3, 0, 10}) // nearer, in view: the first target
	s.placeFrom(c, a, [3]float64{-9, 0, 20}) // farther, in view
	idle := func(p *Player) actor { return actor{p, steady(input{})} }
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, idle(b), idle(c))
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, idle(b), idle(c))
	s.drive(5, actor{a, steady(look)}, idle(b), idle(c))
	turret := torbTurretOf(s)
	if turret == nil {
		t.Fatal("no turret after 5 s")
	}
	held := func() uint32 { h, _, _, _ := s.a.m.made.ShooterAim(turret.ID); return h }
	if held() != b.body {
		t.Fatalf("the turret holds %08X, want the nearer %08X (other %08X)", held(), b.body, c.body)
	}
	t.Logf("turret at %v, wall %v", turret.Position, wall)
	// the other foe comes nearer, in view: the turret stays on its target
	s.placeFrom(b, a, [3]float64{-3, 0, 14})
	s.placeFrom(c, a, [3]float64{0, 0, 9})
	for i := 0; i < 40; i++ {
		s.drive(0.05, actor{a, steady(look)}, idle(b), idle(c))
		if got := held(); got != b.body {
			t.Fatalf("frame %d: the turret swapped to %08X while %08X stands in view", i, got, b.body)
		}
	}
	// its target goes behind the wall: it swaps to the one it sees
	s.placeFrom(b, a, [3]float64{8, 0, 14})
	s.drive(0.2, actor{a, steady(look)}, idle(b), idle(c))
	if got := held(); got != c.body {
		t.Fatalf("with its target behind the wall the turret holds %08X, want %08X", got, c.body)
	}
	// the first coming back into view does not take it back
	s.placeFrom(b, a, [3]float64{-3, 0, 5})
	s.drive(1, actor{a, steady(look)}, idle(b), idle(c))
	if got := held(); got != c.body {
		t.Fatalf("the turret went back to %08X, want it to stay on %08X", got, c.body)
	}
}
