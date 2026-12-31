// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// uprisingTape is Uprising for the snapshots: the objective director 0xD47's stage, and the OR14s of the final yard (the hero
// 0x13E, definition 0x1498) as its special unit.
var uprisingTape = tapeMission{
	name:  "uprising",
	phase: func(a *bench) int { return a.uprisingStep() },
	special: func(definition uint64) bool {
		return definition&0xFFFFFFFF == 0x1498 || definition == guidname.HeroOrisa
	},
}

// snapshotFight is how long the snapshot runs leave a unit before the test takes it, and snapshotDownAfter how long into the
// first phase a player is put down (combat.Kill) for the down and the raise.
const (
	snapshotFight     = 15.0
	snapshotDownAfter = 20.0
	snapshotLimit     = 1500.0
)

// uprisingSnapshotBench is Uprising as a server runs it (the earlier restoration, Match.earlier), on the story's Normal card,
// with four players of team 0 on King's Row's collision and navigation, the script random stream seeded and the units' way
// searches answered on the tick that asked, so that two runs are the same.
func uprisingSnapshotBench(t *testing.T) (*bench, []*Player) {
	t.Helper()
	if testing.Short() {
		t.Skip("reads the map's collision and plays the mission")
	}
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, guidname.ModeUprising, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	lib := gameModels(t)
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	lib.NavigationNow(game.MapGUID)
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Rand = expr.NewRand(1)
	deps.Collision = lib
	a.m = New(&deps, game, guidname.CardUprisingStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	var players []*Player
	for i := range 4 {
		players = append(players, a.join(uint64(i+1), string(rune('A'+i)), 0))
	}
	if !a.m.earlier() {
		t.Fatal("the bench does not run the earlier restoration, which a server runs by default")
	}
	return a, players
}

// TestUprisingSnapshotsOfTheMission takes the snapshots of Uprising from the world's loading to the end board
// (docs/ARCHIVES-SNAPSHOTS.md). The players pick on the line-up, then each tick fire at the nearest unit of the other team within
// 30 m; every half second they are put at the director's goal (bench.uprisingGoal) and their health topped up, and a unit still
// alive snapshotFight seconds after it came is taken by the test. snapshotDownAfter seconds into the first phase player B is put
// down and the others stand by him until he is raised.
func TestUprisingSnapshotsOfTheMission(t *testing.T) {
	a, players := uprisingSnapshotBench(t)
	tp := newTape(t, a, players[0], uprisingTape)
	for _, p := range players {
		a.spawn(p)
	}
	for waited := 0.0; a.m.stage() < 2; waited += 0.5 {
		if waited > 150 {
			t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		a.pickLineup()
		a.run(0.5)
	}
	snapshotDrive(t, a, players, snapshotLimit, func() bool { return a.m.played })
	tp.finish()
}

// snapshotDrive plays a mission whose units are made entities for the snapshots, until done or limit seconds.
func snapshotDrive(t *testing.T, a *bench, players []*Player, limit float64, done func() bool) {
	t.Helper()
	born := map[uint32]float64{}
	start := a.now
	downAt := -1.0
	var downed *Player
	for !done() {
		if a.now-start > limit {
			t.Fatalf("not done in %.0f s: stage %d phase %d over %v", limit, a.m.stage(), uprisingPhase(a), a.m.over())
		}
		if downAt < 0 && uprisingPhase(a) >= 0 {
			downAt = a.now + snapshotDownAfter
		}
		if downed == nil && downAt > 0 && a.now >= downAt && !a.m.over() {
			downed = players[1]
			a.m.combat.Kill(downed, nil)
		}
		down := downed != nil && a.m.combat.IsDead(downed)
		if a.tick%31 == 0 {
			goal, ok := a.uprisingGoal()
			if down {
				goal, ok = downed.feet(), true
			}
			for i, p := range players {
				if p == downed && down {
					continue
				}
				if ok {
					p.mover.Relocate([3]float64{goal[0] + float64(i), goal[1] + 0.5, goal[2] + 1.5})
				}
				if !a.m.combat.IsDead(p) {
					a.combatHeal(p)
				}
			}
			if a.m.made != nil {
				for e := range a.m.made.Each() {
					if !e.Body || e.Died() || a.m.madeTeam(e) == players[0].team {
						continue
					}
					if _, seen := born[e.ID]; !seen {
						born[e.ID] = a.now
					}
					if a.now-born[e.ID] > snapshotFight {
						a.m.scriptHealth(e.ID, -1e6)
					}
				}
			}
		}
		for _, p := range players {
			if !p.hasBody || a.m.combat.IsDead(p) {
				continue
			}
			c := commands.Command{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe, Yaw: p.mover.Yaw, Pitch: p.mover.Pitch}
			if target, ok := nearestMadeFoe(a, p, 30); ok {
				yaw, pitch := aimAt(eyeOf(p), target)
				c.Yaw, c.Pitch, c.Buttons = wrapYaw(int(yaw)), int(pitch), commands.Fire
			}
			p.TakeCommands([]commands.Command{c})
		}
		a.step()
	}
}

// nearestMadeFoe is the chest of the nearest living made body of another team within reach of the player.
func nearestMadeFoe(a *bench, p *Player, reach float64) ([3]float64, bool) {
	best, found := reach, false
	var at [3]float64
	if a.m.made == nil {
		return at, false
	}
	for e := range a.m.made.Each() {
		if !e.Body || e.Died() || a.m.madeTeam(e) == p.team {
			continue
		}
		chest := [3]float64{e.Position.X, e.Position.Y + a.m.bodyMiddle(e.ID), e.Position.Z}
		if d := distance3(p.feet(), chest); d < best {
			best, at, found = d, chest, true
		}
	}
	return at, found
}

// TestUprisingSnapshotsOfADefeat takes the defeat's snapshots: the squad is killed five seconds into play and the match runs on
// to its end board (the full squad's wipe that TestUprisingOriginalGraphLosesOnAFullSquadWipe loses by).
func TestUprisingSnapshotsOfADefeat(t *testing.T) {
	a, players := uprisingSnapshotBench(t)
	tp := newTape(t, a, players[0], tapeDefeat(uprisingTape))
	for _, p := range players {
		a.spawn(p)
	}
	for waited := 0.0; a.m.stage() < 2; waited += 0.5 {
		if waited > 150 {
			t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		a.pickLineup()
		a.run(0.5)
	}
	snapshotDefeat(t, a, players)
	tp.finish()
}
