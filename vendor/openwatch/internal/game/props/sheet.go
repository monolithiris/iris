// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"math"
	"sort"
	"sync"
)

// Sheet is an aim sheet: every frame of a clip whose frames are additive poses over the aim (the identity frame the level,
// straight ahead aim), by bone number. Its rows are the frames whose bones turn about the vertical by nothing (the column
// straight ahead); each row's pitch is the one its bones' rotations give (Rows).
type Sheet struct {
	Frames []map[uint32]BonePose
	// rows are Rows of each bone At asked, by bone: the frames do not change once the sheet is made, and a body's aim asks At
	// for its bones at every tick (the sheets are the graph data's, shared by the matches)
	rows sync.Map
}

// SheetOf is a clip's frames as a sheet (PoseAt at each frame).
func SheetOf(c *Clip) *Sheet {
	s := &Sheet{}
	for f := 0; f < c.Frames; f++ {
		s.Frames = append(s.Frames, c.PoseAt(float64(f)/math.Max(c.FPS, 1e-6)))
	}
	return s
}

// SheetRow is a row of a sheet: the frame of the straight-ahead column and the pitch it turns the bone by (radians, up
// positive: the bone's +z raised).
type SheetRow struct {
	Frame int
	Pitch float64
}

// Rows are the sheet's straight-ahead frames for a bone, by ascending pitch: the frames whose rotation of the bone keeps its +x
// within half a degree (a turn about +x alone), each with the pitch its +z then has. None when the sheet has no track of the bone.
func (s *Sheet) Rows(bone uint32) []SheetRow {
	var rows []SheetRow
	for f, pose := range s.Frames {
		p, ok := pose[bone]
		if !ok || !p.HasRotation {
			continue
		}
		right := rotate32(p.Rotation, Vec{1, 0, 0})
		if float64(right[0]) < math.Cos(0.5*math.Pi/180) {
			continue
		}
		fwd := rotate32(p.Rotation, Vec{0, 0, 1})
		rows = append(rows, SheetRow{Frame: f, Pitch: math.Atan2(float64(fwd[1]), float64(fwd[2]))})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Pitch < rows[j].Pitch })
	return rows
}

// At is the additive pose of the sheet for a bone at an aim pitch (radians, up positive): the two rows either side of the
// pitch blended by how far it lies between their pitches (positions linearly, rotations by the normalised linear blend, as
// PoseAt), the end row past either end. HYPOTHESIS (the client's aim evaluator for the live pose is not traced, wt1/rp2:
// never runs in game): the rows blend linearly by angle. False when the sheet has no row of the bone.
func (s *Sheet) At(bone uint32, pitch float64) (BonePose, bool) {
	var rows []SheetRow
	if kept, ok := s.rows.Load(bone); ok {
		rows = kept.([]SheetRow)
	} else {
		rows = s.Rows(bone)
		s.rows.Store(bone, rows)
	}
	if len(rows) == 0 {
		return BonePose{}, false
	}
	pose := func(r SheetRow) BonePose { return s.Frames[r.Frame][bone] }
	if pitch <= rows[0].Pitch {
		return pose(rows[0]), true
	}
	for i := 1; i < len(rows); i++ {
		if pitch <= rows[i].Pitch {
			a, b := pose(rows[i-1]), pose(rows[i])
			f := float32((pitch - rows[i-1].Pitch) / math.Max(rows[i].Pitch-rows[i-1].Pitch, 1e-9))
			return BlendPose(a, b, f), true
		}
	}
	return pose(rows[len(rows)-1]), true
}

func BlendPose(a, b BonePose, f float32) BonePose {
	out := a
	if a.HasPosition && b.HasPosition {
		out.Position = Vec{a.Position[0] + (b.Position[0]-a.Position[0])*f, a.Position[1] + (b.Position[1]-a.Position[1])*f, a.Position[2] + (b.Position[2]-a.Position[2])*f}
	}
	if a.HasRotation && b.HasRotation {
		x, y := a.Rotation, b.Rotation
		if x[0]*y[0]+x[1]*y[1]+x[2]*y[2]+x[3]*y[3] < 0 {
			y = Quat{-y[0], -y[1], -y[2], -y[3]}
		}
		r := Quat{x[0] + (y[0]-x[0])*f, x[1] + (y[1]-x[1])*f, x[2] + (y[2]-x[2])*f, x[3] + (y[3]-x[3])*f}
		if n := float32(math.Sqrt(float64(r[0]*r[0] + r[1]*r[1] + r[2]*r[2] + r[3]*r[3]))); n > 0 {
			r = Quat{r[0] / n, r[1] / n, r[2] / n, r[3] / n}
		}
		out.Rotation = r
	}
	return out
}

// Scaled is an additive pose at a weight: the position scaled and the rotation normalised between none and its own.
func Scaled(add BonePose, weight float32) BonePose {
	for i := range add.Position {
		add.Position[i] *= weight
	}
	q := add.Rotation
	if q[3] < 0 {
		q = [4]float32{-q[0], -q[1], -q[2], -q[3]}
	}
	q[0], q[1], q[2], q[3] = q[0]*weight, q[1]*weight, q[2]*weight, q[3]*weight+1-weight
	if n := float32(math.Sqrt(float64(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]))); n > 0 {
		q[0], q[1], q[2], q[3] = q[0]/n, q[1]/n, q[2]/n, q[3]/n
	}
	add.Rotation = q
	return add
}

// Add puts an additive pose on a bone's local pose: the positions summed and the rotation base * add. MEASURED on the client's
// own hit shapes of a standing Roadhog (stand clip 0x130A, delta 0x120B): 4 to 9 mm with base * add, 2 to 4 cm with add * base.
func Add(base, add BonePose) BonePose {
	out := base
	if add.HasPosition {
		// In the base bone's own frame. MEASURED on the client's hit shapes: Junkrat's 0x2CB4, which moves his hips 6.7 cm over a base turned
		// 33 degrees, goes from 1.8 cm to 0.2 cm, and the clip time that fits each shot then runs at the clip's rate.
		moved := add.Position
		if base.HasRotation {
			moved = rotate32(base.Rotation, moved)
		}
		out.Position = Vec{base.Position[0] + moved[0], base.Position[1] + moved[1], base.Position[2] + moved[2]}
		out.HasPosition = true
	}
	if add.HasRotation {
		if base.HasRotation {
			out.Rotation = multiply(base.Rotation, add.Rotation)
		} else {
			out.Rotation = add.Rotation
		}
		out.HasRotation = true
	}
	return out
}

// Bones are the bones any frame of the sheet has a pose of.
func (s *Sheet) Bones() map[uint32]bool {
	out := map[uint32]bool{}
	for _, pose := range s.Frames {
		for b := range pose {
			out[b] = true
		}
	}
	return out
}
