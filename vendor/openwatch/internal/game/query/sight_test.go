// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"encoding/json"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// filterWorld records the filter asset of each sight ray it is asked to clear.
type filterWorld struct {
	tableWorld
	filters []uint64
}

func (w *filterWorld) Clear(r SightRay) bool {
	w.filters = append(w.filters, r.Filter)
	return true
}

// A search's sight rays carry the filter asset its m_lineOfSightFilter names in m_rayCastType (the sight test evaluates it, with
// the default 0x.2D when it names none), and 0 when it names none, which the world gives the client's default.
func TestASearchsSightRaysCarryTheFilterAssetItsSecondFilterNames(t *testing.T) {
	t.Parallel()
	w := &filterWorld{tableWorld: tableWorld{facts: map[uint32]Facts{}, masters: map[uint32]uint32{}}}
	a := &tableAsker{w: &w.tableWorld, entity: 1}
	var named data.Object
	if err := json.Unmarshal([]byte(`{"m_lineOfSightFilter": {"$": "STUConfigVarFilter", "m_rayCastType": {"$": "STUConfigVarRayCastType",
		"m_rayCastType": "0x069000000000002C"}}}`), &named); err != nil {
		t.Fatal(err)
	}
	visible(w, named, a, Facts{Entity: 2}, [3]float64{}, [3]float64{0, 0, 5})
	visible(w, data.Object{}, a, Facts{Entity: 2}, [3]float64{}, [3]float64{0, 0, 5})
	if len(w.filters) != 2 || w.filters[0] != guidname.FilterTrackingSight || w.filters[1] != 0 {
		t.Fatalf("the sight rays carried the filters %x, want [69000000000002c 0]", w.filters)
	}
}

// pointsWorld places a target's hard points (centre and high, by the Sight names) and clears only the rays to the points given.
type pointsWorld struct {
	tableWorld
	hard  map[uint64][3]float64
	open  map[[3]float64]bool
	asked [][3]float64
	from  [][3]float64
}

func (w *pointsWorld) Clear(r SightRay) bool {
	w.asked = append(w.asked, r.To)
	w.from = append(w.from, r.From)
	return w.open[r.To]
}

func (w *pointsWorld) HardPoint(entity uint32, node uint64) ([3]float64, bool) {
	at, ok := w.hard[node]
	return at, ok
}

// namedTableAsker is a tableAsker that knows the names.
type namedTableAsker struct{ *tableAsker }

func (namedTableAsker) Names() *expr.Names { return scripttest.Names() }

// With no rays of its own listed, the sight test casts to the target's own points in the client's order: the
// centre hard point, the base plus 0.3 of the height, the high hard point; with m_lineOfSightExtraRayCasts two rays aside at 0.45 of the
// height, half the width either way; the first clear ray shows the target. After commit f10286ad.
func TestTheSightTestCastsToTheTargetsOwnPointsInTheClientsOrder(t *testing.T) {
	t.Parallel()
	s := scripttest.Names().Sight()
	target := Facts{Entity: 2, Position: [3]float64{0, 0, 10}, Height: 2, Radius: 0.5}
	centre, high := [3]float64{0, 1.1, 10}, [3]float64{0, 1.7, 10}
	low := [3]float64{0, 2 * s.Low, 10}
	w := &pointsWorld{tableWorld: tableWorld{facts: map[uint32]Facts{}, masters: map[uint32]uint32{}},
		hard: map[uint64][3]float64{s.Centre: centre, s.High: high}, open: map[[3]float64]bool{high: true}}
	a := namedTableAsker{&tableAsker{w: &w.tableWorld, entity: 1}}
	if !visible(w, data.Object{}, a, target, [3]float64{0, 1.5, 0}, [3]float64{0, 1, 9.5}) {
		t.Fatal("the target whose high hard point is clear is not seen")
	}
	if want := [][3]float64{centre, low, high}; len(w.asked) != 3 || w.asked[0] != want[0] || w.asked[1] != want[1] || w.asked[2] != want[2] {
		t.Errorf("the rays went to %v, want the centre, the low point and the high hard point %v", w.asked, want)
	}
	w.asked, w.open = nil, map[[3]float64]bool{}
	sides := data.Object{stuname.M_lineOfSightExtraRayCasts: true}
	if visible(w, sides, a, target, [3]float64{0, 1.5, 0}, [3]float64{0, 1, 9.5}) {
		t.Fatal("a target with every ray blocked is seen")
	}
	if len(w.asked) != 5 || w.asked[3][1] != 2*s.SideHeight || w.asked[3][0] != -w.asked[4][0] || w.asked[3][0] == 0 {
		t.Errorf("the rays went to %v, want two side rays at %.2f m up last", w.asked, 2*s.SideHeight)
	}
}

// segWorld blocks the sight rays that end at the places given and records each ray it is asked to clear.
type segWorld struct {
	tableWorld
	blocked map[[3]float64]bool
	asked   []SightRay
}

func (w *segWorld) Clear(r SightRay) bool {
	w.asked = append(w.asked, r)
	return !w.blocked[r.To]
}

// With m_secondaryOffsetLOS set (Orisa and Sigma 01B:CCC), a listed ray with a shift first casts from the sight origin to its shifted
// start and is skipped when that is blocked;
// without it the ray from the shifted start alone decides. Fails without the reach ray: the skipped ray would show the target.
func TestARayWhoseShiftedStartTheOriginDoesNotReachIsSkippedWhenTheSearchAsksForTheReach(t *testing.T) {
	t.Parallel()
	var fields data.Object
	if err := json.Unmarshal([]byte(`{"m_requireSecondaryLosCheckSuccess": {"$": "STUConfigVarBool", "m_value": 1},
		"m_secondaryLosChecks": [{"m_startOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 0, "z": 1}},
			"m_end": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 0, "z": 10}}}]}`), &fields); err != nil {
		t.Fatal(err)
	}
	from, start := [3]float64{0, 2, 0}, [3]float64{0, 2, 1}
	w := &segWorld{tableWorld: tableWorld{facts: map[uint32]Facts{}, masters: map[uint32]uint32{}},
		blocked: map[[3]float64]bool{start: true}}
	a := &tableAsker{w: &w.tableWorld, entity: 1}
	target := Facts{Entity: 2, Position: [3]float64{0, 0, 10}}
	if !visible(w, fields, a, target, from, [3]float64{0, 0, 10}) || len(w.asked) != 1 || w.asked[0].From != start {
		t.Fatalf("without the reach field the ray from the shifted start was not the only one cast, or not clear: %+v", w.asked)
	}
	fields[stuname.M_secondaryOffsetLOS] = data.Object{"$": "STUConfigVarBool", "m_value": 1}
	w.asked = nil
	if visible(w, fields, a, target, from, [3]float64{0, 0, 10}) {
		t.Fatal("the ray whose shifted start the origin does not reach showed the target")
	}
	if len(w.asked) != 1 || w.asked[0].From != from || w.asked[0].To != start {
		t.Fatalf("the rays cast were %+v, want only the reach ray from the origin to the shifted start", w.asked)
	}
	w.blocked, w.asked = map[[3]float64]bool{}, nil
	if !visible(w, fields, a, target, from, [3]float64{0, 0, 10}) || len(w.asked) != 2 || w.asked[1].From != start {
		t.Fatalf("with the shifted start reached the ray from it did not decide: %+v", w.asked)
	}
}

// A search around an entity that names a hard point is around that
// point, not the entity's feet: from a Friendly Bot's feet on the floor the Valkyrie chain's sight rays (0x79 n39) met the floor.
// Fails without the hard point: the centre stays at the feet.
func TestASearchAroundAHardPointStartsAtThatPoint(t *testing.T) {
	t.Parallel()
	const hardPoint = guidname.HardPointTarget
	chest := [3]float64{1, 1.1, 2}
	w := &pointsWorld{tableWorld: tableWorld{facts: map[uint32]Facts{2: {Entity: 2, Position: [3]float64{1, 0, 2}}}, masters: map[uint32]uint32{}},
		hard: map[uint64][3]float64{hardPoint: chest}}
	a := &tableAsker{w: &w.tableWorld, entity: 1}
	value := func(field string) expr.Value {
		switch field {
		case aroundField:
			return expr.Entity{ID: 2}
		case aroundPointField:
			return expr.Asset{GUID: hardPoint}
		}
		return nil
	}
	if centre, _, around, ok := originOf(w, value, a); !ok || !around || centre != chest {
		t.Errorf("the search starts at %v (around %v, known %v), want the hard point %v", centre, around, ok, chest)
	}
}

// Swift Strike's search (0x1DB n69: radius 1.5, around self, hard point 1, about 1 m over Genji's feet) reaches from that point, as the client's
// shape does: a foe over him is in and a foe as far under his feet is out. Its sight origin is its own m_lineOfSightOverrideStartPos, which the hard
// point does not move. Fails from the feet: the two foes swap.
func TestASearchAroundAHardPointReachesFromThatPointAndKeepsItsOwnSightOrigin(t *testing.T) {
	t.Parallel()
	const genji, over, under = 1, 2, 3
	body := func(entity uint32, y float64) Facts {
		return Facts{Entity: entity, Position: [3]float64{0, y, 0}, Height: 2, Radius: 0.5, Hero: true}
	}
	w := &pointsWorld{tableWorld: tableWorld{facts: map[uint32]Facts{genji: body(genji, 0), over: body(over, 2.5), under: body(under, -2.5)}, masters: map[uint32]uint32{}, candidates: []uint32{over, under}},
		hard: map[uint64][3]float64{guidname.HardPointTarget: {0, 1.03, 0}}}
	a := &tableAsker{w: &w.tableWorld, entity: genji, vars: map[int]expr.Value{}}
	strike := `{` + aroundSelf + `, "m_posHardPoint": {"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000001"},
		"m_radius": {"$": "STUConfigVarFloat", "m_value": 1.5}}`
	got := Search(w, searchObj(t, strike), a)
	if !slices.Contains(got, uint32(over)) || slices.Contains(got, uint32(under)) {
		t.Errorf("found %v, want the foe over him (%d) and not the one under him (%d)", got, over, under)
	}
	// The sight rays start at the state's own origin when it names one.
	sighted := `{` + aroundSelf + `, "m_posHardPoint": {"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000001"}, "m_lineOfSightRequired": 1,
		"m_lineOfSightOverrideStartPos": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1, "z": 0}}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 1.5}}`
	w.from = nil
	Search(w, searchObj(t, sighted), a)
	for _, from := range w.from {
		if from != ([3]float64{0, 1, 0}) {
			t.Errorf("a sight ray started at %v, want the state's own origin", from)
		}
	}
	if len(w.from) == 0 {
		t.Error("no sight ray was cast")
	}
}

// tagWorld records the tag lists of each sight ray it is asked to clear.
type tagWorld struct {
	tableWorld
	tags [][3][]uint64
}

func (w *tagWorld) Clear(r SightRay) bool {
	w.tags = append(w.tags, r.Tags)
	return true
}

// A search's sight rays carry its ray filter's tag lists: Mei's Blizzard 0x065E n2 (graph cache d83) names in m_lineOfSightFilter none of
// the tags 0x3A (every barrier), 0x2A0, 0x2CB (Ice Wall) and 0x385 (Cryo-Freeze) as a config list, so the world can let the
// storm's sight through a barrier as the client's filter does; before, the lists were dropped and an enemy barrier stopped it.
func TestASearchsSightRaysCarryTheTagListsOfItsRayFilter(t *testing.T) {
	t.Parallel()
	w := &tagWorld{tableWorld: tableWorld{facts: map[uint32]Facts{}, masters: map[uint32]uint32{}}}
	a := &tableAsker{w: &w.tableWorld, entity: 1}
	var blizzard data.Object
	if err := json.Unmarshal([]byte(`{"m_lineOfSightFilter": {"$": "STUConfigVarFilter", "m_rejectTargetTags": {"$": "STUConfigVarArray", "m_configVars": [
		{"$": "STUConfigVarTargetTag", "m_targetTag": "0x0D6000000000003A"}, {"$": "STUConfigVarTargetTag", "m_targetTag": "0x0D600000000002A0"},
		{"$": "STUConfigVarTargetTag", "m_targetTag": "0x0D600000000002CB"}, {"$": "STUConfigVarTargetTag", "m_targetTag": "0x0D60000000000385"}]}}}`), &blizzard); err != nil {
		t.Fatal(err)
	}
	visible(w, blizzard, a, Facts{Entity: 2}, [3]float64{}, [3]float64{0, 0, 5})
	want := []uint64{guidname.TagBarrier, guidname.TagPayload, guidname.TagIceWall, guidname.TagCryoFreeze}
	if len(w.tags) != 1 || len(w.tags[0][0]) != 0 || len(w.tags[0][1]) != 0 || !slices.Equal(w.tags[0][2], want) {
		t.Fatalf("the sight ray carried the tag lists %x, want none of %x", w.tags, want)
	}
}
