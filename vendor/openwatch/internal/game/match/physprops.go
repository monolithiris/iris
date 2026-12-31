// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// The rigid bodies: the objects whose definition has STURigidBodyMoverComponent (flag R; Lijiang's spawn-room basketballs 0x140D, the
// Range's 0x036C, the Lucioball). The client gives them the movement component 0x1C (component 33's dependency mask,
// clientcomp.Builds) and draws them from their movement records: with no record the C++ server's clients drew them at the origin
// the whole match. So a body moves on the clients only when the server moves it.
// Two kinds:
// - a placed one that no running object's graph addresses is a static (statics.go) with a physics prop's body here (physProps,
// startPhysProps): its records are sent while it moves (physPropMovement), at its placed scale and turn;
// - a placed one that a running object's graph finds by a target tag its definition carries (addressedBodies: the spawn room's
// table button 0x23B0 n1 and hoop 0xC24 search tag 0x2F2, which only the balls 0x140D carry, on Lijiang Tower, its Lunar New
// Year variant, Ilios, Nepal and both Blizzard Worlds), one such a graph makes (0x23B0 n3, objectHost.MakeObjectEntity) and
// the Lucioball are made entities with a rigid body (rigidBodies), so the graphs that find, destroy and make them reach them
// as they reach a made entity; their made entities' records carry them (shownMade).
//
// The push is the client's (CODE, combat.PropImpulse): the impact flush multiplies the hit body's linear and
// angular velocities by keep and applies (direction + (0, offset * body+112, 0)) * strength * body+104 at the
// hit point. +104 and +112 are the shape def's +36 and +44
//
//
// The def of a rigid-body part (from the STURigidBodyShape schema fields): def+0x18 = m_friction (+0x40), def+0x1C = m_bounce (+0x44), def+0x20 =
// m_rollingResistance (+0x48), def+0x24 (the impulse scale, shape +104) = m_impulseFactor (+0x38), def+0x28 = m_explosionFactor (+0x3C), def+0x30/0x34 =
// m_windCoefficient/m_dragCoefficient, and def+0x3C (the density, shape +80) is m_densityFactor (+0x30) times 1000.
// def+0x44 = m_characterPush (+0x5C). def+0x2C (the offset scale, shape +112) is left at the default 1.0 ('s
// (0.2, 1, 1, 1) at def+0x20). Every builder starts the def with 0.6 at +0x18 and 0 at +0x1C, the usual friction and restitution
// defaults: HYPOTHESIS that +0x18 is the friction and +0x1C the restitution (the solver's reads of shape +92/+96 not read), and
// +0x20 (default 0.2) a rolling resistance. The Lijiang ball's holder (model 0x2F83): m_densityFactor 0.1, m_impulseFactor 0.65,
// m_explosionFactor 0.65, m_friction 0.3, m_bounce 0.85, m_rollingResistance 0.05. HYPOTHESIS that the ball's body is built by (its
// definition has a STURigidBodyConfig; the static-part builders / write none of these). Each prop takes its own
// model's material; the ball's is the fallback for a model the library cannot read.
//
// The mass pass sums density times volume across the body's shapes.
// It stores mass at body +356 and its inverse at +360 (0 when the sum is not above 1e-35).
// The body stores the largest m_gravityScale of the model's parts separately at +0x16C.
// The impulse adds inverse mass times impulse to the linear velocity. It caps linear speed at 240 m/s
// and angular speed at sqrt(2220.66) rad/s.
//
// HYPOTHESIS (contact, sleep): how the solver applies friction, restitution and rolling resistance per contact, its damping (none
// is read: 0) and its sleep rule. The body does not turn (no angular state is sent: the record keeps the placed turn).

// basketballMaterial is the Lijiang ball's (model 0x2F83), for a prop whose model the library cannot read (a data pack's rigs
// carry none). m_impulseFactor is shape +104 = def+0x24 (CODE, above); that m_bounce is the restitution, m_friction the friction
// (a contact keeps 1 - 4 * friction * dt of the sliding speed) and m_rollingResistance a deceleration of that times g on the
// ground: HYPOTHESIS.
var basketballMaterial = props.Material{Density: 0.1, GravityScale: 1, Impulse: 0.65, Second: 0.65, Restitution: 0.85, Friction: 0.3, Rolling: 0.05}

const (
	// physBlastScale is the PhysicsExplosion impulse conversion.
	physBlastScale = 9.824378967285156
	// physPropMass is a static physics prop's mass: HYPOTHESIS, the approximation the statics' bodies keep (a made rigid body's is
	// its mass pass's, setMaterial)
	physPropMass       = 1.0
	physPropDamping    = 0.0   // HYPOTHESIS: no damping read
	physPropMaxSpeed   = 240.0 // the solver's cut of a body's linear speed
	physPropMaxSpin    = 47.12 // the solver's cut of a body's angular speed: sqrt(2220.66) rad/s
	physPropSleepSpeed = 0.08  // HYPOTHESIS: m/s below which a resting body counts as still
	physPropSleepTicks = 30    // HYPOTHESIS: still ticks before the body sleeps
)

// physProp is one rigid body.
type physProp struct {
	object mapobjs.Object // a static's placeable (physProps)
	// centre is the sphere's centre against the object's origin (the shape's centre at the object's scale); radius its radius.
	centre [3]float64
	radius float64
	// category is the body's model mask intersected with the cached map masks. Zero uses all cached faces.
	category    int
	sweepSphere bool
	// The material is the model's (props.ModelMaterial: the holder of its first part, per definition), else basketballMaterial:
	// impulse scales an impact's push (m_impulseFactor) and explosion a blast's (m_explosionFactor).
	impulse, explosion, restitution, friction, rolling float64
	// mass is the mass pass's (density times 1000 times the sphere's volume) and gravityScale the model's m_gravityScale.
	mass, gravityScale float64
	// spin is the angular velocity (rad/s about each axis) and turn the rotation the body has turned through since it was placed
	// (a quaternion x y z w; zero: none yet), which the record puts before the placed rotation.
	spin     [3]float64
	turn     [4]float64
	position [3]float64 // the object's origin now
	velocity [3]float64
	awake    bool
	moved    bool // a static's left the placed pose: its records are the body's from now on (physPropMovement)
	still    int  // ticks it has been slow on the ground
}

// rigidBody is a made entity's body; contacts are the Lucioball's player contacts (lucioballPlayerContacts).
type rigidBody struct {
	physProp
	contacts map[uint32]int
}

// startPhysProps makes the bodies of the statics that are physics props; they are not solids of the map (the mover does not meet
// them on the client: makePlacedBodies). Each is a sphere of its model at the object's scale, else 0.2 m, of mass physPropMass, with
// its model's material (else basketballMaterial). The server's own hitscan stops at it (propAlong), as the client's does by the
// shot-candidate word its create carries (objectWord).
func (m *Match) startPhysProps() {
	m.physProps = nil
	for _, o := range m.statics.list {
		if !m.isPhysProp(o) {
			continue
		}
		material := basketballMaterial
		b := &physProp{object: o, position: o.Position, radius: 0.2, mass: physPropMass, gravityScale: 1}
		if m.deps.Collision != nil {
			if mat, ok := m.deps.Collision.ObjectMaterial(o.Definition); ok {
				material = mat
			}
		}
		b.impulse, b.restitution, b.friction, b.rolling = material.Impulse, material.Restitution, material.Friction, material.Rolling
		scale := o.Scale[0]
		if scale == 0 {
			scale = 1
		}
		if m.deps.Collision != nil {
			for _, shape := range m.deps.Collision.ObjectShapes(o.Definition) {
				if shape.Kind == props.Sphere {
					b.radius = float64(shape.Radius) * scale
					b.centre = [3]float64{float64(shape.Centre[0]) * scale, float64(shape.Centre[1]) * scale, float64(shape.Centre[2]) * scale}
					break
				}
			}
		}
		if m.physProps == nil {
			m.physProps = map[uint32]*physProp{}
		}
		m.physProps[o.Entity()] = b
	}
}

// isPhysProp reports whether the object is a physics prop the match simulates. A rigid body the client's ground probe stands a hero
// on and parents him to (mapobjs.Table.Carries: Rialto's moored boats 0x210C, whose mirrored idle animation's model has a deck) is a
// solid of the map with its idle loop instead (addSolid), its record the placed one: as a 0.2 m ball it had no deck, and a hero who
// stepped onto it fell through on the server.
func (m *Match) isPhysProp(o mapobjs.Object) bool {
	return m.deps.Objects.Has(o.Definition, 'R') && !m.deps.Objects.Carries(o.Definition)
}

// physPropMovement is the record of a static physics prop that has moved: the body's place, the placed turn and scale.
func (m *Match) physPropMovement(o mapobjs.Object) (mv world.Movement, moved bool) {
	b := m.physProps[o.Entity()]
	if b == nil || !b.moved {
		return mv, false
	}
	mv = placedRecord(o)
	mv.Position = b.position
	if b.turn != ([4]float64{}) {
		mv.Yaw, mv.Tilt, mv.Roll = world.EulerUnits(quatMul64(b.turn, o.Rotation))
	}
	return mv, true
}

// addressedBodies are the placeables among the statics that the match makes made entities with a rigid body (makePlacedBodies):
// a rigid body (flag R) whose model has a sphere and whose definition carries a target tag that a TrackTargets filter of a running
// object's graph requires or accepts (the spawn room's balls 0x140D carry 0x2F2, which the table button 0x23B0 n1 and the hoop
// 0xC24 search). Every other rigid body stays a static with main's body (startPhysProps): measured over every map, 108 balls on
// Lijiang Tower and its Lunar New Year variant, Ilios, Nepal and both Blizzard Worlds, all at scale 1, and no other definition
// (0x036C's tag 0x2F7 is searched by no map object). None without graph data, made entities or collision: then they are all
// statics as on main.
func (m *Match) addressedBodies() map[int]bool {
	if m.deps.Graphs == nil || m.deps.Settings.NoMadeEntities || m.deps.Collision == nil || m.deps.Objects == nil {
		return nil
	}
	searched := map[uint64]bool{}
	seen := map[int]bool{}
	for _, o := range m.deps.Objects.Objects(m.maps.MapGUID, m.maps.ModeGUID) {
		if _, ran := m.byID[o.Entity()]; !ran {
			continue
		}
		for _, g := range o.Graphs {
			if seen[g.Index] {
				continue
			}
			seen[g.Index] = true
			graph := m.deps.Graphs.Graph(g.Index)
			if graph == nil {
				continue
			}
			for _, n := range graph.Nodes {
				if n.Class != "STUStatescriptStateTrackTargets" {
					continue
				}
				filter, _ := n.Fields["m_filter"].(data.Object)
				searchedTags(filter["m_requireTargetTags"], searched)
				searchedTags(filter["m_acceptTargetTags"], searched)
			}
		}
	}
	if len(searched) == 0 {
		return nil
	}
	var out map[int]bool
	for _, o := range m.statics.list {
		if !m.isPhysProp(o) || !slices.ContainsFunc(m.tagsOf(o.Definition), func(tag uint64) bool { return searched[tag] }) {
			continue
		}
		if !slices.ContainsFunc(m.deps.Collision.EntityShapes(o.Definition), func(s props.Shape) bool { return s.Kind == props.Sphere && s.Radius > 0 }) {
			continue // no sphere: no rigid body (startRigidBody), so it stays main's static body
		}
		if o.Scale != [3]float64{1, 1, 1} && o.Scale != ([3]float64{}) {
			continue // a made entity has no scale (nodes.Making): a scaled body stays main's static, drawn at its size
		}
		if out == nil {
			out = map[int]bool{}
		}
		out[o.Placeable] = true
	}
	return out
}

// searchedTags adds the target tags a filter's tag field names in its data (m_targetTag, at any depth) to out.
func searchedTags(v any, out map[uint64]bool) {
	switch x := v.(type) {
	case data.Object:
		for k, y := range x {
			if k == "m_targetTag" {
				if tag := data.GUID(y); tag != 0 {
					out[tag] = true
				}
			}
			searchedTags(y, out)
		}
	case data.List:
		for _, y := range x {
			searchedTags(y, out)
		}
	}
}

// makePlacedBodies makes the map's placed rigid bodies made entities at their places, each with its body; they are not solids
// of the map. The mover does not meet them on the client: its query and
// the pair filter meet a shape only when the shape's mask carries a team proxy bit (0x08 or 0x10; package props,
// checked on the 762 Range prop shapes), and the ball's sphere has mask 0x15C1 (bits 0x1 0x40 0x80 0x100 0x400 0x1000: shots and
// the other worlds, no team bit), so a solid at any place would only pull the server's mover where the client's passes. Shots and
// projectiles meet the ball through combat.PropStopper instead.
//
// A made entity has no scale (nodes.Making), so only scale-1 placeables are made: every addressed one is (addressedBodies), and
// one that is not stays a static. Its turn is the placed rotation whole: the made entity faces the placed forward and its body's
// turn starts as the rest (placed times the made facing's inverse), which its records put before the facing (shownMade).
func (m *Match) makePlacedBodies(placed []mapobjs.Object) {
	if len(placed) == 0 {
		return
	}
	set := m.madeSet()
	for _, o := range placed {
		q := o.Rotation
		if q == ([4]float64{}) {
			q = [4]float64{0, 0, 0, 1}
		}
		forward := expr.Vec3{X: 2 * (q[0]*q[2] + q[3]*q[1]), Y: 2 * (q[1]*q[2] - q[3]*q[0]), Z: 1 - 2*(q[0]*q[0]+q[1]*q[1])}
		// held: a placed ball stays until a graph destroys it (the button's 0x23B0 n9), as the static it was did; unheld, the made
		// set's life (LifeSeconds, 120 s) ended every ball and the buttons could not arm again
		id, ok := set.MakeEntity(nodes.Making{Definition: o.Definition, Position: ballPoint(o.Position), Facing: forward, HasFacing: true, Held: true})
		if !ok {
			continue
		}
		m.startRigidBody(id)
		if b, e := m.rigidBodies[id], m.made.Get(id); b != nil && e != nil {
			f := e.Rotation()
			b.turn = quatMul64(q, [4]float64{-float64(f[0]), -float64(f[1]), -float64(f[2]), float64(f[3])})
		}
	}
}

// startRigidBody gives a made entity whose definition has a rigid body (flag R; the Lucioball in its mode) its body: the first
// sphere of its model, its material (basketballMaterial or lucioballMaterial where the library has none). A placed body starts
// asleep (the ball's m_rigidBodyConfig: spawnSleeping); the Lucioball steps always.
func (m *Match) startRigidBody(id uint32) {
	if m.deps.Collision == nil || m.made == nil {
		return
	}
	e := m.made.Get(id)
	if e == nil {
		return
	}
	lucioball := isLucioball(e.Definition)
	material := basketballMaterial
	switch {
	case lucioball && m.maps.ModeGUID == guidname.ModeLucioball:
		material = lucioballMaterial
	case lucioball || m.deps.Objects == nil || !m.deps.Objects.Has(e.Definition, 'R'):
		return
	}
	if mat, ok := m.deps.Collision.ObjectMaterial(e.Definition); ok {
		material = mat
	}
	for _, shape := range m.deps.Collision.EntityShapes(e.Definition) {
		if shape.Kind != props.Sphere || shape.Radius <= 0 {
			continue
		}
		b := &rigidBody{physProp: physProp{
			position: ballVector(e.Position), radius: float64(shape.Radius), category: shape.Mask & collision.Kept, sweepSphere: true,
			centre: [3]float64{float64(shape.Centre[0]), float64(shape.Centre[1]), float64(shape.Centre[2])},
		}}
		b.setMaterial(material)
		if lucioball {
			b.contacts = map[uint32]int{}
		}
		if m.rigidBodies == nil {
			m.rigidBodies = map[uint32]*rigidBody{}
		}
		m.rigidBodies[id] = b
		return
	}
}

// madeObjectWord is the filter-word bits of a made rigid body that stands for a map object (a placed one, makePlacedBodies, or one
// a map object's graph made, objectHost.MakeObjectEntity): the shot-candidate bit when its shapes stop shots, as the static's create
// carried it (objectWord), so the clients' traces meet it as before. The Lucioball keeps main's word (entities.filterWord).
func (m *Match) madeObjectWord(id uint32, definition uint64) uint64 {
	if b := m.rigidBodies[id]; b != nil && b.contacts == nil && m.stopsShots(definition) {
		return shotCandidate
	}
	return 0
}

// appendRigidTargets are the rigid bodies as a map object's search finds them, by their tags (a spawn room's balls, tag 0x2F2).
func (m *Match) appendRigidTargets(targets []runtime.Pawn) []runtime.Pawn {
	for id, b := range m.rigidBodies {
		e := m.made.Get(id)
		if e == nil || e.Gone() {
			continue
		}
		c := b.sphere() // the search measures a pawn from its feet: the sphere's bottom
		targets = append(targets, runtime.Pawn{
			Entity: id, Team: -1, Position: expr.Vec3{X: c[0], Y: c[1] - b.radius, Z: c[2]}, Radius: b.radius, Height: 2 * b.radius,
			Flags: uint32(e.FilterWord()), Tags: m.withHeld(id, m.tagsOf(e.Definition)),
		})
	}
	return targets
}

func ballVector(v expr.Vec3) [3]float64 { return [3]float64{v.X, v.Y, v.Z} }

func ballPoint(v [3]float64) expr.Vec3 { return expr.Vec3{X: v[0], Y: v[1], Z: v[2]} }

// setMaterial takes the body's material and its mass from the material's density and the body's sphere.
func (b *physProp) setMaterial(material props.Material) {
	b.impulse, b.explosion = material.Impulse, material.Second
	b.restitution, b.friction, b.rolling = material.Restitution, material.Friction, material.Rolling
	b.gravityScale = material.GravityScale
	b.mass = material.Density * 1000 * (4 * math.Pi / 3) * b.radius * b.radius * b.radius
}

func (b *physProp) sphere() [3]float64 {
	return [3]float64{b.position[0] + b.centre[0], b.position[1] + b.centre[1], b.position[2] + b.centre[2]}
}

func (b *physProp) collisionMask() int {
	if b.category != 0 {
		return b.category
	}
	return collision.Kept
}

// pushAt applies an impulse at a point, after the body's velocities are multiplied by keep: adds the inverse mass times
// the impulse to the linear velocity and the inverse inertia times (point - centre) x impulse to the angular one (CODE).
// HYPOTHESIS: the inertia is a solid sphere's 0.4 m r^2. A body without mass does not move (the mass pass's inverse 0).
func (b *physProp) pushAt(keep float64, impulse [3]float64, point [3]float64) {
	if b.mass <= 1e-35 {
		return
	}
	for k := range b.velocity {
		b.velocity[k] = b.velocity[k]*keep + impulse[k]/b.mass
		b.spin[k] *= keep
	}
	c := b.sphere()
	r := [3]float64{point[0] - c[0], point[1] - c[1], point[2] - c[2]}
	if inertia := 0.4 * b.mass * b.radius * b.radius; inertia > 0 {
		torque := cross(r, impulse)
		for k := range b.spin {
			b.spin[k] += torque[k] / inertia
		}
	}
	if size := norm(b.spin); size > physPropMaxSpin {
		for k := range b.spin {
			b.spin[k] *= physPropMaxSpin / size
		}
	}
	if speed := math.Sqrt(b.velocity[0]*b.velocity[0] + b.velocity[1]*b.velocity[1] + b.velocity[2]*b.velocity[2]); speed > physPropMaxSpeed {
		for k := range b.velocity {
			b.velocity[k] *= physPropMaxSpeed / speed
		}
	}
	b.awake, b.still = true, 0
}

// push adds an impulse at the body's centre, after the body's velocities are multiplied by keep.
func (b *physProp) push(keep float64, impulse [3]float64) { b.pushAt(keep, impulse, b.sphere()) }

// firstPhysProp is the first body on the ray within reach and its distance (nil: none): a made rigid body (not a Lucioball, which
// no shot meets, as on main) and, with statics, a static physics prop.
func (m *Match) firstPhysProp(origin, direction [3]float64, reach float64, statics bool) (*physProp, float64) {
	var hit *physProp
	best := reach
	if statics {
		for _, b := range m.physProps {
			if d, ok := raySphere(origin, direction, b.sphere(), b.radius); ok && d <= best {
				hit, best = b, d
			}
		}
	}
	for _, b := range m.rigidBodies {
		if b.contacts != nil {
			continue
		}
		if d, ok := raySphere(origin, direction, b.sphere(), b.radius); ok && d <= best {
			hit, best = &b.physProp, d
		}
	}
	return hit, best
}

// propAlong is the distance to the first physics prop on the ray within reach: a hitscan stops there.
func (m *Match) propAlong(origin, direction [3]float64, reach float64) (float64, bool) {
	hit, d := m.firstPhysProp(origin, direction, reach, true)
	return d, hit != nil
}

// landAlong is where a projectile lands on a made rigid body on its step and the normal of its sphere there. A static physics prop
// does not stop one (main: the projectile flies through it, and its impact pushes the props on its way, rocketDamage).
func (m *Match) landAlong(origin, direction [3]float64, reach float64) (float64, [3]float64, bool) {
	hit, d := m.firstPhysProp(origin, direction, reach, false)
	if hit == nil {
		return 0, [3]float64{}, false
	}
	c := hit.sphere()
	n := [3]float64{origin[0] + direction[0]*d - c[0], origin[1] + direction[1]*d - c[1], origin[2] + direction[2]*d - c[2]}
	if size := norm(n); size > 1e-9 {
		n = [3]float64{n[0] / size, n[1] / size, n[2] / size}
	} else {
		n = [3]float64{-direction[0], -direction[1], -direction[2]}
	}
	return d, n, true
}

// PushAlong implements combat.PropPusher: the first physics prop on the ray within reach takes the impact's push.
func (m *Match) PushAlong(origin, direction combat.Vec, reach float64, impulse combat.PropImpulse) {
	hit, d := m.firstPhysProp(origin, direction, reach, true)
	if hit == nil {
		return
	}
	up := impulse.Offset * 1.0          // shape +112 is 1.0 (above)
	s := impulse.Strength * hit.impulse // shape +104
	point := [3]float64{origin[0] + direction[0]*d, origin[1] + direction[1]*d, origin[2] + direction[2]*d}
	hit.pushAt(impulse.Keep, [3]float64{direction[0] * s, (direction[1] + up) * s, direction[2] * s}, point)
}

// PushAround implements combat.PropPusher: a weapon's blast, which names no direction, pushes every static physics prop within
// reach away from its centre (pushStatics) and every made rigid body but the Lucioball by its mass and m_explosionFactor (blast).
// HYPOTHESIS: no sight test.
func (m *Match) PushAround(centre combat.Vec, reach float64, strength float64) {
	m.pushStatics(centre, reach, strength)
	for _, b := range m.rigidBodies {
		if b.contacts == nil {
			b.blast(centre, [3]float64{}, reach, 0, strength, 1)
		}
	}
}

// pushStatics pushes every static physics prop within reach of the blast away from its centre by the strength (main's push).
// HYPOTHESIS: no falloff with distance and no sight test.
func (m *Match) pushStatics(centre [3]float64, reach float64, strength float64) {
	for _, b := range m.physProps {
		c := b.sphere()
		d := [3]float64{c[0] - centre[0], c[1] - centre[1], c[2] - centre[2]}
		size := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
		if size > reach+b.radius {
			continue
		}
		dir := [3]float64{0, 1, 0}
		if size > 1e-6 {
			dir = [3]float64{d[0] / size, d[1] / size, d[2] / size}
		}
		b.push(1, [3]float64{dir[0] * strength, dir[1] * strength, dir[2] * strength})
	}
}

// blastRigidBodies is a PhysicsExplosion state's push on the rigid bodies (props.go blastProps); a Lucioball it pushes is told who
// pushed it (0xC43 n3).
func (m *Match) blastRigidBodies(e nodes.Explosion) {
	direction := blastDirection(e)
	var shooter *Player
	for id, b := range m.rigidBodies {
		if !b.blast(ballVector(e.Position), direction, e.Radius, e.Falloff, e.Strength, e.Keep) || b.contacts == nil {
			continue
		}
		if shooter == nil {
			if shooter = m.bodyPlayer(e.Entity); shooter == nil {
				continue
			}
		}
		if ball := m.made.Get(id); ball != nil && !ball.Gone() {
			m.lucioballTouch(ball, shooter.body, lucioballShot, 0xA)
		}
	}
}

// blastDirection is a PhysicsExplosion's push direction: m_direction made unit, raised by m_lift (zero: none, away from the centre).
func blastDirection(e nodes.Explosion) [3]float64 {
	direction := ballVector(e.Direction)
	if size := norm(direction); size > 0 {
		for axis := range direction {
			direction[axis] /= size
		}
	}
	direction[1] += e.Lift
	return direction
}

// blast is a physics blast's push on the body: a body within radius takes the whole strength, one in the falloff
// past it a share that drops to 0 at its end. The impulse is the strength times physBlastScale, the body's m_explosionFactor and
// the projected area of the smaller of the blast's reach and the body's sphere, along direction (zero: away from the centre;
// HYPOTHESIS, a weapon's blast names none), at the sphere's point nearest the centre; keep scales the body's velocities as the
// share does. It reports whether the body was pushed.
func (b *physProp) blast(origin, direction [3]float64, radius, falloff, strength, keep float64) bool {
	reach := radius + falloff
	centre := b.sphere()
	toOrigin := [3]float64{origin[0] - centre[0], origin[1] - centre[1], origin[2] - centre[2]}
	distance := norm(toOrigin)
	gap := max(0, distance-b.radius)
	if strength == 0 || gap > reach || b.mass <= 1e-35 {
		return false
	}
	share := 1.0
	if gap > radius {
		share = (reach - gap) / falloff
	}
	if direction == ([3]float64{}) {
		if distance < 1e-6 {
			direction = [3]float64{0, 1, 0}
		} else {
			direction = [3]float64{-toOrigin[0] / distance, -toOrigin[1] / distance, -toOrigin[2] / distance}
		}
	}
	area := math.Pi * sq(min(reach, b.radius))
	size := strength * physBlastScale * b.explosion * area * share
	point := origin
	if gap > 0 {
		for axis := range point {
			point[axis] = centre[axis] + toOrigin[axis]*b.radius/distance
		}
	}
	b.pushAt(1+(keep-1)*share, [3]float64{direction[0] * size, direction[1] * size, direction[2] * size}, point)
	return true
}

// raySphere is the distance along a unit ray to a sphere, false when it misses or lies behind.
func raySphere(origin, direction, centre [3]float64, radius float64) (float64, bool) {
	o := [3]float64{origin[0] - centre[0], origin[1] - centre[1], origin[2] - centre[2]}
	b := o[0]*direction[0] + o[1]*direction[1] + o[2]*direction[2]
	c := o[0]*o[0] + o[1]*o[1] + o[2]*o[2] - radius*radius
	disc := b*b - c
	if disc < 0 {
		return 0, false
	}
	t := -b - math.Sqrt(disc)
	if t < 0 {
		if c <= 0 {
			return 0, true // inside
		}
		return 0, false
	}
	return t, true
}

// stepPhysProps moves the awake static physics props one tick.
func (m *Match) stepPhysProps() {
	if len(m.physProps) == 0 {
		return
	}
	base := m.baseWorld()
	g := 9.81
	if m.deps.Movers != nil {
		g = m.deps.Movers.Gravity()
	}
	for _, b := range m.physProps {
		if b.awake {
			stepPhysProp(b, base, g, world.TickSeconds)
		}
	}
}

// stepRigidBodies moves the rigid bodies one tick: the awake ones, and the Lucioball always (its player contacts push it). A body
// whose entity a graph moved starts from there at rest; one whose entity is gone goes with it.
func (m *Match) stepRigidBodies() {
	if len(m.rigidBodies) == 0 {
		return
	}
	base := m.baseWorld()
	if base == nil {
		return
	}
	g := 9.81
	if m.deps.Movers != nil {
		g = m.deps.Movers.Gravity()
	}
	for id, b := range m.rigidBodies {
		e := m.made.Get(id)
		if e == nil || e.Gone() {
			delete(m.rigidBodies, id)
			continue
		}
		if at := ballVector(e.Position); at != b.position {
			b.position, b.velocity = at, [3]float64{}
		}
		if !b.awake && b.contacts == nil {
			continue
		}
		stepPhysProp(&b.physProp, base, g*b.gravityScale, world.TickSeconds)
		if b.contacts != nil {
			m.lucioballPlayerContacts(e, b)
		}
		e.Position = ballPoint(b.position)
	}
}

// RigidVelocity implements the made entities' rigid velocity (entities world): a rigid body's.
func (h madeHost) RigidVelocity(id uint32) (expr.Vec3, bool) {
	if b := h.m.rigidBodies[id]; b != nil {
		return ballPoint(b.velocity), true
	}
	return expr.Vec3{}, false
}

// stepPhysProp applies gravity and bounces the body off the map. A slow body sleeps after physPropSleepTicks.
func stepPhysProp(b *physProp, base *collision.World, g, dt float64) {
	category := b.collisionMask()
	b.velocity[1] -= g * dt
	damp := math.Max(0, 1-physPropDamping*dt)
	for k := range b.velocity {
		b.velocity[k] *= damp
	}
	grounded := false
	left := dt
	for round := 0; round < 4 && left > 0; round++ {
		v := b.velocity
		speed := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
		if speed < 1e-9 {
			break
		}
		dir := [3]float64{v[0] / speed, v[1] / speed, v[2] / speed}
		travel := speed * left
		move, n, ok := b.mapContact(base, dir, travel, category)
		if !ok {
			for k := range b.position {
				b.position[k] += dir[k] * travel
			}
			break
		}
		for k := range b.position {
			b.position[k] += dir[k] * move
		}
		left -= move / speed
		into := v[0]*n[0] + v[1]*n[1] + v[2]*n[2]
		if into >= 0 {
			break
		}
		if n[1] > 0.7 {
			grounded = true
		}
		// the normal part bounces back by the restitution, the sliding part keeps (1 - friction * dt)-ish: HYPOTHESIS
		tangent := [3]float64{v[0] - into*n[0], v[1] - into*n[1], v[2] - into*n[2]}
		keep := math.Max(0, 1-b.friction*dt*4)
		bounce := -into * b.restitution
		if -into < 1.0 { // a slow contact rests instead of bouncing for ever
			bounce = 0
		}
		for k := range b.velocity {
			b.velocity[k] = tangent[k]*keep + n[k]*bounce
		}
	}
	// a slanted move whose centre ray passes over the ground still sinks the sphere into it: put it back on the ground below
	if base != nil {
		if d, tri, ok := base.RayHit(b.sphere(), [3]float64{0, -1, 0}, b.radius, category, nil); ok && d < b.radius {
			b.position[1] += b.radius - d
			n := collision.TriangleNormal(tri, [3]float64{0, -1, 0})
			if into := b.velocity[0]*n[0] + b.velocity[1]*n[1] + b.velocity[2]*n[2]; into < 0 {
				for k := range b.velocity {
					b.velocity[k] -= into * n[k]
				}
			}
			grounded = grounded || n[1] > 0.7
		}
	}
	grounded = grounded || (base != nil && onGround(b, base))
	if grounded {
		// rolling resistance: the ground takes the rolling resistance * g off the speed along it each second
		v := b.velocity
		if along := math.Sqrt(v[0]*v[0] + v[2]*v[2]); along > 0 {
			cut := math.Min(along, b.rolling*g*dt)
			b.velocity[0] -= v[0] / along * cut
			b.velocity[2] -= v[2] / along * cut
		}
		v = b.velocity
		if math.Sqrt(v[0]*v[0]+v[1]*v[1]+v[2]*v[2]) < physPropSleepSpeed {
			b.still++
		} else {
			b.still = 0
		}
	}
	if grounded {
		// HYPOTHESIS: on the ground the ball rolls without slipping, its spin n x v / r about the ground's up
		v := b.velocity
		b.spin = [3]float64{v[2] / b.radius, 0, -v[0] / b.radius}
	}
	b.turn = turnBy(b.turn, b.spin, dt)
	if b.still >= physPropSleepTicks {
		b.awake, b.velocity, b.spin, b.still = false, [3]float64{}, [3]float64{}, 0
	}
	b.moved = true
}

func (b *physProp) mapContact(base *collision.World, dir [3]float64, travel float64, category int) (float64, [3]float64, bool) {
	if base == nil {
		return 0, [3]float64{}, false
	}
	c := b.sphere()
	if b.sweepSphere {
		if engine := base.CastEngine(); engine != nil {
			from := contacts.V3Of(c[0], c[1], c[2])
			to := contacts.V3Of(c[0]+dir[0]*travel, c[1]+dir[1]*travel, c[2]+dir[2]*travel)
			hit, ok := contacts.SceneSweep(engine, from, to, []contacts.V3{{}}, float32(b.radius), category)
			n := hit.Normal
			return travel * float64(hit.Fraction), [3]float64{float64(n[0]), float64(n[1]), float64(n[2])}, ok
		}
	}
	d, tri, ok := base.RayHit(c, dir, travel+b.radius, category, nil)
	if !ok {
		return 0, [3]float64{}, false
	}
	return math.Max(0, d-b.radius), collision.TriangleNormal(tri, dir), true
}

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func norm(a [3]float64) float64 { return math.Sqrt(a[0]*a[0] + a[1]*a[1] + a[2]*a[2]) }

// turnBy is the rotation q turned on by the angular velocity w for dt (the turn about w's axis put before q).
func turnBy(q [4]float64, w [3]float64, dt float64) [4]float64 {
	if q == ([4]float64{}) {
		q = [4]float64{0, 0, 0, 1}
	}
	angle := norm(w) * dt
	if angle == 0 {
		return q
	}
	s, c := math.Sin(angle/2), math.Cos(angle/2)
	a := [4]float64{w[0] / norm(w) * s, w[1] / norm(w) * s, w[2] / norm(w) * s, c}
	return quatMul64(a, q)
}

func quatMul64(a, b [4]float64) [4]float64 {
	return [4]float64{
		a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1],
		a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3],
		a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2],
	}
}

// onGround reports whether the sphere touches the map below it.
func onGround(b *physProp, base *collision.World) bool {
	d, _, ok := base.RayHit(b.sphere(), [3]float64{0, -1, 0}, b.radius+0.02, b.collisionMask(), nil)
	return ok && d <= b.radius+0.02
}
