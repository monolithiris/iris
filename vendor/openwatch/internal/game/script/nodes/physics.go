// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The physics classes that push the physics world, after commit c6a7e5c6 (nodes/explosion.go,
// nodes/physics_shot.go), read again in the 1.74 client: the blast STUStatescriptStatePhysicsExplosion and the shot
// STUStatescriptStatePhysicsImpulseRay. The client hands each to its physics world, which pushes the dynamic bodies and plays the contact effects
// (its own) and takes health off the map's breakable prop zones (the server's to decide: which prop breaks). The node offsets
// below are the client's records of the two classes (field hash and offset; the blast's, the shot's at
//), less the 8 the readers' node pointer is past the record's base.

// Explosion is a PhysicsExplosion's blast as it is handed to the physics world: the record the client's builder
// fills (CODE): m_position (+0xE8) at the record's +0x00, m_magnitude (+0xF8, the strength) at +0x30, m_damageOverride (+0x100, the
// prop damage, -1 when the node has none) at +0x34, m_radius (+0x108, at least 0) at +0x38, m_damageClass (+0x138, the level, 3
// when the node has none) at +0x58.
type Explosion struct {
	// Entity is the entity whose script runs the state.
	Entity              uint32
	Position, Direction expr.Vec3
	Radius, Falloff     float64
	Keep, Lift          float64
	// Strength is m_magnitude, PropDamage m_damageOverride and Level m_damageClass.
	Strength   float64
	PropDamage float64
	Level      int
}

// PropHealth is what the blast takes off a breakable zone's health: the prop damage, or the strength when the prop damage
// is negative, its absolute value cut to an integer, so a prop damage of 0 takes nothing (the explosion form: the
// value at +0x34, +0x30 when it is below 0, (int)fabs, subtracted from the zone's 16-bit health; CODE).
func (e Explosion) PropHealth() float64 {
	damage := e.PropDamage
	if damage < 0 {
		damage = e.Strength
	}
	return math.Trunc(math.Abs(damage))
}

// Exploder is a world whose physics takes a PhysicsExplosion's blast: the breakable props in its radius. taken is false
// when the world has no physics for it.
type Exploder interface {
	Explode(e Explosion) (taken bool)
}

// PropShot is a physics shot's ray as it is handed to the physics world.
type PropShot struct {
	// Entity is the entity whose script runs the state; Owner the entity the ray passes through (m_targetEntity, 0: none).
	Entity, Owner uint32
	Origin, End   expr.Vec3
	// Strength is m_magnitude, Offset m_lift and Level m_damageClass.
	Strength, Offset float64
	Level            int
}

// PropDamage is what the shot takes off the first breakable zone on its ray: the size of its impulse, the strength times the
// ray's direction raised by the offset ((d + (0, offset, 0)) * strength, its length at
// ), cut to an integer (the direct form: (int) of the float it is given, subtracted from the zone's
// 16-bit health; CODE).
func (p PropShot) PropDamage() float64 {
	d := expr.Vec3{X: p.End.X - p.Origin.X, Y: p.End.Y - p.Origin.Y, Z: p.End.Z - p.Origin.Z}
	length := math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
	if length == 0 {
		return 0
	}
	x, y, z := d.X/length, d.Y/length+p.Offset, d.Z/length
	return math.Trunc(math.Abs(p.Strength) * math.Sqrt(x*x+y*y+z*z))
}

// PropShooter is a world whose physics takes a physics shot's ray: the breakable props on it. taken is false when the world
// has no physics for it.
type PropShooter interface {
	ShootProps(shot PropShot) (taken bool)
}

// PropStriker is a world whose props take what a target search's health change does to the bodies it lists (trackTargets.strike):
// each intact prop in the state's volume that due lets through takes damage, on the zones of level or below. taken is false when
// the world has no props for it.
type PropStriker interface {
	StrikeProps(s *runtime.State, damage float64, level int, due func(placeable int) bool) (taken bool)
}

const (
	explosionClass = "STUStatescriptStatePhysicsExplosion"
	shotClass      = stuname.STUStatescriptStatePhysicsImpulseRay
	// physicsRate is the field of both classes that repeats them while they are on: m_hertz (+0x128 of the blast, +0x120 of
	// the shot), a rate a second.
	physicsRate = stuname.M_hertz
)

func registerPhysics(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &physicsState{Base: runtime.Base{State: s}, blast: true} }, explosionClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &physicsState{Base: runtime.Base{State: s}} }, shotClass)
}

// physicsState is either class (blast true: the PhysicsExplosion, enter, update; else the shot, enter
// , update). CODE: the enter clears the state's clock (+448), asks for updates when the rate m_hertz is
// above 0 and acts once; each update adds its milliseconds to the clock and, when the clock reaches
// round(1000 / rate) ms (the rate read again each time), takes that off and acts again, with the whole strength (once an
// update). MEASURED (graph cache d31): 124 PhysicsExplosion nodes in 78 graphs (115 the server runs), their prop damage 0 in
// 93 (before s74: 91 of them are an absent m_value whose client path default is -1, the strength), 30 in 13, 200 in 7, 10000 in 5, 100, 80, 20, 1000; 63 with a rate (5 to 60); and 9 shots in 5 graphs (5 the server
// runs), one with a rate of 8.
type physicsState struct {
	runtime.Base
	blast bool
	clock int
	last  int
}

func (p *physicsState) OnEnter() {
	p.clock, p.last = 0, p.Now()
	if p.rate() > 0 {
		p.Ticks()
	}
	p.act()
}

func (p *physicsState) Tick() {
	p.clock += p.Now() - p.last
	p.last = p.Now()
	if rate := p.rate(); rate > 0 {
		if period := expr.RoundHalfAway(expr.F32(1000 / rate)); p.clock >= period {
			p.clock -= period
			p.act()
		}
	}
	p.Base.Tick()
}

func (p *physicsState) rate() float64 {
	if cfg := p.Field(physicsRate); cfg != nil {
		return expr.Float(p.Evaluate(cfg, false))
	}
	return 0
}

// number is a field of the state as a number, def when the node has none (the client's default of its reader).
func (p *physicsState) number(name string, def float64) float64 {
	if cfg := p.Field(name); cfg != nil {
		return expr.Float(p.Evaluate(cfg, false))
	}
	return def
}

func (p *physicsState) act() {
	if p.blast {
		p.explode()
	} else {
		p.shoot()
	}
}

func (p *physicsState) explode() {
	world, _ := p.Inst.Comp.World.(Exploder)
	direction, _ := p.EvalField("m_direction", false).(expr.Vec3)
	blast := Explosion{
		Entity: p.Inst.Comp.Entity, Position: placeOf(p.Inst, p.EvalField("m_position", false)),
		Direction: direction, Keep: p.number("m_initialVelocityScale", 1),
		Lift:   p.number("m_lift", 0),
		Radius: max(p.number("m_radius", 0), 0), Falloff: max(p.number("m_falloff", 0), 0),
		Strength: p.number(stuname.M_magnitude, 0), PropDamage: p.number(stuname.M_damageOverride, -1),
		Level: int(p.number(stuname.M_damageClass, 3)),
	}
	// a blast that breaks nothing still pushes the dynamic bodies by its strength: the physics props the match simulates take it
	// (match.PushAround). The quick melee's 0x43 n43 (strength 30) has prop damage -1 by the client's path default (s74), so it
	// takes 30 off a zone.
	if blast.Radius <= 0 || blast.PropHealth() <= 0 && blast.Strength == 0 {
		return
	}
	if world == nil || !world.Explode(blast) {
		p.Inst.Comp.Warn().Once(explosionClass, "node class %s has no physics in this world: its blast breaks no prop", explosionClass)
	}
}

func (p *physicsState) shoot() {
	world, _ := p.Inst.Comp.World.(PropShooter)
	shot := PropShot{
		Entity: p.Inst.Comp.Entity, Owner: expr.ToEntity(p.EvalField(stuname.M_targetEntity, false)),
		Origin: placeOf(p.Inst, p.EvalField("m_start", false)), End: placeOf(p.Inst, p.EvalField("m_end", false)),
		Strength: p.number(stuname.M_magnitude, 0), Offset: p.number(stuname.M_lift, 0), Level: int(p.number(stuname.M_damageClass, 0)),
	}
	if shot.PropDamage() <= 0 && shot.Strength == 0 { // a push too small to break a zone still pushes a body
		return
	}
	if world == nil || !world.ShootProps(shot) {
		p.Inst.Comp.Warn().Once(shotClass, "node class %s has no physics in this world: its shot breaks no prop", shotClass)
	}
}
