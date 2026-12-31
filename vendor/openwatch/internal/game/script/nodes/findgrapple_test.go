// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// grappleWorld answers the searches with no ledge until its found-th, and keeps the queries.
type grappleWorld struct {
	runtime.BaseWorld
	found   int
	queries []nodes.GrappleQuery
}

func (w *grappleWorld) FindGrapple(q nodes.GrappleQuery) (nodes.GrappleFound, bool) {
	w.queries = append(w.queries, q)
	if len(w.queries) < w.found {
		return nodes.GrappleFound{}, false
	}
	return nodes.GrappleFound{Hang: expr.Vec3{X: 1}, Ledge: expr.Vec3{X: 2}, Attach: expr.Vec3{X: 3}}, true
}

// The Sniper's 0x142C n39 (DATA: angle 45, range 35, bias 2.5, recheck 0.33, two sphere constraints): its begin searches with the
// angle in radians (x 0.017453292) and the constraints; finding nothing it searches again max(0.05, 0.33) s later
// , and on a ledge writes m_hangPos, m_ledgePos and m_attachPos (the finder's fourth, fifth and
// third outputs) and finishes.
func TestTheFindGrappleStateSearchesAgainUntilItFindsALedge(t *testing.T) {
	t.Parallel()
	w := &grappleWorld{found: 2}
	fields := `, "m_findLedgeAngleDegrees": ` + intVar(45) + `, "m_findLedgeRange": ` + intVar(35) +
		`, "m_findLedgeVerticalBias": {"$": "STUConfigVarFloat", "m_value": 2.5}, "m_recheckPeriod": {"$": "STUConfigVarFloat", "m_value": 0.33}` +
		`, "m_checkKillVolumes": ` + boolVar(1) + `, "m_checkMarkupConstraints": ` + boolVar(1) +
		`, "m_constraints": [{"$": "STUStatescriptFindGrappleSphereConstraint", "m_acceptInsideRadius": ` + boolVar(0) + `, "m_radius": ` + intVar(5) + `},` +
		` {"$": "STUStatescriptFindGrappleSphereConstraint", "m_acceptInsideRadius": ` + boolVar(1) + `, "m_radius": ` + intVar(40) + `}]` +
		`, "m_hangPos": ` + dynamicVar(1220) + `, "m_ledgePos": ` + dynamicVar(431) + `, "m_attachPos": ` + dynamicVar(14298)
	c, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateFindGrapple", fields))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if len(w.queries) != 1 {
		t.Fatalf("%d searches at the begin, want 1", len(w.queries))
	}
	q := w.queries[0]
	if q.Range != 35 || float32(q.Angle) != float32(45)*0.017453292 || q.Bias != 2.5 || !q.KillVolumes || !q.Markup ||
		len(q.Spheres) != 2 || q.Spheres[0].Inside || q.Spheres[0].Radius != 5 || !q.Spheres[1].Inside || q.Spheres[1].Radius != 40 {
		t.Fatalf("the search asked %+v", q)
	}
	frames := 1
	for len(w.queries) < 2 && frames < 100 {
		frames++
		c.RunFrame(frames, nil)
	}
	if len(w.queries) != 2 {
		t.Fatalf("%d searches after %d frames, want a second", len(w.queries), frames)
	}
	if ms := frames * c.FrameMS; ms < 330 || ms > 330+2*c.FrameMS {
		t.Errorf("the second search came %d ms on, want 330 (the recheck period)", ms)
	}
	for id, want := range map[int]float64{1220: 1, 431: 2, 14298: 3} {
		if v, _ := varOf(inst, id).(expr.Vec3); v.X != want {
			t.Errorf("#%d is %v, want x %v", id, varOf(inst, id), want)
		}
	}
	if inst.State(0).Active {
		t.Error("the state is still on after it found a ledge")
	}
}
