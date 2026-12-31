// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"io"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
	"openwatch/internal/logx"
)

// lateViewer is a fieldViewer whose client spawns when told to.
type lateViewer struct {
	fieldViewer
	spawned bool
}

func (v *lateViewer) Spawned() bool { return v.spawned }

func fieldCreates(updates []*world.EntityUpdate) int {
	n := 0
	for _, u := range updates {
		if u.Op == world.OpCreate && u.Entity >= FieldFirst && u.Entity < FieldFirst+FieldSpan {
			n++
		}
	}
	return n
}

// TestTheBioticFieldReachesItsOwnerInTheLandingTickAndALateViewerLater (s173): the field opens on the shooter's client in the
// tick its canister met the floor, placed there, though the canister's confirmation has not come yet (before, the owner's
// create waited for it, one round trip); a client that spawns while the field stands gets its create then (before: never);
// nobody gets it twice.
func TestTheBioticFieldReachesItsOwnerInTheLandingTickAndALateViewerLater(t *testing.T) {
	t.Parallel()
	owner, other := &fieldViewer{slot: 0}, &fieldViewer{slot: 1}
	late := &lateViewer{fieldViewer: fieldViewer{slot: 2}}
	p := &Projectiles{cfg: Config{
		Arena: fieldArena{[]Player{owner, other, late}},
		Log:   logx.New(io.Discard),
		Heal:  func(Player, Vec, float64, float64) {},
	}}
	shot := &Shot{Player: owner, Spawn: guidname.EntityField, Frame: 100, Bound: 600}
	p.FieldLanded(shot, Vec{4, 1, 5}, Vec{}, 102)
	if err := p.field(shot, 102); err != nil {
		t.Fatal(err)
	}
	if n := fieldCreates(owner.got); n != 1 {
		t.Fatalf("landing tick, canister not confirmed: the owner got %d field creates, want 1", n)
	}
	r, err := owner.got[0].Build(0)
	if err != nil {
		t.Fatal(err)
	}
	if r == nil {
		t.Fatal("no record")
	}
	if n := fieldCreates(other.got); n != 1 {
		t.Fatalf("landing tick: the other client got %d field creates, want 1", n)
	}
	if n := fieldCreates(late.got); n != 0 {
		t.Fatalf("a client not spawned got %d field creates", n)
	}
	late.spawned = true
	for tick := 103; tick < 110; tick++ {
		if err := p.field(shot, tick); err != nil {
			t.Fatal(err)
		}
	}
	shot.HasCreated, shot.Created = true, []uint32{0xA0000001}
	if err := p.field(shot, 110); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]*fieldViewer{"owner": owner, "other": other, "late": &late.fieldViewer} {
		if n := fieldCreates(v.got); n != 1 {
			t.Errorf("%s: %d field creates after the field stood 8 ticks, want 1", name, n)
		}
	}
}

// TestTheFieldStandsOnTheFloorsNormal (s173): 0x257 n4's landing spec orients its entity to the hit normal
// (m_orientToHitNormal), so the placed field's rotation turns its up (0, 1, 0) onto the floor's normal: upright on a level floor
// or with no normal, tilted on a slope.
func TestTheFieldStandsOnTheFloorsNormal(t *testing.T) {
	t.Parallel()
	rotate := func(q [4]float32, v [3]float64) [3]float64 {
		x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
		u := [3]float64{x, y, z}
		cross := func(a, b [3]float64) [3]float64 {
			return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
		}
		t1 := cross(u, v)
		t1 = [3]float64{2 * t1[0], 2 * t1[1], 2 * t1[2]}
		t2 := cross(u, t1)
		return [3]float64{v[0] + w*t1[0] + t2[0], v[1] + w*t1[1] + t2[1], v[2] + w*t1[2] + t2[2]}
	}
	s := math.Sqrt(0.5)
	for _, n := range [][3]float64{{}, {0, 1, 0}, {0.5, math.Sqrt(0.75), 0}, {0, s, -s}, {0.3, 0.9, 0.3}} {
		q := upRotation(n)
		want := n
		if want == ([3]float64{}) {
			want = [3]float64{0, 1, 0}
		}
		l := math.Sqrt(want[0]*want[0] + want[1]*want[1] + want[2]*want[2])
		got := rotate(q, [3]float64{0, 1, 0})
		for i := range got {
			if math.Abs(got[i]-want[i]/l) > 1e-5 {
				t.Fatalf("normal %v: rotation %v turns up to %v", n, q, got)
			}
		}
	}
	if r, err := FieldCreate(0, false, Vec{1, 2, 3}, Vec{0, s, -s}, nil)(0); err != nil || r == nil {
		t.Fatalf("the placed field's create: %v", err)
	}
}
