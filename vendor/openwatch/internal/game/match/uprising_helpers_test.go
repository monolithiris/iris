// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// Uprising (docs/UPRISING.md) as the bench plays it: the mode graph 0xD28, its objective director 0xD47 and their parts on King's
// Row (Archives).

// The objective director's own stage (0xD47's switch n0 on its #59): the three hacks (0xD48), the payload's deployment (0xD49),
// its charge (0xD4A), the escort (0xD4B) and the final yard (0xE05).
const (
	uprisingDirector = 0xD47
	uprisingHacks    = 0
	uprisingDeploy   = 1
	uprisingCharge   = 2
	uprisingEscort   = 3
	uprisingFinal    = 4
)

// uprisingCardBench is an Uprising match of the card, as a server plays it (the earlier restoration, Match.earlier: the line-up,
// the units made bodies on their made controllers), with players of team 0 who have spawned; world loads the map's collision and
// navigation, which a scenario whose waves must come needs: the waves' points are found on the map's walkable set (walkableAround),
// and a bench without navigation has none.
func uprisingCardBench(t *testing.T, card uint64, players int, world bool) (*bench, []*Player) {
	t.Helper()
	mode := uint64(guidname.ModeUprising)
	if host, _ := archives.HostOf(guidname.ModeUprisingAllHeroes); host.Cards[card].AllHeroes {
		mode = guidname.ModeUprisingAllHeroes
	}
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRowArchives, mode, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Uprising")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Rand = expr.NewRand(1) // the script random stream seeded, as the other mission benches have it: the same run every time
	if world {
		lib := gameModels(t)
		mode := game.ModeGUID
		lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
		lib.Wait()
		lib.NavigationNow(game.MapGUID)
		deps.Collision = lib
	}
	a.m = New(&deps, game, card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	var out []*Player
	for i := range players {
		p := a.join(uint64(i+1), string(rune('A'+i)), 0)
		a.spawn(p)
		out = append(out, p)
	}
	if world && a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	return a, out
}

// uprisingToPlay runs the match until 0xD28 plays (its stage 2), each player picking a story hero no teammate has once the
// opening movie is over.
func (a *bench) uprisingToPlay(players []*Player) {
	a.t.Helper()
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 150 {
			a.t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		if a.m.mode.Comp.Running(0x13A6) == nil {
			for _, p := range players {
				if !p.hasBody && !p.picked.IsSet() {
					if hero, ok := a.m.freeHero(p); ok {
						a.pick(p, hero.GUID)
					}
				}
			}
		}
		a.run(0.5)
	}
}

// uprisingStep is the objective director's stage; -1 before it runs.
func (a *bench) uprisingStep() int {
	if a.m.mode == nil {
		return -1
	}
	inst := a.m.mode.Comp.Running(uprisingDirector)
	if inst == nil {
		return -1
	}
	if v := inst.FindVar(expr.InstanceScope, 59, false); v != nil && v.Value() != nil {
		return expr.Int(v.Value())
	}
	return 0
}

// uprisingTarget is the entity a running graph of the mode holds in the instance variable (0xD48's #9451, its terminal); 0 for
// none.
func (a *bench) uprisingTarget(graph, variable int) uint32 {
	inst := a.m.mode.Comp.Running(graph)
	if inst == nil {
		return 0
	}
	v := inst.FindVar(expr.InstanceScope, variable, false)
	if v == nil {
		return 0
	}
	switch x := v.Value().(type) {
	case expr.Entity:
		return x.ID
	case expr.Array:
		if len(x) > 0 {
			return expr.ToEntity(x[0])
		}
	}
	return 0
}

// keepAlive tops the players' health up, so a scenario's phase is not lost to its waves.
func (a *bench) keepAlive(players []*Player) {
	for _, p := range players {
		a.combatHeal(p)
	}
}

// placeOf is where the mode's world has the entity (a map object, a point, a body).
func (a *bench) placeOf(entity uint32) [3]float64 {
	at := a.m.mode.Comp.World.Position(entity)
	return [3]float64{at.X, at.Y, at.Z}
}

// uprisingPayload is the payload: the map object that runs its graph 0xD57; nil before it is placed.
func (a *bench) uprisingPayload() *mapobjs.Runner {
	if a.m.objects == nil {
		return nil
	}
	for _, r := range a.m.objects.Runners {
		if !r.Gone && r.Comp != nil && r.Comp.Running(0xD57) != nil {
			return r
		}
	}
	return nil
}

// uprisingGoal is where the director's stage wants the players: the hack's terminal (0xD48's #9451), the deployment's place
// (0xD49's #536), the payload in the charge and the escort; false where the test has none.
func (a *bench) uprisingGoal() ([3]float64, bool) {
	switch a.uprisingStep() {
	case uprisingHacks:
		if target := a.uprisingTarget(0xD48, 9451); target != 0 {
			return a.hackArea(a.placeOf(target)), true
		}
	case uprisingDeploy:
		if target := a.uprisingTarget(0xD49, 536); target != 0 {
			return a.placeOf(target), true
		}
	case uprisingCharge, uprisingEscort:
		if r := a.uprisingPayload(); r != nil {
			at, _, _ := r.Pose()
			return at, true
		}
	case uprisingFinal:
		for _, variable := range []int{9451, 625} {
			if target := a.uprisingTarget(0xE05, variable); target != 0 {
				return a.placeOf(target), true
			}
		}
	}
	return [3]float64{}, false
}

// hackAreaTag tags the placeable that names a hack terminal's capture area (0xD48 hands 0xD56 its area by it).
const hackAreaTag = 0x0D600000000003E0

// hackArea is the middle of the capture area of the terminal at a place, at the terminal's height: the client-made placeable
// tagged 0x3E0 that stands where the terminal does names the area 0xD56 counts the players in (King's Row (Archives), placeable
// 570 for the first terminal: a box 14.9 by 13.2 m whose far side is 1.3 m past the terminal). The terminal's own place for a
// terminal with no such area.
func (a *bench) hackArea(terminal [3]float64) [3]float64 {
	for _, p := range a.m.deps.Graphs.ClientPoints(a.m.maps.MapGUID) {
		if !slices.Contains(p.Tags, hackAreaTag) || len(p.Area) == 0 || across(p.Position, terminal) > 0.01 {
			continue
		}
		return [3]float64{p.Area[0].Centre[0], terminal[1], p.Area[0].Centre[2]}
	}
	return terminal
}

// uprisingFight is how long a scenario leaves a unit before the players' fire takes it (a stand-in for their aim: the scenarios
// judge the mission's flow, the whole-mission test the fight).
const uprisingFight = 15.0

// uprisingUnits are the waves' living units: the made bodies of team 1 (0xD1C n13's CreateEntity), each noted in
// bench.unitsSeen with the time it was first seen.
func (a *bench) uprisingUnits() []*entities.Entity {
	if a.m.made == nil {
		return nil
	}
	if a.unitsSeen == nil {
		a.unitsSeen = map[uint32]float64{}
	}
	var units []*entities.Entity
	for e := range a.m.made.Each() {
		if !e.Body || e.Died() || a.m.madeTeam(e) != 1 {
			continue
		}
		if _, seen := a.unitsSeen[e.ID]; !seen {
			a.unitsSeen[e.ID] = a.now
		}
		units = append(units, e)
	}
	return units
}

// takeUnit kills the made unit as a script's damage does (a scenario's stand-in for the players' aim).
func (a *bench) takeUnit(e *entities.Entity) {
	a.m.scriptHealth(e.ID, -1e6)
}

// uprisingDrive runs the mission in half seconds until done reports true or limit seconds passed, the players and the
// payload kept alive, the players placed at the director's goal (uprisingGoal), each unit killed uprisingFight seconds after it came;
// false at the limit.
func (a *bench) uprisingDrive(players []*Player, limit float64, done func() bool) bool {
	a.t.Helper()
	for waited := 0.0; !done(); waited += 0.5 {
		if waited > limit || a.m.mode == nil {
			return false
		}
		if at, ok := a.uprisingGoal(); ok {
			for i, p := range players {
				p.mover.Relocate([3]float64{at[0] + float64(i), at[1] + 0.5, at[2] + 1.5})
			}
		}
		a.keepAlive(players)
		if payload := a.uprisingPayload(); payload != nil {
			payload.ScriptHealth(1e6) // the units shoot at it, and these players do not shoot back
		}
		for _, u := range a.uprisingUnits() {
			if a.now-a.unitsSeen[u.ID] > uprisingFight {
				a.takeUnit(u)
			}
		}
		a.run(0.5)
	}
	return true
}
