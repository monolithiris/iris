// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import "testing"

// flatScene is the plane y = 0, nothing else.
type flatScene struct{ last Cast }

func (flatScene) Ray(Cast) (Hit, bool) { return Hit{}, false }
func (flatScene) Capsule(Cast) bool    { return false }
func (s *flatScene) Sphere(c Cast) (Hit, bool) {
	if s.last.Radius == 0 {
		s.last = c
	}
	if c.Start[1] <= 0 || c.End[1] > 0 {
		return Hit{}, false
	}
	t := c.Start[1] / (c.Start[1] - c.End[1])
	at := Vec{c.Start[0] + (c.End[0]-c.Start[0])*t, 0, c.Start[2] + (c.End[2]-c.Start[2])*t}
	return Hit{Point: at, Normal: Vec{0, 1, 0}, Fraction: t}, true
}

func barredQuery() AimQuery {
	return AimQuery{Eye: Vec{0, 5, 0}, View: Vec{0, -0.6, 0.8}, Reach: 30, Radius: 0.1, Lift: 0.5, Spacing: 1, DepthCone: 0.5,
		FitHeight: 1.5, FitWidth: 0.8, RaiseStep: 1}
}

// Catches: the finder without the client's query (gap-placement-aim). A floor in a barred place is none,
// and the first segment stops where it is barred, before the first sphere.
func TestTheAimRefusesAFloorInABarredPlaceAndStopsAtOne(t *testing.T) {
	t.Parallel()
	free := FindAim(&flatScene{}, barredQuery())
	if !free.Found {
		t.Fatal("the plain floor gives no aim")
	}
	q := barredQuery()
	q.Barred = func(from, to [3]float64) ([3]float64, bool) { return to, from == to && from[1] < 0.1 }
	if got := FindAim(&flatScene{}, q); got.Found {
		t.Errorf("a floor in a barred place was found at %v", got.Point)
	}
	q = barredQuery()
	stop := [3]float64{0, 2, 4}
	q.Barred = func(from, to [3]float64) ([3]float64, bool) { return stop, from != to }
	scene := &flatScene{}
	FindAim(scene, q)
	if scene.last.End != (Vec{0, 2, 4}) {
		t.Errorf("the first sphere went to %v, want the barred point %v", scene.last.End, stop)
	}
}
