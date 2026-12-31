// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"slices"

	"openwatch/internal/game/contacts"
)

// The pushes a graph's movement actions and states give the velocity. The client runs them (0xc31870, in Mover_step 0xc3b1d0)
// after gravity (0xc32100) and before the move (0xc3d9c0). An entry acts in the frames from Start on and before End, and the phase
// takes them so:
//
//  1. the caps, by type: 0x20 the length, 0x21 the horizontal length, 0x22 the vertical speed, 0x23 the vertical speed per jump
//     speed. All operations of a type run on the number measured, then the velocity is scaled to what they made of it;
//  2. the entries of kind 1, on the lanes x and z;
//  3. the entries of kind 0, on all three lanes;
//  4. the entries of kinds 3 and 4, in the list's order: pushes up to at least a speed along a direction (atLeastKinds);
//  5. if the vertical speed rose by more than liftRise since the tick's start, lift_off (0xbc0370): the air ticks go to 0
//     when the body was not in the air, its "jumped" flag is taken away and it gets "fell".
//
// The entries of kind 2 turn the throttles before the velocity phase (steerThrottles). Lanes are float32, as the client's:
// new = f32(v + vec). Entries sort by priority (entries within 0.004 of each other tie), then start, then id (0xc2ed10); an
// entry hung with the id of one in the list replaces it. The kinds 2 to 4 after LeSqueed's vm-casc-parser commit c6a7e5c6
// (mover/velmods.go), read again in the client.
//
// They have two sources. A movement action hangs an entry for one frame (HangVelocity). A movement state has its operations hung
// while it is on (TrackStatePushes): each sets, adds or multiplies the velocity as it is at its turn, with no difference kept, and
// the state's parameters 32 to 35 are the caps.

// The caps of a velocity entry: 0x20 and the action's kind of cap.
const (
	CapLength = 0x20 + iota
	CapHorizontal
	CapVertical
	CapJump
)

// The kinds of a velocity entry (the entry's +0x28, 0xc31870):
//   - KindAll: all lanes of the velocity (0xc31cdc);
//   - KindHorizontal: x and z of the velocity relative to the carrier under the body, its vertical lane kept: the phase
//     takes the carrier's velocity (0xc63ba0) from the body's (0xc31b5b), runs the entries, puts the vertical lane back
//     (0xc31bc8, 0xc31c07) and adds the carrier's again (0xc31c51). This mover's Velocity is the body's own, without the
//     carrier's, so the entries run on it; the kind-0 entries, which the client runs on the body's velocity with the
//     carrier's, run on it too (gap-ability-movement);
//   - KindSteer: the direction the throttles turn to (0xc33960, steerThrottles);
//   - KindAtLeast: a push up to at least a speed, the horizontal and the vertical part of the vector apart (0xc31db0);
//   - KindAtLeast3D: a push up to at least a speed along the whole vector (0xc31f5a).
const (
	KindAll        = 0
	KindHorizontal = 1
	KindSteer      = 2
	KindAtLeast    = 3
	KindAtLeast3D  = 4
)

const (
	priorityTies = 0.004   // priorities no farther apart than this are equal (0xc2ed10)
	capShortest  = capTiny // a vector no longer than this is not rescaled (0xc319ac)
)

// VelocityEntry is one operation on the velocity. With Cap 0 it acts on the velocity itself, by Kind, Op and Vec. With a Cap it acts
// on what that cap measures, by Op and Value (capOp); a clamp holds it between Value and the greater of Value and Value2.
type VelocityEntry struct {
	Cap, Kind, Op int
	Vec           [3]float64
	Value, Value2 float64 // Value2 is OpClamp's alone
	Priority      float64
	Start, End    int    // the frames it acts in: from Start on, before End
	ID            [4]int // the instance, the node, the first frame and the operation's index
	// ServerOnly: the operation's state is server-only, the client never hangs it (EndServerOnlyBefore); on an action's entry,
	// the action's instance is one no client runs (ServerPushedUntil).
	ServerOnly bool
}

func (e *VelocityEntry) acts(frame int) bool { return e.Start <= frame && frame < e.End }

// openEnd is the End of what a state holds while the state is on.
const openEnd = math.MaxInt

// StatePush is one operation of a movement state that is on, with its values as they are after the script's frame. Its Entry.ID is
// the instance, the state, the count of its activations and the operation's slot, so the operation of a state that ended and
// begun again is a new one.
//
// The entry takes the value its operation has after each frame, with or without the state's m_updateEveryFrame (STUStatescriptStateMovementMod, vt
// 0x2670df8): begin 0xd39590 keeps m_updateEveryFrame at the instance's +0x1c0 and runs the apply 0xd3c1e0, which hangs each
// operation on the mover (0xc33f20 parameters and caps, 0xc33fc0 velocity: list +0x6e0, from frame + 1, open end). Slot 25,
// the state's "dependency changed" (0xd39e40 = jmp 0xd3c1e0), runs the same apply whenever a variable the state reads
// changes, and 0xc2ec10 replaces the entry of the same identity (0xc2ec60) or closes it for the new one (0xc3a670): so an
// operation whose value follows a variable takes the new value from the next frame on. m_updateEveryFrame only makes the
// identities per frame and ends each entry a frame later (0xc356c0/0xc35720 set the end to frame + 2): the same values.
type StatePush struct {
	Entry VelocityEntry
}

// pushLag is how many script frames' values a held operation keeps: it acts with the oldest (TrackStatePushes).
const pushLag = 2

// TrackStatePushes takes the operations of the movement states that are on after the script's frame. One that is new acts from
// frame + 1 and one that is gone acts in frame for the last time (the client's script hangs it at its
// frame + 1 and drops it with the state, as it does a mod: TrackMods).
//
// A held operation takes a new value three frames later: at the tick after script frame N it acts with the value the script
// had after frame N - 2 (pushLag). The client re-hangs an operation whose variable changed from its "dependency changed"
// slot (0xd39e40 -> 0xd3c1e0),
// which the dirty-variable pass runs after the frame's update (0x1BA5C80), when the frame getter the apply hangs from
// ([comp+0x528]->vt+0x48 + 1, 0xCC6EE0) is already the next frame's (INFERRED from the timing; the getter's value there is not
// read). MEASURED: Echo's dash cap (0x1BB6 st24, mod 32 Minimum of #28952, chased by st25) braked her client at the chase's
// value of the frame before the statescript's last (client recording 2026-10-19 21:46, rec9, rec10; LIVE kit sweeps 2026-11-14:
// 2 move_mismatch rows a dash where the server braked a frame early). LIVE 2026-11-15 (FrameRateCap 400, local server): every
// frame that tells them apart had her client one statescript frame further back still (the Echo_ability1 row 5 of 5 runs: 14.94
// unbraked at the cap's last frame; an air dash: 18.53 and 16.70 unbraked at its last two), as at 4539 of the 21:46 recording
// and at the cap's third and fifth frames of the 2026-10-20 00:30 one; the 21:46 recording's 4537 and 4538 had it at the
// frame before. INFERRED: the client's statescript clock and its command frames keep a phase the server does not see; the
// newer and more frequent reading is taken.
func (m *Mover) TrackStatePushes(active []StatePush, frame int) {
	on := make(map[[4]int]bool, len(active))
	for _, s := range active {
		id := s.Entry.ID
		on[id] = true
		switch held := m.statePushes[id]; {
		case held == nil || held.End != openEnd:
			e := s.Entry
			e.Start, e.End = frame+1, openEnd
			if m.statePushes == nil {
				m.statePushes = map[[4]int]*VelocityEntry{}
			}
			m.statePushes[id] = &e
		default:
			start := held.Start
			*held = s.Entry
			if seen := m.pushSeen[id]; len(seen) > 0 {
				*held = seen[0] // the oldest kept: two script frames back, or the entry's first value
			}
			held.Start, held.End = start, openEnd
		}
		if m.pushSeen == nil {
			m.pushSeen = map[[4]int][]VelocityEntry{}
		}
		seen := append(slices.Clone(m.pushSeen[id]), s.Entry) // a copy: checkpoints share the old slice
		m.pushSeen[id] = seen[max(0, len(seen)-pushLag):]
	}
	for id, e := range m.statePushes {
		if !on[id] && e.End == openEnd {
			e.End = frame + 1
		} else if e.End <= frame {
			delete(m.statePushes, id)
		}
	}
	for id := range m.pushSeen {
		if !on[id] {
			delete(m.pushSeen, id)
		}
	}
}

// HangVelocity hangs one entry on the mover. False, with nothing hung, when it would start in a frame that has run already.
func (m *Mover) HangVelocity(e VelocityEntry) bool {
	if m.hasLast && e.Start <= int(m.last.Frame) {
		return false
	}
	if e.ServerOnly {
		m.serverPushedUntil = max(m.serverPushedUntil, e.End)
	}
	if i := slices.IndexFunc(m.pushes, func(hung VelocityEntry) bool { return hung.ID == e.ID }); i >= 0 {
		m.pushes[i] = e
		return true
	}
	m.pushes = append(m.pushes, e)
	return true
}

// ServerPushedUntil is the frame after the last one the server moved the body with what no client runs, 0 before any: the End
// of the newest ServerOnly entry hung (an action of an instance no client runs), a thrust of such an instance
// (Thrust.ServerRun) or a button the server pressed for the body (ServerPressed). As with a knock (KnockedUntil), the owner's
// client takes that movement only through the body's movement record (match correctionPlayer.ServerMoves).
func (m *Mover) ServerPushedUntil() int { return m.serverPushedUntil }

// ServerPressed notes that the body's step of command frame frame had a button no command of its owner pressed (a Workshop
// Press Button or Start Holding Button: the client has no runtime for the press-button state).
func (m *Mover) ServerPressed(frame int) { m.serverPushedUntil = max(m.serverPushedUntil, frame+1) }

// LastFrame is the last command frame the mover ran; false before its first.
func (m *Mover) LastFrame() (int, bool) {
	if !m.hasLast {
		return 0, false
	}
	return int(m.last.Frame), true
}

// Pushes are the entries that are hung, the actions' and then the states', for the research log.
func (m *Mover) Pushes() []VelocityEntry {
	out := slices.Clone(m.pushes)
	for _, e := range m.statePushes {
		out = append(out, *e)
	}
	return out
}

// compareEntries is the order the entries act in: by priority (priorityTies), then start, then id.
func compareEntries(a, b *VelocityEntry) int {
	switch {
	case a.Priority < b.Priority-priorityTies:
		return -1
	case a.Priority > b.Priority+priorityTies:
		return 1
	case a.Start != b.Start:
		return a.Start - b.Start
	}
	for i := range a.ID {
		if a.ID[i] != b.ID[i] {
			return a.ID[i] - b.ID[i]
		}
	}
	return 0
}

// pushPhase runs the entries that act in the frame on the velocity after gravity (the file's head), and forgets those that are over.
func (m *Mover) pushPhase(frame int) {
	m.pushes = slices.DeleteFunc(m.pushes, func(e VelocityEntry) bool { return e.End <= frame })
	var active []*VelocityEntry
	for i := range m.pushes {
		if e := &m.pushes[i]; e.acts(frame) {
			active = append(active, e)
		}
	}
	for _, e := range m.statePushes {
		if e.acts(frame) {
			active = append(active, e)
		}
	}
	if len(active) == 0 {
		return
	}
	slices.SortStableFunc(active, compareEntries)
	before := m.Velocity[1]
	v := capVelocity(active, m.Velocity, m.values.JumpSpeed)
	v = pushKind(active, KindHorizontal, v)
	v = pushKind(active, KindAll, v)
	v = atLeastKinds(active, v)
	m.Velocity = v
	m.liftOffAfterRise(before, m.r.liftSpeed)
}

// liftOffAfterRise is the client's lift_off 0xbc0370 after a phase that can raise the vertical speed: a rise since before over the
// limit (the phase's, mover.lift_speed or mover.thrust.lift) puts the air ticks to 0 if the body was not in the air, takes the
// "jumped" flag away and gives "fell". The client compares in float32 with the float32 of 0.004 (0x3B83126F at 0xC320DB and
// 0xC42B2D).
func (m *Mover) liftOffAfterRise(before, limit float64) {
	if f32(m.Velocity[1]-before) > f32(limit) {
		if m.flags&(jumpedFlag|fellFlag) == 0 {
			m.AirTicks = 0
		}
		m.flags = m.flags&^jumpedFlag | fellFlag
	}
}

// capOp is what one cap entry makes of the number its cap measures.
func capOp(e *VelocityEntry, value float64) float64 {
	switch e.Op {
	case OpAdd:
		return f32(e.Value + value)
	case OpMultiply:
		return f32(e.Value * value)
	case OpSet:
		return f32(e.Value)
	case OpMinimum:
		return math.Min(value, e.Value)
	case OpMaximum:
		return math.Max(value, e.Value)
	case OpClamp:
		return math.Max(math.Min(value, math.Max(e.Value, e.Value2)), e.Value)
	}
	return value
}

// foldCaps runs the entries of one cap on the number it measures, in order; false when there is none.
func foldCaps(active []*VelocityEntry, kind int, value float64) (float64, bool) {
	found := false
	for _, e := range active {
		if e.Cap == kind {
			value, found = capOp(e, value), true
		}
	}
	return value, found
}

// capVelocity runs the caps on the velocity: its length, its horizontal length, its vertical part and its vertical part
// per jump speed. A vector is rescaled only when a cap of its type is hung and the vector is not too short. The lengths are
// the squared length times its refined rsqrtss (0xc31974, 0xc31a39), as refinedLength computes them.
func capVelocity(active []*VelocityEntry, v [3]float64, jumpSpeed float64) [3]float64 {
	x, y, z := v[0], v[1], v[2]
	if s := f32(f32(f32(y*y)+f32(x*x)) + f32(z*z)); s > epsilonSq {
		if length := refinedLength(s); length > capShortest {
			if capped, ok := foldCaps(active, CapLength, length); ok {
				k := f32(capped / length)
				x, y, z = f32(x*k), f32(y*k), f32(z*k)
			}
		}
	}
	if s := f32(f32(x*x) + f32(z*z)); s > epsilonSq {
		if length := refinedLength(s); length > capShortest {
			if capped, ok := foldCaps(active, CapHorizontal, length); ok {
				k := f32(capped / length)
				x, z = f32(x*k), f32(z*k)
			}
		}
	}
	y, _ = foldCaps(active, CapVertical, y)
	if jumpSpeed > capShortest {
		if capped, ok := foldCaps(active, CapJump, f32(y/jumpSpeed)); ok { // with no cap y stays: the way there and back rounds
			y = f32(capped * jumpSpeed)
		}
	}
	return [3]float64{x, y, z}
}

// pushKind runs the entries of one kind on the velocity in order, in float32; KindHorizontal leaves the vertical lane alone.
func pushKind(active []*VelocityEntry, kind int, v [3]float64) [3]float64 {
	for _, e := range active {
		if e.Cap != 0 || e.Kind != kind {
			continue
		}
		for lane := range v {
			if lane == 1 && kind == KindHorizontal {
				continue
			}
			switch e.Op {
			case OpAdd:
				v[lane] = f32(v[lane] + e.Vec[lane])
			case OpMultiply:
				v[lane] = f32(v[lane] * e.Vec[lane])
			case OpSet:
				v[lane] = f32(e.Vec[lane])
			}
		}
	}
	return v
}

// vectorOp is one entry's operation on a vector, lane by lane in float32 (addps, mulps); the other operations leave it.
func vectorOp(op int, value, operand [3]float64) [3]float64 {
	switch op {
	case OpAdd:
		return [3]float64{f32(value[0] + operand[0]), f32(value[1] + operand[1]), f32(value[2] + operand[2])}
	case OpMultiply:
		return [3]float64{f32(value[0] * operand[0]), f32(value[1] * operand[1]), f32(value[2] * operand[2])}
	case OpSet:
		return operand
	}
	return value
}

// scale32 is a vector times a number, each lane rounded to float32 (mulps).
func scale32(a [3]float64, k float64) [3]float64 {
	return [3]float64{f32(a[0] * k), f32(a[1] * k), f32(a[2] * k)}
}

// inverseLength is 1 / sqrt(squared) as the mover refines rsqrtps: (3 - r r x) (0.5 r), in float32.
func inverseLength(squared float64) float64 {
	r := float64(contacts.RsqrtEstimate(float32(squared)))
	return f32(f32(3.0-f32(f32(r*r)*squared)) * f32(0.5*r))
}

// refinedLength is the length of a vector of squared length squared as the velocity phase measures it: squared times its
// refined inverse square root (0xc31974).
func refinedLength(squared float64) float64 { return f32(squared * inverseLength(squared)) }

// atLeastKinds runs the entries of kinds 3 and 4 in the list's order (0xc31d52..0xc32046). Each one's vector is its operation
// on the zero vector (add and set: the vector, multiply: zero). KindAtLeast pushes the velocity up to at least the vertical
// part's speed along the vertical part, then up to at least the horizontal part's speed along the horizontal part (a part
// shorter than the client's zero is none); KindAtLeast3D up to at least the vector's speed along it.
func atLeastKinds(active []*VelocityEntry, v [3]float64) [3]float64 {
	for _, e := range active {
		if e.Cap != 0 || (e.Kind != KindAtLeast && e.Kind != KindAtLeast3D) {
			continue
		}
		push := vectorOp(e.Op, [3]float64{}, e.Vec)
		if e.Kind == KindAtLeast3D {
			if squared := f32(f32(f32(push[1]*push[1])+f32(push[0]*push[0])) + f32(push[2]*push[2])); squared >= epsilonSq {
				k := inverseLength(squared)
				v = atLeast(v, scale32(push, k), f32(k*squared))
			}
			continue
		}
		flat, flatSpeed := [3]float64{push[0], 0, push[2]}, -1.0
		if squared := f32(f32(push[2]*push[2]) + f32(push[0]*push[0])); squared >= epsilonSq {
			k := inverseLength(squared)
			flat, flatSpeed = scale32(flat, k), f32(k*squared)
		}
		if squared := f32(push[1] * push[1]); squared >= epsilonSq {
			k := inverseLength(squared)
			v = atLeast(v, scale32([3]float64{0, push[1], 0}, k), f32(k*squared))
		}
		v = atLeast(v, flat, flatSpeed)
	}
	return v
}

// atLeast is the velocity pushed up to at least speed along a unit direction, by what its part along the direction lacks
// (0xc31ec0, 0xc31f19).
func atLeast(v, direction [3]float64, speed float64) [3]float64 {
	if speed > 0 {
		if gap := f32(speed - dot3(direction, v)); gap > 0 {
			step := scale32(direction, gap)
			return [3]float64{f32(v[0] + step[0]), f32(v[1] + step[1]), f32(v[2] + step[2])}
		}
	}
	return v
}

// steerThrottles turns the throttles by the angle from the facing to the direction the entries of KindSteer make of it
// (0xc33960, at the end of the throttles' shaping): the entries act in their order on the facing as a vector, and when they
// changed it the throttles keep their length and turn by the difference of the two directions' atan2 (0xc33d1a). The atan2f,
// sinf and cosf are float64 functions rounded to float32 and the throttles' length a float32 square root: HYPOTHESIS to the
// last bit (gap-ability-movement: refuted by a steered command whose wish differs from the client's in the last bit).
func (m *Mover) steerThrottles(right, forward float64, frame int) (float64, float64) {
	var steers []*VelocityEntry
	for i := range m.pushes {
		if e := &m.pushes[i]; e.Cap == 0 && e.Kind == KindSteer && e.acts(frame) {
			steers = append(steers, e)
		}
	}
	for _, e := range m.statePushes {
		if e.Cap == 0 && e.Kind == KindSteer && e.acts(frame) {
			steers = append(steers, e)
		}
	}
	if len(steers) == 0 {
		return right, forward
	}
	slices.SortStableFunc(steers, compareEntries)
	angle := float64(m.Yaw) * turn
	fx, fz := flatDirection(f32(math.Sin(angle)), f32(math.Cos(angle)))
	steer := [3]float64{fx, 0, fz}
	for _, e := range steers {
		steer = vectorOp(e.Op, steer, e.Vec)
	}
	if steer == [3]float64{fx, 0, fz} {
		return right, forward
	}
	tx, tz := flatDirection(steer[0], steer[2])
	size := f32(math.Sqrt(f32(f32(right*right) + f32(forward*forward))))
	turned := f32(atan2f(tx, tz) - atan2f(fx, fz))
	heading := f32(atan2f(right, forward) - turned)
	return f32(f32(math.Sin(heading)) * size), f32(f32(math.Cos(heading)) * size)
}

// flatDirection is (x, z) made unit as the steering does it, or (0, 1) when it is shorter than the client's zero
// (0xc33ad9..0xc33b26).
func flatDirection(x, z float64) (float64, float64) {
	if squared := f32(f32(z*z) + f32(x*x)); squared >= epsilonSq {
		if k := inverseLength(squared); f32(k*squared) >= 0 {
			return f32(x * k), f32(z * k)
		}
	}
	return 0, 1
}

// atan2f is atan2 rounded to float32, 0 for (0, 0) (0xc33cbf, 0xc33ce0, 0xc33d03).
func atan2f(y, x float64) float64 {
	if y == 0 && x == 0 {
		return 0
	}
	return f32(math.Atan2(y, x))
}
