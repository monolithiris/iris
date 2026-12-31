// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// planes is a scene of the floor y = 0 and the wall x = wall (facing -x): rays meet whichever comes first, spheres land on
// the floor, capsules meet nothing.
type planes struct{ wall float32 }

func (s planes) Ray(c Cast) (Hit, bool) {
	d := sub(c.End, c.Start)
	best, hit := float32(2), Hit{}
	if d[1] < 0 && c.Start[1] >= 0 {
		if f := c.Start[1] / -d[1]; f <= 1 {
			best, hit = f, Hit{Point: madd(f, d, c.Start), Normal: Vec{0, 1, 0}, Fraction: f}
		}
	}
	if d[0] > 0 && c.Start[0] <= s.wall {
		if f := (s.wall - c.Start[0]) / d[0]; f <= 1 && f < best {
			best, hit = f, Hit{Point: madd(f, d, c.Start), Normal: Vec{-1, 0, 0}, Fraction: f, NotWalkable: true}
		}
	}
	return hit, best <= 1
}

func (s planes) Sphere(c Cast) (Hit, bool) {
	if c.Start[1]-c.Radius >= 0 && c.End[1]-c.Radius <= 0 {
		return Hit{Point: Vec{c.Start[0], 0, c.Start[2]}, Normal: Vec{0, 1, 0}}, true
	}
	return Hit{}, false
}

func (planes) Capsule(Cast) bool { return false }

func previewQuery() Query {
	return Query{
		Origin: Vec{0, 1, 0}, Dir: Vec{0, -1, 0}, Ref: Vec{0, 0, 1}, Length: 3,
		SideSpacing: 0.1, Up: Vec{0, 1, 0}, SlopeDegrees: 10, SideDegrees: 10, StepHeight: 0.05,
		FootingDiameter: 0.1, FootingSpacing: 0.2, FootingUp: 0.1, FootingDown: 0.2,
	}
}

// The preview cast moves the result to its own hit on the floor; the verdict stays the search's.
func TestThePreviewCastsFloorHitIsThePosition(t *testing.T) {
	q := previewQuery()
	q.HasPreview, q.PreviewOrigin, q.PreviewDir, q.PreviewLength = true, Vec{2, 1, 3}, Vec{0, -1, 0}, 3
	a := Compute(planes{wall: 100}, q, Sight{})
	if !a.Valid || !a.Hit {
		t.Fatalf("answer %+v, want valid and hit", a)
	}
	if a.Position != (Vec{2, 0, 3}) || a.First != (Vec{2, 0, 3}) ||
		!cmp.Equal(a.Normal, Vec{0, 1, 0}, cmpopts.EquateApprox(1.0/(1<<22), 0)) { // 1/(1<<22)=2^-22=2 float32 ULPs at |x|~1
		t.Fatalf("position %v first %v normal %v, want the preview's floor point (2,0,3), normal up", a.Position, a.First, a.Normal)
	}
	q.HasPreview = false
	if a := Compute(planes{wall: 100}, q, Sight{}); a.Position != (Vec{0, 0, 0}) {
		t.Fatalf("without the preview the position is %v, want the search's (0,0,0)", a.Position)
	}
}

// A preview ray that misses keeps the search's position but gives its end as the first point; one that meets a wall past
// the slope limit keeps the search's position and still sets the hit byte.
func TestAFailedPreviewKeepsTheSearchsPosition(t *testing.T) {
	q := previewQuery()
	q.HasPreview, q.PreviewOrigin, q.PreviewDir, q.PreviewLength = true, Vec{0, 1, 0}, Vec{0, 1, 0}, 2
	a := Compute(planes{wall: 100}, q, Sight{})
	if !a.Valid || a.Position != (Vec{0, 0, 0}) || a.First != (Vec{0, 3, 0}) {
		t.Fatalf("missing preview: %+v, want valid, position (0,0,0), first (0,3,0)", a)
	}
	q.PreviewDir = Vec{1, 0, 0}
	a = Compute(planes{wall: 1}, q, Sight{})
	if !a.Valid || !a.Hit || a.Position != (Vec{0, 0, 0}) || a.First != (Vec{1, 1, 0}) {
		t.Fatalf("wall preview: %+v, want valid, hit, position (0,0,0), first on the wall (1,1,0)", a)
	}
}
