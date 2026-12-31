// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches (nl4 e2e census): STUConfigVarGetEntityForwardVector of a map point read null in Lucioball's mode graph
// (0F9D, of 8000009B): a point turned 90 degrees about +Y faces +X.
func TestTheModeWorldAnswersAPointsForwardAxis(t *testing.T) {
	t.Parallel()
	s := math.Sqrt(0.5)
	w := &World{dir: &directory{points: []Point{{Entity: 0x8000009B, Rotation: [4]float64{0, s, 0, s}}}}}
	v, ok := w.Fact(classForward, 0x8000009B, nil, nil)
	f, isVec := v.(expr.Vec3)
	if !ok || !isVec || math.Abs(f.X-1) > 1e-6 || math.Abs(f.Z) > 1e-6 {
		t.Errorf("forward axis = %v %v, want (1, 0, 0)", v, ok)
	}
}

// Catches (nl4 e2e census): STUConfigVarGetEntityPhysicsIsReady (always writes; true unless the model component's resource is
// pending) read null of Lucioball's ball (0F9D n404).
func TestTheBaseWorldAnswersTheModelTest(t *testing.T) {
	t.Parallel()
	if v := (&runtime.BaseWorld{}).Native(expr.Config{"$": runtime.ModelReadyClass}, nil); v != true {
		t.Errorf("model test = %v, want true", v)
	}
}
