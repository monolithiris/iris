// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/world"
)

// The static objects: the server-owned placeables of the map that run no graph of the server's but have a model (the trucks, the
// robot, the props the server owns, the platforms, the payload carts, the hero pads). The client has them only when the server sends
// their create; it builds the entity from the placeable's data and runs the graphs of its definition itself. They are created as soon
// as the client's connection is up, before it reports the map loaded (sendStaticsEarly; showStatics sends what is left in small
// batches a second after the player's world runs), each with the layer rule of every object (the table's Statics). A piece that the client draws from the heroes' movement
// component (flag V in graph.Store.Flags), or that is a physics body (flag R), needs a movement record: without one the
// client puts it at the
// origin (docs/MAP-OBJECTS.md, "The entities the server creates"): it gets one at its place, in every datagram for its first second
// and then once a second (standingTurn).

const (
	staticsDelay = 62 // ticks (1 s) after the world runs before the first batch
	staticsBatch = 8  // creates a datagram
)

// staticCrew is the static objects and how far each client has them.
type staticCrew struct {
	list []mapobjs.Object
	// sent is per player slot the number of creates queued; ready the number a datagram has passed since (their records start);
	// from the tick the player's world was first seen running.
	sent, ready, from map[int]int
	// bodies are the map's placed rigid bodies a running object's graph addresses (addressedBodies), taken out of list: the match
	// makes them made entities once its combat exists (makePlacedBodies; the made set's hooks are the combat's)
	bodies []mapobjs.Object
}

// liveObjects reports whether the map's objects other than the health packs run: the mode script runs in this match.
func (m *Match) liveObjects() bool { return m.liveMode }

// startStatics lists the static objects of the match: the table's, and the objects of the table that this match does not run but
// that have a model (the payload carts, the lifts, the scripted props), which the client still needs created.
func (m *Match) startStatics() {
	m.statics = staticCrew{sent: map[int]int{}, ready: map[int]int{}, from: map[int]int{}}
	if !m.liveObjects() {
		return
	}
	table := m.deps.Objects
	for _, o := range table.Objects(m.maps.MapGUID, m.maps.ModeGUID) {
		if _, ran := m.byID[o.Entity()]; !ran && table.Has(o.Definition, 'M') && !packs.IsPad(o) {
			m.statics.list = append(m.statics.list, o)
		}
	}
	m.statics.list = append(m.statics.list, table.Statics(m.maps.MapGUID, m.maps.ModeGUID)...)
	// a rigid body a running object's graph finds by its tag is a made entity with its body (addressedBodies), not a static
	addressed := m.addressedBodies()
	m.statics.bodies = nil
	m.statics.list = slices.DeleteFunc(m.statics.list, func(o mapobjs.Object) bool {
		if addressed[o.Placeable] {
			m.statics.bodies = append(m.statics.bodies, o)
			return true
		}
		return false
	})
	for _, o := range m.statics.list {
		if !m.propSlots[o.Placeable] && !m.isPhysProp(o) { // a prop that breaks is a solid of its own (props.go); a physics prop a body (physprops.go)
			m.addSolid(o, nil)
		}
	}
	m.startPhysProps()
	m.statics.list = append(m.statics.list, m.markersToCreate()...)
	if len(m.statics.list) > 0 {
		m.logf("static map objects: %d to create (%d with a movement record)", len(m.statics.list), m.countMoving())
	}
}

// markersToCreate are the map's markers (mapobjs.Table.Markers) the clients do not have otherwise: not the placeables the entry
// creates, the running objects or the statics already listed. A client's graphs find a marker by its tag, which it has only once
// the entity is made: the tutorial shows its highlighted areas at the markers tagged 0x2A6 and 0x2DF (CosmeticEntity 0x1365 at
// FindEntityByTags, 0xB56 n61, 0xB58 n1579), which no client showed while the server made none of them. From main
// (statics.go markersToCreate).
func (m *Match) markersToCreate() []mapobjs.Object {
	listed := map[int]bool{}
	for _, o := range slices.Concat(m.statics.list, m.statics.bodies) { // a made rigid body (makePlacedBodies) is never a marker too
		listed[o.Placeable] = true
	}
	var out []mapobjs.Object
	for _, o := range m.deps.Objects.Markers(m.maps.MapGUID, m.maps.ModeGUID) {
		_, runs := m.byID[o.Entity()]
		if !runs && !listed[o.Placeable] && !slices.Contains(m.maps.Placeables, o.Placeable) {
			out = append(out, o)
		}
	}
	return out
}

func (m *Match) countMoving() int {
	n := 0
	for _, o := range m.statics.list {
		if m.movesByRecord(o) {
			n++
		}
	}
	return n
}

// movesByRecord reports whether the client draws the object from a movement record: its definition has the heroes' movement
// component or is a physics prop.
func (m *Match) movesByRecord(o mapobjs.Object) bool {
	return m.hasMovement(o) || m.deps.Objects.Has(o.Definition, 'R')
}

// showStatics queues the next batch of creates for a viewer whose world runs.
func (m *Match) showStatics(viewer *Player) {
	s := &m.statics
	if len(s.list) == 0 || !viewer.spawned || viewer.out == nil {
		return
	}
	slot := viewer.slot
	if _, started := s.from[slot]; !started {
		s.from[slot] = m.tick
		return
	}
	if !m.sends() {
		return // a batch is one datagram's
	}
	s.ready[slot] = s.sent[slot] // what went out before this datagram has passed one
	if m.tick-s.from[slot] < staticsDelay || s.sent[slot] >= len(s.list) {
		return
	}
	var updates []*world.EntityUpdate
	for ; len(updates) < staticsBatch && s.sent[slot] < len(s.list); s.sent[slot]++ {
		o := s.list[s.sent[slot]]
		index := uint32(o.Placeable)
		u := world.NewEntityUpdate(o.Entity())
		u.Op = world.OpCreate
		u.Build = func(origin int) (*world.Record, error) { return m.objectCreate(origin, index, o) }
		updates = append(updates, u)
	}
	viewer.out.QueueEntities(updates)
}

// placedMovement is the movement record of an object that stands where the map put it.
func placedMovement(o mapobjs.Object) *world.Movement {
	m := new(world.Movement)
	*m = placedRecord(o)
	return m
}

// placedRecord is placedMovement by value, for the callers that copy it (no record on the heap).
func placedRecord(o mapobjs.Object) world.Movement {
	yaw, tilt, roll := world.EulerUnits(o.Rotation)
	m := world.Movement{Position: o.Position, Yaw: yaw, Tilt: tilt, Roll: roll}
	if s := o.Scale[0]; s != 0 && s == o.Scale[1] && s == o.Scale[2] {
		m.Scale = s // the client draws the piece at its state's scale, not the map's (world.Movement.Scale, from main)
	}
	return m
}

// staticMovements are the records of the static objects the viewer's client has, that it draws from them: each where the map put
// it, when it is due (standingTurn: in every frame of the first second the client has it, then in its turn once a second). A
// static object never moves, so its record always yields its place in a frame that is full (world.EntityUpdate.Yields). They are
// appended to updates.
func (m *Match) staticMovements(viewer *Player, turn standingTurn, updates []*world.EntityUpdate) []*world.EntityUpdate {
	s := &m.statics
	for i := 0; i < s.ready[viewer.slot] && i < len(s.list); i++ {
		o := s.list[i]
		if !m.movesByRecord(o) {
			continue
		}
		if moved, ok := m.physPropMovement(o); ok {
			// a physics prop that has moved: its body's place, in every frame while it moves (turn.moved), else in its turn
			if !turn.moved(o.Entity(), moved) && !turn.due(o.Entity()) {
				continue
			}
			turn.sending(o.Entity(), moved)
			sent := moved // on the heap only when it goes: most of them lie still
			updates = append(updates, viewer.remote.update(o.Entity(), &sent))
			continue
		}
		if !turn.due(o.Entity()) {
			continue
		}
		u := viewer.remote.update(o.Entity(), placedMovement(o))
		u.Yields = true
		updates = append(updates, u)
	}
	return updates
}

// sendStaticsEarly sends the static objects' creates as soon as a client's connection is up, before it reports the map loaded: the
// objects stand in the world when the player appears, not a second later. The creates of showStatics (the batches a second after the world runs) stand for a client that
// reported its map loaded before they went. The client takes them either way, and either way into the scene of the network's
// entities only (docs/MAP-OBJECTS.md, "The entities the server creates").
func (m *Match) sendStaticsEarly(p *Player) {
	if p.earlyStatics || p.out == nil || p.loadedAt.IsSet() {
		return
	}
	s := &m.statics
	if len(s.list) == 0 {
		return
	}
	var updates []*world.EntityUpdate
	for _, o := range s.list {
		index := uint32(o.Placeable)
		u := world.NewEntityUpdate(o.Entity())
		u.Op = world.OpCreate
		u.Build = func(origin int) (*world.Record, error) { return m.objectCreate(origin, index, o) }
		updates = append(updates, u)
	}
	p.out.QueueEntities(updates)
	p.earlyStatics = true
	s.sent[p.slot], s.from[p.slot] = len(s.list), m.tick
	m.logf("%s: %d static objects sent before the map is loaded", p.name, len(updates))
}

// shotCandidate is the filter word (component 26) of an object that stops shots. The client copies its low 48 bits into the entity's
// class word (component 1's +0x270, by FilterBits_SyncFromComponent26), and a weapon trace's entity stage (Trace_Cast, TargetTrees_SweepClass
// with the class key 0x10000) only meets the entities whose word holds bit 16: the objects the server makes had none, so the client's own
// shots, which it casts against the world it keeps, passed through cars, doors and the cart with no impact. With the bit the shot meets
// them and the hit counts as a world hit (Projectile_HitTargetable is false for them: no hit boxes, no health). Measured live 2026-10-10.
const shotCandidate uint64 = 0x10000

// noDoorWords (OW_BISECT_NO_DOOR_WORDS=1) sends every door without the shot-candidate bit and no word updates. A live-bisect aid
// only: unset, nothing changes.
var noDoorWords = os.Getenv("OW_BISECT_NO_DOOR_WORDS") == "1"

// stopsShots reports whether an object's shapes stop a shot (the shot category on any of them): the objects whose client entity gets the
// shot-candidate word. A spawn wall's shapes carry none on purpose, so it stays out.
func (m *Match) stopsShots(definition uint64) bool {
	if m.deps.Collision == nil {
		return false
	}
	if yes, done := m.shotStoppers[definition]; done {
		return yes
	}
	if m.shotStoppers == nil {
		m.shotStoppers = map[uint64]bool{}
	}
	yes := false
	for _, shape := range m.deps.Collision.ObjectShapes(definition) {
		if shape.Mask&collision.Shots != 0 {
			yes = true
			break
		}
	}
	m.shotStoppers[definition] = yes
	return yes
}

// objectCreate is the create of a map object the server owns: its placeable, and the filter component with objectWord for
// an object with kind bits (mapobjs.Object.Kind) or one that stops shots. A door has the bit for shots only while its
// panels fill
// the doorway (stepDoorWords): the client's trace tests a door where it shut, not where its animation put the panels, so a door that had
// slid away would go on stopping shots in its doorway.
// A server-made prop that broke is created broken (brokenZones; from main).
func (m *Match) objectCreate(origin int, index uint32, o mapobjs.Object) (*world.Record, error) {
	var components world.Components
	if m.objects != nil {
		if object := m.objects.Runner(o.Entity()); object != nil {
			if health, known := object.HealthComponent(); known {
				components = append(components, health)
			}
		}
	}
	if m.stopsShots(o.Definition) || o.Kind != 0 {
		components = append(components, world.Component{Index: 26, Values: []any{m.objectWord(o)}})
	}
	if broken, made := m.brokenZones(o.Placeable); made {
		components = append(components, world.Component{Index: 118, Values: []any{broken}})
	}
	if m.hasMovement(o) {
		// a placeable with the movement component gets its movement state in the create (world.CreatePlaceableMoving): without it
		// the client's component starts from the base state at scale 1.0 and builds the physics body there, which a later record's
		// scale does not rebuild. MEASURED, s168 run 20261109-133547 (Hanamura door 856, def 0x292C, map scale 0.72, created with no
		// block): the stock client stood on the door's mesh top at scale 1.0 (5.14746) in all 416 grounded rows.
		return world.CreatePlaceableMoving(origin, index, components, m.objectMovement(o), world.CreateFrameBack(m.tick))
	}
	if components == nil {
		return world.CreatePlaceable(origin, index)
	}
	return world.CreatePlaceableWith(origin, index, components)
}

// objectMovement is the movement state of a map object now, as the record a viewer that has it would be sent this tick: a running
// object's (objectState: its pose and the layer its StateAnim plays), a physics prop's that moved, else where the map put it. The
// create's block is the client's first state of the entity (its ring and the physics body it builds at the create), so a state that
// left the layer out posed a swinging or open door leaf, and a cart's wheels, at the zero pose until the next record; a moved prop
// stood where the map put it.
func (m *Match) objectMovement(o mapobjs.Object) *world.Movement {
	for _, b := range m.bodies {
		if b.Entity() == o.Entity() {
			record := m.objectState(b, o)
			return &record
		}
	}
	if moved, ok := m.physPropMovement(o); ok {
		return &moved
	}
	return placedMovement(o)
}

// objectWord is the filter word (component 26) the clients have for the object now: its kind bits, and the bit that makes
// it a candidate for shots while carriesWord says so.
func (m *Match) objectWord(o mapobjs.Object) uint64 {
	word := o.Kind
	if _, door := m.doorSolids[o.Entity()]; door && noDoorWords {
		return word // OW_BISECT_NO_DOOR_WORDS: a door never carries the shot-candidate bit
	}
	if _, broken := m.brokenZones(o.Placeable); broken {
		return word // a server-made prop that broke stops no shot (from main)
	}
	if m.stopsShots(o.Definition) && m.carriesWord(o.Entity()) {
		word |= shotCandidate
	}
	return word
}

// carriesWord reports whether the object's entity has the shot-candidate word now: every object that stops shots does, a door only
// while it is in the way.
func (m *Match) carriesWord(entity uint32) bool {
	if i, ok := m.doorSolids[entity]; ok {
		return m.solids[i].wordOn
	}
	return true
}

// stepDoorWords tells the clients when a door's shot-candidate word changes: it goes when the panels leave the place where
// the door is shut (solid.shut, by the pose of the hulls) and comes back with them. HYPOTHESIS: for its own shots a client
// knows a door in the shut place alone, until the hulls leave it, and passes over the later poses; settled by a recorded
// shot at a half-open door that the client stops or lets through.
func (m *Match) stepDoorWords() {
	for _, i := range m.doors {
		s := &m.solids[i]
		if s.runner.Gone {
			continue // the clients' entity of it went with it (removeObject): there is no word left to change
		}
		want := s.shut()
		if want == s.wordOn || noDoorWords {
			continue
		}
		s.wordOn = want
		word := m.objectWord(s.object)
		entity := s.object.Entity()
		update := world.NewEntityUpdate(entity)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: 26, Values: []any{word}}})
		}
		for _, p := range m.players {
			if p.spawned && p.out != nil {
				p.out.QueueEntities([]*world.EntityUpdate{update})
			}
		}
		m.logf("door %d: the shot-candidate word is %#x", entity&0xFFFF, word)
	}
}
