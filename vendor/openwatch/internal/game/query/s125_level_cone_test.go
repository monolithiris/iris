// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: a one-shot Shockwave's search (the Seismic Slam's wave 0B27 n95) tested on the body's centre line like a
// TrackTargets cone. CODE: its shape sets +0x4D, and the candidate test then takes the body as the
// one point at the centre's height: the distance is level, a body that touches the axis ahead is in first
// , else the level angle to that point's surface must be within half the
// cone. The same fields without the wave's mark measure to the body's surface on its centre
// line. Both shown by a client probe of on 2026-12-07 (the slam's wave kept Anas 33.2 and 34.0 degrees off by their
// centres).
func TestS125AOneShotWaveTestsItsConeLevel(t *testing.T) {
	t.Parallel()
	wave := func(mark bool) string {
		m := ""
		if mark {
			m = `"` + ShockwaveField + `": true, `
		}
		return `{` + m + `"m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 0.2, "z": 0}}, ` +
			`"m_radius": {"$": "STUConfigVarFloat", "m_value": 8}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 60}, ` +
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 2}}`
	}
	tan := func(deg float64) float64 { return 5 * math.Tan(deg*math.Pi/180) }
	cases := []struct {
		what        string
		at          [3]float64
		wave, plain bool
	}{
		{"5 m ahead on a 3 m ledge (34 degrees up to its line, 29 to its surface)", [3]float64{0, 3, 5}, true, true},
		{"5 m ahead, 5 m below the wave's plane", [3]float64{0, -5, 5}, true, false},
		{"7.9 m ahead, 6 m up: level 7.4 m off, 9.5 m in space", [3]float64{0, 6, 7.9}, true, false},
		{"5 m ahead, 29 degrees aside", [3]float64{tan(29), 0, 5}, true, true},
		{"5 m ahead, 31 degrees aside: its surface is inside, wave or not", [3]float64{tan(31), 0, 5}, true, true},
		{"5 m ahead, 36 degrees aside: its surface is out too", [3]float64{tan(36), 0, 5}, false, false},
		{"0.3 m ahead, 0.45 m aside: touches the axis level; its surface is 6 degrees off for a plain cone", [3]float64{0.45, 0, 0.3}, true, true},
		{"0.3 m ahead, 0.3 m aside, feet 0.3 m under the plane: touches it both ways", [3]float64{0.3, -0.3, 0.3}, true, true},
		{"the same, 3 m up: touches it level", [3]float64{0.45, 3, 0.3}, true, false},
		{"0.3 m behind, 0.3 m aside: touches it behind", [3]float64{0.3, 0, -0.3}, false, false},
		{"5 m ahead, 31 degrees aside, 3 m up: level, the wave takes it", [3]float64{tan(31), 3, 5}, true, false},
	}
	for _, c := range cases {
		for _, mark := range []bool{true, false} {
			w := searchWorld()
			w.candidates = []uint32{foe}
			f := w.facts[foe]
			f.Position = c.at
			w.facts[foe] = f
			a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
			want := c.plain
			if mark {
				want = c.wave
			}
			if found := slices.Equal(Search(w, searchObj(t, wave(mark)), a), []uint32{foe}); found != want {
				t.Errorf("%s (wave %v): found %v, want %v", c.what, mark, found, want)
			}
		}
	}
}

// Catches: a ticked Shockwave's front (Reinhardt's Earthshatter, 01B:BE n1: cone 50, rise and drop 1.75) testing the body's
// line instead of the level point (s125b). Its update builds the same level shape for ticked and
// unticked fronts, and both gathers test every body with through the callback before
// the band. A foe 5 m ahead whose feet are 2.5 m over the eye: 31 degrees up to his line, 0 level; the band's height
// window (origin + 0.5 - 3.25 .. origin + 5.75) holds him, and the world has no ground to cast.
func TestS125bATickedFrontTestsItsConeLevelBeforeItsBand(t *testing.T) {
	t.Parallel()
	front := func(mark bool) string {
		m := ""
		if mark {
			m = `"` + ShockwaveField + `": true, `
		}
		return `{` + m + `"m_radius": {"$": "STUConfigVarFloat", "m_value": 20}, ` +
			`"m_maxStepUpHeight": {"$": "STUConfigVarFloat", "m_value": 1.75}, "m_maxStepDownHeight": {"$": "STUConfigVarFloat", "m_value": 1.75}, ` +
			`"m_targetMaxHeightOffGround": {"$": "STUConfigVarFloat", "m_value": 1.75}, "m_useNewShockwave": {"$": "STUConfigVarBool", "m_value": 1}, ` +
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_coneWidthInDegrees": {"$": "STUConfigVarInt", "m_value": 50}}`
	}
	for _, mark := range []bool{true, false} {
		w := searchWorld()
		w.candidates = []uint32{foe}
		f := w.facts[foe]
		f.Position = [3]float64{0, 4, 5}
		w.facts[foe] = f
		a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
		if found := slices.Equal(Search(w, searchObj(t, front(mark)), a), []uint32{foe}); found != mark {
			t.Errorf("foe 5 m ahead, feet 2.5 m over the eye (wave %v): found %v, want %v", mark, found, mark)
		}
	}
}

// Catches (s125b): a Shockwave front with a width (Earthshatter's m_thickness, config +0x1A0) finding the bodies it has
// passed. CODE: the shape keeps +0x44 = max(0, R - width), and drops a body whose
// level point lies nearer the centre than +0x44 less max(r, h/2). Front 20 m, width 1: the inner
// radius 19 less max(0.5, 1) is 18.
func TestS125bAFrontWithAWidthFindsOnlyTheBandBehindIt(t *testing.T) {
	t.Parallel()
	front := func(width string) string {
		return `{"` + ShockwaveField + `": true, "m_radius": {"$": "STUConfigVarFloat", "m_value": 20}, ` + width +
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_coneWidthInDegrees": {"$": "STUConfigVarInt", "m_value": 50}}`
	}
	const width = `"m_thickness": {"$": "STUConfigVarFloat", "m_value": 1}, `
	// Earthshatter's own form: 1 x the scale of self (STUConfigVarGetEntityScale, 1 here)
	const scaledWidth = `"m_thickness": {"$": "STUConfigVarExpressionTyped", "m_configVars": [{"$": "STUConfigVarGetEntityScale", "m_entity": {"$": "STUConfigVarGetOwner"}}], ` +
		`"m_expression": {"$": "STUConfigVarExpressionData", "m_floatLiterals": [1], "m_opcodes": [6, 0, 14, 0, 25, 0]}}, `
	cases := []struct {
		what  string
		z     float64
		field string
		found bool
	}{
		{"5 m ahead, width 1", 5, width, false},
		{"17.9 m ahead, width 1", 17.9, width, false},
		{"18.1 m ahead, width 1", 18.1, width, true},
		{"20.4 m ahead, width 1", 20.4, width, true},
		{"5 m ahead, no width", 5, "", true},
		{"5 m ahead, Earthshatter's width", 5, scaledWidth, false},
		{"18.1 m ahead, Earthshatter's width", 18.1, scaledWidth, true},
	}
	for _, c := range cases {
		w := searchWorld()
		w.candidates = []uint32{foe}
		f := w.facts[foe]
		f.Position = [3]float64{0, 0, c.z}
		w.facts[foe] = f
		a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
		if found := slices.Equal(Search(w, searchObj(t, front(c.field)), a), []uint32{foe}); found != c.found {
			t.Errorf("%s: found %v, want %v", c.what, found, c.found)
		}
	}
}

// The search fields of Doomfist's Meteor Strike impact wave 0C51 n15 and Wrecking Ball's Piledriver wave 160A n21 (equal in the
// data, TestS125bTheMeteorAndPiledriverWavesAreLevelGroundWaves checks them): unticked, not instant, all around (m_coneWidthInDegrees
// 360), no sight test (m_lineOfSightRequired 0), the ground walk's height, rise and drop 3; centre and front as the shadow gives them.
func meteorWave(radius float64) string {
	return fmt.Sprintf(`{"`+ShockwaveField+`": true, "m_posOffset": {"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 0, "z": 0}}, `+
		`"m_radius": {"$": "STUConfigVarFloat", "m_value": %v}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 360}, `+
		`"m_targetMaxHeightOffGround": {"$": "STUConfigVarFloat", "m_value": 3}, "m_maxStepUpHeight": {"$": "STUConfigVarFloat", "m_value": 3}, `+
		`"m_maxStepDownHeight": {"$": "STUConfigVarFloat", "m_value": 3}, "m_lineOfSightRequired": {"$": "STUConfigVarBool", "m_value": 0}}`, radius)
}

// Catches (s125b): the Meteor Strike impact (0C51 n15) and Piledriver (160A n21) waves measured to the body's line in space.
// CODE: both are unticked Shockwaves, so the shape (+0x4D) measures the level distance to the point at the centre's
// height; with no sight test every body
// the shape kept goes to the ground walk, which drops a climb over the rise 3. Front 5 m: a foe 5.2 m off
// on a 2.9 m ledge is 4.7 m off level (in; 5.7 m to his line in space) and a foe on a 3.5 m ledge climbs too much (out).
func TestS125bTheMeteorAndPiledriverWavesFindByLevelDistanceAndTheirWalk(t *testing.T) {
	t.Parallel()
	cases := []struct {
		what        string
		x, step, r  float64
		mark, found bool
	}{
		{"5.2 m off on a 2.9 m ledge, front 5", 5.2, 2.9, 5, true, true},
		{"the same as a TrackTargets search (the body's line)", 5.2, 2.9, 5, false, false},
		{"5.2 m off on a 3.5 m ledge: climbs over the rise", 5.2, 3.5, 5, true, false},
		{"5.6 m off on the floor, front 5: level 5.1", 5.6, 0, 5, true, false},
		{"5.4 m off on the floor, front 5: level 4.9", 5.4, 0, 5, true, true},
	}
	for _, c := range cases {
		tw := searchWorld()
		tw.candidates = []uint32{foe}
		f := tw.facts[foe]
		f.Position = [3]float64{c.x, c.step, 0}
		tw.facts[foe] = f
		w := &groundWorld{tableWorld: tw, wall: 4.6, step: c.step}
		a := &tableAsker{w: tw, entity: searcher, vars: map[int]expr.Value{}}
		fields := searchObj(t, meteorWave(c.r))
		if !c.mark {
			delete(fields, ShockwaveField)
		}
		if found := slices.Equal(Search(w, fields, a), []uint32{foe}); found != c.found {
			t.Errorf("%s: found %v, want %v", c.what, found, c.found)
		}
	}
}
