// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// Storm Rising (docs/STORM-RISING.md) as the bench plays it: the mode graph 0x19A3, the mission record's three scripts and the
// mission flow's seven cards on Havana (Storm Rising).

// The mission's scripts (the record 0x0308000000000001's fields) and its cards' order (0x1954 n1's m_objectiveSubgraphPlug).
const (
	stormEntry    = 0x19A3
	stormCommon   = 0x197B
	stormSpecific = 0x194D
	stormFlow     = 0x1954
)

// The story cards, Normal to Legendary (data/game_queues_174.json).
const (
	stormStoryNormal    = 0x063000000000008A
	stormStoryLegendary = 0x063000000000008D
)

// stormBench is a Storm Rising match of the card, as a server plays it (the earlier restoration, Match.earlier: the line-up, the
// spawn jobs of pve_spawning.go), with players of team 0 who have spawned; world loads the map's collision.
func stormBench(t *testing.T, card uint64, players int, world bool) (*bench, []*Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapHavanaStormRising, guidname.ModeStormRising, "Storm Rising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Storm Rising")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	if world {
		lib := gameModels(t)
		mode := game.ModeGUID
		lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
		lib.Wait()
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

// stormToPlay runs the match until 0x197B plays (its stage 3): every player holds the skip while the opening movie plays (the
// vote is the team's), then each picks on the line-up a story hero no teammate has, as stormSnapshotStart does.
func (a *bench) stormToPlay(players []*Player) {
	a.t.Helper()
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 150 {
			a.t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			for range 30 {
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
}

// stormCard is the mission flow's card (0x1954 n1's #13601), -1 before the flow runs.
func (a *bench) stormCard() int {
	flow := a.m.mode.Comp.Running(stormFlow)
	if flow == nil {
		return -1
	}
	if v := flow.FindVar(expr.InstanceScope, 13601, false); v != nil && v.Value() != nil {
		return expr.Int(v.Value())
	}
	return -1
}

// stormTaskTarget is the place of the entity a running task graph targets (the go-to task 0x127A's #8439); false for none.
func (a *bench) stormTaskTarget(task int) ([3]float64, bool) {
	inst := a.m.mode.Comp.Running(task)
	if inst == nil {
		return [3]float64{}, false
	}
	v := inst.FindVar(expr.InstanceScope, 8439, false)
	if v == nil || !expr.ValidEntity(expr.ToEntity(v.Value())) {
		return [3]float64{}, false
	}
	at := a.m.mode.Comp.World.Position(expr.ToEntity(v.Value()))
	return [3]float64{at.X, at.Y, at.Z}, true
}

// stormWaitFor runs the match until done, failing the test after limit seconds.
func (a *bench) stormWaitFor(limit float64, what string, done func() bool) {
	a.t.Helper()
	for waited := 0.0; !done(); waited += 0.5 {
		if waited > limit {
			a.t.Fatalf("%s: not after %.0f s (card %d)", what, limit, a.stormCard())
		}
		a.run(0.5)
	}
}

// stormRoute is the street from the garage to the distillery (Havana (Storm Rising): the garage's door at x -95, the distillery's
// gate tagged 0x6EF at 57, -83), as places a player passes.
var stormRoute = [][3]float64{{-75, 4.1, -60}, {-55, 6, -55}, {-40, 6, -50}, {-20, 6, -70}, {-6, 6, -83}, {20, 6, -86}, {40, 6, -88}, {55, 6, -89}}

// stormPast puts the players at each place in turn and stays there seconds, the units killed as they come (a scenario's stand-in
// for the fight, which the whole-mission test plays), until done.
func (a *bench) stormPast(players []*Player, route [][3]float64, seconds float64, done func() bool) {
	a.t.Helper()
	for _, at := range route {
		for _, p := range players {
			a.stormTeleport(p, at)
		}
		for waited := 0.0; waited < seconds; waited += 1 {
			a.run(1)
			a.stormKillUnits()
			if done() {
				return
			}
		}
	}
	a.t.Fatalf("not done along the route (card %d)", a.stormCard())
}

// stormToCard plays the mission to the start of the card: the garage door, then the street.
func (a *bench) stormToCard(players []*Player, card int) {
	a.t.Helper()
	a.onTick = func() { a.keepAlive(players) }
	a.stormToPlay(players)
	var door [3]float64
	a.stormWaitFor(40, "the go-to task on the door", func() bool {
		at, ok := a.stormTaskTarget(0x127A)
		door = at
		return ok
	})
	a.stormTeleport(players[0], [3]float64{door[0] - 1.5, door[1], door[2]})
	a.run(1)
	a.stormPress(players[0], interactButton)
	a.stormWaitFor(10, "the second card", func() bool { return a.stormCard() >= 1 })
	if card >= 2 {
		a.stormPast(players, stormRoute, 12, func() bool { return a.stormCard() >= 2 })
	}
	if card >= 3 {
		a.stormPast(players, stormDistillery, 15, func() bool { return a.stormCard() >= 3 })
	}
	if card >= 4 {
		a.stormPast(players, slices.Repeat(stormDistillery, 4), 15, func() bool { return a.stormCard() >= 4 })
	}
	if card >= 5 {
		a.stormEscort(players)
	}
	if card >= 6 {
		a.stormPast(players, slices.Repeat(stormFort, 6), 9, func() bool { return a.stormCard() >= 6 })
	}
}

// stormFort are places in the sea fort's yard, round the truck's stop (128, 6, -47).
var stormFort = [][3]float64{{128, 6, -47}, {135, 6, -48}, {126, 8, -48}, {140, 6, -46}, {120, 6, -50}}

// stormTruck is the truck the players escort: the payload tagged 0x70D (placeable 325, its parametric mover).
func (a *bench) stormTruck() *mapobjs.Runner {
	a.t.Helper()
	trucks := a.m.objects.Tagged(0x0D6000000000070D)
	if len(trucks) != 1 {
		a.t.Fatalf("the trucks tagged 0x70D: %v", trucks)
	}
	return a.m.objects.Runner(trucks[0])
}

// stormEscort keeps the players beside the truck until the fifth card, the units killed as they come.
func (a *bench) stormEscort(players []*Player) {
	a.t.Helper()
	truck := a.stormTruck()
	a.stormWaitFor(200, "the truck at the sea fort", func() bool {
		at, _, _ := truck.Pose()
		for _, p := range players {
			a.stormTeleport(p, [3]float64{at[0] - 2, at[1], at[2]})
		}
		a.stormKillUnits()
		return a.stormCard() >= 5
	})
}

// stormDistillery are places in the distillery's hall (its gate tagged 0x6EF at 57, -83; the survival's points tagged 0x70A,
// 0x70B, 0x723 between x 27 and 56).
var stormDistillery = [][3]float64{{57, 6, -83}, {45, 6, -80}, {35, 8, -80}, {25, 8, -75}, {35, 8, -65}, {50, 6, -80}}

// interactButton is the command bit of logical button 30, which the interact prompt 0x1BAB listens for (driver's edge table).
const interactButton = 0x04

// stormPress presses the buttons for one tick and releases them for nine, at the bench's own frames.
func (a *bench) stormPress(p *Player, buttons int) {
	for i := range 10 {
		pressed := 0
		if i == 0 {
			pressed = buttons
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: pressed, Subframe: commands.NoSubframe}})
		a.step()
	}
}

// stormUnits is the living units the spawn service made, in the order it made them: their made bodies.
func (a *bench) stormUnits() []*entities.Entity {
	if a.m.waves == nil || a.m.made == nil {
		return nil
	}
	var out []*entities.Entity
	for _, u := range a.m.waves.spawning.units {
		if e := a.m.made.Get(u.body); e != nil && !e.Gone() && !e.Died() {
			out = append(out, e)
		}
	}
	return out
}

// stormKillUnits kills every living unit the spawn service made as a script's damage does (a scenario's stand-in for the
// players' aim), noting each in unitsSeen.
func (a *bench) stormKillUnits() {
	if a.unitsSeen == nil {
		a.unitsSeen = map[uint32]float64{}
	}
	for _, e := range a.stormUnits() {
		a.unitsSeen[e.ID] = a.now
		a.m.scriptHealth(e.ID, -1e6)
	}
}

// stormMake makes a unit of the hero as the spawn service makes one (makeSpawnUnit): the active ecology's roster entry whose
// bundle is the hero's, its made body on its made controller. Nil when the ecology has none.
func (a *bench) stormMake(hero uint64, at, goal [3]float64) *entities.Entity {
	a.t.Helper()
	eco, ok := a.m.activeEcologyRecord()
	if !ok {
		a.t.Fatal("no active ecology")
	}
	for _, raw := range data.Lst(eco.Fields["m_roster"]) {
		entry := data.Obj(raw)
		bundle, ok := a.m.deps.Graphs.Record(data.GUID(entry["m_rosterEntryBundle"]))
		if !ok || data.GUID(bundle.Fields["m_hero"]) != hero {
			continue
		}
		body, made := a.m.makeSpawnUnit(a.m.waves, 0, data.GUID(entry["m_rosterEntryID"]), at, goal, 0, false)
		if !made {
			return nil
		}
		a.m.waves.spawning.units = append(a.m.waves.spawning.units, spawnMember{body: body})
		return a.m.made.Get(body)
	}
	return nil
}

// unitFeet is where a made unit stands.
func (a *bench) unitFeet(e *entities.Entity) [3]float64 {
	at, _ := a.m.made.Place(e.ID)
	return [3]float64{at.X, at.Y, at.Z}
}

// unitTarget is the target the made controller of a unit's body engages, 0 for none.
func (a *bench) unitTarget(e *entities.Entity) uint32 {
	target, _, _, _ := a.m.made.ShooterAim(e.ID)
	return target
}

// unitControl is the made controller that plays a unit's body; nil for none.
func (a *bench) unitControl(e *entities.Entity) *entities.Entity {
	id, ok := a.m.made.ControllerOf(e.ID)
	if !ok {
		return nil
	}
	return a.m.made.Get(id)
}

// stormTeleport puts the player at the place as the admin's teleport does (Match.Teleport): a scenario's stand-in for the walk there.
func (a *bench) stormTeleport(p *Player, at [3]float64) {
	a.t.Helper()
	if err := a.m.Teleport(p, at); err != nil {
		a.t.Fatalf("teleport %s: %v", p.name, err)
	}
}
