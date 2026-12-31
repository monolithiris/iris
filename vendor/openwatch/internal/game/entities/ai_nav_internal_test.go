// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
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

// navHost is a host with the AI's navigation (driver.AINavigation): the made controllers' engines, and the pawn standing where
// the test puts it.
type navHost struct {
	Host
	grid  *nav.Grid
	set   *Set
	stand expr.Vec3
}

func (h *navHost) Navigation() *nav.Grid { return h.grid }

func (h *navHost) AIOf(entity uint32) (*driver.AIEngine, uint32, bool) { return h.set.AIOf(entity) }

func (h *navHost) Stand(uint32) (expr.Vec3, float64, bool) { return h.stand, 0, true }

type navQuiet struct{}

func (navQuiet) Infof(string, ...any) {}
func (navQuiet) Warnf(string, ...any) {}

// Catches: a made controller's graphs (Uprising's units: 0x0C83 n17, the Nulltrooper's 0x0D8F n21 and n49, 11,259 unanswered asks of
// STUConfigVarGetAIPathDestinationPos in the census) reading the navigation facts as null: the made world answers them from the host's
// navigation and the controller's engine (driver.NavigationAnswer). Places of Uprising's map (0x06FE) by its islands: a walkable voxel of
// the main island (12,039 nodes) and one of an island of 3 nodes a metre from main ground.
func TestAMadeControllersWorldAnswersTheNavigationFacts(t *testing.T) {
	library, err := collision.NewLibrary(scripttest.FindData(t), filepath.Join(filepath.Dir(gamedatatest.Cache(t)), "collision"), "", nil, navQuiet{})
	if err != nil {
		t.Fatal(err)
	}
	grid := library.NavigationNow(guidname.MapKingsRowArchives)
	if grid == nil {
		t.Skip("no navigation for Uprising's map in the collision cache")
	}
	main, small := expr.Vec3{X: -95.125, Y: -3.8443887, Z: -80.125}, expr.Vec3{X: -162.625, Y: -2.7948282, Z: 25.125}
	names := scripttest.Names()
	ai := names.AI()
	c := &Entity{ID: 7, Pawn: 3, ai: driver.NewAIEngine(ai)}
	pawn := &Entity{ID: 3}
	set := &Set{list: []*Entity{c, pawn}, byID: map[uint32]*Entity{3: pawn, 7: c}}
	host := &navHost{grid: grid, set: set}
	set.cfg = Config{Names: names, Host: host}
	w := &entityWorld{set: set, entity: c}
	c.ai.Request(nodes.AIState{Kind: ai.Move, Entity: 7, Key: [3]int{1, 1, 1}, Fields: map[string]expr.Value{}, Event: func(int) {}}, true)
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 3203, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	comp := runtime.NewComponent(runtime.Config{Names: names, Entity: 7, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(store.Graph(3203), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	entity := func(id uint32) expr.Config {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 1}, true, expr.Entity{ID: id})
		return expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 1, "m_global": 0}
	}
	vec := func(v expr.Vec3) expr.Config {
		return expr.Config{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": v.X, "y": v.Y, "z": v.Z}}
	}
	stuck := func(from expr.Vec3) expr.Value {
		return w.Native(expr.Config{"$": driver.SmallIslandClass, "m_pathFrom": vec(from), "m_pathTo": vec(main),
			"m_maxIslandNodeSize": expr.Config{"$": "STUConfigVarInt", "m_value": 12}}, inst)
	}
	if got := stuck(small); got != true {
		t.Errorf("stuck on 3 nodes: %v, want true", got)
	}
	if got := stuck(main); got != false {
		t.Errorf("stuck on the main floor: %v, want false", got)
	}
	host.stand = expr.Vec3{X: main.X, Y: main.Y + 10, Z: main.Z}
	if got := w.Native(expr.Config{"$": driver.PathAreaClass, "m_bodyEntity": entity(3)}, inst); got != true {
		t.Errorf("a pawn 10 m over the floor unclassified: %v, want true", got)
	}
	c.ai.WayFound(small)
	if got := w.Native(expr.Config{"$": driver.PathDestinationClass, "m_botBody": entity(3)}, inst); got != small {
		t.Errorf("the pawn's path destination: %v, want %v", got, small)
	}
	if got := w.Native(expr.Config{"$": driver.PathDestinationClass, "m_botBody": entity(9)}, inst); got != nil {
		t.Errorf("an entity no made controller plays: %v, want no value", got)
	}
}
