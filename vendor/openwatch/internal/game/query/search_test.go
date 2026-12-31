// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// The searches' tests after commits 0328c150, f89a2ae1 and 54b439cd (query_test.go).

// searchObj is a config object from JSON.
func searchObj(t *testing.T, text string) data.Object {
	t.Helper()
	var o data.Object
	if err := data.Decode([]byte(text), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

const (
	searcher = 0x100
	friend   = 0x101
	foe      = 0x102
)

// searchWorld is the asker at the origin facing +Z, a friend 3 m along +X and a foe 4 m along +Z.
func searchWorld() *tableWorld {
	return &tableWorld{
		facts: map[uint32]Facts{
			searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true},
			friend:   {Entity: friend, Position: [3]float64{3, 0, 0}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true},
			foe:      {Entity: foe, Position: [3]float64{0, 0, 4}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true},
		},
		masters:    map[uint32]uint32{},
		candidates: []uint32{searcher, friend, foe},
	}
}

const aroundSelf = `"m_posEntity": {"$": "STUConfigVarGetOwner"}`

type candidateWorld struct {
	*tableWorld
	borrowed, returned bool
}

func (w *candidateWorld) BorrowCandidates() []Facts {
	w.borrowed = true
	return w.tableWorld.Candidates()
}

func (w *candidateWorld) ReturnCandidates([]Facts) { w.returned = true }

func TestSearchReturnsItsCandidateBuffer(t *testing.T) {
	w := &candidateWorld{tableWorld: searchWorld()}
	a := &tableAsker{w: w.tableWorld, entity: searcher}
	fields := searchObj(t, `{`+aroundSelf+`, "m_radius": {"$": "STUConfigVarFloat", "m_value": 5}}`)
	want := Search(w.tableWorld, fields, a)
	if got := Search(w, fields, a); !slices.Equal(got, want) {
		t.Errorf("search with a candidate buffer found %v, want %v", got, want)
	}
	if !w.borrowed || !w.returned {
		t.Error("search did not borrow and return its candidate buffer")
	}
}

// Catches: a swing's search (m_posOffsetPostMove and the centre, 0328c150) taken as the sphere at its one end, which misses a body
// straight ahead of the swing.
func TestASwingSearchesTheCapsuleBetweenItsTwoEnds(t *testing.T) {
	t.Parallel()
	w := searchWorld()
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	swing := `{` + aroundSelf + `, "m_posOffsetPostMove": {"$": "STUConfigVarVec3", "m_value": {"x": -2, "y": 0, "z": 3}}, "m_posOffset": ` +
		`{"$": "STUConfigVarVec3", "m_value": {"x": 2, "y": 0, "z": 3}}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 1}}`
	if got := Search(w, searchObj(t, swing), a); !slices.Equal(got, []uint32{foe}) {
		t.Errorf("a swing from 2 m left to 2 m right, 3 ahead, a metre wide: %#x, want the foe straight ahead", got)
	}
	end := `{` + aroundSelf + `, "m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 2, "y": 0, "z": 3}}, ` +
		`"m_radius": {"$": "STUConfigVarFloat", "m_value": 1}}`
	if got := Search(w, searchObj(t, end), a); len(got) != 0 {
		t.Errorf("the same end alone, a sphere of a metre: %#x, want nobody", got)
	}
}

// Catches: a cone's yaw taken in the world's frame when the search names an entity to search around:
// a cone of yaw 0 around the asker turned to +X looks along +X, and along +Z around no entity.
func TestASearchsConeYawTurnsByTheEntityItIsAround(t *testing.T) {
	t.Parallel()
	w := searchWorld()
	f := w.facts[searcher]
	f.Yaw = 16384 // a quarter round: facing +X
	w.facts[searcher] = f
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	cone := `"m_radius": {"$": "STUConfigVarFloat", "m_value": 5}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 30}, ` +
		`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_filter": {"$": "STUConfigVarFilter", "m_rejectRelativeBitmask": 4}`
	if got := Search(w, searchObj(t, `{`+aroundSelf+`, `+cone+`}`), a); !slices.Equal(got, []uint32{friend}) {
		t.Errorf("a cone of yaw 0 around the asker turned to +X: %#x, want the friend", got)
	}
	if got := Search(w, searchObj(t, `{`+cone+`}`), a); !slices.Equal(got, []uint32{foe}) {
		t.Errorf("a cone of yaw 0 around no entity: %#x, want the foe along +Z", got)
	}
}

// Catches: a cone of 0 without a band finding nobody, and m_extraEntityRadius unread (CODE: adds the shape's +0x48, the
// config's +0x158, to the body radius of the axis touch test, which passes a body ahead before any cone test,
// ). Brigitte's Rocket Flail (01B:1248 n125): the cone 0 (m_coneWidthInDegrees), the thickness 0.5 x #154.
func TestAThickAxisTakesTheBodiesItTouchesAheadWithAConeOfZero(t *testing.T) {
	t.Parallel()
	line := func(thick float64) string {
		return fmt.Sprintf(`{`+aroundSelf+`, "m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1, "z": 0}}, `+
			`"m_radius": {"$": "STUConfigVarFloat", "m_value": 6}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, `+
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_extraEntityRadius": {"$": "STUConfigVarFloat", "m_value": %v}, `+
			`"m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}}`, thick)
	}
	cases := []struct {
		what  string
		thick float64
		at    [3]float64
		found bool
	}{
		{"4 m ahead, 0.7 aside: 0.2 m from the axis, inside the thickness 0.3", 0.3, [3]float64{0.7, 0, 4}, true},
		{"the same body without a thickness", 0, [3]float64{0.7, 0, 4}, false},
		{"0.9 aside: 0.4 m from the axis, past the thickness", 0.3, [3]float64{0.9, 0, 4}, false},
		{"on the axis behind the centre", 0.3, [3]float64{0, 0, -3}, false},
	}
	for _, c := range cases {
		w := searchWorld()
		w.candidates = []uint32{searcher, foe}
		f := w.facts[foe]
		f.Position = c.at
		w.facts[foe] = f
		a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
		if found := slices.Equal(Search(w, searchObj(t, line(c.thick)), a), []uint32{foe}); found != c.found {
			t.Errorf("%s: found %v", c.what, found)
		}
	}
}

// Catches: a cone measured to a body's centre line.
// Zarya's Projected Barrier (0x25C n18, a 10 degree cone): an ally 7.7 degrees off by the centre line and 4.3 by the surface was
// in on the client and out on the server, so the bubble did nothing (autotest probe, 2026-12-07).
func TestAConeTakesABodyWhoseSurfaceIsInsideIt(t *testing.T) {
	t.Parallel()
	cone := `{` + aroundSelf + `, "m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1, "z": 0}}, ` +
		`"m_radius": {"$": "STUConfigVarFloat", "m_value": 30}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
		`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}}`
	cases := []struct {
		what  string
		off   float64 // degrees of the body's centre line off the axis, 8 m ahead
		found bool
	}{
		{"7 degrees by the centre line, 3.4 by the surface", 7, true},
		{"9 degrees by the centre line, 5.5 by the surface", 9, false},
	}
	for _, c := range cases {
		w := searchWorld()
		w.candidates = []uint32{searcher, foe}
		f := w.facts[foe]
		f.Position = [3]float64{8 * math.Tan(c.off*math.Pi/180), 0, 8}
		w.facts[foe] = f
		a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
		if found := slices.Equal(Search(w, searchObj(t, cone), a), []uint32{foe}); found != c.found {
			t.Errorf("%s: found %v, want %v", c.what, found, c.found)
		}
	}
}

// Catches: a search with m_useAsCylinder tested as a cone: it takes the
// bodies within its radius of the centre that lie ahead and whose capsule comes within tan(half the cone) x radius of the
// axis, the width growing from m_coneHorizontalScale level with the axis to m_coneVerticalScale a metre off it. The charge graph's catch
// (0x7D n117): 1 m up, radius 1.8167, cone 2 atan(0.536 / 1.8167), factor 2 at a metre.
func TestABandSearchTakesTheBodiesNearItsAxisAhead(t *testing.T) {
	t.Parallel()
	catch := func(cone float64) string {
		return fmt.Sprintf(`{`+aroundSelf+`, "m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1, "z": 0}}, `+
			`"m_radius": {"$": "STUConfigVarFloat", "m_value": 1.8167}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": %v}, `+
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_useAsCylinder": {"$": "STUConfigVarBool", "m_value": 1}, `+
			`"m_coneVerticalScale": {"$": "STUConfigVarInt", "m_value": 2}, "m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}}`, cone)
	}
	full := 2 * math.Atan(0.536/1.8167) * 180 / math.Pi
	cases := []struct {
		what  string
		cone  float64
		at    [3]float64
		found bool
	}{
		{"on the axis 2.3 m ahead: within the radius and its own 0.5", full, [3]float64{0, 0, 2.3}, true},
		{"on the axis 2.35 m ahead: past them", full, [3]float64{0, 0, 2.35}, false},
		{"1 m aside, 1.5 ahead: its capsule 0.5 m from the axis, inside the band's 0.536 (the cone's 16 degrees would miss it)",
			full, [3]float64{1, 0, 1.5}, true},
		{"1.1 m aside: 0.6 m from the axis", full, [3]float64{1.1, 0, 1.5}, false},
		{"1 m aside and a metre up: 0.62 m from the axis, in the band widened off its level", full, [3]float64{1, 1, 1.5}, true},
		{"touching the axis behind the centre", full, [3]float64{0.4, 0, -1}, false},
		{"the cone 0 of the run's first frame: a body the axis touches ahead is in", 0, [3]float64{0.4, 0, 1.4}, true},
		{"the cone 0: a body clear of the axis is not", 0, [3]float64{0.6, 0, 1.4}, false},
	}
	for _, c := range cases {
		w := searchWorld()
		w.candidates = []uint32{searcher, foe}
		f := w.facts[foe]
		f.Position = c.at
		w.facts[foe] = f
		a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
		got := Search(w, searchObj(t, catch(c.cone)), a)
		if found := slices.Equal(got, []uint32{foe}); found != c.found {
			t.Errorf("%s: %#x", c.what, got)
		}
	}
}

// Catches: a wrong least distance of two segments, the measure of a swing's capsule.
func TestTheLeastDistanceOfTwoSegments(t *testing.T) {
	t.Parallel()
	cases := []struct {
		what           string
		a0, b0, a1, b1 [3]float64
		want           float64
	}{
		{"crossing", [3]float64{-1, 0, 0}, [3]float64{1, 0, 0}, [3]float64{0, 1, -1}, [3]float64{0, 1, 1}, 1},
		{"parallel, beside", [3]float64{0, 0, 0}, [3]float64{0, 0, 4}, [3]float64{2, 0, 1}, [3]float64{2, 0, 3}, 2},
		{"end to end", [3]float64{0, 0, 0}, [3]float64{0, 0, 1}, [3]float64{0, 0, 4}, [3]float64{0, 0, 6}, 3},
		{"a point and a segment", [3]float64{1, 0, 1}, [3]float64{1, 0, 1}, [3]float64{-2, 0, 0}, [3]float64{2, 0, 0}, 1},
		{"two points", [3]float64{0, 0, 0}, [3]float64{0, 0, 0}, [3]float64{3, 4, 0}, [3]float64{3, 4, 0}, 5},
	}
	for _, c := range cases {
		if got := SegmentGap(c.a0, c.b0, c.a1, c.b1); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
		if got := SegmentGap(c.a1, c.b1, c.a0, c.b0); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s turned about: %v, want %v", c.what, got, c.want)
		}
	}
}

// A search around an entity that looks straight down, with the pitch flag (m_posOffsetUsesAimPitch), turns its centre about the eyes by the
// pitch before the yaw: a point at eye height 3 m ahead in the view is 3 m below the eyes, where a body at that place is
// found and the one 3 m ahead on the ground is not; without the flag the centre stays where the entity's yaw alone puts it.
// Catches: the flag read as nothing (the body below is missed) or applied without the pitch's sign (the body above is found).
func TestASearchesCentreTurnsAboutTheEyesByThePitchWhenItsFlagIsSet(t *testing.T) {
	t.Parallel()
	const below, ahead = 0x103, 0x104
	w := searchWorld()
	w.facts[searcher] = Facts{Entity: searcher, Eye: 1.5, Pitch: s16Turn / 4, Height: 2, Radius: 0.5, Team: 0, Hero: true} // down
	w.facts[below] = Facts{Entity: below, Position: [3]float64{0, -1.5, 0}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true}
	w.facts[ahead] = Facts{Entity: ahead, Position: [3]float64{0, 1.5, 3}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true}
	w.candidates = []uint32{below, ahead}
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	search := func(flag string) []uint32 {
		return Search(w, searchObj(t, `{`+aroundSelf+`, "m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 1.5, "z": 3}}, `+
			`"m_radius": {"$": "STUConfigVarFloat", "m_value": 0.2}`+flag+`}`), a)
	}
	if got := search(`, "m_posOffsetUsesAimPitch": {"$": "STUConfigVarBool", "m_value": true}`); !slices.Equal(got, []uint32{below}) {
		t.Errorf("with the pitch flag: %#x, want the body below", got)
	}
	if got := search(""); !slices.Equal(got, []uint32{ahead}) {
		t.Errorf("without it: %#x, want the body ahead", got)
	}
}
