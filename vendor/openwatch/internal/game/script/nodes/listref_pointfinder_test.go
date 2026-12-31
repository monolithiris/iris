// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// placeWorld places entities on the x axis at the distance given (nothing else known).
type placeWorld struct {
	runtime.BaseWorld
	at map[uint32]float64
}

func (w *placeWorld) PlaceOf(entity uint32) (expr.Vec3, bool) {
	x, ok := w.at[entity]
	return expr.Vec3{X: x}, ok
}

// Catches: a point finder's scorer reading its entity list as a value (slot 4: the first item of a list) instead of whole. The
// ring scorer STUStatescriptStatePathGoal_AvoidEnemyLocations vetoes every candidate near any entity of m_enemies; with the first enemy only, the point next to
// the second enemy survives (Deathmatch spawns beside the second player).
func TestPointFinderRingVetoesNearEveryEntityOfItsList(t *testing.T) {
	t.Parallel()
	const pointA, pointB, pointFar, enemyA, enemyB = 0x101, 0x102, 0x103, 0x201, 0x202
	w := &placeWorld{at: map[uint32]float64{pointA: 0, pointB: 100, pointFar: 50, enemyA: 1, enemyB: 101}}
	_, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, stuname.STUStatescriptStateRegisterEntitySpawnLocations, `, "m_spawnEntities": `+dynamicVar(21)),
		node(1, 1, stuname.STUStatescriptStateAIPointFinder, `, "m_findSampleCount": `+intVar(1)+`, "m_maxSearchCount": `+intVar(3)+`, "m_out_foundPointSpawnDataIndices": `+dynamicVar(22)+
			`, "m_pointFindingSubgraph": `+outPlugTo(2)),
		actionNode(2, stuname.STUStatescriptStatePathGoal_AvoidEnemyLocations, `, "m_enemies": `+dynamicVar(23)+`, "m_nearEnemyRadius": `+intVar(5)+`, "m_rejectUnpreferred": `+intVar(1)+
			`, "m_maxPreference": `+intVar(1)))
	writeVar(inst, 21, expr.Array{expr.Entity{ID: pointA}, expr.Entity{ID: pointB}, expr.Entity{ID: pointFar}})
	writeVar(inst, 23, expr.Array{expr.Entity{ID: enemyA}, expr.Entity{ID: enemyB}})
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	got := inst.EvaluateRef(expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 22, stuname.M_global: 0}, nil)
	if want := (expr.Array{expr.Entity{ID: pointFar}}); len(expr.Entities(got)) != 1 || expr.Entities(got)[0] != pointFar {
		t.Fatalf("found %v, want %v", got, want)
	}
}

// groundWorld is a flat floor at height 2 that a body stands on everywhere but at x < 0.
type groundWorld struct{ runtime.BaseWorld }

func (*groundWorld) StandAt(at expr.Vec3) (expr.Vec3, bool) {
	return expr.Vec3{X: at.X, Y: 2, Z: at.Z}, at.X >= 0
}

// Catches: a point finder that no registration gives candidates (Uprising's wave graph 0xD1C n7: a place, a radius, a cone and a
// distance envelope) finding nothing, so the wave it asks for never comes. The points are on the world's ground, within the radius,
// none where it has no floor, and none outside an envelope that rejects.
func TestAPointFinderWithNoCandidatesSamplesTheGroundAboutItsPlace(t *testing.T) {
	t.Parallel()
	_, inst := rigOn(t, &groundWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateAIPointFinder, `, "m_findSampleCount": `+intVar(5)+`, "m_maxSearchCount": `+intVar(300)+
			`, "m_position": `+dynamicVar(21)+`, "m_radius": `+intVar(10)+`, "m_out_foundPoints": `+dynamicVar(22)+`, "m_pointFindingSubgraph": `+outPlugTo(1)),
		actionNode(1, "STUStatescriptStatePathGoal_DistanceEnvelope", `, "m_envelopeCenterWS": `+dynamicVar(21)+`, "m_envelopeMin": `+intVar(4)+
			`, "m_envelopeMax": `+intVar(10)+`, "m_rejectOutsideEnvelope": `+intVar(1)+`, "m_maxPreference": `+intVar(1)))
	writeVar(inst, 21, expr.Vec3{X: 0, Y: 1, Z: 0})
	inst.State(0).Begin(0)
	points, _ := inst.EvaluateRef(expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 22, stuname.M_global: 0}, nil).(expr.Array)
	if len(points) < 5 {
		t.Fatalf("found %d points, want at least 5", len(points))
	}
	for _, p := range points {
		at := p.(expr.Vec3)
		d := at.X*at.X + at.Z*at.Z
		if at.Y != 2 || at.X < 0 || d < 16 || d > 100 {
			t.Errorf("point %v: off the ground or outside the envelope", at)
		}
	}
}

// Catches: a point finder over registered candidates scoring only the goals its plug names directly and its distance envelope
// flat inside the band, unlike a walking search: 0x0D1C n7's plug reaches its feathered envelope n8 through the condition n92
// (feather on, type Min, preferences 0 to 10). Through the condition, and feathered toward the near edge, the nearest candidate
// ranks first, as a search ranks it.
func TestARegisteredPointFinderScoresAsASearchDoes(t *testing.T) {
	t.Parallel()
	const near, middle, far = 0x101, 0x102, 0x103
	w := &placeWorld{at: map[uint32]float64{near: 5, middle: 15, far: 19}}
	_, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, stuname.STUStatescriptStateRegisterEntitySpawnLocations, `, "m_spawnEntities": `+dynamicVar(21)),
		node(1, 1, stuname.STUStatescriptStateAIPointFinder, `, "m_findSampleCount": `+intVar(1)+`, "m_maxSearchCount": `+intVar(1)+
			`, "m_out_foundPointSpawnDataIndices": `+dynamicVar(22)+`, "m_pointFindingSubgraph": `+outPlugTo(2)),
		actionNode(2, "STUStatescriptCondition_Bool", `, "m_condition": `+intVar(1)+`, "m_truePlug": `+outPlugTo(3)),
		actionNode(3, "STUStatescriptStatePathGoal_DistanceEnvelope", `, "m_envelopeCenterWS": `+dynamicVar(23)+`, "m_envelopeMin": `+intVar(0)+
			`, "m_envelopeMax": `+intVar(20)+`, "m_featherPreference": `+intVar(1)+`, "m_featherPreferenceType": 1, "m_minPreference": `+intVar(0)+
			`, "m_maxPreference": `+intVar(10)))
	writeVar(inst, 21, expr.Array{expr.Entity{ID: far}, expr.Entity{ID: middle}, expr.Entity{ID: near}})
	writeVar(inst, 23, expr.Vec3{})
	for range 8 { // the order of equal scores is a draw: a tie would show in some run
		inst.State(1).End(false)
		inst.State(0).Begin(0)
		inst.State(1).Begin(0)
		got := expr.Entities(inst.EvaluateRef(expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 22, stuname.M_global: 0}, nil))
		if len(got) != 1 || got[0] != near {
			t.Fatalf("found %X, want the nearest candidate %X", got, near)
		}
	}
}

// Catches: a point finder that fails without counting it. The client's result entry adds one to
// m_out_numConsecutiveFailures on each failure (code 1) and writes 0 when points are found (code 2). A finder over a registration
// with no entity fails twice, then finds the one entity registered.
func TestAPointFinderCountsItsFailuresAndClearsThemWhenItFinds(t *testing.T) {
	t.Parallel()
	const point = 0x101
	w := &placeWorld{at: map[uint32]float64{point: 3}}
	_, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, stuname.STUStatescriptStateRegisterEntitySpawnLocations, `, "m_spawnEntities": `+dynamicVar(21)),
		node(1, 1, stuname.STUStatescriptStateAIPointFinder, `, "m_out_foundPointSpawnDataIndices": `+dynamicVar(22)+
			`, "m_out_numConsecutiveFailures": `+dynamicVar(24)))
	inst.State(0).Begin(0)
	for want := 1; want <= 2; want++ {
		inst.State(1).End(false)
		inst.State(1).Begin(0)
		if !varIs(inst, 24, want) {
			t.Fatalf("after failure %d the counter holds %v", want, varOf(inst, 24))
		}
	}
	writeVar(inst, 21, expr.Array{expr.Entity{ID: point}})
	inst.State(1).End(false)
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	if !varIs(inst, 24, 0) {
		t.Fatalf("after the points were found the counter holds %v, want 0", varOf(inst, 24))
	}
}

// emptyWalkWorld knows its walkable set and it is empty: every search fails.
type emptyWalkWorld struct{ runtime.BaseWorld }

func (*emptyWalkWorld) WalkableAround(expr.Vec3, float64) ([]nodes.WalkPoint, bool) { return nil, true }

type sparseWalkWorld struct{ runtime.BaseWorld }

func (*sparseWalkWorld) WalkableAround(expr.Vec3, float64) ([]nodes.WalkPoint, bool) {
	return []nodes.WalkPoint{{At: expr.Vec3{X: 1}, Travel: 1}, {At: expr.Vec3{X: 7}, Travel: 7}}, true
}

func TestAPointSearchReturnsFewerSamplesWhenOnlyOnePointQualifies(t *testing.T) {
	t.Parallel()
	_, inst := rigOn(t, &sparseWalkWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateAIPointFinder, `, "m_findSampleCount": `+intVar(10)+`, "m_maxSearchCount": `+intVar(300)+
			`, "m_position": `+dynamicVar(21)+`, "m_radius": `+intVar(5)+`, "m_out_foundPoints": `+dynamicVar(22)+
			`, "m_pointFindingSubgraph": `+outPlugTo(1)),
		actionNode(1, "STUStatescriptStatePathGoal_DistanceEnvelope", `, "m_envelopeCenterWS": `+dynamicVar(21)+`, "m_envelopeMin": `+intVar(0)+
			`, "m_envelopeMax": `+intVar(5)+`, "m_rejectOutsideEnvelope": `+intVar(1)))
	writeVar(inst, 21, expr.Vec3{})
	inst.State(0).Begin(0)
	points, _ := varOf(inst, 22).(expr.Array)
	if len(points) != 1 || points[0] != (expr.Vec3{X: 1}) {
		t.Fatalf("found %v, want the one walkable point inside the search radius", points)
	}
}

// Catches: a search that tries again the next tick after a failure when its node sets no m_secondsBetweenFailures. The client's
// request takes 1 s for it, and never less than 0.5 s.
func TestAPointSearchWaitsASecondBetweenFailuresByDefault(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &emptyWalkWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateAIPointFinder, `, "m_position": `+dynamicVar(21)+`, "m_radius": `+intVar(10)+
			`, "m_out_numConsecutiveFailures": `+dynamicVar(24)))
	writeVar(inst, 21, expr.Vec3{})
	inst.State(0).Begin(0)
	if !varIs(inst, 24, 1) {
		t.Fatalf("after the first try the counter holds %v, want 1", varOf(inst, 24))
	}
	frame := 1
	for ; c.Now < 990; frame++ {
		c.RunFrame(frame, nil)
	}
	if !varIs(inst, 24, 1) {
		t.Fatalf("at %d ms the counter holds %v, want 1: the search tried again within a second", c.Now, varOf(inst, 24))
	}
	for ; c.Now < 1100; frame++ {
		c.RunFrame(frame, nil)
	}
	if !varIs(inst, 24, 2) {
		t.Fatalf("at %d ms the counter holds %v, want 2", c.Now, varOf(inst, 24))
	}
}
