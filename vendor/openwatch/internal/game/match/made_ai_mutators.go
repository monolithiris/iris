// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// separation is the velocity STUStatescriptStateMoveMutatorBoidSeparation adds, as a share of the unit's speed: the mean
// of the offsets from the neighbours within reach, made a unit vector and scaled by the weight. It does not fade with distance: one
// neighbour at the edge of reach pushes as hard as one at the unit's feet.
func separation(at [3]float64, neighbours [][3]float64, reach, weight float64) [2]float64 {
	var away [3]float64
	for _, other := range neighbours {
		if math.Hypot(flat(at, other), at[1]-other[1]) <= reach {
			away[0] += at[0] - other[0]
			away[1] += at[1] - other[1]
			away[2] += at[2] - other[2]
		}
	}
	length := math.Hypot(math.Hypot(away[0], away[1]), away[2])
	if length == 0 {
		return [2]float64{}
	}
	return [2]float64{away[0] / length * weight, away[2] / length * weight}
}

// sineWeave is the sideways velocity STUStatescriptStateMoveMutatorSineWave adds after seconds of it, as a share of the unit's speed
// (client, run in: 0.5, 0.5 and phase 0 give sin(0.5 t) / 2).
func sineWeave(mutators driver.MoveMutators, seconds float64) float64 {
	return mutators.SineAmplitude * math.Sin(mutators.SineFrequency*seconds+mutators.SinePhase)
}

// mutatedWay is the velocity of a made unit heading along way, as a share of its speed, once its move mutators have added theirs. The
// sideways axis is the client's, up x way. RECONSTRUCTION of two things the client's update functions leave out: they each write an offset
// and the loop that adds them up is not found, and the units its neighbour table (component 92) holds are not found: here the other
// living units of the team.
func (m *Match) mutatedWay(e *entities.Entity, drive *botDrive, goal [3]float64, way [2]float64, segment float64) [2]float64 {
	mutators := m.made.MoveMutators(e.ID)
	var neighbours [][3]float64
	if mutators.SeparationReach > 0 {
		for other := range m.made.Each() {
			if other != e && other.Mover() != nil && !other.Died() && !other.Gone() && m.madeTeam(other) == m.madeTeam(e) {
				neighbours = append(neighbours, other.Mover().Position)
			}
		}
	}
	drive.follow, _ = m.mirrorPush(mutators.Mirror, e.Mover().WalkSpeed())
	grid, at := m.navigation(), e.Mover().Position
	combined := mutateWay(grid, at, goal, neighbours, mutators, drive, way)
	if grid == nil || !mutators.Edges.On {
		return combined
	}
	lookahead := min(segment, float64(mutators.Edges.Lookahead))
	return supportedWay(grid, f32x3(at), way, combined, lookahead)
}

// supportedWay keeps the route heading when a mutation alone crosses a floor edge.
// This constraint is inferred from the authored AvoidEdges request.
func supportedWay(floor floorWalker, at [3]float32, route, combined [2]float64, lookahead float64) [2]float64 {
	speed := math.Hypot(combined[0], combined[1])
	if combined == route || lookahead <= 0 || speed == 0 {
		return combined
	}
	at[1] += float32(clientconst.Default().Number("ai.avoid_edges.cast_lift"))
	reaches := func(heading [2]float64, length float64) bool {
		end := add3(at, [3]float32{float32(heading[0] * length), 0, float32(heading[1] * length)})
		return floor.WalkFloor(at, end).T >= 1
	}
	if !reaches(combined, lookahead/speed) && reaches(route, lookahead) {
		return route
	}
	return combined
}

func mutateWay(grid *nav.Grid, at, goal [3]float64, neighbours [][3]float64, mutators driver.MoveMutators, drive *botDrive, way [2]float64) [2]float64 {
	push := separation(at, neighbours, mutators.SeparationReach, mutators.SeparationWeight)
	push[0], push[1] = push[0]+drive.follow[0], push[1]+drive.follow[1]
	drive.sineSeconds += world.TickSeconds
	weave := sineWeave(mutators, drive.sineSeconds)
	var edge [2]float64
	if mutators.Edges.On && grid != nil {
		edge = drive.edges.avoid(grid, mutators.Edges, f32x3(at), f32x3(goal), way, float32(world.TickSeconds))
	}
	return [2]float64{way[0] + push[0] + way[1]*weave + edge[0], way[1] + push[1] - way[0]*weave + edge[1]}
}

// formation is the velocity STUStatescriptStateMoveMutatorFormation adds, as a share of the unit's speed: the update
// in its float32 arithmetic. With the leader within the distance (|leader - self|^2 <= within^2,
// the places of the two entities' transforms), the way (self's end - self) - (leader's end - leader), made a unit vector (none
// under 1.17549435e-36 squared): the follower keeps the offset between their two places equal to the one between their ends.
// An end is the last point of the entity's path on its movement component, its place when it
// has none. The client then scales it by the pawn's speed (+0x70), which a share leaves out.
func formation(self, selfEnd, leader, leaderEnd [3]float32, within float32) [2]float64 {
	d := [3]float32{leader[0] - self[0], leader[1] - self[1], leader[2] - self[2]}
	if d[0]*d[0]+d[1]*d[1]+d[2]*d[2] > within*within {
		return [2]float64{}
	}
	w := [3]float32{d[0] + selfEnd[0] - leaderEnd[0], d[1] + selfEnd[1] - leaderEnd[1], d[2] + selfEnd[2] - leaderEnd[2]}
	s := w[0]*w[0] + w[1]*w[1] + w[2]*w[2]
	if s < 1.17549435e-36 {
		return [2]float64{}
	}
	n := float32(math.Sqrt(float64(s)))
	return [2]float64{float64(w[0] / n), float64(w[2] / n)}
}

// edgeWatch is what the edge mutator's object keeps between updates: the time left to its next casts (+0x2C) and the
// goal and place it last cast from (+0x30, +0x40); its constructor starts them at 0.
type edgeWatch struct {
	left     float32
	goal, at [3]float32
}

// avoid is the velocity STUStatescriptStateMoveMutatorAvoidEdges adds, as a share of the unit's speed: the update (console
// build) in its float32 arithmetic. Its way must be a unit vector off the vertical (|way.up| < 0.996, ||way|^2 - 1| <
// 0.008), here a horizontal one. The side is up x way (normalized; (1, 0, 0) for none). The time left loses the frame; when it falls
// below 0, or the goal moved more than 0.00011920929 squared, or the pawn more than Moved squared, it is set to Period, the goal and
// place are kept and it casts: a floor walk from the place lifted 0.1 along the way
// Lookahead ahead, then from the point that walk reached, lifted 0.1, half the width along the side, and from that point unlifted half
// the width against the side. A side whose walk stopped short is the distance from the walk's start to where it stopped, else 999
// (the frames it does not cast both are). When exactly one side is nearer than half the width the push is (1 - half / nearer) x
// Weight along the side, against it when the side ahead of the way's right is the nearer; the client then scales it by the
// pawn's speed, which a share leaves out. The sign of that push (toward the nearer stop) follows the steering convention;
// the loop that sums mutator offsets is inferred (as for the
// separation, which writes the way away from its neighbours to the same +0x80). HYPOTHESIS: the client's walk returns true
// when it stops short, which nav.Grid.WalkFloor gives as T < 1.
func (w *edgeWatch) avoid(grid floorWalker, e driver.EdgeAvoidance, at, goal [3]float32, way [2]float64, dt float32) [2]float64 {
	c := clientconst.Default()
	none := float32(c.Number("ai.avoid_edges.clear"))
	lift := float32(c.Number("ai.avoid_edges.cast_lift"))
	dir := [3]float32{float32(way[0]), 0, float32(way[1])}
	if s := dir[0]*dir[0] + dir[2]*dir[2]; float32(math.Abs(float64(s-1))) >= 0.008 {
		return [2]float64{}
	}
	side := [3]float32{dir[2], 0, -dir[0]}
	if n := float32(math.Sqrt(float64(side[0]*side[0] + side[2]*side[2]))); n > 0 {
		side = [3]float32{side[0] / n, 0, side[2] / n}
	} else {
		side = [3]float32{1, 0, 0}
	}
	w.left -= dt
	half := e.Width * 0.5
	right, left := none, none
	if w.left < 0 || floatDist2(goal, w.goal) > 0.00011920929 || floatDist2(at, w.at) > e.Moved {
		w.left, w.goal, w.at = e.Period, goal, at
		up := [3]float32{0, lift, 0}
		start := add3(at, up)
		reached := grid.WalkFloor(start, add3(add3(at, scale3(dir, e.Lookahead)), up)).Point
		from := add3(reached, up)
		if walk := grid.WalkFloor(from, add3(from, scale3(side, half))); walk.T < 1 {
			right = float32(math.Sqrt(float64(floatDist2(from, walk.Point))))
		}
		if walk := grid.WalkFloor(reached, add3(reached, scale3(side, -half))); walk.T < 1 {
			left = float32(math.Sqrt(float64(floatDist2(reached, walk.Point))))
		}
	}
	if (half > left) == (half > right) {
		return [2]float64{}
	}
	nearer := min(right, left)
	if nearer == 0 {
		return [2]float64{} // the walk stopped where it began: the formula divides by it, and an infinite push made the unit's command garbage
	}
	push := (1 - half/nearer) * e.Weight
	if right < left {
		push = -push
	}
	return [2]float64{float64(push * side[0]), float64(push * side[2])}
}

// floorWalker walks the navigation's floor (nav.Grid.WalkFloor).
type floorWalker interface {
	WalkFloor(start, end [3]float32) nav.FloorWalk
}

func floatDist2(a, b [3]float32) float32 {
	d0, d1, d2 := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return d0*d0 + d1*d1 + d2*d2
}

func add3(a, b [3]float32) [3]float32 { return [3]float32{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func scale3(a [3]float32, k float32) [3]float32 { return [3]float32{a[0] * k, a[1] * k, a[2] * k} }
