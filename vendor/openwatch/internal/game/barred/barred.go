// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package barred is the client's query: whether a segment reaches what a body may not go to. Its only callers in the
// client are the evaluator of STUConfigVarIsAboveKillVolume, the top-down view's step, the ledge finder's candidates
// , the placement aim's first segment and its samples. It is not a ground test: a hit on plain
// ground answers false.
package barred

// Category is the category of the query's cast, both team proxies; 0x1081 is
// what the cast includes among the client's shapes, a bit space the server's triangle masks do not have.
const Category = 0x18

// Height is the map record's height when the map gives none, under which every point is barred: +0x114 of the record
// (world +0x458), tested and, is -10000 from its constructor. The map's load copies
// the record from its map asset (type 002, the handle at +0x18) at +0xF0, so each map's
// height is the float at +0x204 of its 002 asset (graph.Store.BarredHeight: -10 on the Practice Range, -100 on Ilios, -12 on
// Volskaya and Lijiang).
const Height = -10000.0

// Areas is the highest point at which a segment enters a damage area the query counts (the entities with class 0x6E7ED1C2 (STUECDamageAreaInstanceData) whose
// byte +0x1C is set, the area's shape test is); false when it enters none.
type Areas func(from, to [3]float64) ([3]float64, bool)

// Cast is the first ground from one point to another, for the query's cast argument; false for none.
type Cast func(from, to [3]float64) ([3]float64, bool)

// Query answers from..to under the map's height (Height when it gives none), the segment shortened by cast's ground when cast
// is set. out is what the client writes to its out argument: where the way ends, the highest entry when barred.
func Query(height float64, areas Areas, cast Cast, from, to [3]float64) (out [3]float64, barred bool) {
	end := to
	if cast != nil {
		if hit, ok := cast(from, to); ok {
			end = hit
		}
	}
	out = end
	if from[1] < height {
		return from, true
	}
	if end[1] < height {
		if d := end[1] - from[1]; d != 0 {
			t := (height - from[1]) / d
			out = [3]float64{from[0] + (end[0]-from[0])*t, height, from[2] + (end[2]-from[2])*t}
		}
		return out, true
	}
	if areas == nil {
		return out, false
	}
	at, entered := areas(from, end)
	if entered && at[1] > out[1] {
		out = at
	}
	return out, entered
}
