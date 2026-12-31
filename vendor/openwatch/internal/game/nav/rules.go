// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "math"

// What a walker's own data asks of its way: how far it leaves the floor walk's step (Leaps) and where the way pays more or does not go
// (Constraint). The data's classes have no client code (no PC, no runtime record on the console for
// STUStatescriptStateMovementAspect_JumpDown, _JumpUp and STUStatescriptStatePathConstraint_DistanceFromTarget): the readings below are
// the server's, INFERRED from the classes' names and fields (gap-ai-path-constraints). The way search they feed is the client's (cost.go).

// Leaps are how far a walker's way leaves the floor walk's step, in metres: Down the most it drops across a gap
// (STUStatescriptStateMovementAspect_JumpDown m_maxJumpHeight), Up the most it jumps up a ledge (_JumpUp m_maxJumpHeight). A walker whose
// data names no JumpUp still takes the rises of JumpRiseLow voxels (0.7 m), which the mover walks up (MEASURED, 0.8 m: see JumpRiseLow);
// one whose data names no JumpDown drops one voxel, the step's own.
type Leaps struct{ Down, Up float32 }

// StandInLeaps are the leaps of a walker no data gives any (a filler bot, a hand-driven unit): BridgeDrop voxels down and JumpRiseTop up,
// the server's stand-ins as before (HYPOTHESIS, MEASURED: see BridgeDrop and JumpRiseTop).
var StandInLeaps = Leaps{Down: BridgeDrop * VoxelY, Up: JumpRiseTop * VoxelY}

// drop is the most voxels down a gap's landing may lie: at least the step's one.
func (l Leaps) drop() int { return max(1, int(math.Floor(float64(l.Down/VoxelY)+1e-6))) }

// rise is the most voxels up a jump may land: at least JumpRiseLow, which a walker walks up.
func (l Leaps) rise() int { return max(JumpRiseLow, int(math.Floor(float64(l.Up/VoxelY)+1e-6))) }

// Constraint is a part of the world a way pays more to cross, or does not enter at all: STUStatescriptStatePathConstraint_DistanceFromTarget
// {m_targetPos, m_radius, m_height, m_minExtraCost, m_maxExtraCost, m_rejectInside} with m_usage PATHFIND (STUAIPathEvalUsage 0; the
// enum's other value, POINTFIND 1, is the destination's, and no instance of the data names it). INFERRED: the part is the upright
// cylinder of Radius around Center reaching Height up and down; a step into it costs its length times one plus the extra cost, which
// grows from MinExtra at the rim to MaxExtra at the centre; with RejectInside the way does not enter it, and a walker that stands in
// it has no way (the search's failure CONSTRAINT_INITIAL_REJECTION, STUAIPathFindFailureReason 9, names that case: DATA, the enum the
// client registers).
type Constraint struct {
	Center             [3]float32
	Radius, Height     float32
	MinExtra, MaxExtra float32
	RejectInside       bool
}

// inside reports whether a point is in the constraint's part, and how far from its axis.
func (c Constraint) inside(p [3]float32) (float32, bool) {
	dx, dz := p[0]-c.Center[0], p[2]-c.Center[2]
	d := float32(math.Sqrt(float64(dx*dx + dz*dz)))
	return d, d <= c.Radius && abs32(p[1]-c.Center[1]) <= c.Height
}

// Rules are what a walker's data asks of one way search: its leaps and its constraints.
type Rules struct {
	Leaps       Leaps
	Constraints []Constraint
	Ends        *Ends // where the asker's ways that fell short ended; nil: the grid's own
}

// standIn are the rules of a walker no data gives any.
var standIn = Rules{Leaps: StandInLeaps}

// rejects reports whether a constraint keeps the way out of a voxel.
func (r Rules) rejects(v Voxel) bool {
	for _, c := range r.Constraints {
		if _, in := c.inside(v.Point()); in && c.RejectInside {
			return true
		}
	}
	return false
}

// keepsOut reports whether a line pulled straight between two voxels' points stays out of every part a constraint keeps the way out of.
func (r Rules) keepsOut(a, b [3]float32) bool {
	for _, c := range r.Constraints {
		if !c.RejectInside || abs32(a[1]-c.Center[1]) > c.Height && abs32(b[1]-c.Center[1]) > c.Height {
			continue
		}
		dx, dz := b[0]-a[0], b[2]-a[2]
		t := float32(0)
		if l := dx*dx + dz*dz; l > 0 {
			t = min(1, max(0, ((c.Center[0]-a[0])*dx+(c.Center[2]-a[2])*dz)/l))
		}
		x, z := a[0]+dx*t-c.Center[0], a[2]+dz*t-c.Center[2]
		if x*x+z*z <= c.Radius*c.Radius {
			return false
		}
	}
	return true
}

// costs is the sum of the constraints' costs of a step of length d into the voxel: first the
// Distance Constraint's d (cost.go), then each data constraint's d times its extra cost there.
func (r *Rules) costs(v Voxel, d float32) float32 {
	sum := d
	for _, c := range r.Constraints {
		at, in := c.inside(v.Point())
		if !in || c.RejectInside || c.Radius <= 0 {
			continue
		}
		near := 1 - at/c.Radius
		sum += d * (c.MinExtra + (c.MaxExtra-c.MinExtra)*near)
	}
	return sum
}
