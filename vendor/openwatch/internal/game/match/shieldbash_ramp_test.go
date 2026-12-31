// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
	"time"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// shieldBashOn plays what the live runs played (tools/autotest/bs1_brigitte_bash_slope.txt): the Practice Range with the map's own
// collision and, as live, the made entities' model shapes, Brigitte standing at a place facing yaw, her barrier up for 12 ticks,
// then primary under it. It gives how far the bash carried her and what her barrier lost.
func shieldBashOn(t *testing.T, library *collision.Library, at [3]float64, yaw int) (travelled, lost float64) {
	t.Helper()
	// s167: the library loads the map in the background (a match takes no collision while it loads, baseWorld), so the bash is
	// played only once the Range's world is in: run beside other tests (graphs already loaded, no wait at the pick) it began
	// before, on no ramp, and the barrier numbers were of that half-loaded match.
	game := practice([2]int{1, 0})
	mode := game.ModeGUID
	for i := 0; library.WorldWhenReady(game.MapGUID, game.Name, &mode) == nil; i++ {
		if i > 3000 {
			t.Fatal("no collision for the Practice Range")
		}
		time.Sleep(100 * time.Millisecond)
	}
	library.Wait()
	a := newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library })
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, "Brigitte"))
	a.run(1)
	frame := uint32(a.tick)
	p.mover.Relocate(at)
	step := func(buttons, ticks int) {
		for range ticks {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe, Yaw: yaw}})
			a.run(0.016)
		}
	}
	step(0, 40)
	from := p.mover.Position
	step(btnSecondary, 12)
	var barrier uint32
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF == 0x2284 {
			barrier = e.ID
		}
	}
	if barrier == 0 {
		t.Fatal("no barrier 0x2284")
	}
	before, _ := a.m.bodyPools(barrier)
	step(btnSecondary|btnPrimary, 4)
	step(btnSecondary, 40)
	after, _ := a.m.bodyPools(barrier)
	dx, dz := p.mover.Position[0]-from[0], p.mover.Position[2]-from[2]
	return math.Hypot(dx, dz), before.Now[0] - after.Now[0]
}

// Catches (bb1, live: 0.48 m of the bash's 6 m on the Practice Range ramp, then speed 1, her barrier 250 -> 245, the client snapped back
// 0.44-0.86 m): her Shield Bash's TrackRay 0xEE3 n134 meeting her own raised barrier. The older tests could not see it: their
// library has no model shapes (the live server's come from the pack's rigs, here from the install), so a barrier was never met.
func TestShieldBashLeavesHerOwnBarrierAlone(t *testing.T) {
	testutil.Alone(t) // Practice Range collision wait hangs the match package under gate load
	t.Parallel()
	// the Range's collision is built from the install (the gate's tree has no local/game_path.txt): without one it never comes
	gamedatatest.Game(t)
	library, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		at   [3]float64
		yaw  int
	}{{"off the ramp's side", [3]float64{49.9, 1, 15.7}, -32768}, {"down the ramp", [3]float64{49.9, 1, 15.7}, 25486},
		{"up the ramp", [3]float64{54.3, -1.8, 10.4}, -7282}, {"flat", [3]float64{66, -2, 0}, -32768}} {
		travelled, lost := shieldBashOn(t, library, c.at, c.yaw)
		t.Logf("%s: travelled %.2f m, barrier lost %.1f", c.name, travelled, lost)
		if lost != 0 {
			t.Errorf("%s: her own barrier lost %.1f", c.name, lost)
		}
		if travelled < 4 {
			t.Errorf("%s: the bash carried her %.2f m, want at least 4", c.name, travelled)
		}
	}
}

// Catches a rule that took every barrier out of the Shield Bash's ray: an enemy's raised barrier ahead answers 7 (its receiver 0x...2A),
// so n134 meets it, n132 takes the bash's 5 from it and n141 ends the bash short of the barrier.
func TestShieldBashStopsAtAnEnemysBarrier(t *testing.T) {
	t.Parallel()
	const brigitte uint64 = guidname.HeroBrigitte
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", brigitte, 0}, sceneHero{"Beta", brigitte, 1})
	a, b := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, [3]float64{0, 0, 5})
	raise := input{buttons: btnSecondary, held: true, yaw: -32768}
	s.drive(1, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{b, steady(raise)})
	barrier := func(of *Player) uint32 {
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2284 && !e.Gone() && e.Master == of.entity {
				return e.ID
			}
		}
		t.Fatal("no barrier 0x2284")
		return 0
	}
	own, theirs := barrier(a), barrier(b)
	ownBefore, _ := s.a.m.bodyPools(own)
	theirsBefore, _ := s.a.m.bodyPools(theirs)
	from := a.mover.Position
	s.drive(0.05, actor{a, steady(input{buttons: btnSecondary | btnPrimary, held: true})}, actor{b, steady(raise)})
	s.drive(1, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{b, steady(raise)})
	ownAfter, _ := s.a.m.bodyPools(own)
	theirsAfter, _ := s.a.m.bodyPools(theirs)
	travelled := math.Hypot(a.mover.Position[0]-from[0], a.mover.Position[2]-from[2])
	t.Logf("travelled %.2f m, own barrier %.0f -> %.0f, enemy's %.0f -> %.0f", travelled, ownBefore.Now[0], ownAfter.Now[0], theirsBefore.Now[0], theirsAfter.Now[0])
	if ownBefore.Now[0] != ownAfter.Now[0] {
		t.Errorf("her own barrier went %.0f -> %.0f", ownBefore.Now[0], ownAfter.Now[0])
	}
	if theirsBefore.Now[0]-theirsAfter.Now[0] != 5 {
		t.Errorf("the enemy's barrier went %.0f -> %.0f, want 5 less", theirsBefore.Now[0], theirsAfter.Now[0])
	}
}

// Catches: Brigitte Shield Bash (0.5 m expanded sphere cast, 0x0EE3 n134/n136) diverging from the client against
// deployed enemy barriers — missing at point-blank or glancing lateral offsets (zero-radius raycast vs 0.5 m sphere
// sweep), hitting a lowered/phased enemy barrier (missing PhasedOut status in madeFacts), or stopping at distance 0
// inside an enemy Winston dome instead of sweeping to the inner shell.
func TestShieldBashSweepMatchesDeployedAndPhasedBarriers(t *testing.T) {
	t.Parallel()
	const brigitte uint64 = guidname.HeroBrigitte

	runBrigVsBrig := func(t *testing.T, offset [3]float64, enemyHoldsShield bool) (travelled, enemyBarrierLost float64) {
		t.Helper()
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Alpha", brigitte, 0}, sceneHero{"Beta", brigitte, 1})
		a, b := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(b, a, offset)
		raise := input{buttons: btnSecondary, held: true, yaw: -32768}
		s.drive(0.8, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{b, steady(raise)})
		var theirs uint32
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2284 && !e.Gone() && e.Master == b.entity {
				theirs = e.ID
			}
		}
		if theirs == 0 {
			t.Fatal("enemy Brigitte has no barrier 0x2284")
		}
		if !enemyHoldsShield {
			// Enemy drops shield so its barrier enters PhaseOut.
			s.drive(0.4, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{b, steady(input{yaw: -32768})})
		}
		enemyIn := steady(input{yaw: -32768})
		if enemyHoldsShield {
			enemyIn = steady(raise)
		}
		before, _ := s.a.m.bodyPools(theirs)
		from := a.mover.Position
		s.drive(0.05, actor{a, steady(input{buttons: btnSecondary | btnPrimary, held: true})}, actor{b, enemyIn})
		s.drive(0.8, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{b, enemyIn})
		after, _ := s.a.m.bodyPools(theirs)
		return math.Hypot(a.mover.Position[0]-from[0], a.mover.Position[2]-from[2]), before.Now[0] - after.Now[0]
	}

	t.Run("point-blank deployed shield", func(t *testing.T) {
		t.Parallel()
		travelled, lost := runBrigVsBrig(t, [3]float64{0, 0, 1.5}, true)
		if lost != 5 {
			t.Errorf("point-blank bash dealt %.1f to deployed enemy shield, want 5 (travelled %.2f m)", lost, travelled)
		}
		if travelled > 1.5 {
			t.Errorf("point-blank bash went %.2f m through a shield 1.5 m ahead", travelled)
		}
	})

	t.Run("lowered phased barrier ignored", func(t *testing.T) {
		t.Parallel()
		travelled, lost := runBrigVsBrig(t, [3]float64{0, 0, 5}, false)
		if lost != 0 {
			t.Errorf("bash dealt %.1f to a lowered/phased enemy barrier, want 0", lost)
		}
		if travelled < 3.5 {
			t.Errorf("bash stopped early at %.2f m on a lowered enemy barrier", travelled)
		}
	})

	t.Run("inside enemy Winston dome sweeps to inner shell", func(t *testing.T) {
		t.Parallel()
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Brigitte", brigitte, 0}, sceneHero{"Winston", guidname.HeroWinston, 1})
		a, w := s.order[0], s.order[1]
		s.placeFrom(w, w, [3]float64{0, 0, 30})
		s.placeFrom(a, w, [3]float64{0, 0, -2.5}) // inside Winston's 5 m dome, facing +z toward center -> far edge at 7.5 m
		s.drive(0.1, actor{a, steady(input{})}, actor{w, steady(input{buttons: zBtnE})})
		s.drive(0.8, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{w, steady(input{})})
		// Move Winston out of the bash lane so only his dome stands ahead.
		s.placeFrom(w, w, [3]float64{12, 0, 0})
		s.drive(0.1, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{w, steady(input{})})
		from := a.mover.Position
		s.drive(0.05, actor{a, steady(input{buttons: btnSecondary | btnPrimary, held: true})}, actor{w, steady(input{})})
		s.drive(0.8, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{w, steady(input{})})
		travelled := math.Hypot(a.mover.Position[0]-from[0], a.mover.Position[2]-from[2])
		if travelled < 4.0 {
			t.Errorf("Shield Bash from inside enemy Winston dome travelled only %.2f m (falsely stopped on dome interior?)", travelled)
		}
	})
}
