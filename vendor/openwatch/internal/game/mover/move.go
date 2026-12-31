// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/contacts"
	"openwatch/internal/vec"
)

// along is the ground velocity: the horizontal speed along the line where the ground plane meets the vertical
// plane of the velocity.
func alongGround(vx, vy, vz float64, normal [3]float64) [3]float64 {
	nx, ny, nz := normal[0], normal[1], normal[2]
	speed := math.Sqrt(vx*vx + vz*vz)
	along := vx*nx + vz*nz // the horizontal velocity onto the ground plane
	proj := [3]float64{vx - nx*along, -ny * along, vz - nz*along}
	px, pz := -vz, vx // horizontal, square to the velocity
	length := math.Sqrt(px*px + pz*pz)
	if length*length < epsilonSq || speed <= 0 {
		return proj
	}
	px, pz = px/length, pz/length
	// (px, 0, pz) x normal: in the ground plane and in the velocity's vertical plane.
	dx, dy, dz := -pz*ny, pz*nx-px*nz, px*ny
	norm := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if norm <= 0 {
		return proj
	}
	if dx*proj[0]+dy*proj[1]+dz*proj[2] < 0 {
		norm = -norm
	}
	return [3]float64{dx / norm * speed, dy / norm * speed, dz / norm * speed}
}

// plusZero is x + 0.0: a negative zero becomes a positive one.
func plusZero(x float64) float64 {
	if x == 0 {
		return 0
	}
	return x
}

// move moves the capsule and the feet; the vertical speed before it is put on the
// grid.
func (m *Mover) move(dt float64, normal [3]float64) float64 {
	m.rollBeforeMove() // the modifiers' steps before the move (+0x80; roll.go, rope.go)
	m.ropeReel(dt)
	vx, vy, vz := m.Velocity[0], m.Velocity[1], m.Velocity[2]
	grounded := m.flags&m.r.inAir == 0 && !m.ClimbAttached() // on a wall the velocity is neither projected on the ground nor flattened
	if grounded && vx*vx+vy*vy+vz*vz >= epsilonSq {
		g := alongGround(vx, vy, vz, normal)
		vx, vy, vz = g[0], g[1], g[2]
	}
	body := m.engineBody()
	step := f32(f32(dt) * m.timeScale) // the step times the time scale mod's
	velocity := contacts.V3Of(vx, vy, vz)
	rise := f32(m.springSpeed)
	vel := [3]float64{float64(velocity[0]), float64(velocity[1]), float64(velocity[2])}
	shift := m.carryShift // the ground's motion: the parent's, which the move sweeps with the rest
	m.carryShift = [3]float64{}
	displacement := contacts.V3{ // ((up * spring speed) + v) * dt + the ground's motion
		float32(plusZero(f32(f32(f32(f32(0.0*rise)+vel[0])*step) + f32(shift[0])))),
		float32(plusZero(f32(f32(f32(rise+vel[1])*step) + f32(shift[1])))),
		float32(plusZero(f32(f32(f32(f32(0.0*rise)+vel[2])*step) + f32(shift[2])))),
	}
	if m.meet(vec.Length(wide(displacement))) { // a step longer than the tick's objects leave room for: a fall or a launch at speed
		body.SetObstacles(m.bodiesToMeet())
	}
	var result contacts.MoveResult
	if td := m.topDownOn(); td != nil { // class 13: the step returned 1, the move places the body at its output
		result.Position = narrow(m.topDownStep(td, step))
		body.Teleport(result.Position)
	} else if sp := m.setPositionOn(); sp != nil { // class 5: the step returned 1, the move places the body at the point
		result.Position = narrow(m.setPositionStep(sp, wide(body.Position()), step))
		body.Teleport(result.Position)
		velocity = contacts.V3Of(m.Velocity[0], m.Velocity[1], m.Velocity[2]) // the velocity the step gave, when it gave one
	} else {
		result = body.Move(displacement, step, m.r.rounds, true)
		// The client runs this move about twice a frame, its own prediction and the frame's run again in the reconcile after
		// the next snapshot, and each run steps the round budget (Adapt; mover +0x14E4 is outside the state ring, so no
		// reconcile puts it back). MEASURED (movedump livemods against the server's OW_BUDGET_TRACE, King's Row cart top,
		// run 20261112-211458): the client's budget went 20 -> 5 -> 1 into a squeeze and 2 -> 8 -> 20 out of it, two halvings
		// or doublings a frame, where one a command left the server at 10, 5, 2 while the client was at 1 (each round there
		// slides the squeezed body about 6.5 mm). So the server steps the budget a second time for the run the client repeats.
		if result.Adapted {
			body.Adapt(result.Over)
		}
	}
	m.Walls = nil
	for _, p := range result.Planes {
		if p.Dynamic {
			continue // another character's body is no wall
		}
		n := [3]float64{float64(p.Normal[0]), float64(p.Normal[1]), float64(p.Normal[2])}
		if math.Abs(n[1]) < m.r.wallNormal {
			m.Walls = append(m.Walls, n)
		}
	}
	m.touched(result)
	clipped := contacts.ClipVelocity(velocity, result.Planes)
	vx, vy, vz = float64(clipped[0]), float64(clipped[1]), float64(clipped[2])
	if grounded {
		vx, vy, vz = flattened(vx, vy, vz)
	}
	lift := m.lift()
	final := [3]float64{float64(result.Position[0]), float64(result.Position[1]), float64(result.Position[2])}
	feet := f32(final[1] - lift)
	floor := m.world.Lowest - m.r.abyss
	m.fellOut = feet < floor
	if m.fellOut { // out of the map: held here so that its numbers do not run away; Match.stepKillVolumes kills it
		feet, vy = floor, 0.0
	}
	// The modifiers' steps after the move run on the state the move left, off the grid: the step calls the move
	// , the fall's and the state's quantise only. In the move
	// each modifier's step after it (+0x88) runs in the list's order and the second move runs when any returns 1
	// : the roll's bounces and returns 0, the rope's returns 1 whenever it is held.
	// Then each modifier's last step (+0x90) runs, still in the move.
	m.Position = [3]float64{final[0], feet, final[2]}
	m.Velocity = [3]float64{vx, vy, vz}
	if bounced, set := m.rollContact(result.Planes, [3]float64{f32(vx), f32(vy), f32(vz)}); set {
		m.Velocity = bounced
	}
	if correction, asked := m.ropeAfterMove(dt); asked {
		m.secondMove(correction, dt)
	}
	m.ropeCount()
	vy = m.Velocity[1]
	m.offGrid = m.Position
	m.onGrid()
	lift = m.lift() // the body offset is read after the grid
	x, y, z := m.Position[0], m.Position[1], m.Position[2]
	body.Teleport(contacts.V3{float32(x), float32(f32(y + lift)), float32(z)}) // the end of the tick: on the grid
	return vy
}

// touched sets the touching flag from a character move as the move's wrapper does on every call, the main move and the
// second: it clears the flag on entry and sets it when the move's output list +0x200/+0x20C is not empty
// . The character move fills that list at its end with every constraint of
// the last round whose impulse is above zero, a soft (friendly) or capped
// one too; only the clip planes, the body's own list +0x550/+0x55C, drop the soft and capped
// ones. That is the move's Touching, not its Planes.
func (m *Mover) touched(result contacts.MoveResult) {
	m.flags &^= touchingFlag
	if result.Touching {
		m.flags |= touchingFlag
	}
}

// flattened is the clipped velocity of a body on the ground laid flat with its length kept, in float32 as the move does it
// : the length is the squared length ((y y + x x) + z z) times its 1 / sqrt refined from
// that sum is at most the smallest normal float), the part square to the up (0, 1, 0) is normalised by the refined rsqrtps and
// times the length, lane by lane (k h) * length. A velocity of no length, or one with no part square to the up, is kept.
func flattened(vx, vy, vz float64) (float64, float64, float64) {
	if f32(f32(f32(vx*vx)+f32(vy*vy))+f32(vz*vz)) < epsilonSq {
		return vx, vy, vz
	}
	length := 0.0
	if sq := squares(vx, vy, vz); sq > epsilonSq {
		length = f32(sq * inverseLength(sq))
	}
	// the part square to the up, v - (up . v) up: the dot ((1 vy + 0 vx) + 0 vz) is vy, so the part is (vx, 0, vz)
	hx, hy, hz := vx, 0.0, vz
	if f32(f32(f32(hx*hx)+f32(hy*hy))+f32(hz*hz)) < epsilonSq {
		return vx, vy, vz
	}
	k := inverseLength(squares(hx, hy, hz))
	return f32(f32(k*hx) * length), f32(f32(k*hy) * length), f32(f32(k*hz) * length)
}

// onGrid puts the movement state on the grid of 1/1024 as the step does after the move: the position and the
// velocity, while the rope is hung its block's length and rate, and while the roll is hung
// its block's five floats, while the climb is hung its block's wall normal (+0xF0, flag 0x80:
// ), and both spring offsets back from their u16 steps (also after a top-down tick, whose phase 3 left -pogo off
// that grid). LIVE 2026-11-17 (Hanzo_passive): a normal kept off the grid rounded one step apart from the client's (-145/1024
// against -144/1024 at frame 2056), and the climb's velocity from it ended the climb a frame before the client's.
func (m *Mover) onGrid() {
	m.Position = quantised(m.Position)
	m.Velocity = quantised(m.Velocity)
	if m.flags&climbFlag != 0 {
		m.climb.Normal = quantised(m.climb.Normal)
	}
	m.springGrid()
	if r := m.ropes.hung; r != nil {
		r.block.Length = quantise(r.block.Length)
		r.block.Rate = quantise(r.block.Rate)
	}
	if r := m.roll; r != nil {
		b := &r.block
		for _, f := range []*float64{&b.BounceFlat, &b.BounceUp, &b.GlanceDeg, &b.MinSpeed, &b.SpeedKept} {
			*f = quantise(*f)
		}
	}
}
