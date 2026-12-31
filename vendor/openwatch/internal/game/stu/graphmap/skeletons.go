// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/props"
)

// The models' skeletons and the clips' first frames: what the runtime models library (package models) answers a hard point's
// or a hit volume's place from, after commit 3f81ba07 (vm's models.Library read the model and
// animation files from the install at run time; here they are read once, into the graph data).

// Skeletons are the skeletons of the models given (props.ReadSkeleton: the bones and the hard points, each local to its
// parent) and their hit volumes in their bones' frames (props.ModelHitShapes), by model GUID: {"nodes": {node id: [tx ty tz
// qx qy qz qw] and the parent's id when it has one}, "hits": [{"a", "b", "radius", "bone", "region"}]}. bones are, by model, the
// bone numbers a pose of it is read for (posedBones): the chains of its hard points and of its hit volumes' bones. A model that
// does not read is left out and named in the issues.
func Skeletons(src Source, models []uint64) (Object, map[uint64][]uint32, []string) {
	out := Object{}
	bones := map[uint64][]uint32{}
	var issues []string
	for _, model := range sortedUnique(models) {
		raw, err := src.Open(model)
		var sk *props.Skeleton
		var hits []props.HitVolume
		if err == nil {
			sk, err = props.ReadSkeleton(raw)
		}
		if err == nil {
			hits, err = modelHits(src, raw)
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("model %016X: %v", model, err))
			continue
		}
		nodes := Object{}
		for _, id := range sk.IDs() {
			n, _ := sk.Node(id)
			rec := []any{float32Value(n.T[0]), float32Value(n.T[1]), float32Value(n.T[2]),
				float32Value(n.Q[0]), float32Value(n.Q[1]), float32Value(n.Q[2]), float32Value(n.Q[3])}
			if n.HasParent {
				rec = append(rec, guidText(n.Parent))
			}
			nodes[guidText(id)] = rec
		}
		rec := Object{"nodes": nodes}
		if len(hits) > 0 {
			list := make([]any, 0, len(hits))
			for _, h := range hits {
				hit := Object{"a": vecValue(h.A), "b": vecValue(h.B), "radius": float32Value(h.Radius), "bone": int(h.Bone)}
				if len(h.Vertices) > 0 {
					corners := make([]any, 0, len(h.Vertices))
					for _, c := range h.Vertices {
						corners = append(corners, vecValue(c))
					}
					hit["vertices"] = corners
				}
				if len(h.Planes) > 0 {
					planes := make([]any, 0, len(h.Planes))
					for _, pl := range h.Planes {
						planes = append(planes, []any{float32Value(pl[0]), float32Value(pl[1]), float32Value(pl[2]), float32Value(pl[3])})
					}
					hit["planes"] = planes
				}
				if len(h.Triangles) > 0 {
					tris := make([]any, 0, len(h.Triangles))
					for _, tr := range h.Triangles {
						tris = append(tris, []any{int(tr[0]), int(tr[1]), int(tr[2])})
					}
					hit["triangles"] = tris
				}
				if h.Region != 0 {
					hit["region"] = guidText(h.Region)
				}
				list = append(list, hit)
			}
			rec["hits"] = list
		}
		out[guidText(model)] = rec
		bones[model] = posedBones(sk, hits)
	}
	return out, bones, issues
}

// modelHits are a model's hit volumes in their bones' frames: its impact model's when it names one, its own list's otherwise (the
// client's choice, props/hitvolumes.go).
func modelHits(src Source, raw []byte) ([]props.HitVolume, error) {
	impact, err := props.ModelImpact(raw)
	if err != nil {
		return nil, err
	}
	if impact == 0 {
		return props.ModelHitShapes(raw)
	}
	file, err := src.Open(impact)
	if err != nil {
		return nil, fmt.Errorf("impact model %016X: %w", impact, err)
	}
	return props.ModelHitShapes(file)
}

// posedBones are the bones whose pose moves a hard point or a hit volume of the model: every bone on the chain from one of
// them to the root, ascending by number.
func posedBones(sk *props.Skeleton, hits []props.HitVolume) []uint32 {
	seen := map[uint32]bool{}
	climb := func(id uint64) {
		for steps := 0; steps < 4096; steps++ {
			n, ok := sk.Node(id)
			if !ok {
				return
			}
			if id>>48 == props.BoneKind {
				if seen[uint32(id)] {
					return
				}
				seen[uint32(id)] = true
			}
			if !n.HasParent {
				return
			}
			id = n.Parent
		}
	}
	for _, id := range sk.IDs() {
		if id>>48 == props.HardpointKind {
			climb(id)
		}
	}
	for _, h := range hits {
		climb(props.BoneKind<<48 | uint64(h.Bone))
	}
	out := make([]uint32, 0, len(seen))
	for b := range seen {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// clipType is the stored type (bits 48 to 59) of an animation clip's file GUID (props.ClipGUID).
const clipType = 0xA00

// setClips are every clip a blend-tree set's record names (every animation file reference it reaches: its trees' m_animDatas
// and the clip lists of items the animset reader does not model, such as the training bots' set 0x5A8, whose armed and unarmed
// poses 0x3A08 and 0x3990 are named only by an item's STUAnimConfigVar_Schema m_animationRefs), ascending; none for a set that does not read.
func (m *Mapper) setClips(src Source, set uint64) []uint64 {
	doc, err := m.decode(src, set)
	if err != nil {
		return nil
	}
	return sortedUnique(refsOf(m.refs(doc), clipType))
}

// ClipPoses are the first frames of the clips given (props.Clip.PoseAt(0)), by clip file GUID (props.ClipGUID): {bone number:
// {"p": [x y z], "q": [x y z w]}}, each bone's local translation and rotation where the clip has a track of it, for the bones
// the clip is asked for (bones, by clip: the posed bones of the models that play it). A clip that does not read is left out
// and named in the issues.
func ClipPoses(src Source, bones map[uint64][]uint32) (Object, Object, []string) {
	clips := make([]uint64, 0, len(bones))
	for c := range bones {
		clips = append(clips, c)
	}
	sort.Slice(clips, func(i, j int) bool { return clips[i] < clips[j] })
	out, motion := Object{}, Object{}
	var issues []string
	for _, c := range clips {
		file := props.ClipGUID(c)
		raw, err := src.Open(file)
		var clip *props.Clip
		if err == nil {
			clip, err = props.ReadClip(raw)
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("clip %016X: %v", file, err))
			continue
		}
		pose := clip.PoseAt(0)
		rec := Object{}
		for _, b := range bones[c] {
			p, ok := pose[b]
			if !ok || !(p.HasPosition || p.HasRotation) {
				continue
			}
			bone := Object{}
			if p.HasPosition {
				bone["p"] = vecValue(p.Position)
			}
			if p.HasRotation {
				bone["q"] = []any{float32Value(p.Rotation[0]), float32Value(p.Rotation[1]), float32Value(p.Rotation[2]), float32Value(p.Rotation[3])}
			}
			rec[strconv.FormatUint(uint64(b), 10)] = bone
		}
		out[guidText(file)] = rec
		if m := clipMotion(clip, bones[c]); m != nil {
			motion[guidText(file)] = m
		}
	}
	return out, motion, issues
}

// clipMotionStep is the time between a clip's samples in the graph data (seconds).
const clipMotionStep = 0.1

// clipMotion is what a clip does past its first frame on the bones given, for a body posed at a time in it: {"delta": a delta clip
// (props.Clip.Delta), "grid": a pose grid, "bones": the bones that move, "frames": their local poses every clipMotionStep from the
// first frame to the last, each bone as [x y z qx qy qz qw]}. Nil for a whole pose none of whose bones moves more than 5 mm or by
// a rotation component of 0.005.
func clipMotion(clip *props.Clip, bones []uint32) Object {
	first := clip.PoseAt(0)
	count := int(math.Ceil(clip.Duration/clipMotionStep)) + 1
	var moved []uint32
	samples := make([]map[uint32]props.BonePose, count)
	for k := range samples {
		samples[k] = clip.PoseAt(math.Min(float64(k)*clipMotionStep, clip.Duration))
	}
	for _, b := range bones {
		for _, sample := range samples {
			if posesApart(first[b], sample[b]) {
				moved = append(moved, b)
				break
			}
		}
	}
	if len(moved) == 0 && !clip.Delta() && !clip.PoseGrid() {
		return nil
	}
	rec := Object{}
	if clip.Delta() {
		rec["delta"] = true
	}
	if clip.PoseGrid() {
		rec["grid"] = true
	}
	if len(moved) == 0 {
		return rec
	}
	numbers := make([]any, len(moved))
	for k, b := range moved {
		numbers[k] = float64(b)
	}
	frames := make([]any, count)
	for k, sample := range samples {
		frame := make([]any, 0, len(moved))
		for _, b := range moved {
			p := sample[b]
			frame = append(frame, []any{tenth(p.Position[0]), tenth(p.Position[1]), tenth(p.Position[2]),
				tenth(p.Rotation[0]), tenth(p.Rotation[1]), tenth(p.Rotation[2]), tenth(p.Rotation[3])})
		}
		frames[k] = frame
	}
	rec["bones"], rec["frames"] = numbers, frames
	return rec
}

// tenth is a sample's number to the tenth of a millimetre (of a pose's unit quaternion, to 1e-4), which is the half of what the graph
// data's frames would otherwise weigh.
func tenth(v float32) float64 { return math.Round(float64(v)*1e4) / 1e4 }

// posesApart says two poses of a bone differ by more than clipMotion leaves out.
func posesApart(a, b props.BonePose) bool {
	for k := range a.Position {
		if math.Abs(float64(a.Position[k]-b.Position[k])) > 0.005 {
			return true
		}
	}
	for k := range a.Rotation {
		if math.Abs(float64(a.Rotation[k]-b.Rotation[k])) > 0.005 {
			return true
		}
	}
	return false
}

// vecValue is a vector as the graph data writes it.
func vecValue(v props.Vec) []any {
	return []any{float32Value(v[0]), float32Value(v[1]), float32Value(v[2])}
}

// playedClips are the bones each clip is asked for: for every body, the posed bones of its model (bones) for every clip of the
// set its model component names (sets: the modelSets section; setClips), and every clip the set's trees play as animset reads
// them (blend: the blendSets section, a set's Seconds), so each clip animset.Set.ClipAt can answer has its pose: Reinhardt's
// barrier alias 0x1B6 (set 0x44 item 42) plays 0x1C6F, which setClips' reference walk missed and the hard points read in the
// bind pose (hk8).
func (m *Mapper) playedClips(src Source, bodies []Body, sets Object, blend map[string]*animset.Set, bones map[uint64][]uint32) map[uint64][]uint32 {
	asked := map[uint64]map[uint32]bool{}
	clipsOf := map[uint64][]uint64{}
	for _, b := range bodies {
		model := guidOfValue(b.Record["model"])
		set := guidOfValue(sets[guidText(b.GUID)])
		if model == 0 || set == 0 || len(bones[model]) == 0 {
			continue
		}
		if _, done := clipsOf[set]; !done {
			clips := m.setClips(src, set)
			if bs := blend[guidText(set)]; bs != nil {
				for c := range bs.Seconds {
					clips = append(clips, props.ClipGUID(c))
				}
			}
			clipsOf[set] = sortedUnique(clips)
		}
		for _, c := range clipsOf[set] {
			file := props.ClipGUID(c)
			if asked[file] == nil {
				asked[file] = map[uint32]bool{}
			}
			for _, bone := range bones[model] {
				asked[file][bone] = true
			}
		}
	}
	out := make(map[uint64][]uint32, len(asked))
	for c, set := range asked {
		list := make([]uint32, 0, len(set))
		for b := range set {
			list = append(list, b)
		}
		sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
		out[c] = list
	}
	return out
}
