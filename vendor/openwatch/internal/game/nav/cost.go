// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "math"

// The cost of a way's step, ported from the client's path search (PC build: the start node, the expansion, the
// relaxation with its transition base and its heuristic sum; the 's relaxation is the
// same function by its arguments, the search's fields it fills and its constants). All of it is float32, in the PC build's order:
//
//	m = (p + c) * 0.5, d = |e - p| + |m - p| (e: the middle of the step that reached p, or the search's start)
//	base = (1 - v) * 4 + the sum of the constraints' costs; a constraint that refuses the candidate drops it
//	base += 2 + 2 * r * 2^-32 for a transition of type 2 or 3 (r: the next 32-bit random number)
//	base += d + 16 when the node p stands inside a volume (its kind byte +0x38 is 2)
//	g = base + g(p), f = g + 1.1 * (the goals' and the constraints' heuristics at m)
//
// The start node has g 0 and f 1.1 * the heuristics at the start. A node already open takes the step only when its f is not
// lower; a closed node never does.
//
// What the client leaves to the classes behind its virtual calls, which were not read, is the server's (INFERRED, research
// A4-path-cost):
// - the candidate's value v (the candidate's slot +0x30, asked with the search's walker): 1 for a voxel, 0 for one within the
// caller's clearance of the walkable set's edge (the one input the grid has that ranks a voxel), so that a way keeps to the middle
// of a passage;
// - the goal's heuristic (a goal's slot +0x30): the straight distance from m to the goal voxel's point;
// - the transition types: a step of the floor walk is type 0, a crossed gap 2, a jump up a ledge 3;
// - the volumes of the kind byte: the boxes a way does not enter (Box), so a walker
// that stands in one walks out of it, paying d + 16 a step, and a way from outside never enters one (drops a candidate in a
// volume when the node's kind is 1);
// - r: a generator of the search's own seeded by its two ends (pathRandom), as the client's per-thread pool is not the
// server's to share.
//
// The constraints' costs: the client's "Distance Constraint" costs d (slot 4, its cost is the search's
// field +0x170, d) with no heuristic; its "Avoid Spawn Blockers" and "Sphere Dir" have the same zero heuristic. That
// the walk's search holds the Distance Constraint is INFERRED (it is the client's one constraint that pays for length; without it a
// way pays nothing for being long). A data constraint (Constraint) costs d times its extra cost, INFERRED as before (rules.go).

const (
	candidateWeight = float32(4)   // , the float
	leapBase        = float32(2)   // , the float
	insideExtra     = float32(16)  // , the float
	heuristicWeight = float32(1.1) // and, the float
	randomUnit      = float32(2.328306e-10)
)

// transition is a candidate's transition type (the node's byte +0x3A): what kind of step reaches it.
type transition uint8

// The transition types the server gives its steps (INFERRED, see above).
const (
	stepWalk transition = 0
	stepGap  transition = 2
	stepJump transition = 3
)

// pathRandom is the stand-in for the client's per-thread random pool: a xorshift generator seeded by the search's two ends, so that the
// same search finds the same way.
type pathRandom uint32

func newPathRandom(start, goal Voxel) pathRandom {
	r := pathRandom(uint32(voxelKey(start)*0x9E3779B1^voxelKey(goal)*0x85EBCA6B) | 1)
	return r
}

func (r *pathRandom) next() uint32 {
	x := uint32(*r)
	x ^= x << 13
	x ^= x >> 17
	x ^= x << 5
	*r = pathRandom(x)
	return x
}

func length32(a, b [3]float32) float32 {
	x, y, z := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return float32(math.Sqrt(float64(x*x + y*y + z*z)))
}

func middle(a, b [3]float32) [3]float32 {
	return [3]float32{(a[0] + b[0]) * 0.5, (a[1] + b[1]) * 0.5, (a[2] + b[2]) * 0.5}
}

// relaxation is one candidate of the relaxation: e the middle of the step that reached the node p (or the search's start), c the candidate's
// point and at its voxel, edge whether the candidate lies within the clearance of the walkable set's edge, rules the walker's data
// constraints, kind its transition, inside whether p stands in a volume.
type relaxation struct {
	e, p, c [3]float32
	at      Voxel
	edge    bool
	rules   *Rules
	kind    transition
	inside  bool
}

// cost is what the step adds to g, and the middle m at which the heuristics are read.
func (s relaxation) cost(r *pathRandom) (float32, [3]float32) {
	m := middle(s.p, s.c)
	d := length32(s.e, s.p) + length32(m, s.p)
	v := float32(1)
	if s.edge {
		v = 0
	}
	base := (1-v)*candidateWeight + s.rules.costs(s.at, d)
	if s.kind == stepGap || s.kind == stepJump {
		base += float32(r.next())*randomUnit*leapBase + leapBase
	}
	if s.inside {
		base += d + insideExtra
	}
	return base, m
}

// weighed is f from g and the heuristic at m.
func weighed(g, h float32) float32 { return h*heuristicWeight + g }
