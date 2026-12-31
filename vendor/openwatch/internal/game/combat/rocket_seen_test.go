// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Catches: a projectile step that skips a body its cast would meet (firstHit's reach test). Every hit traceCrit gives, thin or
// grown, lies within the body's reach (Target.reach) plus the grow of its feet: bodies of capsule volumes turned by a yaw or by a
// turn of any size, the plain capsule, rays from all round and along the volumes' axes. Hulls and meshes have no reach.
func TestAStepsCastNeverMeetsABodyPastItsReach(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	unit := func() Vec {
		v := Vec{rng.NormFloat64(), rng.NormFloat64(), rng.NormFloat64()}
		l := math.Sqrt(dot(v, v))
		return Vec{v[0] / l, v[1] / l, v[2] / l}
	}
	hits := 0
	for i := 0; i < 50000; i++ {
		body := Target{Feet: Vec{rng.Float64()*4 - 2, rng.Float64() - 0.5, rng.Float64()*4 - 2}, Height: 0.5 + 2*rng.Float64(), Radius: 0.1 + 0.5*rng.Float64(),
			Yaw: rng.Float64() * 2 * math.Pi}
		if i%3 != 0 {
			for range 1 + rng.IntN(6) {
				a := Vec{rng.Float64() - 0.5, 2 * rng.Float64(), rng.Float64() - 0.5}
				b := a
				if rng.IntN(4) != 0 {
					b = Vec{a[0] + rng.Float64() - 0.5, a[1] + rng.Float64() - 0.5, a[2] + rng.Float64() - 0.5}
				}
				body.Volumes = append(body.Volumes, Volume{A: a, B: b, Radius: 0.3 * rng.Float64()})
			}
			if i%5 == 0 {
				s := 0.5 + rng.Float64() // a turn of any size
				q := unit()
				body.Turn = [4]float64{q[0] * s * 0.6, q[1] * s * 0.6, q[2] * s * 0.6, s * 0.8}
			}
		}
		from := Vec{body.Feet[0] + 6*rng.Float64() - 3, body.Feet[1] + 4*rng.Float64() - 1, body.Feet[2] + 6*rng.Float64() - 3}
		aim := Vec{body.Feet[0] + 1.5*rng.Float64() - 0.75 - from[0], body.Feet[1] + 2*rng.Float64() - from[1], body.Feet[2] + 1.5*rng.Float64() - 0.75 - from[2]}
		far := math.Sqrt(dot(aim, aim))
		direction := Vec{aim[0] / far, aim[1] / far, aim[2] / far} // mostly at the body
		length := far * (0.3 + rng.Float64())
		if i%4 == 0 {
			direction = unit()
		}
		if i%7 == 0 && len(body.Volumes) > 0 { // along a volume's axis: the capsule cast's near-parallel case
			v := body.Volumes[0]
			if axis := (Vec{v.B[0] - v.A[0], v.B[1] - v.A[1], v.B[2] - v.A[2]}); dot(axis, axis) > 1e-6 {
				w := body.toWorldDirection(axis)
				l := math.Sqrt(dot(w, w))
				direction = unit()
				direction = Vec{w[0]/l + 1e-5*direction[0], w[1]/l + 1e-5*direction[1], w[2]/l + 1e-5*direction[2]}
				l = math.Sqrt(dot(direction, direction))
				direction = Vec{direction[0] / l, direction[1] / l, direction[2] / l}
			}
		}
		grow := 0.0
		if i%2 == 0 {
			grow = 0.5 * rng.Float64()
		}
		if _, _, _, _, ok := body.traceCrit(from, direction, length, grow); ok {
			hits++
			if gap := SegmentDistance(body.Feet, from, Along(from, direction, length)) - body.reach(); gap > grow+reachSlack {
				t.Fatalf("case %d: a hit %.6f m past the reach %.3f (grow %.3f)", i, gap-grow, body.reach(), grow)
			}
		}
	}
	t.Logf("%d hits", hits)
	if hits < 5000 {
		t.Fatalf("only %d hits: the cases miss the bodies", hits)
	}
	for _, v := range []Volume{{Planes: [][4]float64{{0, 1, 0, 1}}}, {Triangles: [][3]int32{{0, 1, 2}}}} {
		if r := (&Target{Volumes: []Volume{v}}).reach(); !math.IsInf(r, 1) {
			t.Errorf("a hull or mesh volume has a reach of %v", r)
		}
	}
}

// Catches: the ring of a body's kept ticks (kept) holding other ticks than the newest History the list it replaced kept, or the
// hit test (seen) reading one older than those: a rewind past the oldest takes the oldest of the newest History.
func TestABodysKeptTicksAreTheNewestHistory(t *testing.T) {
	var h []historyEntry
	for tick := range 5 * History {
		h = kept(h, historyEntry{tick: tick, feet: Vec{float64(tick), 0, 0}})
		newest := h[max(0, len(h)-History):]
		if want := min(tick+1, History); len(newest) != want || newest[0].tick != tick+1-want || newest[want-1].tick != tick {
			t.Fatalf("tick %d: kept ticks %d to %d (%d), want the newest %d", tick, newest[0].tick, newest[len(newest)-1].tick, len(newest), want)
		}
		if cap(h) != 2*History {
			t.Fatalf("tick %d: the ring grew to %d", tick, cap(h))
		}
	}
	c := &Combat{history: map[uint32][]historyEntry{7: h}}
	if oldest, got := len(h)-History, c.seen(Target{Entity: 7}, 0).Feet[0]; got != float64(h[oldest].tick) {
		t.Errorf("a rewind past the kept ticks met the body at tick %v, want the oldest of the newest History, %d", got, h[oldest].tick)
	}
}

// Catches: a player's projectile meeting a running body where the server has it now, not where the shooter's client drew it in
// the frame the projectile flies in (live 20261107-1032: Hanzo arrows the stock client stuck in moving bots dealt nothing).
func TestAPlayersProjectileMeetsTheBodiesWhereHisClientDrewThem(t *testing.T) {
	c := &Combat{history: map[uint32][]historyEntry{7: {
		{tick: 100, feet: Vec{0, 0, 10}, height: 2},
		{tick: 101, feet: Vec{0.1, 0, 10}, height: 2},
		{tick: 102, feet: Vec{0.2, 0, 10}, height: 2},
		{tick: 103, feet: Vec{0.3, 0, 10}, height: 2},
		{tick: 104, feet: Vec{0.4, 0, 10}, height: 2},
	}}}
	now := Target{Entity: 7, Feet: Vec{0.4, 0, 10}, Height: 2, Radius: 0.3, EndsPierce: true}
	// the step from frame 104 (r.frame counted it already: 105) of a launch 3 frames behind
	r := &Rocket{Shooter: plain{}, framed: true, frame: 105, viewBack: 3}
	if got := c.shownTo(r, now).Feet[0]; got < 0.1-1e-9 || got > 0.1+1e-9 {
		t.Errorf("the body met at x %.3f, want 0.100 (frame 104 less a 3-frame view delay)", got)
	}
	if got := c.shownTo(&Rocket{Shooter: plain{}, frame: 105}, now); got.Feet != now.Feet {
		t.Errorf("a projectile with no view delay (a bot's) met the body at %v, want where it stands", got.Feet)
	}
}
