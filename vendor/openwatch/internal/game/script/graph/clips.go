// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"math"
	"sort"
	"strconv"

	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
)

// Clip is a clip that a definition keeps for its collision (graphmap.clipsOf): where each bone that the collision hangs on is, in
// steps of equal time from the first frame of the animation to its last, both included.
type Clip struct {
	File    uint64  // the animation file's GUID
	Seconds float64 // its length
	FPS     float64 // the file's frame rate, for an idle clip whose file reads (a placeable's m_startFrame counts its frames); else 0

	moves map[uint32][]props.Vec  // each bone's translations, by bone number
	turns map[uint32][]props.Quat // each bone's rotations, by bone number
}

// Bones are the bones the clip moves, ascending.
func (c *Clip) Bones() []uint32 {
	var out []uint32
	for bone, moves := range c.moves {
		if len(moves) > 0 {
			out = append(out, bone)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Samples is the number of samples of one of the bones, 0 for a clip of no bone. In some doors' clips it is not the same for every bone.
func (c *Clip) Samples() int {
	for _, moves := range c.moves {
		return len(moves)
	}
	return 0
}

// PoseAt is where a bone is elapsed seconds into the clip; false for a bone the clip does not move. Before the start it holds the
// first sample and past the end the last, as a collision animation keeps its last pose.
//
// Known limit: a hold and a jump inside one step are spread over the whole step. Clip 0x3DEC (14 s, the doors 0x20E4 and 0x16B8)
// moves hulls by 12 m from one frame to the next at 8.27 s, which takes 0.32 s here.
func (c *Clip) PoseAt(bone uint32, elapsed float64) (props.BonePose, bool) {
	moves := c.moves[bone]
	if len(moves) == 0 {
		return props.BonePose{}, false
	}
	at, part := c.sampleAt(len(moves), elapsed)
	next := min(at+1, len(moves)-1)
	pose := props.BonePose{HasPosition: true}
	for i := range pose.Position {
		pose.Position[i] = moves[at][i] + (moves[next][i]-moves[at][i])*part
	}
	if turns := c.turns[bone]; len(turns) == len(moves) {
		pose.Rotation, pose.HasRotation = blendTurns(turns[at], turns[next], part), true
	}
	return pose, true
}

// sampleAt is the last of n samples at or before a time, and the part of the way to the next.
func (c *Clip) sampleAt(n int, elapsed float64) (int, float32) {
	if n == 1 || c.Seconds <= 0 || elapsed <= 0 {
		return 0, 0
	}
	at := elapsed / c.Seconds * float64(n-1)
	if at >= float64(n-1) {
		return n - 1, 0
	}
	whole := math.Floor(at)
	return int(whole), float32(at - whole)
}

// blendTurns is the rotation a part of the shorter way from a to b.
func blendTurns(a, b props.Quat, part float32) props.Quat {
	if a[0]*b[0]+a[1]*b[1]+a[2]*b[2]+a[3]*b[3] < 0 {
		b = props.Quat{-b[0], -b[1], -b[2], -b[3]}
	}
	var out props.Quat
	var sum float32
	for i := range out {
		out[i] = a[i] + (b[i]-a[i])*part
		sum += out[i] * out[i]
	}
	n := float32(math.Sqrt(float64(sum)))
	if n == 0 {
		return a
	}
	for i := range out {
		out[i] /= n
	}
	return out
}

// Poses are the poses of all the clip's bones at a time, as props.ModelShapesPosed takes them: each is the bone's own local
// transform (BonePose.Stored).
func (c *Clip) Poses(elapsed float64) map[uint32]props.BonePose { return c.PosesInto(nil, elapsed) }

// PosesInto is Poses written into out, emptied first (nil: a new map): a caller that poses every tick keeps one map.
func (c *Clip) PosesInto(out map[uint32]props.BonePose, elapsed float64) map[uint32]props.BonePose {
	if out == nil {
		out = make(map[uint32]props.BonePose, len(c.moves))
	} else {
		clear(out)
	}
	for bone := range c.moves {
		if pose, ok := c.PoseAt(bone, elapsed); ok {
			pose.Stored = true
			out[bone] = pose
		}
	}
	return out
}

// ClipOf is the clip a definition keeps under an alias, the asset reference by which the graphs name it (0x0C80...11 is a door's
// opening); false when it keeps none under it.
func (s *Store) ClipOf(definition, alias uint64) (*Clip, bool) {
	c, ok := s.clips[definition][alias]
	return c, ok
}

// OnlyClipOf is the clip of a definition that links one alias to a clip; false for none or several.
func (s *Store) OnlyClipOf(definition uint64) (*Clip, bool) {
	if len(s.clips[definition]) != 1 {
		return nil, false
	}
	for _, c := range s.clips[definition] {
		return c, true
	}
	return nil, false
}

// HasClips reports whether a definition keeps any clip.
func (s *Store) HasClips(definition uint64) bool { return len(s.clips[definition]) > 0 }

// readClips are the clips of a definition's record ("clips"), by alias.
func readClips(record data.Object) map[uint64]*Clip {
	out := map[uint64]*Clip{}
	for alias, raw := range data.Obj(record["clips"]) {
		out[data.GUID(alias)] = readClip(data.Obj(raw))
	}
	return out
}

// readClip is one clip of a record: {"clip", "seconds", "samples": {bone: [[x y z] ...]}, "rotations": {bone: [[x y z w] ...]}}.
func readClip(o data.Object) *Clip {
	c := &Clip{File: data.GUID(o["clip"]), Seconds: data.Float(o["seconds"]), FPS: data.Float(o["fps"]), moves: map[uint32][]props.Vec{}, turns: map[uint32][]props.Quat{}}
	for key, list := range data.Obj(o["samples"]) {
		bone, err := strconv.ParseUint(key, 10, 32)
		if err != nil {
			continue
		}
		var moves []props.Vec
		for _, item := range data.Lst(list) {
			var v props.Vec
			if readFloats(v[:], item) {
				moves = append(moves, v)
			}
		}
		c.moves[uint32(bone)] = moves
	}
	for key, list := range data.Obj(o["rotations"]) {
		bone, err := strconv.ParseUint(key, 10, 32)
		if err != nil {
			continue
		}
		var turns []props.Quat
		for _, item := range data.Lst(list) {
			var q props.Quat
			if readFloats(q[:], item) {
				turns = append(turns, q)
			}
		}
		c.turns[uint32(bone)] = turns
	}
	return c
}

// IdleClipOf is the idle animation a definition's collision hangs on, as a clip of those bones (graphmap's "idleClip"), when it has
// more than one sample: the client plays it on its own clock (match.solid.idleAt). False for a definition with none.
func (s *Store) IdleClipOf(definition uint64) (*Clip, bool) {
	c, ok := s.idles[definition]
	return c, ok
}
