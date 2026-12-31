// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/vec"
)

// A burst is a volley's m_projectileSubVolley (STUStatescriptWeaponProjectileSubVolley): a projectile that ends a certain way fires another volley from where it is.
// DATA (every volley of the install, 3 blocks): Scrap Gun's secondary 0x01C6 n29, whose shell (lifetime 0.15 s at #6368 = 60 m/s,
// so 9 m) fires 25 fragments on its expiry, and Hanzo's arrows 0x00B9 n5 and n114, on a world hit when #18944 is set: his graph
// copies it from #10473 (Ability2Active), which Storm Arrows' Stack 0x146A n9 holds, so a Storm Arrow ends on a wall (its bounce
// block has no count) and one arrow leaves along the bounce and sticks where it lands. The gate (the projectile's entity
// has STUWeaponComponent, or the volley's +0x11C is 3) passes for these: all three arrow definitions the block names have one.
//
// CODE: the record builder evaluates the block into the spawn record's +0xB0 and builds m_volley as
// a volley record of its own, kept in the parent volley's list +0xF8 at the index the block's +0x58 holds. Stock field
// -> block: m_volleyAtTime -> +0x20 (null -1), m_volleyOnCeilingContact, m_volleyOnWallContact, m_volleyOnFloorContact -> +0x24..+0x26, m_volleyOnObjectContact -> +0x27,
// m_volleyOnMiss -> +0x28, the ranges below -> +0x2C..+0x50 (null 0), m_spread -> +0x54 in radians.
//
// The burst has four callers: the expiry when +0x28 is set, the world hit (its flag by
// category), the entity hit when +0x27 is set, and a timer from +0x20 (no block of the install names
// one: not modelled). It runs on the server's copy and on every client's, with no message: nothing goes out for its volley, each
// client flies the fragments of its own copy of the shell.
type burstBlock struct {
	World          [3]bool
	Entity, Expiry bool
	// Forward, Right, Up and Lift are the ranges of the weights the volley's aim takes along the projectile's velocity, its
	// right, its up and the world's up (+0x34..+0x50).
	Forward, Right, Up, Lift [2]float32
	// Spread is the cone in radians handed to a random spread model (+0x54; a ring model has its own).
	Spread float32
	// Inherit is the range of the share of the projectile's velocity each fragment takes on top of its own (+0x2C..+0x30,
	// m_inheritVelocityScalar_Min and m_inheritVelocityScalar_Max; null 0). CODE: draws it with at the weights' base + 4 (after the four aim weights),
	// scales the projectile's velocity +0xF0 by it into the spawn record's added velocity +0xA0, which every
	// fragment's flight adds to its aim times speed. DATA: all three blocks of the install have 0 (Hanzo's an Int 0, Scrap Gun's
	// null), so no fragment of 1.74 takes any; the add is kept for a block that names one.
	Inherit [2]float32

	volley     *runtime.State
	flight     Flight
	direct     *HitDef
	blast      *HitDef
	leaves     projectiles.Landing
	definition uint64
	filter     uint64
	accuracy   bool
	count      int
	then       *burstBlock // the volley's own burst
}

// readBurst evaluates the volley's burst block with the volley's state, its volley as the client's builder does at once: a
// variable its amount or spread names (Scrap Gun's #476, #230) has the value it has now. nil for a volley with none.
func (c *Combat) readBurst(state *runtime.State) *burstBlock {
	block, _ := state.Node.Field(stuname.M_projectileSubVolley).(data.Object)
	nested, _ := block["m_volley"].(data.Object)
	if nested == nil { // the builder's test: no volley, no record
		return nil
	}
	two := func(lo, hi string) [2]float32 {
		return [2]float32{float32(valueOf(state, block[lo], 0)), float32(valueOf(state, block[hi], 0))}
	}
	b := &burstBlock{
		World:  [3]bool{boolOf(state, block[stuname.M_volleyOnCeilingContact]), boolOf(state, block[stuname.M_volleyOnWallContact]), boolOf(state, block[stuname.M_volleyOnFloorContact])},
		Entity: boolOf(state, block[stuname.M_volleyOnObjectContact]), Expiry: boolOf(state, block[stuname.M_volleyOnMiss]),
		Forward: two(stuname.M_dir_RelativeFront_Min, stuname.M_dir_RelativeFront_Max), Right: two(stuname.M_dir_RelativeSide_Min, stuname.M_dir_RelativeSide_Max),
		Up: two(stuname.M_dir_RelativeUp_Min, stuname.M_dir_RelativeUp_Max), Lift: two(stuname.M_dir_WorldUp_Min, stuname.M_dir_WorldUp_Max),
		Spread:  float32(valueOf(state, block["m_spread"], 0)) * ringDegree, // hash 3C5E3E62, named m_spread by the type table
		Inherit: two(stuname.M_inheritVelocityScalar_Min, stuname.M_inheritVelocityScalar_Max),
	}
	child := *state
	child.Node = &graph.Node{Pos: state.Node.Pos, Class: state.Node.Class, State: state.Node.State, Fields: nested}
	b.volley = &child
	b.flight = ReadFlight(&child)
	b.direct = NewHitDef(&child, nested[stuname.M_projectileImpact])
	b.blast = NewHitDef(&child, nested[stuname.M_projectileExplosion])
	b.leaves, _ = projectiles.LandingOf(&child)
	b.definition, _ = projectileDefinition(&child)
	b.filter = c.castFilter(&child)
	b.accuracy = countsForAccuracy(&child)
	b.count = max(1, int(field(&child, "m_numProjectilesPerShot", 1)+0.5))
	b.then = c.readBurst(&child)
	return b
}

// on says the block bursts its projectile on this hit (the world hit's flag by its category as the other blocks' are:
// the bytes +0x25 and +0x26 read and; that +0x24 is category 0 is INFERRED from their order).
func (b *burstBlock) on(hit rocketHit) bool {
	if hit.body {
		return b.Entity
	}
	return b.World[hit.category]
}

// aim is the direction the burst's volley is laid about, from the projectile's velocity: the weights drawn
// from the block's ranges along the velocity's direction ((0,0,1) with no length), the world's up
// crossed with it ((1,0,0) with no length), that crossed back, and the world's up; normalized, (0,0,1) with no length. Every block
// of the install has one weight, forward, with a range of one value: the draw has nothing to choose.
func (b *burstBlock) aim(velocity Vec, base uint16) Vec {
	forward := Vec{0, 0, 1}
	if vec.Dot(velocity, velocity) >= tinyFloat {
		forward = vec.Normalize(velocity)
	}
	up := Vec{0, 1, 0}
	right := Vec{1, 0, 0}
	if across := vec.Cross(up, forward); vec.Dot(across, across) >= tinyFloat {
		right = vec.Normalize(across)
	}
	above := vec.Cross(forward, right)
	if vec.Dot(above, above) >= tinyFloat {
		above = vec.Normalize(above)
	}
	draw := func(i uint32, r [2]float32) float64 { return float64(tableRand(uint32(base)+i, r[0], r[1])) }
	f, s, u, l := draw(0, b.Forward), draw(1, b.Right), draw(2, b.Up), draw(3, b.Lift)
	out := Vec{}
	for i := range out {
		out[i] = forward[i]*f + right[i]*s + above[i]*u + up[i]*l
	}
	if vec.Dot(out, out) < tinyFloat {
		return Vec{0, 0, 1}
	}
	return vec.Normalize(out)
}

// inherited is the velocity every fragment of the burst takes from the projectile: its velocity times the
// share drawn from Inherit at base + 4, in float32 as the client's mulps.
func (b *burstBlock) inherited(velocity Vec, base uint16) Vec {
	f := tableRand(uint32(base)+4, b.Inherit[0], b.Inherit[1])
	if f == 0 {
		return Vec{}
	}
	return Vec{float64(f * float32(velocity[0])), float64(f * float32(velocity[1])), float64(f * float32(velocity[2]))}
}

// rays are the directions of the burst's volley about aim: asks for each projectile k of shot 0 with the burst's
// seed and the block's spread, so the volley's muzzle lays them as a shot's, with no count of shots fired.
func (c *Combat) burstRays(b *burstBlock, aim Vec, seed uint16) []Vec {
	if c.cfg.Names != nil {
		names := c.cfg.Names.Spread()
		if muzzle := muzzleOf(b.volley, names.Rings); muzzle != nil {
			if p, ok := newRingPattern(b.volley, names, muzzle); ok && len(p.rings) > 0 {
				return p.directions(aim, seed, 0, b.count)
			}
		}
		if s, ok := randomSpreadOf(b.volley, names); ok {
			out := make([]Vec, b.count)
			for k := range out {
				out[k] = s.direction(aim, b.Spread, seed, 0, k)
			}
			return out
		}
	}
	return lifted(b.volley, fan(aim, b.count, muzzleSpread(b.volley), muzzleRotation(b.volley)))
}

// burstSeeds are the two indices a burst draws from, matching the client burst RNG: the base of the
// aim's weights and the velocity's share, uint16(5 * w28 + 41 * w) ^ wD8 (the 5 made by shl 2 and an add, 0x29 by imul, both
// sums in 16 bits; the draws are at base + 0 .. base + 4), and the seed of the burst's volley, uint16(0x83 * w) ^ wD8 (the low
// 16 bits of the xor). w28 and wD8 are the projectile's words +0x28 and +0xD8 and w the word the getter returns for
// it; what the three are is not read (KNOWN-GAPS).
func burstSeeds(w28, w, wD8 uint16) (weights, volley uint16) {
	return (5*w28 + 41*w) ^ wD8, 0x83*w ^ wD8
}

// burst fires the block's volley from the place the projectile is at, along its velocity: its projectiles fly from the
// next step, as a shot's do, and belong to the shooter of the projectile. They have no entity and no shot of their own on the
// server: every client makes its own (above).
//
// The indices are burstSeeds'. HYPOTHESIS: the projectile's +0xD8 is its frame, and +0x28 and the getter 's word (world
// +0xB0) are taken as 0, so both indices are the frame and the jitter of a fragment may differ from a client's by up to its 0.6
// degrees. DATA: no block of the install draws anything with the weights' index (every range has one value, no share of the
// velocity), and Scrap Gun's rings have a fixed start (m_overrideRotationInDegrees 0), so nothing else depends on them.
func (c *Combat) burst(r *Rocket, at Vec) {
	b := r.Burst
	frame := c.tick
	if r.framed {
		frame = r.frame
	}
	weights, seed := burstSeeds(0, 0, uint16(frame))
	aim := b.aim(r.Velocity, weights)
	damaging := (b.direct != nil && b.direct.Amount > 0) || (b.blast != nil && b.blast.Amount > 0)
	if !damaging && b.then == nil {
		return
	}
	rays := c.burstRays(b, aim, seed)
	speed := b.flight.Speed
	added := b.inherited(r.Velocity, weights)
	for i, ray := range rays {
		n := &Rocket{
			Shooter: r.Shooter, Body: r.Body, Maker: r.Maker, Team: r.Team, Position: at, Direction: ray, Speed: speed,
			Velocity: Vec{ray[0]*speed + added[0], ray[1]*speed + added[1], ray[2]*speed + added[2]},
			Flight:   b.flight, Left: b.flight.Seconds(), Direct: b.direct, Blast: b.blast, Index: i, Count: len(rays), Aim: aim, Start: at,
			Definition: b.definition, Leaves: b.leaves, Filter: b.filter, Accuracy: b.accuracy, Burst: b.then,
			Random: uint16(clientRandomIndex(seed, 0, i)),
		}
		if r.framed {
			n.framed, n.frame, n.target, n.viewBack = true, r.frame, r.frame, r.viewBack // : a projectile's own takes its parent's +0x70
		} else {
			n.idle = true
		}
		c.rockets = append(c.rockets, n)
		if b.accuracy {
			r.Shooter.Stats().Shot(false) // each fragment is a shot, a hit when it lands (countHit)
		}
	}
}
