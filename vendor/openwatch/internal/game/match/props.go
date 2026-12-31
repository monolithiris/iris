// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"sync"

	"openwatch/internal/game/breakables"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// The props that break (package breakables). The map's collision leaves out the props the server breaks; the match stands each up as a
// solid of its own over the map (layer.go), takes the damage of shots and blasts off its zone, and when the zone's bit clears the
// solid is gone from every query. The clients are told the field in the fifth section of their frames (BreakableField).

var _ combat.PropBreaker = (*Match)(nil)

// startProps makes the solids of the map's breakable props.
func (m *Match) startProps() {
	m.props, m.propSlots = nil, map[int]bool{}
	if m.deps.Breakables == nil {
		return
	}
	table := m.deps.Breakables.Map(m.maps.MapGUID)
	m.props = breakables.NewState(table)
	if m.props == nil {
		return
	}
	made := 0
	for _, slot := range table.Simulated() {
		m.propSlots[slot.Placeable] = true
		if m.deps.Collision == nil {
			continue
		}
		o := mapobjs.Object{Placeable: slot.Placeable, Definition: slot.Definition, Position: slot.Position, Rotation: slot.Rotation, Scale: slot.Scale}
		if m.addProp(o, slot.Bit) {
			made++
		}
	}
	m.logf("breakable props: %d zones, %d with a shape", len(m.props.Zones), made)
}

// addProp makes the solid of a breakable prop whose model has a shape; false for one that has none.
func (m *Match) addProp(o mapobjs.Object, bit int) bool {
	before := len(m.solids)
	m.addSolid(o, nil)
	if len(m.solids) == before {
		return false
	}
	s := &m.solids[before]
	s.bit, s.prop = bit, true
	s.unscened = !slices.ContainsFunc(s.shapes, func(sh props.Shape) bool { return sh.Mask&collision.Scene != 0 })
	for _, o := range s.obstacles { // built by addSolid before the solid was a prop (obstaclesAt)
		o.Shape.Breakable, o.Shape.Prop, o.Shape.Unscened = true, s.route == nil && !s.carries, s.unscened
	}
	return true
}

// startMadeProp makes a breakable prop of an entity that a graph made, when the server breaks it (breakables.Table.MadeZones): the
// doors beside the mega health pack on Black Forest, which a spawner makes while the match runs. It gets a solid and a zone as a
// map's prop does, but no bit: the clients learn that it broke from its component 118.
func (m *Match) startMadeProp(e *spawnedEntity) {
	if m.deps.Breakables == nil {
		return
	}
	health, levels := m.deps.Breakables.MadeZones(e.definition)
	o := e.object()
	if len(health) == 0 || !m.addProp(o, -1) {
		return
	}
	if m.props == nil { // a map with no breakable field
		m.props = &breakables.State{Zones: map[int]*breakables.Zone{}}
	}
	m.props.Add(breakables.Slot{Placeable: o.Placeable, Bit: -1, Bits: len(health), Definition: e.definition}, health, levels)
}

// dropMadeProp takes a made prop out of the world when its graph removes the entity: its zone goes, its solid stays broken.
func (m *Match) dropMadeProp(e *spawnedEntity) {
	placeable := e.object().Placeable
	if m.props == nil || m.props.Zones[placeable] == nil {
		return
	}
	delete(m.props.Zones, placeable)
	for i := range m.solids {
		if m.solids[i].object.Entity() == e.id {
			m.solids[i].broken = true
		}
	}
}

// AtFullHealth implements mapobjs.BreakableHost: a breakable prop the server breaks, the map's or a made one, by its zone.
func (h objectHost) AtFullHealth(entity uint32) (full, known bool) {
	if entity&0x80000000 == 0 {
		return false, false
	}
	return h.m.props.AtFullHealth(int(entity &^ 0x80000000))
}

// logBreaks gives the reels the bytes of the breakable field that changed this tick.
func (m *Match) logBreaks() {
	field := m.BreakableField()
	for len(m.breaksLogged) < len(field) && len(m.breaksLogged) < 256 {
		m.breaksLogged = append(m.breaksLogged, 0xFF)
	}
	for i, value := range field {
		if i < 256 && m.breaksLogged[i] != value {
			m.breaksLogged[i] = value
			m.reels.Break(m.tick, uint8(i), value)
		}
	}
}

// BreakableField is the map's field of breakable bits, as the clients are told it.
func (m *Match) BreakableField() []byte {
	if m.props == nil {
		return nil
	}
	return m.props.Field.Bytes()
}

// damageProp takes damage of a level off a prop's zone and takes the prop out of the world when it breaks: the prop alone, or for a
// prop the client makes every client-made prop of its bit, which the field breaks on the clients (from main). A zone of a higher
// level than the hit's stays whole (breakables.State.Damage): so Retribution's arrival doors and windows (zones of level 10) break
// by their own kick's blast (0xF65 n30, m_damageClass 10) and by no weapon's hit (levels 3 and below in the data).
func (m *Match) damageProp(s *solid, amount float64, level int) {
	placeable := s.object.Placeable
	if amount <= 0 || !m.props.Damage(placeable, amount, level) {
		return
	}
	for i := range m.solids { // round 31: the prop's own object too (an arrival door's 0xF65 solid stood on as an invisible wall)
		if m.solids[i].runner != nil && m.solids[i].object.Placeable == placeable {
			m.solids[i].broken = true
		}
	}
	shared := m.props.Zones[placeable].Slot.Client // a prop the client makes: every prop of its bit breaks on the clients
	for i := range m.solids {
		o := &m.solids[i]
		if !o.prop || o.object.Placeable != placeable && (!shared || o.bit != s.bit || !m.props.Zones[o.object.Placeable].Slot.Client) {
			continue
		}
		o.broken = true
		ran := false
		if m.objects != nil {
			if r := m.objects.Runner(o.object.Entity()); r != nil {
				r.Dead = true // its graphs see it dead (a target block's 0xB5C)
				ran = true
			}
		}
		if !ran {
			m.standRemains(o, i)
		}
	}
	if !shared {
		m.tellBroken(s.object)
	}
	m.logf("a prop broke (placeable %d, bit %d)", placeable, s.bit)
}

// standRemains stands up what of a broken prop its model keeps: the parts the mover still meets once the zone breaks
// (collision.Library.ObjectRemains). The solid keeps its place in the list, stops being a prop, and stands on with those shapes
// alone. A prop that keeps nothing stays broken, out of every query. Only a prop that runs no graph: one that does moves its
// pieces by its graph's animation, which the server does not play (Storm Rising's arrival gates 0x2F73, kicked open by graph
// 0x1CB7, keep both parts STATIC by their data yet swing open on the clients), so it stays broken as before. INFERRED that the
// client's static parts of such a prop follow its animated bones.
func (m *Match) standRemains(s *solid, number int) {
	if m.deps.Collision == nil {
		return
	}
	shapes, local := m.deps.Collision.ObjectRemains(s.object.Definition)
	if len(shapes) == 0 {
		return
	}
	s.shapes, s.local = slices.Clone(shapes), local
	s.geoms, s.nodeGeoms, s.steps, s.moves = nil, nil, nil, nil
	s.prop, s.broken = false, false
	s.buildAt(s.at, s.rotation, number)
}

// tellBroken tells the clients that have a server-made prop that it broke: its component 118 with the zones broken, from which the
// client breaks the model into its pieces (world's component table, 118), and its filter word without the shot-candidate bit when
// it has one (objectWord). The clients that are sent it later get it in its create (objectCreate, spawnedCreate). From main.
func (m *Match) tellBroken(o mapobjs.Object) {
	components := m.brokenComponents(o)
	entity := o.Entity()
	listed := slices.IndexFunc(m.statics.list, func(s mapobjs.Object) bool { return s.Entity() == entity })
	for _, p := range m.players {
		if (listed < 0 || listed >= m.statics.sent[p.slot]) && !p.seen.has(entity) && !m.shown[p.slot][entity] {
			continue
		}
		update := world.NewEntityUpdate(entity)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) { return world.Update(origin, components) }
		p.Queue(update)
	}
}

// brokenComponents are the components that tell a client a server-made prop broke (tellBroken).
func (m *Match) brokenComponents(o mapobjs.Object) world.Components {
	broken, _ := m.brokenZones(o.Placeable)
	components := world.Components{{Index: 118, Values: []any{broken}}}
	if m.stopsShots(o.Definition) || o.Kind != 0 {
		components = append(components, world.Component{Index: 26, Values: []any{m.objectWord(o)}})
	}
	return components
}

// brokenZones is the zones mask of component 118 of a server-made prop that broke (every zone of its slot: a prop breaks by its
// first, breakables.NewState); made is false for any other placeable. From main.
func (m *Match) brokenZones(placeable int) (mask uint16, made bool) {
	if !m.props.Broken(placeable) {
		return 0, false
	}
	slot := m.props.Zones[placeable].Slot
	if slot.Client {
		return 0, false
	}
	return uint16(1<<min(max(slot.Bits, 1), 16) - 1), true
}

// BreakAlong implements combat.PropBreaker: the first intact prop along the ray takes damageAt(distance), unless the map's own
// collision is in the way before it, on a zone of any level. A weapon's hit uses breakAlong with its impact's level instead
func (m *Match) BreakAlong(origin, direction combat.Vec, reach float64, damageAt func(float64) float64) {
	m.breakAlong(origin, direction, reach, breakables.AnyLevel, damageAt)
}

// BreakAlongAt implements combat.PropBreaker: BreakAlong on the zones of the hit's level or below.
func (m *Match) BreakAlongAt(origin, direction combat.Vec, reach float64, level int, damageAt func(float64) float64) {
	m.breakAlong(origin, direction, reach, level, damageAt)
}

// breakAlong is BreakAlong with the hit's damage level.
func (m *Match) breakAlong(origin, direction combat.Vec, reach float64, level int, damageAt func(float64) float64) {
	if m.props == nil || reach <= 0 {
		return
	}
	if base := m.baseWorld(); base != nil {
		if d, _, ok := base.RayHit(origin, direction, reach, collision.Shots, nil); ok {
			reach = d
		}
	}
	var hit *solid
	best := reach
	for i := range m.solids {
		s := &m.solids[i]
		if !s.prop || s.broken || !s.mayHit(origin, direction, best) {
			continue
		}
		if d, _, ok := s.body.Ray(origin, direction, best, collision.Shots); ok && d <= best {
			hit, best = s, d
		}
	}
	if hit != nil {
		m.damageProp(hit, damageAt(best), level)
	}
}

// BreakAround implements combat.PropBreaker: every intact prop within reach of the blast takes damageAt(its distance), whatever
// stands between them (breakAroundOf); a weapon's blast takes a zone of any level (as BreakAlong).
func (m *Match) BreakAround(centre combat.Vec, reach float64, damageAt func(float64) float64) {
	m.breakAround(centre, reach, breakables.AnyLevel, damageAt)
}

// BreakAroundAt implements combat.PropBreaker: BreakAround on the zones of the blast's level or below.
func (m *Match) BreakAroundAt(centre combat.Vec, reach float64, level int, damageAt func(float64) float64) {
	m.breakAround(centre, reach, level, damageAt)
}

// breakAround is BreakAround with the blast's damage level.
func (m *Match) breakAround(centre combat.Vec, reach float64, level int, damageAt func(float64) float64) {
	m.breakAroundOf(centre, reach, level, damageAt, nil)
}

// propRunsGraph reports whether the prop's object runs a graph of its own that can see its death, as a target block's 0xB5C waits
// for it: a graph holding an entity filter on its owner (STUConfigVarGetEntityPassesFilter of STUConfigVarGetOwner), the one way an
// object's graphs see it dead (mapobjs world.selfFilter, Runner.Dead). An arrival door's 0xF65 holds none, so main's rule of a
// blast's damage at any level does not reach it. DATA: 0xB5C holds one such filter, 0xF65 none.
func (m *Match) propRunsGraph(s *solid) bool {
	if m.objects == nil {
		return false
	}
	r := m.objects.Runner(s.object.Entity())
	if r == nil || r.Comp == nil {
		return false
	}
	for _, in := range r.Comp.Instances() {
		if watchesOwnerDeath(in.Graph) {
			return true
		}
	}
	return false
}

// ownerFilters caches watchesOwnerDeath by graph: the graphs do not change in a run.
var ownerFilters sync.Map // *graph.Graph -> bool

// watchesOwnerDeath reports whether a node of the graph holds an entity filter on its owner.
func watchesOwnerDeath(g *graph.Graph) bool {
	if g == nil {
		return false
	}
	if v, ok := ownerFilters.Load(g); ok {
		return v.(bool)
	}
	found := false
	for _, n := range g.Nodes {
		if found = holdsOwnerFilter(n.Fields); found {
			break
		}
	}
	ownerFilters.Store(g, found)
	return found
}

// holdsOwnerFilter reports whether a decoded value holds a STUConfigVarGetEntityPassesFilter whose m_entity is the owner.
func holdsOwnerFilter(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		if t["$"] == "STUConfigVarGetEntityPassesFilter" && data.Obj(t["m_entity"])["$"] == "STUConfigVarGetOwner" {
			return true
		}
		for _, e := range t {
			if holdsOwnerFilter(e) {
				return true
			}
		}
	case []any:
		for _, e := range t {
			if holdsOwnerFilter(e) {
				return true
			}
		}
	}
	return false
}

// breakAroundOf is breakAround on the props only lets through (nil: every prop). It casts no ray: the client's physics
// explosion hands each prop an overlap
// of its box finds to the explosion form, which tests the zone's health, its level
// and the distance, and nothing between.
func (m *Match) breakAroundOf(centre combat.Vec, reach float64, level int, damageAt func(float64) float64, only func(*solid) bool) {
	if m.props == nil || reach <= 0 {
		return
	}
	for i := range m.solids {
		s := &m.solids[i]
		if !s.prop || s.broken {
			continue
		}
		gap, in := s.blastGap(i, centre, reach)
		if !in || only != nil && !only(s) {
			continue
		}
		m.damageProp(s, damageAt(gap), level)
	}
}

// blastGap is the distance from a blast's centre to the closest point of the prop's shapes where the movers meet them, and
// whether it is within reach: the explosion form measures it to the closest point of each zone's body, not
// to the box round the prop, whose corner can stand far from every shape (Dorado's planter: 1.23 m from the box, over 2 m from
// the shapes). HYPOTHESIS: a zone's body is the prop's collision shapes; refuted by a blast the client's prop takes beyond them.
func (s *solid) blastGap(number int, centre [3]float64, reach float64) (float64, bool) {
	near := [3]float64{}
	for k := range near {
		near[k] = min(max(centre[k], s.low[k]), s.high[k])
	}
	gap := math.Sqrt(sq(near[0]-centre[0]) + sq(near[1]-centre[1]) + sq(near[2]-centre[2]))
	if gap > reach || len(s.shapes) == 0 {
		return gap, gap <= reach // shortcut: a solid with no shapes (a test's own panel) keeps its box; give it shapes to drop this
	}
	obstacles := s.obstacles
	if !s.carries && s.route == nil {
		obstacles = s.moveObstacles(number)
	}
	c := contacts.V3{float32(centre[0]), float32(centre[1]), float32(centre[2])}
	best, in := math.Inf(1), false
	for _, o := range obstacles {
		if o.Shape == nil {
			continue
		}
		if d, ok := contacts.Gap(o.Shape, c, float32(reach)); ok && float64(d) < best {
			best, in = float64(d), true
		}
	}
	return best, in
}

// strikeProps is a target search's health change on the props (nodes.PropStriker, the rule's reasons in nodes.trackTargets.strike):
// each intact prop in the state's volume that due lets through takes the damage, unless the map is between it and the state's
// sight or the entity's eyes.
func (m *Match) strikeProps(state *runtime.State, damage float64, level int, due func(placeable int) bool) {
	if m.props == nil {
		return
	}
	w := searchWorld{m}
	reach, ok := query.ReachOf(w, state)
	if !ok {
		return
	}
	var from [][3]float64
	if at, sees := reach.Sees(); sees {
		from = append(from, at)
	}
	if f, known := w.Facts(state.Inst.Comp.Entity); known {
		from = append(from, [3]float64{f.Position[0], f.Position[1] + f.Eye, f.Position[2]})
	}
	for i := range m.solids {
		s := &m.solids[i]
		if !s.prop || s.broken {
			continue
		}
		point, in := reach.Holds(s.low, s.high)
		if in && m.seenFrom(from, point) && due(s.object.Placeable) {
			m.damageProp(s, damage, level)
		}
	}
}

// seenFrom reports whether the map's own collision leaves every line to the point clear, as breakAround asks it of a blast.
func (m *Match) seenFrom(from [][3]float64, point [3]float64) bool {
	base := m.baseWorld()
	if base == nil {
		return true
	}
	for _, at := range from {
		d := [3]float64{point[0] - at[0], point[1] - at[1], point[2] - at[2]}
		size := math.Sqrt(sq(d[0]) + sq(d[1]) + sq(d[2]))
		if size <= 0.05 {
			continue
		}
		dir := [3]float64{d[0] / size, d[1] / size, d[2] / size}
		if hit, _, ok := base.RayHit(at, dir, size, collision.Shots, nil); ok && hit < size-0.05 {
			return false
		}
	}
	return true
}

func sq(x float64) float64 { return x * x }

// blastProps is a PhysicsExplosion state's blast (nodes.Exploder): the props within its radius whose zone's damage level is at
// most the blast's take its prop damage, seen or not (breakAround).
func (m *Match) blastProps(e nodes.Explosion) {
	if e.Strength != 0 {
		m.pushStatics(ballVector(e.Position), e.Radius, e.Strength) // the static physics props' push (physprops.go)
		m.blastRigidBodies(e)
	}
	damage := e.PropHealth()
	m.breakAround(combat.Vec{e.Position.X, e.Position.Y, e.Position.Z}, e.Radius, e.Level, func(float64) float64 { return damage })
}

// shootProps is a physics shot's ray (nodes.PropShooter): the first intact prop on it takes the shot's damage when its zone's
// damage level is at most the shot's, unless the map is in the way first (breakAlong).
// Its owner m_targetEntity is a body, which the props' ray does not meet anyway.
func (m *Match) shootProps(s nodes.PropShot) {
	d := [3]float64{s.End.X - s.Origin.X, s.End.Y - s.Origin.Y, s.End.Z - s.Origin.Z}
	length := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if length <= 0 {
		return
	}
	if s.Strength != 0 {
		// the physics props on the ray take the shot's push (d + (0, offset, 0)) * strength at the hit, as the client's hands
		// the dynamic body it meets to, with nothing kept off its velocity (physprops.go)
		m.PushAlong(combat.Vec{s.Origin.X, s.Origin.Y, s.Origin.Z}, combat.Vec{d[0] / length, d[1] / length, d[2] / length}, length,
			combat.PropImpulse{Strength: s.Strength, Offset: s.Offset, Keep: 1, Level: s.Level})
	}
	damage := s.PropDamage()
	m.breakAlong(combat.Vec{s.Origin.X, s.Origin.Y, s.Origin.Z}, combat.Vec{d[0] / length, d[1] / length, d[2] / length}, length,
		s.Level, func(float64) float64 { return damage })
}
