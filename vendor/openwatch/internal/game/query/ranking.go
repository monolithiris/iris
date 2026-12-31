// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// A TrackTargets state's ranking (m_sortTargetsRule, the config's +0x1E8). CODE: with a ranking the client's sort zeroes
// every candidate's key, adds the ranking's score to it and sorts the keys ascending, the
// order mode (m_sortTargetsBy) aside; the scan re-sorts its final members the same way.
const (
	rankingField = "m_sortTargetsRule"
	// A list scores each of its entries (m_weights), an STUStatescriptTrackTargetsSortRuleWeight of a criterion
	// (m_sortTargetsRule, +0) and its weight (m_weight, +8), by the same score with the entry's weight.
	rankListClass    = "STUStatescriptTrackTargetsSortRuleMultiWeighted"
	rankEntriesField = "m_weights"
	rankWeightField  = "m_weight"
	// A criterion's range (its base STUStatescriptTrackTargetsSortRuleByDistance: lo m_minDistance +0x8, hi m_maxDistance +0x10): it adds
	// clamp((v-lo)/(hi-lo), 0, 1) times the weight, and nothing when hi <= lo.
	rankLoField = "m_minDistance"
	rankHiField = "m_maxDistance"
	// rankViewClass is how far off the asker's view the candidate stands: its body's two
	// corners (feet less the radius along the view's right, feet plus the height up and the radius right) projected on a
	// 90 by 90 degree view from the eye on the normalised screen (offView), the distance of their
	// box from the look point (the screen's middle; STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos names its own) times the
	// square root of 2; a corner behind the eye adds 100 unweighted instead.
	rankViewClass = "STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen"
	// rankScreenClass (STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos, SortRuleDistanceFromScreenPos)
	// is the view rule measured from its own screen point: sends it to the view block beside
	// STUStatescriptTrackTargetsSortRuleDistanceFromCenterOfScreen, and there its m_screenPosNormalized replaces
	// the look point the projection gave. Its m_flattenAxis (+0x20, m_flattenAxis) at 1 zeroes the screen y of the
	// candidate's corners or of its single point, the screen's top edge: every
	// candidate is then as far off in y, and the across distance orders them. Users: Cassidy's Deadeye (0x22F n26 and n86: (1, 0.5), flattened,
	// 0 to 99999).
	rankScreenClass  = "STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos"
	rankScreenField  = "m_screenPosNormalized"
	rankFlattenField = "m_flattenAxis"
	// rankDistanceClass (STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos, block 21) is the distance from the search's centre to the candidate's position (its
	// transform: the feet, INFERRED).
	rankDistanceClass = "STUStatescriptTrackTargetsSortRuleDistanceFromTrackTargetsPos"
	// rankFromClass (STUStatescriptTrackTargetsSortRuleDistanceFromPosition, SortRuleDistanceFromPosition)
	// is the distance from its m_position (a vector itself, an
	// entity its world position, anything else the origin, as insidePosition) to the candidate's transform position
	// , in the range's clamp times the weight. Users: the control
	// point 0xE8E n7 (its own place, 0 to 9999), 0x13C3 n53/n68 (an entity's place, 0 to 40), n87 (10 to 10: skipped), n118
	// (a dynamic var, 0 to 3) and 0x16F9 n20 (its own place, 0 to 2); 0x162B and 0x19BD name it in graphs the store does not
	// collect.
	rankFromClass    = "STUStatescriptTrackTargetsSortRuleDistanceFromPosition"
	rankFromPosition = "m_position"
	// behindView is what a candidate with a corner behind the eye adds.
	behindView = 100.0
	// rankMissingClass (STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth, SortRuleByHealthMissingRestorableHealth)
	// is how much restorable health the candidate lacks. A rule of the health base
	// reads its lo m_minHealth (+0x8) and hi m_maxHealth at
	// / and skips when hi <= lo; for this class each candidate's health component (decrypted at
	// ; none: nothing added) gives v = vf+0x58 - vf+0x48, and the key gains
	// clamp((v-lo)/(hi-lo), 0, 1) x the weight. CODE (s174): the component's holds
	// at +0x58 and at +0x48, the flagged most and now of the three lists (health, armour, shields): the parts
	// that are not temporary, as STUConfigVarGetEntityCombinedMaxRestorableHealth and STUConfigVarGetEntityCombinedRestorableHealth read them (Healths). Only Repair Pack (0EDD n1, n28: 0 to
	// 150, weight -0.05) names it: the ally missing the most comes first, other things equal.
	rankMissingClass = "STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth"
	rankMinHealth    = "m_minHealth"
	rankMaxHealth    = "m_maxHealth"
)

// rankKey is the candidate's ranking score, lower first. A criterion the client does not score adds nothing: runs
// one class test after another and, for a rule of none of its classes, leaves every key as it was (the last cast's miss jumps
// to the end), so the other criteria still rank. Every class tests is scored here (s174: the
// screen point STUStatescriptTrackTargetsSortRuleDistanceFromScreenPos and the distance from a position STUStatescriptTrackTargetsSortRuleDistanceFromPosition were the last two). scored stays true; it is kept
// for the callers.
func rankKey(w World, ranking data.Object, a Asker, centre [3]float64, c Facts) (float64, bool) {
	view, eye, hasView := viewOf(w, a)
	key := 0.0
	var score func(o data.Object, weight float64) bool
	score = func(o data.Object, weight float64) bool {
		class, _ := o["$"].(string)
		if class == rankListClass {
			for _, item := range data.Lst(o[rankEntriesField]) {
				entry := data.Obj(item)
				own := 1.0
				if cfg := entry[rankWeightField]; cfg != nil {
					own = expr.Float(a.Evaluate(cfg))
				}
				// INFERRED: a nested list's weight multiplies its entries' (every ranking of the install is one list deep).
				if !score(data.Obj(entry[rankingField]), weight*own) {
					return false
				}
			}
			return true
		}
		lo, hi := 0.0, 0.0
		if cfg := o[rankLoField]; cfg != nil {
			lo = expr.Float(a.Evaluate(cfg))
		}
		if cfg := o[rankHiField]; cfg != nil {
			hi = expr.Float(a.Evaluate(cfg))
		}
		var v float64
		switch class {
		case rankViewClass, rankScreenClass:
			if !hasView {
				return true
			}
			look, flat := [2]float64{0.5, 0.5}, false // the look point projects on the screen's middle
			if class == rankScreenClass {
				p := insidePosition(w, a.Evaluate(o[rankScreenField])) // no field: the zero default
				look = [2]float64{p[0], p[1]}
				flat = expr.ToInt(a.Evaluate(o[rankFlattenField]), 0) == 1
			}
			off, behind := offView(view, eye, c, look, flat)
			if behind {
				key += behindView
				return true
			}
			v = off
		case rankDistanceClass:
			v = length(sub(c.Position, centre))
		case rankFromClass:
			v = length(sub(c.Position, insidePosition(w, a.Evaluate(o[rankFromPosition]))))
		case rankMissingClass:
			lo, hi = 0, 0
			if cfg := o[rankMinHealth]; cfg != nil {
				lo = expr.Float(a.Evaluate(cfg))
			}
			if cfg := o[rankMaxHealth]; cfg != nil {
				hi = expr.Float(a.Evaluate(cfg))
			}
			healths, has := w.(Healths)
			if !has {
				return true
			}
			now, most, known := healths.HealthOf(c.Entity)
			if !known {
				return true // no health component: nothing added
			}
			v = most - now
		default:
			return true // not scored: adds nothing (see above)
		}
		if hi <= lo {
			return true
		}
		key += larger(0, smaller(1, (v-lo)/(hi-lo))) * weight
		return true
	}
	if !score(ranking, 1) {
		return 0, false
	}
	return key, true
}

// Healths is a world that knows the health of the entities it hands a search, asked only by a ranking's health criteria (so not
// gathered into every Facts): now and most of the entity's flagged (not temporary) parts summed over its three lists (health,
// armour, shields; the component's slots +0x48 and +0x58); false for an entity without.
type Healths interface {
	HealthOf(entity uint32) (now, most float64, ok bool)
}

// viewOf is the asker's view: where it looks along from its eye; false for an asker the world does not know.
func viewOf(w World, a Asker) (view [3]float64, eye [3]float64, ok bool) {
	f, known := w.Facts(a.Entity())
	if !known {
		return view, eye, false
	}
	return aim(f.Yaw, f.Pitch), f.eyePosition(), true
}

// offView is how far the candidate's body stands from a screen point (look; the view's middle is (0.5, 0.5)) on a 90 by 90
// degree projection from the eye onto the client's normalised screen: x 0 at the left
// edge to 1 at the right, y 0 at the top to 1 at the bottom (the viewport 0..1 that sets and maps
// (ndc + 1) / 2 and (1 - ndc) / 2 into). The value is the distance of the box of its two corners (feet less the radius along
// the screen's right, feet plus the height up and the radius right:) from the point, times the square
// root of 2; flat zeroes the corners' screen y first. behind when a corner is not ahead of the eye. A
// candidate with no body is its feet alone.
// INFERRED: the screen's right is the view's x row, up x back of a right-handed camera whose back row is the look point's
// opposite: (-forward.z, 0, forward.x) for a level view.
func offView(forward, eye [3]float64, c Facts, look [2]float64, flat bool) (float64, bool) {
	right := normal([3]float64{-forward[2], 0, forward[0]})
	up := [3]float64{
		float64(right[1]*forward[2]) - float64(right[2]*forward[1]),
		float64(right[2]*forward[0]) - float64(right[0]*forward[2]),
		float64(right[0]*forward[1]) - float64(right[1]*forward[0]),
	}
	base := c.base()
	corners := [][3]float64{base}
	if c.Radius > 0 || c.Height > 0 {
		corners = [][3]float64{along(base, right, -c.Radius), along(along(base, [3]float64{0, 1, 0}, c.Height), right, c.Radius)}
	}
	lo, hi := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range corners {
		d := sub(p, eye)
		z := dot(d, forward)
		if z <= tiny {
			return 0, true
		}
		x, y := 0.5+0.5*dot(d, right)/z, 0.5-0.5*dot(d, up)/z // tan of 45 degrees: the half view spans half the screen
		if flat {
			y = 0
		}
		lo, hi = [2]float64{smaller(lo[0], x), smaller(lo[1], y)}, [2]float64{larger(hi[0], x), larger(hi[1], y)}
	}
	gx := look[0] - larger(lo[0], smaller(hi[0], look[0]))
	gy := look[1] - larger(lo[1], smaller(hi[1], look[1]))
	return math.Sqrt(gx*gx+gy*gy) * math.Sqrt2, false
}
