// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// stormTape is Storm Rising for the snapshots: the mission flow 0x1954's objective (#13601), and the Heavy Assault as its
// special unit: its made body's definition is a body of that hero (the spawn service makes its units by the one maker).
var stormTape = tapeMission{
	name:  "storm-rising",
	phase: func(a *bench) int { return a.stormCard() },
	special: func(kind uint64) bool {
		return kind == guidname.HeroHeavyAssault || shared != nil && shared.Graphs.Bodies()[kind].Hero == guidname.HeroHeavyAssault
	},
}

// stormSnapshotBench is Storm Rising as a server runs it by default (the earlier restoration, Match.earlier), on the story's
// Normal card, with players A and B of team 0 on Havana's collision and navigation, the script random stream seeded.
func stormSnapshotBench(t *testing.T) (*bench, []*Player) {
	t.Helper()
	if testing.Short() {
		t.Skip("plays the mission")
	}
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	deps := *testDeps(t)
	deps.Log = parentRuleLog{t}
	deps.Rand = expr.NewRand(1)
	game, ok := deps.Maps.Find(archives.StormRisingMap, archives.StormRisingMode, "Storm Rising", false, []int{4})
	if !ok {
		t.Fatal(deps.Maps.WhyNotHosted(archives.StormRisingMode, "Storm Rising", false, []int{4}))
	}
	lib := gameModels(t)
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	lib.NavigationNow(game.MapGUID)
	deps.Collision = lib
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(&deps, game, guidname.CardStormRisingStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	players := []*Player{a.join(1, "A", 0), a.join(2, "B", 0)}
	if !a.m.earlier() {
		t.Fatal("the bench does not run the earlier restoration, which a server runs by default")
	}
	return a, players
}

// stormSnapshotStart spawns the players and runs to play, skipping the opening movie and picking on the line-up as
// startStormRisingStory does, every player holding the skip.
func stormSnapshotStart(t *testing.T, a *bench, players []*Player) {
	t.Helper()
	for _, p := range players {
		a.spawn(p)
	}
	for waited := 0.0; waited < 140 && (a.m.waves == nil || !a.m.waves.begun); waited += 0.5 {
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			for range 30 { // every player holds the skip: the vote is the team's
				for _, p := range players {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
				}
				a.step()
			}
			continue
		}
		a.pickLineup()
		a.run(0.5)
	}
	if !players[0].hasBody || !a.m.playing() || a.m.waves == nil || !a.m.waves.begun {
		t.Fatalf("Storm Rising did not reach play: stage %d, body %v", a.m.stage(), players[0].hasBody)
	}
}

// TestStormRisingSnapshotsOfTheMission takes the snapshots of Storm Rising (docs/ARCHIVES-SNAPSHOTS.md) along the earlier
// branch's objective chain (openStormGarage, stormWinFromStreet: the garage's exit, the street's waves taken by the test, the
// distillery, the truck's escort, the last task's interacts), then its victory movie and result (checkStormVictoryOutro).
// Player A drives and cannot be hurt; player B is put down once at the start of play, A stands by him until he is raised, and
// from then on B is put beside A every half second and cannot be hurt either.
func TestStormRisingSnapshotsOfTheMission(t *testing.T) {
	a, players := stormSnapshotBench(t)
	tp := newTape(t, a, players[0], stormTape)
	p, q := players[0], players[1]
	stormSnapshotStart(t, a, players)
	a.m.combat.SetInvincible(p.body, nil, true)
	a.run(2)
	var unreached []string
	a.m.combat.Kill(q, nil)
	for waited := 0.0; waited < 30 && a.m.combat.IsDead(q); waited += 0.5 {
		f := q.feet()
		p.mover.Relocate([3]float64{f[0] + 1, f[1] + 0.3, f[2]})
		a.run(0.5)
	}
	if a.m.combat.IsDead(q) {
		unreached = append(unreached, "raised (B was not raised within 30 s of standing by him)")
	} else {
		a.m.combat.SetInvincible(q.body, nil, true)
	}
	follow := a.onTick
	a.onTick = func() {
		follow()
		if a.tick%31 == 0 && q.hasBody && !a.m.combat.IsDead(q) {
			f := p.feet()
			q.mover.Relocate([3]float64{f[0] + 1.5, f[1] + 0.3, f[2]})
		}
	}
	openStormGarage(t, a, p)
	const distilleryGate = 0x0D600000000006B7
	var gate *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if !r.Gone && slices.Contains(r.Tags, uint64(distilleryGate)) {
			gate = r
			break
		}
	}
	if gate == nil {
		t.Fatal("distillery entrance gate is missing")
	}
	stormWinFromStreet(t, a, p, gate)
	checkStormVictoryOutro(t, a, []*Player{p})
	for deadline := a.now + 5; a.now < deadline; {
		a.step()
	}
	tp.finish(unreached...)
}

// TestStormRisingSnapshotsOfADefeat takes the defeat's snapshots: both players are killed five seconds into play and the match
// runs on to its end board.
func TestStormRisingSnapshotsOfADefeat(t *testing.T) {
	a, players := stormSnapshotBench(t)
	tp := newTape(t, a, players[0], tapeDefeat(stormTape))
	stormSnapshotStart(t, a, players)
	snapshotDefeat(t, a, players)
	tp.finish()
}
