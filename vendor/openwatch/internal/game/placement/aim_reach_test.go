// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import (
	"math"
	"testing"
)

// castLog is the plane y = 0 that records every sphere cast.
type castLog struct {
	flatScene
	casts []Cast
}

func (s *castLog) Sphere(c Cast) (Hit, bool) {
	s.casts = append(s.casts, c)
	return s.flatScene.Sphere(c)
}

// Catches: the finder casting a sphere before its tries and taking that hit's distance as the reach of the later steps. The
// client casts none there: the depth cap of is the field's reach (the 11th argument
// of, xmm15 of), so a view steeper than the depth cone casts the samples down the whole reach plus the lift.
func TestTheAimFinderCapsTheSampleDepthAtTheFieldsReach(t *testing.T) {
	t.Parallel()
	q := AimQuery{Eye: Vec{0, 5, 0}, View: Vec{0, -0.8, 0.6}, Reach: 30, Radius: 0.1, Lift: 0.5, Spacing: 1, DepthCone: 0.5,
		FitHeight: 1.5, FitWidth: 0.8, RaiseStep: 1}
	scene := &castLog{}
	if !FindAim(scene, q).Found {
		t.Fatal("no floor found")
	}
	first := scene.casts[0]
	if first.End != (Vec{0, -19, 18}) {
		t.Errorf("first sphere ends at %v, want the reach's end (0, -19, 18)", first.End)
	}
	if len(scene.casts) > 1 && scene.casts[1].Start == first.Start && scene.casts[1].End == first.End {
		t.Error("the eye's sphere is cast twice (a sphere before the tries)")
	}
	deepest := 0.0
	for _, c := range scene.casts {
		if c.Start[0] == c.End[0] && c.Start[2] == c.End[2] && c.End[1] < c.Start[1] {
			deepest = math.Max(deepest, float64(c.Start[1]-c.End[1]))
		}
	}
	if math.Abs(deepest-30.5) > 1e-3 {
		t.Errorf("the samples cast down %.3f m at most, want the reach 30 plus the lift 0.5", deepest)
	}
}

// Catches: the finder taking a floor above the aim's ceiling (m_useAltitudeFilter with m_rejectPointsAboveWorldY; graph B27 caps the slam at the
// owner's head), which the client refuses, after glorp-doom's targetFinder.sample.
func TestTheAimFinderRefusesAFloorAboveItsCeiling(t *testing.T) {
	t.Parallel()
	q := AimQuery{Eye: Vec{0, 5, 0}, View: Vec{0, -0.8, 0.6}, Reach: 30, Radius: 0.1, Lift: 0.5, Spacing: 1, DepthCone: 0.5,
		FitHeight: 1.5, FitWidth: 0.8, RaiseStep: 1, HasCeiling: true, Ceiling: -1}
	if FindAim(&flatScene{}, q).Found {
		t.Error("a floor at y 0 under a ceiling at y -1 is found")
	}
	q.Ceiling = 1
	if !FindAim(&flatScene{}, q).Found {
		t.Error("a floor at y 0 under a ceiling at y 1 is not found")
	}
}
