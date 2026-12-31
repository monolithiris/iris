// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"sort"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/vec"
)

// Knockback is the push a ModifyHealth package (STUStatescriptModifyHealth) names, as the client's record of it holds it and its
// push vector uses it. The record builder reads the package's fields
// from the object at their places in the type's field table (: m_knockbackSourcePosition, m_knockbackOverrideVec, m_adjustOverrideVecYawAndSourceOnDeflect,
// m_knockbackLateralImpulse, m_knockbackVerticalScalar, m_knockbackMinVerticalImpulse, m_knockbackMaximumVelocity at +0x60 to +0x90, read at +0x58 to +0x88 of the object pointer it is given)
// into the record: the centre, an entity or a position (record +0x48, its kind word +0x54), the package's own velocity (+0x60,
// with the flag that the package names it at +0x70:), the push (+0x74, default 0), the lift (+0x78, default
// 0), the least vertical speed and the top speed;
// the rings {m_radius, m_knockbackLateralScalar the push's scalar, m_knockbackVerticalScalar the lift's}. So m_knockbackMinVerticalImpulse is no lift: it is the floor of the
// vertical part. After commit c6a7e5c6 (combat/knockback.go, knockcentre.go), read again here. The
// server adds the velocity to the body's through mover.KnockFrom (the client's receiver by the branch its one caller
// takes: mover/knock.go), where the knockback scale (mods 0x1A) applies.
type Knockback struct {
	// Push is the horizontal push (m_knockbackLateralImpulse), Lift the push along the vertical part of the direction (m_knockbackVerticalScalar).
	Push, Lift float64
	// MinUp is the least vertical speed the push leaves inside a ring whose lift scalar is above 0 (m_knockbackMinVerticalImpulse, -FLT_MAX when
	// unset); MaxSpeed the top speed (m_knockbackMaximumVelocity, FLT_MAX when unset), against the body's velocity along the push.
	MinUp, MaxSpeed float64
	// Scale is an explosion's own push on its shooter (m_selfKnockbackScalar of the explosion block, 1 when unset: ctx +0xCC of
	//); 1 for every other push.
	Scale float64
	// Directed says the package names its own velocity (m_knockbackOverrideVec, Vector): the record's flag +0x70 (ctx +0xB8), by which the
	// client's push is that vector scaled by the rings, not the push away from the centre.
	Directed bool
	Vector   Vec
	// TurnsOnDeflect is m_adjustOverrideVecYawAndSourceOnDeflect (record +0x72): deflectedBy.
	TurnsOnDeflect bool
	// Centre is the point the push is away from when the package names a position (centred); CentreEntity the entity whose
	// place it is when the package names an entity (GetOwner, STUConfigVarGetOwner, in 21 of the 49 uses of m_knockbackSourcePosition in the install).
	Centre       Vec
	centred      bool
	CentreEntity uint32
	// place is where the statescript's world has the centre entity (placed): the centre when the entity is no body the
	// combat knows (a made entity: Junkrat's Concussion Mine 0x0F9B, graph 0x096B n2, centre STUConfigVarGetOwner = the mine).
	place  Vec
	placed bool
	// ofShot says the centre is the place of the shot's own projectile (shotKnockOf): where it lands, given at the hit (knockDirect).
	ofShot bool
	// Rings are sorted by radius.
	Rings []KnockRing
	// by names who pushes, for the server log's knock line (push): the shooter and the package's graph and node, or the blast.
	by string
	// pusher is the combatant credited with the push, nil for nobody (a map object's, the world's): the spawn room's shelter
	// keeps a body's own push off it (sheltered).
	pusher Combatant
}

// KnockRing is one ring of a knockback: at its radius the push and the lift are multiplied by its scalars, between two rings by
// what lies on the straight line from one to the other, and past the last there is no push.
//
// The ring's m_knockbackScalar (STUStatescriptModifyHealthKnockbackRing +0x8, set on 27 of the install's 29 rings) is not read:
// the record builder's ring loop evaluates +0x0, +0x10 and +0x18 only, into a
// 12-byte record ring {radius, push scalar, lift scalar}, and the push vector reads the record rings 12 bytes apart
// . It never enters the client's push.
type KnockRing struct{ Radius, Push, Lift float64 }

// knockFloat is the smallest push or lift that pushes: returns the zero vector at once when neither |lift| (ctx +0xC0)
// nor |push| (ctx +0xBC) is over 0.004 and the package names no velocity. The same 0.004 is the
// tolerance by which calls the body's axis a point.
const knockFloat = 0.004

// knockAim is how far over the closest point of the body's axis the push aims.
const knockAim = 0.2

// tiny is the squared length under which the client calls a vector none.
const tiny = 1.1754944e-36

// pushes reports whether the record pushes at all (knockFloat).
func (k Knockback) pushes() bool {
	return math.Abs(k.Lift) > knockFloat || math.Abs(k.Push) > knockFloat || k.Directed
}

// evaluator evaluates a config var: the statescript's that runs the package.
type evaluator func(cfg any) expr.Value

// evaluatorOf is the evaluator of a state's own instance.
func evaluatorOf(state *runtime.State) evaluator {
	return func(cfg any) expr.Value { return state.Evaluate(cfg, false) }
}

// knockRecord is a package's knockback record, evaluated with the statescript that runs it.
func knockRecord(eval evaluator, modify data.Object) Knockback {
	k := Knockback{Scale: 1, MinUp: -math.MaxFloat32, MaxSpeed: math.MaxFloat32}
	k.Push = number(eval(modify[stuname.M_knockbackLateralImpulse]), 0)
	k.Lift = number(eval(modify[stuname.M_knockbackVerticalScalar]), 0)
	if modify[stuname.M_knockbackMinVerticalImpulse] != nil {
		k.MinUp = number(eval(modify[stuname.M_knockbackMinVerticalImpulse]), k.MinUp)
	}
	if modify[stuname.M_knockbackMaximumVelocity] != nil {
		k.MaxSpeed = number(eval(modify[stuname.M_knockbackMaximumVelocity]), k.MaxSpeed)
	}
	if modify[stuname.M_knockbackOverrideVec] != nil {
		v, _ := eval(modify[stuname.M_knockbackOverrideVec]).(expr.Vec3) // zero when it is none
		k.Directed, k.Vector = true, Vec{v.X, v.Y, v.Z}
	}
	k.TurnsOnDeflect = expr.Truthy(eval(modify["m_adjustOverrideVecYawAndSourceOnDeflect"]))
	if cfg := modify[stuname.M_knockbackSourcePosition]; cfg != nil {
		switch v := eval(cfg).(type) {
		case expr.Vec3:
			k.Centre, k.centred = Vec{v.X, v.Y, v.Z}, true
		case expr.Entity:
			if expr.ValidEntity(v.ID) {
				k.CentreEntity = v.ID
			}
		}
	}
	list, _ := modify["m_knockbackRings"].(data.List)
	k.Rings = ringsOf(eval, list)
	return k
}

// knockOf is the knockback a graph's ModifyHealth package gives the target it is given to; false when it pushes nothing
// (knockFloat) or has no point to push from: a package that names no centre pushes only by its own velocity (Directed), whose
// rings are then searched at 0 (HYPOTHESIS D1 in gap-graph-damage).
//
// A package that names an entity centre keeps that entity's place as its world knows it (CODE: reads a kind 0xA
// centre from the entity's transform, any entity), for an entity that is no body (a mine).
// A package that names no centre and no velocity (Brigitte's Shield Bash 0x0EE3 n15: push 3, floor 1, rings 1/1 r99) pushes
// away from the place of the entity whose statescript runs it. HYPOTHESIS (kn1, gap-graph-damage): the client evaluates a
// none-centre push only about an explosion's own point (ctx+0x60, whose only caller is
// Explosion_ApplyKnockbackLocal: sb2), so a statescript push's centre is the server's; the running entity is the
// package's analogue of the blast. Refuted by a recorded Shield Bash whose push direction is not away from Brigitte.
func knockOf(state *runtime.State, modify data.Object) (Knockback, bool) {
	k := knockRecord(evaluatorOf(state), modify)
	if state != nil && state.Inst != nil && state.Inst.Comp != nil && state.Inst.Comp.World != nil {
		world := state.Inst.Comp.World
		if k.CentreEntity != 0 {
			v := world.Position(k.CentreEntity)
			k.place, k.placed = Vec{v.X, v.Y, v.Z}, true
		} else if !k.centred && !k.Directed && state.Inst.Comp.Entity != 0 {
			v := world.Position(state.Inst.Comp.Entity)
			k.Centre, k.centred = Vec{v.X, v.Y, v.Z}, true
		}
	}
	return k, k.gives()
}

// shotKnockOf is the knockback of a volley's package whose centre is the place of the volley's own projectile: a
// STUConfigVarGetEntityPosition of the variable the volley writes its shot's entity to (m_out_ProjectileID). Sigma's Accretion
// 0x1BBB n9 impact: push 6, floor 3, about #20360. The hit definition is evaluated when the shot leaves, before the shot's entity
// is written there (madeEntityVar queues it for the next frame), so the centre is left to the hit, which gives the place the
// projectile landed at (knockDirect). false: the package's centre is no such entity, or it pushes nothing.
func shotKnockOf(state *runtime.State, modify data.Object) (Knockback, bool) {
	if state == nil || state.Node == nil {
		return Knockback{}, false
	}
	centre, _ := modify[stuname.M_knockbackSourcePosition].(data.Object)
	if centre == nil || centre["$"] != "STUConfigVarGetEntityPosition" {
		return Knockback{}, false
	}
	of, ok := expr.Dynamic(centre["m_entity"])
	shot, written := expr.Lvalue(state.Node.Field("m_out_ProjectileID"))
	if !ok || !written || of != shot {
		return Knockback{}, false
	}
	k := knockRecord(evaluatorOf(state), modify)
	k.centred, k.CentreEntity, k.ofShot = false, 0, true
	return k, k.pushes()
}

// deflectedBy is the hit of a shot that a deflector sends back along aim. When the package turns its push on a deflection
// (Coach Gun 0x1513 n41, Whole Hog 0x01C6 n33), the push is the deflector's: from its place, and the package's own velocity
// points where it aims on the ground, its height as it was. INFERRED from the field's name: the client's branch for it does
// not run (velocity).
func (h *HitDef) deflectedBy(deflector uint32, aim Vec) *HitDef {
	if h.Knock == nil || !h.Knock.TurnsOnDeflect {
		return h
	}
	sent, k := *h, *h.Knock
	k.CentreEntity, k.centred, k.placed = deflector, false, false
	if flat := math.Hypot(aim[0], aim[2]); flat > 0 {
		along := math.Hypot(k.Vector[0], k.Vector[2]) / flat
		k.Vector = Vec{aim[0] * along, k.Vector[1], aim[2] * along}
	}
	sent.Knock = &k
	return &sent
}

// gives reports whether a graph's package pushes the target it is given to (knockOf).
func (k Knockback) gives() bool {
	return k.pushes() && (k.centred || k.CentreEntity != 0 || k.Directed)
}

// explosionKnockOf is the knockback an explosion block's package names, about the blast: scale is the block's m_selfKnockbackScalar, the
// push on its own shooter. false: the package pushes nothing.
func explosionKnockOf(state *runtime.State, modify data.Object, scale float64) (Knockback, bool) {
	k := knockRecord(evaluatorOf(state), modify)
	k.Scale = scale
	k.centred, k.CentreEntity = false, 0 // the client's own push is about the blast
	return k, k.pushes()
}

// ringsOf evaluates the rings of a package's knockback, sorted by radius.
func ringsOf(eval evaluator, list data.List) []KnockRing {
	var rings []KnockRing
	for _, item := range list {
		ring, ok := item.(data.Object)
		if !ok {
			continue
		}
		rings = append(rings, KnockRing{
			Radius: number(eval(ring["m_radius"]), 0),
			Push:   number(eval(ring[stuname.M_knockbackLateralScalar]), 0),
			Lift:   number(eval(ring[stuname.M_knockbackVerticalScalar]), 0),
		})
	}
	sort.SliceStable(rings, func(i, j int) bool { return rings[i].Radius < rings[j].Radius })
	return rings
}

// ringAt is the push and lift scalars of the rings at a gap: 1 and 1 with no rings; the first ring whose
// radius is over the gap gives its own when it is the first, else a straight line from the ring before (the share over at least
// 1e-4 m); 0 and 0 past the last.
func (k Knockback) ringAt(gap float64) (push, lift float64) {
	if len(k.Rings) == 0 {
		return 1, 1
	}
	for i, ring := range k.Rings {
		if gap >= ring.Radius {
			continue
		}
		if i == 0 {
			return ring.Push, ring.Lift
		}
		last := k.Rings[i-1]
		share := (gap - last.Radius) / math.Max(1e-4, ring.Radius-last.Radius)
		return last.Push + (ring.Push-last.Push)*share, last.Lift + (ring.Lift-last.Lift)*share
	}
	return 0, 0
}

// velocity is the velocity change a body at t takes from the knockback about the point e, its own velocity being moving (the
// top speed is measured against it), as computed for a body (h and r the body's height and
// radius, M its middle, the feet plus h/2):
//
// 1. the gap is |M - e| less r, at least 0; the direction starts as M - e normalised;
// 2. unless the body's axis is a point or r is 0, the closest point C to e of the
// axis from h/3 over the feet to the top is found; a
// centre within r of it is moved out sideways to r (e' = C's ground place plus r along e's ground offset from C, at e's
// height:) and C is found again; the direction is C + (0, 0.2, 0) - e' normalised, when it has a length;
// 3. the rings give the push's and the lift's scalars at the gap (ringAt);
// 4. the push is the direction's ground part, normalised when its square is 1.18e-36 or more, times the push and its
// scalar; the vertical part is the direction's height times the lift and its scalar;
// 5. a package's own velocity replaces it, its ground lanes times the push scalar and its height times the lift scalar
// ; the whole is times the scale (ctx +0xCC);
// 6. inside a ring whose lift scalar is over 0 the vertical part is raised to MinUp (less ctx +0xA4, which
// the only caller passes as 0), and the length is held to MaxSpeed less the body's velocity along the push, not
// under 0.
//
// false: the push comes to nothing (outside the rings). Not read: the branch on ctx +0xD0, which takes a
// fixed direction and the first ring's scalars. No record field sets it: the only caller passes 0 (bl, cleared at
// , stored). The deflect branch (ctx +0xB9, m_adjustOverrideVecYawAndSourceOnDeflect, record +0x72) also
// needs ctx +0xB0 != +0xB4, and passes one value for both. m_knockbackUseMinDirectionalMethod
// has no client reader: copies +0x70 and +0x72 only.
func (k Knockback) velocity(e Vec, t Target, moving Vec) (Vec, bool) {
	h, r := t.Height, t.Radius
	feet := t.Feet
	middle := Vec{feet[0], feet[1] + h/2, feet[2]}
	gap, dir := 0.0, Vec{}
	if d := vec.Sub(middle, e); vec.Dot(d, d) >= tiny {
		l := vec.Length(d)
		gap, dir = math.Max(0, l-r), scaled(d, 1/l)
	}
	low, high := middle[1]-h/6, middle[1]+h/2
	if high-low > knockFloat && r > 0 {
		closest := func(p Vec) Vec { return Vec{feet[0], math.Min(math.Max(p[1], low), high), feet[2]} }
		c := closest(e)
		if d := vec.Sub(c, e); vec.Dot(d, d) < r*r {
			hx, hz := e[0]-c[0], e[2]-c[2]
			if l := math.Hypot(hx, hz); l > 0 {
				hx, hz = hx/l, hz/l
			}
			e = Vec{c[0] + r*hx, e[1], c[2] + r*hz}
			c = closest(e)
		}
		if d := (Vec{c[0] - e[0], c[1] + knockAim - e[1], c[2] - e[2]}); vec.Dot(d, d) >= tiny {
			dir = scaled(d, 1/vec.Length(d))
		}
	}
	pushScale, liftScale := k.ringAt(gap)
	ground := Vec{dir[0], 0, dir[2]}
	if flat := ground[0]*ground[0] + ground[2]*ground[2]; flat >= tiny {
		ground = scaled(ground, 1/math.Sqrt(flat))
	}
	v := Vec{ground[0] * k.Push * pushScale, dir[1] * k.Lift * liftScale, ground[2] * k.Push * pushScale}
	if k.Directed {
		v = Vec{k.Vector[0] * pushScale, k.Vector[1] * liftScale, k.Vector[2] * pushScale}
	}
	return k.finish(v, liftScale, moving)
}

// finish is steps 5 and 6 of velocity after the push is made: the scale, the floor of the vertical part inside a ring that
// lifts, and the top speed.
func (k Knockback) finish(v Vec, liftScale float64, moving Vec) (Vec, bool) {
	v = scaled(v, k.Scale)
	if liftScale > 0 {
		v[1] = math.Max(v[1], k.MinUp)
	}
	if l := vec.Length(v); l*l >= tiny && k.MaxSpeed < math.MaxFloat32 {
		along := scaled(v, 1/l)
		v = scaled(along, math.Max(0, math.Min(l, k.MaxSpeed-vec.Dot(moving, along))))
	}
	return v, v != Vec{}
}

// tellKnocked is Config.Knocked.
func (c *Combat) tellKnocked(knocker Combatant, t Target) {
	if c.cfg.Knocked != nil {
		c.cfg.Knocked(knocker, t)
	}
}

// Carried is a combatant that can say an Attach of its graph holds its body on another entity.
type Carried interface{ Carried() bool }

// knockedMessage (0x83A) is the game message a made body is told when a push with an impulse reaches it. DATA: seven entries
// receive it and one graph relays it: the made Assassin's body graph 0x1460 (rid 28) sends it on to its controller
// (STUConfigVarGetEntityController, rid 29), whose 0x1158 (rid 75) leaves the pin's attack state 2 for 3, and 0x13AA (rid 8) aborts its
// Attach and stops. No graph raises it first, so the engine does: INFERRED (the client's emitter is not found), and that it
// comes with the push, before an attachment holds the body.
const knockedMessage = 0x024000000000083A

// knock pushes a target a graph's package was given to, about the package's centre: its position, the feet of the entity it
// names (its place in the statescript's world when it is no body the combat knows: knockOf) (HYPOTHESIS, gap-graph-damage: the entity's place, its feet for a body; reads a centre of kind 0xA, an entity, from its transform
// behind junk code, refuted by a recorded push about a body whose direction is from another point of it),
// or, for a directed package with none, its rings at 0 (HYPOTHESIS D1, gap-graph-damage). A centre entity that is no body the combat knows pushes
// nothing unless its place is known (knockOf).
func (c *Combat) knock(t Target, k Knockback) {
	centre, ok := k.Centre, k.centred
	if k.CentreEntity != 0 {
		if centre, ok = c.feetOf(k.CentreEntity); !ok {
			if !k.placed {
				return
			}
			centre, ok = k.place, true
		}
	}
	if eventlog.On {
		eventlog.Knocked(t.Entity, k.Push, k.Lift, k.MinUp, centre)
	}
	if !ok {
		c.push(t, k.pusher, k.by, func(at Target, moving Vec) (Vec, bool) {
			pushScale, liftScale := k.ringAt(0)
			return k.finish(Vec{k.Vector[0] * pushScale, k.Vector[1] * liftScale, k.Vector[2] * pushScale}, liftScale, moving)
		})
		return
	}
	c.knockFrom(t, k, centre)
}

// knockBy names a push's source for the log's knock line: the combatant and where the package is (a graph's node, a blast).
func knockBy(who Combatant, where string) string {
	name := "nobody"
	if who != nil {
		name = who.Name()
	}
	return name + " " + where
}

// feetOf is where a body the combat knows stands; false for an entity that is none.
func (c *Combat) feetOf(entity uint32) (Vec, bool) {
	for t := range c.eachTarget() {
		if t.Entity == entity {
			return t.Feet, true
		}
	}
	return Vec{}, false
}

// knockFrom pushes a target about a point (velocity).
func (c *Combat) knockFrom(t Target, k Knockback, point Vec) {
	c.push(t, k.pusher, k.by, func(at Target, moving Vec) (Vec, bool) { return k.velocity(point, at, moving) })
}

// BotFlier is an arena that flies a training bot a push moves with a mover of its body (match/botknock.go), after
// commit c6a7e5c6 (combat.BotKnocker): the bot's body is a hero body with the mover record a player's has
// (Movers.Find of its definition), so the push goes through the same receiver as a player's body (mover/knock.go: the knockback
// scale of mods 0x1A, the ground deceleration's mod of mover.knockback_time). nil: the bot cannot be moved (it is dead, held,
// or its body has no mover).
type BotFlier interface {
	BotMover(b *bots.Bot) *mover.Mover
}

// BotKnockScaler is an arena that knows a training bot's knockback scale (its flight's mover's, else its statescript's
// movement mods': a trap's mod 26 at 0).
type BotKnockScaler interface {
	BotKnockScale(b *bots.Bot) float64
}

// knockScale is the target's knockback scale: its mover's, a training bot's from its arena (BotKnockScaler), else 1.
func (c *Combat) knockScale(t Target) float64 {
	if t.Mover != nil {
		return t.Mover.KnockScale()
	}
	if s, ok := c.cfg.Arena.(BotKnockScaler); ok && t.Bot != nil && !t.Pet {
		return s.BotKnockScale(t.Bot)
	}
	return 1
}

// push gives a target the velocity worked out from where its body is, and how it moves, when its mover's tick takes it
// (mover.KnockFrom: a statescript that pushes a body and moves it in the same frame means the place after the move). A training
// bot takes it on the mover its arena flies it with (BotFlier). A target with no mover takes none, a dead one none, none a
// body the spawn room shelters from the pusher (sheltered), and none a body an Attach holds on another entity (K4 of
// possession.md).
//
// Each push a mover takes writes one server log line (by, the body, its velocity then and the push), so a playtest's
// movement mismatch can be laid against the pushes the server gave (s112: an enemy push the owner's client cannot predict,
// mover/knock.go).
func (c *Combat) push(t Target, pusher Combatant, by string, velocity func(at Target, moving Vec) (Vec, bool)) {
	if (!t.Pet && c.vitalsOf(t).Dead()) || c.sheltered(pusher, t) {
		return
	}
	if t.Mover == nil && t.Bot != nil && !t.Pet {
		if f, ok := c.cfg.Arena.(BotFlier); ok {
			t.Mover = f.BotMover(t.Bot)
		}
	}
	if t.Mover == nil {
		return
	}
	if impulse, applies := velocity(t, t.Mover.Velocity); applies && impulse != (Vec{}) {
		if t.Pet && t.PetScript != nil {
			if script := t.PetScript(); script != nil {
				script.Comp.SendMessage(knockedMessage, nil, t.Entity) // the engine's, on the body itself
			}
		}
	}
	if carried, ok := t.Player.(Carried); ok && !t.Pet && carried.Carried() {
		return
	}
	m := t.Mover
	if eventlog.On {
		c.follow(t.Entity, m)
	}
	m.KnockFrom(func(feet [3]float64) ([3]float64, bool) {
		at := t
		at.Feet = feet
		v, ok := velocity(at, m.Velocity)
		if ok && c.cfg.StateTrace { // a trace: on a served server one in seven log bytes was a knock line
			c.cfg.Log.Infof("[game] %s: knock on %08X by %s: moving %.3f,%.3f,%.3f, push %.3f,%.3f,%.3f (times the knockback scale %.3f)",
				c.cfg.Arena.Label(), t.Entity, by, m.Velocity[0], m.Velocity[1], m.Velocity[2], v[0], v[1], v[2], m.KnockScale())
			if eventlog.On {
				eventlog.KnockVelocity(t.Entity, feet, v)
			}
		}
		return v, ok
	})
}

// followTicks is how long the matrix log follows a pushed body (eventlog.Followed): a second of server ticks.
const followTicks = 62

// knockFollow is a pushed body the matrix log follows: its mover and the last tick it is followed on.
type knockFollow struct {
	mover *mover.Mover
	until int
}

// follow starts (or extends) the matrix log's following of a pushed body.
func (c *Combat) follow(entity uint32, m *mover.Mover) {
	if c.followed == nil {
		c.followed = map[uint32]knockFollow{}
	}
	c.followed[entity] = knockFollow{mover: m, until: c.tick + followTicks}
}

// logFollowed writes a line per followed body for this tick and drops the ones whose second is over.
func (c *Combat) logFollowed() {
	for entity, f := range c.followed {
		if c.tick > f.until {
			delete(c.followed, entity)
			continue
		}
		eventlog.Followed(entity, c.tick, f.mover.Position, f.mover.Velocity)
	}
}
