// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/vec"
)

// sticksOn reports whether a projectile that stuck so many times before sticks on this hit, as the client decides it
// (Projectile_AttachAtHit, RVA 0xD78B50, from the hit handlers 0xD75110, a wall's, and 0xD79F00, an entity's): by the count, under Max,
// and by the flag of the wall's category, or for an entity by entitySticks. A body here is never breakable: CODE, the
// entity hit 0xD79F00 tests the breakable component 0x39 (0xD79F4D..0xD79F57); MEASURED, the sampler's component lists of a
// training bot (definitions 0x1403, 0x143E) carry no 0x39, a breakable prop's (0x058F) does (the C++ server's docs/, kill-feed.md and
// MATCH.md). HYPOTHESIS (gap-projectile-flight): the sweep's flag word lets every body hit stick (bit 2 of the hit's flags, 0xD79F39, not read);
// refuted by a stick volley that does not stick to a body in a run.
func (f Flight) sticksOn(hit rocketHit, sticks int) bool {
	st := f.Stick
	if st == nil || sticks >= st.Max {
		return false
	}
	if !hit.body {
		return st.World[hit.category]
	}
	return st.entitySticks(false)
}

// fusedByItsGraph says the projectile's entity runs the fuse in its own graph: its copies hold their hits (HoldsHits) and it stays under a
// fuse with an explosion, so detonated is its stick, not its end: Echo's Sticky Bombs 2CBA, graph 22B8: n0 takes detonated with the
// parent 0x3E3 (only a stick has a parent), n4 waits 1 s (the fuse m_maxLifetimeOnceStuck) with the look on (n2 31EA, n7 3263) and then plays the
// explosion 2CDA (n8, n3), n5 destroys the entity after 2 s. The clients fly and stick it from a shot record naming it (projectiles.bindOwner).
func (c *Combat) fusedByItsGraph(r *Rocket, st *Stick) bool {
	// displaced takes the entity's flag, which the stick below still reads (projectileEntities.Stuck): ask it only of a flight with a fuse.
	return r.Entity != 0 && c.cfg.Projectile != nil && r.Shot != nil && c.graphRunsFuse(r.Shot.Definition, &r.Flight, st) && !c.displaced(r)
}

// graphRunsFuse is fusedByItsGraph's rule over the data alone.
func (c *Combat) graphRunsFuse(definition uint64, f *Flight, st *Stick) bool {
	return f.Explosion != nil && st != nil && st.Fuse > 0 && c.projectiles.HoldsHits(definition)
}

// entitySticks is the client's rule for an entity hit (CODE, 0xD79F4D..0xD79F80): an entity with the breakable component
// (0x39) and a non-zero plain int m_stickToBreakables sticks when the int is 2 and not otherwise; any other entity, and one whose int
// is 0, by the block's entity flag (m_stickToTarget, the record's +0x2B).
func (st *Stick) entitySticks(breakable bool) bool {
	if breakable && st.Character != 0 {
		return st.Character == 2
	}
	return st.Entity
}

// stick attaches the projectile where it hit (RVA 0xD78B50) and counts the stick. It sits off the surface, by EntityOffset or
// WorldOffset along the normal and by Along the way it flew, and moves with a body it sits on. A fuse of 0 ends it at once, one
// above 0 shortens what is left of its life to the fuse, by whole ticks, and one below changes nothing. The hold limits its stay
// (attached).
func (c *Combat) stick(r *Rocket, hit rocketHit, point Vec, how string) {
	st := r.Flight.Stick
	r.Sticks++
	normal, offset := hit.normal, st.WorldOffset
	// the body as the step met it (shownTo): the client attaches through the hit's own transform, not the body's place now
	body := hit.enemy
	if hit.body {
		if hit.pose.Entity == body.Entity {
			body = hit.pose
		}
		normal, offset = bodyNormal(body, point, r.Velocity), st.EntityOffset
	}
	ahead := Vec{}
	if speed := vec.Length(r.Velocity); speed > epsilon {
		ahead = scaled(r.Velocity, st.Along/speed)
	}
	for i := range r.Position {
		r.Position[i] = point[i] + normal[i]*offset + ahead[i]
	}
	if !hit.body {
		r.Normal = normal
	}
	r.Velocity, r.Stuck, r.Hold = Vec{}, true, st.Hold
	if hit.body && body.Hull == nil { // a made entity's shapes carry nothing: it stays where it stuck (HYPOTHESIS, gap-made-entities)
		r.Carrier = body.Entity
		r.CarrierOffset = vec.Sub(r.Position, body.Feet)
	}
	if !hit.body && hit.object != 0 {
		// A wall face of a map object (the payload cart): the client's AttachAtHit keeps the stuck point in the object's frame (the
		// world hit hands it the hit's entity, 0xD75354; entity-local path 0xD78F86..0xD78FCC: the object is server-created, so it has
		// component 22, and its id has bit 31), so the stuck copy rides the object. The server's copy rides it too (attached).
		if frame, ok := c.objectFrame(hit.object); ok {
			hit.enemy, body = frame, frame
			r.Carrier, r.carrierFramed = hit.object, true
			r.CarrierOffset = frame.toBody(r.Position)
		}
	}
	if r.Shot != nil { // the clients that see the shot see it stick (the state record's tail, StuckRecord)
		// AttachAtHit (0xD79054..0xD79089, path 0xD78F86): +0x190 is the stuck point through the hit's world-to-entity
		// transform (hit +0x58, translation included) on an entity, the world point itself on a wall
		// +0x1A0 is the hit's normal turned by the same transform's rotation (0xD78FC0..0xD79002), the world normal on a wall
		local, facing := r.Position, normal
		if r.Carrier != 0 {
			local, facing = body.toBody(r.Position), body.toBodyDirection(normal)
		}
		c.projectiles.Stuck(r.Shot, r.Position, r.Carrier, local, facing, st.Hold, r.Sticks, c.tick)
		if carries, ok := c.cfg.Projectile.(ProjectileCarries); ok && r.Entity != 0 {
			carries.Landed(r.Entity, r.Position) // the stick is the stop for a client no record names it to, also under a fuse (Pulse Bomb: its stop message comes with the blast)
		}
		if c.fusedByItsGraph(r, st) {
			c.cfg.Projectile.Stuck(r.Entity, r.Position, r.Carrier, normal)
			c.cfg.Projectile.Show(r.Entity)
			r.fusedByGraph = true
		}
	}
	c.damageOnHit(r, hit, point, false)
	if r.Entity != 0 && r.Flight.Explosion == nil && c.cfg.Projectile != nil {
		// A volley with no explosion block never detonates: its stick is the stop its entity's graphs wait for (message
		// detonated with the parent it stuck to: Hanzo's Sonic Arrow 0x020D graph 0x00C3 has no other way in; Symmetra's
		// Sentry Turret 0x157F n35/n56 and the Translocator 0x0C1A n14..n39 read the parent 0x3E3 as its landing; the Pulse Bomb
		// 0x0C1B n0 explodes on it, i.e. detonated = the stop: the explosion when there is one, else the stick). The stock sender is
		// the server's; the client's attach 0xD78B50 ends in a vcall (+0x88) not read. Refuted by a sonar that starts later.
		// hy3: that vcall's object is the attach's rcx (home slot rbp+0x5f, 0xD7909C), passed unchanged from the hit handlers
		// (0xD75363 r12 = 0xD75110's rcx; 0xD79F94) and from the update 0xD6FC80 (r15 = rcx, 0xD6FCB9; its only write), i.e.
		// the projectile system the update thunk 0xB24E20 runs on; its record is {projectile, hit, projectile +0xF0, byte 0,
		// dword 0} (0xD7912B..0xD79137), the same record 0xD75339..0xD7534B builds for a plain world hit. The update's
		// projectile (rdx) is component 50 (0xB24E20 writes +0x12B0 of the 0x12D0-byte component, ctor 0x5D7860, vtable
		// 0x2610528). The object's vtable is not pinned: 0x2610528 +0x88 = 0xB23D50 reads an entity handle at rdx +0x28 (does
		// not fit the record), and the table holding 0xB24E20 at 0x2610580 has no read start. Still HYPOTHESIS.
		c.cfg.Projectile.Stuck(r.Entity, r.Position, r.Carrier, normal)
		if r.Shot != nil && c.cfg.Projectile.RunsGraphs(r.Definition) {
			c.cfg.Projectile.Show(r.Entity) // fx3: as keepStopped does, for one that stays stuck under its fuse (Ashe's Dynamite)
		}
	}
	if st.Fuse != 0 && r.leavesOnContact(hit) {
		// The landing spec spawns on the contact (m_spawnOnWallContact, m_spawnOnFloorContact, m_spawnOnCeilingContact,
		// m_spawnOnObjectContact, names_174), not on the flight's end: a projectile that stays stuck (no fuse, the hold) leaves
		// its entity at the stick. Zarya's Graviton Surge 0x25F n1 (stick block with fuse null = -1 and hold 1, all four flags
		// set; the only volley of 11 with a landing spec whose stick does not finish it) opened its field 0x3E2 one second
		// after the orb met the floor, when the hold let it go (s159, user: the surge goes off late).
		c.leave(r)
	}
	switch {
	case st.Fuse == 0:
		// CODE: the attach 0xD78B50 calls Projectile_Stop 0xD72FD0 when the block's fuse (+0x38) is 0; it sets the finished byte
		// +0xD4 and calls the projectile system's finish (+0xB0), the finish a lifetime's end calls too (Projectile_Expire
		// 0xD74EC0). So the drawn shot ends here as at an expiry (its finished state at the stop, then its destroy), unless the
		// entity stays for its own graphs (keepStopped: Symmetra's sentry, Junkrat's mine, Sombra's Translocator, whose drawn
		// shot is the entity the clients keep). Before, the drawn shot was left to its bound: Torbjörn's thrown kit 0x16C5 n3
		// (no graphs) stood on every client next to the turret it left (client entxf: A00C0000 alive 18 s after the turret's
		// create, tt14), the "turret drawn twice".
		// A volley with a landing spec leaves its entity there: the projectile ended where it stuck (Torbjörn's turret, 0x16C5 n3:
		// stick on category 2 with fuse 0, entity 0x28B7). HYPOTHESIS (gap-projectile-confirmation): the server's own creation
		// code is not in the client (the spec's entity, flags record +0x58 copied at 0xD8BFD0, has no client reader, vb1).
		c.logShot(r, how+", stuck, fuse 0: finished")
		c.leave(r)
		kept := c.cfg.Projectile != nil && c.cfg.Projectile.RunsGraphs(r.Definition)
		c.keepStopped(r)
		c.end(r)
		if !kept && r.Shot != nil {
			c.projectiles.Landed(r.Shot, r.Position, false, 0)
			c.projectiles.Flown(r.Shot, r.Flown)
		}
		return
	case st.Fuse > 0 && st.Fuse < r.Left && !math.IsInf(r.Left, 1): // no lifetime: no clock to advance
		r.Left -= math.Round((r.Left-st.Fuse)/Tick) * Tick // the client's clock advances by whole ticks
		c.logShot(r, fmt.Sprintf("%s, stuck, fuse %g", how, st.Fuse))
	default:
		c.logShot(r, how+", stuck")
	}
}

// keepStopped lets the server's entity of a projectile whose flight finished without an explosion (stuck with fuse 0, or a
// hit that neither explodes, sticks nor bounces) stay where it is when the entity runs graphs of its own: the flight is over,
// the entity is its graphs' to end (a destroy, its keeping state, or the set's life bound), not the flight's. Symmetra's
// Sentry Turret (0x157E n30, lifetime 0, fuse 0) is its projectile entity 0x2658; Junkrat's Concussion Mine 0x0F9B and
// Sombra's Translocator 0x1575 stick with fuse 0 under a volley lifetime, and Mei's Blizzard drone 0x0946 (graph 0x065E:
// TrackTargets + ModifyHealth, the storm itself) lands on a wall: ending them with the flight took each away 0.13-0.16 s
// after the throw (me5/me6 sweep). A lifetime that runs out or an explosion still ends the entity (Ended).
// HYPOTHESIS (gap-projectile-confirmation): the stock Projectile_Stop's entity teardown is not read; the split is from the data.
func (c *Combat) keepStopped(r *Rocket) {
	if r.Entity == 0 || c.cfg.Projectile == nil || !c.cfg.Projectile.RunsGraphs(r.Definition) {
		return
	}
	if !c.displaced(r) {
		c.cfg.Projectile.Move(r.Entity, r.Position)
		c.ride(r, r.Entity)
	}
	if r.Shot == nil {
		// No client holds a copy of it: an unleased shot of a ShotsOnly volley is a record with no projectile entity (0xAE5D90
		// applies it to the running volley only; census.Classify), so the entity that stays is the server's to show. Live
		// (w59, 2026-10-29) the turret stood and fired on the server alone: the clients saw the shot's tracer and the hits.
		c.cfg.Projectile.Show(r.Entity)
	} else {
		r.Shot.Stands = r.Entity // the clients' copy is drawn for the entity now: it ends with it (endStood)
		// The copies are the clients' own projectile with no statescript of the entity's graphs, so the effects those graphs
		// play (Ashe's Dynamite 0x1502 n2 -> n44 0x26EF synced list 0x1AF, the mine 0x096B n10 -> 0x26A3) reached no client: the
		// made entity was unshown for as long as its shot was leased. It is shown from its stop, beside the copy, so its states
		// reach the owner and every other client under its own id (fx3). HYPOTHESIS: that the client draws these effects from the
		// entity's synced states is not read; a shown projectile entity draws no model of its own (sk7), so no second dynamite.
		c.cfg.Projectile.Show(r.Entity)
		if !r.Shot.Stuck() {
			c.projectiles.Rests(r.Shot, r.Position)
		}
	}
	c.flightOver(r, r.Entity)
	r.Entity = 0 // end then leaves it standing
}

// ProjectilePlaces says where a kept projectile entity stands now (a graph may have moved it: Wrecking Ball's mine, Symmetra's teleporter).
type ProjectilePlaces interface {
	PlaceOf(id uint32) (Vec, bool)
}

// endStood ends the drawn shot of a stopped projectile whose server entity has gone (keepStopped): the clients' copy is that
// entity, so it goes with it. A second Concussion Mine ends the first by its keep limit (pet m_maxNumPetsThisType 1, entities.keepPets):
// the server's mine died and its graph 0x096B removed it (n10 health <= 0 -> n58 effect 0x26A3, n15 Wait -> n14 Remove), but its
// shot lived on to its bound (1000 s), so every client kept the first mine lying (jm1). The same holds for whatever else ends
// such an entity (its own graph's Remove after a detonation, a hero swap, a kill). HYPOTHESIS (gap-projectile-confirmation):
// the stock server's teardown of the client's copy is not read; a plain destroy, as at a swap (Orphaned), plays no
// destroy effect on the copy.
func (c *Combat) endStood() {
	l, ok := c.cfg.Projectile.(ProjectileLives)
	if !ok {
		return
	}
	places, _ := c.cfg.Projectile.(ProjectilePlaces)
	for _, shot := range slices.Clone(c.projectiles.Shots()) { // Drop takes the shot out of the list
		if shot.Stands != 0 && !shot.Ended && !l.Lives(shot.Stands) {
			c.projectiles.Drop(shot, c.tick)
		} else if shot.Stands != 0 && !shot.Ended && places != nil {
			if at, ok := places.PlaceOf(shot.Stands); ok {
				c.projectiles.StuckMoved(shot, at, c.tick)
			}
		}
	}
}

// bodyNormal stands in for the normal of the client's hit on a body. It comes from the capsule and not from the hit volumes: straight
// out from its axis, or back along the flight for a point on the axis.
func bodyNormal(t Target, point, velocity Vec) Vec {
	a, b := t.Segment()
	axis := vec.Sub(b, a)
	share := 0.0
	if squared := vec.Dot(axis, axis); squared > epsilon {
		share = max(min(vec.Dot(vec.Sub(point, a), axis)/squared, 1), 0)
	}
	out := vec.Sub(point, Along(a, axis, share))
	switch {
	case vec.Dot(out, out) > epsilon:
		return vec.Normalize(out)
	case vec.Dot(velocity, velocity) > epsilon:
		return scaled(vec.Normalize(velocity), -1)
	}
	return Vec{0, 1, 0}
}

// attached is a tick of a stuck projectile: it goes where its carrier goes, at the offset it stuck at (how the carrier turns
// is not followed), its lifetime runs unless the block pauses it (Stick.Pause), and it lets go when the longest stay is over
// or the body is gone.
func (c *Combat) attached(r *Rocket) {
	if !r.Flight.Stick.Pause {
		r.Left -= Tick
	}
	r.Flown += Tick
	r.Hold -= Tick
	if r.Carrier != 0 {
		carrier, ok := c.carrierOf(r.Carrier)
		if r.carrierFramed {
			carrier, ok = c.objectFrame(r.Carrier)
		}
		if !ok {
			c.detach(r, "its body is gone")
			return
		}
		offset := r.CarrierOffset
		if r.carrierFramed {
			offset = rotated(carrier.Turn, offset)
		}
		r.Position = Vec{carrier.Feet[0] + offset[0], carrier.Feet[1] + offset[1], carrier.Feet[2] + offset[2]}
	}
	if r.Left <= epsilon {
		c.expire(r)
	} else if r.Hold <= epsilon {
		c.detach(r, "its stay is over")
	}
}

// objectFrame is a map object's frame now as a Target (its origin as the feet, its rotation as the turn): what toBody takes a point
// into; false when the arena knows no such object.
func (c *Combat) objectFrame(entity uint32) (Target, bool) {
	f, ok := c.cfg.Arena.(ObjectFrames)
	if !ok {
		return Target{}, false
	}
	at, rotation, ok := f.ObjectFrame(entity)
	if !ok {
		return Target{}, false
	}
	if rotation == ([4]float64{}) {
		rotation[3] = 1
	}
	return Target{Entity: entity, Feet: at, Turn: rotation}, true
}

// ride makes the entity that stays where the flight ended ride the map object it ended on (Rocket.On), when there is one.
func (c *Combat) ride(r *Rocket, id uint32) {
	if p, ok := c.cfg.Projectile.(ProjectileRiders); ok && id != 0 && r.On != 0 {
		p.Ride(id, r.On)
	}
}

// carrierOf is the body that has the entity id now, false when none has.
func (c *Combat) carrierOf(entity uint32) (Target, bool) {
	for t := range c.eachTarget() {
		if t.Entity == entity {
			return t, true
		}
	}
	return Target{}, false
}

// detach lets a stuck projectile go (Projectile_Detach, RVA 0xD79180), with no speed: it explodes when its explosion block says so,
// it is finished when it stuck more often than DetachMax, and else it is free again and falls from rest, now under the gravity
// that acts after a stick too.
func (c *Combat) detach(r *Rocket, why string) {
	r.Stuck, r.Carrier, r.carrierFramed = false, 0, false
	r.Velocity = Vec{}
	blast := r.Flight.Explosion
	switch {
	case blast != nil && blast.Detach:
		c.logShot(r, "detached ("+why+"), exploded")
		r.exploded = true
		c.landed(r)
		if c.blast(r, r.Position, Target{}) {
			r.countHit()
		}
	case r.Sticks > r.Flight.Stick.DetachMax:
		// The copy finishes itself here: Projectile_Detach 0xD79180 sets its finished byte +212 and calls its finish slot +176 from
		// its own let-go frame, which the stuck record gave it. Its destroy carries no state.
		c.logShot(r, "detached ("+why+"): finished")
		if r.Shot != nil {
			c.projectiles.FinishedItself(r.Shot)
		}
		c.keepAfterLetGo(r)
		c.landed(r)
	default:
		c.logShot(r, "detached ("+why+")")
	}
}

// keepAfterLetGo leaves a stuck projectile's entity to its graphs when its stay is over: with no explosion block its stick was the stop they
// took (Stuck), and the rest of their time is theirs. Hanzo's Sonic Arrow: stay m_stickDuration 5 s, but 0x00C3 n12 sets its search to 6 s (n9), then
// n15 effect 0x295 and n5 conceal, n6 0.2 s, n1 destroy: ended with the flight it never saw its last second or its end. Data, not client code: the stock teardown is not read.
func (c *Combat) keepAfterLetGo(r *Rocket) {
	if r.Entity == 0 || c.cfg.Projectile == nil || r.Flight.Explosion != nil || !c.cfg.Projectile.RunsGraphs(r.Definition) || !c.answersItsStop(r.Definition) {
		return
	}
	id := r.Entity
	if !c.displaced(r) {
		c.cfg.Projectile.Move(id, r.Position)
	}
	c.flightOver(r, id)
	r.Entity = 0 // landed then leaves it standing
}

// scaled is a vector times a number.
func scaled(v Vec, k float64) Vec { return Vec{v[0] * k, v[1] * k, v[2] * k} }

// leavesOnContact says the volley's landing spec spawns its entity on this hit (Rocket.LeavesOn): a world hit by its category's
// flag, an entity's by the object flag.
func (r *Rocket) leavesOnContact(hit rocketHit) bool {
	if hit.body {
		return r.LeavesOn[3]
	}
	return hit.category >= 0 && hit.category < 3 && r.LeavesOn[hit.category]
}

// landingOrients reads the landing spec's m_orientToHitNormal (m_orientToHitNormal, names_174); a null flag or no spec is false. Set on
// 7 of the 13 volleys with a spec object (Biotic Field 0x257 n4, Torbjörn's kit 0x16C5 n3, 0x56 n1, 0x9BA n7, 0x11F3 n6,
// 0x16DA n36, 0x2535 n0), 0 on 0xCF5 n29 and 0x1761 n21, null on Graviton Surge 0x25F n1 and 0xBD7 n1 (s173 census).
func landingOrients(state *runtime.State) bool {
	spec := projectiles.LandingSpec(state)
	return spec != nil && boolOf(state, spec["m_orientToHitNormal"])
}

// landingContacts reads the landing spec's contact flags (STUStatescriptWeaponProjectileSpawn): m_spawnOnCeilingContact
// (m_spawnOnCeilingContact), m_spawnOnWallContact, m_spawnOnFloorContact, m_spawnOnObjectContact, in
// the order of the hit categories (Flight.Category) and then an entity's. A null flag is false.
func landingContacts(state *runtime.State) [4]bool {
	spec := projectiles.LandingSpec(state)
	if spec == nil {
		return [4]bool{}
	}
	return [4]bool{boolOf(state, spec["m_spawnOnCeilingContact"]), boolOf(state, spec["m_spawnOnWallContact"]), boolOf(state, spec["m_spawnOnFloorContact"]), boolOf(state, spec["m_spawnOnObjectContact"])}
}
