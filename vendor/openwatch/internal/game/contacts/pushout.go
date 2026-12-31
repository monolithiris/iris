// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import "math"

// CapsuleFree reports whether no shape of the category is within radius of the segment a..b: the capsule probe's overlap
// query on the shapes of world.
func CapsuleFree(world *StaticWorld, a, b V3, radius float32, category int) bool {
	if world == nil {
		return true
	}
	low := V3{minps(a[0], b[0]) - radius, minps(a[1], b[1]) - radius, minps(a[2], b[2]) - radius}
	high := V3{maxps(a[0], b[0]) + radius, maxps(a[1], b[1]) + radius, maxps(a[2], b[2]) + radius}
	for _, s := range world.Query(to64(low), to64(high)) {
		if s.Mask&category != 0 && overlap(s, a, b, radius, category) {
			return false
		}
	}
	return true
}

// Push-out constants of (the capsule probe's depenetration): the capsule is made a quarter wider, grown
// in thirds, each step one character solve of 1/60 s, 5 rounds; the moved place counts
// when it is closer than half the segment plus the wide radius, squared, plus 0.004.
const (
	pushWiden   float32 = 1.25
	pushSteps           = 3
	pushDt              = 1.0 / 60
	pushRounds          = 5
	pushSlack   float32 = 0.004
	pushHalfLen float32 = 0.5
)

// PushOut is the capsule probe's depenetration: a character body stands at at with the capsule a..b (points from at)
// and radius*1.25, grown from a third to the whole size; each size is solved by a character move with no displacement
// . The body's last place is the answer when it moved
// less than |b-a|/2 + radius*1.25 (squared, + 0.004); false otherwise. Only an upright segment (a and b on the y axis
// through at) is solved: the character body stands upright (the probe's up is nil, (0,1,0), in every 1.74 instance).
func PushOut(world *StaticWorld, at, a, b V3, radius float32, category int) (V3, bool) {
	if a[0] != 0 || a[2] != 0 || b[0] != 0 || b[2] != 0 || world == nil {
		return at, false
	}
	key := pushKeyOf(at, a, b, radius, category)
	if got, ok, kept := world.keptPush(key); kept {
		return got, ok
	}
	got, ok := pushOut(world, at, a, b, radius, category)
	world.keepPush(pushAnswer{key: key, at: got, ok: ok, set: true})
	return got, ok
}

// pushKept is how many push-out answers a world keeps: a Translocator beacon that a wall blocks asks the same push-out at
// every update while it rests (the probe 0xC19 n17, nodes.probePlace), and one stall of 2026-11-28 spent 270 ms of a tick there.
const pushKept = 8

// pushKey is a push-out's inputs, the floats by their bits: the answer reads nothing else (the world's shapes are set once,
// NewStaticWorld, and what its meshes make when first needed is the same whenever it is made), so equal bits give equal answers.
type pushKey struct {
	bits     [10]uint32 // at, a, b, radius
	category int
}

type pushAnswer struct {
	key pushKey
	at  V3
	ok  bool
	set bool
}

func pushKeyOf(at, a, b V3, radius float32, category int) pushKey {
	k := pushKey{category: category}
	for i, f := range [10]float32{at[0], at[1], at[2], a[0], a[1], a[2], b[0], b[1], b[2], radius} {
		k.bits[i] = math.Float32bits(f)
	}
	return k
}

func (w *StaticWorld) keptPush(key pushKey) (V3, bool, bool) {
	w.pushMu.Lock()
	defer w.pushMu.Unlock()
	for _, p := range w.pushes {
		if p.set && p.key == key {
			return p.at, p.ok, true
		}
	}
	return V3{}, false, false
}

func (w *StaticWorld) keepPush(p pushAnswer) {
	w.pushMu.Lock()
	w.pushes[w.pushSet%pushKept] = p
	w.pushSet++
	w.pushMu.Unlock()
}

// pushOut is PushOut's solve.
func pushOut(world *StaticWorld, at, a, b V3, radius float32, category int) (V3, bool) {
	wide := radius * pushWiden
	cur := at
	var body *CharacterBody
	for i := 1; i <= pushSteps; i++ {
		s := float32(i) * float32(1.0/3)
		r := wide * s
		low := a[1]*s - r // the body's foot below at: its capsule starts r above the foot
		top := (b[1]-a[1])*s + r
		if body == nil {
			body = NewCharacterBody(r, top, world, category)
		} else {
			body.SetCapsule(r, top)
		}
		body.Teleport(V3{cur[0], cur[1] + low, cur[2]})
		got := body.Move(V3{}, pushDt, pushRounds, false).Position
		cur = V3{got[0], got[1] - low, got[2]}
	}
	seg := sub(b, a)
	reach := float32(math.Sqrt(float64(dot(seg, seg))))*pushHalfLen + wide
	d := sub(at, cur)
	if dot(d, d) < reach*reach+pushSlack {
		return cur, true
	}
	return at, false
}
