// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

// BakedRig is a blend-tree set's gameplay skeleton and baked poses (the set's m_gamedataGlobal): what the client's hit pass poses a body with.
// CODE: runs the pose program, whose samples come from the baked poses, and composes them down the rig's own
// parents ([+0x18], signed bytes). MEASURED: Mei's baked stance, aim grid cell and delta over this hierarchy give each of her 19 rig bones
// within 1 mm of the client's, her gun's bone 0x109 too, which sits 7.8 cm off under the model's own skeleton (a rig parent need not be the
// model's), and the rig's root is the identity in every pose, so the hit shapes carry no root turn.
type BakedRig struct {
	Bones   []uint32
	Parents []int
	List    []*BakedPose          // in the record's order, an aim node's source indexing it
	Poses   map[uint64]*BakedPose // by clip GUID, of a clip baked more than once the one with the most samples
}

// BakedPose is a clip's samples: sample k is the clip at k/(Samples-1) of its length, each bone's rotation (x, y, z, w) and position (x, y, z).
type BakedPose struct {
	Samples int
	Seconds float64
	Data    []float32
}

const bakedBoneFloats = 7

// local is a bone's rotation and position in a sample.
func (p *BakedPose) local(sample, bone, bones int) BonePose {
	v := p.Data[(sample*bones+bone)*bakedBoneFloats:]
	return BonePose{Rotation: Quat{v[0], v[1], v[2], v[3]}, HasRotation: true, Position: Vec{v[4], v[5], v[6]}, HasPosition: true}
}

// At is a pose of the rig's bones at seconds into its clip: the samples either side, blended as PoseAt; false for a clip the rig has no pose of.
func (r *BakedRig) At(clip uint64, seconds float64) ([]BonePose, bool) {
	p := r.Poses[clip]
	if p == nil || p.Samples < 1 {
		return nil, false
	}
	at := 0.0
	if p.Samples > 1 && p.Seconds > 0 {
		at = min(max(seconds/p.Seconds, 0), 1) * float64(p.Samples-1)
	}
	lo := int(at)
	hi := min(lo+1, p.Samples-1)
	share := float32(at - float64(lo))
	out := make([]BonePose, len(r.Bones))
	for b := range out {
		out[b] = p.local(lo, b, len(r.Bones))
		if share != 0 {
			out[b] = BlendPose(out[b], p.local(hi, b, len(r.Bones)), share)
		}
	}
	return out, true
}

// Cell is a sample of a baked pose by their numbers, an aim grid's cell; false for one the rig does not hold.
func (r *BakedRig) Cell(pose, cell int) ([]BonePose, bool) {
	if pose < 0 || pose >= len(r.List) {
		return nil, false
	}
	p := r.List[pose]
	if p == nil || cell < 0 || cell >= p.Samples {
		return nil, false
	}
	out := make([]BonePose, len(r.Bones))
	for b := range out {
		out[b] = p.local(cell, b, len(r.Bones))
	}
	return out, true
}

// AddLocal adds an additive pose to a pose of the same rig, each bone as Add.
func AddLocal(base, add []BonePose) {
	for b := range base {
		base[b] = Add(base[b], add[b])
	}
}

// Partition lays under over the pose as the client's partition blend does (op 5 kind 2): bones before first take under's,
// those to last a share of it by weights, the rest stay. Then each blended bone whose parent took a larger share turns back towards the
// turn it had in the model's frame, by its remaining share times isolate, so a leaning crouched hip does not lean the chest.
func (r *BakedRig) Partition(pose, under []BonePose, weights []float32, first, last int, isolate float32) {
	last = min(last, len(weights)-1, len(pose)-1, len(under)-1)
	before := r.world(pose)
	for b := 0; b <= last; b++ {
		if b < first {
			pose[b] = under[b]
		} else {
			pose[b] = BlendPose(pose[b], under[b], weights[b])
		}
	}
	const least, step = 0.004, 0.00011920929
	if isolate < least {
		return
	}
	turns := make([]Quat, last+1)
	for b := range turns {
		parent := r.Parents[b]
		if parent < 0 {
			turns[b] = pose[b].Rotation
			continue
		}
		up := turns[parent]
		if keep := 1 - weights[b]; b >= first && keep < 1 && 1-weights[parent] < keep-step && keep*isolate >= least {
			held := pose[b]
			held.Rotation = multiply(Quat{-up[0], -up[1], -up[2], up[3]}, before[b].Q)
			pose[b] = BlendPose(pose[b], held, keep*isolate)
		}
		turns[b] = multiply(up, pose[b].Rotation)
	}
}

// Frames are the rig's bones under the pose in the model's frame, by bone number.
func (r *BakedRig) Frames(pose []BonePose) map[uint32]Frame {
	frames := make(map[uint32]Frame, len(r.Bones))
	for b, f := range r.world(pose) {
		frames[r.Bones[b]] = f
	}
	return frames
}

// world is the frame of each posed bone in the model's frame, by its place in the rig.
func (r *BakedRig) world(pose []BonePose) []Frame {
	world := make([]Frame, len(r.Bones))
	for b, p := range pose {
		f := Frame{p.Position, p.Rotation}
		if parent := r.Parents[b]; parent >= 0 {
			up := world[parent]
			f = Frame{moved(p.Position, up), multiply(up.Q, p.Rotation)}
		}
		world[b] = f
	}
	return world[:len(pose)]
}

// placeOf is the place of a bone in the rig among the first posed: the last one of the number, as Frames keeps it; -1 for none.
func (r *BakedRig) placeOf(bone uint32, posed int) int {
	b := posed - 1
	for b >= 0 && r.Bones[b] != bone {
		b--
	}
	return b
}

// HitVolumes are the hit volumes posed on the rig; false when a volume hangs on a bone the rig does not have.
func (r *BakedRig) HitVolumes(local []HitVolume, pose []BonePose) ([]HitVolume, bool) {
	world := r.world(pose)
	out := make([]HitVolume, 0, len(local))
	for _, v := range local {
		b := r.placeOf(v.Bone, len(world))
		if b < 0 {
			return nil, false
		}
		out = append(out, placedVolume(v, world[b]))
	}
	return out, true
}
