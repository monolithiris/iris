// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

func TestLimitedDuelUnpickDoesNotRollBackThePreview(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(0x08000000000007F7, guidname.ModeElimination, "Limited Duel", false, []int{1, 1})
	if !ok {
		t.Fatal("no Limited Duel map")
	}
	game.PremadeRuleset = 0x0FD0000000000068
	a := newCustomBench(t, game, Custom{On: true, Owner: 1})
	p, other := a.join(1, "First", 0), a.join(2, "Second", 1)
	view := viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil)
	a.ackDelay(other, pingTrip, nil)
	a.spawn(p)
	a.spawn(other)
	facts := controllerFacts{a.m}
	var choices []uint64
	for i := 0; i < 62*8; i++ {
		a.step()
		choices = facts.UsableHeroes(p.entity)
		if len(choices) == 3 && screenInstance(p) != 0 {
			break
		}
	}
	if len(choices) != 3 || screenInstance(p) == 0 {
		t.Fatal("Limited Duel did not show three heroes")
	}
	a.pick(p, choices[0])
	for range 15 {
		a.step()
	}
	before := len(view.Entity(p.entity).Applied)
	const lockedPick = 2114
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessagePickHero, heroselect.PickBag(0), screenInstance(p)), a.now)
	for range 8 {
		a.step()
	}
	if got := view.Var(p.entity, 0, lockedPick); got != false {
		t.Errorf("the client still holds the pick after unpicking: %v", got)
	}
	for _, update := range view.Entity(p.entity).Applied[before:] {
		if update.Frame.Owner && update.Frame.Correction {
			t.Errorf("unpick caused an immediate rollback at tick %d", update.Tick)
		}
	}
}

// confirmBench is a custom Escort on Gibraltar whose one player picked twice, the game mode started and he picked again, his
// client trip ticks away (ackDelay). The custom game's assemble keeps the screen open after a pick, as in the report of
// 2026-11-03. It returns the ticks of the controller frames with C = 1 his client got in the 4 s after the last pick.
func confirmBench(t *testing.T, trip int) []int {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	a := newCustomBench(t, game, Custom{On: true})
	p := a.join(1, "Mugi", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, trip, nil)
	a.spawn(p)
	for _, hero := range []uint64{strikeHero, chargeHero} {
		a.pick(p, hero)
		a.run(1)
	}
	a.m.StartGameMode()
	a.run(1)
	a.pick(p, strikeHero)
	seen := len(view.Entity(p.entity).Applied)
	a.run(4)
	var ticks []int
	for _, applied := range view.Entity(p.entity).Applied[seen:] {
		if applied.Frame.Owner && applied.Frame.Correction {
			ticks = append(ticks, applied.Tick)
		}
	}
	return ticks
}

// A pick is told to the controller, not stepped, so none of its owner frames goes with C = 1 (rollback.go), at any ping. Each
// C = 1 makes the client re-simulate the controller up to its present, with no cosmetic entity made or removed: a hero select it
// opened in that time left its preview model standing in the match.
func TestAPickSendsNoControllerCorrection(t *testing.T) {
	t.Parallel()
	for _, trip := range []int{2, pingTrip} {
		t.Run(fmt.Sprint(trip), func(t *testing.T) {
			t.Parallel()
			if ticks := confirmBench(t, trip); len(ticks) != 0 {
				t.Errorf("controller frames with C = 1 at ticks %v in the 4 s after the last pick, want none", ticks)
			}
		})
	}
}

// Opening and closing hero select sends no C = 1 either, and the client still ends with the server's value.
func TestOpeningHeroSelectSendsNoControllerCorrection(t *testing.T) {
	t.Parallel()
	for _, trip := range []int{2, pingTrip} {
		t.Run(fmt.Sprint(trip), func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{1, 0}), nil)
			p := a.join(1, "Preview", 0)
			view := viewOf(t, a, p)
			a.ackDelay(p, trip, nil)
			a.spawn(p)
			a.run(2)
			a.pick(p, chargeHero)
			a.run(2)
			start, seen := a.tick, len(view.Entity(p.entity).Applied)
			for i, at := range []int{0, 41, 82, 114, 247, 288} { // the presses of the run in the game that left a model
				for a.tick-start < at {
					a.step()
				}
				open := i%2 == 0
				a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageOpenOrClose, openBag(open), screenInstance(p)), a.now)
				for range 5 {
					a.step()
				}
				if got := view.Var(p.entity, 0, heroselect.OpenSelect); got != open {
					t.Errorf("press %d: the client holds open flag %v, want %t", i, got, open)
				}
			}
			a.run(2)
			for _, applied := range view.Entity(p.entity).Applied[seen:] {
				if applied.Frame.Owner && applied.Frame.Correction {
					t.Errorf("a controller frame with C = 1 at tick %d", applied.Tick-start)
				}
			}
		})
	}
}

// Every controller frame names a CmFD past the frame the client is at when it applies it, a round trip after the server's, so that the
// client plays none of its key presses again when it undoes its records: one that had just opened hero select left its preview model
// standing in the match (10 of 27 in the game at 185 ms). The client skips a frame whose CmFD is not past the last one's.
func TestAControllersFramesNameAFramePastTheClients(t *testing.T) {
	t.Parallel()
	for _, trip := range []int{2, pingTrip, 40} {
		t.Run(fmt.Sprint(trip), func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{1, 0}), nil)
			p := a.join(1, "Preview", 0)
			view := viewOf(t, a, p)
			a.ackDelay(p, trip, nil)
			a.spawn(p)
			a.run(3)
			seen, last, frames := len(view.Entity(p.entity).Applied), 0, 0
			for i := range 200 {
				if i%50 == 0 {
					a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageOpenOrClose, openBag(i%100 == 0), screenInstance(p)), a.now)
				}
				a.step()
				applied := view.Entity(p.entity).Applied
				for _, one := range applied[seen:] {
					if client := a.m.newestFrame(p) + trip; one.Frame.CMFD <= client || one.Frame.CMFD <= last {
						t.Fatalf("a frame names %d, after %d, with the client at %d", one.Frame.CMFD, last, client)
					}
					last, frames = one.Frame.CMFD, frames+1
				}
				seen = len(applied)
			}
			if frames < 100 {
				t.Errorf("%d controller frames in 200 ticks, want one nearly every tick", frames)
			}
			if lead := last - a.m.newestFrame(p); lead > trip+40 {
				t.Errorf("the last frame names one %d past the server's, want about the trip of %d", lead, trip)
			}
		})
	}
}

func TestAControllerRepeatsTheHeroSelectFlagAfterALostChunk(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		open bool
	}{{"stays open", true}, {"closes while lost", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{1, 0}), nil)
			p := a.join(1, "Preview", 0)
			view := viewOf(t, a, p)
			setOpen := func(open bool) {
				value := gameMessageTo(p.entity, guidname.MessageOpenOrClose, openBag(open), screenInstance(p))
				a.m.GameMessage(p, value, a.now)
			}
			armed, lost := false, false
			var again any
			a.ackDelay(p, 4, func(u *world.EntityUpdate) bool {
				if !armed || p.controller == nil || u.Stream != p.controller.Stream {
					return false
				}
				for _, applied := range view.Entity(p.entity).Applied {
					value, carried := applied.Frame.EntityVars[heroselect.OpenSelect]
					if applied.Frame.Last != u.ChunkLast || !carried {
						continue
					}
					if !lost {
						lost = true
						if !tc.open {
							setOpen(false)
						}
						return true
					}
					again = value.Value
				}
				return false
			})
			a.spawn(p)
			a.run(2)
			a.pick(p, chargeHero)
			a.run(2)
			armed = true
			setOpen(true)
			a.run(1)
			if !lost || again != tc.open {
				t.Errorf("chunk with the open flag lost %t, sent again with %v, want %t", lost, again, tc.open)
			}
		})
	}
}

// The client records what its own graph does on a respawn and undoes it when the record is 40 command frames old, up to a round trip
// and 16 frames after the respawn's own frame plus 40 (the CmFD a frame names, driver/rollback.go names): the "alive" #12318 of 0xC90 went back to false then (measured in the game). So the
// server's value goes again in every frame of that time, with C = 0.
func TestARespawnsAliveFlagGoesAgainWhenTheClientUndoesIt(t *testing.T) {
	t.Parallel()
	const alive = 12318
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	for _, trip := range []int{2, 12} {
		t.Run(fmt.Sprint(trip), func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, game, nil)
			p, other := a.join(1, "First", 0), a.join(2, "Second", 1)
			view := viewOf(t, a, p)
			for _, q := range []*Player{p, other} {
				a.ackDelay(q, trip, nil)
				a.spawn(q)
				a.pick(q, chargeHero)
			}
			for i := 0; i < 62*60 && (!p.hasBody || modeStage(a) != stageRound); i++ {
				a.skipIdle(p, 1, stageSetup)
				a.step()
			}
			a.run(2)
			seen := len(view.Entity(p.entity).Applied)
			if !a.m.combat.Kill(p, nil) {
				t.Fatal("the player did not die")
			}
			a.run(14)
			given := 0
			carried := map[int]bool{}
			for _, applied := range view.Entity(p.entity).Applied[seen:] {
				instance := applied.Frame.Instances[1]
				if instance == nil || instance.Vars[alive].Value != true {
					continue
				}
				if given == 0 {
					given = applied.Tick
				}
				carried[applied.Tick-given] = true
				if applied.Frame.Correction {
					t.Errorf("the flag went with C = 1, %d ticks after the respawn", applied.Tick-given)
				}
			}
			if given == 0 {
				t.Fatal("the respawn gave no alive flag")
			}
			for after := 40; after <= 41+trip+16; after++ {
				if !carried[after] {
					t.Errorf("the flag did not go again %d ticks after the respawn", after)
				}
			}
			if len(carried) > 3*trip+46 {
				t.Errorf("the flag went in %d frames, want it to stop", len(carried))
			}
		})
	}
}

func TestRapidHeroHoversDoNotTriggerControllerCorrections(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	p := a.join(1, "Preview", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 2, nil)
	a.spawn(p)
	a.run(2)
	a.pick(p, heroGUID(t, a.m.deps, "Soldier: 76"))
	a.run(2)
	relay := p.controller.Comp.Running(0x292E)
	if relay == nil {
		t.Fatal("the Practice Range controller has no training relay")
	}

	start, seen := a.tick, len(view.Entity(p.entity).Applied)
	a.m.GameMessage(p, gameMessageTo(p.entity, guidname.MessageOpenOrClose, openBag(true), screenInstance(p)), a.now)
	// Match the hover timing of the reported overlap. There is no pick after the menu opens.
	offsets := []int{33, 44, 54, 69, 80, 87, 92, 99, 105, 112, 126, 147, 162}
	heroes := []uint64{strikeHero, chargeHero}
	for i, offset := range offsets {
		for a.tick-start < offset {
			a.step()
		}
		hover := gameMessageTo(p.entity, guidname.MessageHoverHero, heroselect.PickBag(heroes[i%2]), relay.ID)
		a.m.GameMessage(p, hover, a.now)
	}
	a.run(1)

	const relayHero = 0x3369
	last := relay.FindVar(expr.InstanceScope, relayHero, false)
	if last == nil || !expr.Same(last.Value(), expr.Asset{GUID: heroes[(len(offsets)-1)%2]}) {
		t.Fatal("the training relay did not receive the final hovered hero")
	}
	var corrections []int
	for _, applied := range view.Entity(p.entity).Applied[seen:] {
		if instance := applied.Frame.Instances[relay.ID]; instance != nil {
			if _, sent := instance.Vars[relayHero]; sent {
				t.Fatal("the training relay's hover parameter reached the client")
			}
		}
		if applied.Frame.Owner && applied.Frame.Correction {
			corrections = append(corrections, applied.Tick-start)
		}
	}
	if len(corrections) != 0 {
		t.Errorf("corrections at ticks %v, want none", corrections)
	}
}
