// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// projectileEntities runs the graphs of a flown projectile's entity on the server (combat.ProjectileEntities), after
// commit 9563c797: the Pulse Bomb's 0C1B, which turns a PhysicsExplosion on when the engine tells it the bomb
// went off (message.detonated). The entity is a made one the clients are told nothing of (they make their own from the shot),
// at the place the projectile is, and it goes a frame after its end.
type projectileEntities struct{ m *Match }

var (
	_ combat.ProjectileEntities = projectileEntities{}
	_ combat.ProjectileLives    = projectileEntities{}
	_ combat.ProjectileMovers   = projectileEntities{}
)

// Make implements combat.ProjectileEntities.
func (p projectileEntities) Make(maker uint32, definition uint64, at combat.Vec, leased bool, assignedID uint32) (uint32, bool) {
	if p.m.deps.Settings.NoMadeEntities {
		return 0, false
	}
	if _, ok := p.m.deps.Graphs.Definition(definition); !ok {
		return 0, false
	}
	// InheritTeam: the projectile entity carries its owner's team bits. CODE: Projectile_component_init_shot takes the
	// owner's team, clears bits 23-27 of the projectile entity's filter word and sets 0x800000 << team
	// , then writes the word. With no team, the relation masks of its graphs' searches
	// read every body of a team as an enemy of the entity (an asker of no team, driver.IsHostile), so the area its graph hurts
	// took in its owner's teammates: Ashe's Dynamite 0x2533 (0x1502 n58, ally excluded by m_rejectRelativeBitmask = 1) burnt her allies (s70).
	id, ok := p.m.madeSet().MakeEntity(nodes.Making{
		AssignedID: assignedID, Maker: maker, Definition: definition, Position: expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, Unshown: true, InheritTeam: true,
	})
	if ok && leased {
		if e := p.m.madeSet().Get(id); e != nil {
			e.Leased = true
		}
	}
	return id, ok
}

// RunsGraphs implements combat.ProjectileEntities: the definition names at least one real graph. An entry of graph.NoGraph
// runs nothing: Torbjörn's thrown kit 004:2931 has one entry, of NoGraph, and counting it kept the kit standing as an entity
// with its own life after its stop (combat.keepStopped), so the drawn kit stayed by its turret on every client (tt14).
func (p projectileEntities) RunsGraphs(definition uint64) bool {
	e, ok := p.m.deps.Graphs.Definition(definition)
	return ok && slices.ContainsFunc(e.Graphs, func(g graph.BodyGraph) bool { return g.Graph != graph.NoGraph })
}

// Displaced implements combat.ProjectileDisplaced.
func (p projectileEntities) Displaced(id uint32) bool { return p.m.madeSet().TakeDisplaced(id) }

// Move implements combat.ProjectileEntities.
func (p projectileEntities) Move(id uint32, at combat.Vec) {
	p.m.madeSet().Move(id, expr.Vec3{X: at[0], Y: at[1], Z: at[2]})
}

// ComponentOf implements combat.ProjectileComponents: the made entity's statescript component, nil for none.
func (p projectileEntities) ComponentOf(id uint32) *runtime.Component {
	if e := p.m.madeSet().Get(id); e != nil {
		return e.Component()
	}
	return nil
}

// Lives implements combat.ProjectileLives: the made entity is still in the set (a DestroyEntity removes it).
func (p projectileEntities) Lives(id uint32) bool { return p.m.madeSet().Exists(id) }

// PlaceOf implements combat.ProjectilePlaces.
func (p projectileEntities) PlaceOf(id uint32) (combat.Vec, bool) {
	at, ok := p.m.madeSet().Place(id)
	return combat.Vec{at.X, at.Y, at.Z}, ok
}

// SpeedScale implements combat.ProjectileSpeeds: the entity's projectile speed state (nodes.ProjectileSpeed).
func (p projectileEntities) SpeedScale(id uint32) float64 {
	if e := p.m.madeSet().Get(id); e != nil {
		return nodes.ProjectileSpeed(e.Component())
	}
	return 1
}

// Moves implements combat.ProjectileMovers: the made entity is built with its movement component (entities.Entity.HasMover).
func (p projectileEntities) Moves(id uint32) bool {
	e := p.m.madeSet().Get(id)
	return e != nil && e.HasMover()
}

// Show implements combat.ProjectileEntities.
func (p projectileEntities) Show(id uint32) {
	p.m.madeSet().Reveal(id)
	p.m.madeSet().Landed(id) // a stop shows it (combat keepStopped), and CarryFor follows the throw's own show
}

// Landed implements combat.ProjectileCarries: the entity is at the stick, unless a graph already moved it (Symmetra's teleporter, as Stuck).
func (p projectileEntities) Landed(id uint32, at combat.Vec) {
	set := p.m.madeSet()
	e := set.Get(id)
	if e == nil {
		return
	}
	if !e.Placed() {
		set.Move(id, expr.Vec3{X: at[0], Y: at[1], Z: at[2]})
	} else {
		p.settlePlaced(e, at)
	}
	set.Landed(id)
}

// Ride implements combat.ProjectileRiders: the entity that stays where its flight ended on a map object rides it.
func (p projectileEntities) Ride(id, object uint32) {
	if parent := p.m.rideable(object); parent != 0 {
		p.m.madeSet().Adopt(id, parent)
	}
}

// CarryFor implements combat.ProjectileCarries.
func (p projectileEntities) CarryFor(id uint32, slots []int) { p.m.madeSet().CarryFor(id, slots) }

// settlePlaced is the stop of a flight whose entity a graph moved while it flew (Entity.Placed: Symmetra's teleporter takes the
// thrown turret before it lands): the entity stays where it was put, at the height over the ground below it that the stop gives
// (the stop point's over the ground below the stop), the rule MoveMade keeps for a turret at rest. Put in mid-flight it kept the
// flight's height over the exit and stood 0.14 m in the air. INFERRED as MoveMade.
func (p projectileEntities) settlePlaced(e *entities.Entity, at combat.Vec) {
	floor := p.m.collisionWorld()
	if floor == nil {
		return
	}
	down := [3]float64{0, -1, 0}
	here := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
	d0, _, hit0 := floor.RayHit([3]float64{at[0], at[1], at[2]}, down, settleDepth, collision.Shots, nil)
	d1, _, hit1 := floor.RayHit(here, down, settleDepth, collision.Shots, nil)
	if !hit0 || !hit1 {
		return
	}
	p.m.madeSet().Move(e.ID, expr.Vec3{X: e.Position.X, Y: expr.F32(e.Position.Y - d1 + d0), Z: e.Position.Z})
}

// Ended implements combat.ProjectileEntities: the explosion's message goes to its graphs, then it is taken away.
func (p projectileEntities) Ended(id uint32, at combat.Vec, exploded bool) {
	set := p.m.madeSet()
	e := set.Get(id)
	if e == nil {
		return
	}
	set.Landed(id)
	set.Move(id, expr.Vec3{X: at[0], Y: at[1], Z: at[2]})
	if exploded {
		set.Send(id, p.m.deps.Names.Detonated(), nil, e.Maker)
	}
	if !p.endsItself(e.Definition) {
		set.EndAfter(id, 0)
	}
}

// endsItself says the entity's graphs take the flight's end and have no stick to answer: its life from there is theirs, as a
// stopped entity's is (combat.keepStopped). Sigma's Accretion 1EB9 n0 (Wait 3, its explosion) and Baptiste's Immortality Field
// 1C26 n0 (Wait 0.25) explode with the flight, and taking them away a frame later cut those states.
func (p projectileEntities) endsItself(definition uint64) bool {
	e, ok := p.m.deps.Graphs.Definition(definition)
	if !ok {
		return false
	}
	flight, stick := false, false
	for _, b := range e.Graphs {
		if g := p.m.deps.Graphs.Graph(b.Graph); g != nil {
			flight = flight || g.TakesMessage(p.m.deps.Names.FlightEnded())
			stick = stick || g.TakesMessage(p.m.deps.Names.Detonated())
		}
	}
	return flight && !stick
}

// WaitsForStop implements combat.ProjectileWaits: no graph of the definition runs anything from its plain entry, so each only starts on a
// message, and one of them takes the stop.
func (p projectileEntities) WaitsForStop(definition uint64) bool {
	e, ok := p.m.deps.Graphs.Definition(definition)
	if !ok || !p.AnswersStop(definition) {
		return false
	}
	for _, b := range e.Graphs {
		g := p.m.deps.Graphs.Graph(b.Graph)
		if g == nil {
			continue
		}
		for _, entry := range g.Entries {
			if links, _ := data.Obj(entry.Fields["m_outPlug"])["links"].([]any); entry.Class == "STUStatescriptEntry" && len(links) > 0 {
				return false
			}
		}
	}
	return true
}

// AnswersStop implements combat.ProjectileStops.
func (p projectileEntities) AnswersStop(definition uint64) bool {
	e, ok := p.m.deps.Graphs.Definition(definition)
	if !ok {
		return false
	}
	for _, b := range e.Graphs {
		if g := p.m.deps.Graphs.Graph(b.Graph); g != nil && (g.TakesMessage(p.m.deps.Names.FlightEnded()) || g.TakesMessage(p.m.deps.Names.Detonated())) {
			return true
		}
	}
	return false
}

// FlightOver implements combat.ProjectileFlights: message.flight_ended, with what it stuck to (read by Sticky Bomb 22B8 n21).
func (p projectileEntities) FlightOver(id, parent uint32, direction combat.Vec) {
	set := p.m.madeSet()
	if e := set.Get(id); e != nil {
		set.Aim(id, direction) // Dragonstrike 0BA6 n10..n13 read its arrow's facing for the dragons' way
		set.Send(id, p.m.deps.Names.FlightEnded(), &runtime.Params{ByID: map[int]expr.Value{parentParam: expr.Entity{ID: parent}}}, e.Maker)
	}
}

// parentParam is the parameter of message.detonated that carries what the projectile stuck to (0x0A400000000003E3, read by
// Symmetra's turret graph 0x157F n35/n56 and Sombra's Translocator 0x0C1A n14: null -> n39 stays where it stopped, an entity -> tag test n15 / follow n19).
const parentParam = 0x3E3

// normalParam is the parameter of message.detonated with the surface's normal: Wrecking Ball's mine 0x151A n5 takes 0x0A40000000000411 into
// #1207, whose synced variable 0x0D800000000004B7 scriptedit names SurfaceNormal; n19's ray goes along it and n57 floats the mine 1 m off it.
const normalParam = 0x411

// Stuck implements combat.ProjectileEntities: the entity of a volley without an explosion is told of its stop with the parent.
// On a wall (no parent) it stands on the surface it stuck to: its up axis along the hit's normal (Entity.Rotation), the
// direction the client's own copy holds at +0x1A0. HYPOTHESIS (gap-projectile-
// confirmation): that a server-made projectile entity (Symmetra's Sentry Turret 0x2658, no client copy: sync 0) is turned by
// that direction is not read; the stock server's code is not in the client.
func (p projectileEntities) Stuck(id uint32, at combat.Vec, parent uint32, normal combat.Vec) {
	set := p.m.madeSet()
	e := set.Get(id)
	if e == nil {
		return
	}
	set.Landed(id)
	if !e.Placed() { // a graph already moved it (Symmetra's teleporter): the flight's stick is not where it is
		set.Move(id, expr.Vec3{X: at[0], Y: at[1], Z: at[2]})
		if _, object := p.m.objectFrame(parent); parent == 0 || object { // on a map object's face it stands on it as on a wall
			set.StandOn(id, normal)
		}
	} else {
		p.settlePlaced(e, at)
	}
	set.Send(id, p.m.deps.Names.Detonated(), &runtime.Params{ByID: map[int]expr.Value{
		parentParam: expr.Entity{ID: parent}, normalParam: expr.Vec3{X: normal[0], Y: normal[1], Z: normal[2]},
	}}, e.Maker)
}
