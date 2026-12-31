// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "testing"

type barredCaster struct {
	from, to [3]float32
	answer   bool
}

func (*barredCaster) Cast(from, to [3]float32) (hit, normal [3]float32, blocked bool) { return }
func (c *barredCaster) Barred(from, to [3]float32) bool {
	c.from, c.to = from, to
	return c.answer
}

// plainCaster has no query.
type plainCaster struct{}

func (plainCaster) Cast(from, to [3]float32) (hit, normal [3]float32, blocked bool) { return }

// Catches: a ledge over a damage area offered to the hook. The client's candidates ask from a point out along the
// face's normal by voxel x 4 x sqrt 2, 20 m down, and drop the candidate when barred.
func TestALedgeOverABarredWayIsDropped(t *testing.T) {
	t.Parallel()
	c := &barredCaster{answer: true}
	if !ledgeBarred(c, v3{1, 5, 2}, v3{1, 0, 0}, 0.25) {
		t.Fatal("a barred way keeps the candidate")
	}
	voxel := float32(0.25)
	want := 1 + voxel*4*1.4142135
	if c.from != (v3{want, 5, 2}) || c.to != (v3{want, -15, 2}) {
		t.Errorf("asked %v..%v, want x %v from 5 to -15", c.from, c.to, want)
	}
	c.answer = false
	if ledgeBarred(c, v3{1, 5, 2}, v3{1, 0, 0}, 0.25) {
		t.Error("a free way drops the candidate")
	}
	if ledgeBarred(plainCaster{}, v3{1, 5, 2}, v3{1, 0, 0}, 0.25) {
		t.Error("a Caster with no query drops the candidate")
	}
}
