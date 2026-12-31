// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Places of Retribution's map (0x079F) on its navigation, found by its islands (nav.Grid.IslandOf): a walkable voxel of the
// main island (18,717 nodes), one of an island of 3 nodes a metre from main ground, one of an island of 12 nodes 11.5 m up.
var (
	rialtoMain   = expr.Vec3{X: -39.875, Y: -0.3458535, Z: -85.375}
	rialtoSmall  = expr.Vec3{X: -96.125, Y: 0.004, Z: -75.875}
	rialtoTwelve = expr.Vec3{X: -8.125, Y: 11.549166, Z: -48.125}
)

// navGrid is a map's navigation from the checkout's collision cache, built from the player's install when it is missing or of
// another nav.Version (as the nav package's tests take it).
func navGrid(t *testing.T, guid uint64) *nav.Grid {
	t.Helper()
	path := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(scripttest.FindData(t), filepath.Join(gamedatatest.RepoRoot(t), "local", "collision"), path, nil, agreeQuiet{})
	if err != nil {
		t.Fatal(err)
	}
	g := library.NavigationNow(guid)
	if g == nil {
		t.Skipf("no navigation for map %X in the collision cache", guid)
	}
	return g
}

// fakeNav is a match's AI navigation: one controller, its engine and its pawn, standing where the test puts it.
type fakeNav struct {
	grid             *nav.Grid
	controller, pawn uint32
	engine           *driver.AIEngine
	stand            expr.Vec3
	yaw              float64
}

func (n *fakeNav) Navigation() *nav.Grid { return n.grid }

func (n *fakeNav) AIOf(entity uint32) (*driver.AIEngine, uint32, bool) {
	if entity == n.controller || entity == n.pawn {
		return n.engine, n.pawn, true
	}
	return nil, 0, false
}

func (n *fakeNav) Stand(entity uint32) (expr.Vec3, float64, bool) {
	if entity == n.pawn || entity == n.controller {
		return n.stand, n.yaw, true
	}
	return expr.Vec3{}, 0, false
}

const navController, navPawn, navOther uint32 = 0x80000600, 0x80000601, 0x80000700

// navWorld is a controller's world with the AI's navigation, and an instance of an empty graph to ask it in.
func navWorld(t *testing.T, n *fakeNav) (*driver.BodyWorld, *runtime.Instance) {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 3203, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	w := driver.NewBodyWorld(0, 0, navController, nil)
	w.AI = driver.AIHooks{Request: n.engine.Request, Engine: n.engine, Controller: navController, Navigation: n}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: navController, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(3203), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return w, inst
}

func newFakeNav(t *testing.T, guid uint64) *fakeNav {
	t.Helper()
	return &fakeNav{grid: navGrid(t, guid), controller: navController, pawn: navPawn, engine: driver.NewAIEngine(scripttest.Names().AI())}
}

// entityConst is a config var that names an entity: the instance's variable 1, written with it.
func entityConst(inst *runtime.Instance, id uint32) expr.Config {
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 1}, true, expr.Entity{ID: id})
	return expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 1, "m_global": 0}
}

func vecConst(v expr.Vec3) expr.Config {
	return expr.Config{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": v.X, "y": v.Y, "z": v.Z}}
}

// Catches: STUConfigVarAICantBeClassifiedToPathArea {m_bodyEntity} null in a controller's world (0x0C83 n17, the AI's unstick behaviour: the
// first of the two facts that make its count #9211 grow), or not read from the map's navigation (driver.PathAreaClass: the body stands
// in no walkable voxel by the client's locate).
func TestAControllersWorldTellsAPawnOffTheWalkableSet(t *testing.T) {
	n := newFakeNav(t, guidname.MapRialtoArchives)
	w, inst := navWorld(t, n)
	ask := func(body uint32) expr.Value {
		return w.Native(expr.Config{"$": driver.PathAreaClass, "m_bodyEntity": entityConst(inst, body)}, inst)
	}
	n.stand = rialtoMain
	if got := ask(navPawn); got != false {
		t.Errorf("a pawn on the main floor: %v, want false", got)
	}
	n.stand = expr.Vec3{X: rialtoMain.X, Y: rialtoMain.Y + 10, Z: rialtoMain.Z}
	if got := ask(navPawn); got != true {
		t.Errorf("a pawn 10 m over the floor: %v, want true", got)
	}
	if got := ask(navOther); got != nil {
		t.Errorf("an entity the match does not place: %v, want no value", got)
	}
}

// Catches: STUConfigVarAITestNoPathStuckOnSmallIsland {m_pathFrom, m_pathTo, m_maxIslandNodeSize} null in a controller's world (0x0C83 n17
// with 12: the second fact of the unstick's count), or not read from the map's islands (driver.SmallIslandClass): true only from an
// island of at most m_maxIslandNodeSize nodes to a place off it.
func TestAControllersWorldTellsAPawnStuckOnASmallIsland(t *testing.T) {
	n := newFakeNav(t, guidname.MapRialtoArchives)
	w, inst := navWorld(t, n)
	ask := func(from expr.Vec3, to *expr.Vec3, most int) expr.Value {
		cfg := expr.Config{"$": driver.SmallIslandClass, "m_pathFrom": vecConst(from), "m_maxIslandNodeSize": expr.Config{"$": "STUConfigVarInt", "m_value": most}}
		if to != nil {
			cfg["m_pathTo"] = vecConst(*to)
		}
		return w.Native(cfg, inst)
	}
	for _, tc := range []struct {
		name string
		from expr.Vec3
		to   *expr.Vec3
		most int
		want expr.Value
	}{
		{"from 3 nodes to the main floor", rialtoSmall, &rialtoMain, 12, true},
		{"from 3 nodes to nowhere", rialtoSmall, nil, 12, true},
		{"from 3 nodes to itself", rialtoSmall, &rialtoSmall, 12, false},
		{"from 12 nodes, at most 12", rialtoTwelve, &rialtoMain, 12, true},
		{"from 12 nodes, at most 11", rialtoTwelve, &rialtoMain, 11, false},
		{"from the main floor", rialtoMain, &rialtoSmall, 12, false},
		{"from the air", expr.Vec3{X: rialtoMain.X, Y: rialtoMain.Y + 10, Z: rialtoMain.Z}, &rialtoMain, 12, false},
	} {
		if got := ask(tc.from, tc.to, tc.most); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Catches: STUConfigVarAIFindDirectionToMainPathIsland {m_controllerEntity, m_distanceIncrement, m_maxDistance} null in a controller's world
// (0x0C83 n6, the unstick's Switch: with no value no case begins and no move key is pressed), or a way that does not lead to ground
// of the main island (driver.MainIslandWayClass).
func TestAControllersWorldFindsTheWayToTheMainIsland(t *testing.T) {
	n := newFakeNav(t, guidname.MapRialtoArchives)
	w, inst := navWorld(t, n)
	ask := func() int {
		cfg := expr.Config{"$": driver.MainIslandWayClass, "m_controllerEntity": entityConst(inst, navController),
			"m_distanceIncrement": expr.Config{"$": "STUConfigVarInt", "m_value": 1}, "m_maxDistance": expr.Config{"$": "STUConfigVarInt", "m_value": 4}}
		v := w.Native(cfg, inst)
		if v == nil {
			t.Fatal("no value")
		}
		return expr.Int(v)
	}
	ways := [9][2]float64{{}, {1, 0}, {1, -1}, {1, 1}, {0, -1}, {0, 1}, {-1, -1}, {-1, 1}, {-1, 0}}
	for _, yaw := range []float64{0, math.Pi / 2, 2.5} {
		n.stand, n.yaw = rialtoSmall, yaw
		way := ask()
		if way < 1 || way > 8 {
			t.Fatalf("yaw %.2f: way %d from 3 nodes a metre from the main floor, want one of 1..8", yaw, way)
		}
		sin, cos := math.Sincos(yaw)
		f, r := ways[way][0], ways[way][1]
		if l := math.Hypot(f, r); l > 0 {
			f, r = f/l, r/l
		}
		x, z := rialtoSmall.X+f*sin-r*cos, rialtoSmall.Z+f*cos+r*sin
		if island, ok := n.grid.ColumnIsland([3]float32{float32(x), float32(rialtoSmall.Y), float32(z)}); !ok || !island.Main {
			t.Errorf("yaw %.2f: way %d leads to (%.2f, %.2f), off the main island", yaw, way, x, z)
		}
	}
	n.stand, n.yaw = rialtoTwelve, 0
	if way := ask(); way != 0 {
		t.Errorf("from 12 nodes 11.5 m up: way %d, want 0 (no main ground within 4 m)", way)
	}
}

// Catches: STUConfigVarGetAIDestination, STUConfigVarAIHasSquadDestination, STUConfigVarGetAISquadDestination and STUConfigVarGetAIPathDestinationPos
// null in a controller's world (0x0C83 n17's destination; the Trooper's 0x102F n53, n177, the Nulltrooper's 0x0D8F n21, n49: 13,814 unanswered
// asks in the census), or not the engine's: the place the host walks the move to, no squad, the end of the way found for the move.
func TestAControllersWorldTellsItsDestinations(t *testing.T) {
	n := newFakeNav(t, guidname.MapRialtoArchives)
	w, inst := navWorld(t, n)
	names := scripttest.Names().AI()
	move := nodes.AIState{Kind: names.Move, Key: [3]int{1, 2, 1}, Fields: map[string]expr.Value{}, Event: func(int) {}}
	ask := func(class, field string, of uint32) expr.Value {
		return w.Native(expr.Config{"$": class, field: entityConst(inst, of)}, inst)
	}
	if got := ask(driver.DestinationClass, "m_entity", navController); got != nil {
		t.Errorf("destination with no move on: %v, want no value", got)
	}
	n.engine.Request(move, true)
	n.engine.Heading(rialtoMain, true)
	n.engine.WayFound(rialtoSmall)
	if got := ask(driver.DestinationClass, "m_entity", navController); got != rialtoMain {
		t.Errorf("destination: %v, want %v", got, rialtoMain)
	}
	if got := ask(driver.PathDestinationClass, "m_botBody", navPawn); got != rialtoSmall {
		t.Errorf("the pawn's path destination: %v, want %v", got, rialtoSmall)
	}
	if got := ask(driver.HasSquadDestClass, "m_entity", navController); got != false {
		t.Errorf("has a squad destination: %v, want false", got)
	}
	if got := ask(driver.SquadDestinationClass, "m_entity", navController); got != nil {
		t.Errorf("squad destination: %v, want no value", got)
	}
	n.engine.FollowFailed()
	if got := ask(driver.PathDestinationClass, "m_botBody", navPawn); got != nil {
		t.Errorf("the path destination after the walk gave up: %v, want no value", got)
	}
	n.engine.WayFound(rialtoSmall)
	move.Repaths = 1
	n.engine.Request(move, true)
	if got := ask(driver.PathDestinationClass, "m_botBody", navPawn); got != nil {
		t.Errorf("the path destination of the move's earlier repath: %v, want no value", got)
	}
	if got := ask(driver.DestinationClass, "m_entity", navOther); got != nil {
		t.Errorf("another entity's destination: %v, want no value", got)
	}
}

// Catches: STUConfigVarGetTacticalVolumeID {m_position} and STUConfigVarGetTacticalVolumeCentroid {m_volumeID} null in a controller's world
// (0x0C0E n10, 0x0D43 n10 / n22; the flow graphs' m_toVolumeID), or not the map's tactical volumes: the main floor of Retribution's
// map is in volume 37 by the client's lookup (nav.Grid.TacticalVolumeAt), whose centroid the data holds (-36.625, 1.7532675, -95.625);
// an id the map has no volume of has no centroid.
func TestAControllersWorldTellsATacticalVolume(t *testing.T) {
	n := newFakeNav(t, guidname.MapRialtoArchives)
	w, inst := navWorld(t, n)
	if id := w.Native(expr.Config{"$": driver.TacticalVolumeIDClass, "m_position": vecConst(rialtoMain)}, inst); id != 37 {
		t.Errorf("the main floor's volume: %v, want 37", id)
	}
	centroid := w.Native(expr.Config{"$": driver.TacticalCentroidClass, "m_volumeID": expr.Config{"$": "STUConfigVarInt", "m_value": 37}}, inst)
	if want := (expr.Vec3{X: -36.625, Y: float64(float32(1.7532675)), Z: -95.625}); centroid != want {
		t.Errorf("volume 37's centroid: %v, want %v", centroid, want)
	}
	if got := w.Native(expr.Config{"$": driver.TacticalCentroidClass, "m_volumeID": expr.Config{"$": "STUConfigVarInt", "m_value": 228}}, inst); got != nil {
		t.Errorf("volume 228 of 228: centroid %v, want no value", got)
	}
}
