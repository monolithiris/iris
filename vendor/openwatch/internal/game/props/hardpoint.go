// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"math"
	"sort"
)

// Hardpoints: where a model's named points are, as the client's model component places them.
//
// A model (a 00D resource, the STUModel an entity's model component names in m_model) is a chunked file whose MSTU chunk holds
// the nodes of its skeleton as structured instances: bones (STUModelJoint, ids 0x0880_0000_0000_0000 | number) and hardpoints
// (STUModelHardPoint, ids 0x0DC0_0000_0000_0000 | number). A bone and a hardpoint of the same number are different nodes (a hardpoint
// 0x55 hangs on the bone 0x90, the bone 0x55 is in the arm), so the nodes are kept by the whole 64-bit id. A node has
// {m_nameId id, m_parentNameId parent (always a bone), m_position translation, m_rotation rotation}, local to its parent, and a
// missing translation or rotation is zero or the identity. The chain of locals up to the root is the node's place in the model
// (the bind pose), in the model's metres with y up; the entity's feet and yaw put the model in the world.
//
// An animation (a 006 resource, file GUID 0x0A00 followed by its low 48 bits) replaces the locals of the bones it has tracks for
// (Clip.PoseAt), the same node chain then gives the animated place. Which clip is playing at a moment is the animation graph of
// the entity (alias -> blend tree -> clip, with IK and aim layers), which is not read here: the caller names the clip and the time.
const (
	// BoneKind and HardpointKind are the top 16 bits of a node's id: the id's kind.
	BoneKind      = 0x0880
	HardpointKind = 0x0DC0
)

// SkeletonNode is a node of a skeleton: its translation and rotation local to its parent (a bone, by its whole id).
type SkeletonNode struct {
	T         Vec
	Q         Quat
	Parent    uint64
	HasParent bool
}

// Skeleton is the nodes of a model by id.
type Skeleton struct {
	nodes map[uint64]SkeletonNode
}

// NewSkeleton is a skeleton of the nodes given (by whole id), as ReadSkeleton reads them from a model file and the graph data
// keeps them (graphmap's skeletons section).
func NewSkeleton(nodes map[uint64]SkeletonNode) *Skeleton { return &Skeleton{nodes: nodes} }

// Node is a node of the skeleton, local to its parent; false for one the model does not have.
func (s *Skeleton) Node(id uint64) (SkeletonNode, bool) { n, ok := s.nodes[id]; return n, ok }

// ReadSkeleton reads the nodes of a chunked model file: the hardpoints its MSTU chunk holds and the bones of its skeleton chunk
// (mskl, readBindPose), or of the MSTU chunk for a model without one.
func ReadSkeleton(data []byte) (sk *Skeleton, err error) {
	defer catch(&err)
	sk = &Skeleton{nodes: map[uint64]SkeletonNode{}}
	parts := chunks(data)
	if payload := parts["MSTU"]; len(payload) >= 16 {
		offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
		s := newStructured(clip(payload, offset, offset+size))
		for instance, kind := range s.hashes {
			if kind != classBone && kind != classHardpoint {
				continue
			}
			fields := s.fields[instance]
			ident := s.raw(fields, fieldNodeID)
			if len(ident) < 8 {
				continue
			}
			n := SkeletonNode{T: vector(s.raw(fields, fieldTranslation)), Q: Quat{0, 0, 0, 1}}
			if rot := s.raw(fields, fieldRotation); len(rot) >= 16 {
				n.Q = Quat{f32at(rot, 0), f32at(rot, 4), f32at(rot, 8), f32at(rot, 12)}
			}
			// A parent is always a bone: its whole id where the field holds eight bytes, its number where it holds four.
			switch parent := s.raw(fields, fieldParent); {
			case len(parent) >= 8:
				n.Parent, n.HasParent = binary.LittleEndian.Uint64(parent), true
			case len(parent) >= 4:
				n.Parent, n.HasParent = BoneKind<<48|uint64(binary.LittleEndian.Uint32(parent)), true
			}
			sk.nodes[binary.LittleEndian.Uint64(ident)] = n
		}
	}
	// The skeleton chunk's bones take the place of the MSTU chunk's: a training bot's model (0x312E) holds its bones in MSTU with
	// their locals and no parents, so only the skeleton chunk chains them (a hero's, 0x11F, holds both, and they agree).
	if skel := parts["mskl"]; skel != nil {
		for id, n := range readBindPose(skel) {
			sk.nodes[id] = n
		}
	}
	return sk, nil
}

// readBindPose is the bones of a skeleton chunk as nodes local to their parents. The
// chunk's header is eleven offsets (the hierarchy at +0, the model-space bind pose at +24, the bone numbers at +48), an i32 and
// the bone count at +92. A bone's hierarchy entry is 6 bytes with its parent's index (i16, -1 for the root) at +4; its bind
// pose is 48 bytes: a rotation (xyzw), a scale and, at +32, a translation, in the model's frame (Gibraltar's
// tools/modelhits_1.74.py reads the same). The local place is the bone's bind pose in its parent's frame; every bone of the
// install's character models has a scale of 1 (a bone's scale is not kept).
func readBindPose(skel []byte) map[uint64]SkeletonNode {
	if len(skel) < 94 {
		return nil
	}
	hierarchy, bind, numbers := i32(skel, 0), i32(skel, 24), i32(skel, 48)
	count := int(binary.LittleEndian.Uint16(skel[92:]))
	type world struct {
		q      Quat
		t      Vec
		parent int
		id     uint32
	}
	bones := make([]world, count)
	for i := range bones {
		at := bind + 48*i
		bones[i] = world{
			q:      Quat{f32at(skel, at), f32at(skel, at+4), f32at(skel, at+8), f32at(skel, at+12)},
			t:      Vec{f32at(skel, at+32), f32at(skel, at+36), f32at(skel, at+40)},
			parent: int(int16(binary.LittleEndian.Uint16(clip(skel, hierarchy+6*i+4, hierarchy+6*i+6)))),
			id:     u32(skel, numbers+4*i),
		}
	}
	out := make(map[uint64]SkeletonNode, count)
	for _, b := range bones {
		n := SkeletonNode{T: b.t, Q: b.q}
		if b.parent >= 0 && b.parent < count {
			p := bones[b.parent]
			inverse := Quat{-p.q[0], -p.q[1], -p.q[2], p.q[3]}
			n.T = rotate32(inverse, Vec{b.t[0] - p.t[0], b.t[1] - p.t[1], b.t[2] - p.t[2]})
			n.Q = multiply(inverse, b.q)
			n.Parent, n.HasParent = BoneKind<<48|uint64(p.id), true
		}
		out[BoneKind<<48|uint64(b.id)] = n
	}
	return out
}

// Has reports whether the model has the node.
func (s *Skeleton) Has(id uint64) bool { _, ok := s.nodes[id]; return ok }

// IDs are the model's node ids, ascending.
func (s *Skeleton) IDs() []uint64 {
	out := make([]uint64, 0, len(s.nodes))
	for id := range s.nodes {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Place is the node's place in the model: translation and rotation with every parent applied. A pose (a clip's bones by bone
// number, may be nil) replaces the locals of the bones it has tracks for. ok is false for a node the model does not have or a
// chain that loops. A bare node number (no kind in the top 16 bits, as a hard point's 0x8C) names the model's hard point of that
// number, else its bone of that number (hk10: Reinhardt's barrier hard point 0x8C is the node 0x0DC000000000008C).
func (s *Skeleton) Place(id uint64, pose map[uint32]BonePose) (Frame, bool) {
	translation, rotation := Vec{}, Quat{0, 0, 0, 1}
	if id>>48 == 0 {
		if _, ok := s.nodes[HardpointKind<<48|id]; ok {
			id = HardpointKind<<48 | id
		} else {
			id = BoneKind<<48 | id
		}
	}
	seen := map[uint64]bool{}
	for {
		n, ok := s.nodes[id]
		if !ok || seen[id] {
			return Frame{}, false
		}
		seen[id] = true
		if p, posed := pose[uint32(id)]; posed && id>>48 == BoneKind {
			if p.HasPosition {
				n.T = p.Position
			}
			if p.HasRotation {
				n.Q = p.Rotation
			}
		}
		turned := rotate32(n.Q, translation)
		translation = Vec{turned[0] + n.T[0], turned[1] + n.T[1], turned[2] + n.T[2]}
		rotation = multiply(n.Q, rotation)
		if !n.HasParent {
			return Frame{translation, rotation}, true
		}
		id = n.Parent
	}
}

// PlaceOn is Place with the first bone of the node's chain that the rig has taken whole from there under the pose (BakedRig.Frames),
// the nodes under it as the model has them; false as Place, or when the rig has no bone of the chain.
func (s *Skeleton) PlaceOn(id uint64, rig *BakedRig, pose []BonePose) (Frame, bool) {
	world := rig.world(pose)
	translation, rotation := Vec{}, Quat{0, 0, 0, 1}
	if id>>48 == 0 {
		if _, ok := s.nodes[HardpointKind<<48|id]; ok {
			id = HardpointKind<<48 | id
		} else {
			id = BoneKind<<48 | id
		}
	}
	for range len(s.nodes) { // a chain longer than that goes round
		n, ok := s.nodes[id]
		if !ok {
			break
		}
		if b := rig.placeOf(uint32(id), len(world)); b >= 0 && id>>48 == BoneKind {
			f := world[b]
			return Frame{moved(translation, f), multiply(f.Q, rotation)}, true
		}
		turned := rotate32(n.Q, translation)
		translation = Vec{turned[0] + n.T[0], turned[1] + n.T[1], turned[2] + n.T[2]}
		rotation = multiply(n.Q, rotation)
		if !n.HasParent {
			break
		}
		id = n.Parent
	}
	return Frame{}, false
}

// multiply is the quaternion product a*b (xyzw): b first, then a.
func multiply(a, b Quat) Quat {
	return Quat{
		a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1],
		a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3],
		a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2],
	}
}

// Hardpoint is where a hardpoint is in the model (position) and which way it points (forward: the node's +z axis, the frame the
// client takes a cast's direction from is HYPOTHESIS), under the pose.
func (s *Skeleton) Hardpoint(id uint64, pose map[uint32]BonePose) (position, forward Vec, ok bool) {
	f, ok := s.Place(id, pose)
	if !ok {
		return
	}
	return f.T, rotate32(f.Q, Vec{0, 0, 1}), true
}

// Clip is an animation: per bone the key frames of a position track (three float32
// each) and a rotation track (six bytes each, a quaternion without its largest component).
type Clip struct {
	Word     uint16  // the header's first word
	Duration float64 // seconds
	FPS      float64
	Frames   int
	bones    []clipBone
}

type clipBone struct {
	number    uint32
	positions []clipKey[Vec]
	rotations []clipKey[Quat]
}

type clipKey[T any] struct {
	frame int
	value T
}

// ReadClip reads an animation file.
func ReadClip(data []byte) (c *Clip, err error) {
	defer catch(&err)
	if len(data) < 80 {
		fail("short animation")
	}
	bones := int(binary.LittleEndian.Uint16(data[2:]))
	c = &Clip{
		Word:     binary.LittleEndian.Uint16(data),
		Frames:   i32(data, 12),
		Duration: float64(f32at(data, 16)),
		FPS:      float64(f32at(data, 24)),
	}
	list := int(binary.LittleEndian.Uint64(data[48:]))
	info := int(binary.LittleEndian.Uint64(data[72:]))
	for k := 0; k < bones; k++ {
		at := info + 32*k
		if at+32 > len(data) {
			fail("animation info past the data")
		}
		positions := int(binary.LittleEndian.Uint16(data[at+2:]))
		rotations := int(binary.LittleEndian.Uint16(data[at+4:]))
		// Offsets are in 4-byte words from the start of the bone's info: the position frame indices, the rotation frame
		// indices, then the position keys and the rotation keys.
		positionIndices, rotationIndices := 4*i32(data, at+12), 4*i32(data, at+16)
		positionData, rotationData := 4*i32(data, at+24), 4*i32(data, at+28)
		b := clipBone{number: uint32(i32(data, list+4*k))}
		// A frame index is one byte when the clip has at most 255 frames (its seconds times its rate, plus one), else two, as
		// 's teAnimation reads it (InfoTableSize). The gap between the index lists does not tell: Lijiang's spawn door
		// opening 0x3835 (0.333 s at 30 per second) keeps its leaf's 10 one-byte rotation indices in a gap of 20 bytes or more.
		widthP, widthR := 1, 1
		if frames := int(float32(c.FPS)*float32(c.Duration)) + 1; frames > 255 {
			widthP, widthR = 2, 2
		}
		index := func(from, width, key, count int) int {
			if from == 0 || count == 0 {
				return key
			}
			p := at + from + width*key
			if p+width > len(data) {
				fail("animation index past the data")
			}
			if width == 2 {
				return int(binary.LittleEndian.Uint16(data[p:]))
			}
			return int(data[p])
		}
		for key := 0; key < positions; key++ {
			p := at + positionData + 12*key
			if p+12 > len(data) {
				fail("animation key past the data")
			}
			b.positions = append(b.positions, clipKey[Vec]{index(positionIndices, widthP, key, positions), vector(data[p : p+12])})
		}
		for key := 0; key < rotations; key++ {
			p := at + rotationData + 6*key
			if p+6 > len(data) {
				fail("animation key past the data")
			}
			a, b2, c2 := binary.LittleEndian.Uint16(data[p:]), binary.LittleEndian.Uint16(data[p+2:]), binary.LittleEndian.Uint16(data[p+4:])
			b.rotations = append(b.rotations, clipKey[Quat]{index(rotationIndices, widthR, key, rotations), unpackRotation(a, b2, c2)})
		}
		c.bones = append(c.bones, b)
	}
	return c, nil
}

// unpackRotation is a rotation key: 48 bits, a quaternion without its largest component. The top bit of the first and of the
// second word give the index of the dropped component (2 * bit 31 + bit 15); the other three follow in order: 15 bits, 15 bits,
// 16 bits, each centred on half its range (0x4000, 0x4000, 0x8000 read as exactly 0) and scaled so the full range spans
// [-1/sqrt 2, 1/sqrt 2): sqrt 2 * (v - 0x4000) / 0x8000 and sqrt 2 * (v - 0x8000) / 0x10000, as 's teAnimation.UnpackRotation
// and REWatch's ow-formats unpack_rotation read it. The dropped one is the positive root of what is left. MEASURED (s65): the stock
// client's Lijiang spawn door leaf frame (800008DD:137, the +0x300 memo dumped by OW174_MOVEDUMP) is exactly a rotation about y
// (0 off the axis to 6 places) at every key, where the old v/32767*2-1 read left 2.16e-5 in the axes that should be 0.
func unpackRotation(a, b, c uint16) Quat {
	index := int(b>>15)<<1 | int(a>>15)
	root := math.Sqrt2
	parts := [3]float64{
		root * (float64(a&0x7FFF) - 0x4000) / 0x8000,
		root * (float64(b&0x7FFF) - 0x4000) / 0x8000,
		root * (float64(c) - 0x8000) / 0x10000,
	}
	rest := 1 - parts[0]*parts[0] - parts[1]*parts[1] - parts[2]*parts[2]
	largest := math.Sqrt(math.Max(0, rest))
	var out Quat
	next := 0
	for i := range out {
		if i == index {
			out[i] = float32(largest)
		} else {
			out[i] = float32(parts[next])
			next++
		}
	}
	return out
}

// Delta says the clip holds offsets from the pose under it, not a pose: bit 2 of the header's first word. MEASURED (OpenWatchClient
// ow-anim rig.rs is_additive, Soldier's sets; the authored trees play these clips under STUAnimNode_LayerAdditive), and here over
// all 32 heroes' sets: 277 clips carry the bit, and read as a whole pose they lay most bodies on the floor (Brigitte's fidget
// 0x52D0 puts her crit at 0.49 m) while added to the stance they leave it within centimetres.
func (c *Clip) Delta() bool { return c.Word&4 != 0 }

// PoseGrid says the clip is a pose-by-parameter grid (STUAnimNode_AnimationPose2d), no pose of a body by itself: bit 3 of the first
// word (MEASURED as Delta).
func (c *Clip) PoseGrid() bool { return c.Word&8 != 0 }

// PoseAt is the bones' local position and rotation at a time in the clip (seconds, clamped to the clip): the keys either side
// of the time, positions interpolated linearly and rotations by the normalised linear blend. HYPOTHESIS: a key's frame index
// is a frame number at the clip's rate, and a track without indices has one key a frame.
func (c *Clip) PoseAt(seconds float64) map[uint32]BonePose {
	frame := seconds * c.FPS
	// The last key is at the clip's length: Ice Wall's rise 0x32A3 (10 frames, 0.333 s at 30 per second) holds bone 105 at 4.40 m
	// above the model there, the height the client reads for it (bonepos, run 20261102-111241), and 4.29 m a frame earlier.
	if last := math.Max(float64(max(c.Frames-1, 0)), c.Duration*c.FPS); frame > last {
		frame = last
	}
	frame = math.Max(frame, 0)
	out := make(map[uint32]BonePose, len(c.bones))
	for _, b := range c.bones {
		var p BonePose
		if len(b.positions) > 0 {
			v, ok := sampleKeys(b.positions, frame, func(x, y Vec, f float32) Vec {
				return Vec{x[0] + (y[0]-x[0])*f, x[1] + (y[1]-x[1])*f, x[2] + (y[2]-x[2])*f}
			})
			p.Position, p.HasPosition = v, ok
		}
		if len(b.rotations) > 0 {
			q, ok := sampleKeys(b.rotations, frame, func(x, y Quat, f float32) Quat {
				if x[0]*y[0]+x[1]*y[1]+x[2]*y[2]+x[3]*y[3] < 0 {
					y = Quat{-y[0], -y[1], -y[2], -y[3]}
				}
				r := Quat{x[0] + (y[0]-x[0])*f, x[1] + (y[1]-x[1])*f, x[2] + (y[2]-x[2])*f, x[3] + (y[3]-x[3])*f}
				n := float32(math.Sqrt(float64(r[0]*r[0] + r[1]*r[1] + r[2]*r[2] + r[3]*r[3])))
				if n == 0 {
					return Quat{0, 0, 0, 1}
				}
				return Quat{r[0] / n, r[1] / n, r[2] / n, r[3] / n}
			})
			p.Rotation, p.HasRotation = q, ok
		}
		out[b.number] = p
	}
	return out
}

func sampleKeys[T any](keys []clipKey[T], frame float64, blend func(a, b T, f float32) T) (T, bool) {
	var zero T
	if len(keys) == 0 {
		return zero, false
	}
	if frame <= float64(keys[0].frame) {
		return keys[0].value, true
	}
	for k := 1; k < len(keys); k++ {
		if frame <= float64(keys[k].frame) {
			span := float64(keys[k].frame - keys[k-1].frame)
			if span <= 0 {
				return keys[k].value, true
			}
			return blend(keys[k-1].value, keys[k].value, float32((frame-float64(keys[k-1].frame))/span)), true
		}
	}
	return keys[len(keys)-1].value, true
}

// ClipGUID is the file GUID of a 006 animation resource: the type 006 is stored as 0x0A00 in the top bits.
func ClipGUID(animation uint64) uint64 { return 0x0A00<<48 | animation&0xFFFFFFFFFFFF }
