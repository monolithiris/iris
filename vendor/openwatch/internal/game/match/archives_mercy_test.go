// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

var mercyMissions = []struct {
	name  string
	start func(*testing.T) (*bench, *Player)
}{
	{"Uprising", func(t *testing.T) (*bench, *Player) {
		a := newUprisingBench(t, true)
		return a, a.join(1, "Mercy", 0)
	}},
	{"Storm Rising", newStormRisingStory},
}

func spawnArchivesMercy(t *testing.T, a *bench, mercy, ally *Player) {
	t.Helper()
	a.ackDelay(mercy, pingTrip, nil)
	if ally != nil {
		a.ackDelay(ally, pingTrip, nil)
	}
	a.spawn(mercy)
	if ally != nil {
		a.spawn(ally)
	}
	for elapsed := 0.0; elapsed < 120 && (!mercy.selectOpen || a.m.mode.Comp.Running(archives.MovieGraph) != nil); elapsed += 0.25 {
		a.run(0.25)
	}
	if !mercy.selectOpen {
		t.Fatal("the hero select never opened")
	}
	picks := []struct {
		p    *Player
		hero uint64
	}{{mercy, guidname.HeroMercy}}
	if ally != nil {
		picks = append(picks, struct {
			p    *Player
			hero uint64
		}{ally, guidname.HeroTracer})
	}
	// Uprising takes the pick and spawns it at once. Storm Rising opens its hero select before its intro and takes the pick
	// only at its line-up, after the intro (skipped as startStormRisingStory skips it): each player picks on the screen
	// while its select is open and its hero is not yet the one it wants.
	for elapsed := 0.0; elapsed < 140 && (!mercy.hasBody || !a.m.controlReleased()); elapsed += 0.5 {
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			for range 30 { // every player holds the skip, as stormCommand does for one
				for _, pick := range picks {
					pick.p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
				}
				a.step()
			}
			continue
		}
		for _, pick := range picks {
			if !pick.p.hasBody && pick.p.selectOpen && pick.p.hero.GUID != pick.hero {
				pickOnScreen(a, pick.p, pick.hero)
			}
		}
		a.run(0.5)
	}
	if !mercy.hasBody || mercy.hero.GUID != guidname.HeroMercy || !a.m.controlReleased() {
		t.Fatalf("the mission did not spawn the chosen Mercy: stage %d, body %v, hero %#x, control released %v", a.m.stage(),
			mercy.hasBody, mercy.hero.GUID, a.m.controlReleased())
	}
	if ally != nil && (!ally.hasBody || ally.hero.GUID != guidname.HeroTracer) {
		t.Fatal("the mission did not spawn the chosen Tracer")
	}
}

func TestInstalledArchivesMercyRegeneratesWithoutAnAlly(t *testing.T) {
	for _, mission := range mercyMissions {
		t.Run(mission.name, func(t *testing.T) {
			a, p := mission.start(t)
			spawnArchivesMercy(t, a, p, nil)
			a.live(0.5, p)
			vitals := a.m.combat.Vitals(p.body)
			at := p.feet()
			at[0] += 8
			bot, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Passive: true, Place: &gamehost.BotPlace{At: &at}})
			if err != nil || vitals == nil {
				t.Fatal("could not create the combat setup", err)
			}
			attacker := a.botPlayer(bot.Entity)
			if attacker == nil {
				t.Fatal("could not create the combat setup")
			}
			a.m.combat.Explode(attacker, combat.Vec(eyeOf(p)), func(distance float64) float64 {
				if distance <= 1 {
					return 100
				}
				return 0
			}, 1)
			a.m.removeBot(attacker)
			if vitals.MostTotal()-vitals.Total() != 100 {
				t.Fatal("could not wound Mercy")
			}
			before := vitals.Total()
			a.live(3, p)
			if gained := vitals.Total() - before; gained < 20 {
				t.Fatalf("Mercy regained %.1f HP in three seconds", gained)
			}
		})
	}
}

func TestInstalledArchivesMercyFliesToADownedAllyAndRevives(t *testing.T) {
	for _, mission := range mercyMissions {
		t.Run(mission.name, func(t *testing.T) {
			a, mercy := mission.start(t)
			ally := a.join(2, "Tracer", 0)
			spawnArchivesMercy(t, a, mercy, ally)
			if a.m.maps.ModeGUID == guidname.ModeStormRising {
				openStormGarage(t, a, mercy)
			} else {
				mercy.mover.Relocate([3]float64{-65.99, 0, 2.79}) // open street at the first terminal
			}
			start := mercy.feet()
			origin := eyeOf(mercy)
			ground, found := [3]float64{}, false
			for _, dir := range [][2]float64{{0, 8}, {0, -8}, {8, 0}, {-8, 0}, {6, 6}, {-6, -6}, {6, -6}, {-6, 6}} {
				at, ok := a.m.groundUnder([3]float64{start[0] + dir[0], start[1], start[2] + dir[1]})
				if ok && a.m.bodySafeGround(at) && a.m.clearLine(origin, [3]float64{at[0], at[1] + 0.8, at[2]}, 10) {
					ground, found = at, true
					break
				}
			}
			if !found {
				t.Fatal("no clear ground for an ally near the mission spawn")
			}
			ally.mover.Relocate(ground)
			step := func(buttons, forward int) {
				target := ally.feet()
				target[1] += 0.65
				yaw, pitch := symAimAt(a, mercy, target)
				mercy.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe,
					Buttons: buttons, Forward: forward, Yaw: yaw, Pitch: pitch}})
				ally.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
				a.step()
			}
			for range 250 {
				step(0, 0)
			}
			a.m.combat.SetInvincible(mercy.body, nil, true)
			if !a.m.combat.Kill(ally, nil) {
				t.Fatal("could not down Tracer")
			}
			for range 185 {
				step(0, 0)
			}
			if !a.m.combat.IsDead(ally) || a.m.over() {
				t.Fatal("the mission did not leave Tracer downed")
			}
			before := unitDist(mercy.feet(), ally.feet())
			best := before
			for range 30 {
				step(0, 0)
			}
			for frame := range 110 {
				buttons := 0
				if frame < 5 {
					buttons = btnShift
				}
				step(buttons, 0)
				best = min(best, unitDist(mercy.feet(), ally.feet()))
			}
			if best > before-3 {
				t.Fatalf("Guardian Angel: downed ally at %v, initial distance %.2f m, closest distance %.2f m, target %X",
					ally.feet(), before, best, gaTarget(mercy))
			}
			for frame := 0; frame < 60*10 && a.m.combat.IsDead(ally); frame++ {
				forward := 0
				if across(mercy.feet(), ally.feet()) > 2 {
					forward = 127
				}
				step(0, forward)
			}
			if a.m.combat.IsDead(ally) {
				t.Fatalf("Tracer stayed downed with Mercy %.2f m away, revive %v of %v, timer %v",
					unitDist(mercy.feet(), ally.feet()), a.m.otherVar(ally.body, reviveProgress), a.m.otherVar(ally.body, reviveNeeded),
					a.m.otherVar(ally.body, downedLeftVar))
			}
		})
	}
}
