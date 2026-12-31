// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"openwatch/internal/game/breakables"
	"openwatch/internal/game/guidname"

	"slices"
	"strings"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/path"
	"openwatch/internal/game/props"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
	"openwatch/internal/tasks"
)

// The map's objects: the placeables the server creates and runs the graphs of (package mapobjs). The match hosts them: it makes
// their creates for the clients, steps their graphs every tick, sends the clients their statescript as it sends another body's,
// and answers what their graphs ask for (entities to make, health to give, messages to send).

// firstSpawnedID is the entity id of the first entity an object's graph makes (a pad's visible pack); the next ones follow. It
// is above every placeable of every map (objects are named 0x80000000 | their placeable index, the highest of which is about
// 0x1100), and below the 29 bits of an entity id.
const firstSpawnedID uint32 = 0x80010000

// runsHere reports whether the match runs an object of the map: one whose definition has a statescript (flag S). What else the match
// makes of it follows from its data: a solid when its model has collision shapes (addSolid), a movement record when it has a movement
// component (hasMovement), a ride along its route when it has one (configFor). Some objects wait for orders that only the
// mode's graph sends (a spawn room's wall), so they run only where that graph does. The others do the same everywhere and run
// in every match: the health packs, the Practice Range's hero pads.

func (m *Match) runsHere(o mapobjs.Object) bool {
	return m.deps.Objects.Has(o.Definition, 'S') && (m.liveObjects() || !m.takesOrders(o))
}

// spawnedEntity is an entity an object's graph made: a pad's visible pack. The clients show it at the object's place.
type spawnedEntity struct {
	id         uint32
	owner      uint32
	definition uint64
	position   [3]float64
	rotation   [4]float64
	scale      [3]float32 // zero: 1
	removed    bool
}

// object is the entity as a map object, for a made breakable prop's solid and zone (startMadeProp): its placeable is the entity's
// low bits, above every placeable of a map, so Entity gives the entity back.
func (e *spawnedEntity) object() mapobjs.Object {
	scale := [3]float64{1, 1, 1}
	if e.scale != ([3]float32{}) {
		scale = [3]float64{float64(e.scale[0]), float64(e.scale[1]), float64(e.scale[2])}
	}
	return mapobjs.Object{Placeable: int(e.id &^ 0x80000000), Definition: e.definition, Position: e.position, Rotation: e.rotation, Scale: scale}
}

// passKey is what the pass filter's answer for a made entity depends on (castResultMade).
type passKey struct {
	definition uint64
	hostile    bool
}

// objectCrew is the match's running objects and what the clients have been told of them.
type objectCrew struct {
	objects *mapobjs.Set
	// lastMapEntities and lastCandidates are the lengths of the last lists MapEntities and searchWorld.Candidates made: the next
	// is made with that room (the target searches ask for them every tick, and a growing list copied itself).
	lastMapEntities, lastCandidates int
	lastMadeTargets                 int            // likewise arena.MadeTargets'
	lastPets                        int            // likewise arena.PetBodies'
	pawns, pawnRoom                 []runtime.Pawn // objectHost.Pawns' last answer and its room
	heroTags                        []uint64
	placesRoom                      []combat.Target    // arena.MadePlaces'
	combatants                      []combat.Combatant // arena.Combatants' last answer
	objectRoom                      []uint32           // appendCandidates' list of the map's objects
	candidateRoom                   []query.Facts
	// held are the target tags the bodies' graphs give the players', bots' and made entities (filters.go).
	held heldTags
	// heldShown is what targetTagUpdates tells of an entity's tags, by entity, and heldOrder the living entities held, sorted: both of
	// round heldRound, the same for every viewer (shownTags).
	heldShown map[uint32]tagsShown
	heldOrder []uint32
	heldRound int
	// heldLists are the lists withHeld made, by entity.
	heldLists map[uint32]heldList
	// viewLag is the seconds the client draws the objects behind the match's tick: the view delay of the last command stepped
	// (seeCommand), the client's interpolation delay before any (RecordNumbers.Interpolation).
	viewLag float64
	// leafLag is how many seconds the clip time of an animated object's hulls a command's step meets is behind the server's
	// (seeCommand, solid.repose): the client ran the command at about the server's time of its arrival.
	leafLag float64
	byID    map[uint32]mapobjs.Object // the table's object of each running one, by entity
	bodies  []*objectBody             // the running objects, as the observers send their statescript to the clients
	// spawned are the entities the objects' graphs made, in the order they appeared; a removed one stays until each viewer
	// saw it go.
	spawned []*spawnedEntity
	// objectTeams are the team indices the graphs gave the objects (teamindex.go).
	objectTeams map[uint32]int
	// shotStoppers caches, per definition, whether the object stops shots (stopsShots).
	shotStoppers map[uint64]bool
	// physProps are the bodies of the physics props among the statics, by entity (physprops.go).
	physProps map[uint32]*physProp
	// roomServed are the teams the mode has given a room (hasRoom); roomHeal the rooms' heal a second (roomHeal).
	roomServed [2]bool
	roomHeal   float64

	// doorSolids is, by entity, the solid of each door that stops shots, and doors the same in the order they were made (stepDoorWords).
	doorSolids map[uint32]int
	doors      []int
	solids     []solid
	// solidCells files the fixed solids for the scans of small boxes (scanOrder).
	solidCells solidCells
	// solidsScratch and obstaclesScratch are the lists solidsFor and obstaclesFor gather in before they hand out a copy of its
	// exact length, which the mover keeps (nil while a call holds one).
	solidsScratch, obstaclesScratch []contacts.Obstacle
	// idleNear is, by definition, whether its idle loop keeps near the mean pose (idleNearMean), judged once.
	idleNear map[uint64]bool
	// pathMarks are, by definition, how the map's objects mark themselves for the navigation re-cut (pathMarkOf).
	pathMarks map[uint64]pathMark
	// props are the breakable props' state (nil: the map has none) and propSlots the placeables that are among them.
	rooms         []spawnRoom      // the spawn rooms that heal
	volumes       []mapobjs.Volume // the kill volumes of the map and mode
	barring       []mapobjs.Volume // the damage areas the client's query 0xC1F280 counts on the map and mode
	barredHeight  float64          // the map record's height of that query (graph.Store.BarredHeight)
	props         *breakables.State
	breaksLogged  []byte // the breakable field as the reels last got it
	propSlots     map[int]bool
	emptyView     *collision.World // the objects over no map, until the map has loaded
	view          *collision.World // the map's collision with the solids over it (collisionView), and the world it was made over
	viewOf        *collision.World
	pinned        *collision.World // view's pinned copy for the training bots' way searches (wayView), the view it copies, and the
	pinnedOf      *collision.World // map's parts of the searches' passages on its map (floor.kept)
	kept          map[passageKey]passageMap
	base          *collision.World        // the map's collision, once loaded (baseWorld)
	baseTried     bool                    // the map's first collision load has ended, loaded or not (mapLoading)
	grid          *nav.Grid               // the map's navigation, once loaded (navigation)
	wayEnds       nav.Ends                // where the bots' ways that fell short ended (floor.ends)
	shown         map[int]map[uint32]bool // player slot -> spawned entities its client has
	reachSearches map[reachKey]*reachSearch
	// placed is, by player slot, what the client has had of the standing objects' movement records (standingTurn).
	placed map[int]*placing
	// madeBreaks are the break counters (world.Movement.Break) of the made entities that are no body, raised by each teleport
	// (MoveMade) as mover.Discontinue raises a body's.
	madeBreaks map[uint32]int
	// moverless are the definitions of made entities that have no character mover (madeMover).
	moverless map[uint64]bool
	// madeVolumes are the hit volumes of the made entities' definitions (madeHitVolumes), read by every shot and made once: the
	// models do not change, and nothing writes to a target's volumes.
	madeVolumes map[uint64][]combat.Volume
	// passCounts are the pass filter's answers for made entities (PassedThrough), as constant: castResultMade reads the definition and
	// whether the caster is hostile, and no more.
	passCounts map[passKey]bool
	// ghostRoom is the list arena.Ghosts fills.
	ghostRoom []observers.Body
	// madeHeads are the turning aims of the made pawns whose controllers name aim rates (madehead.go).
	madeHeads map[uint32]*madeHead
	// friendlyOff are the bodies whose mover resolves no collision with its team's (resolveFriendly)
	friendlyOff map[uint32]bool
	// velocities are the bodies' velocities of the last seconds (mirror.go)
	velocities map[uint32]velocityHistory
	// deaf are the statescripts that faulted when they were told something and are no player's body's to turn off: they are told
	// nothing more (bodyTold).
	deaf   map[*driver.BodyScript]bool
	nextID uint32
	// statics is the crew of statics.go, objects that need a create and no more from the server. liveMode is modeGraph's answer at the
	// start of the match: when it is false, the objects that wait for the mode's orders stay out (runsHere).
	statics  staticCrew
	liveMode bool
}

// objectBody is an object as the observers see a body: an entity of the map with a statescript of its own, which the clients
// run remotely (a pad's circle that fills while the pack is away, the pickup and return effects).
type objectBody struct {
	runner *mapobjs.Runner
	script *driver.BodyScript
	// record is the movement record of a moving object as the tick poseTick left it, the same for every viewer (poseObjects);
	// routed: a route moves it (the cart, a lift); movedTick the last tick the record differed from the tick before (0: never).
	record    world.Movement
	routed    bool
	poseTick  int
	movedTick int
	// moves is hasMovement of the object, which its definition alone decides: asked for every viewer every tick, it was a tenth of the frames' cost.
	moves bool
	// shown is objectState in round shownRound (shownObject), and shownSent its copy, which every record of that round that keeps
	// its layer points to, made when the first one goes.
	shown      world.Movement
	shownSent  *world.Movement
	shownRound int
	// trace logs the states the clients are sent of the object; nil with the state trace off.
	trace *driver.StateTrace
}

var _ observers.Body = (*objectBody)(nil)
var _ observers.SnapshotTracer = (*objectBody)(nil)

// TraceSnapshot implements observers.SnapshotTracer (OW174_STATE_TRACE): the observers call it once a tick, however many clients watch.
func (b *objectBody) TraceSnapshot(snap *driver.Snapshot) { b.trace.Note(snap.K, snap) }

func (b *objectBody) Entity() uint32             { return b.runner.Entity() }
func (b *objectBody) Name() string               { return "map object" }
func (b *objectBody) PlayerSlot() int            { return -1 }
func (b *objectBody) Script() *driver.BodyScript { return b.script }

// configFor is cfg for one object: with the route, the phase ends and the event waypoints of one that has a route
// (mapobjs.Table.PayloadConfig).
func (m *Match) configFor(o mapobjs.Object, cfg mapobjs.Config) mapobjs.Config {
	cfg.Rand = m.random
	cfg, ok := m.deps.Objects.PayloadConfig(m.maps.MapGUID, m.maps.ModeGUID, o, cfg)
	if !ok {
		return cfg
	}
	m.logf("payload %d: route of %.1f, phases end at %v, %d event waypoints", o.Placeable, cfg.Route.Path.Length(), cfg.PhaseEnds, len(cfg.Events))
	return cfg
}

// objectWarner is the warner an object's script runtime writes with (scriptLog): one for all the objects of the match that run the
// same graphs, so that what the server does not model of a door's graph is in the log once, not once a door.
func (m *Match) objectWarner(warners map[string]*expr.Warner, o mapobjs.Object) *expr.Warner {
	source := "map object graphs"
	for _, g := range o.Graphs {
		source += fmt.Sprintf(" %04X", g.Index)
	}
	if warners[source] == nil {
		warners[source] = &expr.Warner{Log: m.scriptLog(&source)}
	}
	return warners[source]
}

// startObjects makes the running objects of the match's map and mode. An object whose graphs are not in the data is logged and
// left out.
func (m *Match) startObjects() {
	var runners []*mapobjs.Runner
	byEntity := map[uint32]*mapobjs.Runner{}
	m.objectCrew = objectCrew{byID: map[uint32]mapobjs.Object{}, shown: map[int]map[uint32]bool{}, nextID: firstSpawnedID}
	m.liveMode = m.modeGraph() // before runsHere asks for it
	m.volumes = m.deps.Objects.KillVolumes(m.maps.MapGUID, m.maps.ModeGUID)
	m.barring = m.deps.Objects.BarringVolumes(m.maps.MapGUID, m.maps.ModeGUID)
	m.barredHeight = m.deps.Graphs.BarredHeight(m.maps.MapGUID)
	cfg := mapobjs.Config{Graphs: m.deps.Graphs, Names: m.deps.Names, Host: objectHost{m}, Mode: m.maps.ModeGUID, ModeEntity: GameModeEntity, Rules: m.rules}
	warners := map[string]*expr.Warner{}
	for _, o := range m.mapObjects() {
		if !m.runsHere(o) {
			continue
		}
		cfg.Warn = m.objectWarner(warners, o)
		r, err := m.startObject(o, cfg)
		if err != nil {
			m.warnf("map object %d: %v", o.Placeable, err)
			continue
		}
		m.byID[o.Entity()] = o
		runners = append(runners, r)
		byEntity[o.Entity()] = r
		m.addSolid(o, r)
		body := &objectBody{runner: r, script: driver.Wrap(o.Entity(), r.Comp, m.deps.Graphs, m.deps.Encoder), moves: m.hasMovement(o)}
		if m.deps.Settings.StateTrace {
			body.trace = &driver.StateTrace{Entity: o.Entity(), Log: m.deps.Log.Infof}
		}
		m.bodies = append(m.bodies, body)
	}
	m.startProps()
	m.startSpawnRooms(byEntity)
	m.startStatics()
	if len(runners) > 0 {
		m.objects = mapobjs.NewSet(runners...)
		m.logf("map objects: %d run, %d of them solid", len(runners), len(m.solids))
	}
}

// mapObjects are the objects that may run in the match, ascending by placeable. The health pack pads are package packs' own, which
// gives them their kind bit and scale.
func (m *Match) mapObjects() []mapobjs.Object {
	others := slices.DeleteFunc(m.deps.Objects.Objects(m.maps.MapGUID, m.maps.ModeGUID), packs.IsPad)
	all := append(others, m.healthPads()...)
	slices.SortStableFunc(all, func(a, b mapobjs.Object) int { return cmp.Compare(a.Placeable, b.Placeable) })
	return all
}

// healthPads are the health pack pads of the match's map and mode; none when the graph data is missing or lacks the map.
func (m *Match) healthPads() []mapobjs.Object {
	graphs := m.deps.Graphs
	if graphs == nil {
		return nil
	}
	first, known := graphs.FirstEntity(m.maps.MapGUID)
	if !known {
		return nil
	}
	mode, _ := graphs.Mode(m.maps.ModeGUID)
	return packs.Pads(graphs, mode, m.maps.MapGUID, first)
}

// startObject makes an object's runner and starts its graphs. A panic in the making is that object's failure, as an error is: the
// object is left out with a line in the log, and the match is made with the others (it used to be the whole match that was not
// made: the panic went up through New to the lobby's call).
func (m *Match) startObject(o mapobjs.Object, cfg mapobjs.Config) (r *mapobjs.Runner, err error) {
	if p, _ := tasks.Run(nil, "", func() error { r, err = mapobjs.Start(o, m.configFor(o, cfg)); return nil }).(*tasks.Panic); p != nil {
		return nil, fmt.Errorf("its start failed: %v\n%s", p, p.Stack)
	}
	return r, err
}

func vecOf(v [3]float64) props.Vec { return props.Vec{float32(v[0]), float32(v[1]), float32(v[2])} }

func quatOf(q [4]float64) props.Quat {
	return props.Quat{float32(q[0]), float32(q[1]), float32(q[2]), float32(q[3])}
}

// hasMovement reports whether the client builds the object with movement component 28: its definition has the movement component
// the heroes have (flag V of graph.Store.Flags; the doors' have it, 0x1C and 0x27), or names a class the client gives component 28
// (clientcomp.HasMovement: STUMovementStateComponent itself, as Uprising's terminals 0x17B3 have). The client draws such a piece
// from that component's state, so one without a record is drawn at the origin (docs/MAP-OBJECTS.md, "The entities the server
// creates"): the three terminals stood there, beside the second terminal's place, and the first hack's marker with them (the
// owner's playtest of an earlier attempt, whose stock retest with these records and the observers' retirement fix had the hacks'
// terminals and marker right).
func (m *Match) hasMovement(o mapobjs.Object) bool {
	if m.deps.Objects.Has(o.Definition, 'V') {
		return true
	}
	if m.deps.Graphs == nil {
		return false
	}
	definition, ok := m.deps.Graphs.Definition(o.Definition)
	return ok && len(definition.Components) != 0 && clientcomp.HasMovement(definition.Components)
}

// When a map object's movement record goes to a client.
//
// The record places the object: the client draws a piece that has the movement component from that component's state, and one that
// never got a record stands at the origin (the doors, before they were sent one) or is not shown (a resting training bot whose turn
// fell on no tick that sends was hidden by the clients, ow-private-server's commit dffd597: the reason for the every of
// bots.RecordDue). It is not what keeps the object there: one record a second keeps a resting training bot shown (bots.RecordDue),
// and the client holds the newest record it has rather than running on from it (as menkai's notes read the client; not checked
// here).
//
// So an object that only stands where the map put it (a door, a hologram, a static object: no route moves it, and its record
// never changes) gets its record in every frame of the first objectSettleTicks a client has records of it, since a frame may be
// lost, and then in its turn, once in objectSettleTicks, by its entity, as a resting bot does. An object a route moves (the cart, a
// lift) keeps its record in every frame, standing or not, as a body does: by the same reading the client blends between the two
// records around its render time, so a gap before the first record of a move would have it begin the move early.
//
// Sent in every frame, the standing objects' records filled the datagram: twelve players on a Control map had 48 of them beside
// the 11 bodies' and the owner's own, 60 records of which 48 fit the 1230 bytes, and the bodies and the correction took turns
// with the doors. INFERRED for the doors and the other pieces from the bots, whose bodies have the same movement component: the
// turn of a second is not seen in the game for them.
const objectSettleTicks = bots.SettleTicks

// placing is what the match keeps of the standing objects' records for one client: the tick each object's first record was made
// for it, the tick its records were last asked for, and the place and turn of the last record of each made entity it was sent
// (madeMovements: a made entity that moved since gets its record in this frame, as a routed object does).
type placing struct {
	first map[uint32]int
	asked int
	sent  map[uint32]sentPlacement
}

type sentPlacement struct {
	Position        [3]float64
	Yaw, Tilt, Roll int
	Aim             world.AimPoints
	Pose            world.AimPose
	HeldBy          uint32
}

// standingTurn is one frame's turn of the standing objects' records for a client (Match.standingTurn).
type standingTurn struct {
	first       map[uint32]int
	sent        map[uint32]sentPlacement
	since, tick int // the client's last frame and this one
}

// standingTurn begins the viewer's frame of records: what due answers for it.
func (m *Match) standingTurn(viewer *Player) standingTurn {
	if m.placed == nil {
		m.placed = map[int]*placing{}
	}
	p := m.placed[viewer.slot]
	if p == nil {
		p = &placing{first: map[uint32]int{}, asked: m.tick - 1}
		m.placed[viewer.slot] = p
	}
	if p.sent == nil {
		p.sent = map[uint32]sentPlacement{}
	}
	turn := standingTurn{first: p.first, sent: p.sent, since: p.asked, tick: m.tick}
	p.asked = m.tick
	return turn
}

// due reports whether this frame carries the client the movement record of an object that only stands: it is among the client's
// first objectSettleTicks of records of the object, or the object's turn fell on a tick since the client's last frame (so a tick
// the server skipped, or one that sent no frame, costs no object its turn).
// moved reports whether a made entity's record differs in place or turn from the last one the client was sent (none sent: it
// moved), and keeps the record as the last sent when it goes (sending).
func (t standingTurn) moved(entity uint32, record world.Movement) bool {
	last, has := t.sent[entity]
	return !has || last.Position != record.Position || last.Yaw != record.Yaw || last.Tilt != record.Tilt || last.Roll != record.Roll ||
		last.Aim != record.Aim || last.Pose != record.Pose
}

// sending keeps the last sent placement for change detection and logging.
func (t standingTurn) sending(entity uint32, record world.Movement) {
	if t.sent != nil {
		last := sentPlacement{Position: record.Position, Yaw: record.Yaw, Tilt: record.Tilt, Roll: record.Roll,
			Aim: record.Aim, Pose: record.Pose}
		if record.Parent != nil {
			last.HeldBy = record.Parent.Entity
		}
		t.sent[entity] = last
	}
}

func (t standingTurn) due(entity uint32) bool {
	first, has := t.first[entity]
	if !has {
		t.first[entity], first = t.tick, t.tick
	}
	if t.tick-first < objectSettleTicks {
		return true
	}
	phase := int(entity % objectSettleTicks)
	return (t.tick-phase)/objectSettleTicks > (t.since-phase)/objectSettleTicks
}

// objectMovements are the movement records of the moving objects that are due, each at its place and turn, from the frame after
// its create and statescript, as a hero's: in every frame for an object that follows a route or changes position, in its turn for
// one that stands.
// The record is the tick's own, the same for every viewer (poseObjects). One of an object that did not move this tick yields
// its place in a frame that is full (world.EntityUpdate.Yields). They are appended to updates.
func (m *Match) objectMovements(viewer *Player, turn standingTurn, updates []*world.EntityUpdate) []*world.EntityUpdate {
	for _, b := range m.bodies {
		if !b.moves {
			continue
		}
		seen, has := viewer.seen.seen[b.Entity()]
		if !has {
			continue
		}
		if !seen {
			viewer.seen.add(b.Entity(), true)
			continue
		}
		record := m.shownObject(b)
		layer := record.Pose
		swinging := layer.Present && layer.Phase < 1
		// The client poses the object from the last layer it was sent and holds that pose when the records stop naming one (MEASURED,
		// stock run 20261108-062753, Lijiang's spawn door leaf, hull body 2619: it stopped at row1.y -0.193479, short of the clip's end
		// -0.193852, at the last swinging record's phase, taken at the frame's start). So the frame after the swing's last record that
		// was short of the end tells the client the end: the layer at phase 1, also when the StateAnim is over by then.
		last, wasSent := turn.sent[b.Entity()]
		ending, told := false, false // told: the end's layer, this viewer's own
		if wasSent && !swinging && last.Pose.Present && last.Pose.Phase < 1 {
			if !layer.Present {
				layer, told = world.AimPose{Present: true, Alias: last.Pose.Alias, Phase: 1}, true
			}
			ending = true
		}
		record.Pose = layer
		moved := wasSent && last.Position != record.Position
		if !b.routed && !swinging && !ending && !moved && !turn.due(b.Entity()) {
			continue
		}
		turn.sending(b.Entity(), record)
		if b.shownSent == nil && !told {
			sent := b.shown // one for every viewer: nothing writes a record once it is queued
			b.shownSent = &sent
		}
		state := b.shownSent
		if told {
			sent := record // a copy taken here: &record made every object's record of every viewer escape, sent or not
			state = &sent
		}
		u := viewer.remote.update(b.Entity(), state)
		u.Relative = true
		u.Yields = !moved && b.movedTick != m.tick
		updates = append(updates, u)
	}
	return updates
}

// shownObject is objectState once a round, for every viewer's record (objectMovements): Update moves the objects before the frames.
func (m *Match) shownObject(b *objectBody) world.Movement {
	if b.shownRound != m.frameRound {
		b.shown, b.shownSent, b.shownRound = m.objectState(b, m.byID[b.Entity()]), nil, m.frameRound
	}
	return b.shown
}

// objectState is a running object's movement state this tick, the same for every viewer: its record (poseObjects) with the layer its
// StateAnim plays (objectLayer). Both its create (objectMovement) and its records (objectMovements) carry it.
func (m *Match) objectState(b *objectBody, o mapobjs.Object) world.Movement {
	if b.poseTick == 0 {
		b.record, b.routed = runnerMovement(b.runner, o) // asked before the match's first tick
	}
	record := b.record
	record.Pose = m.objectLayer(o, b.runner)
	return record
}

// objectLayer is the animation layer of a carrying object while a StateAnim plays on it (as Match.madeLayer for a made one): the
// client's rewind scope poses the object's nodes from the record's animation state, and with none it answers the zero pose.
func (m *Match) objectLayer(o mapobjs.Object, r *mapobjs.Runner) world.AimPose {
	if r == nil || m.deps.Objects == nil || !m.deps.Objects.Carries(o.Definition) {
		return world.AimPose{}
	}
	return playingLayer(r.Comp)
}

// playingLayer is the first animation layer of an entity's last begun StateAnim: its alias and its phase (layerPhase); none while no
// StateAnim with an alias is on.
func playingLayer(c *runtime.Component) world.AimPose {
	alias, elapsed, play, loop, playing := nodes.PlayingLayer(c)
	if !playing || uint32(alias) == 0 {
		return world.AimPose{}
	}
	return world.AimPose{Present: true, Alias: uint32(alias), Phase: layerPhase(elapsed, play, loop)}
}

// layerPhase is the share of its clip a layer has played (parameter 0x2E: 0..1 on the wire, 0xC9000), at the start of the server's
// frame, where a command that came in for the frame meets it (leafLagOf at the tick it came in: the clock after the frame stands
// endOfFrame into it). A clip played once holds 1 past its end; a looping one (m_looping) goes round in its clip's length, since
// a share of 0..1 cannot say how often it went round. 1 when the time it plays over is not known.
func layerPhase(elapsedMS, playMS int, loop bool) float32 {
	if playMS <= 0 {
		return 1
	}
	at := max(float64(elapsedMS)-endOfFrame*1000, 0)
	if loop {
		return float32(math.Mod(at, float64(playMS)) / float64(playMS))
	}
	return float32(min(at/float64(playMS), 1))
}

// poseObjects works out this tick's movement record of each moving object, once, for every viewer: its place and turn, and its
// velocity, the way it went since the tick before over that time in m/s. It used to be worked out from what the last record
// said, in the making of each viewer's record, so that only the first viewer of a tick was told a speed and every other was told
// the cart stood still. The mover has a measure of its own of the same motion, which a body keeps when it leaves the object
// (mover.carry's carrierVelocity): also metres a second, but of the body's place on the object, between two of the body's
// commands rather than two ticks, and at the pose the client has, the view lag behind this one (Match.refresh).
func (m *Match) poseObjects(tick int) {
	for _, b := range m.bodies {
		if !b.moves {
			continue
		}
		record, routed := runnerMovement(b.runner, m.byID[b.Entity()])
		if b.poseTick > 0 && tick > b.poseTick {
			dt := float64(tick-b.poseTick) * world.TickSeconds
			for k := range record.Velocity {
				record.Velocity[k] = (record.Position[k] - b.record.Position[k]) / dt
			}
			if record != b.record {
				b.movedTick = tick
			}
		}
		b.record, b.routed, b.poseTick = record, routed, tick
	}
}

// runnerMovement is the movement record at the runner's current position, turned along its route where applicable.
func runnerMovement(r *mapobjs.Runner, o mapobjs.Object) (movement world.Movement, routed bool) {
	position, tangent, moves := r.Pose()
	movement = movementAt(o, r.Orients(), position, tangent, moves)
	// Scripts can attach or teleport an object without putting it on a route.
	movement.Position = position
	return movement, moves
}

// movementAt is runnerMovement's record of an object at a pose of its runner (moves false: the placed record).
func movementAt(o mapobjs.Object, orients bool, position [3]float64, tangent [3]float32, moves bool) world.Movement {
	movement := placedRecord(o)
	if !moves {
		return movement
	}
	movement.Position = position
	if orients && (tangent[0] != 0 || tangent[2] != 0) {
		movement.Yaw, movement.Tilt, movement.Roll = yawUnits(path.Heading(tangent)), -yawUnits(path.Pitch(tangent)), 0
	}
	return movement
}

// stepObjects runs the objects for the tick.
func (m *Match) stepObjects(tick int) {
	m.stepKillVolumes()
	m.stepPushes()
	m.stepRevived()
	m.stepPhysProps()
	m.stepRigidBodies()
	if m.objects != nil {
		m.stepSpawnRooms()
		m.objects.Step(tick)
		m.markObjectivePresence()
		m.poseObjects(tick)
		for i := range m.solids {
			if m.solids[i].runner == nil {
				continue
			}
			m.solids[i].record(tick)
			m.solids[i].repose(i, 0) // the server's own pose for its door words; a command's step meets the client's (Match.refresh)
			m.solids[i].stamped = false
			if off := m.solids[i].runner.SwitchedOff(); off != m.solids[i].off {
				m.solids[i].off = off
				m.logf("map object %d (graph %04X) is %s", m.solids[i].runner.Entity()&0xFFFF, m.solids[i].runner.Graphs[0].Index, map[bool]string{true: "out of the way", false: "in the way"}[off])
			}
		}
		m.stepDoorWords() // after the poses, which say whether a door is shut
		for _, b := range m.bodies {
			b.script.Frame = tick
		}
	}
}

// objectHost is the match as the objects see it.
type objectHost struct{ m *Match }

var _ mapobjs.Host = objectHost{}
var _ mapobjs.EntityMakingHost = objectHost{}

func (h objectHost) MakeObjectEntity(r *mapobjs.Runner, request nodes.Making) (uint32, bool) {
	m := h.m
	if m.deps.Graphs != nil && !m.deps.Settings.NoMadeEntities {
		if request.Definition == 0 && request.RosterEntry != 0 { // a roster entry's unit (rostermaker.go)
			id, ok := m.madeSet().MakeEntity(request)
			if ok {
				m.auditScriptMade(id, request, false)
			}
			return id, ok
		}
		if definition, known := m.deps.Graphs.Definition(request.Definition); known && definition.Has("STUStatescriptComponent") {
			return m.madeSet().MakeEntity(request)
		}
		if m.deps.Objects.Has(request.Definition, 'R') {
			// a rigid body (the spawn room's ball, 0x23B0 n3) is a made entity with its body, as the placed ones are (physprops.go),
			// held as they are: it stays until the button destroys it, not the made set's 120 s life
			request.Held = true
			id, ok := m.madeSet().MakeEntity(request)
			if ok {
				m.startRigidBody(id)
			}
			return id, ok
		}
	}
	position := request.Position
	return h.SpawnEntity(r, request.Definition, [3]float64{position.X, position.Y, position.Z})
}

// EntitySetVersion implements mapobjs.SetVersionHost: the made entities' count of makes and removes (entities.Set.Version), the
// entities an object's graph makes and asks after (the snowball piles of 0xCD5 n6, which n8 watches). HYPOTHESIS: the players'
// bodies and the shown entities coming and going are not counted; no object graph of the hosted maps was seen to need them.
func (h objectHost) EntitySetVersion() uint64 {
	if h.m.made == nil {
		return 0
	}
	return h.m.made.Version()
}

// OnNavigation implements mapobjs.NavigationHost: the floor point of the walkable voxel nearest p (nav.Grid.Nearest), on the
// map's navigation; false while it loads or for a map with none.
func (h objectHost) OnNavigation(p expr.Vec3) (expr.Vec3, bool) {
	grid := h.m.navigation()
	if grid == nil {
		return expr.Vec3{}, false
	}
	v, ok := grid.Nearest([3]float32{float32(p.X), float32(p.Y), float32(p.Z)})
	if !ok {
		return expr.Vec3{}, false
	}
	at := v.Point()
	return expr.Vec3{X: float64(at[0]), Y: float64(at[1]), Z: float64(at[2])}, true
}

// CastRay implements mapobjs.RayHost: a map object's cast, as a made entity's (madeHost.CastRay).
func (h objectHost) CastRay(q nodes.RayQuery) nodes.RayResult {
	return madeHost(h).CastRay(q)
}

func (h objectHost) SpawnEntity(r *mapobjs.Runner, definition uint64, position [3]float64) (uint32, bool) {
	m := h.m
	if h.runsAndIsFound(definition) {
		if position == ([3]float64{}) {
			// The place the object's casts look for met nothing: the snowball pile spawner's ground cast (0xCD5 n9) writes v431 only
			// when it hits, so a miss leaves it unset and n6 makes at no place. Live that put all 16 piles at the origin while the
			// map's collision loaded (2026-11-21 17:38:36), and 4 more on the loaded map (20:26:41: the spawners 0x132, 0x22E, 0x231,
			// 0x234, whose point stood under the ground before the finder took the navigation's, nodes.NavigationWorld). None is
			// made; the graph tries again as it does when its pile goes (n8 sees none, n7 waits 3 s, n3 searches).
			loading := ""
			if m.baseWorld() == nil {
				loading = " while the map's collision loads"
			}
			r.Comp.Warn().Once(fmt.Sprintf("unplaced%X/%X", definition, r.Entity()), "entity %04X made at no place%s: none made, the graph retries",
				definition&0xFFFF, loading)
			return 0, false
		}
		// a made entity: it runs its graphs and the searches find it by its tags (madeObjectEntity); the state lives it (Held), its
		// end takes it away (RemoveEntity)
		return m.madeSet().MakeEntity(nodes.Making{Maker: r.Entity(), Definition: definition, Held: true,
			Position: expr.Vec3{X: position[0], Y: position[1], Z: position[2]}})
	}
	e := &spawnedEntity{
		id: m.nextID, owner: r.Entity(), definition: definition, position: position, rotation: m.byID[r.Entity()].Rotation,
	}
	m.nextID++
	m.spawned = append(m.spawned, e)
	m.startMadeProp(e)
	if definition&0xFFFF == restartMarkDefinition {
		m.logf("object %08X made entity %08X (%04X, the restart mark) at (%.2f, %.2f, %.2f)", r.Entity(), e.id, definition&0xFFFF, position[0], position[1], position[2])
	}
	return e.id, true
}

// runsAndIsFound reports whether an object's CreateEntity state makes the definition a made entity rather than a shown one
// (spawnedEntity, which runs no graph and no search finds): a definition with graphs and target tags. The snowball piles
// (0x1732, made by the spawners' 0xCD5 n6) run 0xCD6, which takes the reload's 0x3F and destroys the pile, and Mei's reload
// search 0xCD4 n110 finds them by tag 0x352; shown, the spawner's n8 never saw its pile exist and made none. Of the hosted
// maps' object graphs, 0x1143 (0x1EA7) makes the only other such definition; the payload's restart mark 0x15F5 has no tags
// and stays shown. HYPOTHESIS: the client makes these as it makes a graph's other entities; refuted by a retail pile that
// runs no graph. The pile lives while the CreateEntity state is on (nodes.Making.Held); the spawner makes another 3 s after one goes.
func (h objectHost) runsAndIsFound(definition uint64) bool {
	if h.m.deps.Settings.NoMadeEntities || h.m.deps.Graphs == nil {
		return false
	}
	def, ok := h.m.deps.Graphs.Definition(definition)
	return ok && len(def.Graphs) > 0 && def.Has(targetTagClass)
}

// restartMarkDefinition is the payload's restart mark 0x15F5, which the cart's graph 0x1225 n117 makes after a 0x91A restart; its
// make and turn are logged (SpawnEntity, TurnSpawned), as the route messages are (routeMessageNote).
const restartMarkDefinition = 0x15F5

// routeMessageNote logs a payload route message as it is given: the 0x91A restart and the 0xB3A each passed waypoint answers
// (the cart's graph 0x1225 n263), with how it went (Send, Broadcast, the mode's order or a deliver).
func (m *Match) routeMessageNote(how string, target uint32, message uint64, sender uint32) {
	switch message & 0xFFFFFFFF {
	case 0x91A, 0xB3A:
		m.logf("route message %X (%s) to %08X from %08X", message&0xFFFF, how, target, sender)
	}
}

// TurnSpawned implements mapobjs.TurnHost: the entity an object made faces as its CreateEntity's yaw turns it (nodes.SpawnTurner).
func (h objectHost) TurnSpawned(r *mapobjs.Runner, entity uint32, rotation [4]float64) {
	for _, e := range h.m.spawned {
		if e.id == entity && e.owner == r.Entity() {
			e.rotation = rotation
			if e.definition&0xFFFF == restartMarkDefinition {
				h.m.logf("object %08X turns its restart mark %08X to yaw %.3f rad", r.Entity(), entity, 2*math.Atan2(rotation[1], rotation[3]))
			}
		}
	}
}

func (h objectHost) RemoveEntity(r *mapobjs.Runner, entity uint32) {
	if h.m.made != nil {
		if e := h.m.made.Get(entity); e != nil && e.Maker == r.Entity() {
			if e.Keeper != nil {
				h.m.made.ReleaseEntity(r.Entity(), entity)
			} else {
				h.m.made.DestroyEntity(r.Entity(), entity)
			}
			return
		}
	}
	for _, e := range h.m.spawned {
		if e.id == entity {
			e.removed = true
			h.m.dropMadeProp(e)
		}
	}
}

// DestroyOther takes a made entity away when an object's graph destroys it.
func (h objectHost) DestroyOther(r *mapobjs.Runner, entity uint32) {
	m := h.m
	if m.made == nil {
		return
	}
	if m.waves != nil {
		m.cancelSpawnFlight(m.waves, r.Entity(), entity)
	}
	m.made.DestroyEntity(r.Entity(), entity)
}

// AuraOn is the component of an entity that an object's ApplyAura state puts its aura on (a control point's, on the heroes near it);
// nil when the settings turn auras off.
func (h objectHost) AuraOn(r *mapobjs.Runner, entity uint32) *runtime.Component {
	if h.m.deps.Settings.NoAuras {
		return nil
	}
	return h.m.componentOf(entity)
}

// Speak implements mapobjs.SpeechHost. The match finds the speaker among the bodies, the bots, the mode entity and the objects; for one
// with no voice set of its own nothing is said.
func (h objectHost) Speak(s nodes.Speech) { h.m.speak(s) }

// SpeakFor is Speak answering the line's length and whether one was said (nodes.TimedSpeaker): an object's VoiceLine state with a
// speaker pool (a director's fight's 0x128A n41 on #14247) is asked of its pool, and lasts as long as the line.
func (h objectHost) SpeakFor(s nodes.Speech) (float64, bool) { return h.m.speakFor(s) }

// AddStatEvent is a stat event an object's graph raised (mapobjs.StatEventHost): the payload's for its pushers.
func (h objectHost) AddStatEvent(entity uint32, event int, amount float64) bool {
	given := h.m.statEvent(entity, event, amount)
	if h.m.statSaid == nil {
		h.m.statSaid = map[int]int{}
	}
	if last, ok := h.m.statSaid[event]; !ok || h.m.tick-last >= 62 {
		h.m.statSaid[event] = h.m.tick
		h.m.logf("object stat event %d for %08X (amount %g, a player's: %v)", event, entity, amount, given)
	}
	return given
}

func (h objectHost) Heal(r *mapobjs.Runner, target uint32, amount float64) {
	if h.m.objects != nil && h.m.objects.Runner(target) != nil || amount < 0 {
		h.m.scriptHealth(target, amount)
		return
	}
	if given := h.m.combat.HealEntity(target, amount); given > 0 {
		h.m.logf("health pack %d healed %.0f", r.Entity()&0xFFFF, given)
	}
}

// ModifyPackage gives a body the package of an object's ModifyHealth state through the combat, as a hero body's states give
// theirs (wireDamage): the cart's heal of its attackers, a pad's pack.
func (h objectHost) ModifyPackage(r *mapobjs.Runner, s *runtime.State, modify data.Object, target uint32, scale float64) {
	h.m.combat.Modify(s, modify, target, scale)
}

// Send gives a message of an object to another object, to an entity of the mode's run (the mode, a phase end, a waypoint:
// modescript.Runner.Deliver), or to any other entity the match runs a script for (deliver: a player's body, a pet, a bot's
// controller). A point that falls tells the capturing team's bodies on it with 0xC3F (0xE8E n173 to vG10400), and the body graph
// 0xBA4 counts it for Double Cap (n31 -> n29); before this a body's message from an object was dropped.
func (h objectHost) Send(r *mapobjs.Runner, target uint32, message uint64, params *runtime.Params, sender uint32) {
	h.m.routeMessageNote("an object's send", target, message, sender)
	if mode := h.m.modePlay.mode; mode != nil {
		taken := false
		h.m.inMode("a message to it", func() { taken = mode.Deliver(target, message, params, sender) })
		if taken {
			return
		}
	}
	if h.m.objects != nil && h.m.objects.Deliver(target, message, params, sender) {
		return
	}
	h.m.deliver(target, message, params, sender)
}

// Pawns are the bodies of the match as the target searches of an object's graph see them: the players' living bodies and the
// training bots, each with its team's filter flag (0x800000 shifted left by the team).
// Players implements mapobjs.PlayersHost: every player of the match (STUConfigVarGameParticipantsList), as the mode script answers it.
func (h objectHost) Players() []uint32 { return modeFacts(h).Players() }

// PlayerBodies implements mapobjs.BodiesHost: the players' bodies, as the mode script answers STUConfigVarGameParticipantsBodyList.
func (h objectHost) PlayerBodies(hero bool) []uint32 { return modeFacts(h).seatedBodies(hero) }

// Pools implements mapobjs.PoolsHost: the health component of a body the match runs combat for (a health pack's 1225 n84).
func (h objectHost) Pools(entity uint32) (driver.Pools, bool) { return h.m.scriptPools(entity) }

// Pawns are the living bodies and a mission's downed players, whose dead bit the search's own filter takes or refuses (0x14D4 n1 takes it),
// in a list nothing writes: the last answer while it holds them as they are, as every searching object of a tick asks: 4 KB a tick of a
// fight (MEASURED 2026-12-28, e2e TestPerfFight at 60 s).
func (h objectHost) Pawns() []runtime.Pawn {
	m := h.m
	if m.heroTags == nil {
		m.heroTags = []uint64{m.deps.Names.HeroTag()}
	}
	heroTags := m.heroTags
	out := m.pawnRoom[:0]
	for _, p := range m.players {
		if p.gone || !p.hasBody || m.combat.IsDead(p) && !m.downs(p) || (p.team != 0 && p.team != 1) {
			continue
		}
		entity, mv := p.body, p.mover
		if d := p.driven(); d != nil {
			// A playable body can take the player's place in a world search.
			if body := m.deps.Graphs.Bodies()[d.definition]; body.Hero != 0 && !body.NPC {
				if d.pet.Died() {
					continue
				}
				entity, mv = d.pet.ID, d.mover
			}
		}
		pos := mv.Position
		f, _ := searchWorld(h).entityFacts(entity)
		out = append(out, runtime.Pawn{Entity: entity, Team: p.team, Position: expr.Vec3{X: pos[0], Y: pos[1], Z: pos[2]}, Flags: 0x800000<<uint(p.team) | uint32(searchWorld(h).deadBit(p)), Parent: mv.Parent(), Tags: heroTags, Radius: f.Radius, Height: f.Height})
	}
	for _, b := range m.bots {
		if b.Dead || (b.Team != 0 && b.Team != 1) {
			continue
		}
		f, _ := searchWorld(h).entityFacts(b.Entity)
		out = append(out, runtime.Pawn{Entity: b.Entity, Team: b.Team, Position: expr.Vec3{X: b.Position[0], Y: b.Position[1], Z: b.Position[2]}, Flags: 0x800000 << uint(b.Team), Tags: heroTags, Radius: f.Radius, Height: f.Height})
	}
	m.pawnRoom = out
	if !slices.EqualFunc(out, m.pawns, samePawn) {
		m.pawns = slices.Clone(out)
	}
	return m.pawns
}

// samePawn reports whether two of Pawns' bodies are one to the bit: they share their tags (heroTags).
func samePawn(a, b runtime.Pawn) bool {
	at := func(p runtime.Pawn) [3]uint64 {
		return [3]uint64{math.Float64bits(p.Position.X), math.Float64bits(p.Position.Y), math.Float64bits(p.Position.Z)}
	}
	return a.Entity == b.Entity && a.Team == b.Team && at(a) == at(b) && a.Flags == b.Flags && a.Parent == b.Parent &&
		math.Float64bits(a.Radius) == math.Float64bits(b.Radius) && math.Float64bits(a.Height) == math.Float64bits(b.Height)
}

// MapEntities implements runtime.MapEntityFinder: the running objects that carry a tag, each where it is now (a cart moved along
// its route), and the rigid bodies.
func (h objectHost) MapEntities() []runtime.Pawn {
	if h.m.objects == nil {
		return nil
	}
	out := make([]runtime.Pawn, 0, h.m.lastMapEntities)
	defer func() { h.m.lastMapEntities = len(out) }()
	for _, r := range h.m.objects.Runners {
		if r.Gone {
			continue
		}
		var tags []uint64
		if mode := h.m.modePlay.mode; mode != nil {
			tags, _ = mode.TagList(r.Entity()) // sorted, each once, no map made per object per tick
		} else {
			held, _ := h.TagsOf(r.Entity())
			tags = slices.Sorted(maps.Keys(held)) // the match must not depend on the order of a map
		}
		if len(tags) == 0 {
			continue
		}
		at, _, _ := r.Pose()
		out = append(out, runtime.Pawn{Entity: r.Entity(), Team: -1, Position: vec3Of(at), Tags: tags})
	}
	return h.m.appendRigidTargets(out)
}

// HeroImage implements runtime.HeroImages: the texture of the hero record's image table entry keyed key
// (catalog.GameHero.Images, STUHero m_portraits), 0 when the table has no such key; false for a hero the table does not hold
// or an NPC record whose table the server did not load (the spawnable records carry none).
func (h objectHost) HeroImage(hero, key uint64) (uint64, bool) {
	g, ok := h.m.spawnable().Get(hero)
	if !ok || (g.NPC && g.Images == nil) {
		return 0, false
	}
	return g.Images[key], true
}

// HeroBody implements runtime.HeroRoster: a hero record's m_gameplayEntity (catalog.GameHero.Body), playable or NPC.
func (h objectHost) HeroBody(hero uint64) (uint64, bool) {
	g, ok := h.m.spawnable().Get(hero)
	if !ok || g.Body == 0 {
		return 0, false
	}
	return g.Body, true
}

// RosterHeroes implements runtime.HeroRoster: the playable heroes' records, in roster order (expr.HeroRoster: 0x265F n28's
// filter tests its hero parameter against this list; HYPOTHESIS: the list the client's world vt+0x270 gives STUConfigVarGetAllPlaytestReadyHeroes is
// the playable roster, the computer's gallery).
func (h objectHost) RosterHeroes() (expr.Array, bool) {
	var out expr.Array
	for _, g := range h.m.deps.Heroes.All() {
		if !g.NPC {
			out = append(out, expr.Asset{GUID: g.GUID})
		}
	}
	return out, true
}

// Query implements mapobjs.QueryHost: the match as a target search sees it.
func (h objectHost) Query() query.World { return searchWorld(h) }

// bodyTold tells a body's statescript something from outside its own command: an object's message held up for it (a spawn
// room's, for the bodies inside), the mode's, another body's. Its listening states and the expressions that pick their messages
// run in the call, inside the sender's step, so a panic in them is contained here, at the script that faulted. It is logged, once:
// a player's body script is turned off and the body made again, as a panic in its own command does (scriptFailed, bodyFailed),
// and a made entity (a pet, a deployable) whose script failed is ended as a graph's Destroy ends it (madeFailed), where it used to
// stay with a script that was told nothing more. Each is a record of the crash log (noteCrash). The object or the mode that told
// it goes on, where the panic would have been taken for its own and dropped it.
func (m *Match) bodyTold(script *driver.BodyScript, tell func()) {
	if m.deaf[script] {
		return
	}
	p, _ := tasks.Run(nil, "", func() error { tell(); return nil }).(*tasks.Panic)
	if p == nil {
		return
	}
	for _, player := range m.players {
		if player.bodyScript == script {
			m.warnf("%s's body statescript failed when it was told something: %v\n%s", player.name, p, p.Stack)
			m.bodyFailed(player, "told", p) // rebuilt at the next update (restartBodyScript)
			return
		}
		if player.cameraScript == script {
			m.warnf("%s's camera graphs failed when they were told something: %v\n%s", player.name, p, p.Stack)
			m.stopCameraScript(player)
			return
		}
	}
	if m.deaf == nil {
		m.deaf = map[*driver.BodyScript]bool{}
	}
	m.deaf[script] = true // until it is gone: told nothing more in the meantime
	m.warnf("the statescript of entity %08X failed when it was told something: %v\n%s", script.Comp.Entity, p, p.Stack)
	m.madeFailed(script, p)
}

// Broadcast gives a message to every object, the sender with them, and then to the mode's run.
func (h objectHost) Broadcast(r *mapobjs.Runner, message uint64, params *runtime.Params, sender uint32) {
	h.m.routeMessageNote("an object's broadcast", 0, message, sender)
	if h.m.objects != nil {
		h.m.objects.Broadcast(message, params, sender)
	}
	if mode := h.m.modePlay.mode; mode != nil {
		h.m.inMode("a message to it", func() { mode.Broadcast(message, params, sender) })
	}
}

// PlaceOf is where an entity of the match stands for an object's graphs (mapobjs.PlaceHost): another object as it is now, a map
// point the mode knows, a static object at its placement, else a body or an entity the match places. After LeSqueed's
// vm-casc-parser commit ecebf592 (objects.go PlaceOf over pointfinder.go positionOf).
func (h objectHost) PlaceOf(entity uint32) ([3]float64, bool) {
	m := h.m
	if m.objects != nil {
		if r := m.objects.Runner(entity); r != nil && !r.Gone {
			at, _, _ := r.Pose()
			return at, true
		}
	}
	if p, ok := m.modePlay.points[entity]; ok {
		return [3]float64{p.Position.X, p.Position.Y, p.Position.Z}, true
	}
	for _, o := range m.statics.list {
		if o.Entity() == entity {
			return o.Position, true
		}
	}
	return m.entityPlace(entity)
}

// MoveTo implements mapobjs.MoveHost: another object off a route, a map point of the mode or a static object is put at the place,
// where PlaceOf answers it from then on (0xCDE moves Capture the Flag's capture zone to the sudden-death base, n287/n359). s95: a
// player's living body or a bot is a server-forced move (forcedMove): Retribution's zone 0x14D4 (placeable 1406) moves the players
// outside its volume into it while the hold phase applies 0xA79 to it (0x105C n986 on #14387; 0x14D4 n1 StateTrackTargets -> n15
// -> n2 ActionTeleportTo, n16 each second again). Its n5-n14 destroy the units and vehicles outside the area (DestroyOther).
func (h objectHost) MoveTo(entity uint32, to [3]float64) bool {
	m := h.m
	destination := expr.Vec3{X: to[0], Y: to[1], Z: to[2]}
	if p := m.bodyOwner(entity); p != nil && p.mover != nil {
		if m.teleportOther(entity, destination) {
			m.movedOffWorldKill(p)
			return true
		}
	}
	if m.objects != nil {
		if r := m.objects.Runner(entity); r != nil && !r.Gone {
			if r.Routed() {
				return false
			}
			r.Position = to
			return true
		}
	}
	if p, ok := m.modePlay.points[entity]; ok {
		p.Position = expr.Vec3{X: to[0], Y: to[1], Z: to[2]}
		m.modePlay.points[entity] = p
		return true
	}
	for i := range m.statics.list {
		if m.statics.list[i].Entity() == entity {
			m.statics.list[i].Position = to
			return true
		}
	}
	return m.forcedMove(entity, destination)
}

// FacingOf implements mapobjs.FacingHost: the rotation of a map object, a map point of the mode or a static object.
func (h objectHost) FacingOf(entity uint32) ([4]float64, bool) {
	m := h.m
	if m.objects != nil {
		if r := m.objects.Runner(entity); r != nil && !r.Gone {
			return r.Turned(), true // a cart along its route as the client frames it (mapobjs.Runner.Turned)
		}
	}
	if p, ok := m.modePlay.points[entity]; ok {
		return p.Rotation, true
	}
	for _, o := range m.statics.list {
		if o.Entity() == entity {
			return o.Rotation, true
		}
	}
	return [4]float64{}, false
}

// LaunchOn implements mapobjs.LaunchHost: a player's own entity runs its controller's component where the controller runs from
// its graph (the player entity's statescript, which the client holds as the owner's), else the component the match runs for
// the entity (componentOf: a body's, a bot's, another object's).
func (h objectHost) LaunchOn(r *mapobjs.Runner, entity uint32) *runtime.Component {
	return h.m.launchTarget(entity)
}

// launchTarget is objectHost.LaunchOn's component, for every graph that plays a script on another entity. Echo's Duplicate 0x19EB
// n145 plays its screen effects' 0x25B5 on her controller, where her client sends them (n146, n148: message 0x11CC).
func (m *Match) launchTarget(entity uint32) *runtime.Component {
	if c := m.controllerOf(entity); c != nil && !c.Retired() {
		return c.Comp
	}
	return m.componentOf(entity)
}

// HardPoint implements mapobjs.HardPointHost: a hard point of any entity's model the match places (searchWorld.HardPoint).
func (h objectHost) HardPoint(entity uint32, node uint64) ([3]float64, bool) {
	return searchWorld(h).HardPoint(entity, node)
}

// Tagged and TagsOf answer from where the tags live: the mode's run while there is one, else the objects' own table.
func (h objectHost) Tagged(tag uint64) []uint32 {
	if mode := h.m.modePlay.mode; mode != nil {
		return mode.Tagged(tag)
	}
	if h.m.objects == nil {
		return nil
	}
	return h.m.objects.Tagged(tag)
}

func (h objectHost) TagsOf(entity uint32) (map[uint64]bool, bool) {
	if mode := h.m.modePlay.mode; mode != nil {
		return mode.TagsOf(entity) // a body's tags too (modescript.World.TagsOf asks the match's facts)
	}
	if h.m.objects != nil {
		if tags, ok := h.m.objects.TagsOf(entity); ok {
			return tags, true
		}
	}
	// a body that would take a health pack (0046 n1 asks it for the anti-heal's 0x2FB), after LeSqueed's vm-casc-parser
	// commit 4976153d
	return h.m.bodyTags(entity)
}

// AddTags and RemoveTags change the tags where Tagged and TagsOf read them.
func (h objectHost) AddTags(r *mapobjs.Runner, entity uint32, tags []uint64) {
	if mode := h.m.modePlay.mode; mode != nil {
		mode.AddTags(entity, tags)
	} else if h.m.objects != nil {
		h.m.objects.AddTags(entity, tags)
	}
}

func (h objectHost) RemoveTags(r *mapobjs.Runner, entity uint32, tags []uint64) {
	if mode := h.m.modePlay.mode; mode != nil {
		mode.RemoveTags(entity, tags)
	} else if h.m.objects != nil {
		h.m.objects.RemoveTags(entity, tags)
	}
}

// EntityVar is a variable of another entity of the mode's run: the game mode entity's (the attacking team a wall reads), or
// another map object's (a capture ring reads its point's id, #sender.id(99), to play the capture's sound: graph 0xB78 n29's
// condition, whose #11972 stays unknown without it and so never reaches the Play effect n28), or a player's (its controller's,
// else its body's: otherVar).
func (h objectHost) EntityVar(r *mapobjs.Runner, entity uint32, id int) expr.Value {
	if mode := h.m.modePlay.mode; mode != nil && mode.Has(entity) {
		return mode.EntityVar(entity, id)
	}
	return h.m.otherVar(entity, id)
}

// Signal implements mapobjs.Host: a message an object's state holds up for an entity, or takes down.
func (h objectHost) Signal(_ *mapobjs.Runner, target uint32, change nodes.SignalChange, d runtime.Delivery) {
	h.m.objectSignal(target, change, d)
}

func (h objectHost) RemoveObject(r *mapobjs.Runner) {
	h.m.removeObject(r)
	h.m.logf("map object %d is gone (the rules turned it off)", r.Entity()&0xFFFF)
}

var _ mapobjs.FailureHost = objectHost{}
var _ mapobjs.DefinedHost = objectHost{}

// DefinitionOf implements mapobjs.DefinedHost: a running object's definition, else a body's or a made entity's (definitionOf).
func (h objectHost) DefinitionOf(entity uint32) (uint64, bool) {
	if o, ok := h.m.byID[entity]; ok {
		return o.Definition, true
	}
	return h.m.definitionOf(entity)
}

var (
	_ mapobjs.SpeechHost    = objectHost{}
	_ mapobjs.StatEventHost = objectHost{}
)

// ObjectFailed implements mapobjs.FailureHost: a graph of the object panicked while it ran or was told something. The fault is
// logged, once, with the object and its graphs, and the object is dropped: gone for the server and taken away from the clients,
// as one the rules turned off is. One rule for every kind, so that the server and the clients agree on what stands:
//
//   - a pad gives no pack, and its pack on the floor goes with it;
//   - a spawn wall or a door is in nobody's way, on the server (mapobjs.Runner.SwitchedOff) and on the clients, whose entity of
//     it is destroyed: the doorway is open. A door that stays shut for the rest of the match holds a team in its spawn room, and
//     one left drawn where the server lets bodies through would pull a corrected hero back at every step;
//   - the cart or a lift is gone too, and a body on it comes down to the map's ground: nothing would move it again;
//   - a point, a spawn room's field or an effect is no longer shown (the room's heal is the match's own and goes on).
//
// That the client drops an object's own collision with its entity is INFERRED from the pads, which go this way when the rules
// turn the packs off: it is not seen in the game for a door.
func (h objectHost) ObjectFailed(r *mapobjs.Runner, doing string, p *tasks.Panic) {
	h.m.warnf("%s failed in %s: %v; it is dropped\n%s", objectName(r), doing, p, p.Stack)
	h.m.removeObject(r)
}

// objectName names a running object for the log: its placeable and the graphs it runs.
func objectName(r *mapobjs.Runner) string {
	graphs := make([]string, len(r.Graphs))
	for i, g := range r.Graphs {
		graphs[i] = fmt.Sprintf("%04X", g.Index)
	}
	return fmt.Sprintf("map object %d (graphs %s)", r.Placeable, strings.Join(graphs, " "))
}

// removeObject takes an object that is gone away from the clients: the entities it made, its own entity on every client that
// has it, and its statescript.
func (m *Match) removeObject(r *mapobjs.Runner) {
	host := objectHost{m}
	for _, id := range r.Spawned() {
		host.RemoveEntity(r, id)
	}
	for _, viewer := range m.players {
		if !viewer.seen.has(r.Entity()) {
			continue
		}
		viewer.seen.remove(r.Entity())
		destroy := world.NewEntityUpdate(r.Entity())
		destroy.Op = world.OpDestroy
		viewer.Queue(destroy)
	}
	m.bodies = slices.DeleteFunc(m.bodies, func(b *objectBody) bool { return b.runner == r })
}

// spawnedCreate is the create record of an entity an object made: its definition at the object, upright as the object is.
func (m *Match) spawnedCreate(e *spawnedEntity) func(origin int) (*world.Record, error) {
	return func(origin int) (*world.Record, error) {
		components := m.spawnedComponents(e)
		o := world.CreateOptions{
			Flags:    world.WithTransform,
			Position: [3]float32{float32(e.position[0]), float32(e.position[1]), float32(e.position[2])},
			Rotation: [4]float32{float32(e.rotation[0]), float32(e.rotation[1]), float32(e.rotation[2]), float32(e.rotation[3])},
			Scale:    e.scale,
		}
		return world.Create(origin, e.definition, components, o)
	}
}

// spawnedComponents are the components in the create of a made breakable prop. While it stands it gets the shot marker (component
// 26), as a map's prop does (objectCreate): without it the client's own shots pass through it. Once it broke it is created broken
// (tellBroken). Other made entities get none.
func (m *Match) spawnedComponents(e *spawnedEntity) world.Components {
	o := e.object()
	if m.props == nil || m.props.Zones[o.Placeable] == nil {
		return nil
	}
	if m.props.Broken(o.Placeable) {
		return m.brokenComponents(o)
	}
	if m.stopsShots(o.Definition) {
		return world.Components{{Index: 26, Values: []any{m.objectWord(o)}}}
	}
	return nil
}

// objectUpdates are the creates of the objects: placeables the clients have in their map data and take their place from.
//
// Each object's statescript follows once its client has the create (package observers): the viewer tracks the object like a
// body.
func (m *Match) objectUpdates(viewer *Player) []*world.EntityUpdate {
	var updates []*world.EntityUpdate
	for _, b := range m.bodies {
		object := m.byID[b.Entity()]
		index := uint32(object.Placeable)
		u := world.NewEntityUpdate(b.Entity())
		u.Op = world.OpCreate
		u.Build = func(origin int) (*world.Record, error) { return m.objectCreate(origin, index, object) }
		viewer.seen.add(b.Entity(), true)
		m.combat.Observers().Created(viewer, b, u)
		updates = append(updates, u)
	}
	return updates
}

// showSpawned brings a viewer's client up to date with the entities the objects made: the ones that appeared, and the ones that
// went.
func (m *Match) showSpawned(viewer *Player) {
	if (m.objects == nil && len(m.spawned) == 0) || !viewer.spawned || viewer.out == nil {
		return
	}
	seen := m.shown[viewer.slot]
	if seen == nil {
		seen = map[uint32]bool{}
		m.shown[viewer.slot] = seen
	}
	var updates []*world.EntityUpdate
	for _, e := range m.spawned {
		switch {
		case !e.removed && !seen[e.id]:
			u := world.NewEntityUpdate(e.id)
			u.Op = world.OpCreate
			u.Build = m.spawnedCreate(e)
			updates = append(updates, u)
			seen[e.id] = true
		case e.removed && seen[e.id]:
			u := world.NewEntityUpdate(e.id)
			u.Op = world.OpDestroy
			updates = append(updates, u)
			delete(seen, e.id)
		}
	}
	if len(updates) > 0 {
		viewer.out.QueueEntities(updates)
	}
}

// forgetRemoved drops the spawned entities that every viewer has seen go (or none had).
func (m *Match) forgetRemoved() {
	if len(m.spawned) == 0 {
		return
	}
	kept := m.spawned[:0]
	for _, e := range m.spawned {
		if e.removed {
			held := false
			for _, seen := range m.shown {
				if seen[e.id] {
					held = true
				}
			}
			if !held {
				continue
			}
		}
		kept = append(kept, e)
	}
	m.spawned = kept
}

func (h objectHost) ExclusivePickupOwner(r *mapobjs.Runner) uint32 {
	if !h.m.maps.FreeForAll || !packs.IsPad(r.Object) {
		return 0
	}
	hacker := expr.ToEntity(r.Var(packs.Hacker))
	player, _ := commsWorld(h).PlayerOf(hacker)
	return player
}

// wireObjects gives a statescript the pickups its body touches where the script has it (deliver sends an object its game
// messages). It is called for every script the match makes (a hero's body, and the partners'
// and pets' of heroes with more than one body), so none needs its own wiring. The body touches a volume with its own capsule, the mover
// values of the definition the script plays, standing at the script's place. It finds the volumes of its team and those of none
// (0x46 n12's team, a hacked pack's: the hacker's).
func (m *Match) wireObjects(script *driver.BodyScript) {
	if m.objects == nil || script == nil {
		return
	}
	script.World.Pickup = func(_ int, at [3]float64) (uint32, bool) {
		data, ok := m.deps.Movers.Find(script.Record.GUID, m.deps.Log)
		if !ok {
			data = m.deps.Movers.Default()
		}
		c := m.deps.Movers.StandingCapsule(data, at)
		reach := mapobjs.Reach{
			A:      [3]float64{float64(c.A[0]), float64(c.A[1]), float64(c.A[2])},
			B:      [3]float64{float64(c.B[0]), float64(c.B[1]), float64(c.B[2])},
			Radius: float64(c.Radius)}
		if mv := m.bodyMover(script.Comp.Entity); mv != nil && mv.Position == at {
			reach.Travel = mv.BlinkTravel(script.Comp.Frame)
		}
		return m.objects.Touching(reach, runtime.TeamOf(script.World.Filter), script.World.Controller)
	}
}

// deliver gives a message to whatever the entity is: the mode entity, an entity of the mode's run, a map object, a player (named by
// the body's entity or by the player's own: the hero select controller and the body's script both hear it), a pet or a bot. It
// reports whether anybody took it.
func (m *Match) deliver(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	if m.toMode(target, message, params, sender) || m.toModeRun(target, message, params, sender) {
		return true
	}
	m.routeMessageNote("a deliver", target, message, sender)
	if m.objects != nil && m.objects.Deliver(target, message, params, sender) {
		return true
	}
	taken := false
	if controller := m.controllerOf(target); controller != nil {
		controller.Comp.SendMessage(message, params, sender)
		taken = true
	}
	if script := m.scriptOf(target); script != nil {
		m.bodyTold(script, func() { script.Comp.SendMessage(message, params, sender) })
		taken = true
	}
	if br := m.brains[target]; br != nil && br.script != nil && !br.failed {
		// a training bot's AI controller runs its spawner's graphs: the tutorial's weapon step sends 0x60A to the controller
		// it found by its tag 0x2D2 (0xB57 n141, n139), on which 0xBE6 n14 walks its pawn on to the third point
		br.script.Comp.SendMessage(message, params, sender)
		taken = true
	}
	// after the body's graphs were told: a map's setup guard (0xC5A, 0xBF9) orders bodies back as the mode does, and D.Va's pilot,
	// told and not brought back, was let go by her mech (0x26A n119 ends its Attach) and stood at the spawn while the mech walked
	if message&0xFFFFFFFF == guidname.MessageComeBack&0xFFFFFFFF && m.fillerComeBack(target) {
		taken = true
	}
	return taken
}

// scriptOf is the statescript an entity runs: a player's body, the player's own entity (which stands for the body the
// player has at that moment); a made entity's; a standing training bot's, unless statuses are off for bots (statusHost). nil for an
// entity that runs none.
func (m *Match) scriptOf(entity uint32) *driver.BodyScript {
	for _, p := range m.players {
		if !p.gone && (p.hasBody && p.body == entity || p.entity == entity) {
			return p.bodyScript
		}
	}
	for _, b := range m.bots {
		if b.Entity != entity {
			continue
		}
		if g := m.statusHost(b); g != nil {
			return g.script
		}
	}
	return m.madeEntity(entity)
}
