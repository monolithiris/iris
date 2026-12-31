// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"errors"
	"fmt"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/rayfilter"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// Report is an owner frame that was sent: its number, its CmFD, its chunk's last frame, the keys it carried (for
// the projectiles) and its RM items.
type Report struct {
	Number int
	CMFD   int
	Last   int
	Keys   KeySet
	RM     []statescript.RM
}

// Config is what a BodyScript is made of.
type Config struct {
	Hero   uint64
	Entity uint32
	// StartFrame is the command frame the body starts in.
	StartFrame int
	// Quanta is the command frame length in microseconds (16000 when 0).
	Quanta int
	// Mode is the game mode (the Practice Range when 0).
	Mode uint64
	// Health is the body's health: the pools added up, health, armour and shields.
	Health float64
	// Charge is the ultimate's charge the body starts with (#342e): what the player's last body of the same hero kept.
	Charge float64
	// Body is the 003 entity played, for a hero with more than one; 0: the hero's own body
	// (the first of its bodies in the data).
	Body uint64
	// Partner is the entity that owns the body (GetOwner) and gets the messages the body sends to its owner: the
	// Entries at the start already ask for it.
	Partner    uint32
	HasPartner bool
	// Withheld are the (graph, state) the client does not get (ParseWithheld).
	Withheld map[[2]int]bool
	// OwnServerOnly keeps the variables from the clients by the graphs' own lists alone (ServerOnlyIn): an instance's by its
	// graph's, an entity variable by none, where the entity's were kept when any graph of the body listed the number.
	OwnServerOnly bool
	// Filter is the body's filter word on the clients (BodyWorld.Filter), from its first frame on; 0: not known.
	Filter uint64
	// NoAsked leaves the asked classes to Native, as before they were modelled (expr.Asker); Controller is the player's
	// entity that controls the body (0: not given).
	NoAsked    bool
	Controller uint32
	// Movement is the mover's state when the graphs start, which a TrackMovement state reads at once (nil: not given).
	Movement *nodes.Movement
	// Position and Facing (yaw and pitch, s16 angle units) are the body's in the start frame, until the first command brings
	// its own: a graph that puts a new entity where its owner stands may do so in its very first frame. nil: not given.
	Position *[3]float64
	Facing   *[2]int
	// Defer makes the instances but leaves their first frame to the caller's next run of the component, in the entity set's
	// step: an entity a graph makes starts one frame after its maker, so what the maker does next (a possession) holds by then.
	Defer bool
	// Restore, when set, is called once the instances are made and before their first frame: a script made again in place of a
	// failed one puts back what the failed one held there (runtime.Component.Resume), so its entries do not run again.
	Restore func(c *runtime.Component)

	Graphs *graph.Store
	// RayFilters are the install's cast filter assets (BodyWorld.Filters; nil: none).
	RayFilters *rayfilter.Table
	// Names are the version tables' names the body's script reads (runtime.Config.Names).
	Names    *expr.Names
	Registry *runtime.Registry // nil: every node class of package nodes
	// Rand is the random source of the expressions (nil: one seeded with 1).
	Rand    expr.Rand
	Encoder *statescript.Encoder
	Log     func(format string, args ...any)
	// StateTrace logs the networked states and the kill feed frames (OW174_STATE_TRACE=on).
	StateTrace bool
	// NoPublicDefaults leaves the graphs' public schemas (runtime.Component.PublicDefaults) out of the start, as the server
	// once did: the frame of a live crash is rebuilt that way.
	NoPublicDefaults bool
	// NoOwner: no client ever owns the entity (an AI's controller script). Its owner frames never go (OwnerFrames waits for an
	// acknowledged chunk), so the rollback's look at every change (newRollback), which only decides their C bit, is not kept:
	// it was a third of a vs-AI tick (vb1, the death spiral of 2026-10-30).
	NoOwner bool
	// CatchUp is how many missed command frames a Run runs at most (0: PlayerCatchUp, MaxGap up to the first command);
	// ServerCatchUp for a server-driven script.
	CatchUp int
	// Overrides are schema values set on an initial graph's instance after the body record's own, by graph index.
	Overrides map[int][]runtime.VarValue
	// Settings are the player's saved settings as the client stores them (lobby 22204 / 20802 +0x130 entries and the
	// game message 21623: {value, key}); writeControls takes a control's value from the entry whose key names it
	// (settingControlID). nil: every control at its default.
	Settings map[uint32]uint64
	// Rules are the ruleset values the match plays its mode with (rulesets.Table.With: the mode record's, its queue card's,
	// a custom game's), which GetGameRulesetValue answers; nil: the data's defaults alone (Graphs.Rulesets).
	Rules *rulesets.Table
	// Swaps are the graph tables the game mode holds on when the body is made (nil: none): the body runs a replacement in its
	// graph's slot, with that graph's variable overrides, and the added graphs of its definition after its own.
	Swaps GraphSwaps
	// Initial are the graph indexes, in order, of something that is no hero's body (the hero select controller): it has no body
	// record, weapons, health, ultimate or controls, and Hero is not looked up.
	Initial []int
	// InitialSchema carries entity-wide defaults for an explicit graph list.
	// AI controllers have schemas even though they are not hero bodies.
	InitialSchema data.List
	// Extra are graphs made after the weapons': the script the mode puts on the bodies of this team (graph.ModeTeam.Body, such as
	// the attack modes' respawn countdown 0C8E). HYPOTHESIS: last among the instances.
	Extra []int
	// Added are graphs its maker adds to the body's own, with their overrides, made after the extra ones: a roster unit's
	// ecology-wide and bundle body scripts (graph.RosterUnit.BodyScripts: 0x11A0 on every unit of Retribution's and Storm Rising's
	// ecologies). HYPOTHESIS: last, as Extra; where the game puts them is not read.
	Added []graph.BodyGraph
	// Wire gives the new script's world what its caller reaches it with (its made entities, launches, auras and target
	// searches) before the start frame runs, so that the states on from that frame act in the world they run in.
	Wire func(b *BodyScript)
}

// BodyScript is the statescript of one hero body: Frames once the body exists on the client, Command for every new
// client command frame.
type BodyScript struct {
	// NumberAfter is the number the full frame comes past (ContinueAfter; 0: from 1).
	NumberAfter int

	// trace logs the networked states (OW174_STATE_TRACE=on); nil: off.
	trace      *StateTrace
	stateTrace bool
	Hero       uint64
	Entity     uint32
	Record     graph.Body
	FrameMS    int
	World      *BodyWorld
	Comp       *runtime.Component
	Frame      int // the last command frame run
	// sitesOf is the graph of the last variable putVar sent, sites its statescript.SitesOf
	sitesOf *graph.Graph
	sites   statescript.Sites
	// Stream is the entity's chunks to its owner.
	Stream *Stream
	// withheldSaid is, per state sendsState withholds for an untrusted native, its Start + 1 when the matrix log said so.
	withheldSaid map[*runtime.State]int

	deferred        bool // Config.Defer
	restore         func(c *runtime.Component)
	buttons         int
	createArrived   bool
	createHooked    bool // hooked by Created (the caller may never queue it: the bot path)
	createDropped   bool // the hooked create fits no datagram (createArrived.Dropped): the client never gets the body
	fullNowhere     bool // the full frame's datagram was acknowledged before the create's (beforeCreate): it goes again
	retired         bool
	firstOwnerFrame int
	hasFirstOwner   bool
	firstLast       int // the chunk the first owner frame went as
	// serverOnly are the entity variables that some graph of the body lists as the server's own; ownServerOnly keeps each graph's
	// list (ServerOnlyOf) once it was asked for.
	serverOnly    map[int]bool
	ownServerOnly map[*graph.Graph]map[int]bool
	capHint       [3]int                     // the sizes of the last capture's instance, variable and state maps (capture)
	varRoom       Table[VarKey, SnapVar]     // for capture's SortRuns
	stateRoom     Table[StateKey, StateInfo] // for capture's SortRuns
	entitySegment *varSegment                // capture's kept entity variables
	entityMemo    varMemo                    // what capture last put of each entity variable
	spareCapture  *Snapshot                  // a capture no one holds (rollback.replaceSeen, an ack: BodyScript.delta)
	wirePool      statescript.WirePool       // the wires of the frame being made
	wireMap       map[int]*statescript.InstanceWire
	lastKeys      KeySet           // the last delta's keys, whose count sizes the next's
	lastRM        []statescript.RM // the last delta's RM items (Stream.ownerDelta keeps them with its chunk)
	// written are the variables the script wrote since the last correction (runtime.WriteLog) that no owner frame carried
	// since the full frame (given): the next correction carries them
	written     map[Key]*runtime.Var
	giving      map[Key]*runtime.Var // the written variables this frame's correction gives (Delta)
	writtenRoom map[Key]*runtime.Var // a past correction's giving, emptied, for written
	given       KeySet
	entityMap   map[int]statescript.VarWire
	graphMap    statescript.Graphs // the instances' graphs for the delta being built
	captured    *Snapshot          // the capture the next Snapshot takes instead of making one (Frames)
	entitySent  bool               // Config.OwnServerOnly: no graph's list keeps an entity variable
	stateOut    stateOutputs       // what the controller states write (wall.go)
	clientRead  clientReads        // the entity variables the client-only nodes of the body's graphs read
	heroBody    bool               // a hero's own body (statescript.HeroBody): the client derives its #253
	overrides   map[int][]runtime.VarValue
	settings    map[uint32]uint64  // the player's saved settings (Config.Settings)
	options     map[int]expr.Value // the hero options the player's client sent (TakeHeroOptions), over the controls
	swaps       GraphSwaps         // the mode's graph tables when the body was made (Config.Swaps)
	catchUp     int                // Config.CatchUp
	commanded   bool               // a Run ran a command: later gaps are lost commands (PlayerCatchUp), the first is the start's
	plain       bool               // Config.Initial was given: no hero's body
	extra       []int              // Config.Extra
	added       []graph.BodyGraph  // Config.Added
	reports     []Report           // within reportRoom (addReport)
	reportRoom  []Report
	deltaRoom   deltaRoom
	reportCount int
	begins      int // the component's begin count at the last delta (serverOnlyBegan)
	// rollback decides the C bit of a controller's owner frames (rollback.go); nil for a body, whose frames always go with C = 1.
	rollback *rollback
	// movedInChunk says the last owner chunk built had a server-moved state on (serverMovesNow); movedEndChunk is the first
	// chunk built after it went off, which carries the end to the client (ServerMoves holds until the client acknowledges it).
	movedInChunk  bool
	movedEndChunk int
	// heldClass is the server_position state (heldState) that was on when the last owner chunk was built, "" for none:
	// its changes are the matrix log's held lines (eventlog.Held).
	heldClass string
	// heldNoted is the command frame of the last owner chunk the matrix log's held check saw (noteServerMoves).
	heldNoted int
	// ultFull says the ultimate charge stood at its cost or more after the last frame (noteUltimateSpent)
	ultFull bool
	moving  map[*graph.Graph]movingClasses // movingClassesOf
	movers  movingInstances                // moversNow
	// movedUntil is the command frame after the last one a server-moved state was on in (ServerMovedUntil).
	movedUntil int
	// unpredicted says a node the client does not run moved the body (World.Unpredicted) since the last owner chunk was
	// built: it counts as a server-moved state on until then. A script whose owner frames were never asked for (Frames: a
	// training bot's, a made entity's, a wrapped map entity's) has no owner chunk to carry the move, so it counts for the run
	// it happened in alone.
	unpredicted bool
	// undecided says an evaluation of the body read an undecided apply frame (World.Undecided) since the last owner chunk was
	// built: it counts as a server-moved state on until then, without the discontinuity of an unpredicted move (D44).
	undecided bool
	// endUndecided is the cause when EndInFlight let an end go on an undecided apply frame (TakeEndUndecided).
	endUndecided *nodes.UndecidedCause
	// endFrame is the command frame in which a state the owner's client does not end itself last ended (World.UnpredictedEnd),
	// hasEnd whether the client has yet to apply a chunk that carries it (EndInFlight).
	endFrame int
	hasEnd   bool
	// endFrom is the command frame whose chunk first carried that end's finish, queued (World.UnpredictedEndQueued).
	endFrom int
	// endApplied is the frame the owner's client applied that end's chunk at (EndApplied), 0 before it did.
	endApplied int
	// endBegun says an unpredicted end happened in the last run (HoldEndMods takes it); endGraph/endNode name it for the
	// "[endinflight]" lines; endHold is what the mover holds while it is in flight (HoldEndMods).
	endBegun          bool
	endGraph, endNode int
	endHold           *endHold
	// unseenFrom is the first command frame HoldEndMods saw with the owner's client holding no chunk of the stream (unseen):
	// until the client applied a chunk carrying it, the mover takes none of the script's mods; seen: that is over.
	unseenFrom   int
	unseen, seen bool
	// waitCreate and createFrame: the body waits for its create's ack with no mods from createFrame on (WaitForCreate)
	waitCreate  bool
	createFrame int
	// serverAbortFrame is the last command frame in which a server-only node ended or set what the clients run
	// (runtime.Component.TakeServerCause); hasServerAbort: there was one (EndedByServerIn).
	serverAbortFrame int
	hasServerAbort   bool
	// jumped is the same, kept until the match takes it (TakeJump), and set whether or not owner frames were asked for.
	jumped bool
	// framesAsked says Frames was called: an owner's client reads the script's frames.
	framesAsked bool
	graphs      *graph.Store
	encoder     *statescript.Encoder

	// unfilled are the instance variables the client held when the entity turned local (Own), which its turn-local leaves out
	// of the instances' new shadow tables: every correction carries them until a write of the server's gives them (unfilledVars)
	unfilled KeySet
	// takeUnfilled: Own was called, and the first owner frame names the unfilled variables
	takeUnfilled bool
}

// ErrNoData is a hero without statescript data.
var ErrNoData = errors.New("driver: no statescript data for the hero")

// New starts a body's script: its world wired (Config.Wire), its instances run from their Entries in the start frame.
func New(cfg Config) (*BodyScript, error) {
	var record graph.Body
	found := false
	if len(cfg.Initial) > 0 {
		record, found = plainRecord(cfg.Initial), true
		record.Schema = cfg.InitialSchema
	}
	if !found && cfg.Body != 0 {
		record, found = cfg.Graphs.Bodies()[cfg.Body]
	}
	heroBody := false
	if !found {
		record, found = statescript.HeroBody(cfg.Graphs, cfg.Hero)
		heroBody = found
	}
	if !found {
		return nil, fmt.Errorf("%w %016X", ErrNoData, cfg.Hero)
	}
	quanta := cfg.Quanta
	if quanta == 0 {
		quanta = world.TickMicroseconds
	}
	mode := cfg.Mode
	if mode == 0 {
		mode = guidname.ModePracticeRange
	}
	registry := cfg.Registry
	if registry == nil {
		registry = nodes.Shared()
	}
	warn := &expr.Warner{Log: cfg.Log}
	b := &BodyScript{
		Hero: cfg.Hero, Entity: cfg.Entity, Record: record, FrameMS: max(1, quanta/1000), Frame: cfg.StartFrame,
		Stream: NewStream(cfg.Entity), serverOnly: map[int]bool{}, graphs: cfg.Graphs, encoder: cfg.Encoder, stateTrace: cfg.StateTrace,
		overrides: cfg.Overrides, settings: cfg.Settings, swaps: cfg.Swaps, plain: len(cfg.Initial) > 0, heroBody: heroBody, catchUp: cfg.CatchUp, extra: cfg.Extra, added: cfg.Added, entitySent: cfg.OwnServerOnly,
	}
	b.World = NewBodyWorld(cfg.Hero, mode, cfg.Entity, warn)
	b.World.SavedSettings = cfg.Settings
	b.World.Rules = cfg.Graphs.Rulesets()
	if cfg.Rules != nil {
		b.World.Rules = cfg.Rules
	}
	b.World.Partner, b.World.HasPartner = cfg.Partner, cfg.HasPartner
	b.World.Withheld = cfg.Withheld
	b.World.Filter = cfg.Filter
	b.World.Filters = cfg.RayFilters
	b.World.NoAsked, b.World.Controller = cfg.NoAsked, cfg.Controller
	b.World.Movement = cfg.Movement
	if at := cfg.Position; at != nil {
		b.World.Origin = &expr.Vec3{X: expr.F32(at[0]), Y: expr.F32(at[1]), Z: expr.F32(at[2])}
	}
	b.World.Facing = cfg.Facing
	b.deferred = cfg.Defer
	b.restore = cfg.Restore
	b.Comp = runtime.NewComponent(runtime.Config{
		Entity: cfg.Entity, FrameMS: b.FrameMS, World: b.World, Registry: registry, Graphs: cfg.Graphs, Rand: cfg.Rand,
		Names: cfg.Names, Log: cfg.Log, Warn: warn,
	})
	b.Comp.PublicDefaults = !cfg.NoPublicDefaults
	b.Comp.LogWrites(true)
	// the set the body's own model plays from (its definition's model component): an Anim state's clip is looked up there after
	// the ApplyBlendSet sets (nodes.animLength), after commit b1a43d5d
	b.Comp.AnimSets[0] = cfg.Graphs.ModelBlendSet(record.GUID)
	b.World.Model = record.Model
	if cfg.StateTrace && cfg.Log != nil {
		b.trace = &StateTrace{Entity: cfg.Entity, Log: cfg.Log}
	}
	// Graph 0x1C7, the heroes' hit feedback (started by 0x4B), plays the hit and kill sounds from its entries for these
	// (n1 and n155, server-only; n130), which the client never takes as no message reaches it, so the owner's client plays them only
	// as the server's RM items.
	b.Comp.OwnerMessages = map[uint64]bool{guidname.MessageDamageDealt: true, guidname.MessageEliminated: true, guidname.MessageHitInvincible: true}
	if cfg.Wire != nil {
		cfg.Wire(b)
	}
	if err := b.spawn(cfg.StartFrame, cfg.Health, cfg.Charge); err != nil {
		return nil, err
	}
	if b.plain && !cfg.NoOwner {
		b.rollback = newRollback(b)
	}
	return b, nil
}

// spawn makes the body's instances: its initial graphs 1..N in definition order with their schema overrides, the
// weapon manager, the weapon scripts (#28 = the slot), all run from their Entries in the start frame.
func (b *BodyScript) spawn(frame int, health, charge float64) error {
	c := b.Comp
	c.Frame, c.Now = frame, frame*b.FrameMS
	if b.plain {
		return b.start(frame)
	}
	// #29 (WeaponSlots): max(slot)+1 booleans, true where a weapon script stands, none at all without one (
	// weapon-slots.md section 3; the client's engine.rs seed). #16515 (InitialWeaponIndex) is NOT the engine's: only a graph
	// writes it (Mercy's 0x6D, under a game-mode condition; 0x15 clears it), no client code loads 0x4083, so it starts unset
	// and the weapon manager 0x15 plays the spawn draw (st18 Wait 0.5 s, st20 Stack #33 over the volleys) as the client does.
	slots := weaponSlotArray(b.Record.Weapons)
	if slots != nil {
		c.Set(weaponSlots, slots)
	}
	b.SetHealth(health, health)
	SeedHealthFactors(c) // a body has every component, health (0x33) among them
	c.Set(ultimateCharg, expr.F32(charge))
	b.writeControls()
	return b.start(frame)
}

// start makes the instances, writes the entity variables of the definition's schema (graph.Body.Schema: the client's component
// start writes them with once it made the graphs, before they run), runs them from their Entries in the start
// frame and notes the variables they keep to the server.
func (b *BodyScript) start(frame int) error {
	created, err := b.createInstances()
	if err != nil {
		return err
	}
	b.Comp.SeedEntityVars(runtime.SchemaValues(b.Record.Schema, b.Comp.Warn(), b.Comp.Names(), nil))
	if !b.plain {
		b.seedBodyRuleVars()
	}
	for _, inst := range created {
		inst.Init()
	}
	if b.restore != nil {
		b.restore(b.Comp)
	}
	if !b.deferred {
		b.Comp.RunFrame(frame, nil)
	}
	b.indexInstances()
	return nil
}

// Graphs read these rules as entity variables: the body vars of the player's team and hero (rulesets.Table.BodyVars), then
// three keys the match's own values can set too. An absent override keeps the authored default path.
func (b *BodyScript) seedBodyRuleVars() {
	keys, values := b.World.Rules.BodyVars(b.Hero, b.World.Mode)
	for _, id := range keys {
		b.Comp.SeedEntityVars([]runtime.VarValue{{Scope: expr.EntityScope, ID: id, Value: values[id]}})
	}
	const (
		receiveHeadshotsOnly = 0x254A // 0x33 n41, n42 publish the critical-only hit filter.
		playerGravity        = 0x2564 // 0x1C7 n84
		projectileGravity    = 0x2565 // 0x15 n72
	)
	for _, id := range [...]int{receiveHeadshotsOnly, playerGravity, projectileGravity} {
		if value, ok := b.World.Rules.Override(id, b.Hero, b.World.Mode); ok {
			b.Comp.SeedEntityVars([]runtime.VarValue{{Scope: expr.EntityScope, ID: id, Value: value}})
		}
	}
}

// plainRecord is the record of a script that is no hero's body: its graphs in order and no weapon manager.
func plainRecord(graphs []int) graph.Body {
	record := graph.Body{Manager: graph.NoGraph}
	for _, index := range graphs {
		record.Graphs = append(record.Graphs, graph.BodyGraph{Graph: index})
	}
	return record
}

// heldGraph is the data's graph of an index: nil for NoGraph and for an index the data lacks, which the census is told of.
func (b *BodyScript) heldGraph(index int) *graph.Graph {
	if index == graph.NoGraph {
		return nil
	}
	g := b.graphs.Graph(index)
	if g == nil {
		runtime.CensusLackedGraph("body", index)
	}
	return g
}

// createInstances makes the instances of the hero's graphs, its manager graph and one per weapon, in that order.
func (b *BodyScript) createInstances() ([]*runtime.Instance, error) {
	c := b.Comp
	var created []*runtime.Instance
	for number, item := range b.Record.Graphs {
		g := b.heldGraph(b.swapped(item.Graph))
		if g == nil {
			continue
		}
		inst, err := c.Create(g, number+1, nil, -1, b.graphOverrides(item), false)
		if err != nil {
			return nil, err
		}
		created = append(created, inst)
	}
	if b.swaps != nil {
		for k, index := range b.swaps.Added(b.Record.GUID) {
			g := b.heldGraph(index)
			if g == nil {
				continue
			}
			inst, err := c.Create(g, len(b.Record.Graphs)+k+1, nil, -1, nil, false)
			if err != nil {
				return nil, err
			}
			created = append(created, inst)
		}
	}
	if manager := b.heldGraph(b.swapped(b.Record.Manager)); manager != nil {
		inst, err := c.Create(manager, runtime.NoID, nil, -1, nil, false)
		if err != nil {
			return nil, err
		}
		created = append(created, inst)
	}
	for slot, w := range b.Record.Weapons {
		g := b.heldGraph(b.swapped(w))
		if g == nil {
			continue
		}
		inst, err := c.Create(g, runtime.NoID, nil, -1,
			[]runtime.VarValue{{Scope: expr.InstanceScope, ID: 28, Value: slot}}, false)
		if err != nil {
			return nil, err
		}
		created = append(created, inst)
	}
	for _, index := range b.extra {
		g := b.heldGraph(index)
		if g == nil {
			continue
		}
		inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
		if err != nil {
			return nil, err
		}
		created = append(created, inst)
	}
	for _, item := range b.added {
		g := b.heldGraph(item.Graph)
		if g == nil {
			continue
		}
		inst, err := c.Create(g, runtime.NoID, nil, -1, b.graphOverrides(item), false)
		if err != nil {
			return nil, err
		}
		created = append(created, inst)
	}
	return created, nil
}

// GraphSwaps are the graph tables a game mode's graph holds on (nodes.GraphOverride, STUStatescriptStateManageScripts): the graphs a body runs in place
// of its record's own and the ones it runs besides them.
type GraphSwaps interface {
	// Replacement is the graph that runs in place of a graph index (the index itself when none replaces it).
	Replacement(index int) int
	// Added are the graphs a definition runs besides its own, in order.
	Added(definition uint64) []int
}

// swapped is the graph that runs in place of a graph of the record (Config.Swaps); the graph itself when nothing replaces it.
func (b *BodyScript) swapped(index int) int {
	if b.swaps == nil || index == graph.NoGraph {
		return index
	}
	return b.swaps.Replacement(index)
}

// graphOverrides are the variable values the hero's record sets on a graph, then the caller's (Config.Overrides); a
// later entry for a variable replaces an earlier one.
func (b *BodyScript) graphOverrides(item graph.BodyGraph) []runtime.VarValue {
	values := runtime.GraphOverrides(item.Overrides, b.Comp.Warn(), b.Comp.Names(), nil)
	set := func(id int, value expr.Value) {
		for i := range values {
			if values[i].ID == id {
				values[i].Value = value
				return
			}
		}
		values = append(values, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
	}
	for _, v := range b.overrides[item.Graph] {
		set(v.ID, v.Value)
	}
	return values
}

// indexInstances collects the variables any graph of the body lists as server-only. The set is for entity variables, which
// have no graph of their own to ask; an instance variable goes by its own graph's list (ServerOnlyIn).
func (b *BodyScript) indexInstances() {
	for _, inst := range b.Comp.Instances() {
		for _, value := range data.Lst(inst.Graph.Fields[stuname.M_serverOnlyVars]) {
			b.serverOnly[int(data.GUID(value)&0xFFFF)] = true
		}
	}
}

// TakeJump reports whether a node the client does not run moved the body (a TeleportTo) since the last call: the body's
// place is discontinuous (mover.Discontinue).
func (b *BodyScript) TakeJump() bool {
	jumped := b.jumped
	b.jumped = false
	return jumped
}

// TakeMove is the body's new position if a MoveTo moved it since the last call.
func (b *BodyScript) TakeMove() ([3]float64, bool) { return b.World.TakeMove() }

// TakePlaced is where a state the owner's client runs put the body (BodyWorld.TakePlaced).
func (b *BodyScript) TakePlaced() ([3]float64, bool) { return b.World.TakePlaced() }

// SetHealth publishes the body's combined pools, now and maximum, to the body graphs
// (#253 and #1762) and the HUD (#1732 and #1737). Mercy's Regeneration compares
// the two body variables in graph 0071 n89 before starting its heal.
func (b *BodyScript) SetHealth(health, most float64) { b.SetHeldHealth(health, health, most) }

// SetHeldHealth is SetHealth for a body whose graphs read another health (#253) than its HUD shows (#1732): D.Va's broken mech,
// which counts as alive until its breakdown is over and shows 0.
func (b *BodyScript) SetHeldHealth(health, shown, most float64) {
	b.Comp.Set(ownerHealth, health)
	b.Comp.Set(ownerMaxHealth, most)
	b.Comp.Set(hudHealth, shown)
	b.Comp.Set(hudMaxHealth, most)
	b.Comp.OwnerDead = health <= 0 // as the client sees its owner
}

// SetPools gives the body its health component's pools. Combat calls it with SetHealth whenever a pool changes; from the first
// call on the HealthPool states' own sums no longer count (BodyWorld.holdPools).
func (b *BodyScript) SetPools(pools Pools) {
	b.World.Pools, b.World.HasPools, b.World.told = pools, true, true
}

// View is a command's view angles.
type View struct{ Yaw, Pitch int }

// Command is one client command's input for the frame it belongs to.
type Command struct {
	Frame int
	// Datagram is the last command frame of the datagram that carried the command (0: the command's own): a client that ran
	// several command steps in one render frame sends them in one datagram, with the acknowledgement of the chunks it applied
	// before them (BodyWorld.AppliedAt).
	Datagram int
	// Follows is the frame of the previous command as the client recorded them (commands.Command.Follows; 0: not known).
	// The client never ran the frames between the two.
	Follows int
	Buttons int
	Action  int
	Forward int
	Right   int
	View    *View
	// Position is where the server's mover has the body (nil: not given).
	Position *[3]float64
	// Velocity and SpeedScale are the mover's velocity and speed scale after the command (nil: not given).
	Velocity   *[3]float64
	SpeedScale *float64
	// KnockScale is the mover's knockback scale (mods 0x1A, 1 with none) of its last tick (nil: not given).
	KnockScale *float64
	// Facing is the body's yaw and pitch after the command, s16 angle units (nil: the command's aim).
	Facing *[2]int
	// Eye is how far over the feet the body's eyes are now, standing or crouched (0: the default standing eye): where
	// its casts and tracks start.
	Eye float64
	// Drawn is where the owner's client draws the body, behind its prediction (nil: Position): the finder's begin search
	// starts there (World.Drawn).
	Drawn     *[3]float64
	Collision Collision
	// Navigation is the map's navigation (nil: not given), for the grapple's ledge assist (World.Nav).
	Navigation *nav.Grid
	// Slide moves the body through the map as the mover does (World.Slide); nil: not given.
	Slide func(displacement [3]float64) ([3]float64, bool)
	// Movement is the mover's state after the command, for the TrackMovement states (nil: not given).
	Movement *nodes.Movement
	// Tracked is the mover's state before the command's step, the newest entry of the client's mover state ring while the
	// command's statescript frame runs (nodes.TrackedMovementWorld); TrackMovement reads it. nil: Movement.
	Tracked *nodes.Movement
	// MoverMoves: the match's mover carries the body for the mover-controller states (World.MoverMoves).
	MoverMoves bool
	// Capsule, CastCapsule, HeldStatus and HeldLeft are the mover's side of a held MoveTo (World.Capsule, World.CastCapsule,
	// World.HeldStatus, World.HeldLeft); nil: not given.
	Capsule     func(normal [3]float64) [3]float64
	CastCapsule func(from, to [3]float64) ([3]float64, bool)
	HeldStatus  func(key [3]int) int
	HeldLeft    func(key [3]int) (int, bool)
	// RopeStatus is the status of the mover's rope a key names (World.RopeStatusOf); nil: not given.
	RopeStatus func(key [3]int) int
	// FallLeft is the mover's look-ahead of a fall's landing (World.FallLeft, mover.FallFramesLeft); nil: not given.
	FallLeft func(most, within, sure int, matters func() bool) (int, bool)
	// WallAhead is the mover's wall test trial (World.WallAhead); nil: not given.
	WallAhead func(trial mover.WallTrial) (float64, bool)
	// EyeOffset sets the mover's eye offset (World.EyeOffset); nil: not given.
	EyeOffset func(offset float64)
	// InputPush hangs the Push states' push on the mover (World.InputPush); nil: not given.
	InputPush func(push mover.InputPush)
}

// Run runs the command frames up to c.Frame: frames that never arrived keep the last buttons (a long gap runs only its
// last PlayerCatchUp frames, Config.CatchUp if set; what was due before runs in the first of them). Frames the client's record steps over (c.Follows
// names the command before) are not run here either: the script goes on with c.Frame, and what was due in between runs there
// (RunFrame runs every event time that is due). skipped is how many missed frames PlayerCatchUp left unrun.
func (b *BodyScript) Run(c Command) (skipped int) {
	if c.Frame <= b.Frame {
		return 0
	}
	if c.Follows == 0 || c.Follows != b.Frame {
		gap, lost := b.catchUp, false
		if gap == 0 {
			// a client's script: the frames from its start to its first command run up to MaxGap, as they always did; a gap
			// after a command is commands that were lost
			gap, lost = MaxGap, b.commanded
			if lost {
				gap = PlayerCatchUp
			}
		}
		from := max(b.Frame+1, c.Frame-gap)
		if lost {
			skipped = from - (b.Frame + 1)
		}
		for missing := from; missing < c.Frame; missing++ {
			b.run(missing, nil)
		}
	}
	if b.Stream != nil {
		for _, a := range b.Stream.takeApplied() {
			// the acknowledgements the datagram of this command carried: the client applied those chunks before this frame and
			// resolved the variables they wrote at the end of the datagram's last command step (BodyWorld.AppliedAt)
			b.World.noteApplied(a.CMFD, max(c.Frame, c.Datagram))
		}
	}
	b.World.Throttles = [2]int{c.Forward, c.Right}
	b.World.CommandButtons = c.Buttons
	if c.View != nil {
		v := ViewVector(c.View.Yaw, c.View.Pitch)
		b.World.View = &v
		b.World.Look = &[2]int{c.View.Yaw, c.View.Pitch}
	}
	if c.Velocity != nil {
		b.World.Velocity = &expr.Vec3{X: expr.F32(c.Velocity[0]), Y: expr.F32(c.Velocity[1]), Z: expr.F32(c.Velocity[2])}
	}
	if c.SpeedScale != nil && (b.World.SpeedScale == nil || !b.heldNow()) {
		// The speed scale (STUConfigVarGetEntityVisualMovementSpeedScalar) is the client mover's +0x4D8 (CODE: its evaluator reads component 0x1F at
		//), which only the mover's step writes. While the client holds the
		// body for the server's states (a server_position state: the pin marker, the rewinder) it does not step the owner's
		// mover, so the scale stays the one of its last step before the hold. MEASURED: four snapshots inside body 0x24's
		// charge (2026-10-14 20:30, 21:03, 22:23) have +0x4D8 = 1 at 16.5 m/s, and the charge's #9339 (STUConfigVarGetEntityVisualMovementSpeedScalar / 3,
		// Stack n195) = 1/3 with it, so the catch's radius #9149 (n189) is 1.8167 m; the server's mover runs the charge at a
		// speed scale of 3, which made #9339 1 and the radius 2 m, and the catch came two frames before the client's (after
		// commit c6a7e5c6).
		scale := expr.F32(*c.SpeedScale)
		b.World.SpeedScale = &scale
	}
	if c.KnockScale != nil {
		knock := expr.F32(*c.KnockScale)
		b.World.KnockScale = &knock
	}
	b.World.Facing = c.Facing
	if c.Collision != nil {
		b.World.Collision = c.Collision
	}
	if c.Navigation != nil {
		b.World.Nav = c.Navigation
	}
	b.World.Slide = c.Slide
	b.World.Capsule, b.World.CastCapsule, b.World.HeldStatus, b.World.HeldLeft = c.Capsule, c.CastCapsule, c.HeldStatus, c.HeldLeft
	b.World.Capsule, b.World.CastCapsule, b.World.HeldStatus = c.Capsule, c.CastCapsule, c.HeldStatus
	b.World.RopeStatusOf = c.RopeStatus
	b.World.FallLeft = c.FallLeft
	b.World.WallAhead, b.World.EyeOffset, b.World.InputPush = c.WallAhead, c.EyeOffset, c.InputPush
	b.World.Movement, b.World.Tracked = c.Movement, c.Tracked
	b.World.Drawn = nil
	if c.Drawn != nil {
		b.World.Drawn = &expr.Vec3{X: expr.F32(c.Drawn[0]), Y: expr.F32(c.Drawn[1]), Z: expr.F32(c.Drawn[2])}
	}
	b.World.MoverMoves = c.MoverMoves
	if c.Position != nil && !b.World.Moved {
		// a move asked between the body's frames (a Workshop Teleport's section runs in the mode entity's step) stays where it
		// put the body until this frame's TakeMove hands it to the mover: overwritten here, the body never left (live 2026-11-09)
		v := expr.Vec3{X: expr.F32(c.Position[0]), Y: expr.F32(c.Position[1]), Z: expr.F32(c.Position[2])}
		b.World.Origin = &v
	}
	b.World.Eye = c.Eye
	b.run(c.Frame, ButtonEdges(b.buttons, c.Buttons, c.Action))
	// past the frame the newest step is the command's own (what a graph started between commands reads)
	b.World.Tracked = nil
	b.buttons = c.Buttons
	b.Frame = c.Frame
	b.commanded = true
	return skipped
}

// ReleaseButtons lets go of the buttons the body still holds, at the next frame it runs: its player's controls went to another
// body, so no command will bring the release.
func (b *BodyScript) ReleaseButtons() {
	if b.buttons == 0 {
		return
	}
	b.Comp.PostEdges(ButtonEdges(b.buttons, 0, 0))
	b.buttons = 0
}

func (b *BodyScript) run(frame int, edges []runtime.Edge) {
	moved := b.serverMovesNow()
	if b.rollback != nil {
		b.rollback.step(b, func() { b.Comp.RunFrame(frame, edges) })
	} else {
		b.Comp.RunFrame(frame, edges)
	}
	if b.World.Unpredicted {
		b.World.Unpredicted, b.unpredicted, b.jumped = false, true, true
	}
	if b.World.UnpredictedEnd {
		b.World.UnpredictedEnd, b.endFrame, b.hasEnd, b.endBegun, b.endApplied = false, frame, true, true, 0
		b.endGraph, b.endNode = b.World.UnpredictedEndGraph, b.World.UnpredictedEndNode
		b.endFrom = min(frame, b.World.UnpredictedEndQueued/b.FrameMS)
		b.Comp.Warn().At(b.Comp.Entity, b.endGraph, b.endNode).Every("endinflight", "unpredicted end at command frame %d: "+
			"the mover holds the mods it changes until the owner's client applies its chunk", frame)
	}
	if b.Comp.TakeServerCause() {
		b.serverAbortFrame, b.hasServerAbort = frame, true
	}
	for _, cause := range b.World.Undecided {
		b.correctUndecided(cause, frame)
	}
	b.World.Undecided = nil
	if moved || b.serverMovesNow() {
		b.movedUntil = frame + 1
	}
	if !b.framesAsked {
		b.unpredicted, b.undecided = false, false // no owner chunk will be built to carry it (noteServerMoves)
	}
	b.reportShots()
	if eventlog.On {
		b.noteUltimateSpent()
	}
}

// noteUltimateSpent writes the matrix log's ultimate line when the charge fell from its cost or more to under it this frame.
func (b *BodyScript) noteUltimateSpent() {
	cost, charge := b.Comp.EntityVar(ultimateCost, false), b.Comp.EntityVar(ultimateCharg, false)
	if cost == nil || charge == nil || expr.Float(cost.Value()) <= 0 {
		b.ultFull = false
		return
	}
	c, most := expr.Float(charge.Value()), expr.Float(cost.Value())
	if b.ultFull && c < most {
		eventlog.UltimateSpent(b.Entity, c, most)
	}
	b.ultFull = c >= most
}

// ReportShots is reportShots for a script whose frames its owner runs on the component itself (a made entity's: entities.Set.Step
// runs Comp.RunFrame), so that its volleys' shots leave in the frame their times fall in, as a player's body's do, and not all
// at the volley's end (nodes.WeaponVolley.OnEnd).
func (b *BodyScript) ReportShots() { b.reportShots() }

// reportShots puts the shots the active volleys fired up to the end of the frame on the component's shot list (a volley
// that ended put its own there); combat takes them, the oldest go past MaxShots.
func (b *BodyScript) reportShots() {
	for _, state := range b.Comp.StatesOf("STUStatescriptStateWeaponVolley") {
		if v, ok := state.H.(*nodes.WeaponVolley); ok && state.Active {
			// The volley's tick at the frame's last stop fires while ShotTime(next) <= elapsed: a
			// shot whose time is the frame's last ms leaves in this frame. A volley that did not tick at that stop (an update
			// only server-only states tick in) is caught up here.
			v.Report(b.Comp.Now)
		}
	}
	if extra := len(b.Comp.Shots) - MaxShots; extra > 0 {
		b.Comp.Shots = b.Comp.Shots[extra:]
	}
}

// UltCost is what the ultimate costs (#338e), 0 until the graphs have set it.
func (b *BodyScript) UltCost() float64 {
	return expr.Float(b.Comp.EntityVar(ultimateCost, true).Value())
}

// SetUltCharge sets the ultimate's charge (#342e; the cost is #338e), a test command's. The charge's own graph, 0x0B8B,
// fills it: by itself, from the damage dealt and the healing given, which combat posts to the body.
func (b *BodyScript) SetUltCharge(points float64) { b.Comp.Set(ultimateCharg, expr.F32(points)) }

// Graphs is every instance's graph.
func (b *BodyScript) Graphs() statescript.Graphs { return b.Source().Graphs() }

// Source is the body as the frames for the other clients read it (package observers).
func (b *BodyScript) Source() Source {
	return Source{Comp: b.Comp, Frame: b.Frame, NotSent: b.NotSent}
}

// Reports are the owner frames sent, newest last (at most MaxReports).
func (b *BodyScript) Reports() []Report { return b.reports }

// ReportCount is how many owner frames were sent.
func (b *BodyScript) ReportCount() int { return b.reportCount }

// Retired reports whether the body is gone.
func (b *BodyScript) Retired() bool { return b.retired }

// Created hooks the body's create record, which the caller queues before the body's next Frames: the transport tells us when
// the client acknowledged it. The full frame goes in the queue behind the create without its acknowledgement, which saves the
// create's round trip. The first owner frame still waits for a command past the full frame's packet frame (about a round trip),
// but not for the full frame's acknowledgement, so a lost or late one does not hold it back (Frames).
func (b *BodyScript) Created(update *world.EntityUpdate) *world.EntityUpdate {
	update.Stream = createArrived{b}
	b.createHooked = true
	return update
}

type createArrived struct{ script *BodyScript }

// Arrived is the transport's ack of the create.
func (c createArrived) Arrived(last int) { c.script.createArrived = true }

// Dropped is the transport's drop hook: the create fits no datagram. Its full frame goes no more, and Frames sends nothing.
func (c createArrived) Dropped(int) {
	b := c.script
	b.createDropped = true
	if b.Stream.fullUpdate != nil {
		b.Stream.fullUpdate.Resend = false
	}
}

// beforeCreate is the hook of a chunk sent while the body's create is hooked and not acknowledged (Created). The client takes
// our datagrams in order and drops one older than the newest it took (link.ReceiveWindow), and the transport learns their
// fates in that order (server.Client.acked), so when the chunk's datagram is acknowledged the create's fate is known. If the
// create is not acknowledged by then, the client did not have the body when it read the chunk. Assumption: the client drops a
// chunk for an entity it lacks and still acknowledges the datagram (KNOWN-GAPS gap-unverified-readings). The chunk is lost
// (Stream.Lost), and a full frame goes again behind the create's resend, numbered past every chunk sent.
type beforeCreate struct {
	*Stream
	script *BodyScript
}

// Arrived is the transport's ack of the chunk.
func (c beforeCreate) Arrived(last int) {
	b := c.script
	if b.createArrived {
		c.Stream.Arrived(last)
		return
	}
	c.Stream.Lost(last)
	if full := c.Stream.fullUpdate; full != nil && full.ChunkLast == last && !b.createDropped {
		b.fullNowhere = true
	}
}

// hookBeforeCreate gives a chunk the beforeCreate hook while the body's hooked create is not acknowledged.
func (b *BodyScript) hookBeforeCreate(update *world.EntityUpdate) {
	if b.createHooked && !b.createArrived {
		update.Stream = beforeCreate{b.Stream, b}
	}
}

// Retire says the body is gone (a hero switch, the player left, a made entity taken away): no more frames, a lost full
// frame is not sent again, and what its states hold on other entities is let go of (runtime.Component.Release).
func (b *BodyScript) Retire() {
	if !b.retired {
		b.Comp.Release()
	}
	b.retired = true
	if b.Stream.fullUpdate != nil {
		b.Stream.fullUpdate.Resend = false
	}
}

// AssumeCreated takes the create as arrived, for an entity whose create went out before its script was made (a player's): there is
// no acknowledgement left to wait for.
func (b *BodyScript) AssumeCreated() { b.createArrived = true }

// CreateArrived reports whether the client has the body: it acknowledged the body's create.
func (b *BodyScript) CreateArrived() bool { return b.createArrived }

// DeflectBoxes are the boxes of the Deflect states that are on in the body's own space.
func (b *BodyScript) DeflectBoxes() []nodes.DeflectBox {
	var boxes []nodes.DeflectBox
	for _, state := range b.Comp.StatesOf("STUStatescriptStateDeflectProjectiles") {
		if d, ok := state.H.(*nodes.Deflect); ok && state.Active {
			boxes = append(boxes, d.Boxes()...)
		}
	}
	return boxes
}

// Deflected tells the Deflect state that is on (the first) of a projectile it took: its damage, its owner's entity and its
// tags.
func (b *BodyScript) Deflected(amount float64, instigator uint32, tags []uint64) {
	for _, inst := range b.Comp.Instances() {
		for _, state := range inst.States() {
			if d, ok := state.H.(*nodes.Deflect); ok && state.Active {
				d.Deflected(amount, instigator, tags)
				return
			}
		}
	}
}

// NotSent reports whether an entity variable is one the client derives itself (never sent): the owner's health, unless a node
// only the client runs reads it in one of the body's graphs (clientReads: an energy readout, 0x0242 n73, a switch on
// #253 > 0, drew nothing while #253 was not sent) or the body is no hero's (a pet, a made entity: its master's graphs read its
// #253 through a member read, Torbjorn's HUD widget 16C5 n39 slot 612F = #679e.id(253), which showed TURRET 0/250 while it
// was kept back), the depleted flag of a held body (expr.Names.DepletedVar, for every body,
// where one hero's spec named it), a state's entity output and the four combat factors (SeedHealthFactors: the client writes its own). The three TrackMovement writes (WallContact, InAir, OnGround) are not among them: the client's own writes
// are undone by every owner correction (the confirmation undoes the client's records, then applies the packet;
// TrackMovement does not write again what did not change), so the owner frames carry the server's values; the ledge
// variable (Ledge) is one of them, since TrackMovement's ledge bit follows the mover's ledge block as the wall's follows
// its block.
func (b *BodyScript) NotSent(id int) bool {
	if id == ownerHealth { // the client derives a hero's, unless a node only the client runs reads it (clientReads)
		return b.heroBody && !b.clientReadsEntityVar(id)
	}
	return id == b.Comp.Names().DepletedVar() || b.stateEntityOutput(id) || isHealthFactor(id)
}

// ContinueAfter numbers the script's full frame and what follows it past last: a script made again on an entity whose client
// was sent another script's frames up to last (a controller restarted after a fault, match restartController). The client
// applies a chunk only when its last frame is past the last one it applied for the entity (Stream.NumberAfter), so the new
// full frame replaces what the old script left.
func (b *BodyScript) ContinueAfter(last int) { b.NumberAfter = max(b.NumberAfter, last) }
