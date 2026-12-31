// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package entities is the entities the heroes' graphs make: what a Pet or CreateEntity state keeps while it is on (a
// barrier, a pet) and what an STUStatescriptActionSpawnPet action leaves to live on its own (a turret, a teleporter, a trap).
//
// An entity is made of its 003 definition (graph.Store.Definition) and gets the next id of a range that wraps round. It
// runs its definition's initial graphs (with their schema overrides), its weapon manager and its weapons on a
// statescript component of its own, one command frame per Step from the frame it is made in, in a world of its own
// (world.go): its graphs' GetOwner is the entity itself. Its master is whose pet it is: the player whose body made it
// (the player's entity, which outlives a body), or its maker. For the definitions that have a pet component, component 72
// names it and component 26 carries the master's team bit, so that each team sees the entity in its colours.
//
// Its pools (component 51) are the ones its HealthPool states hold while they are on (pools.go): those of its own graphs
// (the common body graph 0033 among them) and of the graphs its maker plays on it (a barrier's). The host keeps what is
// left of them (its combat), the entity's statescript is told its health, and it dies when they are empty.
//
// It goes when a graph destroys it (DestroyEntity: most often one its maker plays on it), when the state that keeps it
// ends or its script stops, when it has been dead its DeadTime, when its master leaves, and, when no state keeps it, after
// Life (unverified).
//
// A body pet is an entity whose definition is a body (a SpawnPet names one: the pilot graph of a D.Va player spawns the body she
// pilots). It has what a player's body has: the statescript, a mover, pools and a body's create. The owner its graphs send their
// messages to is its master's entity. The parts of a body are the match's to give (BodyHost). In each frame Step has the host move it,
// by gravity, collision and its script's movement mods and with no input; while it is Driven, a possession having given its controls to
// its master, the master's commands step its mover and its script instead. Its place is always its mover's. Life does not end
// it: it goes as a player's body goes, by its death or a DestroyEntity, or when it loses its master or its keeper.
//
// Show gives each client the create of each new entity (its place, facing, components 26, 72 and 51) and the destroy of
// each one that went; its statescript goes to them as the plain frames of package observers. The body pets have their own pass,
// ShowBodies, ahead of the players' frames, so that no frame names a pet before its create.
package entities

import (
	"fmt"
	"iter"
	"math"
	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/rayfilter"
	"os"
	"slices"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/pools"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

const (
	// First and Span are the made entities' ids: First, then the next ones, round again after Span. Below the Biotic
	// Field's and the seen projectiles' ranges (package projectiles), which follow it.
	First uint32 = 0xA0040000
	Span  uint32 = 0x00040000
	// DeadSeconds is how long a dead entity stays for its graphs' last moments (unverified) when its look shows no wreck (one
	// that does stays its DeadTime).
	DeadSeconds = 0.5
	// LifeSeconds is how long an entity no state keeps lives when nothing else ends it (unverified).
	LifeSeconds = 120.0
	// MaxNesting is how many entities may be made inside the making of another: an entity whose graphs make one as they
	// start (none of the data's goes past 2).
	MaxNesting = 8
)

// Component classes of a definition that the entity answers to.
const (
	petClass         = "STUPetComponent"
	healthClass      = "STUHealthComponent"
	statescriptClass = "STUStatescriptComponent"
	targetTagClass   = "STUTargetTagComponent"
)

// objectKind is the kind bit 29 of a filter word, the one the health pack pads carry (packs.Kind): a made entity whose
// definition has target tags and no health is an object the abilities' searches find by its tags, as they find a pad. The
// snowball reload search 0xCD4 n110 (m_acceptBitmask 0x20000000, tag 0x352) finds the piles (def 0x1732, made by 0xCD5 n6) only
// with it. HYPOTHESIS, as packs.Kind's; refuted by a retail create of such an entity whose component 26 lacks bit 29.
const objectKind uint64 = 0x20000000

// HasMover reports whether the client builds the entity with its movement component (component 28), which a create that
// carries a movement block needs: the stock create reader (0x78C360) looks it up when the create names a movement state
// (component bit info 0xBE76F0: word 0, bit 28) and, without it, logs "Missing movement component" (string 0x2D07790),
// fails the create with 0x40135 and the client leaves the game. A definition without a component list (a body's) has one.
func (e *Entity) HasMover() bool {
	return clientcomp.HasMovement(e.Record.Components)
}

// Ungated reports whether the client builds the entity without component 97 (clientcomp.FilterGate), which its filter test
// asks before the masks (0xd0dbee): every filter with a mask set but any kind then refuses it, whatever its word. The server
// creates every made entity (Create), and the client's create reader gives each one component 22 and with it 97
// (clientcomp.Created), so none is: the definition's classes alone (p110_word2) left a model or statescript entity ungated.
func (e *Entity) Ungated() bool {
	return !clientcomp.Created(e.Record.Components, clientcomp.FilterGate)
}

// Host is the world the entities are in (the match). A nil Host is a world of nothing but them.
type Host interface {
	// Master is whose pet an entity a maker makes is (a player's entity) and that player's hero; false for a maker that
	// is no player's.
	Master(maker uint32) (master uint32, hero uint64, ok bool)
	// Present reports whether a master is still in the world (a player who left is not).
	Present(master uint32) bool
	// Runs reports whether a component is still run (a body's script that was replaced is not).
	Runs(comp *runtime.Component) bool
	// Place is where an entity of the world is and its yaw (radians about +Y, forward (sin, 0, cos)); false for one it
	// does not know.
	Place(entity uint32) (expr.Vec3, float64, bool)
	// Valid reports whether an entity of the world exists.
	Valid(entity uint32) bool
	// Deliver gives a game message to an entity's statescript; false when the world runs none for it.
	Deliver(target uint32, message uint64, params *runtime.Params, sender uint32) bool
	// Health is an entity's pools now (health, armour, shields); false while the world keeps none for it.
	Health(entity uint32) ([3]float64, bool)
	// SetPools gives an entity's pools new maxima: each kind gains what is given, held within its maximum. It returns
	// the pools now; false when the world keeps none (the entity keeps them itself).
	SetPools(entity uint32, most, gained [3]float64) ([3]float64, bool)
	// Filter is the filter word (component 26) of the entities a master's graphs make: the master's team bit; false
	// for none.
	Filter(master uint32) (uint64, bool)
}

// RosterHost is a Host that resolves a making's roster entry (nodes.Making.RosterEntry: a payload script's CreateEntity names its unit
// so) or hero bundle (nodes.Making.HeroBundle: a vehicle's CreateEntity names its passengers so) through its active ecology to the making of the unit: its body's definition, the controller it plays under, the scripts its
// body and controller add (graph.RosterUnit); false when it has no active ecology or the ecology no such entry.
type RosterHost interface {
	RosterMaking(m nodes.Making) (nodes.Making, bool)
}

// HealthScaleHost is a Host that knows the health scale of an entity's rules (driver.BodyWorld.HealthScale).
type HealthScaleHost interface {
	HealthScaleOf(entity uint32) (expr.Value, bool)
}

// SkinHost is a Host that gives a made entity's create its master's skin theme (0 = none) and golden flag.
type SkinHost interface {
	SkinOf(master uint32) (theme uint32, golden bool)
}

// BodyHost is a Host that gives body pets the parts of a body. It is optional: under any other host the set makes an entity with a
// body's definition alone, with the set's own driver.Config, no mover and the create of any made entity.
type BodyHost interface {
	Host
	// Mover is a new mover for the pet, at its place and yaw, of the kind its master's bodies have.
	Mover(e *Entity) *mover.Mover
	// BodyCreate is the pet's create record as a body's. components are the set's part of it (72 and 51); the host adds the hero, the
	// movement block at the mover's place and the team word with the body kind.
	BodyCreate(e *Entity, components world.Components, origin int) (*world.Record, error)
	// BodyWord is the filter word of the pet as a body: what its create's component 26 says, as it is now.
	BodyWord(e *Entity) uint64
	// WireBody wires the pet's script as a body's before its first graph is made: the filter word, the natives, the withheld states
	// and the rest.
	WireBody(e *Entity, script *driver.BodyScript)
	// BodyStarted is told once the pet's graphs are started.
	BodyStarted(e *Entity)
	// MoveBody steps the pet's mover by one command frame without input: gravity, collision, and the mods and pushes of the frames
	// before. The set calls it ahead of the pet's script, only while nobody drives the pet, and takes the mover's place after it.
	MoveBody(e *Entity, frame int)
	// TrackBody is called after the pet's script ran: its mods, pushes and thrusts go to the mover, which has them from the next
	// frame on.
	TrackBody(e *Entity, frame int)
}

// MovementHost is a BodyHost that reads a body pet's mover as TrackMovement reads a body's (nodes.Movement). The set takes
// the state before and after each MoveBody: its own graphs and its controller's read it (Entity.Movement).
type MovementHost interface {
	BodyMovement(e *Entity) (nodes.Movement, bool)
}

// Config is what a Set is made of.
type Config struct {
	// Difficulty is the default AI difficulty identifier for graph-made entities.
	Difficulty uint64
	// IDStart is how far into the span the first made entity's id lies (taken modulo half the span, so the ids do not wrap in
	// any real match). A live match draws it at random, so the ids of its made entities are not the same in every match;
	// 0 keeps them as they were, which the recordings and the goldens rely on.
	IDStart uint32
	// BodyHero is the hero of the playable body a made body's definition is a copy of (0: none; nil: none is looked for): the
	// tutorial's guide 0x350B is Tracer's (from main, entities.Config.BodyHero).
	BodyHero func(definition uint64) uint64
	Graphs   *graph.Store
	// TransformOnlyCreates leaves the movement block out of a create, the place going in the transform alone: the form of
	// Gamayun's reference vectors (made by that implementation, not recorded from the client). The client leaves an entity
	// that holds a movement component at the origin with it (Entity.Create).
	TransformOnlyCreates bool
	// RayFilters are the install's cast filter assets the entities' body scripts cast with (driver.Config.RayFilters).
	RayFilters *rayfilter.Table
	// Names are the version tables' names the entities' scripts read (runtime.Config.Names).
	Names *expr.Names
	// Registry is the node classes the entities' graphs run (nil: package nodes').
	Registry *runtime.Registry
	// Encoder writes the statescript frames the clients get of the entities (nil: none are written).
	Encoder *statescript.Encoder
	// Mode is the game mode; Hero the hero whose rulesets an entity reads when its master has none.
	Mode, Hero uint64
	// Rules are the ruleset values the match plays its mode with (driver.Config.Rules); nil: the data's defaults alone.
	Rules *rulesets.Table
	// Swaps are the graph tables the game mode holds on (driver.Config.Swaps): an entity made while one is on runs its graphs.
	Swaps driver.GraphSwaps
	// FrameMS is the command frame in ms (16 when 0).
	FrameMS int
	Host    Host
	Rand    expr.Rand
	Log     func(format string, args ...any)
	// Life is the frames an entity no state keeps lives at most; 0: LifeSeconds, negative: no limit.
	Life int
	// ObjectWord, when set, gives the filter-word bits a made entity takes as the map object it stands for: the shot-candidate bit
	// of a placed rigid body the match makes (match.objectWord: the static create gave it the bit when its shapes stop shots). 0 for
	// any other entity.
	ObjectWord func(id uint32, definition uint64) uint64
	// Lasts, when set, names the definitions Life does not end: a Workshop presentation's (Create Effect 0x1CE8 n6 makes
	// 0x304A, Create Icon 0x1AB1 n15 0x304B), which lives until its Destroy action ends it. Every ring, orb and icon of the
	// parkour went 120 s after it was made, and the later checkpoints showed none (live 2026-11-09).
	Lasts func(definition uint64) bool
	// Launches is the statescript component the host runs for an entity that is not one of the set's, where the
	// entities' PlayScript launches go; nil: their launches go nowhere, the set's own entities among them.
	Launches func(entity uint32) *runtime.Component
	// Auras is the same for the auras the entities' ApplyAura states put; nil: none is put.
	Auras func(entity uint32) *runtime.Component
	// Search is the target search of the entities' TrackTargets states; nil: none is run.
	Search func(s *runtime.State) []uint32
	// Distances is how far each target of a TrackTargets state is, in the order of targets; nil: the state writes no distance.
	Distances func(s *runtime.State, targets []uint32) []float64
	// Scored puts the entities' scored events' points on the On Fire of the player an entity is (nodes.FireScorer); nil:
	// none.
	Scored func(target uint32, event uint64, points float64)
	// Stat adds to a stat of the player an entity is, or whose made entity it is, for the entities' TrackStat (nodes.StatTracker);
	// nil: none is kept.
	Stat func(entity uint32, stat uint64, amount float64, secondary bool) bool
	// TeamIndex gives an entity of the host's world that is none of the set's a team index (nodes.TeamIndexWorld); nil, or
	// false: the host takes none.
	TeamIndex func(entity uint32, team int) bool
	// Orders takes the engine orders of the entities' server-only actions (nodes.OrderWorld); nil: none is taken.
	Orders func(o nodes.Order)
	// AFK resets a player's inactivity countdown (nodes.AFKResetter); nil: ignored.
	AFK func(player uint32)
	// Modify gives a target the package of a ModifyHealth state of an entity's graph, through the match's combat; nil: the state does
	// nothing.
	Modify func(s *runtime.State, modify data.Object, target uint32, scale float64)
	// Invincible holds an entity invincible for a StateInvincible of the entities' graphs, or frees it of that state; nil: none is held.
	Invincible func(entity uint32, key *runtime.State, on bool)
	// Pushed and Linked keep the graphs' push credits and effect links (driver.BodyWorld's); nil: neither is kept.
	Pushed func(p nodes.PushRecord)
	Linked func(link nodes.EffectLink, on bool)
	// Unkillable is the same for StateUnkillable: an entity it holds cannot die.
	Unkillable func(entity uint32, key *runtime.State, on bool)
	// Blasts and PropShots take the entities' PhysicsExplosion and physics shot states (nodes.Exploder, nodes.PropShooter): the
	// map's breakable props they reach; nil: not taken.
	Blasts    func(nodes.Explosion)
	PropShots func(nodes.PropShot)
	Broadcast func(message uint64, params *runtime.Params, sender uint32)
	// Strikes takes what a target search's health change does to the props in its volume (nodes.PropStriker); nil: not taken.
	Strikes func(s *runtime.State, damage float64, level int, due func(placeable int) bool)
	// NoAsked leaves the asked classes of the entities' graphs to Native, as before they were modelled (expr.Asker).
	NoAsked bool
	// Controllers says who controls an entity (component 43) where the host knows it (driver.Config.Controllers' reading,
	// runtime.Controlled); nil: none is known, and the controller class reads the entity itself.
	Controllers func(entity uint32) (controller uint32, known bool)
	// Kind is the kind bits of the filter word of a made entity whose definition has a health component (the client-constants
	// table's entities.kind); 0: none.
	Kind uint64
	// SchemaPools gives an entity the pools of its definition's 0033 schema values, as before its HealthPool states were
	// read (the entities with no 0033 have none): the bodies' graphs read none of them, and a death sets no deadVar.
	SchemaPools bool
}

// Set is the made entities of a match (or of a run without one).
type Set struct {
	cfg     Config
	warn    *expr.Warner
	frame   int
	velAt   int  // the frame measure last ran in
	velOK   bool // measure ran
	stepped bool // Step ran once (rebase)
	next    uint32
	making  int       // entities being made, one inside the other
	pawning uint32    // the pawn of the controller being made (makeController), 0 otherwise
	list    []*Entity // the living, in the order they were made
	living  []*Entity // a copy of list for Entities, nil when list changed since
	byID    map[uint32]*Entity
	// leaving went and wait for Show to tell the clients.
	leaving []*Entity
	// version counts the entities made and taken away; the graphs that watch the set read it (runtime.SetVersioned).
	version uint64
	views   map[int]map[uint32]bool // viewer slot -> the entities its client has: false in the pass of its create
	// told is, by viewer slot, the controllers whose possession slots (44) its client was sent by an update (tellPossession).
	told map[int]map[uint32]bool
}

// New is an empty set at command frame frame.
func New(cfg Config, frame int) *Set {
	if cfg.FrameMS == 0 {
		cfg.FrameMS = 16
	}
	if cfg.Registry == nil {
		cfg.Registry = nodes.Shared()
	}
	if cfg.Life == 0 {
		cfg.Life = int(math.Ceil(LifeSeconds * 1000 / float64(cfg.FrameMS)))
	}
	return &Set{next: cfg.IDStart % (Span / 2), cfg: cfg, warn: &expr.Warner{Log: cfg.Log}, frame: frame, byID: map[uint32]*Entity{}, views: map[int]map[uint32]bool{},
		told: map[int]map[uint32]bool{}}
}

// Entity is a made entity.
type Entity struct {
	ID           uint32
	Definition   uint64
	AIDifficulty uint64
	skinTheme    uint32 // the creating graph's m_aiSkinTheme; 0 for none
	// SpawnJob is the spawn job of a unit a spawn made (nodes.Making.SpawnJob), when HasSpawnJob: the job the client's MECAISpawnData
	// m_spawnJobID (+0x78) holds. INFERRED: the unit's body carries it, its controller none (which entity's component it is is not
	// read: Swiss maps no component index to its vtable); no MECAISpawnData is sent (docs/KNOWN-GAPS.md gap-archives-ai-counts).
	SpawnJob    int
	HasSpawnJob bool
	// added are the graphs its maker added to its definition's own (nodes.Making.Graphs), started after them; controllerAdded the
	// same for its controller (nodes.Making.ControllerGraphs).
	added, controllerAdded []graph.BodyGraph
	// scriptServerOnly: the clients get this entity but not its graphs (ScriptServerOnly).
	scriptServerOnly bool
	aiValues         map[uint64]float64
	Record           graph.Entity
	// Maker is the entity whose graph made it; Master is whose pet it is.
	Maker, Master uint32
	// carriedFor are the clients a shot record names it to while it flies (Set.CarryFor); nil once it stopped, or for an entity no flight carries.
	carriedFor map[int]bool
	// Leased is a projectile's entity whose shot was leased (a predicted projectile): every client makes its own copy from
	// the shot record, so the entity is shown though the server sends no create of it (combat.ProjectileEntities.Make).
	Leased bool
	// Displaced is set when a graph moved the entity (Teleport, Slide; Set.TakeDisplaced): a flight that was moving it is
	// over, the entity stays where it was put, also at the flight's stop.
	Displaced bool
	// placed is set with Displaced and stays: a graph put the entity somewhere since it was made (Placed), which a flight's later
	// landing must not undo even after the flight read Displaced (TakeDisplaced clears that).
	placed bool
	// Pawn is the made entity a controller plays (its definition's m_defaultController made it; 0: none), STUConfigVarGetPrimaryPossessedEntity of its
	// graphs; it goes when its pawn goes.
	Pawn uint32
	// Hero is the hero whose rulesets its graphs read: its master's, or for a body the body's own.
	Hero uint64
	// Body says that its definition is a body, which makes it a body pet: a body's statescript (driver.New), mover and create.
	Body bool
	// Position is where it is; Yaw which way it faces, in radians about +Y.
	Position expr.Vec3
	Yaw      float64
	// Up is the way its up axis points when it stands on a surface that is not level (HasUp): the surface's normal.
	Up    [3]float64
	HasUp bool
	// heldTurn is the whole rotation an Attach to a parent's bone holds it in (AttachTurner; hasHeldTurn), which its hit shapes
	// take (HitRotation).
	heldTurn    [4]float32
	hasHeldTurn bool
	heldLogs    int // follow ticks logged under OW_HELD_LOG
	// Keeper is the state it lives while; nil for one that lives on its own.
	Keeper *runtime.State
	// fallScale is the share of the world's gravity it falls with to the floor below (nodes.Making.Fall; 0: it does not
	// fall), fallLift the height over that floor it comes to rest at, fallSpeed its speed down now and fallFrame the frame
	// its fall was stepped to.
	fallScale, fallLift, fallSpeed float64
	fallFrame                      int
	// Pools are the maxima of its health, armour and shields; HasPools reports that it has a pool.
	Pools    [3]float64
	HasPools bool
	// team is the team index a graph gave it (nodes.TeamIndexWorld), when teamGiven.
	team      int
	teamGiven bool
	// inherited is the team bits it took from its maker when it was made (nodes.Making.InheritTeam), when inherits.
	inherited uint64
	inherits  bool
	// concealers and concealersAll are the states that hide it now, from the entities not on its team and from every viewer
	// (ConcealBits); wordChanged says the clients that have it are to get its word again (sendWords).
	concealers, concealersAll map[*runtime.State]struct{}
	wordChanged               bool
	// Made is the command frame it was made in.
	Made int
	// Driven says that its master's commands step it (the possession plan); Step then only takes its place from its mover.
	// HYPOTHESIS (docs/KNOWN-GAPS.md, gap-made-entities).
	Driven bool
	// Possessed reports that a player's controls drove it at some time (D.Va's mech): its weapon volleys were the driver's,
	// begun and ended with their states, and stay so after a release (HoldVolleys).
	Possessed bool

	ai          *driver.AIEngine    // a made controller's AI engine (newAI); nil for any other entity
	aspects     driver.Aspects      // the movement aspects its graphs hold (nodes.AspectWorld)
	facing      driver.FacingRecord // the default facing its own body's graphs write (STUStatescriptStateDefaultAIFacing)
	fireButtons map[uint64]int      // weapon ID to logical fire button from the controller definition
	buttons     map[int]bool        // the buttons its controllers hold pressed on it (pawnEdges)
	pressedOnce map[[3]int]bool     // the single-press states on that have had their press (pawnEdges)
	target      uint32              // the foe a controller's engage state holds (engage; 0: none)
	targets     targetSlots         // the target of every fire-control slot, target's among them (engage)
	mover       *mover.Mover        // a body pet's; nil for any other entity
	movement    *nodes.Movement     // its mover's state after the frame's step (MovementHost); nil until its mover was stepped
	tracked     *nodes.Movement     // its mover's state before the frame's step, the newest entry while its frame runs
	script      *driver.BodyScript  // its statescript as the observers send it; nil when its definition has none
	comp        *runtime.Component
	set         *Set
	held        []heldPool // the pools its HealthPool states hold, in the order they began
	now         [3]float64 // its pools now, while the host keeps none
	died        bool
	diedAt      int
	// takenByGraphs is a dead body whose own graphs take it away (GraphsTakeItAway, read at its death): no dead time ends it
	takenByGraphs bool
	// doomed is why the engine ended it (destroy): it dies as a destroyed entity does, so its graphs play their going
	doomed string
	gone   bool
	// goneFrame is the frame it went in: its graphs finish that frame with it still answering (Set.held)
	goneFrame int
	// child holds it to the parent it was made with (Making.Parent); nil when it is free.
	child *childOf
	// velocity is what STUConfigVarGetEntitySurfaceVelocityVector answers (measure); prev the place it measured from, measured false before the first.
	velocity expr.Vec3
	prev     expr.Vec3
	measured bool
	// unshown is an entity the clients are told nothing of (nodes.Making.Unshown); endAt the frame it goes at (0: none).
	unshown bool
	// stateHeld is an entity its maker's state keeps and takes away at its end, where Keeper cannot name the state (nodes.Making.Held).
	stateHeld bool
	endAt     int
}

// childOf is an entity's hold on its parent: the parent, the place in the parent's frame (turned by the parent's yaw) and the
// turn from the parent's. The bone it hangs on (Making.Bone) is not looked at: the server has no skeleton, so a bone is the
// parent's origin.
type childOf struct {
	parent uint32
	offset expr.Vec3
	yaw    float64
	// framed is a child of a parent whose whole frame the host knows (ParentFramer: a map object): offset is the place in that
	// frame, turned by its whole rotation, not by its yaw alone (a cart on a slope).
	framed bool
}

// ParentFramer is a host that knows the whole frame (place and rotation) of a parent that is no made entity: a map object with
// shapes (the payload cart), which a made entity landing or sticking on it rides (Adopt).
type ParentFramer interface {
	ParentFrame(parent uint32) (expr.Frame, bool)
}

// parentFrame is the host's whole frame of a parent that is no made entity; false when the host knows none.
func (s *Set) parentFrame(parent uint32) (expr.Frame, bool) {
	if s.byID[parent] != nil {
		return expr.Frame{}, false
	}
	if f, ok := s.cfg.Host.(ParentFramer); ok {
		return f.ParentFrame(parent)
	}
	return expr.Frame{}, false
}

// frameYaw is a rotation's turn about +Y in radians: the heading of the forward axis (0, 0, 1) it turns (sin, 0, cos).
func frameYaw(q [4]float64) float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return math.Atan2(2*(x*z+w*y), 1-2*(x*x+y*y))
}

// Adopt makes a made entity the child of a map object it landed or stuck on (the payload cart): it keeps its place in the object's
// frame from now on and rides with it (follow), as a made entity made with a parent does (adopt). CODE: the client's AttachAtHit
// 0xD78B50 takes the hit's entity (hit +0x20, also on the world-hit path 0xD75110 at 0xD75354) and, when its id has bit 31 and it
// carries component 22 (every server-created entity, clientcomp.CreateAdds) or the id's two top bits, keeps the stuck point
// in that entity's frame (hit +0x58, the world-to-entity transform, 0xD78F86..0xD78FCC). False when the entity or the frame is
// unknown, or the entity is already a child or moves by its own mover.
func (s *Set) Adopt(entity, parent uint32) bool {
	e := s.byID[entity]
	if e == nil || parent == 0 || parent == entity || e.child != nil || e.mover != nil {
		return false
	}
	s.adopt(e, nodes.Making{Parent: parent})
	return e.child != nil
}

// ParentOf is the map object a made entity rides (Adopt, or made with such a parent) and its place and yaw (radians) in that object's
// frame; false for an entity that is free or follows a made entity or a player.
func (s *Set) ParentOf(entity uint32) (parent uint32, offset expr.Vec3, yaw float64, ok bool) {
	e := s.byID[entity]
	if e == nil || e.child == nil || !e.child.framed || e.mover != nil {
		return 0, expr.Vec3{}, 0, false
	}
	return e.child.parent, e.child.offset, e.child.yaw, true
}

// parentPlace is where a parent is and which way it faces (radians about +Y): a made entity of the set, or the host's entity.
func (s *Set) parentPlace(parent uint32) (expr.Vec3, float64, bool) {
	if e := s.byID[parent]; e != nil {
		return e.Position, e.Yaw, true
	}
	if s.cfg.Host != nil {
		return s.cfg.Host.Place(parent)
	}
	return expr.Vec3{}, 0, false
}

// adopt makes an entity made with a parent (nodes.Making.Parent) its child: it keeps the place and turn it is made at in the
// parent's frame (its offset turned back by the parent's yaw, as place turns it forward), and follows the parent from then on.
// A parent the world does not know leaves the entity where it is made. After LeSqueed's vm-casc-parser commit 58b6b68a
// (entities/physics.go).
func (s *Set) adopt(e *Entity, m nodes.Making) {
	if m.Parent == 0 || m.Parent == e.ID {
		return
	}
	if f, ok := s.parentFrame(m.Parent); ok {
		e.child = &childOf{parent: m.Parent, offset: f.ToLocal(e.Position), yaw: e.Yaw - frameYaw(f.Rotation), framed: true}
		return
	}
	at, yaw, ok := s.parentPlace(m.Parent)
	if !ok {
		return
	}
	sin, cos := math.Sin(yaw), math.Cos(yaw)
	dx, dy, dz := e.Position.X-at.X, e.Position.Y-at.Y, e.Position.Z-at.Z
	e.child = &childOf{parent: m.Parent, offset: expr.Vec3{X: dx*cos - dz*sin, Y: dy, Z: dx*sin + dz*cos}, yaw: e.Yaw - yaw}
}

// Attacher is a host that holds a made entity where an Attach (STUStatescriptStateAttach) of its own statescript holds it: the place and the
// yaw (radians about +Y); false when none is on. follow asks it each step for an entity that is no child.
type Attacher interface {
	AttachedPlace(comp *runtime.Component) (expr.Vec3, float64, bool)
}

// heldLog logs the place and turn of every held entity each 8th tick (OW_HELD_LOG=1: the server side of a client entxf row).
var heldLog = os.Getenv("OW_HELD_LOG") == "1"

// AttachTurner is an Attacher that also knows the whole rotation (x, y, z, w) an Attach to a parent's bone holds its entity in:
// the bone's rotation in the parent's pose turned by the parent's yaw (the client composes the held state through the bone's
// matrix, 0xC62CB0 -> 0xC61FD0). false when the Attach names no bone.
type AttachTurner interface {
	AttachedTurn(comp *runtime.Component) ([4]float32, bool)
}

// follow keeps every child at its parent, parents before the entities that follow them (the order they were made in: a parent
// a graph makes is made before its follower), the parent's forward (sin yaw, 0, cos yaw) and right (cos yaw, 0, -sin yaw).
// A body that moves by its mover follows its mover instead, and a parent the world does not know leaves the child where it is.
func (s *Set) follow() {
	attacher, _ := s.cfg.Host.(Attacher)
	for _, e := range s.list {
		c := e.child
		if c == nil && attacher != nil && !e.gone && e.mover == nil && e.comp != nil {
			if at, yaw, held := attacher.AttachedPlace(e.comp); held {
				e.Position = expr.Vec3{X: expr.F32(at.X), Y: expr.F32(at.Y), Z: expr.F32(at.Z)}
				e.Yaw = yaw
				e.heldTurn, e.hasHeldTurn = [4]float32{}, false
				if turner, ok := s.cfg.Host.(AttachTurner); ok {
					e.heldTurn, e.hasHeldTurn = turner.AttachedTurn(e.comp)
				}
				if heldLog && e.hasHeldTurn {
					if e.heldLogs++; e.heldLogs%8 == 1 {
						q := e.heldTurn
						s.logf("[entities] held %s at (%.3f, %.3f, %.3f) turn (%.4f, %.4f, %.4f, %.4f)", e.Name(), e.Position.X, e.Position.Y,
							e.Position.Z, q[0], q[1], q[2], q[3])
					}
				}
			}
			continue
		}
		if c == nil || e.gone || e.mover != nil {
			continue
		}
		if c.framed {
			if f, ok := s.parentFrame(c.parent); ok {
				e.Position = f.ToWorld(c.offset)
				e.Yaw = frameYaw(f.Rotation) + c.yaw
			}
			continue
		}
		at, yaw, ok := s.parentPlace(c.parent)
		if !ok {
			continue
		}
		sin, cos := math.Sin(yaw), math.Cos(yaw)
		e.Position = expr.Vec3{
			X: expr.F32(at.X + c.offset.X*cos + c.offset.Z*sin),
			Y: expr.F32(at.Y + c.offset.Y),
			Z: expr.F32(at.Z - c.offset.X*sin + c.offset.Z*cos),
		}
		e.Yaw = yaw + c.yaw
	}
}

// Faller is a Host that knows the floor: a made entity that falls (nodes.Making.Fall) lands on it.
type Faller interface {
	// FloorBelow is the height of the floor below a point and the map object it is part of, which what lands there rides (0:
	// none); false when there is none in reach.
	FloorBelow(at expr.Vec3) (height float64, object uint32, ok bool)
	// Gravity is the world's gravity, m/s^2 (the client's mover.world_gravity).
	Gravity() float64
}

// restLift is the height over the floor a falling made entity's point (its origin) rests at: 0, the origin stands on the
// floor. The client places a STUSimpleMovementComponent's shape over the origin (0x5DA1F0: a sphere of max(m_radius, 0.005),
// a capsule for m_shape 1 (STU +0x8) whose segment is m_height (+0x14) less the radius, its lowest centre m_radius +
// m_groundClearance (+0x18) over the origin; built by init 0x5D9EC0 only for m_radius >= 0.005 and
// m_performInterferenceChecks (+0x23)), so the origin is the foot of its shape, not the centre. Winston's Barrier Projector
// 003:1C3 (m_radius 0): its point, the centre of the dome (one sphere of radius 5 about the origin) and of the projector
// effect its child 2C8 draws, lies on the floor (s160, user live 7cc6ed57: it floated 0.1 m up). Layout of STUSimpleMovementComponent
// (40 bytes): +8 m_shape, +0xC m_simpleMovementCollisionBehavior, +0x10 m_radius, +0x14 m_height, +0x18 m_groundClearance,
// +0x1C m_stickToCharacterMovers, +0x1D m_frozen, +0x1E m_unfreezeWhenSurfaceDestroyed, +0x1F m_useProjectileCollision, +0x20
// m_useTurretCollision, +0x21 m_isTurret, +0x22 m_shouldCollideWithCharacters, +0x23 m_performInterferenceChecks, +0x24
// m_useSphereCastsForMovement, +0x25 m_maintainSpawnedUp (names_174 ps4).
func restLift(graph.Entity) float64 { return 0 }

// fall moves every falling entity down by its frames since the last step: its speed grows by its share of the world's gravity
// until it rests at its lift over the floor below. One made at its lift over the floor (its maker on the floor) rests at once;
// one with no floor below stays. One that lands on a map object rides it (Adopt), as a thrown one does: the dome on the
// payload (#655). A body (its mover falls) and a child (its parent holds it) do not fall this way.
func (s *Set) fall() {
	f, ok := s.cfg.Host.(Faller)
	if !ok {
		return
	}
	for _, e := range s.list {
		if e.fallScale == 0 || e.gone || e.mover != nil || e.child != nil {
			continue
		}
		dt := float64(s.frame-e.fallFrame) * world.TickSeconds
		e.fallFrame = s.frame
		floor, object, hit := f.FloorBelow(e.Position)
		if !hit {
			e.fallScale = 0
			continue
		}
		rest := floor + e.fallLift
		y := e.Position.Y
		if dt > 0 {
			e.fallSpeed += f.Gravity() * e.fallScale * dt
			y -= e.fallSpeed * dt
		}
		if y <= rest+1e-3 {
			y, e.fallScale = rest, 0
		}
		e.Position.Y = expr.F32(y)
		if e.fallScale == 0 {
			s.Adopt(e.ID, object)
		}
	}
}

var _ observers.Body = (*Entity)(nil)

// Entity implements observers.Body: the entity's id.
func (e *Entity) Entity() uint32 { return e.ID }

// Name implements observers.Body.
func (e *Entity) Name() string {
	return fmt.Sprintf("made entity %04X (%08X)", e.Definition&0xFFFF, e.ID)
}

// PlayerSlot implements observers.Body: no player's.
func (e *Entity) PlayerSlot() int { return -1 }

// Script implements observers.Body: its statescript, nil when it has none.
func (e *Entity) Script() *driver.BodyScript { return e.script }

// HoldVolleys implements observers.VolleyHolder: a made entity is run by the server alone, so its weapon volleys are server
// shots, and one that fires one shot an activation (Torbjorn's turret 1689 n3, begun and finished in the tick it fires) would
// reach its viewers only as an off StEC state. The client starts a shot record's shot only once it holds a volley record of the
// record's key (entity, instance, state, counter byte; key 0xD85180): the queued record (0xB40375, 600-tick wait at +0xA0) is
// replayed at 0xB413C3 only when 0xD86660 finds that volley, which the volley's begin (0xD61950, vtable 0x2654968) or its next
// shot (0xD5EEC8, counter + 1) makes. Held on, as a training bot's are (botGun), through the frame after the one the volley
// ended in, which carries its last shot records, and no longer (observers' volleyHeld): held for good, a Trooper's rifle stayed
// on in every client's copy between its bursts and after the unit's death.
//
// A body pet a player's controls drive or drove (Possessed: D.Va's mech) is not held: its volleys are its driver's, which its
// owner predicts and which end with their states, as a player's own body's do. Held on, the mech's Micro Missiles volley (1128
// state 5) was told on to every client for the rest of its life, after the Self-Destruct's 842 ended it on the server (1128
// m_continueCondition): the owner's client, the mech remote again after the eject, kept firing it (s83, live 0ff59499).
func (e *Entity) HoldVolleys() bool { return !e.Possessed }

// MasterEntity is Master, for combat.Maker.
func (e *Entity) MasterEntity() uint32 { return e.Master }

// PetPools are its pools (the match's combat keeps them as a pet's); false for an entity that has none.
func (e *Entity) PetPools() ([3]float64, bool) { return e.Pools, e.HasPools }

// PetBody implements combat.BodyPet: where a body pet stands, its definition and whether it crouches; false for an entity that is no
// body, has no mover, went or died.
func (e *Entity) PetBody() (feet [3]float64, definition uint64, crouched, ok bool) {
	if !e.Body || e.mover == nil || e.gone || e.died {
		return feet, 0, false, false
	}
	return e.mover.Position, e.Definition, e.mover.Crouched(), true
}

// PetDriven implements combat.BodyPet: whether its master's controls drive it.
func (e *Entity) PetDriven() bool { return e.Driven }

// Gone reports whether the entity went.
func (e *Entity) Gone() bool { return e.gone }

// Died reports whether the entity died.
func (e *Entity) Died() bool { return e.died }

// Doomed reports whether the engine ended it (a master's hero swap, its keep limit): it died without
// a killer, and the host takes its pools to nothing so the clients see the death (destroy).
func (e *Entity) Doomed() bool { return e.doomed != "" }

// Mover is a body pet's mover, nil for any other entity. The set steps it through the BodyHost and copies its place and yaw.
func (e *Entity) Mover() *mover.Mover { return e.mover }

// Movement is the body pet's movement state as TrackMovement reads it: after the frame's step (now), and before it (tracked,
// the newest entry of the client's mover state ring while that frame's graphs run: nodes.TrackedMovementWorld). False for an
// entity whose mover was never stepped.
func (e *Entity) Movement() (now, tracked nodes.Movement, ok bool) {
	if e.movement == nil {
		return nodes.Movement{}, nodes.Movement{}, false
	}
	tracked = *e.movement
	if e.tracked != nil {
		tracked = *e.tracked
	}
	return *e.movement, tracked, true
}

// bodyMovement is the body pet's mover state as the host reads it; nil when the host reads none.
func (s *Set) bodyMovement(e *Entity) *nodes.Movement {
	host, ok := s.cfg.Host.(MovementHost)
	if !ok {
		return nil
	}
	m, ok := host.BodyMovement(e)
	if !ok {
		return nil
	}
	return &m
}

// Component is its statescript component; nil when its definition has none.
func (e *Entity) Component() *runtime.Component { return e.comp }

// Frame is the command frame the set last ran.
func (s *Set) Frame() int { return s.frame }

// Entities are the living entities, in the order they were made: one copy for every caller until one is made or goes, which nothing
// writes, so a caller that makes or removes some while it walks them walks the ones it was given. On the match's own goroutine alone.
func (s *Set) Entities() []*Entity {
	if s.living == nil {
		s.living = slices.Clone(s.list)
	}
	return s.living
}

// Rebody makes the master's entities and their instances name body where they named old. Retail respawns a hero in the
// same body (0xC90 RespawnInPlace), so the pets it made keep a live maker and owner.
func (s *Set) Rebody(master, old, body uint32) {
	for _, e := range s.list {
		if e.Master != master {
			continue
		}
		if e.Maker == old {
			e.Maker = body
		}
		if e.comp != nil {
			for _, inst := range e.comp.Instances() {
				inst.Rebody(old, body)
			}
		}
	}
}

// Len is how many entities it has; Each walks them in order without the copy Entities makes (the walk must not make or
// remove any): the arena's ghosts are asked for many times a tick (vb1).
func (s *Set) Len() int { return len(s.list) }

// Each walks its entities in order without a copy; the walk must not make or remove any.
func (s *Set) Each() iter.Seq[*Entity] { return slices.Values(s.list) }

// Get is the living entity with an id, nil when there is none.
func (s *Set) Get(id uint32) *Entity { return s.byID[id] }

// held is the entity of an id for the facts its graphs and the others' ask: one the set holds, or one that went in the
// current frame. A graph that destroys its own entity goes on with the rest of that frame (Junkrat's mine 096B: n55
// ModifyHealth 9999 and the destroy, then n10 reads its health (STUConfigVarGetEntityCombinedHealth) and n52 its up axis (STUConfigVarGetEntityUpVector) for the
// knock, both of GetOwner = the mine), and the stock graph needs the entity's facts there: the client deletes a destroyed
// entity after the frame, it is still in the world for the rest of it.
func (s *Set) held(id uint32) *Entity {
	if e := s.byID[id]; e != nil {
		return e
	}
	for _, e := range s.leaving {
		if e.ID == id && e.goneFrame == s.frame {
			return e
		}
	}
	return nil
}

// Exists implements driver.Made: whether a made entity is there.
func (s *Set) Exists(entity uint32) bool { return s.byID[entity] != nil }

// Version implements driver.Made: it changes with every entity made or taken away.
func (s *Set) Version() uint64 { return s.version }

// Place implements driver.Made: where a made entity is.
func (s *Set) Place(entity uint32) (expr.Vec3, bool) {
	if e := s.byID[entity]; e != nil {
		return e.Position, true
	}
	return expr.Vec3{}, false
}

// VelocityClass is STUConfigVarGetEntitySurfaceVelocityVector {m_entity}: an entity's velocity as its transform component holds it (Set.Velocity).
const VelocityClass = stuname.STUConfigVarGetEntitySurfaceVelocityVector

// measure gives every made entity the velocity stock keeps in component 1 +0x1d0 (PROVEN hy2/vl1: writer 0x1b0a370, called
// from the scene step 0x1b58b58): (+0x160 - +0x1a0) * scale (0x1b0a667..0x1b0a677), +0x160 the place now and +0x1a0 the place
// of the step before, which then takes the place now (0x1b0a6a5); scale is the scene's +0x494 = 1/(step * time scale)
// (0x1b5804e/0x1b58052; the server has no time scale, so 1/step). An attached entity (the call's flag, r8b) copies its
// parent's (+0x288) velocity (0x1b0a520..0x1b0a533), zero without a parent (0x1b0a53f). Parents are made before their
// children, so a made parent is measured first; a parent the host holds tells no velocity here, so such a child measures
// its own steps. Measured once per frame at the end of Set.Step, after the movers, follow and the frame's Moves.
func (s *Set) measure() {
	step := float64(s.cfg.FrameMS) / 1000
	for _, e := range s.list {
		if e.gone {
			continue
		}
		if !e.measured {
			e.prev, e.measured = e.Position, true
		}
		if parent := s.attachedTo(e); parent != nil {
			e.velocity = parent.velocity
		} else {
			e.velocity = expr.Vec3{
				X: expr.F32((e.Position.X - e.prev.X) / step),
				Y: expr.F32((e.Position.Y - e.prev.Y) / step),
				Z: expr.F32((e.Position.Z - e.prev.Z) / step),
			}
		}
		e.prev = e.Position
	}
}

// attachedTo is the made parent an entity follows (follow), nil for a free entity, a body that moves by its mover or one
// whose parent is not a made entity.
func (s *Set) attachedTo(e *Entity) *Entity {
	if e.child == nil || e.mover != nil {
		return nil
	}
	return s.byID[e.child.parent]
}

// Velocity is a made entity's velocity as STUConfigVarGetEntitySurfaceVelocityVector answers it (measure); false for an entity that is none.
func (s *Set) Velocity(entity uint32) (expr.Vec3, bool) {
	if e := s.byID[entity]; e != nil {
		return e.velocity, true
	}
	return expr.Vec3{}, false
}

// Facing implements driver.Made: a made entity's yaw in radians about +Y; false for an entity the set does not have.
func (s *Set) Facing(entity uint32) (float64, bool) {
	if e := s.byID[entity]; e != nil {
		return e.Yaw, true
	}
	return 0, false
}

// CarryFor says the entity is in flight and only these clients' records name it. Any other client (one without the thrower's statescript at the throw,
// or one that joins during the flight) holds an unnamed component 50 inert and would keep the entity where its create put it (0xD6FC80), so it gets the
// create at the stop (Landed), where it then is. The volley state a record needs is over by then (projectiles.bindOwner): a late record cannot name it.
func (s *Set) CarryFor(entity uint32, slots []int) {
	if e := s.byID[entity]; e != nil {
		e.carriedFor = map[int]bool{}
		for _, slot := range slots {
			e.carriedFor[slot] = true
		}
	}
}

// Landed ends CarryFor: every client gets the entity from now on.
func (s *Set) Landed(entity uint32) {
	if e := s.byID[entity]; e != nil {
		e.carriedFor = nil
	}
}

// Axis is the entity's forward (row 2 of its transform) or left (row 0) axis, of its whole rotation; false for an entity the set does not hold.
func (s *Set) Axis(entity uint32, forward bool) (expr.Vec3, bool) {
	e := s.byID[entity]
	if e == nil {
		return expr.Vec3{}, false
	}
	if forward {
		return rotationAxis(e.Rotation(), 2), true
	}
	return rotationAxis(e.Rotation(), 0), true
}

// YawDegrees implements driver.MadeAngles: STUConfigVarGetEntityYaw of a made entity (CODE 0xcf3510 -> 0xd23300: the transform forward
// as atan2f(x, z) * 57.29578), float32 degrees in (-180, 180]; false for an entity the set does not hold.
func (s *Set) YawDegrees(entity uint32) (float64, bool) {
	yaw, ok := s.Facing(entity)
	if !ok {
		return 0, false
	}
	return yawDegrees(yaw), true
}

// PitchDegrees implements driver.MadeAngles: STUConfigVarGetEntityPitch of a made entity (0xd1c220 with no view component: row 2's y of
// the world rotation through the client's asin, rotationPitch); false for an entity the set does not hold.
func (s *Set) PitchDegrees(entity uint32) (float64, bool) {
	if e := s.held(entity); e != nil {
		return rotationPitch(e.Rotation()), true
	}
	return 0, false
}

// yawDegrees is a yaw in radians as STUConfigVarGetEntityYaw gives it: float32 degrees in (-180, 180].
func yawDegrees(yaw float64) float64 {
	if d := expr.F32(math.Atan2(math.Sin(yaw), math.Cos(yaw)) * 180 / math.Pi); d > -180 {
		return d
	}
	return 180
}

// nextID is the next id of the range that no living entity holds.
func (s *Set) nextID() uint32 {
	for range Span {
		id := First + s.next%Span
		s.next++
		if s.byID[id] == nil {
			return id
		}
	}
	return First + s.next%Span
}

// MakeEntity implements nodes.EntityMaker: the entity of the definition, made now and run from this frame. False when
// the data has no such definition (noted once).
func (s *Set) MakeEntity(m nodes.Making) (uint32, bool) {
	if m.Definition == 0 && (m.RosterEntry != 0 || m.HeroBundle != 0) {
		host, ok := s.cfg.Host.(RosterHost)
		if ok {
			m, ok = host.RosterMaking(m)
		}
		if !ok {
			s.warn.Once(fmt.Sprintf("roster%X/%X", m.RosterEntry, m.HeroBundle), "[entities] roster entry %016X (bundle %016X): no active ecology names it: none made", m.RosterEntry, m.HeroBundle)
			return 0, false
		}
	}
	record, ok := s.cfg.Graphs.Definition(m.Definition)
	if !ok {
		s.warn.Once(fmt.Sprintf("entity%X", m.Definition), "[entities] entity %016X is not in the data: none made", m.Definition)
		return 0, false
	}
	if s.making >= MaxNesting {
		s.warn.Once(fmt.Sprintf("nest%X", m.Definition), "[entities] entity %016X is made %d deep: none made", m.Definition, s.making+1)
		return 0, false
	}
	if m.NoClobber && s.petsFull(m, record) {
		s.logf("[entities] %016X is not made: its master keeps as many as its pet component allows and its maker does not clobber", m.Definition)
		return 0, false
	}
	id := m.AssignedID
	if id == 0 {
		id = s.nextID()
	} else if s.byID[id] != nil || slices.ContainsFunc(s.leaving, func(e *Entity) bool { return e.ID == id }) {
		return 0, false
	}
	s.making++
	defer func() { s.making-- }()
	e := &Entity{
		ID: id, Definition: m.Definition, Record: record, Maker: m.Maker, Master: m.Maker, Hero: s.cfg.Hero,
		Position: m.Position, Keeper: m.Keeper, Made: s.frame, set: s, unshown: m.Unshown, stateHeld: m.Held, Pawn: s.pawning,
	}
	e.skinTheme = m.SkinTheme
	e.SpawnJob, e.HasSpawnJob = m.SpawnJob, m.HasSpawnJob
	e.added, e.controllerAdded = m.Graphs, m.ControllerGraphs
	e.AIDifficulty = m.Difficulty
	if e.AIDifficulty == 0 {
		if maker := s.byID[m.Maker]; maker != nil {
			e.AIDifficulty = maker.AIDifficulty
		} else {
			e.AIDifficulty = s.cfg.Difficulty
		}
	}
	profileDefinition := m.Definition
	if m.Controller != 0 {
		profileDefinition = m.Controller
	}
	if e.AIDifficulty != 0 {
		values, err := s.cfg.Graphs.AIDifficultyProfile(profileDefinition, e.AIDifficulty)
		if err != nil {
			s.warn.Once("ai-profile"+err.Error(), "[entities] %v; the graph's AI defaults remain", err)
		} else {
			e.aiValues = values
		}
	}
	s.pawning = 0
	if master, ok := s.masterOf(m.Maker); ok {
		e.Master, e.Hero = master.id, master.hero
	}
	if expr.ValidEntity(m.PetMaster) {
		e.Master = m.PetMaster
		if maker := s.byID[m.Maker]; maker != nil {
			e.Hero = maker.Hero
		}
	}
	if body, isBody := s.cfg.Graphs.Bodies()[m.Definition]; isBody && !m.Plain && (!body.NPC || s.bodyHosted()) {
		// an NPC body made by a graph is a body pet too where the host steps bodies (B.O.B. 003:25C3, hero 0x21D: his graph
		// 0x1537 moves him by his mover); a host that steps none keeps it a plain entity, shown with the others
		e.Body = true
		if body.Hero != 0 {
			e.Hero = body.Hero
		} else if s.cfg.BodyHero != nil {
			if hero := s.cfg.BodyHero(m.Definition); hero != 0 {
				e.Hero = hero // a copy of a hero's body is that hero's: its graphs read its rulesets and animations (from main)
			}
		}
	}
	e.Yaw = s.yawOf(m)
	if m.Fall > 0 {
		e.fallScale, e.fallFrame = m.Fall, s.frame
		e.fallLift = restLift(record)
	}
	if m.HasTeam {
		e.team, e.teamGiven = m.Team, true
	}
	if (m.InheritTeam || expr.ValidEntity(m.PetMaster)) && !m.HasTeam {
		e.inherited, e.inherits = s.makersTeam(m.Maker, e.Master)
	}
	if m.HasUp {
		if n := math.Sqrt(m.Up.X*m.Up.X + m.Up.Y*m.Up.Y + m.Up.Z*m.Up.Z); n > 1e-6 {
			e.Up, e.HasUp = [3]float64{m.Up.X / n, m.Up.Y / n, m.Up.Z / n}, true
		}
	}
	if host, ok := s.cfg.Host.(BodyHost); ok && e.Body {
		e.mover = host.Mover(e)
	}
	if s.cfg.SchemaPools && e.takesPools() {
		if p, has := pools.Of(s.cfg.Graphs, record.Graphs); has {
			e.Pools, e.HasPools = [3]float64{p.Health, p.Armour, p.Shields}, true
			e.now = e.Pools
		}
	}
	if !m.NoClobber {
		s.keepPets(e)
	}
	s.list, s.living = append(s.list, e), nil
	s.byID[e.ID] = e
	s.version++
	s.adopt(e, m)
	e.ai = s.newAI(e)
	if e.ai != nil {
		e.fireButtons = FireButtons(e.Record)
	}
	if err := e.start(); err != nil {
		s.warn.Once("start"+err.Error(), "[entities] entity %016X's statescript: %v", m.Definition, err)
		e.comp, e.script = nil, nil
	}
	if m.Script != nil {
		e.runScript(m)
	}
	controller := record.Controller
	if m.Controller != 0 {
		controller = m.Controller
	}
	if controller != 0 {
		s.makeController(e, controller)
	}
	if !e.unshown { // a projectile's entity is made at every shot: no line for it
		s.logf("[entities] %08X made entity %04X as %08X at (%.2f, %.2f, %.2f)", m.Maker, m.Definition&0xFFFF, e.ID,
			e.Position.X, e.Position.Y, e.Position.Z)
	}
	return e.ID, true
}

type master struct {
	id   uint32
	hero uint64
}

// masterOf is whose pet an entity a maker makes is: a made entity's master, or the host's answer for the maker.
func (s *Set) masterOf(maker uint32) (master, bool) {
	if e := s.byID[maker]; e != nil {
		return master{e.Master, e.Hero}, true
	}
	if s.cfg.Host != nil {
		if id, hero, ok := s.cfg.Host.Master(maker); ok {
			return master{id, hero}, true
		}
	}
	return master{}, false
}

// yawOf is the way an entity faces: the node's direction on the ground, else the maker's.
func (s *Set) yawOf(m nodes.Making) float64 {
	if f := m.Facing; m.HasFacing && (f.X != 0 || f.Z != 0) {
		return math.Atan2(f.X, f.Z)
	}
	if e := s.byID[m.Maker]; e != nil {
		return e.Yaw
	}
	if s.cfg.Host != nil {
		if _, yaw, ok := s.cfg.Host.Place(m.Maker); ok {
			return yaw
		}
	}
	return 0
}

// ReleaseEntity implements nodes.EntityMaker: the state that kept the entity ended.
func (s *Set) ReleaseEntity(maker, entity uint32) {
	if e := s.byID[entity]; e != nil && e.Keeper != nil {
		s.remove(e, "its state ended")
	}
}

// StartPetScripts makes the pet's pending PlayScript initialization visible
// before the keeper's end plugs read its state.
func (s *Set) StartPetScripts(entity uint32) {
	if e := s.Get(entity); e != nil && e.Keeper != nil && e.comp != nil {
		e.comp.StartLaunched()
	}
}

// DestroyEntity implements nodes.EntityDestroyer: a made entity goes; any other is left alone.
func (s *Set) DestroyEntity(owner, entity uint32) {
	if e := s.byID[entity]; e != nil {
		s.remove(e, fmt.Sprintf("%08X destroyed it", owner))
	}
}

// Died starts the last moments of a dead entity (its pools are empty): its graphs read it dead (deadVar).
func (s *Set) Died(entity uint32) {
	if e := s.byID[entity]; e != nil && !e.died {
		e.died, e.diedAt = true, s.frame
		e.takenByGraphs = e.Body && e.comp != nil && GraphsTakeItAway(e.comp)
		if e.comp != nil && !s.cfg.SchemaPools {
			e.comp.Set(deadVar, true)
		}
		s.logf("[entities] %s died", e.Name())
		eventlog.MadeDied(e.ID, e.Definition)
	}
}

// Placed reports whether a graph has moved the entity since it was made (Teleport, Slide): its place is the graph's, whatever a
// flight that carried it says afterwards. Symmetra's turret thrown onto her entrance is teleported to the exit while its flight
// still runs; the flight reads the move (TakeDisplaced) and stops driving it, and its stick or stop a tick later put it back on
// the entrance when it asked only Displaced.
func (e *Entity) Placed() bool { return e.placed || e.Displaced }

// TakeDisplaced tells whether a graph moved the entity since the last call, and clears it.
func (s *Set) TakeDisplaced(entity uint32) bool {
	e := s.byID[entity]
	return e != nil && e.Displaced
}

// Put puts a made entity at a place, turned to yaw (radians about +Y): a mission's vehicle on its way.
func (s *Set) Put(entity uint32, to expr.Vec3, yaw float64) {
	if e := s.byID[entity]; e != nil {
		e.Position, e.Yaw = to, yaw
	}
}

// Move puts an entity at a place: a projectile's entity follows its flight.
func (s *Set) Move(entity uint32, at expr.Vec3) {
	if e := s.byID[entity]; e != nil {
		e.Position = at
		if c := e.child; c != nil && c.framed { // a rider put somewhere stays at that place in its object's frame
			if f, ok := s.parentFrame(c.parent); ok {
				c.offset = f.ToLocal(at)
			}
		}
	}
}

// StandOn turns an entity to stand on a surface: its up axis along the surface's normal (Rotation); a level surface turns it
// about +Y only, no normal (zero) leaves its turn as it is.
func (s *Set) StandOn(entity uint32, normal [3]float64) {
	e := s.byID[entity]
	n := math.Sqrt(normal[0]*normal[0] + normal[1]*normal[1] + normal[2]*normal[2])
	if e == nil || n < 1e-6 {
		return
	}
	if normal[1]/n > 0.9999 {
		e.HasUp = false
		return
	}
	e.Up, e.HasUp = [3]float64{normal[0] / n, normal[1] / n, normal[2] / n}, true
}

// Aim turns an entity to face a direction, pitched: its yaw that way and its up axis square to it in the vertical plane
// (Rotation's onSurface then gives the direction as its forward). A straight up or down direction keeps its yaw, upright.
func (s *Set) Aim(entity uint32, dir [3]float64) {
	e := s.byID[entity]
	n := math.Sqrt(dir[0]*dir[0] + dir[1]*dir[1] + dir[2]*dir[2])
	if e == nil || n < 1e-6 {
		return
	}
	d := [3]float64{dir[0] / n, dir[1] / n, dir[2] / n}
	if math.Abs(d[1]) > 0.9999 {
		return
	}
	e.Yaw = math.Atan2(d[0], d[2])
	s.StandOn(entity, [3]float64{-d[1] * d[0], 1 - d[1]*d[1], -d[1] * d[2]})
}

// Unshown says whether the clients are told nothing of the entity (nodes.Making.Unshown, until Reveal).
func (e *Entity) Unshown() bool { return e.unshown }

// Reveal has an unshown entity (nodes.Making.Unshown) shown from now on: Show sends its create, where it is then, at the next
// pass. One already shown is left as it is.
func (s *Set) Reveal(entity uint32) {
	e := s.byID[entity]
	if e == nil || !e.unshown {
		return
	}
	e.unshown = false
	s.logf("[entities] %08X's entity %04X (%08X) is shown at (%.2f, %.2f, %.2f)", e.Maker, e.Definition&0xFFFF, e.ID,
		e.Position.X, e.Position.Y, e.Position.Z)
}

// Send gives a made entity's graphs a game message; false when it is not one of the set's or runs none.
func (s *Set) Send(entity uint32, message uint64, params *runtime.Params, sender uint32) bool {
	e := s.byID[entity]
	if e == nil || e.comp == nil {
		return false
	}
	e.comp.SendMessage(message, params, sender)
	return true
}

// EndAfter has an entity go when frames more frames have run its graphs (0: at the next Step's end).
func (s *Set) EndAfter(entity uint32, frames int) {
	if e := s.byID[entity]; e != nil {
		e.endAt = s.frame + max(frames, 0)
		if e.endAt == 0 {
			e.endAt = 1
		}
	}
}

// deadTimeField is the health component field that holds how long a dead entity stays before the engine takes it away:
// 7.5 on every definition with a health component but Torbjorn's turret 0x28B7 (5) and the gunship 0x1FDA (7). The client
// has no reader of it (data +0x5C: the getter 0x5c4f60's six callers read +0x08/+0x20/+0x30/+0x40/+0x50/+0x58/+0x62,
// 0xbcc8b0 copies +0x60/+0x61), so it is the server's; INFERRED as the dead time: the turret, the one pet tuned off the
// default, is the one deployable no graph removes after its death (1688 n0 #478 -> n2/n3 only), while the sentry's 0x157F
// and the gunship's 0x11E0 remove themselves sooner.
const deadTimeField = stuname.M_deathCleanupTime

// DeadTime is how long, in seconds, a dead entity of the definition stays when no graph removes it: its health
// component's deadTimeField when its look can show it dead (PlaysDead), else DeadSeconds.
//
// A wreck stays only where the client draws one. Nothing in the client hides a dead entity's model by itself: the death edge
// 0x7f59c0 plays one effect (0x5c67c0: m_deathEffect, null on every made entity, else the default of an STUHealthEffectsComponent no made
// entity has) and the pet graph 0x33's death branch (n27 -> n19 -> n17 0x510 -> n22 0x531) is particles and sound. So an
// entity whose blend set has no dead clip (p110_deadsweep census, 56 made definitions with a health component: Junkrat's
// trap 0x103A has no set at all, Sigma's barrier 0x2D25, Brigitte's 0x2284, Orisa's 0x14A1, the mines 0x00AE/0x0F9B/0x2578,
// the teleporter 0x26F2/0x272D ...) stood intact for its 7.5 s once DeadTime governed it, and keeps the old DeadSeconds; the
// turret (set 0x996, clip 0x0A0...0EAC, its break) and the mover bodies whose base tree plays a dead clip (the mission
// enemies, Ashe's B.O.B. 0x25C3) keep their DeadTime.
func DeadTime(store *graph.Store, record graph.Entity) float64 {
	if !PlaysDead(store, record.GUID) {
		return DeadSeconds
	}
	if v := record.ComponentField(healthClass, deadTimeField); v != nil {
		if secs := data.Float(v); secs > 0 {
			return secs
		}
	}
	return DeadSeconds
}

// BodyDeadTime is how long a dead made body stays when its graphs do not take it away (GraphsTakeItAway): its health
// component's deadTimeField whether or not its blend set has a dead clip. A STAND-IN (INFERRED, deadTimeField). The Archives
// enemies (0x184A, 0x1842, 0x187E, 7.5 s each) are hero bodies with a ragdoll and no dead clip, and the retail recording shows
// them lying where they fell (archives-uprising-retail-census.md, rows 09 and 14); their own graph 0x0E62 takes them away 8 s
// after the death (n7 -> n6), or 4 s while the master's #14603 is at least 9 (n88 -> n89 -> n6), so the dead time does not
// govern them. HYPOTHESIS: the client ragdolls them from the death itself, as it does a hero; refuted by a live body that
// stands intact until it goes.
func BodyDeadTime(store *graph.Store, record graph.Entity) float64 {
	if v := record.ComponentField(healthClass, deadTimeField); v != nil {
		if secs := data.Float(v); secs > 0 {
			return secs
		}
	}
	return DeadTime(store, record)
}

// GraphsTakeItAway reports whether a graph running on the component takes its own entity away: it holds a DestroyEntity
// (STUStatescriptActionDestroyEntity) whose m_entity is the owner (STUConfigVarGetOwner). DATA: every mission unit's body runs
// 0x0E62, whose death branch destroys the owner (n6) and then the owner's controller (n92); a hero body a mission's wave made
// runs 0x0D1D (played by 0x0D1C n12), which destroys the owner's possessor (n13) and then the owner (n12) 8 s after its 0x3E
// (n17 -> n14 -> n15) when it carries tag 0x100 or 0x369 (Bastion's and Orisa's own tags). A dead body whose graphs hold one
// stays until they carry it out; the dead time is the stand-in for a body whose graphs hold none.
func GraphsTakeItAway(comp *runtime.Component) bool {
	for _, inst := range comp.Instances() {
		for _, n := range inst.Graph.Nodes {
			if n.Class == "STUStatescriptActionDestroyEntity" && data.Obj(n.Fields["m_entity"])["$"] == "STUConfigVarGetOwner" {
				return true
			}
		}
	}
	return false
}

// deadFor is how long the entity stays once dead.
func (e *Entity) deadFor() float64 {
	if e.Body {
		return BodyDeadTime(e.set.cfg.Graphs, e.Record)
	}
	return DeadTime(e.set.cfg.Graphs, e.Record)
}

// PlaysDead reports whether the client shows a dead entity of the definition as dead by its animation: the base tree of its
// model's blend set plays a clip when parameter 0x8A holds the dead category (animset.Set.DeadClip). The aim updater's getter
// 0xc15ba0 answers that category for 0x8A from the pose's Dead (world.AimPose, match.madeAimPose), the biped getter 0xC131C0
// answers 0x8A from the character's +0x1A0 (c133e6), which a body's dead movement flag 0x2000 sets (INFERRED: writer not
// traced).
func PlaysDead(store *graph.Store, definition uint64) bool {
	if store == nil {
		return false
	}
	_, ok := store.BlendSet(store.ModelBlendSet(definition)).DeadClip()
	return ok
}

// petMostField is the field of a definition's pet component that holds how many of it one master keeps at once (a
// turret's 3, 0x2658; 1 for most made entities); read from the install's STUPetComponent at load (graph.Body
// ComponentFields), as main's data/pet_limits_174.json is made from.
const petMostField = stuname.M_maxNumPetsThisType

// MostPets is how many entities of the definition one master keeps at once (its STUPetComponent's m_maxNumPetsThisType); false for a
// definition with no pet component or a limit of 0.
func MostPets(record graph.Entity) (int, bool) {
	v := record.ComponentField(petClass, petMostField)
	if v == nil {
		return 0, false
	}
	most := data.Int(v)
	return most, most > 0
}

// keepPets makes room for a new pet whose maker clobbers (nodes.Making.NoClobber clear: m_clobberOldestPet, m_clobberOldestPetThisType):
// the oldest living ones of its definition and master go while the master keeps as many as its definition's pet component
// allows (MostPets). A maker that does not clobber makes none at the limit (petsFull).
func (s *Set) keepPets(e *Entity) {
	if e.Master == 0 || e.Body {
		return
	}
	most, ok := MostPets(e.Record)
	if !ok {
		return
	}
	var kept []*Entity // oldest first: the list is in the order they were made
	for _, x := range s.list {
		if x.Definition == e.Definition && x.Master == e.Master && !x.died && !x.gone {
			kept = append(kept, x)
		}
	}
	for _, x := range kept[:max(0, len(kept)-most+1)] {
		why := fmt.Sprintf("its master keeps %d at most", most)
		if !diesAsCombatEvent(x) {
			// rt2: a pet without the deployable flag (Brigitte's barrier 0x2284: m_deathGeneratesCombatEvent 0) is replaced silently, as
			// before dd1; dying would play its destroy on the clients when her graph remakes it after a break (0x0EE3)
			s.remove(x, why)
			continue
		}
		s.destroy(x, why)
	}
}

// petsFull reports whether the master a making gives its entity keeps as many living pets of the definition as the
// definition's pet component allows (MostPets): a maker that does not clobber (nodes.Making.NoClobber) makes none then.
// INFERRED: no field says what a non-clobbering maker does at the limit; that the limit refuses the new pet, rather than
// letting the master keep more, is read from the limit's name (m_maxNumPetsThisType). The master is the one MakeEntity
// gives: the maker's master, else the maker, or the Pet state's m_master; a body pet is left to its own rules.
func (s *Set) petsFull(m nodes.Making, record graph.Entity) bool {
	most, ok := MostPets(record)
	if !ok {
		return false
	}
	if body, isBody := s.cfg.Graphs.Bodies()[m.Definition]; isBody && !m.Plain && (!body.NPC || s.bodyHosted()) {
		return false
	}
	master := m.Maker
	if mm, ok := s.masterOf(m.Maker); ok {
		master = mm.id
	}
	if expr.ValidEntity(m.PetMaster) {
		master = m.PetMaster
	}
	if master == 0 {
		return false
	}
	kept := 0
	for _, x := range s.list {
		if x.Definition == m.Definition && x.Master == master && !x.died && !x.gone {
			kept++
		}
	}
	return kept >= most
}

// IsPet reports whether a definition has a pet component (STUPetComponent). Its fields are a keep limit (m_maxNumPetsThisType), an
// enum (m_petMasterView) and six flags (m_petCountsTowardsStats, m_petCountsForCharacterBodyStats, m_petCountsAsNotPetForStats, m_deathGeneratesCombatEvent, m_disableInstigatorOverride, m_useMasterCollisionGroup): no life, so a
// pet has no engine life of LifeSeconds; it goes by its graphs, its keep limit, its master, .
func IsPet(record graph.Entity) bool { return record.ComponentFields[petClass] != nil }

// petDeathEventField is the pet component flag m_deathGeneratesCombatEvent (STUPetComponent +0x23, console build registration
// 0xC373CD): by its name, the pet's death is a combat event. DATA: set on every hero ability deployable of the install
// (Junkrat's mine 0x0F9B and trap 0x103A, Widowmaker's venom mine 0x00AE, Torbjorn's turret 0x28B7, Symmetra's sentries
// 0x2658 and pads 0x26F2/0x272D, B.O.B. 0x25C3) and clear on the walls, barriers and dragons (Mei 0x090B/0x3D10, Orisa
// 0x14A1, Brigitte 0x2284, 0x02BA). The engine ends such a pet as a killed one (destroy: it dies and its graphs play its
// going), any other by taking it away at once. INFERRED from the name: no client reader of +0x23 is found.
const petDeathEventField = stuname.M_deathGeneratesCombatEvent

// diesAsCombatEvent reports whether an entity's pet component sets petDeathEventField.
func diesAsCombatEvent(e *Entity) bool {
	v := e.Record.ComponentField(petClass, petDeathEventField)
	return v != nil && data.Int(v) != 0
}

// NamedPetElimination reports whether the client can show the pet and its master in an elimination notice.
func (e *Entity) NamedPetElimination() bool {
	return expr.ValidEntity(e.Master) && diesAsCombatEvent(e) && data.GUID(e.Record.ComponentField(petClass, "m_displayName")) != 0
}

// swapped reports whether an entity is a pet (IsPet) of a hero its master no longer plays. No field names a pet's end on
// its master's change of hero (console registrations searched: Swap, ChangeHero, HeroChange, OnHeroChange, HeroSwap; none
// on a pet, m_respawnOnHeroChange is StateHero's); that every pet of the former hero goes is
// INFERRED from the one observation there is, a player's report that the dragons 0x02BA go (their pet flags are those of
// the walls and barriers), and from a pet's master being the hero's player. The master also plays the hero of a body it
// controls (Echo's Duplicate copy, issue 243): the copy's pets stand while it drives the copy and go when the controls come
// back.
func (s *Set) swapped(e *Entity) bool {
	if s.cfg.Host == nil || e.Body || e.Master == 0 || e.Hero == 0 || !IsPet(e.Record) {
		return false
	}
	_, hero, ok := s.cfg.Host.Master(e.Master)
	return ok && hero != 0 && hero != e.Hero && !s.controlsBodyOf(e.Master, e.Hero)
}

// controlsBodyOf reports whether the master controls a made body of the hero that is its own (its Master, Config.Controllers).
func (s *Set) controlsBodyOf(master uint32, hero uint64) bool {
	if s.cfg.Controllers == nil {
		return false
	}
	for _, b := range s.list {
		if b.Body && b.Master == master && b.Hero == hero {
			if c, known := s.cfg.Controllers(b.ID); known && c == master {
				return true
			}
		}
	}
	return false
}

// destroy ends an entity the way a destroyed one ends: one with graphs dies (Died: they read deadVar, #478, and the
// deployables' own graphs play their destroy effect and remove themselves: Symmetra's sentry 0x157F n0 onTrue -> n11
// effect 0x468 -> n65 Wait 0.05 -> n10 "Remove an entity"); the host takes its pools to nothing (Doomed), which the
// clients read as its death. DeadTime ends one whose graphs do not remove it. One with no graphs goes at once.
func (s *Set) destroy(e *Entity, why string) {
	if e.gone || e.died {
		return
	}
	if e.comp == nil || e.Body {
		s.remove(e, why)
		return
	}
	e.doomed = why
	s.logf("[entities] %s is destroyed: %s", e.Name(), why)
	s.Died(e.ID)
}

// remove takes an entity out of the world at once: its graphs stop, and Show tells the clients.
func (s *Set) remove(e *Entity, why string) {
	if e.gone {
		return
	}
	e.gone, e.goneFrame = true, s.frame
	delete(s.byID, e.ID)
	s.version++
	s.list, s.living = slices.DeleteFunc(s.list, func(x *Entity) bool { return x == e }), nil
	s.leaving = append(s.leaving, e)
	if e.script != nil {
		e.script.Retire()
	}
	if !e.unshown {
		s.logf("[entities] %s went: %s", e.Name(), why)
	}
	eventlog.MadeGone(e.ID, e.Definition, why)
	for _, c := range s.Entities() {
		if c.Pawn == e.ID {
			s.remove(c, "its pawn went")
		}
	}
}

// bodyHosted reports whether the set's host steps body pets (a BodyHost).
func (s *Set) bodyHosted() bool {
	_, ok := s.cfg.Host.(BodyHost)
	return ok
}

// makeController makes the AI controller the pawn's definition names (m_defaultController), as the bots' controllers are made
// (match/botai.go): an entity of its own at the pawn, whose graphs (B.O.B.'s 153A) read the pawn as STUConfigVarGetPrimaryPossessedEntity. The clients
// are sent its create and then its possession slots naming the pawn (possessionComponent, by an update: tellPossession), as a player's entity names its body:
// the stock client reads a made pawn's controller in client-only nodes (Torbjorn's turret 1688 n97/n95, the targeting beam:
// STUConfigVarGetAITarget(STUConfigVarGetEntityController(self)), the fire target in the controller's component 70), and its weapon aim system takes the aim
// of a pawn whose controller has component 70 from the pawn's movement state (the C++ server's docs/ training-bots.md 15.2 item 2), so a
// pawn whose controller the client never had aimed nowhere (ta2, 2026-11-01: the turret's head never turned).
func (s *Set) makeController(pawn *Entity, definition uint64) {
	s.pawning = pawn.ID // taken by the entity MakeEntity builds, before its graphs start
	id, ok := s.MakeEntity(nodes.Making{Definition: definition, Maker: pawn.ID, Position: pawn.Position, Difficulty: pawn.AIDifficulty,
		Graphs: pawn.controllerAdded})
	s.pawning = 0
	if ok {
		s.byID[id].scriptServerOnly = pawn.Body
		s.logf("[entities] %s's controller %04X is %08X", pawn.Name(), definition&0xFFFF, id)
	}
}

// SkinTheme is the skin theme the creating graph's m_aiSkinTheme gave the entity (nodes.Making.SkinTheme: 0x0D1C's OR14s and
// Bastions); 0 for none. Its create carries it over the master's, as a body's or a plain entity's.
func (e *Entity) SkinTheme() uint32 { return e.skinTheme }

// ScriptServerOnly reports a controller whose entity the clients have and whose graphs they do not (makeController). The client
// needs the entity: 0xE54 n42 picks a body's animation category by IsEntityAIBot(GetEntityController(self)), and the weapon aim
// reads the controller's fire control. It must not run D80 and E5C: 0xE5E on the client reads the controller's #10147, which
// D80 holds true for the unit's life, and hides the model (MEASURED live 2026-11-09). That retail did the same is INFERRED.
func (e *Entity) ScriptServerOnly() bool { return e.scriptServerOnly }

// Clear takes every entity away.
func (s *Set) Clear() {
	for _, e := range s.Entities() {
		s.remove(e, "the set was cleared")
	}
}

// Step runs every entity's graphs up to command frame frame, then takes away the ones whose time is over.
func (s *Set) Step(frame int) {
	if !s.stepped {
		s.stepped = true
		s.rebase(frame)
	}
	if frame > s.frame {
		s.frame = frame
	}
	host, hosted := s.cfg.Host.(BodyHost)
	s.follow()
	s.fall()
	for _, e := range s.Entities() {
		if e.gone {
			continue
		}
		moves := hosted && e.mover != nil && (!e.died || e.mover.Airborne() && s.cfg.Graphs.Bodies()[e.Definition].NPC)
		if moves {
			before := s.bodyMovement(e)
			if !e.Driven {
				host.MoveBody(e, s.frame)
			}
			e.tracked, e.movement = before, s.bodyMovement(e)
			at := e.mover.Position
			e.Position = expr.Vec3{X: expr.F32(at[0]), Y: expr.F32(at[1]), Z: expr.F32(at[2])}
			e.Yaw = float64(e.mover.Yaw) * 2 * math.Pi / 65536 // a full turn is 65536
			if e.script != nil && !e.Driven {
				// its graphs read where the body is now (STUConfigVarGetEntityPosition, STUConfigVarGetEntityBasePosition), as a player's body's do from each
				// command (driver.Command.Position): B.O.B.'s charge (0x1537 n200/n203/n202) ends as stuck when two reads
				// 0.032 s apart are under 0.05 m apart, which a place held from the frame it was made always is
				here := e.Position
				e.script.World.Origin = &here
				// The facing evaluator uses the body's view when one exists
				// (1.74 D18780). The controller steps this view through MoveBody.
				view := driver.ViewVector(e.mover.Yaw, e.mover.Pitch)
				e.script.World.View = &view
				// and its TrackMovement reads its mover as a body's reads it from each command (driver.Command.Movement, Tracked)
				e.script.World.Movement, e.script.World.Tracked = e.movement, e.tracked
				if host, ok := s.cfg.Host.(BodyCollisionHost); ok {
					e.script.World.Collision = host.BodyCollision() // a Command brings it to a body a client drives; a TrackRay of an AI body needs it too (0xD7E n41)
				}
			}
		}
		if e.comp == nil {
			continue
		}
		if !e.Driven { // a driven one's mover and script run on its driver's commands
			if e.comp.Frame < s.frame {
				// Combat changes the pools between script frames: publish that health before the frame's conditions and
				// data-flow mappings read it (after upstream's pull request #79, Xref's change in `Set.Step`).
				if e.HasPools && !s.cfg.SchemaPools {
					e.tellHealth()
				}
				e.comp.RunFrame(s.frame, s.pawnEdges(e))
				e.script.Frame = s.frame
				e.script.ReportShots() // a volley's shots leave in their own frames, not all at its end
				if moves {
					e.script.World.Tracked = nil // past the frame the newest step is the frame's own, as after a body's command
				}
				if e.ai != nil {
					e.ai.Choose()
					s.engage(e)
					s.listen(e)
				}
			}
			if moves {
				host.TrackBody(e, s.frame)
			}
		}
		if e.Body {
			s.tellMaster(e)
		}
	}
	if !s.velOK || s.frame != s.velAt {
		s.measure()
		s.velAt, s.velOK = s.frame, true
	}
	for _, e := range s.Entities() {
		if why, ok := s.ended(e); ok {
			s.destroy(e, why)
			continue
		}
		if why, over := s.over(e); over {
			s.remove(e, why)
		}
	}
}

// rebase moves the frames of the entities made before the set's first step to that step's clock: a match makes its set before it
// has a tick (match.New at frame 0: the map entity, and the map objects' first makes in their first step, which runs ahead of the
// set's), and the live server's first tick is its time since it started (server.firstTick), so an entity's life counted from
// frame 0 was over in the first step (live 2026-11-21 17:38:36: the map entity 0039 and every Snowball Deathmatch pile 1732
// "went: its life is over" in the ms they were made). Their scripts run from their own frame to the step's, as any late step.
func (s *Set) rebase(frame int) {
	d := frame - s.frame
	if d <= 0 {
		return
	}
	for _, e := range slices.Concat(s.list, s.leaving) {
		e.Made += d
		if e.fallScale > 0 {
			e.fallFrame += d
		}
		if e.died {
			e.diedAt += d
		}
		if e.endAt != 0 {
			e.endAt += d
		}
		if e.gone {
			e.goneFrame += d
		}
	}
	s.frame = frame
}

// tellMaster delivers what a body pet's graphs sent to their owner to its master: the script keeps those messages until they are
// taken here.
func (s *Set) tellMaster(e *Entity) {
	messages := e.script.World.TakeMessages()
	if host := s.cfg.Host; host != nil {
		for _, m := range messages {
			host.Deliver(e.Master, m.ID, m.Params, e.ID)
		}
	}
}

// ended reports whether the engine ends a living entity as a killed one (destroy), and why: it is a pet whose death is a
// combat event (diesAsCombatEvent) of a master's former hero (swapped) or of a master who left: the leave ends the master's
// hero as a swap does (HYPOTHESIS, as the swap's rule), so it dies and its graphs play its going. Any other entity of a
// master who left, and any other pet of a former hero, is taken away at once (over; Gamayun's "entities go with their maker").
func (s *Set) ended(e *Entity) (string, bool) {
	switch {
	case e.gone || e.died || !diesAsCombatEvent(e):
		return "", false
	case s.cfg.Host != nil && !s.cfg.Host.Present(e.Master):
		if IsPet(e.Record) && !e.Body && e.Master != 0 && e.Hero != 0 {
			return "its master left", true
		}
		return "", false
	case s.swapped(e):
		return "its master changed hero", true
	}
	return "", false
}

// over reports whether an entity's time is over, and why.
func (s *Set) over(e *Entity) (string, bool) {
	host := s.cfg.Host
	switch {
	case e.gone:
		return "", false
	case host != nil && !host.Present(e.Master) && !e.died: // a dying one ends by its graphs or DeadTime
		return "its master left", true
	case s.swapped(e) && !diesAsCombatEvent(e):
		return "its master changed hero", true
	case e.Keeper != nil && (!e.Keeper.Active || e.Keeper.Inst.Stopped):
		return "its state ended", true
	case e.Keeper != nil && host != nil && !s.runs(e.Keeper.Inst.Comp):
		return "its maker's script stopped", true
	case e.endAt != 0 && s.frame >= e.endAt:
		return "it was ended", true
	case e.died && !e.takenByGraphs && float64(s.frame-e.diedAt)*float64(s.cfg.FrameMS) >= e.deadFor()*1000:
		return "it died", true
	case e.Keeper == nil && !e.stateHeld && !e.Body && e.Pawn == 0 && !IsPet(e.Record) && s.cfg.Life > 0 && s.frame-e.Made >= s.cfg.Life &&
		(s.cfg.Lasts == nil || !s.cfg.Lasts(e.Definition)):
		return "its life is over", true
	}
	return "", false
}

// runs reports whether a component is still run: a living made entity's, or one the host runs.
func (s *Set) runs(comp *runtime.Component) bool {
	for _, e := range s.list {
		if e.comp == comp {
			return true
		}
	}
	return s.cfg.Host.Runs(comp)
}

func (s *Set) logf(format string, args ...any) {
	if s.cfg.Log != nil {
		s.cfg.Log(format, args...)
	}
}

// Viewer is a client the entities are shown to.
type Viewer interface {
	observers.Viewer
	// Track notes that the client has the entity (seen: from an earlier frame); Untrack that it has it no more.
	Track(entity uint32, seen bool)
	Untrack(entity uint32)
}

// BackHolder is a viewer whose client takes an entity's create later than the others.
type BackHolder interface {
	HoldsBack(entity uint32) bool
}

// Watcher sends an entity's statescript to a client once its create arrived (observers.Observers).
type Watcher interface {
	Created(viewer observers.Viewer, other observers.Body, update *world.EntityUpdate)
}

// FrameHolder is a Watcher that knows whether a client has an entity's statescript, its first frame acknowledged
// (observers.Observers.Has).
type FrameHolder interface {
	Has(viewer observers.Viewer, body uint32) bool
}

// Show brings every viewer that is ready up to date with the entities that are no bodies: it creates the ones its client lacks
// (their statescript follows through watch; nil: none does) and destroys the ones that went. An entity counts as seen by a client
// from the pass after the one that created it. Body pets have ShowBodies.
func (s *Set) Show(viewers []Viewer, watch Watcher) {
	s.show(viewers, watch, false)
	s.sendWords(viewers)
}

// ShowBodies is Show for the body pets. It is called ahead of the players' frames, which name a pet (the variable its master keeps
// it in, the possession): the client must have its create by then.
func (s *Set) ShowBodies(viewers []Viewer, watch Watcher) { s.show(viewers, watch, true) }

// show is the pass of Show (bodies false) and of ShowBodies (bodies true).
func (s *Set) show(viewers []Viewer, watch Watcher, bodies bool) {
	for _, viewer := range viewers {
		has := s.views[viewer.Slot()]
		if has == nil {
			has = map[uint32]bool{}
			s.views[viewer.Slot()] = has
		}
		for _, e := range s.leaving {
			if e.Body != bodies {
				continue
			}
			if _, shown := has[e.ID]; shown {
				delete(has, e.ID)
				delete(s.told[viewer.Slot()], e.ID)
				viewer.Untrack(e.ID)
				destroy := world.NewEntityUpdate(e.ID)
				destroy.Op = world.OpDestroy
				viewer.Queue(destroy)
			}
		}
		if !viewer.Ready() {
			continue
		}
		for _, e := range s.list {
			if e.Body != bodies || e.unshown {
				continue
			}
			seen, shown := has[e.ID]
			if !shown && e.carriedFor != nil && !e.carriedFor[viewer.Slot()] {
				continue // no record names it to this client, so nothing would carry it: its create waits for the stop (CarryFor)
			}
			if back, ok := viewer.(BackHolder); ok && !shown && back.HoldsBack(e.ID) {
				continue
			}
			switch {
			case !shown:
				create := world.NewEntityUpdate(e.ID)
				create.Op = world.OpCreate
				create.Build = e.Create
				if e.script != nil && watch != nil && !e.scriptServerOnly {
					watch.Created(viewer, e, create)
				}
				has[e.ID] = false
				delete(s.told[viewer.Slot()], e.ID)
				viewer.Track(e.ID, false)
				viewer.Queue(create)
			case !seen:
				has[e.ID] = true
				viewer.Track(e.ID, true)
			}
			s.tellPossession(viewer, has, e, watch)
		}
	}
	s.leaving = slices.DeleteFunc(s.leaving, func(e *Entity) bool { return e.Body == bodies })
}

// tellPossession sends a controller's possession slots (component 44, possessionComponent) to a client that has the controller
// and its pawn, by an update after the controller's create, once. The client sets the pawn's possessor (43, CODE 0x809D61) and
// files its possessor table (pawn -> controller, DB742151: the kill feed's victim through 0x0DEA #11866, a body's 0x0E5E and
// 0x0E54 through GetEntityController) only from 44's "after a field" listener (CODE 0x809850), which the update walker runs and
// a create does not (match.botCreates), and only when the primary slot changes (0x80987C): a create naming the pawn left both
// empty, and an update of the same slots after it would file nothing.
//
// It waits until the client has the pawn's first statescript frame (watch, a FrameHolder: acknowledged, so that a lost frame
// cannot come after it) when the pawn's statescript goes to clients. The client
// reads a full frame by making every instance first, which runs the client-only entries (CODE 0xA0EE10:
// ss_frame_create_instances, then ss_full_read_body 0xA0ECA0 reads each instance's states), and the 44's listener sets the
// pawn's possessor through comp43_set_possessor 0xBD45A0 -> comp_mark_changed 0x1B8ED40, which re-runs the states that
// subscribed to the pawn's component 43, last subscriber first, by their slot 28 (ss_state_post_hook 0x1B74F60). A unit's plate
// (0x0D24 n52 #4515 = GetPrimaryPossessorEntity(body), n36 #17476 = GetEntityName(#4515), a client-only entry) is made with
// the instance; 0x0D1D n6 STUStatescriptStateOverrideAIName ("OR14-NS" on m_onEntity = GetPrimaryPossessorEntity(GetOwner),
// slot 28 0x8E2EA0, console 0x774CA0) begins with the states after it and files its text on the controller's 92 (0x248BD00), on
// which GetEntityName's naming service reads it with no subscription (console 0x26D7CA0 asks 0x3A40D0 -> 0x248BF10). With the
// possessor already filed the plate takes the hero's name before the override is filed and keeps it; filed after the frame,
// GetPrimaryPossessorEntity (PC 0xCD1940, console 0x25FDBB0) has subscribed both to component 43, the override (subscribed
// last) is filed first, then the plate's #4515 changes and names the unit by it. INFERRED from that client code: the order the
// stock server kept is not known.
func (s *Set) tellPossession(viewer Viewer, has map[uint32]bool, e *Entity, watch Watcher) {
	c := e.possessionComponent()
	if c == nil || s.told[viewer.Slot()][e.ID] {
		return
	}
	if _, shown := has[e.ID]; !shown {
		return
	}
	if _, pawn := has[e.Pawn]; !pawn {
		return // the 44 that names it waits for the pawn's create
	}
	if pawn := s.byID[e.Pawn]; pawn != nil && pawn.script != nil && !pawn.scriptServerOnly {
		if frames, ok := watch.(FrameHolder); ok && !frames.Has(viewer, e.Pawn) {
			return // the 44 waits for the client to have the pawn's first statescript frame
		}
	}
	told := s.told[viewer.Slot()]
	if told == nil {
		told = map[uint32]bool{}
		s.told[viewer.Slot()] = told
	}
	told[e.ID] = true
	u := world.NewEntityUpdate(e.ID)
	u.Op = world.OpUpdate
	u.Build = func(origin int) (*world.Record, error) { return world.Update(origin, world.Components{*c}) }
	viewer.Queue(u)
}

// Promote counts every entity whose create went to a client in an earlier frame as seen by that client, before the
// tick's changes are sent: a pool that begins in the tick after the create then reaches the client as an update. Show
// does the same in its own pass, for a host that promotes nothing earlier.
func (s *Set) Promote(viewers []Viewer) {
	for _, viewer := range viewers {
		has := s.views[viewer.Slot()]
		for _, e := range s.list {
			if e.unshown {
				continue
			}
			if seen, shown := has[e.ID]; shown && !seen {
				has[e.ID] = true
				viewer.Track(e.ID, true)
			}
		}
	}
}

// FilterWord is the entity's filter word (component 26), which the entity filters' masks test: its team bit (the team index a
// graph gave it, TeamWorder, else its master's, when the host gives one) and, for a definition with a health component, the
// kind bits of the client-constants table's entities.kind (Config.Kind), after LeSqueed's vm-casc-parser commit 71dc61a4.
// The client builds no kind bits of its own: the word's only writers are the component 26 update
// (FilterBits_SyncFromComponent26 0xB8B020, which sets the dead bit 4 itself) and the team and bit 29 writers that call
// 0xB8AF90 (0x6C9F40, 0xB21790); no field of the 1,167 entity definitions holds a kind bit. The kind is read from the
// filters (entities.kind, HYPOTHESIS in gap-object-kinds).
func (e *Entity) FilterWord() uint64 {
	if e.set == nil {
		return 0
	}
	return e.set.filterWord(e)
}

// filterWord is Entity.FilterWord of one of the set's entities.
func (s *Set) filterWord(e *Entity) uint64 {
	word, ok := s.teamWord(e)
	if !ok {
		word = 0 // a host that gives no team gives no bit, whatever it answers beside the false
	}
	if e.Record.Has(healthClass) {
		word |= s.cfg.Kind
	} else if e.Record.Has(targetTagClass) {
		word |= objectKind
		if s.cfg.Mode == guidname.ModeLucioball && e.Record.Has(stuname.STURigidBodyMoverComponent) {
			// Lúcio's ball searches (0xC5D n25, 0xC5E n43) require bit 16 alongside the ball tag.
			word |= 1 << 16
		}
	}
	if s.cfg.ObjectWord != nil {
		word |= s.cfg.ObjectWord(e.ID, e.Definition)
	}
	return word | e.ConcealBits()
}

// Create is the entity's create record: its definition at its place, facing its way, with, when its definition has a pet
// component or it is a body, its master's team bit (component 26, when the host gives one), its pet master (component 72)
// when the definition has a pet component, and its pools (component 51) when it has some.
func (e *Entity) Create(origin int) (*world.Record, error) {
	var components world.Components
	var host BodyHost
	hosted := false
	hasPet := e.Record.Has(petClass)
	if e.Body && len(e.Record.Components) == 0 {
		// Body-only definitions list their component classes in ComponentFields.
		_, hasPet = e.Record.ComponentFields[petClass]
	}
	s := e.set
	if s != nil && e.Body {
		host, hosted = s.cfg.Host.(BodyHost)
	}
	if s != nil && s.cfg.Host != nil && !hosted {
		// every server create carries component 26 on the client (the create reader adds 22 and so {22,25,26,97}, 0x78D060),
		// so a made entity's word is the client's only through its create and its updates: one whose word is not 0 (a team a
		// graph or its maker gave it, a health component's kind bits, concealment) gets it in its create as a pet does, or the
		// client tests its searches on 0 where the server tests the word (p110_word4)
		_, petWord := s.cfg.Host.Filter(e.Master)
		petWord = petWord && (e.Body || hasPet)
		if word := e.FilterWord(); petWord || word != 0 {
			components = append(components, world.Component{Index: 26, Values: []any{word}})
		}
	}
	if hasPet {
		// The client rejects component 72 if the definition lacks STUPetComponent (0x78E5D0).
		components = append(components, world.Component{Index: 72, Values: []any{e.Master}})
		// in a free-for-all a player's pet also carries the player's group, so the player's client draws it as a friend
		if s := e.set; s != nil && s.cfg.Host != nil {
			if word, player := s.cfg.Host.Filter(e.Master); player && runtime.TeamOf(word) == runtime.FreeForAllTeam {
				components = append(components, world.Component{Index: world.GroupComponent, Values: []any{e.Master}})
			}
		}
		var logged []eventlog.PetComponent
		for _, c := range components {
			logged = append(logged, eventlog.PetComponent{Index: c.Index, Value: c.Values[0]})
		}
		eventlog.PetCreate(e.Definition, logged)
	}
	if e.HasPools {
		components = append(components, poolsComponent(e.Pools, e.PoolsNow()))
	}
	components = append(components, e.aiHeroComponents()...)
	if hosted {
		return host.BodyCreate(e, components, origin)
	}
	o := world.DefaultCreate()
	o.Position = [3]float32{float32(e.Position.X), float32(e.Position.Y), float32(e.Position.Z)}
	o.Rotation = e.Rotation()
	// The create carries the master's skin theme as a body's does (flags 0x01|0x40, read by the client's create reader
	// 0x78dab0 into the spawn descriptor +0x48/+0x50 for every entity, not only bodies): stock's made entities of a hero
	// (Torbjorn's turret, Symmetra's teleporter) are drawn in their creator's skin. Sent without one, the client drew them
	// in the look of Echo's Duplicate copies (live test 2026-10-29 17:05 on w86; that the missing skin is the cause is a
	// HYPOTHESIS until a live check: the turret/teleporter CreateEntity nodes carry none of the copy-only fields EC1E473E /
	// F7621CAB (HeroOf) that Echo's 19EB n4 sets, so the definition is the real one and the skin is what differs).
	if s := e.set; s != nil && s.cfg.Host != nil {
		if sh, ok := s.cfg.Host.(SkinHost); ok {
			o.SkinTheme, o.GoldenSkin = sh.SkinOf(e.Master)
		}
	}
	if e.skinTheme != 0 {
		o.SkinTheme, o.GoldenSkin = e.skinTheme, false // the graph's own choice over the master's
	}
	// The place goes in a movement block too, after LeSqueed's vm-casc-parser commit c6a7e5c6 (entities.Entity.Create): an
	// entity that holds a movement component (component 28: the mine's is there although its definition names no hero movement)
	// is placed by that component's state, which a create with the transform alone leaves at the map's origin (MEASURED by vm in
	// the 2026-10-13 20:29 session: its transform component held the identity matrix with zero translation 12-24 polls after
	// the create, the movement component's create state the same; the client's create reads the transform into the spawn
	// descriptor only when no movement block comes with it). The block is the one the map's static objects are drawn from
	// (match.placedMovement): the place and the yaw, tilt and roll of the rotation. An entity the client builds without a
	// movement component gets the transform alone (HasMover): a movement block makes the client refuse the create and leave.
	if s := e.set; (s == nil || !s.cfg.TransformOnlyCreates) && e.HasMover() {
		q := o.Rotation
		yaw, tilt, roll := world.EulerUnits([4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])})
		o.Movement = &world.Movement{Position: [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, Yaw: yaw, Tilt: tilt, Roll: roll}
		o.FrameBack = 1 // no set: no frame known
		if s := e.set; s != nil {
			o.FrameBack = CreateFrameBack(s.frame)
		}
	}
	return world.Create(origin, e.Definition, components, o)
}

// possessionComponent is a controller's possession slots (component 44: the body controlled, the body looked through, the
// primary possessable), all three its pawn, as a player's entity names its body (match.Player.slotsComponent); the client sets
// the pawn's possessor (component 43, which Torbjorn's turret builds from STUPossessableComponent) from them, and STUConfigVarGetEntityController reads that.
// nil for an entity that plays no pawn, or whose definition the client builds without component 44 (clientcomp: the fire
// control STUAITargetingComponent, 70, brings it).
func (e *Entity) possessionComponent() *world.Component {
	if e.Pawn == 0 || !slices.ContainsFunc(e.Record.Components, func(c string) bool { return clientcomp.Builds(c, possessionIndex) }) {
		return nil
	}
	return &world.Component{Index: possessionIndex, Values: []any{e.Pawn, e.Pawn, e.Pawn}}
}

// possessionIndex is the client's possession component (44, 0x2C).
const possessionIndex = 44

// aiHeroComponents are a made AI controller's hero, its pawn's, in component 75 (the hero and the last valid hero) and
// component 92 (STUAIBot's hero, +0xD8), as an AI player's controller carries them (match.aiControllerCreate); nil for an
// entity that plays no pawn, whose pawn's body definition names no hero, or whose definition the client builds without 92. The client names
// an entity with 92 by its naming service (0xDA3F80 step 6: 0xDA493A, 0xDA4CF3 -> the game world's vt+0xB8, vt[0] = 0x660040):
// 92's +0xD8 must load as an STUHero, else it writes no name; then the hero's m_externalName (+0x30), with "%s %llu" and 92's
// number (+0xE0) only above 1. A unit body's plate names it through its controller (0x0D24 #17476 = GetEntityName of
// DB742151(body)), and the kill feed's victim the same way (0x0DEA #9333), so a controller created with neither drew no
// name. INFERRED: that the stock server wrote the pawn body's hero there (its record's m_gameplayEntity is the body).
func (e *Entity) aiHeroComponents() world.Components {
	if e.Pawn == 0 || e.set == nil || !slices.ContainsFunc(e.Record.Components, func(c string) bool { return clientcomp.Builds(c, aiBotIndex) }) {
		return nil
	}
	pawn := e.set.byID[e.Pawn]
	if pawn == nil {
		return nil
	}
	// the body definition's own hero (graph.Body.Hero: the record naming it), not the master's a pet takes (Torbjorn's turret)
	hero := e.set.cfg.Graphs.Bodies()[pawn.Definition].Hero
	if hero == 0 {
		return nil
	}
	return world.Components{
		{Index: characterIndex, Values: []any{hero, nil, nil, hero}},
		{Index: aiBotIndex, Values: []any{hero}},
	}
}

// characterIndex is the client's character component (75, MECCharacterController: the hero at +0xD0); aiBotIndex is STUAIBot's (92, 0x5C).
const (
	characterIndex = 75
	aiBotIndex     = 92
)

// CreateFrameBack puts a create's movement state at frame (world.CreateFrameBack, the client's ring A rule): a made entity
// is moved by records after its create, and at the old default (one frame back: 0xFFFFFFFE) it stood where it was made on
// the client although the server sent it a record every frame it moved (sh9's entpos, 2026-10-31).
func CreateFrameBack(frame int) int {
	return world.CreateFrameBack(frame)
}

// Rotation is the way the entity is turned (x, y, z, w): about +Y by its yaw, or, standing on a surface that is not level
// (HasUp), its up axis along the surface's normal and its forward along the way the yaw faces flattened onto the surface.
func (e *Entity) Rotation() [4]float32 {
	if e.HasUp {
		return onSurface(e.Up, e.Yaw)
	}
	return [4]float32{0, float32(math.Sin(e.Yaw / 2)), 0, float32(math.Cos(e.Yaw / 2))}
}

// HitRotation is the way the entity's hit shapes are turned: the rotation an Attach to a parent's bone holds it in (the
// barrier Reinhardt holds at his bone 0x8C tilts with his aim), else Rotation. The records keep Rotation: the client draws a
// held entity through its parent's bone itself (match.madeHeldRecord).
func (e *Entity) HitRotation() [4]float32 {
	if e.hasHeldTurn {
		return e.heldTurn
	}
	return e.Rotation()
}

// onSurface is the rotation (x, y, z, w) whose matrix has the columns right, up and forward: up the surface's unit normal,
// forward the yaw's way (sin, 0, cos) flattened onto the surface (the world's z flattened when the normal is along it, else
// x), right = up x forward. After LeSqueed's vm-casc-parser commit c6a7e5c6 (entities.onSurface).
func onSurface(up [3]float64, yaw float64) [4]float32 {
	f := [3]float64{math.Sin(yaw), 0, math.Cos(yaw)}
	d := f[0]*up[0] + f[1]*up[1] + f[2]*up[2]
	f = [3]float64{f[0] - d*up[0], f[1] - d*up[1], f[2] - d*up[2]}
	n := math.Sqrt(f[0]*f[0] + f[1]*f[1] + f[2]*f[2])
	if n < 1e-6 {
		d = up[2]
		f = [3]float64{-d * up[0], -d * up[1], 1 - d*up[2]}
		if n = math.Sqrt(f[0]*f[0] + f[1]*f[1] + f[2]*f[2]); n < 1e-6 {
			f, n = [3]float64{1, 0, 0}, 1
		}
	}
	f = [3]float64{f[0] / n, f[1] / n, f[2] / n}
	r := [3]float64{up[1]*f[2] - up[2]*f[1], up[2]*f[0] - up[0]*f[2], up[0]*f[1] - up[1]*f[0]}
	m00, m01, m02 := r[0], up[0], f[0]
	m10, m11, m12 := r[1], up[1], f[1]
	m20, m21, m22 := r[2], up[2], f[2]
	var x, y, z, w float64
	switch trace := m00 + m11 + m22; {
	case trace > 0:
		s := math.Sqrt(trace+1) * 2
		w, x, y, z = s/4, (m21-m12)/s, (m02-m20)/s, (m10-m01)/s
	case m00 > m11 && m00 > m22:
		s := math.Sqrt(1+m00-m11-m22) * 2
		w, x, y, z = (m21-m12)/s, s/4, (m01+m10)/s, (m02+m20)/s
	case m11 > m22:
		s := math.Sqrt(1+m11-m00-m22) * 2
		w, x, y, z = (m02-m20)/s, (m01+m10)/s, s/4, (m12+m21)/s
	default:
		s := math.Sqrt(1+m22-m00-m11) * 2
		w, x, y, z = (m10-m01)/s, (m02+m20)/s, (m12+m21)/s, s/4
	}
	return [4]float32{float32(x), float32(y), float32(z), float32(w)}
}

// poolsComponent is component 51 with every pool's maximum and amount now (by kind: health, armour, shields), its ids
// as world.Health numbers them.
func poolsComponent(most, now [3]float64) world.Component {
	parts := make([]any, 3*world.PoolsPerKind)
	id := 1
	for _, kind := range [...]int{world.ShieldsPool, world.ArmourPool} {
		if most[kind] > 0 {
			parts[kind*world.PoolsPerKind] = world.Pool(id, kind, float32(most[kind]), float32(now[kind]))
			id++
		}
	}
	parts[world.HealthPool*world.PoolsPerKind] = world.Pool(id, world.HealthPool, float32(most[world.HealthPool]), float32(now[world.HealthPool]))
	return world.Component{Index: 51, Values: parts}
}

// rules are the ruleset values the entities' graphs read: the match's (Rules), else the data's defaults.
func (c *Config) rules() *rulesets.Table {
	if c.Rules != nil {
		return c.Rules
	}
	return c.Graphs.Rulesets()
}

// EyeHost is a Host that knows the eye height of a made entity with a character mover (a body pet): 0xD9F3F0's mover path.
type EyeHost interface {
	MadeEye(e *Entity) (float64, bool)
}

// EyeOf implements driver.MadeEyes: STUConfigVarGetEntityHeadPos of a made entity (0xD1A410): row 3 of its transform plus row 1 times 0xD9F3F0's height, its mover's, else 1.55.
func (s *Set) EyeOf(entity uint32) (expr.Vec3, bool) {
	e := s.byID[entity]
	if e == nil {
		return expr.Vec3{}, false
	}
	height := defaultEyeHeight
	if host, ok := s.cfg.Host.(EyeHost); ok {
		if h, has := host.MadeEye(e); has {
			height = h
		}
	}
	up := rotationAxis(e.Rotation(), 1)
	return expr.Vec3{X: expr.F32(e.Position.X + up.X*height), Y: expr.F32(e.Position.Y + up.Y*height), Z: expr.F32(e.Position.Z + up.Z*height)}, true
}

// ForwardOf implements driver.MadeUp: STUConfigVarGetEntityFacingVector and STUConfigVarGetEntityVisualFacingVector of a made entity: row 2 of its transform.
func (s *Set) ForwardOf(entity uint32) (expr.Vec3, bool) {
	e := s.byID[entity]
	if e == nil {
		return expr.Vec3{}, false
	}
	return rotationAxis(e.Rotation(), 2), true
}

// UpOf implements driver.MadeUp: STUConfigVarGetEntityUpVector of a made entity: row 1 of its transform.
func (s *Set) UpOf(entity uint32) (expr.Vec3, bool) {
	e := s.byID[entity]
	if e == nil {
		return expr.Vec3{}, false
	}
	return rotationAxis(e.Rotation(), 1), true
}
