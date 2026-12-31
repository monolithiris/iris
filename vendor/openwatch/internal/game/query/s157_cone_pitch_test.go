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

// Catches: the ally searches of Nano Boost (0B9E n14), Repair Pack (0EDD n28) and Duplicate (19EB n27) taking their cone level
// (s157). Each sets m_conePitchUsesAimPitch (m_conePitchUsesAimPitch, config +0x218) with its yaw the asker's own and no pitch of its own; CODE,
// the shape subtracts the asker's aim pitch from the cone's elevation. Ana at
// the origin looks 40 degrees up through a 30 degree cone: an ally 10 m out on that line is in, one level 10 m ahead (40 degrees
// off the axis) is out; without the flag the cone stays level and the two swap. A downward look mirrors it.
func TestS157TheConeTakesTheAimPitchWhenAsked(t *testing.T) {
	t.Parallel()
	search := func(flag bool) string {
		f := ""
		if flag {
			f = `"m_conePitchUsesAimPitch": 1, `
		}
		return `{` + f + `"m_radius": {"$": "STUConfigVarFloat", "m_value": 40}, "m_coneWidthInDegrees": {"$": "STUConfigVarFloat", "m_value": 30}, ` +
			`"m_coneYawInDegrees": {"$": "STUConfigVarFloat", "m_value": 0}, "m_filter": {"$": "STUConfigVarFilter", "m_requiresRelativeBitmask": 1, "m_rejectRelativeBitmask": 4}}`
	}
	for _, look := range []float64{40, -40} {
		rad := look * math.Pi / 180
		onLine := [3]float64{0, 1.5 + 10*math.Sin(rad) - 1, 10 * math.Cos(rad)} // body centre on the aim line
		level := [3]float64{0, 0, 10}
		for _, c := range []struct {
			what   string
			at     [3]float64
			flag   bool
			wanted bool
		}{
			{"on the aim line, flag", onLine, true, true},
			{"level ahead, flag", level, true, false},
			{"on the aim line, no flag", onLine, false, false},
			{"level ahead, no flag", level, false, true},
		} {
			w := searchWorld()
			s := w.facts[searcher]
			s.Pitch = -look * s16Turn / 360 // down positive
			w.facts[searcher] = s
			f := w.facts[friend]
			f.Position = c.at
			w.facts[friend] = f
			w.candidates = []uint32{searcher, friend}
			a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
			got := slices.Equal(Search(w, searchObj(t, search(c.flag)), a), []uint32{friend})
			if got != c.wanted {
				t.Errorf("%s: %s: found %v, want %v", fmt.Sprintf("look %+.0f", look), c.what, got, c.wanted)
			}
		}
	}
}
