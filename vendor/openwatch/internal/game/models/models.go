// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package models is the bodies' model facts the server runs by: a model's skeleton (its bones and hard points, the bind pose),
// the pose of a clip's first frame, a model's hit volumes under that pose or under a clip at a time with a delta clip over it, and
// the clip a blend-tree set plays for an alias.
// It reads nothing of the install itself: the graph data holds what graphmap read of the model and animation files
// (graph.Store's Skeleton, ClipPose, BlendSet and ModelBlendSet), and the library places it. After
// commit 3f81ba07 (vm's models.Library, which opened the files by GUID at run time).
package models

import (
	"math"
	"sync"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
)

// Source is what the library reads its facts from: the graph data (graph.Store).
type Source interface {
	// Skeleton is a model's skeleton and its hit volumes in their bones' frames; false for a model the data does not hold.
	Skeleton(model uint64) (*props.Skeleton, []props.HitVolume, bool)
	// ClipPose is the first frame of a clip on the bones that move the bodies' hard points and hit volumes; false for a clip
	// the data does not hold.
	ClipPose(clip uint64) (map[uint32]props.BonePose, bool)
	// ClipPoseAt is a clip's pose at a time in it (seconds, clamped); false as ClipPose.
	ClipPoseAt(clip uint64, seconds float64) (map[uint32]props.BonePose, bool)
	// ClipLayer says a clip is a delta clip or a pose grid, no pose of a body by itself (props.Clip.Delta, PoseGrid).
	ClipLayer(clip uint64) (delta, grid bool)
	// BakedRig is a set's gameplay skeleton and baked poses; nil for a set the data holds none of.
	BakedRig(set uint64) *props.BakedRig
	// BlendSet is a blend-tree set by its 0x021 GUID; nil for one the data does not hold.
	BlendSet(guid uint64) *animset.Set
	// ModelBlendSet is the set a definition's model component names; 0 for none.
	ModelBlendSet(definition uint64) uint64
}

// Library places the models' facts and keeps the hit volumes it posed. Its methods are safe for concurrent use; a nil Library
// knows no model.
type Library struct {
	src Source

	mu      sync.RWMutex // never held while a pose is made: every match asks here at once
	volumes map[[2]uint64][]props.HitVolume
	layered map[layeredKey][]props.HitVolume
	middles map[Layers]float64 // MiddleDeltaSeconds by the layers with DeltaAt 0; -1 for none
}

// layeredKeep is how many posed answers a Library keeps. An aim's blend weights are part of the key, so a fight makes new keys for as long
// as it lasts, without end if they are all kept. A body misses at most once a tick, so starting over costs little.
const layeredKeep = 4096

type layeredKey struct {
	model  uint64
	layers Layers
}

// Layers are what poses a body at a moment: a clip (0: the bind pose) at a time in it, and a delta clip played over it (0: none) at
// its time. Times are in frames of layersRate, so a clip has as many posed answers as it has frames.
type Layers struct {
	Clip    uint64
	Frame   int
	Delta   uint64
	DeltaAt int
	// DeltaWeight is the delta clip's weight below or above 1; 0 plays it whole, so one pose has one key.
	DeltaWeight float32
	// More are the delta clips the tree plays with Delta.
	More [MaxMoreDeltas]DeltaLayer
	// Aims are the aim grids the tree plays over the clip in the order they add (animset.LayerAim), a comparable value.
	Aims [maxAimLayers]AimLayer
	// Under is the clip a partition lays over them on some of the bones (BaseUnder).
	Under UnderLayer
	// Set is the blend-tree set whose baked rig poses them; 0 for none, which leaves the model's own skeleton and the clips' tracks.
	Set uint64
}

// MaxMoreDeltas is the most delta clips a body's tree plays beside its first in the install's hero sets (a crouched Sigma's two).
const MaxMoreDeltas = 2

// DeltaLayer is a delta clip in Layers, its frame and its weight; no clip for none. The client's shapes of a crouched Sigma (run
// 20261223-231011) lie within 4 mm of his crouch clip with 0x7307, 0x7300 and 0x7099, and up to 52 cm off with 0x7307 alone.
type DeltaLayer struct {
	Clip   uint64
	Frame  int
	Weight float32
}

// UnderLayer is the first child of a partition blend in Layers: its clip and frame, the mask and the isolate weight (animset.Under). The mask is
// the set's own, one per node, so its address is its key; nil in data without masks (Unmasked), whose Under poses nothing.
type UnderLayer struct {
	Clip    uint64
	Frame   int
	By      *animset.Partition
	Isolate float32
}

// Unmasked reports a partition blend the data holds no mask of (made before decoder 126): what the clip poses is not known.
func (u UnderLayer) Unmasked() bool { return u.Clip != 0 && u.By == nil }

// AimCell is a cell of an aim grid in Layers.
type AimCell struct {
	Cell   int16
	Weight int16
}

// AimLayer is an aim grid in Layers: its clip and blended cells, the weights in 1/aimWeightScale, which also bounds how many poses a pitch makes.
type AimLayer struct {
	Pose  int16 // the baked pose + 1, 0 for no layer
	Cells [3]AimCell
}

// maxAimLayers is the most grids a body's tree plays at once in the install's hero sets (Zenyatta's three).
const maxAimLayers = 3

// WithAims are the layers posed by a set's baked rig, with the aim grids of LayerAims. CODE (hitprobe's op list on Zenyatta's standing body):
// the program adds the layer walked last first: 0xC86, 0xEE0, 0xC73 against the walk's 0xC73, 0xEE0, 0xC86.
func (l Layers) WithAims(set uint64, aims []animset.LayerAim) Layers {
	l.Set = set
	for k := range min(len(aims), maxAimLayers) {
		aim := aims[len(aims)-1-k]
		if len(aim.Cells) > len(l.Aims[k].Cells) {
			continue
		}
		l.Aims[k].Pose = int16(aim.Pose + 1)
		for i, c := range aim.Cells {
			l.Aims[k].Cells[i] = AimCell{int16(c.Cell), int16(math.Round(float64(c.Weight) * aimWeightScale))}
		}
	}
	return l
}

const aimWeightScale = 4096

// Weighted are the layers with the delta clip at a weight.
func (l Layers) Weighted(weight float32) Layers {
	if weight == 1 {
		weight = 0
	}
	l.DeltaWeight = weight
	return l
}

// layersRate is the rate Layers' times count in: the clips' own (their headers' FPS, 30 in every clip the census read).
const layersRate = 30

// LayersAt are the layers of a clip seconds in and a delta clip deltaSeconds in.
func LayersAt(clip uint64, seconds float64, delta uint64, deltaSeconds float64) Layers {
	l := Layers{Clip: clip, Frame: int(math.Round(seconds * layersRate))}
	if delta != 0 {
		l.Delta, l.DeltaAt = delta, int(math.Round(deltaSeconds*layersRate))
	}
	return l
}

// IsPose says a clip poses a body by itself: neither a delta clip nor a pose grid.
func (l *Library) IsPose(clip uint64) bool {
	if l == nil || l.src == nil {
		return false
	}
	delta, grid := l.src.ClipLayer(clip)
	return !delta && !grid
}

// IsDelta says a clip is a delta clip that adds to the pose under it (a pose grid adds nothing at its centre and is not one here).
func (l *Library) IsDelta(clip uint64) bool {
	if l == nil || l.src == nil {
		return false
	}
	delta, grid := l.src.ClipLayer(clip)
	return delta && !grid
}

// LayeredHitVolumes are a model's hit volumes (props.PoseHitVolumes) under the layers, in the model's frame: the clip's pose at its
// time, with the delta clip's offsets at its time on the bones it has (props.Add, on the bind pose for a bone the clip has no track
// of). MEASURED against the client's shapes, the composer not read: is only a bone index lookup, and the hit pass evaluates
// the tree from a parameter snapshot into a cache per animation state, blended by. The client reads the hit volumes in its current bones (the matrices of [+0x00] +872/+1000; the bones'
// time is not read: the time since the StateAnim began is how the client's own clip clock runs, and blending in and out is not modelled).
func (l *Library) LayeredHitVolumes(model uint64, layers Layers) []props.HitVolume {
	if l == nil || l.src == nil || model == 0 {
		return nil
	}
	key := layeredKey{model, layers}
	l.mu.RLock()
	v, done := l.layered[key]
	l.mu.RUnlock()
	if done {
		return v
	}
	var out []props.HitVolume
	if sk, hits, ok := l.src.Skeleton(model); ok && len(hits) > 0 {
		var baked bool
		if out, baked = l.bakedVolumes(hits, layers); !baked {
			out = props.PoseHitVolumes(sk, hits, l.layeredPose(sk, layers))
		}
	}
	l.mu.Lock() // two that made it at once made the same
	defer l.mu.Unlock()
	if l.layered == nil {
		l.layered = map[layeredKey][]props.HitVolume{}
	}
	if len(l.layered) >= layeredKeep {
		clear(l.layered)
	}
	l.layered[key] = out
	return out
}

func (l *Library) layeredPose(sk *props.Skeleton, layers Layers) map[uint32]props.BonePose {
	return withoutRootYaw(l.turnedPose(sk, layers))
}

// turnedPose is layeredPose with the root bone's rotation the clip gives it.
func (l *Library) turnedPose(sk *props.Skeleton, layers Layers) map[uint32]props.BonePose {
	var pose map[uint32]props.BonePose
	if layers.Clip != 0 {
		pose, _ = l.src.ClipPoseAt(layers.Clip, float64(layers.Frame)/layersRate)
	}
	if layers.Delta != 0 {
		pose = l.withDelta(sk, pose, layers.Delta, layers.DeltaAt, layers.DeltaWeight)
	}
	for _, more := range layers.More {
		if more.Clip != 0 {
			pose = l.withDelta(sk, pose, more.Clip, more.Frame, more.Weight)
		}
	}
	return pose
}

// bakedVolumes are the hit volumes as the client's hit pass poses them: the clip's baked pose, the aim grid's blended cells added, then the
// delta's, over the baked rig (props.BakedRig). False when the set has no rig or it lacks a clip or a
// volume's bone: the model's own skeleton then answers.
func (l *Library) bakedVolumes(hits []props.HitVolume, layers Layers) ([]props.HitVolume, bool) {
	rig, pose, ok := l.bakedPose(layers)
	if !ok {
		return nil, false
	}
	return rig.HitVolumes(hits, pose)
}

// bakedPose is the rig's pose under the layers as bakedVolumes poses it; false as bakedVolumes.
func (l *Library) bakedPose(layers Layers) (*props.BakedRig, []props.BonePose, bool) {
	rig := l.src.BakedRig(layers.Set)
	if rig == nil || layers.Clip == 0 {
		return nil, nil, false
	}
	pose, ok := rig.At(layers.Clip, float64(layers.Frame)/layersRate)
	if !ok {
		return nil, nil, false
	}
	for _, aim := range layers.Aims {
		if aim.Pose == 0 {
			continue
		}
		var blended []props.BonePose
		var total float32
		for _, c := range aim.Cells {
			if c.Weight == 0 {
				continue
			}
			cell, held := rig.Cell(int(aim.Pose)-1, int(c.Cell))
			if !held {
				return nil, nil, false
			}
			w := float32(c.Weight) / aimWeightScale
			if blended != nil {
				for b := range blended {
					blended[b] = props.BlendPose(blended[b], cell[b], w/(total+w))
				}
			} else {
				blended = cell
			}
			total += w
		}
		if blended != nil {
			props.AddLocal(pose, blended)
		}
	}
	if layers.Delta != 0 {
		delta, held := rig.At(layers.Delta, float64(layers.DeltaAt)/layersRate)
		if !held {
			return nil, nil, false
		}
		if layers.DeltaWeight != 0 {
			for b := range delta {
				delta[b] = props.Scaled(delta[b], layers.DeltaWeight)
			}
		}
		props.AddLocal(pose, delta)
	}
	for _, more := range layers.More {
		if more.Clip == 0 {
			continue
		}
		delta, held := rig.At(more.Clip, float64(more.Frame)/layersRate)
		if !held {
			return nil, nil, false
		}
		for b := range delta {
			delta[b] = props.Scaled(delta[b], more.Weight)
		}
		props.AddLocal(pose, delta)
	}
	if u := layers.Under; u.Clip != 0 && !u.Unmasked() { // last: every layer of the install's crouch trees sits on the way below the partition
		under, held := rig.At(u.Clip, float64(u.Frame)/layersRate)
		if !held {
			return nil, nil, false
		}
		rig.Partition(pose, under, u.By.Weights, u.By.First, u.By.Last, u.Isolate)
	}
	return rig, pose, true
}

// MiddleDeltaSeconds is the time in the layers' delta clip whose pose is the loop's middle one: the frame whose rig bones (posed on
// the baked rig with the clip under it, bakedPose) lie nearest, summed over the clip's frames, to where they are in every frame. For a
// body whose client plays the loop at a phase the server does not know, it is the pose the client's is nearest to on average (a
// standing Roadhog's hard point 0x01: 3.5 cm off the client's seven reads, against 4.3 at the clip alone). False without a rig pose.
func (l *Library) MiddleDeltaSeconds(layers Layers) (float64, bool) {
	if l == nil || l.src == nil || layers.Delta == 0 {
		return 0, false
	}
	key := layers
	key.DeltaAt = 0
	l.mu.RLock()
	middle, done := l.middles[key]
	l.mu.RUnlock()
	if done {
		return middle, middle >= 0
	}
	middle = -1
	var places [][]props.Vec
	for frame := 0; ; frame++ {
		at := layers
		at.DeltaAt = frame
		rig, pose, ok := l.bakedPose(at)
		if !ok {
			break
		}
		frames := rig.Frames(pose)
		place := make([]props.Vec, 0, len(rig.Bones))
		for _, b := range rig.Bones {
			place = append(place, frames[b].T)
		}
		places = append(places, place)
		if p := rig.Poses[layers.Delta]; p == nil || float64(frame+1)/layersRate > p.Seconds {
			break
		}
	}
	best := math.Inf(1)
	for k, a := range places {
		sum := 0.0
		for _, b := range places {
			for i := range a {
				dx, dy, dz := float64(a[i][0]-b[i][0]), float64(a[i][1]-b[i][1]), float64(a[i][2]-b[i][2])
				sum += math.Sqrt(dx*dx + dy*dy + dz*dz)
			}
		}
		if sum < best {
			best, middle = sum, float64(k)/layersRate
		}
	}
	l.mu.Lock()
	if l.middles == nil {
		l.middles = map[Layers]float64{}
	}
	l.middles[key] = middle
	l.mu.Unlock()
	return middle, middle >= 0
}

// LayeredNodeFrame is a node's frame (a bone or a hard point) in the model's frame under the layers: hung from the first bone of its
// chain the set's baked rig poses (bakedPose), as the hit volumes are, else on the model's skeleton under the clip at its time with
// the delta, the root's turn kept as NodeFrame keeps it (turnedPose; whether the client's hard points carry it is not measured). CODE: the client's hard point reads its bone in the animation object's posed skeleton
// (+0x6F0, its +0x28 array of model-space frames), the pose its hit shapes follow, not a clip's first frame. False as NodeFrame.
func (l *Library) LayeredNodeFrame(model, node uint64, layers Layers) (props.Frame, bool) {
	sk, known := l.Skeleton(model)
	if !known {
		return props.Frame{}, false
	}
	if rig, pose, ok := l.bakedPose(layers); ok {
		if f, on := sk.PlaceOn(node, rig, pose); on {
			return f, true
		}
	}
	return sk.Place(node, l.turnedPose(sk, layers))
}

// rootBone is the bone stance clips turn the whole body with: a hero's stance clips differ only in its rotation (Ana 0x3C2B -120 degrees
// against 0x3C2A none, Reaper 0x3A59 120 against 0x30FD none), and Winston's 0xD99 and Lucio's 0x261D ramp it to 120 and 180.
const rootBone = 1

// withoutRootYaw is a pose with the root bone at its bind rotation. MEASURED on the client's hit shapes, in the frame its own hit points
// sit on (comp1_worldcheck): they carry no root rotation. Ana, whose client selects 0x3C2B, sits 23.4 cm from that clip and 0.06 cm from
// it unturned; Mercy's 0x985, turned 2 degrees, goes from 1 cm to 0.06 cm; Reaper's turn state 2 still shows 0x30FD's unturned body. The
// code that leaves it out is not read. Only the rotation: nothing here has measured a clip that moves the root.
func withoutRootYaw(pose map[uint32]props.BonePose) map[uint32]props.BonePose {
	root, has := pose[rootBone]
	if !has || !root.HasRotation {
		return pose
	}
	out := make(map[uint32]props.BonePose, len(pose))
	for b, p := range pose {
		out[b] = p
	}
	root.HasRotation = false
	out[rootBone] = root
	return out
}

// withDelta is a pose with a delta clip added at a frame, a bone the pose leaves alone starting from its bind pose.
func (l *Library) withDelta(sk *props.Skeleton, pose map[uint32]props.BonePose, clip uint64, frame int, weight float32) map[uint32]props.BonePose {
	delta, ok := l.src.ClipPoseAt(clip, float64(frame)/layersRate)
	if !ok {
		return pose
	}
	out := make(map[uint32]props.BonePose, len(pose)+len(delta))
	for b, p := range pose {
		out[b] = p
	}
	for b, d := range delta {
		if weight != 0 {
			d = props.Scaled(d, weight)
		}
		under := out[b]
		if bind, known := sk.Node(props.BoneKind<<48 | uint64(b)); known {
			if !under.HasPosition {
				under.Position, under.HasPosition = bind.T, true
			}
			if !under.HasRotation {
				under.Rotation, under.HasRotation = bind.Q, true
			}
		}
		out[b] = props.Add(under, d)
	}
	return out
}

// New is a library over the graph data.
func New(src Source) *Library {
	return &Library{src: src, volumes: map[[2]uint64][]props.HitVolume{}}
}

// Skeleton is a model's skeleton; false for a model that is not known.
func (l *Library) Skeleton(model uint64) (*props.Skeleton, bool) {
	if l == nil || l.src == nil || model == 0 {
		return nil, false
	}
	sk, _, ok := l.src.Skeleton(model)
	return sk, ok
}

// pose is the pose of a clip's first frame; nil (the bind pose) for animation 0 or a clip that is not known.
func (l *Library) pose(animation uint64) map[uint32]props.BonePose {
	if animation == 0 {
		return nil
	}
	pose, _ := l.src.ClipPose(animation)
	return pose
}

// HitVolumes are a model's hit volumes (props.PoseHitVolumes) under the pose of a clip's first frame (animation 0, or a clip
// that is not known: the bind pose), in the model's frame; none for a model that is not known or has none.
func (l *Library) HitVolumes(model, animation uint64) []props.HitVolume {
	if l == nil || l.src == nil || model == 0 {
		return nil
	}
	key := [2]uint64{model, animation}
	l.mu.RLock()
	v, done := l.volumes[key]
	l.mu.RUnlock()
	if done {
		return v
	}
	var out []props.HitVolume
	if sk, hits, ok := l.src.Skeleton(model); ok && len(hits) > 0 {
		out = props.PoseHitVolumes(sk, hits, withoutRootYaw(l.pose(animation)))
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.volumes[key] = out
	return out
}

// CrouchedHitVolumes are the hit volumes of a crouched body of the definition, of a model whose eye sinks by drop when it crouches
// (mover eye heights; none to sink: none here). The pose is the clip its base tree plays under the still crouch's category
// (guidname.AnimCategoryCrouchStill; Set.CategoryClip) when it brings the critical volume down at least half the drop, else the moving crouch's
// (CrouchMoving; the client's still clip of some bodies poses only the upper body, on what the moving tree poses whole). Otherwise,
// since those clips are partial on some bodies (they pose the arms, the hips stay, and the client layers them on what
// is read in BaseUnder and not used here yet), the standing volumes (under standing, the clip it stands in) sunk by the drop (HYPOTHESIS, a stand-in for the
// layers: the crouched eye's own fall, from the data, not a pose). critical is the critical region.
func (l *Library) CrouchedHitVolumes(definition, model, standing uint64, drop float64, critical uint64) []props.HitVolume {
	if l == nil || l.src == nil || model == 0 || drop <= 0 {
		return nil
	}
	stand := l.HitVolumes(model, standing)
	if len(stand) == 0 {
		return nil
	}
	top, known := critHeight(stand, critical)
	set := l.src.BlendSet(l.ModelBlendSet(definition))
	if known {
		for _, category := range []uint64{guidname.AnimCategoryCrouchStill, guidname.AnimCategoryCrouchMoving} {
			clip, plays := set.CategoryClip(animset.StanceParam, category)
			if !plays {
				continue
			}
			if y, ok := critHeight(l.HitVolumes(model, clip), critical); ok && float64(top-y) >= drop/2 {
				return l.HitVolumes(model, clip)
			}
		}
	}
	return sunk(stand, float32(drop))
}

// critHeight is the height of the critical volume's middle, false for none among them.
func critHeight(volumes []props.HitVolume, critical uint64) (float32, bool) {
	for _, v := range volumes {
		if critical != 0 && v.Region == critical {
			return (v.A[1] + v.B[1]) / 2, true
		}
	}
	return 0, false
}

// sunk are the volumes moved down.
func sunk(volumes []props.HitVolume, drop float32) []props.HitVolume {
	out := make([]props.HitVolume, len(volumes))
	for k, v := range volumes {
		v.A[1] -= drop
		v.B[1] -= drop
		if len(v.Vertices) > 0 {
			v.Vertices = append([]props.Vec(nil), v.Vertices...)
			for i := range v.Vertices {
				v.Vertices[i][1] -= drop
			}
		}
		if len(v.Planes) > 0 {
			v.Planes = append([][4]float32(nil), v.Planes...)
			for i := range v.Planes {
				v.Planes[i][3] -= v.Planes[i][1] * drop
			}
		}
		out[k] = v
	}
	return out
}

// Node is where a node of a model (a bone or a hard point, by its whole id) is in the model's frame under the pose of a clip's
// first frame (animation 0: the bind pose), and the way its +z axis points; false for a model or a node that is not known.
func (l *Library) Node(model, node, animation uint64) (position, forward props.Vec, ok bool) {
	sk, known := l.Skeleton(model)
	if !known {
		return
	}
	return sk.Hardpoint(node, l.pose(animation))
}

// NodeFrame is a node's frame (place and rotation) in the model's frame under the pose of a clip's first frame, as Node; false
// as Node.
func (l *Library) NodeFrame(model, node, animation uint64) (props.Frame, bool) {
	sk, known := l.Skeleton(model)
	if !known {
		return props.Frame{}, false
	}
	return sk.Place(node, l.pose(animation))
}

// ClipAt is the clip a blend-tree set plays for an alias under an animation category under its parameters' values
// (animset.Set.ClipAt; nil: all 0); false when the set is not known or plays no clip there.
func (l *Library) ClipAt(set, alias, category uint64, in animset.Inputs) (uint64, bool) {
	if l == nil || l.src == nil {
		return 0, false
	}
	s := l.src.BlendSet(set)
	if s == nil {
		return 0, false
	}
	return s.ClipAt(alias, category, in)
}

// BaseClip is the clip a blend-tree set's base tree (its item 0, the alias Aliases[0]) plays under an animation category with
// every parameter 0: what an entity's model poses in while no StateAnim plays (HYPOTHESIS hk9/hk10, MEASURED on Reinhardt:
// set 0x44 item 0, alias 0x...02, falls through its kind-8 branches (animset.aliasAt) to the category selector of
// 0x...80044099 that plays alias 0x...40, clip 0x956, under 0x...CA, his barrier hold; 0x951 under none).
func (l *Library) BaseClip(set, category uint64) (uint64, bool) {
	if l == nil || l.src == nil {
		return 0, false
	}
	s := l.src.BlendSet(set)
	if s == nil || len(s.Aliases) == 0 {
		return 0, false
	}
	return s.ClipAt(s.Aliases[0], category, nil)
}

// BaseClipAt is BaseClip under the parameters' values: what a body poses in as it moves.
func (l *Library) BaseClipAt(set, category uint64, in animset.Inputs) (uint64, bool) {
	if l == nil || l.src == nil {
		return 0, false
	}
	s := l.src.BlendSet(set)
	if s == nil || len(s.Aliases) == 0 {
		return 0, false
	}
	return s.ClipAt(s.Aliases[0], category, in)
}

// BaseStride is the stride the clip node of a set's base tree under the category and parameters plays by, when its time reads the
// updater's stride phase (animset.Set.BaseNodeAt, Set.Stride): its clip, its stride, its speed tag and its time at the phase.
// False for none.
func (l *Library) BaseStride(set, category uint64, in animset.Inputs, phase float64) (clip uint64, stride, tag, seconds float64, ok bool) {
	if l == nil || l.src == nil {
		return 0, 0, 0, 0, false
	}
	s := l.src.BlendSet(set)
	n, found := s.BaseNodeAt(category, in)
	if !found {
		return 0, 0, 0, 0, false
	}
	stride, tag, ok = s.Stride(n)
	if !ok {
		return 0, 0, 0, 0, false
	}
	return n.Clip, stride, tag, s.StrideSeconds(n, phase), true
}

// BaseUnder is what a partition of the set's base tree lays over its clip (animset.Set.BaseUnder), at the body's stride phase when its
// clip reads it, else at its first frame; the zero UnderLayer for none.
func (l *Library) BaseUnder(set, category uint64, in animset.Inputs, phase float64) UnderLayer {
	if l == nil || l.src == nil {
		return UnderLayer{}
	}
	s := l.src.BlendSet(set)
	u, blends := s.BaseUnder(category, in)
	if !blends {
		return UnderLayer{}
	}
	out := UnderLayer{Clip: u.Node.Clip, By: u.By, Isolate: u.Isolate}
	if _, _, strides := s.Stride(u.Node); strides {
		out.Frame = int(math.Round(s.StrideSeconds(u.Node, phase) * layersRate))
	}
	return out
}

// BaseLayerDelta is the first delta clip the set's base tree plays over its clip (animset.Set.LayerClips), its time after stood seconds and its
// weight, 0 for none; and the ones it plays with it (Layers.More).
func (l *Library) BaseLayerDelta(set, category uint64, in animset.Inputs, stood float64) (clip uint64, seconds float64, weight float32, more [MaxMoreDeltas]DeltaLayer) {
	if l == nil || l.src == nil {
		return
	}
	s := l.src.BlendSet(set)
	if s == nil || len(s.Aliases) == 0 {
		return
	}
	n := 0
	for _, layer := range s.LayerClips(s.Aliases[0], category, in) {
		switch {
		case !l.IsDelta(layer.Clip):
		case clip == 0:
			clip, seconds, weight = layer.Clip, s.LayerSeconds(layer.Clip, stood), layer.Weight
		case n < len(more):
			more[n] = DeltaLayer{layer.Clip, int(math.Round(s.LayerSeconds(layer.Clip, stood) * layersRate)), layer.Weight}
			n++
		}
	}
	return
}

// BaseLayerAims are the aim grids the set's base tree plays over its clip (animset.Set.LayerAims).
func (l *Library) BaseLayerAims(set, category uint64, in animset.Inputs) []animset.LayerAim {
	if l == nil || l.src == nil {
		return nil
	}
	s := l.src.BlendSet(set)
	if s == nil || len(s.Aliases) == 0 {
		return nil
	}
	return s.LayerAims(s.Aliases[0], category, in)
}

// StopTime is the seconds a set keeps a body in its moving category after the last input (animset.Set.StopTime).
func (l *Library) StopTime(set uint64) float64 {
	if l == nil || l.src == nil {
		return 0
	}
	if s := l.src.BlendSet(set); s != nil {
		return float64(s.StopTime)
	}
	return 0
}

// ModelBlendSet is the blend-tree set an entity definition's model component names; 0 for one that names none.
func (l *Library) ModelBlendSet(definition uint64) uint64 {
	if l == nil || l.src == nil || definition == 0 {
		return 0
	}
	return l.src.ModelBlendSet(definition)
}

// HasBipedUpdater says the set a definition's model component names has the biped updater (animset.Set.BipedUpdater).
func (l *Library) HasBipedUpdater(definition uint64) bool {
	set := l.ModelBlendSet(definition)
	if set == 0 {
		return false
	}
	s := l.src.BlendSet(set)
	return s != nil && s.BipedUpdater
}

// HasAimUpdater says the set a definition's model component names has the aim parameter updater (animset.Set.AimUpdater).
func (l *Library) HasAimUpdater(definition uint64) bool {
	set := l.ModelBlendSet(definition)
	if set == 0 {
		return false
	}
	s := l.src.BlendSet(set)
	return s != nil && s.AimUpdater
}

// NodeFrameAimed is a node's frame as NodeFrame, with the bones the first of the aim sheets moves posed for an aim pitch (radians,
// up positive): each bone the sheet has rows of gets the sheet's additive pose at that pitch on its local pose under the clip
// (props.Sheet.At, props.Add; the bind pose where the clip has no track of it). The sheets are the ones the body's set poses it
// with while it plays (aimsheet.Reader.Sheets): Reinhardt's barrier, held at his bone 0x8C, turns with his aim as the client
// draws it (rb1/wt1/rp2 entxf). Without a sheet it is NodeFrame.
func (l *Library) NodeFrameAimed(model, node, animation uint64, sheets []*props.Sheet, pitch float64) (props.Frame, bool) {
	sk, known := l.Skeleton(model)
	if !known {
		return props.Frame{}, false
	}
	pose := l.pose(animation)
	for _, sheet := range sheets {
		if sheet == nil || len(sheet.Frames) == 0 {
			continue
		}
		aimed := make(map[uint32]props.BonePose, len(pose)+len(sheet.Frames[0]))
		for b, p := range pose {
			aimed[b] = p
		}
		for bone := range sheet.Bones() { // a packed sheet holds a bone only in its rows (graph.Store.AimSheet)
			add, ok := sheet.At(bone, pitch)
			if !ok {
				continue
			}
			base, posed := pose[bone]
			if n, has := sk.Node(props.BoneKind<<48 | uint64(bone)); has {
				if !posed || !base.HasPosition {
					base.Position, base.HasPosition = n.T, true
				}
				if !posed || !base.HasRotation {
					base.Rotation, base.HasRotation = n.Q, true
				}
			}
			aimed[bone] = props.Add(base, add)
		}
		return sk.Place(node, aimed)
	}
	return sk.Place(node, pose)
}
