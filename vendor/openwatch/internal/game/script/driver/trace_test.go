// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// categoryCollision is a map with a wall at z = 1 that keeps the category each ray and sweep asks for.
type categoryCollision struct{ asked []int }

func (c *categoryCollision) RayHit(origin, direction [3]float64, length float64, category int, _ func([3]float64) bool) (driver.Hit, bool) {
	c.asked = append(c.asked, category)
	if direction[2] <= 0 || (1-origin[2])/direction[2] > length {
		return driver.Hit{}, false
	}
	return driver.Hit{Distance: (1 - origin[2]) / direction[2], A: [3]float64{0, 0, 1}, B: [3]float64{1, 0, 1}, C: [3]float64{0, 1, 1}}, true
}

func (c *categoryCollision) Sweep(_, _ [3]float64, _ [][3]float64, _ float64, category int, _ bool) (driver.SweepHit, bool) {
	c.asked = append(c.asked, category)
	return driver.SweepHit{}, false
}

// A body's casts meet the map in their filter asset's category (the client's cast folds the asset's m_category into
// its query's category word) on the hulls its layers name (rayfilter.Table.SweepCategory): a filter with the category 0x1F9F
// and no layers asks for both hulls (0x58), one that leaves m_category out and a cast with none ask for the collision's own
// (0), and a sweep's own category goes before its filter's. Doomfist's slam ray (0xB27 n17, 0x...2C: 0x1FDF, layers 0x14)
// asks for the detailed hull alone: the owner's client stood on a team proxy face of King's Row's ledge at -96.62,6.725,-4.487
// and its ray met nothing there, where it met the detailed face under a proxy face
// 0.12 m above it elsewhere on the ledge.
func TestABodysCastsMeetTheMapInTheirFiltersCategory(t *testing.T) {
	t.Parallel()
	filters, err := rayfilter.Parse([]byte(`{
		"0x0690000000000107": {"entities": 1, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,0,0,1,1,1,1,1,1,1]},
		"0x069000000000002C": {"entities": 1, "layers": 20, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,1,0,1,1,1,1,1,1,1]},
		"0x0690000000000018": {"entities": 1, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": null}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := &categoryCollision{}
	w := driver.NewBodyWorld(0, 0, 1, nil)
	w.Collision, w.Filters = c, filters
	ahead := expr.Vec3{Z: 1}
	if _, _, hit := w.Cast(expr.Vec3{}, ahead, 5, guidname.FilterWallProbe); !hit {
		t.Fatal("the cast missed the wall")
	}
	w.Cast(expr.Vec3{}, ahead, 5, 0)
	w.CastRay(nodes.RayQuery{End: expr.Vec3{Z: 5}, Asset: guidname.FilterGrapple})
	w.CastRay(nodes.RayQuery{End: expr.Vec3{Z: 5}, Asset: guidname.FilterWallProbe})
	point := []expr.Vec3{{}}
	w.Sweep(nodes.SweepQuery{End: expr.Vec3{Z: 5}, Points: point, Asset: guidname.FilterWallProbe})
	w.Sweep(nodes.SweepQuery{End: expr.Vec3{Z: 5}, Points: point, Asset: guidname.FilterWallProbe, Category: 0xFFFF})
	w.CastRay(nodes.RayQuery{End: expr.Vec3{Z: 5}, Asset: guidname.FilterTrackingSight})
	want := []int{0x58, 0, 0, 0x58, 0x58, 0xFFFF, 0x40}
	if len(c.asked) != len(want) {
		t.Fatalf("the casts asked %x, want %x", c.asked, want)
	}
	for i := range want {
		if c.asked[i] != want[i] {
			t.Fatalf("the casts asked %x, want %x", c.asked, want)
		}
	}
}

// stagedCollision is the wall at z = 1 whose entity stage (which stands for the map and the entities together) meets a body
// 2 m ahead, facing back along the ray.
type stagedCollision struct {
	categoryCollision
	corpses []bool // each cast's corpses
}

func (c *stagedCollision) RayHitEntities(_, _ [3]float64, length, _ float64, _ int, asset uint64, caster uint32, _ []uint32, corpses bool) (driver.Hit, bool) {
	c.corpses = append(c.corpses, corpses)
	if asset == 0 || caster != 7 || length < 2 {
		return driver.Hit{}, false
	}
	return driver.Hit{Distance: 2, Object: 42, Surface: [3]float64{0, 0, -3}}, true
}

// A cast that names a filter asset runs the collision's entity stage and meets the body it gives, at the body's own normal;
// one that names none meets the map alone.
func TestACastWithAFilterMeetsTheBodiesItsEntityStageGives(t *testing.T) {
	t.Parallel()
	c := &stagedCollision{}
	w := driver.NewBodyWorld(0, 0, 1, nil)
	w.Collision = c
	got := w.CastRay(nodes.RayQuery{Caster: 7, End: expr.Vec3{Z: 5}, Asset: guidname.FilterHitscan})
	if !got.Hit || got.Entity != 42 || got.Point != (expr.Vec3{Z: 2}) || got.Normal != (expr.Vec3{Z: -1}) {
		t.Fatalf("the cast met %+v, want the body 42 at 2 m facing back", got)
	}
	if got := w.CastRay(nodes.RayQuery{Caster: 7, End: expr.Vec3{Z: 5}}); !got.Hit || got.Entity != 0 || got.Point != (expr.Vec3{Z: 1}) {
		t.Fatalf("a cast with no filter met %+v, want the wall", got)
	}
}

// Catches: a cast's entity stage that skips the dead bodies whatever the node's filter (F-2410 took it for every cast), or one
// whose node filter asks for the dead (Resurrect's all-of 16) and still skips them.
func TestACastMeetsCorpsesUnlessItsNodeFilterLeavesThemOut(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		filter  data.Object
		corpses bool
	}{
		{"no node filter", nil, true},
		{"a filter of no masks (Sigma's barrier, 0x1A2A n24)", data.Object{"$": "STUConfigVarFilter"}, false},
		{"a filter that requires the dead bit", data.Object{"$": "STUConfigVarFilter", "m_requiresBitmask": json.Number("16")}, true},
	} {
		stage := &stagedCollision{}
		w := driver.NewBodyWorld(0, 0, 1, nil)
		w.Collision = stage
		w.CastRay(nodes.RayQuery{Caster: 7, End: expr.Vec3{Z: 5}, Asset: guidname.FilterHitscan, Filter: c.filter})
		if len(stage.corpses) != 1 || stage.corpses[0] != c.corpses {
			t.Errorf("%s: the entity stage was asked corpses %v, want [%v]", c.name, stage.corpses, c.corpses)
		}
	}
}

// presentCollision is stagedCollision with a present stage, which meets the body 1 m nearer: where it stands now.
type presentCollision struct{ stagedCollision }

func (c *presentCollision) RayHitEntitiesNow(_, _ [3]float64, length, _ float64, _ int, asset uint64, caster uint32, _ []uint32, _ bool) (driver.Hit, bool) {
	if asset == 0 || caster != 7 || length < 1 {
		return driver.Hit{}, false
	}
	return driver.Hit{Distance: 1, Object: 43, Surface: [3]float64{0, 0, -3}}, true
}

// A TrackRay whose rewind flag is 0 (nodes.RayQuery.Present) meets the bodies of the present stage; any other cast meets those of
// the entity stage, its player's view in a match (CODE: the query slot 59 takes the view query only when slot 58
// says the flag is set).
func TestACastOnThePresentMeetsTheBodiesWhereTheyStandNow(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 1, nil)
	w.Collision = &presentCollision{}
	if got := w.CastRay(nodes.RayQuery{Caster: 7, End: expr.Vec3{Z: 5}, Asset: guidname.FilterHitscan, Present: true}); got.Entity != 43 {
		t.Fatalf("a cast on the present met %+v, want the body 43 where it stands now", got)
	}
	if got := w.CastRay(nodes.RayQuery{Caster: 7, End: expr.Vec3{Z: 5}, Asset: guidname.FilterHitscan}); got.Entity != 42 {
		t.Fatalf("a cast on the view met %+v, want the body 42 of the entity stage", got)
	}
}

// The grapple's attach test refuses a map object that carries a tag its filter's none-list names, by the object's own tags
// where the filter facts do not know the object (BodyWorld.ObjectTags; after commit 395eeed9: the
// kill volumes' tag 0x0D60000000000356), and lets through one that carries none of them or whose tags nobody knows.
func TestTheAttachTestReadsAMapObjectsTags(t *testing.T) {
	t.Parallel()
	const killTag = guidname.TagKillVolume
	script := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start)
	script.World.ObjectTags = func(entity uint32) (map[uint64]bool, bool) {
		switch entity {
		case 0x80000020:
			return map[uint64]bool{killTag: true}, true
		case 0x80000010:
			return map[uint64]bool{guidname.TagHero: true}, true
		}
		return nil, false
	}
	filter := data.Object{"$": "STUConfigVarFilter", stuname.M_acceptBitmask: 1073741823.0,
		stuname.M_rejectTargetTags: data.Object{"$": stuname.STUConfigVarTargetTag, stuname.M_targetTag: "0x0D60000000000356"}}
	inst := script.Comp.Instances()[0]
	for entity, want := range map[uint32]bool{0x80000020: false, 0x80000010: true, 0x80000030: true} {
		if got := script.World.PassesAttachFilter(inst, filter, entity); got != want {
			t.Errorf("entity %#x passes %v, want %v", entity, got, want)
		}
	}
}

// openCollision is a map that no ray meets.
type openCollision struct{}

func (openCollision) RayHit([3]float64, [3]float64, float64, int, func([3]float64) bool) (driver.Hit, bool) {
	return driver.Hit{}, false
}

// The hook's head and flying head (graph 0x5A's #431 and #432) travel as bindings to the hook's state while it flies, its outputs
// 0 and 1, and as plain values once it has ended: sent plain
// during the flight, the client's end wrote no head and its pull began on the throw's start (vm's 2026-10-15 21:25 session).
// After commit 15e7ed0c (its TestTheHooksHeadTravelsBoundToTheHooksStateWhileItFlies, without the
// replay).
func TestTheHooksHeadTravelsBoundToTheHooksStateWhileItFlies(t *testing.T) {
	t.Parallel()
	const hookGraph = 0x5A
	b := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Initial = []int{hookGraph} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == hookGraph {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", hookGraph)
	}
	var hook *runtime.State
	for _, node := range inst.Graph.Nodes {
		if node.Class == stuname.STUStatescriptStateExtender {
			hook = inst.NodeState(node)
		}
	}
	if hook == nil {
		t.Fatal("graph 0x5A has no grapple state")
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	hook.Begin(start + 1)
	if !hook.Active {
		t.Fatal("the grapple did not begin")
	}
	snap := b.Snapshot()
	for slot, id := range []int{431, 432} {
		v, ok := snap.Vars.Get(driver.VarKey{inst.ID, id})
		bound := false
		for _, binding := range v.Bindings {
			bound = bound || (binding.Instance == inst.ID && binding.State == hook.Index && binding.Slot == slot)
		}
		if !ok || !bound || v.Value == nil {
			t.Errorf("variable %d is sent as %+v (%v): want its value and the binding to the hook's output %d", id, v, ok, slot)
		}
	}
	hook.End(false)
	snap = b.Snapshot()
	if v, _ := snap.Vars.Get(driver.VarKey{inst.ID, 431}); len(v.Bindings) != 0 {
		t.Errorf("the head after the end is sent as %+v: want it plain", v)
	}
}

// A map object that stands is a valid entity for the body's graphs (BodyWorld.Objects): the claw's rope asks whether the object
// it caught is still there (0x14E4 n112) and ended in the tick it began on a platform the body world did not know. After
// commit c28cde20.
func TestAStandingMapObjectIsAValidEntity(t *testing.T) {
	t.Parallel()
	const platform uint32 = 0x80000500
	w := driver.NewBodyWorld(0, 0, 1, nil)
	if w.EntityValid(platform) {
		t.Fatal("an object the world was not told of is valid")
	}
	w.Objects = func(entity uint32) bool { return entity == platform }
	if !w.EntityValid(platform) || w.EntityValid(platform+1) {
		t.Errorf("valid: the standing object %v, another %v; want true, false", w.EntityValid(platform), w.EntityValid(platform+1))
	}
}
