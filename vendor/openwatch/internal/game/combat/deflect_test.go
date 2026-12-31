// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a deflection box that takes a projectile its state's filter refuses by the definition's tags, and a box behind another
// taking the shot first (the reflection is the first box's).
func TestADeflectionTakesTheNearestBoxItsFilterAdmits(t *testing.T) {
	t.Parallel()
	const tag = guidname.TagUndeflectable
	refuses := nodes.DeflectFilter{None: []uint64{tag}}
	boxes := []nodes.DeflectBox{
		{Min: expr.Vec3{X: -1, Y: -1, Z: 2}, Max: expr.Vec3{X: 1, Y: 1, Z: 3}, Reflects: true},
		{Min: expr.Vec3{X: -1, Y: -1, Z: 5}, Max: expr.Vec3{X: 1, Y: 1, Z: 6}, Filter: refuses},
	}
	eye, forward := Vec{0, 0, 0}, Vec{0, 0, 1}
	box, share, ok := DeflectBoxAt(eye, forward, boxes, []uint64{tag}, Vec{0, 0, 10}, Vec{0, 0, 0})
	if !ok || !box.Reflects || share < 0.69 || share > 0.71 {
		t.Fatalf("a tagged shot met %+v at %v (%v), want the box its filter admits at 0.7", box, share, ok)
	}
	box, share, ok = DeflectBoxAt(eye, forward, boxes, nil, Vec{0, 0, 10}, Vec{0, 0, 0})
	if !ok || box.Reflects || share < 0.39 || share > 0.41 {
		t.Fatalf("an untagged shot met %+v at %v (%v), want the first box it meets at 0.4", box, share, ok)
	}
}

// Catches: a deflector taking a shot from outside its state's cone: Genji's 90 takes only
// what comes from the front half, D.Va's 180 takes it from every side.
func TestADeflectionTakesOnlyShotsFromInsideItsCone(t *testing.T) {
	t.Parallel()
	box := func(cone float64) []nodes.DeflectBox {
		return []nodes.DeflectBox{{Min: expr.Vec3{X: -2, Y: -2, Z: -2}, Max: expr.Vec3{X: 2, Y: 2, Z: 2}, Cone: cone}}
	}
	eye, forward := Vec{0, 0, 0}, Vec{0, 0, 1}
	for _, c := range []struct {
		name     string
		cone     float64
		from, to Vec
		want     bool
	}{
		{"front 90", 90, Vec{0, 0, 10}, Vec{0, 0, 0}, true},
		{"45 deg off 90", 90, Vec{7, 0, 7}, Vec{0, 0, 0}, true},
		{"100 deg off 90", 90, Vec{9.85, 0, -1.74}, Vec{0, 0, 0}, false},
		{"behind 90", 90, Vec{0, 0, -10}, Vec{0, 0, 0}, false},
		{"behind 180", 180, Vec{0, 0, -10}, Vec{0, 0, 0}, true},
	} {
		if _, _, ok := DeflectBoxAt(eye, forward, box(c.cone), nil, c.from, c.to); ok != c.want {
			t.Errorf("%s: taken %v, want %v", c.name, ok, c.want)
		}
	}
}

// wallAt is a map that is one wall across the z axis at z.
type wallAt float64

func (w wallAt) RayHit(origin, direction [3]float64, length float64, _ int, _ func(collision.TriInfo) bool) (float64, collision.TriInfo, bool) {
	if direction[2] == 0 {
		return 0, collision.TriInfo{}, false
	}
	t := (float64(w) - origin[2]) / direction[2]
	return t, collision.TriInfo{}, t >= 0 && t <= length
}

// Catches: a deflection taking a shot whose take point the map hides from the deflector (stock commit check: the state's
// m_lineOfSightFilter cast from the box space's origin to the take point must meet nothing): Genji's 10 m box reaches through a wall 5 m
// ahead, so a shot met past the wall flies on; with a clear line, or a state without the filter, it is taken.
func TestADeflectionTakesNothingTheMapHidesFromIt(t *testing.T) {
	t.Parallel()
	genji := func(sight bool) []nodes.DeflectBox {
		return []nodes.DeflectBox{{Min: expr.Vec3{X: -1.25, Y: -1, Z: 0}, Max: expr.Vec3{X: 1.25, Y: 1, Z: 10}, Cone: 90,
			Sight: sight, SightFilter: guidname.FilterDefaultShot}}
	}
	eye, forward := Vec{0, 0, 0}, Vec{0, 0, 1}
	from, to := Vec{0, 0, 20}, Vec{0, 0, 0}
	for _, c := range []struct {
		name  string
		sight bool
		world Collision
		want  bool
	}{
		{"wall between, sight cast", true, wallAt(5), false},
		{"clear line, sight cast", true, wallAt(-5), true},
		{"wall behind the take point", true, wallAt(12), true},
		{"wall between, no filter", false, wallAt(5), true},
	} {
		_, share, ok := DeflectBoxInSight(eye, forward, genji(c.sight), nil, from, to, DeflectSight{World: c.world})
		if ok != c.want {
			t.Errorf("%s: taken %v at %v, want %v", c.name, ok, share, c.want)
		}
	}
}
