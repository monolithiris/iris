// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"openwatch/internal/game/props"
	"openwatch/internal/settle"
)

// The bodies' models' skeletons and the first frames of the clips their sets play (graphmap's skeletons and clipPoses
// sections), after commit 3f81ba07, whose models library read them from the install at run time.

// skeletonEntry is a model's skeleton and its hit volumes in their bones' frames.
type skeletonEntry struct {
	skeleton *props.Skeleton
	hits     []props.HitVolume
}

// byGUID is a section keyed by GUID text, its values kept raw.
func byGUID(what string, in map[string]json.RawMessage) (map[uint64]json.RawMessage, error) {
	out := make(map[uint64]json.RawMessage, len(in))
	for key, raw := range in {
		g, err := strconv.ParseUint(strings.TrimPrefix(key, "0x"), 16, 64)
		if err != nil {
			return nil, fmt.Errorf("graph: %s %q: %w", what, key, err)
		}
		out[g] = raw
	}
	return out, nil
}

// Skeleton is a model's skeleton (its bones and hard points, local to their parents) and its hit volumes, each in its bone's
// frame (props.PoseHitVolumes places them); false for a model the data does not hold (only the bodies' models are kept).
func (s *Store) Skeleton(model uint64) (*props.Skeleton, []props.HitVolume, bool) {
	if s == nil || model == 0 {
		return nil, nil, false
	}
	s.mu.RLock()
	e, ok := s.skelDecoded[model]
	_, held := s.skeletons[model]
	s.mu.RUnlock()
	if ok {
		return e.skeleton, e.hits, true
	}
	if !held {
		return nil, nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.skelDecoded[model]; ok {
		return e.skeleton, e.hits, true
	}
	raw, ok := s.skeletons[model]
	if !ok {
		return nil, nil, false
	}
	var rec struct {
		Nodes map[string][]json.RawMessage `json:"nodes"`
		Hits  []struct {
			A, B      props.Vec
			Radius    float32
			Bone      uint32
			Region    string
			Vertices  []props.Vec  `json:"vertices"`
			Planes    [][4]float32 `json:"planes"`
			Triangles [][3]int32   `json:"triangles"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		panic(fmt.Sprintf("graph: skeleton %016X does not decode: %v", model, err))
	}
	nodes := make(map[uint64]props.SkeletonNode, len(rec.Nodes))
	for key, fields := range rec.Nodes {
		id, err := strconv.ParseUint(strings.TrimPrefix(key, "0x"), 16, 64)
		if err != nil || len(fields) < 7 {
			panic(fmt.Sprintf("graph: skeleton %016X: node %q", model, key))
		}
		var f [7]float32
		for k := range f {
			if err := json.Unmarshal(fields[k], &f[k]); err != nil {
				panic(fmt.Sprintf("graph: skeleton %016X: node %q: %v", model, key, err))
			}
		}
		n := props.SkeletonNode{T: props.Vec{f[0], f[1], f[2]}, Q: props.Quat{f[3], f[4], f[5], f[6]}}
		if len(fields) > 7 {
			var parent string
			if err := json.Unmarshal(fields[7], &parent); err != nil {
				panic(fmt.Sprintf("graph: skeleton %016X: node %q: %v", model, key, err))
			}
			n.Parent, n.HasParent = guidOf(parent), true
		}
		nodes[id] = n
	}
	e = &skeletonEntry{skeleton: props.NewSkeleton(nodes)}
	for _, h := range rec.Hits {
		e.hits = append(e.hits, props.HitVolume{A: h.A, B: h.B, Radius: h.Radius, Bone: h.Bone, Region: guidOf(h.Region),
			Vertices: h.Vertices, Planes: h.Planes, Triangles: h.Triangles})
	}
	if s.skelDecoded == nil {
		s.skelDecoded = map[uint64]*skeletonEntry{}
	}
	e = settle.Data(e)
	s.skelDecoded[model] = e
	delete(s.skeletons, model)
	return e.skeleton, e.hits, true
}

// ClipPose is the first frame of a clip (by its file GUID, props.ClipGUID) on the bones that move the hard points and hit
// volumes of the bodies whose sets play it: each bone's local translation and rotation where the clip has a track of it (the
// props.Clip.PoseAt(0) of the clip file); false for a clip the data does not hold.
func (s *Store) ClipPose(clip uint64) (map[uint32]props.BonePose, bool) {
	if s == nil || clip == 0 {
		return nil, false
	}
	file := props.ClipGUID(clip)
	s.mu.RLock()
	p, ok := s.poseDecoded[file]
	_, held := s.clipPoses[file]
	s.mu.RUnlock()
	if ok || !held {
		return p, ok
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.poseDecoded[file]; ok {
		return p, true
	}
	raw, ok := s.clipPoses[file]
	if !ok {
		return nil, false
	}
	var rec bonePoses
	if err := json.Unmarshal(raw, &rec); err != nil {
		panic(fmt.Sprintf("graph: clip pose %016X does not decode: %v", file, err))
	}
	pose := rec.poses("clip pose", file)
	if s.poseDecoded == nil {
		s.poseDecoded = map[uint64]map[uint32]props.BonePose{}
	}
	pose = settle.Data(pose)
	s.poseDecoded[file] = pose
	delete(s.clipPoses, file)
	return pose, true
}

// clipMotion is what a clip does past its first frame (graphmap.clipMotion).
type clipMotion struct {
	Delta  bool           `json:"delta"`
	Grid   bool           `json:"grid"`
	Bones  []uint32       `json:"bones"`
	Frames [][][7]float32 `json:"frames"`
}

// clipMotionStep is the time between a clip's samples (graphmap.clipMotionStep).
const clipMotionStep = 0.1

func (s *Store) motionOf(clip uint64) *clipMotion {
	if s == nil || clip == 0 {
		return nil
	}
	file := props.ClipGUID(clip)
	s.mu.RLock()
	m, ok := s.motionDecoded[file]
	_, held := s.clipMotions[file]
	s.mu.RUnlock()
	if ok || !held {
		return m
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.motionDecoded[file]; ok {
		return m
	}
	raw, ok := s.clipMotions[file]
	if !ok {
		return nil
	}
	m = &clipMotion{}
	if err := json.Unmarshal(raw, m); err != nil {
		panic(fmt.Sprintf("graph: clip motion %016X does not decode: %v", file, err))
	}
	if s.motionDecoded == nil {
		s.motionDecoded = map[uint64]*clipMotion{}
	}
	m = settle.Data(m)
	s.motionDecoded[file] = m
	delete(s.clipMotions, file)
	return m
}

// ClipLayer says what a clip is to a body under it: a delta clip, offsets from the pose under it (props.Clip.Delta), or a pose grid
// (props.Clip.PoseGrid); neither: a pose. False, false for a clip the data does not hold.
func (s *Store) ClipLayer(clip uint64) (delta, grid bool) {
	if m := s.motionOf(clip); m != nil {
		return m.Delta, m.Grid
	}
	return false, false
}

// ClipPoseAt is a clip's pose (as ClipPose) seconds into it, clamped to the clip: its samples either side of the time, positions
// linear and rotations by the normalised linear blend (props.Clip.PoseAt); false for a clip the data does not hold.
func (s *Store) ClipPoseAt(clip uint64, seconds float64) (map[uint32]props.BonePose, bool) {
	first, ok := s.ClipPose(clip)
	if !ok {
		return nil, false
	}
	m := s.motionOf(clip)
	if m == nil || len(m.Frames) == 0 || seconds <= 0 {
		return first, true
	}
	at := min(seconds/clipMotionStep, float64(len(m.Frames)-1))
	lo := int(at)
	hi := min(lo+1, len(m.Frames)-1)
	share := float32(at - float64(lo))
	pose := make(map[uint32]props.BonePose, len(first)+len(m.Bones))
	for b, p := range first {
		pose[b] = p
	}
	for k, b := range m.Bones {
		pose[b] = props.BlendPose(framePose(m.Frames[lo][k], first[b]), framePose(m.Frames[hi][k], first[b]), share)
	}
	return pose, true
}

// framePose is a sample of a bone, holding the tracks its first frame has.
func framePose(f [7]float32, first props.BonePose) props.BonePose {
	return props.BonePose{Position: props.Vec{f[0], f[1], f[2]}, Rotation: props.Quat{f[3], f[4], f[5], f[6]},
		HasPosition: first.HasPosition, HasRotation: first.HasRotation}
}

// guidOf is a GUID's text as the graph data writes it; 0 for none.
func guidOf(text string) uint64 {
	g, _ := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
	return g
}

// bonePoses are bone poses as the graph data writes them (graphmap's clipPoses and aimSheets frames): by bone number, a local
// translation "p" and rotation "q" where the clip has them.
type bonePoses map[string]struct {
	P *props.Vec  `json:"p"`
	Q *props.Quat `json:"q"`
}

func (rec bonePoses) poses(what string, file uint64) map[uint32]props.BonePose {
	pose := make(map[uint32]props.BonePose, len(rec))
	for key, b := range rec {
		bone, err := strconv.ParseUint(key, 10, 32)
		if err != nil {
			panic(fmt.Sprintf("graph: %s %016X: bone %q", what, file, key))
		}
		var p props.BonePose
		if b.P != nil {
			p.Position, p.HasPosition = *b.P, true
		}
		if b.Q != nil {
			p.Rotation, p.HasRotation = *b.Q, true
		}
		pose[uint32(bone)] = p
	}
	return pose
}

// AimSheets is how many aim sheets the data holds (graphmap.AimSheets).
func (s *Store) AimSheets() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.aimSheets) + len(s.aimDecoded)
}

// BakedRig is the baked rig of a set (props.BakedRig); nil for a set the data holds none of.
func (s *Store) BakedRig(set uint64) *props.BakedRig {
	if s == nil || set == 0 {
		return nil
	}
	s.mu.RLock()
	r, ok := s.rigs[set]
	_, held := s.rigsRaw[set]
	s.mu.RUnlock()
	if ok || !held {
		return r
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.rigs[set]; ok {
		return r
	}
	raw, ok := s.rigsRaw[set]
	if !ok {
		return nil
	}
	var rec struct {
		Bones   []uint32 `json:"bones"`
		Parents []int    `json:"parents"`
		Poses   []struct {
			C string  `json:"c"`
			N int     `json:"n"`
			S float64 `json:"s"`
			D []byte  `json:"d"`
		} `json:"poses"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		panic(fmt.Sprintf("graph: baked rig %016X does not decode: %v", set, err))
	}
	r = &props.BakedRig{Bones: rec.Bones, Parents: rec.Parents, List: make([]*props.BakedPose, len(rec.Poses)), Poses: make(map[uint64]*props.BakedPose, len(rec.Poses))}
	for k, p := range rec.Poses {
		if p.N == 0 {
			continue
		}
		clip, err := strconv.ParseUint(p.C, 0, 64)
		if err != nil {
			panic(fmt.Sprintf("graph: baked rig %016X: clip %q", set, p.C))
		}
		if len(p.D) != p.N*len(rec.Bones)*28 {
			panic(fmt.Sprintf("graph: baked rig %016X: clip %q has %d bytes for %d samples of %d bones", set, p.C, len(p.D), p.N, len(rec.Bones)))
		}
		data := make([]float32, len(p.D)/4)
		for i := range data {
			data[i] = math.Float32frombits(binary.LittleEndian.Uint32(p.D[i*4:]))
		}
		pose := &props.BakedPose{Samples: p.N, Seconds: p.S, Data: data}
		r.List[k] = pose
		if have := r.Poses[clip]; have == nil || have.Samples < p.N {
			r.Poses[clip] = pose
		}
	}
	if s.rigs == nil {
		s.rigs = map[uint64]*props.BakedRig{}
	}
	r = settle.Data(r)
	s.rigs[set] = r
	delete(s.rigsRaw, set)
	return r
}

// AimSheet is the aim sheet of a clip (by its file GUID, props.ClipGUID) that a set's aim grid poses a body with: every frame of
// the clip with, on each bone the sheet aims, only its rows (graphmap.AimSheets: the frames Sheet.Rows and Sheet.At read); nil for a clip the data holds no sheet of.
func (s *Store) AimSheet(clip uint64) *props.Sheet {
	if s == nil || clip == 0 {
		return nil
	}
	file := props.ClipGUID(clip)
	s.mu.RLock()
	sh, ok := s.aimDecoded[file]
	_, held := s.aimSheets[file]
	s.mu.RUnlock()
	if ok || !held {
		return sh
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sh, ok := s.aimDecoded[file]; ok {
		return sh
	}
	raw, ok := s.aimSheets[file]
	if !ok {
		return nil
	}
	var rec struct {
		Frames int `json:"frames"`
		Rows   map[string][]struct {
			F int         `json:"f"`
			P *props.Vec  `json:"p"`
			Q *props.Quat `json:"q"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		panic(fmt.Sprintf("graph: aim sheet %016X does not decode: %v", file, err))
	}
	sh = &props.Sheet{Frames: make([]map[uint32]props.BonePose, rec.Frames)}
	for f := range sh.Frames {
		sh.Frames[f] = map[uint32]props.BonePose{}
	}
	for key, rows := range rec.Rows {
		bone, err := strconv.ParseUint(key, 10, 32)
		if err != nil {
			panic(fmt.Sprintf("graph: aim sheet %016X: bone %q", file, key))
		}
		for _, r := range rows {
			if r.F < 0 || r.F >= rec.Frames || r.Q == nil {
				panic(fmt.Sprintf("graph: aim sheet %016X: bone %q row %d", file, key, r.F))
			}
			p := props.BonePose{Rotation: *r.Q, HasRotation: true}
			if r.P != nil {
				p.Position, p.HasPosition = *r.P, true
			}
			sh.Frames[r.F][uint32(bone)] = p
		}
	}
	if s.aimDecoded == nil {
		s.aimDecoded = map[uint64]*props.Sheet{}
	}
	sh.Frames = settle.Data(sh.Frames)
	s.aimDecoded[file] = sh
	delete(s.aimSheets, file)
	return sh
}
