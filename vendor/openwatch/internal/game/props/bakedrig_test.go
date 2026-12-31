// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"math"
	"testing"
)

// A bone hangs on the rig's parent, not the model's, and an aim cell is a sample of the pose by its list number: one clip is baked several times.
func TestBakedRigPosesOnItsOwnParents(t *testing.T) {
	sample := func(y0, y1 float32) []float32 {
		return []float32{0, 0, 0, 1, 0, y0, 0, 0, 0, 0, 1, 0, y1, 0}
	}
	stance := &BakedPose{Samples: 1, Data: sample(1, 0.5)}
	few := &BakedPose{Samples: 1, Data: sample(0, 0)}
	many := &BakedPose{Samples: 2, Data: append(sample(0, 0), sample(-0.25, 0)...)}
	r := &BakedRig{Bones: []uint32{2, 7}, Parents: []int{-1, 0}, List: []*BakedPose{stance, few, many}, Poses: map[uint64]*BakedPose{1: stance}}
	pose, ok := r.At(1, 0)
	if !ok {
		t.Fatal("no stance")
	}
	cell, ok := r.Cell(2, 1)
	if !ok {
		t.Fatal("no cell")
	}
	AddLocal(pose, cell)
	got, ok := r.HitVolumes([]HitVolume{{Bone: 7}}, pose)
	if !ok || len(got) != 1 || got[0].A[1] != 1.25 {
		t.Fatalf("volumes %+v ok %v, want the bone at height 1.25", got, ok)
	}
	if _, ok := r.HitVolumes([]HitVolume{{Bone: 9}}, pose); ok {
		t.Fatal("a volume on a bone the rig lacks must fall back to the model's skeleton")
	}
	if _, ok := r.Cell(1, 1); ok {
		t.Fatal("a cell past its pose's samples must not read")
	}
}

// Catches: a partition blend that takes the first child on every bone or on none, or that lets the chest lean with the hip: with an isolate
// weight the bone whose parent takes more of the first child keeps its own share of the turn it had in the model's frame.
func TestAPartitionBlendsBoneByBone(t *testing.T) {
	const s, c = 0.38268343, 0.9238795 // half of 45 degrees
	level := BonePose{Rotation: Quat{0, 0, 0, 1}, HasRotation: true, HasPosition: true}
	r := &BakedRig{Bones: []uint32{1, 2, 3, 4}, Parents: []int{-1, 0, 1, 2}}
	pose := func(isolate float32) []BonePose {
		on, under := []BonePose{level, level, level, level}, []BonePose{level, level, level, level}
		for b := range under {
			on[b].Position[1], under[b].Position[1] = 1, 0.5
		}
		under[0].Rotation = Quat{s, 0, 0, c} // the hip leans 45 degrees
		r.Partition(on, under, []float32{1, 1, 0.5, 0}, 1, 2, isolate)
		return on
	}
	for b, want := range []float32{0.5, 0.5, 0.75, 1} {
		if got := pose(0)[b].Position[1]; got != want {
			t.Errorf("bone %d at %v, want %v", b, got, want)
		}
	}
	lean := func(p []BonePose) float64 {
		q := r.world(p)[2].Q
		return 2 * math.Atan2(float64(q[0]), float64(q[3])) * 180 / math.Pi
	}
	if got := lean(pose(0)); math.Abs(got-45) > 0.1 {
		t.Errorf("without isolate the chest leans %.1f degrees, want the hip's 45", got)
	}
	if got := lean(pose(1)); math.Abs(got-22.5) > 0.1 {
		t.Errorf("isolated, the chest leans %.1f degrees, want half the hip's", got)
	}
}
