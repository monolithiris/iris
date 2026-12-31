// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/gamehost"
)

// A body's hard point stands where its client draws it: on the bones its hit volumes are posed on (the stance with the base tree's
// idle delta over it), not in the stance's first frame, also on a body that had no input since it was made, whose client plays the
// idle at a phase of its own (standingFor): the loop's middle pose stands for it. LIVE: Sombra's hack (0xB1B n59 TrackRay at the
// target's hard point 0x01, #432) read a standing Roadhog bot's at these heights over his feet in three runs (20261114-131529 hack2,
// -182525 hp_sombra, -184552 hp_phase); the stance's first frame alone gives 1.373, 4.3 cm off them on average.
var hogHardPointReads = []float64{1.3091, 1.2899, 1.3778, 1.3534, 1.2911, 1.3837, 1.3359}

func TestAStandingBotsHardPointIsWhereItsClientDrawsIt(t *testing.T) {
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = stageLibrary(t, game); d.Bots = &bots.Table{} })
	p := a.join(1, "Sombra", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, "Sombra"))
	a.run(1)
	info, err := a.m.SpawnBot(p, heroNamed(t, "Roadhog"), gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true})
	if err != nil {
		t.Fatal(err)
	}
	var hog *Player
	for _, h := range a.m.heroBots() {
		if h.entity == info.Entity {
			hog = h
		}
	}
	if hog == nil {
		t.Fatal("no Roadhog bot")
	}
	a.run(1)
	at, ok := searchWorld{a.m}.HardPoint(hog.body, 0x0DC0000000000001)
	if !ok {
		t.Fatal("no hard point 0x01")
	}
	y := at[1] - hog.mover.Position[1]
	off := 0.0
	for _, r := range hogHardPointReads {
		off += math.Abs(y-r) / float64(len(hogHardPointReads))
	}
	t.Logf("hard point 0x01 at %.4f m over the feet, %.4f m off the client's reads on average", y, off)
	if off > 0.04 {
		t.Errorf("hard point 0x01 at %.4f m over the feet is %.4f m off the client's reads on average; the idle's middle pose is 3.6 cm off", y, off)
	}
}

// Catches: a hard point of another body read in the viewer's own command at its present place while its place is read where his
// client drew it (seenFacts) and the TrackRay aimed at it casts on that view: Sombra's hack (0xB1B n59, flag +0x15A 1) ran its ray
// toward the target's 0x01 where it stands now and tested the body where she drew it.
func TestAHardPointReadInTheViewersCommandIsWhereHisClientDrewIt(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Sombra"), 0}, sceneHero{"Bravo", heroNamed(t, "Roadhog"), 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	s.drive(1, actor{a, steady(input{delay: 300})}, actor{e, steady(input{})})
	at := a.mover.Position
	e.mover.Relocate([3]float64{at[0] + 3, at[1], at[2] + 10})
	s.drive(0.05, actor{a, steady(input{delay: 300})}, actor{e, steady(input{})}) // the history takes the new place; 0.3 s back does not
	m := s.a.m
	const centre = 0x0DC0000000000001
	now, ok := searchWorld{m}.HardPoint(e.body, centre)
	if !ok {
		t.Fatal("no hard point 0x01")
	}
	a.inCommand = true // her command runs (Match.Movement)
	got, ok := a.bodyScript.World.HardPoint(e.body, centre)
	_, tick, _ := m.commandView(a.body)
	shift, _ := m.combat.SeenShift(a, e.body, tick)
	a.inCommand = false
	want := [3]float64{now[0] + shift[0], now[1] + shift[1], now[2] + shift[2]}
	if math.Abs(shift[0]) < 1 {
		t.Fatalf("the view does not hold the old place (shift %v); the scene proves nothing", shift)
	}
	if !ok || math.Hypot(got.X-want[0], got.Z-want[2]) > 1e-3 || math.Abs(got.Y-want[1]) > 1e-3 {
		t.Errorf("hard point 0x01 in her command at %v, want where she drew it %v (now %v)", got, want, now)
	}
	if got, _ := a.bodyScript.World.HardPoint(e.body, centre); math.Abs(got.X-now[0]) > 1e-3 {
		t.Errorf("hard point 0x01 outside her command at %v, want where it stands now %v", got, now)
	}
}
