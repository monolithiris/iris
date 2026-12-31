// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"slices"
	"sort"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// graphsOf are the graph indexes running on a component.
func graphsOf(c *runtime.Component, into map[int]bool) {
	if c == nil {
		return
	}
	for _, inst := range c.Instances() {
		if inst.Graph != nil && !inst.Stopped {
			into[inst.Graph.Index] = true
		}
	}
}

func yetiDuel(t *testing.T) (*bench, *Player, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapNepalVillageWinter, guidname.ModeYetiHunter, "", false, []int{1, 2})
	if !ok {
		t.Skip("no Yeti Hunter data")
	}
	a := newBenchCard(t, game, 0x063000000000004B, serverOnly(nil))
	yeti, mei := a.join(1, "Yeti", 0), a.join(2, "Mei", 1)
	a.spawn(yeti)
	a.pick(yeti, guidname.HeroWinston)
	a.spawn(mei)
	a.pick(mei, guidname.HeroMei)
	a.runToPlay()
	if yeti.bodyScript == nil || mei.bodyScript == nil {
		t.Fatal("the hunt did not give both players bodies")
	}
	return a, yeti, mei
}

func TestYetiHunterIntroStartsTheRoundWithAutomaticHeroes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hunters int
		skip    bool
	}{
		{"complete", 1, false},
		{"skip", 1, true},
		{"full_skip", 5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, ok := testDeps(t).Maps.Find(guidname.MapNepalVillageWinter, guidname.ModeYetiHunter, "", false, []int{1, 5})
			if !ok {
				t.Fatal("no Yeti Hunter data")
			}
			a := newBenchCard(t, game, 0x063000000000005B, serverOnly(nil))
			yeti := a.join(1, "Yeti", 0)
			players := []*Player{yeti}
			for i := 0; i < tc.hunters; i++ {
				players = append(players, a.join(uint64(i+2), string(rune('A'+i)), 1))
			}
			for _, p := range players {
				a.m.MapLoaded(p, a.now)
			}
			waitArchives(t, a, 30, func() bool {
				return a.m.mode != nil && a.m.mode.Comp.Running(0x12A9) != nil
			}, "Yeti Hunter's opening movie")
			started := a.now
			for a.m.stage() < 3 && a.now-started < 16 {
				if tc.skip {
					for _, p := range players {
						p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
					}
				}
				a.step()
			}
			if tc.skip && a.now-started >= 15 {
				t.Errorf("the vote did not skip the movie: stage %d after %.2f seconds", a.m.stage(), a.now-started)
			}
			if !tc.skip && a.now-started < 14.8 {
				t.Errorf("the movie ended without a vote after %.2f seconds", a.now-started)
			}
			a.run(5) // Let the mode's three-second missing-Yeti check run.
			if a.m.stage() != 3 || a.m.over() || !a.m.controlReleased() {
				winner, named := a.m.wonBy()
				t.Fatalf("stage %d, control %v, over %v, winner %d (%v)", a.m.stage(), a.m.controlReleased(), a.m.over(), winner, named)
			}
			if yeti.hero.GUID != guidname.HeroWinston || !yeti.hasBody {
				t.Fatalf("the Yeti has hero %X, body %v", yeti.hero.GUID, yeti.hasBody)
			}
			for _, p := range players[1:] {
				if p.hero.GUID != guidname.HeroMei || !p.hasBody {
					t.Errorf("hunter %s has hero %X, body %v", p.name, p.hero.GUID, p.hasBody)
				}
			}
		})
	}
}

func TestYetiHunterIntroClosesOnEachClientAfterLoss(t *testing.T) {
	const intro = 0x12A9
	for _, skip := range []bool{false, true} {
		name := "natural"
		if skip {
			name = "skip"
		}
		t.Run(name, func(t *testing.T) {
			game, ok := testDeps(t).Maps.Find(guidname.MapNepalVillageWinter, guidname.ModeYetiHunter, "", false, []int{1, 5})
			if !ok {
				t.Skip("no Yeti Hunter data")
			}
			a := newBenchCard(t, game, 0x063000000000005B, nil)
			yeti, hunter := a.join(1, "Yeti", 0), a.join(2, "Hunter", 1)
			var lost *world.EntityUpdate
			a.ackDelay(yeti, 2, nil)
			a.ackDelay(hunter, pingTrip, func(u *world.EntityUpdate) bool { return u == lost })
			yetiView, hunterView := viewOf(t, a, yeti), viewOf(t, a, hunter)
			pull := hunterView.Pull
			hunterView.Pull = func() []clientview.Sent {
				return slices.DeleteFunc(pull(), func(sent clientview.Sent) bool { return sent.Update == lost })
			}

			a.m.MapLoaded(yeti, a.now)
			a.m.MapLoaded(hunter, a.now)
			waitArchives(t, a, 30, func() bool {
				return yetiView.State(GameModeEntity, intro, 6) && hunterView.State(GameModeEntity, intro, 6)
			}, "the intro's HUD suppression on both clients")
			box, step := a.boxes[hunter], a.onTick
			seen := len(box.entities)
			a.onTick = func() {
				step()
				if lost == nil && a.m.mode.Comp.Running(intro) == nil {
					for _, u := range box.entities[seen:] {
						if u.Entity == GameModeEntity && u.ChunkLast > 0 {
							lost = u
							break
						}
					}
				}
				seen = len(box.entities)
			}
			started := a.now
			for a.m.stage() < 3 && a.now-started < 17 {
				if skip {
					for _, p := range []*Player{yeti, hunter} {
						p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
					}
				}
				a.step()
			}
			if stage := a.m.stage(); stage != 3 {
				t.Fatalf("stage %d, want the hunt", stage)
			}
			waitArchives(t, a, 3, func() bool {
				return yetiView.Instance(GameModeEntity, intro) == 0 && hunterView.Instance(GameModeEntity, intro) == 0
			}, "both clients release the intro")
			if lost == nil {
				t.Fatal("the remote client did not lose an intro exit frame")
			}
			for _, view := range []*clientview.Client{yetiView, hunterView} {
				wantEnd := 1
				if skip {
					wantEnd = 0 // 0x963 enters StopScript without the natural end's n7.
				}
				if got := view.Ran(GameModeEntity, intro, 7); len(got) != wantEnd {
					t.Errorf("intro-end message runs %v, want %d", got, wantEnd)
				}
				for _, state := range view.Entity(GameModeEntity).LeftOn {
					if state.Graph == intro {
						t.Errorf("intro was removed while state %d was on", state.State)
					}
				}
			}
		})
	}
}

func TestYetiHunterHunterCannotSkipBeforeTheYetiLoads(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapNepalVillageWinter, guidname.ModeYetiHunter, "", false, []int{1, 5})
	if !ok {
		t.Fatal("no Yeti Hunter data")
	}
	for _, name := range []string{"arrives", "leaves"} {
		t.Run(name, func(t *testing.T) {
			a := newBenchCard(t, game, 0x063000000000004B, serverOnly(nil))
			yeti, mei := a.join(1, "Yeti", 0), a.join(2, "Mei", 1)
			a.m.MapLoaded(mei, a.now)
			a.onTick = func() {
				mei.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
			}
			a.run(7)
			if !mei.spawned || yeti.spawned {
				t.Fatalf("before the Yeti loads: hunter spawned %v, Yeti spawned %v", mei.spawned, yeti.spawned)
			}
			if stage := a.m.stage(); stage >= 3 || a.m.over() {
				winner, named := a.m.wonBy()
				t.Fatalf("one vote advanced to stage %d before the Yeti loaded: over %v, winner %d (%v)", stage, a.m.over(), winner, named)
			}
			if name == "leaves" {
				a.m.Leave(yeti, "left while loading")
				waitArchives(t, a, 20, a.m.over, "the hunt ending without a Yeti")
				if winner, named := a.m.wonBy(); !named || winner != nodes.NoWinner {
					t.Fatalf("a hunt with no Yeti ended with winner %d (%v), want a draw", winner, named)
				}
				return
			}
			a.m.MapLoaded(yeti, a.now)
			a.onTick = func() {
				for _, p := range []*Player{yeti, mei} {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
				}
			}
			waitArchives(t, a, 5, func() bool { return a.m.stage() == 3 }, "the hunt after both players vote")
			a.run(5)
			if a.m.over() || !a.m.controlReleased() || yeti.hero.GUID != guidname.HeroWinston || !yeti.hasBody ||
				mei.hero.GUID != guidname.HeroMei || !mei.hasBody {
				t.Fatal("the round did not let both players hunt after the Yeti arrived")
			}
		})
	}
}

func waitForMeat(a *bench) *entities.Entity {
	for end := a.now + 40; a.now < end; a.run(0.2) {
		for _, e := range a.m.made.Entities() {
			if e.Definition&0xffff == 0x1EA7 && !e.Gone() {
				return e
			}
		}
	}
	return nil
}

// The meat manager counts active pads through its tagged filter at 0x112A n219.
func TestYetiHunterMeatStartsRageAndExhaustedHunterLivesEndTheMatch(t *testing.T) {
	t.Parallel()
	a, yeti, mei := yetiDuel(t)
	safe := yeti.mover.Position
	stand := safe
	a.onTick = func() { yeti.mover.Relocate(stand) }
	for pickup := 1; pickup <= 4; pickup++ {
		food := waitForMeat(a)
		if food == nil {
			t.Fatalf("the mode did not make meat %d", pickup)
		}
		pad := a.m.objects.Runner(food.Maker)
		if pad == nil {
			t.Fatalf("meat %d has no pad", pickup)
		}
		stand, _, _ = pad.Pose()
		for end := a.now + 3; a.now < end && !food.Gone(); {
			a.step()
		}
		if !food.Gone() {
			t.Fatalf("the Yeti did not pick up meat %d", pickup)
		}
		stand = safe
		a.run(0.25)
		if pickup < 4 && ultCharge(yeti.bodyScript) != float64(pickup) {
			t.Fatalf("the Yeti has %.0f charge after meat %d", ultCharge(yeti.bodyScript), pickup)
		}
	}
	a.onTick = nil
	if !expr.Truthy(compVar(yeti.bodyScript.Comp, 842)) {
		t.Fatal("the fourth pickup did not start rage")
	}

	for gone := 1; gone <= 5; gone++ {
		if !a.m.scriptHealthFrom(mei.body, yeti.body, -500, true) {
			t.Fatalf("could not deal damage on hunter life %d", gone)
		}
		a.run(0.5)
		if got := expr.Int(modeVar(a.m.modePlay.mode, 4912)); got != gone {
			t.Fatalf("lost %d hunter lives, want %d", got, gone)
		}
		if gone == 5 {
			break
		}
		if a.m.over() {
			t.Fatalf("the hunt ended after only %d hunter deaths", gone)
		}
		for end := a.now + 15; a.now < end && (!mei.hasBody || a.m.combat.IsDead(mei)); {
			a.run(0.2)
		}
		if !mei.hasBody || a.m.combat.IsDead(mei) {
			t.Fatalf("the hunter did not respawn after death %d", gone)
		}
	}
	yetiCheckResult(t, a, yeti, mei)
}

func yetiCheckResult(t *testing.T, a *bench, winner, loser *Player) {
	t.Helper()
	for end := a.now + 35; a.now < end && !a.m.over(); {
		a.run(0.5)
	}
	if team, named := a.m.wonBy(); !a.m.over() || !named || team != winner.team {
		t.Fatalf("match over %v, winner team %d (named %v), want team %d", a.m.over(), team, named, winner.team)
	}
	results := a.m.Results()
	if len(results) != 2 {
		t.Fatalf("got %d results, want both players", len(results))
	}
	outcome := map[uint64]int{}
	for _, r := range results {
		outcome[r.Account] = r.Outcome
	}
	if won, ok := outcome[winner.account]; !ok || won != int(accounts.Win) {
		t.Fatalf("winner result: %v", results)
	}
	if lost, ok := outcome[loser.account]; !ok || lost != int(accounts.Loss) {
		t.Fatalf("loser result: %v", results)
	}
}

// A Yeti Hunter match starts: the mode graph 0x112A runs, the yeti team's player plays Winston and the hunters Mei, both
// bodies are made, and the mode's own child graphs are running once the hunt begins. The card's teams are one Winston (the
// yeti) against Meis (the mode's team entries allow Winston alone on one team and Mei alone on the other: bodies_test.go
// heroFor).
func TestYetiHunterStartsWithItsHeroes(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapNepalVillageWinter, guidname.ModeYetiHunter, "", false, []int{1, 2})
	if !ok {
		t.Skip("no Yeti Hunter data")
	}
	a := newBenchWith(t, game, nil)
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode script")
	}
	yeti := a.join(1, "Yeti", 0)
	a.spawn(yeti)
	a.pick(yeti, guidname.HeroWinston)
	var hunters []*Player
	for i := 0; i < 2; i++ {
		p := a.join(uint64(i+2), string(rune('A'+i)), 1)
		a.spawn(p)
		a.pick(p, guidname.HeroMei)
		hunters = append(hunters, p)
	}
	seen := map[int]bool{}
	for sec := 0; sec < 60; sec++ {
		a.run(1)
		graphsOf(a.m.modePlay.mode.Comp, seen)
		for _, p := range append([]*Player{yeti}, hunters...) {
			if p.controller != nil {
				graphsOf(p.controller.Comp, seen)
			}
			if p.bodyScript != nil {
				graphsOf(p.bodyScript.Comp, seen)
			}
		}
	}
	if os.Getenv("YETI_TRACE") != "" {
		var list []int
		for g := range seen {
			list = append(list, g)
		}
		sort.Ints(list)
		for _, g := range list {
			t.Logf("graph 0x%X ran", g)
		}
		t.Logf("stage %d", modeStage(a))
	}
	if !yeti.hasBody {
		t.Error("the yeti has no body")
	}
	for _, p := range hunters {
		if !p.hasBody {
			t.Errorf("hunter %s has no body", p.name)
		}
	}
	if !seen[0x112A] {
		t.Error("the mode graph 0x112A never ran")
	}
}
