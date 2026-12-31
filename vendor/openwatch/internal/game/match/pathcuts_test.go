// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
)

// cutBench is a mission's match on its map's collision and navigation, one player in, two seconds played.
func cutBench(t *testing.T, mapGUID, mode, card uint64, name string) *bench {
	t.Helper()
	if testing.Short() {
		t.Skip("reads the map's collision and navigation")
	}
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(mapGUID, mode, name, false, []int{4})
	if !ok {
		t.Fatalf("%s is not hostable", name)
	}
	at := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &at)
	lib.Wait()
	if lib.NavigationNow(game.MapGUID) == nil {
		t.Fatalf("%s has no navigation", name)
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, card, func(server.Player) {})
	a.spawn(a.join(1, "P1", 0))
	a.run(2)
	return a
}

// solidAt is the solid of a definition whose object stands within a metre of a place (x, z), its runner's if it has one.
func solidAt(t *testing.T, m *Match, definition uint64, x, z float64) *solid {
	t.Helper()
	var found *solid
	for i := range m.solids {
		s := &m.solids[i]
		if s.object.Definition != definition || math.Hypot(s.object.Position[0]-x, s.object.Position[2]-z) > 1 {
			continue
		}
		if found == nil || s.runner != nil {
			found = s
		}
	}
	if found == nil {
		t.Fatalf("no object of %X at %.1f, %.1f", definition, x, z)
	}
	return found
}

// doorSides are two walkable places on either side of a door, a metre and a half off its hulls across its thin side, at the
// height of a walkable voxel its hulls stand in.
func doorSides(t *testing.T, g *nav.Grid, s *solid) (a, b [3]float32) {
	t.Helper()
	low, high := s.low, s.high
	across := 0 // x
	if high[2]-low[2] < high[0]-low[0] {
		across = 2
	}
	mid := [3]float64{(low[0] + high[0]) / 2, low[1], (low[2] + high[2]) / 2}
	floorY, found := 0.0, false
	for y := low[1]; y <= high[1] && !found; y += float64(nav.VoxelY) {
		if v, ok := g.Nearest([3]float32{float32(mid[0]), float32(y), float32(mid[2])}); ok {
			p := v.Point()
			if float64(p[1]) >= low[1]-1 && float64(p[1]) <= high[1] {
				floorY, found = float64(p[1]), true
			}
		}
	}
	if !found {
		t.Fatalf("no walkable voxel under the hulls of %X", s.object.Definition)
	}
	side := func(sign float64) [3]float32 {
		p := [3]float64{mid[0], floorY, mid[2]}
		p[across] = mid[across] + sign*((high[across]-low[across])/2+1.5)
		v, ok := g.Nearest([3]float32{float32(p[0]), float32(p[1]), float32(p[2])})
		if !ok {
			t.Fatalf("no walkable voxel at %v beside %X", p, s.object.Definition)
		}
		return v.Point()
	}
	return side(-1), side(1)
}

// throughWay reports whether the way from a to b under the boxes reaches b (within a metre) by a walk of at most twice the
// straight distance plus four metres: through the doorway, not round the block.
func throughWay(g *nav.Grid, a, b [3]float32, boxes []nav.Box) bool {
	way, ok := g.TowardRuled(a, b, 0.5, nil, nil, boxes, nil, nav.Rules{Leaps: nav.StandInLeaps})
	if !ok || len(way) == 0 {
		return false
	}
	end := way[len(way)-1]
	if math.Hypot(float64(end[0]-b[0]), float64(end[2]-b[2])) > 1 {
		return false
	}
	length := 0.0
	for i := 1; i < len(way); i++ {
		length += math.Hypot(float64(way[i][0]-way[i-1][0]), float64(way[i][2]-way[i-1][2]))
	}
	return length <= 2*math.Hypot(float64(a[0]-b[0]), float64(a[2]-b[2]))+4
}

// passableDoors are the solids of a definition's objects whose cut takes walkable voxels and whose two sides the map's own walkable
// set joins through the doorway, each with its sides.
func passableDoors(t *testing.T, m *Match, definition uint64) (doors []*solid, sides [][2][3]float32) {
	t.Helper()
	g := m.navigation()
	for i := range m.solids {
		s := &m.solids[i]
		if s.object.Definition != definition || s.runner == nil || len(s.cutBoxes(m.pathMarkOf(definition), g, i)) == 0 {
			continue
		}
		from, to := doorSides(t, g, s)
		if throughWay(g, from, to, nil) {
			doors, sides = append(doors, s), append(sides, [2][3]float32{from, to})
		}
	}
	if len(doors) == 0 {
		t.Fatalf("no object of %X stands across a way of the map's walkable set", definition)
	}
	return doors, sides
}

// kick breaks a door as its graph's kick (0xF65 n30, a PhysicsExplosion of m_damageClass 10) does: its prop takes a blow of any level.
func kick(m *Match, door *solid) {
	for i := range m.solids {
		if p := &m.solids[i]; p.prop && p.object.Placeable == door.object.Placeable {
			m.damageProp(p, math.Inf(1), math.MaxInt32)
		}
	}
}

// Catches: a shut door the walkable set runs through. Retribution's arrival doors 0x23ED (graph 0xF65, STUScriptedPathdataInvalidateComponent
// and a breakable): the map's navigation holds walkable voxels where their hulls stand, so a search went straight through a shut
// door (they have no clips, so the old rule never counted them) and a unit walked into it. Shut, the way from one side to the other
// does not pass; kicked down as the graph's kick (n30) breaks it, the way goes through at once.
func TestRetributionsShutDoorKeepsTheWayOutUntilItIsKickedDown(t *testing.T) {
	a := cutBench(t, guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal, "Retribution")
	m, g := a.m, a.m.navigation()
	doors, sides := passableDoors(t, m, 0x04000000000023ED)
	for i, door := range doors {
		if throughWay(g, sides[i][0], sides[i][1], m.pathCuts()) {
			t.Errorf("door %d shut: a way from %v to %v goes through it", door.object.Placeable, sides[i][0], sides[i][1])
		}
		kick(m, door)
		if !door.broken {
			t.Fatalf("door %d did not break", door.object.Placeable)
		}
		if !throughWay(g, sides[i][0], sides[i][1], m.pathCuts()) {
			t.Errorf("door %d kicked: no way from %v to %v through its doorway", door.object.Placeable, sides[i][0], sides[i][1])
		}
	}
}

// Catches: the gate's cut not following its graph. Uprising's gate 0x17B6 (graph 0xD58, STUScriptedPathdataInvalidateComponent):
// its entry pushes the shut pose (alias 0x0C80...15) on its collision, its message 0x715 the open one (...11) before the clip
// plays. Shut, the way under it is cut; told 0x715, the cut takes the open pose at once and the way passes.
func TestUprisingsGateCutsTheWayByThePoseItsGraphPushes(t *testing.T) {
	a := cutBench(t, guidname.MapKingsRowArchives, guidname.ModeUprising, guidname.CardUprisingStoryNormal, "Uprising")
	m, g := a.m, a.m.navigation()
	at := objectOf(t, m, 0x04000000000017B6)
	gate := solidAt(t, m, 0x04000000000017B6, at[0], at[2])
	if alias, _, on := gate.runner.CollisionClip(); !on || alias != guidname.AnimDoorShutClip {
		t.Fatalf("the gate's collision holds %X (%v), want its shut pose", alias, on)
	}
	from, to := doorSides(t, g, gate)
	if !throughWay(g, from, to, nil) {
		t.Fatalf("the map's own walkable set does not join %v and %v under the gate", from, to)
	}
	// the gate's own cut: before the players' control every door also counts at its rest box (pathCuts)
	own := func() []nav.Box { return gate.cutBoxes(m.pathMarkOf(gate.object.Definition), g, 0) }
	if throughWay(g, from, to, own()) {
		t.Errorf("the shut gate: a way from %v to %v goes under it", from, to)
	}
	gate.runner.Deliver(0x0240000000000715, nil, 0)
	a.run(0.1)
	if alias, _, on := gate.runner.CollisionClip(); !on || alias == guidname.AnimDoorShutClip {
		t.Fatalf("told 0x715, the gate's collision holds %X (%v)", alias, on)
	}
	if !throughWay(g, from, to, own()) {
		t.Errorf("the gate told to open: no way from %v to %v under it", from, to)
	}
}

// Catches: a walker told to ignore static obstacles (the Detonator's run, 0xD8D n14) sent round the payload it is to blow up at: its way ended
// at the payload's cut, short of the 3 m its blast asks for, and it stood there for good. A shut door stays in its way.
func TestAWalkerPastStaticObstaclesIsStoppedByDoorsAlone(t *testing.T) {
	m := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1}).a.m
	const payload, door = 0xA1, 0xA2
	m.pathMarks = map[uint64]pathMark{payload: pathMarked, door: pathMarked}
	box := func(x float32) nav.Box { return nav.Box{Low: [3]float32{x, 0, 0}, High: [3]float32{x + 1, 1, 1}} }
	stands := func(definition uint64, placeable int, x float32) solid {
		return solid{object: mapobjs.Object{Definition: definition, Placeable: placeable}, cut: pathCut{built: true, boxes: []nav.Box{box(x)}}}
	}
	m.solids = []solid{stands(payload, 1, 10), stands(door, 2, 20)}
	m.doorSolids = map[uint32]int{m.solids[1].object.Entity(): 1}
	engine := driver.NewAIEngine(testDeps(t).Names.AI())
	d := &botDrive{pastObstacles: engine.IgnoresStaticObstacles}
	if got := d.cuts(m); !slices.Equal(got, []nav.Box{box(10), box(20)}) {
		t.Fatalf("a walker's way is cut by %v, want both", got)
	}
	engine.Request(nodes.AIState{Class: "STUStatescriptStateAIIgnoreStaticObstacles", Key: [3]int{1}}, true)
	if got := d.cuts(m); !slices.Equal(got, []nav.Box{box(20)}) {
		t.Fatalf("a walker past static obstacles is cut by %v, want the door alone", got)
	}
}

// objectOf is where the one object of a definition stands.
func objectOf(t *testing.T, m *Match, definition uint64) [3]float64 {
	t.Helper()
	for i := range m.solids {
		if m.solids[i].object.Definition == definition {
			return m.solids[i].object.Position
		}
	}
	t.Fatalf("no object of %X", definition)
	return [3]float64{}
}

// Catches: the island facts not seeing a shut door. With a Retribution door 0x23ED shut, the walkable voxels its hulls stand in
// are on no island (the facts ask madeHost's cuts); kicked down, they are on the island of the floor beside it again.
func TestRetributionsShutDoorTakesItsVoxelsOffTheIslands(t *testing.T) {
	a := cutBench(t, guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal, "Retribution")
	m, g := a.m, a.m.navigation()
	doors, sides := passableDoors(t, m, 0x04000000000023ED)
	door := doors[0]
	var in nav.Voxel
	found := false
	for _, b := range door.cut.boxes {
		low, high := nav.VoxelOf(b.Low), nav.VoxelOf(b.High)
		for x := low.X; x <= high.X && !found; x++ {
			for y := low.Y; y <= high.Y && !found; y++ {
				for z := low.Z; z <= high.Z && !found; z++ {
					if v := (nav.Voxel{X: x, Y: y, Z: z}); g.Walkable(v) {
						in, found = v, true
					}
				}
			}
		}
	}
	if !found {
		t.Fatal("no walkable voxel in the door's cut")
	}
	if island, on := g.IslandsAround(madeHost{m}.Cuts()).VoxelIsland(in); on {
		t.Errorf("shut: the doorway's voxel %v is on %+v", in, island)
	}
	kick(m, door)
	islands := g.IslandsAround(madeHost{m}.Cuts())
	there, _ := islands.IslandOf(sides[0][0])
	if island, on := islands.VoxelIsland(in); !on || island.ID != there.ID {
		t.Errorf("kicked down: the doorway's voxel %v is on %+v (%v), the floor beside it on %+v", in, island, on, there)
	}
}

// Catches: a stage's first bot question cutting its new door list on the tick (Oasis: 16 ms, the doors shut 4 s before a bot asks).
// Asserts: precutPaths starts the cut of the list of path cuts when a Retribution door 0x23ED is kicked down, and the same list
// again starts none; a list given to the precut is not kept before it and is kept after, cut off the tick (the grid is shared
// with other tests, so that list is one no other test makes).
func TestAChangedListOfPathCutsIsCutBeforeABotAsks(t *testing.T) {
	a := cutBench(t, guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal, "Retribution")
	m, g := a.m, a.m.navigation()
	doors, _ := passableDoors(t, m, 0x04000000000023ED)
	m.precutPaths()
	waitPrecut(t, m)
	kick(m, doors[0])
	list := m.pathCuts()
	m.precutPaths()
	if m.precut.key != nav.BoxesKey(list) {
		t.Fatal("precutPaths did not take the list with the door kicked down")
	}
	waitPrecut(t, m)
	if !g.CutKept(list) {
		t.Error("precutPaths did not cut the changed list")
	}
	m.precutPaths()
	if m.precut.running.Load() || m.precut.want.Load() != nil {
		t.Error("the same list again started a cut")
	}
	low, high := doors[0].cut.boxes[0].Low, doors[0].cut.boxes[0].High
	own := append(slices.Clone(list), nav.Box{Low: low, High: [3]float32{high[0] + 0.3125, high[1], high[2] + 0.4375}})
	if g.CutKept(own) {
		t.Fatal("this test's own list is kept before the precut cut it")
	}
	m.precut.start(m.deps.Log, g, own)
	waitPrecut(t, m)
	if !g.CutKept(own) {
		t.Error("the precut did not cut the list it was given")
	}
}

// Catches: a panic in a cut off the tick, where nothing recovers it, ending the server, or ending the cuts for the rest of the match.
func TestACutThatPanicsEndsOnlyItself(t *testing.T) {
	a := cutBench(t, guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal, "Retribution")
	m, g := a.m, a.m.navigation()
	list := append(slices.Clone(m.pathCuts()), nav.Box{High: [3]float32{0.5625, 0.5, 0.6875}}) // a list no other test makes
	m.precut.start(m.deps.Log, nil, list)                                                      // no grid: the cut panics
	waitPrecut(t, m)
	m.precut.start(m.deps.Log, g, list)
	waitPrecut(t, m)
	if !g.CutKept(list) {
		t.Error("no list is cut after one that panicked")
	}
}

// waitPrecut waits for the match's precut to have cut every list it was given.
func waitPrecut(t *testing.T, m *Match) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); m.precut.running.Load() || m.precut.want.Load() != nil; {
		if time.Now().After(end) {
			t.Fatal("the precut did not end in 30 s")
		}
		time.Sleep(time.Millisecond)
	}
}

// Catches: reading Storm Rising's arrival doors as Retribution's. Its doors 0x301A (graph 0xF65, marked as Retribution's are) hold
// no walkable voxel within their hulls: the map's navigation stops at the street, so no way ever led through them shut or kicked
// (the units leave by their arrival clip, not by a way), and their cut takes only the strip of street within doorClear of them.
func TestStormRisingsArrivalDoorsHoldNoWalkableVoxel(t *testing.T) {
	a := cutBench(t, archives.StormRisingMap, archives.StormRisingMode, guidname.CardStormRisingStoryNormal, "Storm Rising")
	m, g := a.m, a.m.navigation()
	doors := 0
	for i := range m.solids {
		s := &m.solids[i]
		if s.object.Definition != 0x040000000000301A || s.runner == nil {
			continue
		}
		doors++
		for _, h := range moverHulls(s.obstacles) {
			low, high := nav.VoxelOf(h.FatLow), nav.VoxelOf(h.FatHigh)
			for x := low.X; x <= high.X; x++ {
				for y := low.Y - 3; y <= high.Y; y++ {
					for z := low.Z; z <= high.Z; z++ {
						if g.Walkable(nav.Voxel{X: x, Y: y, Z: z}) {
							t.Errorf("door %d at %v: walkable voxel %d %d %d under its hull", s.object.Placeable, s.object.Position, x, y, z)
						}
					}
				}
			}
		}
	}
	if doors == 0 {
		t.Fatal("no arrival door 0x301A on the map")
	}
}

// Catches: a walk held at a shut door that never searches again when it opens. A walk from one side of a Retribution arrival door
// 0x23ED to the other, with the players in control, gets a way that stops short of the far side while the door stands; when it is
// kicked down the cut changes, the walk's next look (driveDoorLook) finds its door key changed and searches again, and the new way
// reaches the far side: the unit that waited behind the door comes out.
func TestAWalkHeldAtAShutDoorIsSearchedAgainWhenItOpens(t *testing.T) {
	a := cutBench(t, guidname.MapRialtoArchives, guidname.ModeRetribution, guidname.CardRetributionStoryNormal, "Retribution")
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	m := a.m
	m.modePlay.playing = true // the players have control: no door counts at its rest box by the before-control rule
	doors, sides := passableDoors(t, m, 0x04000000000023ED)
	tried := 0
	for i, door := range doors {
		from := [3]float64{float64(sides[i][0][0]), float64(sides[i][0][1]), float64(sides[i][0][2])}
		to := [3]float64{float64(sides[i][1][0]), float64(sides[i][1][1]), float64(sides[i][1][2])}
		reaches := func(d *botDrive) bool { return len(d.way) > 0 && flat(d.way[len(d.way)-1], to) <= 1 }
		d := &botDrive{keepWay: true}
		tick := m.tick
		d.toward(m, from, to, tick)
		d.toward(m, from, to, tick+1)
		if d.searching || reaches(d) {
			continue // the walk's own search (its floor's rules) finds no way through this doorway, or one round it
		}
		tried++
		d.atDoor = true // as drive has it at the way's end
		kick(m, door)
		tick += driveDoorLook + 1
		d.toward(m, from, to, tick)
		d.toward(m, from, to, tick+1)
		if !reaches(d) {
			t.Errorf("door %d kicked: the walk's way %v does not reach %v", door.object.Placeable, d.way, to)
		}
	}
	if tried == 0 {
		t.Fatal("no door held a walk")
	}
	t.Logf("%d of %d doors held a walk until kicked", tried, len(doors))
}
