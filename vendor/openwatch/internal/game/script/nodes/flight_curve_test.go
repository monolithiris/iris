// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

type slideWorld struct {
	runtime.BaseWorld
	position expr.Vec3
	slides   int
}

func (w *slideWorld) Stands(uint32) (expr.Vec3, bool) { return w.position, true }

func (w *slideWorld) Teleport(_ uint32, to expr.Vec3) bool {
	w.position = to
	return true
}

func (w *slideWorld) Slide(_ uint32, to expr.Vec3) bool {
	w.slides++
	w.position = to
	return true
}

func TestSimpleMoveToFollowsTheAuthoredCurveThroughOvershoot(t *testing.T) {
	t.Parallel()
	// Baptiste's 0x1762 n22 (uid 153), with the curve keys bracketing the halfway frame and its endpoints.
	const curve = `, "m_motionCurve": {"$": "STUAnimCurve", "m_compiled": {"$": "STUAnimCurveCompiled",
		"m_timeKeys": [-0.00070323487, 0.47916666, 0.6315175, 1], "m_valueKeys": [0, 1.05, 1.0431864, 1]}}`
	const target = `, "m_targetPos": {"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": 12, "Y": 4, "Z": 0}}`
	halfway := 2 + 10*(1.05+(1.0431864-1.05)*(0.5-0.47916666)/(0.6315175-0.47916666))
	for _, tc := range []struct {
		name, curve string
		wantHalfway float64
	}{
		{"compiled curve", curve, halfway},
		{"no curve", "", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &slideWorld{position: expr.Vec3{X: 2, Y: 4}}
			c, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateSimpleMoveTo", target+`, "m_duration": `+floatVar(0.75)+tc.curve))
			c.FrameMS = 125
			inst.State(0).Begin(0)
			for frame := 1; frame <= 3; frame++ {
				c.RunFrame(frame, nil)
			}
			if got := w.position; math.Abs(got.X-tc.wantHalfway) > 1e-6 || got.Y != 4 || got.Z != 0 {
				t.Errorf("halfway position = %v, want (%v, 4, 0)", got, tc.wantHalfway)
			}
			for frame := 4; frame <= 8; frame++ {
				c.RunFrame(frame, nil)
			}
			if got := w.position; got != (expr.Vec3{X: 12, Y: 4}) || w.slides != 6 {
				t.Fatalf("final position = %v after %d slides, want (12, 4, 0) in six slides", got, w.slides)
			}
		})
	}
}
