// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// Shot is a shot a volley fired: the volley state, the shot's number (0-based) and when it left the gun.
type Shot struct {
	State  *State
	Number int
	Time   int
	// Tagged: ImpactTags and BlastTags are the tags of the volley's impact and explosion packages (m_modifyHealthTags) as they
	// evaluated when the shot left, inside the volley's begin before its m_onBeginPlug runs. The stock client builds the shot's
	// record there (begin 0xD5E4D0 ends in the volley's own tick, which fires the first shot), so a tag a state stacks only
	// until the begin's own plugs take it away still rides on the shot: Snowball Deathmatch's caught snowball (0xCD4 n30's
	// sixth tag #27732, stacked 0x6C55 by s68 while #27734 > 0, which n81 -> n142 lowers in the same begin).
	Tagged                bool
	ImpactTags, BlastTags []uint64
}

// Config is what a Component needs.
type Config struct {
	Entity   uint32
	FrameMS  int // the command frame length in ms (16 when 0)
	World    World
	Registry *Registry
	Graphs   *graph.Store
	Rand     expr.Rand
	// Names are the version tables' names the graphs are read with (expr.NewNames): the composition root (the match's
	// deps, a command's main or a test's scripttest.Names) builds them once and every component it makes reads the same.
	Names *expr.Names
	// Log writes the runtime's lines (nil: nothing).
	Log func(format string, args ...any)
	// Warn writes a line once per key (nil: a Warner over Log).
	Warn *expr.Warner
	// Role is as whom the component runs; nil is the server's way, every node of every instance.
	Role Role
}

// Component is the statescript component of one entity: its clock, its instances (in creation order) and its
// entity-scope variables.
type Component struct {
	recording *Recheck    // the evaluation whose reads are being kept (Recheck.Record), nil when none
	asking    int         // the questions being asked inside it: their reads are the questions' own
	lastInst  *Instance   // LastNode
	lastNode  *graph.Node // LastNode
	writes    WriteLog    // the variables written since the driver last took them (LogWrites)
	// serverCause says a server-only node ended or set what the clients run since the driver last took it (TakeServerCause).
	serverCause bool
	// AfterStart, when set, runs once in the next RunFrame, after the frame's button edges and the events due at its start and
	// before time moves on (the match writes the movement facts of the frame's step there).
	AfterStart func()
	Entity     uint32
	FrameMS    int
	World      World
	Frame      int
	Now        int
	// RewindFloor is the earliest command frame a sample of the entity's past movement takes (STUStatescriptActionBlockRewinding raises it, nodes
	// rewindFloor; glorp-doom's): the clients' interpolation of the entity never draws it earlier.
	RewindFloor int
	// ClockOffset is the client's statescript clock (frames 0x1b71860, its command frames, which are the server's ticks) minus
	// Frame: 0 for a body, whose frames are its client's; the mode entity's frames count from the match's making
	// (modescript.Runner.ClockOffset). A payload that holds a frame of the client's clock (the game speed's) adds it.
	ClockOffset int
	// Deferred is the component's own deferred list (comp +0x330, count +0x338): a Defer in mode 1 (m_scope) waits here
	// and runs after every instance of the component has updated (0x1B8CC60), not in its instance's update.
	Deferred []Deferred
	// TickDeferred is what a Defer in mode 3 queues (nodes deferState): the client's world list +0x210 (0xcc6d40 -> 0xd5a130),
	// which the statescript system's tick (0xa15670 / 0xa11520 via 0xd5b670) runs after the entities' updates, each entry at
	// the component's time and followed by an update at no elapsed time (0xae1500 with 0). RunFrame runs it (runTickDeferred).
	// shortcut: one list per component, so the other entities' updates of the tick are not all before it; upgrade when a row
	// shows a Defer in mode 3 reading another entity's change of the same frame.
	TickDeferred []Deferred
	// Hidden is the entity's Show or hide switch (STUStatescriptActionSetGameHideState, nodes/showhide.go): the client's entity byte +0x24e bit 0, set
	// by 0x1b049e0, the bit the Set Invisible state's not-solid switch m_hideModel sets as well. While it is on the entity is
	// hidden and in no body's way (mapobjs.Runner.SwitchedOff, match notSolid). It stays until a Show or hide writes it again.
	Hidden bool
	// Speeds are the entries the component's game speed states (STUStatescriptStateScaleTime, nodes/gamespeed.go) put on the client's game
	// speed list (world +0x188), in the client's clock; an entry stays after its state ends, for the ramp out.
	Speeds []*SpeedEntry

	registry  *Registry
	graphs    *graph.Store
	rand      expr.Rand
	draws     uint64 // the random draws made through rand (Draws)
	names     *expr.Names
	log       func(format string, args ...any)
	warn      *expr.Warner
	role      Role
	instances orderedMap[int, *Instance]
	ofClass   []classStates // StatesOf's answers since the last instance or state was made or went

	instanceSetID uint64
	eventTime     int
	eventFound    bool
	eventKnown    bool
	// spent are button edges and variable changes that ran (drain), for edges and tellWatchers to post again: an edge is posted on
	// every instance, and their new events were 170 MB of a fight's allocation (MEASURED 2026-12-19, e2e TestPerfFight at 60 s; the
	// changes another 10 KB a tick, 2026-12-28)
	spent []*Event
	// Structure counts the instances and states made and the instances that went
	Structure uint64
	// entityChanges is Instance.Changes for the entity's own variables (EntityChanges)
	entityChanges uint64
	owner         expr.Value // ownerValue
	ownerOf       uint32
	// setWatchers are the active states that called EntityValid (watchSet), setSeen the version of the world's entity set
	// they last heard of
	setWatchers orderedSet[watcher]
	setSeen     uint64
	vars        orderedMap[int, *Var]
	seq         int
	begins      int
	nextID      int
	orphans     int  // the orphaned sections at the last sweep (Instance.Orphan), so a frame with none skips the sweep
	released    bool // Release retired this component, including an update in progress

	// ownerIDs maps the entity the server made for a projectile its owner's client predicts to the id that client gave its own
	// copy (a lease id): OwnerID. ownerIDsOld is the generation before (two keep a variable's newest shot however many came since).
	ownerIDs, ownerIDsOld map[uint32]uint32

	Held   []int // logical buttons held down, in press order
	Button int   // the button of the edge being handled
	// ButtonDown is whether that edge is a press (false: a release); meaningful while Button is not NoButton.
	ButtonDown bool
	Disabled   map[int][]*State // button -> active DisableLogicalButton states
	// InputPushes are the Push states on (nodes/push.go), newest first: the component's update list 0x268 / 0x280.
	InputPushes []*State
	// Destroyed are the instances destroyed since the frames last took the component (Sending) that a frame may have
	// carried: their ids are not given again before the frames tell the clients they went.
	Destroyed []*Instance
	Shots     []Shot // the shots fired, for combat
	OwnerDead bool   // the body's health is 0: presses and shots stop
	// RecordPlays keeps the Play-effect actions the graphs run in Plays, for an entity the other clients are told to play
	// them of (the observers' RM items): every entity the observers send, a player's body included (its own client predicts
	// its effects, but the others play one only when told). The observers set it for every body and take the list every tick
	// (observers.Observers.Update); driver.Wrap sets it for the wrapped entities.
	RecordPlays bool
	Plays       []Play
	// playedAt is when (Now, ms) each instance last kept a play in Plays (PlayedWithin).
	playedAt map[int]int
	// OthersSee, when set, reports whether a Play-effect action shows anything on a client the entity is not the own of: Plays
	// keeps those and private effects attached to another entity (observers.Observers.OthersSee). Nil: every action.
	OthersSee func(node *graph.Node) bool
	// Mirror, when set, names the component that gets a copy of a game message this one is sent (nil: none): the engine gives some
	// messages to a body and to its player's controller both.
	Mirror func(message uint64) *Component
	// OwnerMessages are the game messages whose Play-effect actions a body keeps in OwnerPlays for its own client: the
	// engine's messages that start at server-only entries, which the client cannot predict (0x1C7's hit sounds).
	OwnerMessages map[uint64]bool
	// OwnerEffectNodes are effects a server-only state begins after the message that started it.
	OwnerEffectNodes map[*graph.Node]bool
	// ownerChain is set while one of OwnerMessages is delivered (Instance.dispatch) and while ForOwner runs.
	ownerChain bool
	// OwnerPlays are those actions until the owner's next record takes them (TakeOwnerPlays). They are apart from Plays,
	// which the observers take for the other clients every tick.
	OwnerPlays []Play
	// UnseenPlays are the actions OthersSee kept out of Plays: nothing on another client's view, but a replay viewed from this
	// body shows them (the reels of its owner, observers.ownReel). Taken with Plays; they never go to a live client.
	UnseenPlays []Play
	// Predicted says a client predicts the component's statescript (a player's body, on its own client) (from main).
	Predicted bool
	// OwnClient says the owner's client holds the component's instances, as a player's controller on its own client: a client-only
	// message with a remote index goes to it as an RM item (KeepClientMessage), as for a predicted body, without Predicted's other effects.
	OwnClient bool
	// serverTime is set for an update of a predicted component, before the frame's end, whose due events are all of
	// server-only nodes (serverOnlyDue): the client has no event then, so the states it runs do not tick in it (Instance.Update).
	serverTime bool
	late       []*State // the states of the late pass (LateTicks), in the order they registered
	lateQueued bool     // the late pass queued events at the frame's end: they run first in the next frame
	updating   int      // update passes running now (update): Settle waits for the pass's end only inside one
	settles    []func() // what Settle queued, run after the pass's instances have updated
	follows    int      // plugs being followed within each other now (Instance.FollowPlug, maxFollowDepth)
	deferRuns  int      // deferred entries run since RunFrame or StartLaunched began (runList, maxDeferRuns)
	// Ran, when set, is told of every action, condition and entry that runs and every state that begins.
	Ran func(inst *Instance, node *graph.Node)
	// Trace, when set, is told of every action, condition and entry the graphs run and every state that begins or ends, as
	// "i<instance> run n<node> <class>": for reading a graph's run (the mode script's). It changes nothing.
	Trace func(line string)

	// writers is the last writer of each variable while RecordWriters is on (nil: off); wstack the nodes running (writers.go).
	writers map[*Var]Writer
	wstack  []Writer

	// PublicDefaults gives every instance Create makes its graph's own public schema (m_publicSchema's entries) before
	// the values its creator gives, so that the hero file's and the caller's come after it and win; the client starts its
	// instances so. It is on for every body, a bot's too (0BA8 picks one of two animation states by #1BE7, and graph 0x4B,
	// on every body, reads 0x8EF and 0x697C, which most hero files leave to the schema) and the made entities' set for its AI
	// controllers (an Eradicator's 0xD9F #8396 and an OR14's 0xDEE #4074 have their value only there); other made entities and packs
	// leave it off.
	// CODE: 0xBE9DE0 applies the schema before the component's initial graph overrides. Applying it at other Create
	// calls follows the same order (INFERRED).
	PublicDefaults bool
	// AnimSets are the entity's active animation blend-tree sets (004), one per slot (0..3): slots 1..3 are set while an
	// ApplyBlendSet (STUStatescriptStateSetOverrideAnimBlendTreeSet) state is on, and slot 0 is the set the entity's own model plays from (its definition's model
	// component, graph.Store.ModelBlendSet; 0 when not known), which the driver sets for a body.
	AnimSets [4]uint64
	// SkipLaunch, when set, leaves launches of the graph out (a mission's PvP summary).
	SkipLaunch func(graph int) bool
	// Aliases, when set, is the anim alias the entity's blend set selects for an identifier (STUStatescriptActionFindAnimation's request: the
	// spawn group an arrival came with); 0 for none.
	Aliases func(identifier uint64) uint64

	// holds are the sources of the messages held on the component, by message, in the order they came (HoldMessage).
	holds orderedMap[uint64, []Delivery]
	// Mark, when set, is called where the work turns from the component's own stepping to a told run, or back: with
	// stepping, what changed since the last call is the stepping's, else it is told (told.go).
	Mark func(stepping bool)
	toldState
}

// Play is a Play-effect action that ran: its instance and node.
type Play struct {
	Instance int
	Node     *graph.Node
	// PrivateTo is the other entity, the effect's m_parentEntity, whose own client (or its pet master's) alone sees an
	// effect no component of which plays for ViewOthers (CODE: observers.playsFor gives the client addresses).
	PrivateTo uint32
}

// KeepPlay keeps a Play-effect action for observers and gives unpredicted effects to the owning client.
func (c *Component) KeepPlay(p Play) {
	var inst *Instance
	if p.Node != nil && p.Node.Class == "STUStatescriptActionEffect" {
		inst = c.Instance(p.Instance)
	}
	others := c.OthersSee == nil || c.OthersSee(p.Node)
	if !others && inst != nil && p.Node.Fields[stuname.M_parentEntity] != nil {
		parent := expr.ToEntity(inst.EvalFieldOf(p.Node.Class, p.Node.Fields, stuname.M_parentEntity, nil, false))
		if expr.ValidEntity(parent) && parent != c.Entity {
			p.PrivateTo = parent
		}
	}
	if c.RecordPlays {
		if others || p.PrivateTo != 0 {
			c.Plays = append(c.Plays, p)
			if c.playedAt == nil {
				c.playedAt = map[int]int{}
			}
			c.playedAt[p.Instance] = c.Now
		} else {
			c.UnseenPlays = append(c.UnseenPlays, p)
		}
	}
	if c.ownerChain || c.OwnerEffectNodes[p.Node] ||
		inst != nil && p.Node.RemoteListed && p.PrivateTo == 0 && (c.Predicted || c.OwnClient) && inst.FromAura() {
		c.OwnerPlays = append(c.OwnerPlays, p)
	}
}

// KeepClientMessage keeps a client-only game message action that has a remote index (from main): as KeepPlay for an entity
// whose actions the other clients are told of, and for a body's own client too while that client predicts it, which does not
// run such a node itself but is told to by the RM item (0x255's 8A3 when the tutorial shows the Sprint icon: 0x1CF then
// highlights it).
func (c *Component) KeepClientMessage(p Play) {
	kept := len(c.OwnerPlays)
	if c.RecordPlays {
		c.KeepPlay(p)
	}
	if (c.Predicted || c.OwnClient) && c.OwnerMessages != nil && len(c.OwnerPlays) == kept {
		c.OwnerPlays = append(c.OwnerPlays, p)
	}
}

// TakeOwnerPlays are the actions kept for the owner since the last call.
func (c *Component) TakeOwnerPlays() []Play {
	plays := c.OwnerPlays
	c.OwnerPlays = nil
	return plays
}

// TakeUnseenPlays are the actions kept for the reels since the last call (UnseenPlays).
func (c *Component) TakeUnseenPlays() []Play {
	plays := c.UnseenPlays
	c.UnseenPlays = nil
	return plays
}

// Playing reports whether the instance ran an action kept for the other clients (Plays) that TakePlays has not taken yet.
func (c *Component) Playing(id int) bool {
	for _, p := range c.Plays {
		if p.Instance == id {
			return true
		}
	}
	return false
}

// PlayedWithin reports whether the instance kept a play for the other clients (Plays) less than ms ago. The frames carry an
// RM item again until the client acknowledges a chunk with it, but only while its instance is held (observers deltaFrame.rm:
// "its instance went"): a Workshop message freed in the tick after its play was lost whenever its first chunk was (the
// parkour's split, frequent mode chunks: no Small/Big Message nor effect sound showed after its first checkpoint, live
// 2026-11-09).
func (c *Component) PlayedWithin(id, ms int) bool {
	at, ok := c.playedAt[id]
	if ok && c.Now-at >= ms {
		delete(c.playedAt, id)
		return false
	}
	return ok
}

// TakePlays are the Play-effect actions run since the last call.
func (c *Component) TakePlays() []Play {
	plays := c.Plays
	c.Plays = nil
	return plays
}

// NewComponent is a component with no instances. Config.Names is required: a component with none was made outside a
// composition root, and it panics.
func NewComponent(cfg Config) *Component {
	if cfg.Names == nil {
		panic("runtime: Config.Names is nil: the composition root (match deps, a command's main, scripttest.Names in a test) gives the tables' names")
	}
	c := &Component{
		Entity: cfg.Entity, FrameMS: cfg.FrameMS, World: cfg.World, registry: cfg.Registry, graphs: cfg.Graphs,
		rand: cfg.Rand, names: cfg.Names, log: cfg.Log, warn: cfg.Warn, role: cfg.Role, Button: NoButton,
		Disabled: map[int][]*State{}, nextID: 1,
	}
	if c.FrameMS == 0 {
		c.FrameMS = 16
	}
	if c.World == nil {
		c.World = &BaseWorld{Warn: cfg.Warn, Rules: cfg.Graphs.Rulesets()}
	}
	if c.rand == nil {
		c.rand = expr.NewRand(1)
	}
	c.rand = drawCounter{c.rand, &c.draws}
	if c.warn == nil {
		c.warn = &expr.Warner{Log: cfg.Log}
	}
	return c
}

// Logf writes a line to the component's log, if it has one.
func (c *Component) Logf(format string, args ...any) {
	if c.log != nil {
		c.log(format, args...)
	}
}

func (c *Component) nextSeq() int {
	c.seq++
	return c.seq - 1
}

// nextBegin numbers a state's begin among the component's, in the order the begins happen.
func (c *Component) nextBegin() int {
	c.begins++
	return c.begins
}

// Begins is how many states began in the component so far: a state whose Begun is above the count taken at some moment began
// since.
func (c *Component) Begins() int { return c.begins }

// LaunchedByOther reports whether an instance was launched on the entity by another entity's graph, neither its own nor its
// controller's (a teleporter's pad runs 0x15F5 on whoever stands on it): its owner's client has nothing to predict it from.
// After glorp-doom's.
func (c *Component) LaunchedByOther(id int) bool {
	inst := c.Instance(id)
	if inst == nil || !inst.Launched || !expr.ValidEntity(inst.From) || inst.From == c.Entity {
		return false
	}
	if w, ok := c.World.(Controlled); ok {
		if controller, known := w.ControllerOf(c.Entity); known && controller == inst.From {
			return false
		}
	}
	return true
}

// Graphs is the graph data the component's SubScripts look graphs up in.
func (c *Component) Graphs() *graph.Store { return c.graphs }

// Warn writes lines about what the server does not model, once each.
func (c *Component) Warn() *expr.Warner { return c.warn }

// Names are the version tables' names the component reads its graphs with.
func (c *Component) Names() *expr.Names { return c.names }

// Changed tells a variable's watchers that it changed, when its value did: an event for each (9).
//
// The same value written again changes nothing a driver's capture holds of it (the value, which captures compare by expr.Same, and
// the links' bindings), so it does not count for Generation, unless the variable has links (a stack's base may move under the
// same value on top) or had no value before (it may be new: a capture holds a variable with no value too). A body's controller
// writes the same values every frame, and each count made the rollback capture the whole component again for no difference.
func (c *Component) Changed(v *Var, before expr.Value) {
	if expr.Same(before, v.Value()) {
		if len(v.Links) > 0 || before == nil {
			c.gen++
		}
		return
	}
	c.gen++
	c.tellWatchers(v)
	c.noteWriter(v)
	c.noteChange(v)
}

// StackMoved tells a variable's watchers that a stack entry went on or came off it, whether its value changed or not (the
// client's link add 0x1ba2b80 and link drop 0x1b743e0 run 0x1ba6e40 with the stack flag, which calls 0x1b8ed40: every
// watcher's dependency-changed, no value compare; the stack-top check depends on the order, not the value).
//
// The same value pushed again changes nothing a driver's capture holds (the value, and the links, whose add and drop count for
// Generation in Link and Unlink), so it does not count: a stack's dependency change pushes again at each one, and on 65d76a569, where
// every move counted, these counts made nearly every capture of a controller's rollback (1,210,809 of 1,210,811 such captures found
// nothing changed, match 3086 replay). A variable with entries under its top counts: the capture sends the value of the links it does
// not send as bindings (driver putVar), which can change under the same top (487,940 of the replay's 4,490,713 same-value moves).
func (c *Component) StackMoved(v *Var, before expr.Value) {
	if !expr.Same(before, v.Value()) {
		c.Changed(v, before)
		return
	}
	if len(v.Links) > 1 {
		c.gen++
	}
	c.tellWatchers(v)
}

// tellWatchers is comp_mark_changed (0x1B8ED40): the watcher array from its last entry down to its first, the place kept
// within the array's count after each one told (0x1B8EE3F), as a watcher told may take watchers out of it. A transition
// node's entry queues the state's check at once (0x1B72630 -> 0x1B71220); an own node's entry its change event, whose
// run tells the class (DependencyChanged).
func (c *Component) tellWatchers(v *Var) {
	for k := len(v.watchers.items) - 1; k >= 0; k = min(k, len(v.watchers.items)) - 1 {
		entry := v.watchers.items[k]
		state := entry.state
		if entry.transitions {
			state.requestCheck()
			continue
		}
		if state.Active && !state.flagsChanged {
			if n, ok := state.H.(WriteNoticer); ok && !n.NoticeWrite(v) {
				continue
			}
			state.flagsChanged = true
			e := c.changedEvent(state)
			if f, ok := state.H.(FrontChanger); ok && f.ChangedAtFront() {
				state.Inst.PostFront(e)
			} else {
				state.Inst.Post(e)
			}
		} else if state.Active && c.told {
			state.Inst.tellPending(Changed, state)
		}
	}
}

// changedEvent is a change event of the state now, in the room of a spent one.
func (c *Component) changedEvent(state *State) *Event {
	e := c.takeSpent()
	if e == nil {
		e = new(Event)
	}
	*e = Event{Time: c.Now, Kind: Changed, State: state}
	return e
}

// takeSpent is a spent event to write anew, nil for none.
func (c *Component) takeSpent() *Event {
	n := len(c.spent)
	if n == 0 {
		return nil
	}
	e := c.spent[n-1]
	c.spent[n-1] = nil
	c.spent = c.spent[:n-1]
	return e
}

// Set sets an entity variable from outside the graphs (the server's own code).
func (c *Component) Set(id int, value expr.Value) {
	target := c.EntityVar(id, true)
	before := target.Value()
	target.SetBase(value)
	c.Changed(target, before)
}

// LogWrites turns the write log (WriteLog) on or off; off, it is emptied.
func (c *Component) LogWrites(on bool) {
	c.writes.on = on
	if !on {
		c.TakeWrites(func(*Var) {})
	}
}

// TakeWrites calls f with each variable written since the last take, in the order of their first write, and empties the log.
func (c *Component) TakeWrites(f func(v *Var)) {
	for _, v := range c.writes.vars {
		v.logged = false
		f(v)
	}
	clear(c.writes.vars)
	c.writes.vars = c.writes.vars[:0]
}

// EntityVar is an entity variable; with create it is made when missing, else nil.
func (c *Component) EntityVar(id int, create bool) *Var {
	found, ok := c.vars.get(id)
	if !ok && create {
		found = newVar(0, id, &c.entityChanges, &c.writes)
		c.vars.set(id, found)
	}
	return found
}

// EntityVars are the entity variables in creation order.
func (c *Component) EntityVars() []*Var { return c.vars.list() }

// EntityVarsByID are the entity variables in the order of their ids (Instance.VarsByID).
func (c *Component) EntityVarsByID() []*Var { return c.vars.keyOrder(cmp.Compare[int]) }

// LastID is the highest instance id the server gives. The client's ids are signed 16-bit words (0xa0f200): synced
// instances are positive, each one past the highest it holds (0xbe80e0), and its own local ones count down from -1
// (0xbe8170). 0x7F is only where its search for a free number starts (0x64ca80).
const LastID = 0x7FFF

// allocateID is the next id round the range 1..LastID that no instance holds and none destroyed holds back (Destroyed);
// false when every one is taken.
func (c *Component) allocateID() (int, bool) {
	for range LastID {
		if c.nextID < 1 || c.nextID > LastID {
			c.nextID = 1
		}
		id := c.nextID
		c.nextID++
		if _, taken := c.instances.get(id); !taken && !c.heldBack(id) {
			return id, true
		}
	}
	return 0, false
}

func (c *Component) heldBack(id int) bool {
	for _, inst := range c.Destroyed {
		if inst.ID == id {
			return true
		}
	}
	return false
}

// Sending is the frames taking the component: every instance it has may now reach a client, and every one destroyed
// since they last took it is gone for the clients.
func (c *Component) Sending() {
	for _, inst := range c.instances.list() {
		inst.Sent = inst.Section == 0 && !inst.Scope // a section's instance and a for-each scope are the server's own: a client makes its own
	}
	c.Destroyed = nil
}

// NoID asks Create for the next free instance id.
const NoID = 0

// OwnerVar is the instance variable that holds the instance's owner (Instance.Owner).
const OwnerVar = 0x1B

// Create makes an instance; with init its Entries are queued at now (they run in its next update). values are
// variables set before that, in the order given. The instance is bound to an owner as the client binds its instances
// (Statescript_AddGraphInstance): the entity values give for OwnerVar, else its parent's owner (a SubScript's child,
// StatescriptNode_AddChildGraph), else the component's entity. A child also takes its parent's instigator.
func (c *Component) Create(g *graph.Graph, id int, parent *Instance, parentState int, values []VarValue, init bool) (*Instance, error) {
	return c.CreateMade(g, id, parent, parentState, values, init, MadeByPacket)
}

// CreateMade is Create with the instance's maker, known before the instance starts, so that nothing in its Init takes it
// for a packet's.
func (c *Component) CreateMade(g *graph.Graph, id int, parent *Instance, parentState int, values []VarValue, init bool, made Maker) (*Instance, error) {
	c.gen++
	if id == NoID {
		free, ok := c.allocateID()
		if !ok {
			return nil, fmt.Errorf("runtime: every instance id up to %d is taken", LastID)
		}
		id = free
	}
	if _, taken := c.instances.get(id); taken {
		return nil, fmt.Errorf("runtime: instance %d exists", id)
	}
	inst := newInstance(c, id, g, parent, parentState)
	inst.Made = made
	c.instances.set(id, inst)
	c.instanceSetID = 0
	c.ofClass = c.ofClass[:0]
	c.Structure++
	c.nextID = max(c.nextID, id+1)
	inst.Owner = c.Entity
	if parent != nil {
		inst.Owner, inst.Instigator = parent.Owner, parent.Instigator
		if state := parent.MadeState(parentState); state != nil {
			inst.ParentCounter = state.Counter
		}
	}
	given := false
	for _, item := range values {
		if e, ok := item.Value.(expr.Entity); ok && item.Scope == expr.InstanceScope && item.ID == OwnerVar && expr.ValidEntity(e.ID) {
			inst.Owner, given = e.ID, true
		}
	}
	if !given && expr.ValidEntity(inst.Owner) {
		values = append([]VarValue{{Scope: expr.InstanceScope, ID: OwnerVar, Value: expr.Entity{ID: inst.Owner}}}, values...)
	}
	if c.PublicDefaults {
		values = append(c.PublicSchema(g), values...)
	}
	for _, item := range values {
		inst.FindVar(item.Scope, item.ID, true).SetBase(item.Value)
	}
	if init {
		inst.Init()
	}
	return inst, nil
}

// VarValue is a variable and the value an instance is created with.
type VarValue struct {
	Scope, ID int
	Value     expr.Value
}

// SchemaValues are the entity variables a statescript schema's entries set (a definition's or a placement's m_initialGlobalValues,
// graph.Body.Schema and graph.Store.SchemaOf), in order: each entry's config var evaluated, an entity reference that names a
// placeable of the map ("m_placeable") the entity place gives it (nil place: the reference is evaluated as any other config var).
// CODE: 0xBE99B4 reads the definition's entries by value (+0x20). The instance data at 0xBEA511 uses +0x30, which for
// STUConfigVarArray calls the value slot at 0x93CB84. Both paths write under {instance 0, the identifier's low 16 bits} with
// 0x1B8D150. An absent value leaves the int 0 that was in the buffer.
func SchemaValues(entries data.List, w *expr.Warner, n *expr.Names, place func(index int) expr.Value) []VarValue {
	var values []VarValue
	for _, entry := range entries {
		o := data.Obj(entry)
		id := int(data.GUID(o["m_decl"]) & 0xFFFF)
		ctx := placementContext{BaseContext: expr.BaseContext{R: expr.NewRand(1), W: w, N: n}, place: place}
		value := expr.Evaluate(o["m_value"], ctx)
		if value == nil {
			value = 0
		}
		values = append(values, VarValue{Scope: expr.EntityScope, ID: id, Value: value})
	}
	return values
}

// SeedEntityVars gives entity variables (SchemaValues) their first values, in order, before the graphs run: the entity's
// initial state, as an instance's creation values are (Create), not a change. The client writes the same values itself at its
// component start, so nothing here is told (no told stamp: a run that reads one in the first frame is the client's own
// prediction) and no watcher is woken (none watches yet). The body's first frame to a client is a full frame and holds them as
// it holds every value; a graph's later write of one is a change as any other.
func (c *Component) SeedEntityVars(values []VarValue) {
	for _, v := range values {
		c.EntityVar(v.ID, true).SetBase(v.Value)
	}
	if len(values) > 0 {
		c.gen++
	}
}

// PublicSchema reads a graph's own instance defaults (m_publicSchema), by the identifier's low word. An entry that yields
// no value leaves the variable unset. CODE: 0xBE9FB0 takes the graph's schema, then 0xBEA030 reads each entry with 0xBE9AC0.
func (c *Component) PublicSchema(g *graph.Graph) []VarValue {
	var values []VarValue
	for _, entry := range data.Lst(data.Obj(g.Fields["m_publicSchema"])["m_entries"]) {
		o := data.Obj(entry)
		id := int(data.GUID(o["m_decl"]) & 0xFFFF)
		if id == 0 {
			continue
		}
		value := graphSchemaValue(o, expr.BaseContext{R: c.rand, W: c.warn, N: c.names})
		if value == nil { // a texture, a bone and the like have no constant: the variable stays unset
			continue
		}
		values = append(values, VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
	}
	return values
}

// graphSchemaValue is the instance initializer at 0xBE9AC0: both reads of m_value use the reference slot (+0x28 at
// 0xBE9B98 and 0xBE9C46), so the instance receives the entire list, including an empty one.
func graphSchemaValue(entry data.Object, ctx expr.Context) expr.Value {
	return expr.EvaluateRef(entry["m_value"], ctx)
}

// GraphOverrides reads an initial graph's instance overrides. Later entries replace earlier values of the same variable.
// When place is set, entity references to a resolved placeable index use its entity id, including references inside lists.
// CODE: the override loops at 0xBEA0A5 (definition) and 0xBEA3FC (placement) both use 0xBE9AC0, like PublicSchema.
func GraphOverrides(entries data.List, warn *expr.Warner, names *expr.Names, place func(index int) expr.Value) []VarValue {
	var values []VarValue
	for _, entry := range entries {
		o := data.Obj(entry)
		id := int(data.GUID(o["m_decl"]) & 0xFFFF)
		ctx := placementContext{BaseContext: expr.BaseContext{R: expr.NewRand(1), W: warn, N: names}, place: place}
		value := graphSchemaValue(o, ctx)
		replaced := false
		for i := range values {
			if values[i].ID == id {
				values[i].Value, replaced = value, true
				break
			}
		}
		if !replaced {
			values = append(values, VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
		}
	}
	return values
}

type placementContext struct {
	expr.BaseContext
	place func(index int) expr.Value
}

func (c placementContext) Native(cfg expr.Config) expr.Value {
	if index, known := cfg["m_placeable"]; known && c.place != nil && cfg["$"] == "STUConfigVarEntityReference" {
		return c.place(data.Int(index))
	}
	return c.BaseContext.Native(cfg)
}

// Instance is the instance with an id.
func (c *Component) Instance(id int) *Instance {
	found, _ := c.instances.get(id)
	return found
}

// Instances are the instances in creation order.
func (c *Component) Instances() []*Instance { return c.instances.list() }

var nextInstanceSetID atomic.Uint64

// InstanceSetID is stable while this component keeps the same list of instances.
func (c *Component) InstanceSetID() uint64 {
	if c.instanceSetID == 0 {
		c.instanceSetID = nextInstanceSetID.Add(1)
	}
	return c.instanceSetID
}

// ownerValue is the component's entity as a value, kept: many reads of a tick ask for it.
func (c *Component) ownerValue() expr.Value {
	if c.owner == nil || c.ownerOf != c.Entity {
		c.owner, c.ownerOf = expr.Entity{ID: c.Entity}, c.Entity
	}
	return c.owner
}

// EntityChanges is Instance.Changes for the entity's own variables.
func (c *Component) EntityChanges() uint64 { return c.entityChanges }

// classStates is the states of one class.
type classStates struct {
	class  string
	states []*State
}

// StatesOf is the component's states of a class, in the order of walking Instances and each one's States, whether on or not. A tick asks
// many times for the few classes that matter to it, of components with hundreds of states, which change far more rarely. The slice is
// never written to: one in hand stays what it was when a state is made.
func (c *Component) StatesOf(class string) []*State { return c.StatesOfAny(class, class) }

// StatesOfAny is StatesOf for the states of any of the classes, in the same walking order; key names the set of them.
func (c *Component) StatesOfAny(key string, classes ...string) []*State {
	for i := range c.ofClass {
		if c.ofClass[i].class == key {
			return c.ofClass[i].states
		}
	}
	return c.gather(key, func(s *State) bool { return s.Node != nil && slices.Contains(classes, s.Node.Class) })
}

// StatesWhere is StatesOfAny for the states that is answers true for, by what never changes of a state (its node, its handler's
// type); key names the question.
func (c *Component) StatesWhere(key string, is func(*State) bool) []*State {
	for i := range c.ofClass {
		if c.ofClass[i].class == key {
			return c.ofClass[i].states
		}
	}
	return c.gather(key, is)
}

func (c *Component) gather(key string, is func(*State) bool) []*State {
	var found []*State
	for _, inst := range c.instances.list() {
		for _, s := range inst.States() {
			if is(s) {
				found = append(found, s)
			}
		}
	}
	c.ofClass = append(c.ofClass, classStates{key, found})
	return found
}

// Destroy ends an instance and the ones below it.
func (c *Component) Destroy(inst *Instance) {
	c.gen++
	if _, ok := c.instances.get(inst.ID); !ok {
		return
	}
	inst.Teardown = true
	for _, child := range c.instances.list() {
		if child.Parent == inst {
			c.Destroy(child)
		}
	}
	for _, state := range inst.States() {
		state.End(false)
	}
	inst.Stopped = true
	inst.setQueue(nil)
	c.instances.delete(inst.ID)
	c.instanceSetID = 0
	c.ofClass = c.ofClass[:0]
	c.Structure++
	if inst.Sent {
		c.Destroyed = append(c.Destroyed, inst)
	}
}

// Releaser is a state class that holds something on other entities while it is on (an ApplyAura's auras).
type Releaser interface {
	// Release lets go of what the state holds; the state is left as it is.
	Release()
}

// Release retires the component and lets go of what its states hold on other entities. An action can destroy its own
// entity during an update. Mark the component retired before releasing its states so the update cannot tick them again.
func (c *Component) Release() {
	if c.released {
		return
	}
	c.released = true
	for _, inst := range c.instances.list() {
		for _, s := range inst.States() {
			if r, ok := s.H.(Releaser); ok && s.Active {
				r.Release()
			}
		}
	}
}

// nextEventTime is the time of the earliest event of any instance; false when none is waiting.
func (c *Component) nextEventTime() (int, bool) {
	if c.eventKnown {
		return c.eventTime, c.eventFound
	}
	best, found := 0, false
	for _, inst := range c.instances.list() {
		if len(inst.queue) > 0 && !inst.Stopped {
			if t := inst.queue[0].Time; !found || t < best {
				best, found = t, true
			}
		}
	}
	c.eventTime, c.eventFound, c.eventKnown = best, found, true
	return best, found
}

// Edge is a logical-button edge.
type Edge struct {
	Button  int
	Pressed bool
}

// edges queues button edges at now on every instance (client routine queues each on all the instances).
func (c *Component) edges(edges []Edge) {
	for _, edge := range edges {
		instances := c.instances.list()
		var block []Event // the new ones in one block: every instance has one, and they run within the frame
		for k, inst := range instances {
			e := c.takeSpent()
			if e == nil {
				if len(block) == 0 {
					block = make([]Event, len(instances)-k)
				}
				e, block = &block[0], block[1:]
			}
			*e = Event{Time: c.Now, Kind: Button, Button: edge.Button, Pressed: edge.Pressed}
			inst.Post(e)
		}
	}
}

// InFrame reports whether the component is running a frame (RunFrame): an event posted now runs in this frame's drain.
func (c *Component) InFrame() bool { return c.running }

// PostEdges queues button edges at the present time for the next frame: a release between two frames that no frame's
// edges carry.
func (c *Component) PostEdges(edges []Edge) { c.edges(edges) }

// RunFrame runs command frame frame: the auras whose life is over end, its edges at 16F, then an update at every due
// event time in [16F, 16F+15] and one at 16F+15.
func (c *Component) RunFrame(frame int, edges []Edge) {
	if c.released {
		return
	}
	c.running, c.ranFrame = true, true
	defer func() { c.running = false }()
	c.deferRuns = 0
	c.Frame = frame
	if c.lateQueued {
		// what the previous frame's late pass queued at its end runs at that time, before this frame's edges
		c.lateQueued = false
		c.update()
		if c.released {
			return
		}
	}
	// what was queued between frames runs first, at the time the last frame ended: the tick's start moves the list to +0xC50
	// and runs it (0xa15670 -> 0xbafaf0)
	c.runTickDeferred()
	c.Now = frame * c.FrameMS
	end := c.Now + c.FrameMS - 1
	c.expire()
	c.edges(edges)
	if hook := c.AfterStart; hook != nil {
		// what the frame's presses begin at its start is over before the facts of the frame's step are written: a state a
		// press begins reads the facts the previous frame left (a hover pressed from the ground meets "in the air" false
		// and waits), and the changes the facts bring act at the start of the frame
		c.AfterStart = nil
		if due, ok := c.nextEventTime(); ok && due <= c.Now {
			c.serverTime = c.Predicted && c.serverOnlyDue()
			c.update()
			c.serverTime = false
			if c.released {
				return
			}
		}
		hook()
	}
	for n := 0; n < 10000; n++ {
		due, ok := c.nextEventTime()
		if !ok || due > end {
			c.Now = end
		} else {
			c.Now = max(due, c.Now)
		}
		c.serverTime = c.Predicted && c.Now < end && c.serverOnlyDue()
		c.update()
		c.serverTime = false
		if c.released {
			return
		}
		if c.Now >= end {
			if due, ok := c.nextEventTime(); !ok || due > end {
				break
			}
		}
	}
	c.Now = end
	// the tick's last pass (0xa15670 LABEL_72, 0xa11520) runs the list at the frame's end time; shortcut: 0xa15670 leaves it to
	// the next tick when its update budget (0.0012 s, checked after the high-priority entities) ran out, which the server
	// cannot know
	c.runTickDeferred()
	if c.orphans > 0 {
		c.SweepIdleSections()
	}
	if len(c.late) == 0 {
		return
	}
	for _, state := range slices.Clone(c.late) {
		if c.released {
			return
		}
		if l, ok := state.H.(Later); ok && state.Active {
			l.Late()
		}
	}
	due, ok := c.nextEventTime()
	c.lateQueued = ok && due <= end
}

func (c *Component) addLate(s *State) {
	if !slices.Contains(c.late, s) {
		c.late = append(c.late, s)
	}
}

func (c *Component) removeLate(s *State) {
	if len(c.late) > 0 {
		c.late = slices.DeleteFunc(slices.Clone(c.late), func(x *State) bool { return x == s })
	}
}

// serverOnlyDue reports whether every event due at now is of a server-only node (a server-only entry's game message, a
// server-only state's timer): events the client never queues, since it runs no server-only node. The client's frame
// (0x1B8C910) runs an update at the time of its earliest due event (0x1B8DE30, a stale one at the frame's start) and its
// states tick there, once a time (0x1B925F0: state +88 against the component's +480). An update the server makes at a time
// only such events are due at is one the client never makes: its states ticking there began a predicted body's states a
// step before the client's (a Practice Range object's server-only ping to graph 0x1CA, node 35, game message
// 0x02400000000000B8, at the start of the frame Doomfist's slam dive arrived in: the 0.1 s landing wait, 0B27 st45, began
// 15 ms early and the crouch it holds ended a frame early; glorp-doom w18, 2026-11-02). In such an update only the
// server-only states tick (Instance.Update); the others tick at the next update, as on the client.
func (c *Component) serverOnlyDue() bool {
	any := false
	for _, inst := range c.instances.list() {
		if inst.Stopped {
			continue
		}
		for _, e := range inst.queue {
			if e.Time > c.Now {
				break
			}
			node := e.Node
			if e.State != nil {
				node = e.State.Node
			}
			if node == nil || !node.ServerOnly {
				return false
			}
			any = true
		}
	}
	return any
}

// watchSet makes a state hear of the next change of the world's entity set (setChanged).
func (c *Component) watchSet(s *State) {
	w, ok := c.World.(SetVersioned)
	if !ok || !s.Active || s.Ending {
		return
	}
	if len(c.setWatchers.list()) == 0 {
		c.setSeen = w.EntitySetVersion() // the state reads the set as it is now
	}
	c.setWatchers.add(watcher{s, s.trying})
}

// setChanged queues a Changed for every state that watches the entity set when the set is another one than they know.
func (c *Component) setChanged() {
	w, ok := c.World.(SetVersioned)
	if !ok {
		return
	}
	version := w.EntitySetVersion()
	if version == c.setSeen {
		return
	}
	c.setSeen = version
	for _, entry := range c.setWatchers.list() {
		state := entry.state
		if entry.transitions {
			state.requestCheck()
		} else if state.Active && !state.flagsChanged {
			state.flagsChanged = true
			state.Inst.Post(c.changedEvent(state))
		}
	}
}

func (c *Component) update() {
	if c.released {
		return
	}
	c.setChanged()
	c.updating++
	defer func() { c.updating-- }()
	for n := 0; n < 1000; n++ {
		for _, inst := range c.instances.list() {
			inst.Update() // one destroyed since the list was made is stopped (Destroy) and does nothing
		}
		if c.released {
			break
		}
		ran := c.runDeferred() // Revisit instances if a deferred state ran.
		if c.released || (!c.runSettles() && !ran) {
			break
		}
	}
}

// RunDue runs the events due by the frame's end between frames: what the server's code set after the frame (a death's dead
// flag) acts in that frame, as when a graph sets it.
func (c *Component) RunDue() {
	if c.released || c.running {
		return
	}
	if due, ok := c.nextEventTime(); ok && due <= c.Now {
		c.update()
	}
}

// Settle runs f once the instances of the update pass that is running have updated, in its deferred phase; at once outside a
// pass. A heal a one-shot ModifyHealth gives waits for it (nodes modifyHealthState.settles): Freezethaw's thaw 0x1A5A n57
// begins the heal s46 and, through the finished plugs of s46, s47 and s48, aborts the frozen body's heal filter n58 (a factor 0
// on healing taken, as the Biotic Grenade's 0C72 n17), all in one update; given at the state's begin, the heal met the filter
// and no frozen body was ever thawed.
func (c *Component) Settle(f func()) {
	if c.updating == 0 {
		f()
		return
	}
	c.settles = append(c.settles, f)
}

// runSettles runs what Settle queued, first in first out, entries added meanwhile included. It reports whether something ran.
func (c *Component) runSettles() bool {
	ran := false
	for len(c.settles) > 0 && !c.released {
		f := c.settles[0]
		c.settles = c.settles[1:]
		f()
		ran = true
	}
	return ran
}

// runDeferred is the client's component deferred phase (0x1B8CC60): it takes the last entry of the component's list until
// the list is empty (entries added meanwhile included), finds the entry's instance by id in the component (0x1B8CCC0; a
// destroyed instance is skipped) and runs it (0x1B92990). It reports whether something ran.
func (c *Component) runDeferred() bool { return c.runList(&c.Deferred, nil) }

// runTickDeferred runs the tick list (TickDeferred) at the component's now: last entry first until it is empty (0xd5b220 /
// 0xd5b670 pop it until it is; 0xd5b6c0 finds the entry's entity and instance by id and posts it, 0x1b92990), each run
// followed by an update at no elapsed time (0xae1500 with 0).
func (c *Component) runTickDeferred() { c.runList(&c.TickDeferred, c.update) }

// maxDeferRuns is how many deferred entries a component runs in one frame (RunFrame, or StartLaunched between frames). A Defer
// whose deferred plug begins it again queues itself again at each run, and the frame never ended: the match's goroutine hung.
// Past it an entry's instance stops instead of running it. The most in the 2026-11-28 recordings' replay windows and the fight
// bench was 1 (probe, 2026-11-30).
const maxDeferRuns = 1 << 10

// runList takes the last entry of a deferred list until the list is empty (entries added meanwhile included), skips one
// whose instance went (found by id in the component) or whose state is off, and runs the others, then after.
func (c *Component) runList(list *[]Deferred, after func()) bool {
	ran := false
	for len(*list) > 0 && !c.released {
		last := (*list)[len(*list)-1]
		*list = (*list)[:len(*list)-1]
		state := last.State
		if inst, ok := c.instances.get(state.Inst.ID); !ok || inst != state.Inst || !state.Active {
			continue
		}
		if c.deferRuns++; c.deferRuns > maxDeferRuns {
			state.Inst.Warn(state.Node).Once("defer runs", "instance %d: more than %d deferred runs in one frame (a Defer that queues itself again): the instance stops",
				state.Inst.ID, maxDeferRuns)
			state.Inst.Stopped = true
			continue
		}
		ran = true
		c.runOwn(state, func() { state.H.Timer(1) })
		if after != nil {
			after()
		}
	}
	return ran
}

// AddDeferred puts a state in the component's deferred list, ordered by priority like the instance list (both insert
// through 0xD5B240).
func (c *Component) AddDeferred(priority float64, counter int, s *State) {
	c.Deferred = append(c.Deferred, Deferred{priority, counter, s, c.Now})
	slices.SortStableFunc(c.Deferred, compareDeferred)
}

// AddTickDeferred puts a state in the tick list (TickDeferred), ordered by priority (0xd5a130 inserts through 0xD5B240 too).
func (c *Component) AddTickDeferred(priority float64, counter int, s *State) {
	c.TickDeferred = append(c.TickDeferred, Deferred{priority, counter, s, c.Now})
	slices.SortStableFunc(c.TickDeferred, compareDeferred)
}

// RemoveDeferred takes a state out of the component's deferred list and its tick list.
func (c *Component) RemoveDeferred(s *State) {
	c.Deferred = slices.DeleteFunc(slices.Clone(c.Deferred), func(d Deferred) bool { return d.State == s })
	c.TickDeferred = slices.DeleteFunc(slices.Clone(c.TickDeferred), func(d Deferred) bool { return d.State == s })
}

// messageNodes keeps, by graph (*graph.Graph), the nodes that can take a game message on the server, in the graph's order: its
// EntryGameMessage nodes and the states that name a message. The graphs do not change, and a message held up for every object of a
// map is looked for in each of their graphs.
var messageNodes sync.Map

// graphMessages is what a graph's nodes can take.
type graphMessages struct {
	nodes     []*graph.Node
	constants map[uint64]bool // the messages they name
	picked    bool            // one of them has its message picked by an expression
}

func messagesOf(g *graph.Graph) *graphMessages {
	if found, ok := messageNodes.Load(g); ok {
		return found.(*graphMessages)
	}
	messages := &graphMessages{constants: map[uint64]bool{}}
	for _, node := range g.Nodes {
		if named := messageNamed(node); !node.ClientOnly && named.has && (node.Class == messageEntryClass || node.IsState()) {
			messages.nodes = append(messages.nodes, node)
			if named.constant == 0 {
				messages.picked = true
			} else {
				messages.constants[named.constant] = true
			}
		}
	}
	messageNodes.Store(g, messages)
	return messages
}

func messageNodesOf(g *graph.Graph) []*graph.Node { return messagesOf(g).nodes }

// mayTake reports whether a graph has a node that can take the message: one that names it, or one whose message an expression
// picks.
func mayTake(inst *Instance, message uint64) bool {
	if inst.messages == nil { // kept: a held message's refresh asks every instance of the entity (RefreshHeld)
		inst.messages = messagesOf(inst.Graph)
	}
	return inst.messages.picked || inst.messages.constants[message]
}

// messageEntries are the EntryGameMessage nodes and active GameMessageEntry states of an instance for a message.
func messageEntries(inst *Instance, message uint64) []*graph.Node {
	var found []*graph.Node
	for _, node := range messageNodesOf(inst.Graph) {
		if !inst.takesEntry(node) || inst.Scope && node.State < 0 || inst.MessageOf(node) != message {
			continue
		}
		if node.Class == messageEntryClass {
			found = append(found, node)
		} else if state := inst.NodeState(node); state != nil && state.Active {
			found = append(found, node)
		}
	}
	return found
}

// SendMessage delivers a game message to every instance of the component (at now). It returns how many nodes get it. A
// message whose parameters carry an instigator (Params.HasInstigator) is delivered with it.
func (c *Component) SendMessage(message uint64, params *Params, sender uint32) int {
	if params != nil && params.HasInstigator {
		return c.SendMessageInstigated(message, params, sender, params.Instigator)
	}
	return c.send(Delivery{Message: message, Params: params, Sender: sender})
}

// SendMessageInstigated is SendMessage with the message's instigator (the client's message +0x9c, set by 0x1ba7e30), which a
// receiving entry's m_out_Instigator takes.
func (c *Component) SendMessageInstigated(message uint64, params *Params, sender, instigator uint32) int {
	return c.send(Delivery{Message: message, Params: params, Sender: sender, Instigator: instigator, HasInstigator: true})
}

func (c *Component) send(d Delivery) int {
	count := 0
	if c.Mirror != nil {
		if to := c.Mirror(d.Message); to != nil && to != c {
			count += to.send(d)
		}
	}
	for _, inst := range c.instances.list() {
		count += c.SendMessageTo(inst, d)
	}
	return count
}

// SendMessageTo delivers a game message to one instance of the component (at now): an aura's 0x0F goes to the instance
// its application made, not to the others of its entity. It returns how many nodes get it.
func (c *Component) SendMessageTo(inst *Instance, d Delivery) int {
	count := 0
	for _, node := range messageEntries(inst, d.Message) {
		sent := d
		if node.Class == messageEntryClass && !inst.filterAtDelivery(node, &sent) {
			continue
		}
		c.post(inst, node, sent)
		count++
	}
	return count
}

func (c *Component) post(inst *Instance, node *graph.Node, d Delivery) {
	sent := d
	sent.Params = cloneParams(d.Params)
	inst.Post(&Event{Time: c.Now, Kind: Message, Node: node, Message: &sent})
}

// Held messages. The client's listener store (add 0xd9a770, best 0xd9ad40, remove 0xd9b440) keeps sources by receiver and
// message. A source is a sending state with its priority, flag and order key, and no state has two. The receiver takes
// the best one its filter admits, and the message is held until the last source goes. A message state takes the best when
// the first one comes, hears of every change after that, down to none (SourceBinder), and takes the best at its begin when
// the message is held already (TakeHeld). A delivery looks for the best when it runs: of two sources of one frame the
// better counts, and when the last has gone nothing is taken.

// HoldMessage raises a source of a message on the component, or renews the one its sender has. A mode holds its messages
// on the players' bodies so, for as long as its StateSendGameMessage is on.
func (c *Component) HoldMessage(d Delivery) { c.hold(d, false) }

// HoldShared is HoldMessage for the component's own states and for the worlds of bodies (Holder). No state waits at an
// entry node (EntryGameMessage), so those get the first source too, one time, as they get a message that is sent. A mode's
// and a map object's signals do not reach them; which of the two the client does was not read.
func (c *Component) HoldShared(d Delivery) { c.hold(d, true) }

func (c *Component) hold(d Delivery, entries bool) {
	d.Held = true
	list := c.held(d.Message)
	had := len(list) > 0
	if at := sourceIndex(list, d.From); at >= 0 {
		// an equal state's add replaces its source (0xd9a770)
		d.Order = list[at].Order
		list[at] = d
	} else {
		if d.Order == 0 {
			d.Order = SourceOrderAt(c.Frame)
		}
		list = append(list, d)
	}
	c.holds.set(d.Message, list)
	if had {
		c.sourcesChanged(d.Message)
		return
	}
	for _, inst := range c.instances.list() {
		for _, node := range messageEntries(inst, d.Message) {
			if entries || node.IsState() {
				c.post(inst, node, d)
			}
		}
	}
}

// Holds reports whether a message is held: some source of it was raised and not dropped.
func (c *Component) Holds(message uint64) bool { return len(c.held(message)) > 0 }

// held is the sources of a held message (none when it is not).
func (c *Component) held(message uint64) []Delivery {
	list, _ := c.holds.get(message)
	return list
}

// DropHeld drops the source that no state raised: the hold of the host itself.
func (c *Component) DropHeld(message uint64) { c.DropFrom(message, SourceKey{}) }

// DropFrom takes away one sender's source of a message, which is held no more when that was the last. The waiting message
// states are told (SourceBinder).
func (c *Component) DropFrom(message uint64, from SourceKey) {
	list := c.held(message)
	at := sourceIndex(list, from)
	if at < 0 {
		return
	}
	list = slices.Concat(list[:at], list[at+1:]) // a new array: the old one may be in use
	if len(list) > 0 {
		c.holds.set(message, list)
	} else {
		c.holds.delete(message)
	}
	c.sourcesChanged(message)
}

// HeldFor is the sources of the message a state's node waits for that pass its filter, the oldest first.
func (c *Component) HeldFor(inst *Instance, node *graph.Node) []Delivery {
	return inst.Admitted(node, c.held(inst.MessageOf(node)))
}

// BestSource is the source of a list that a receiver takes, false for an empty list.
func BestSource(list []Delivery) (Delivery, bool) { return bestSource(list) }

// RefreshHeld gives the source d.From names new parameters and starts nothing anew. The parameters of a
// StateSendGameMessage are expressions, evaluated at each step while it is on (its enter registers for an update every
// frame, 0xd4c050 to 0x1b70090), and the receivers read the best source's newest values.
func (c *Component) RefreshHeld(d Delivery) {
	list := c.held(d.Message)
	at := sourceIndex(list, d.From)
	if at < 0 {
		return
	}
	// no copy: parameters do not change once sent, and the mode's clock message comes here for every entity at each step
	list[at].Params = d.Params
	c.sourcesChanged(d.Message)
}

// sourcesChanged tells the message states on now that wait for a message that its set of sources changed: the client's store tells
// every listener of the record on an add (0xd9a770) and a removal (0xd9b440) through 0x1b713a0, which queues a watch event of kind 9
// on the listener's instance (vt+0x98 with 9, then 0x1b92990) and none while one is queued (the listener's +0x40 bit 0x1000, as a
// Changed event is deduped); the listener looks for its best source with its filter (0xd514b0) when the event runs (OnWatchEvent
// 0xd4ccb0), so a source that goes and one that comes in the same run are one look (a mode's state that holds a message handing it
// to the next state: Control 0xEC2 s3 -> s9 on the spawn doors' 0x702, whose new parameters bind together).
func (c *Component) sourcesChanged(message uint64) {
	for _, inst := range c.instances.list() {
		if !mayTake(inst, message) {
			continue
		}
		for _, state := range inst.States() {
			if !state.Active || state.Inst.MessageOf(state.Node) != message {
				continue
			}
			if _, ok := state.H.(SourceBinder); !ok {
				continue
			}
			if !state.flagsChanged {
				state.flagsChanged = true
				state.Inst.Post(c.changedEvent(state))
			} else if c.told {
				state.Inst.tellPending(Changed, state)
			}
		}
	}
}

// RetestHeld tells every message state that waits on a held message to look at its sources again: what their filters read
// changed while no source did (a player changed team: the custom game role limit's 0C90 n45 takes 0x70B from its own team's
// senders only, and kept the old team's roles, issue: a swapped player could not pick a full role of the team it left).
func (c *Component) RetestHeld() {
	for _, message := range slices.Clone(c.holds.keys) {
		c.sourcesChanged(message)
	}
}

// SourceBinder is a message state that hears of every change of the admitted sources of the message it waits for, down to
// none, as the client's entry does by its watch event (OnWatchEvent 0xd4ccb0
// -> 0xd514b0): sourcesChanged queues a Changed event, and the state's DependencyChanged looks at the sources then.
type SourceBinder interface{ SourcesChanged(sources []Delivery) }

// TakeHeld gives a message state at its begin the message it waits for, if that is held: the best source its filter
// admits, picked when the delivery runs.
func (c *Component) TakeHeld(inst *Instance, node *graph.Node) {
	if d, held := bestSource(c.held(inst.MessageOf(node))); held && !node.ClientOnly {
		c.post(inst, node, d)
	}
}

func cloneParams(p *Params) *Params {
	if p == nil {
		return nil
	}
	out := &Params{ByID: map[int]expr.Value{}, HasWildcard: p.HasWildcard, Wildcard: p.Wildcard}
	for k, v := range p.ByID {
		out.ByID[k] = v
	}
	return out
}

// NodeStateIsOn reports whether the state of a node of an instance is active.
func NodeStateIsOn(inst *Instance, node *graph.Node) bool {
	state := inst.NodeState(node)
	return state != nil && state.Active
}

// Rand is the random source the component's scripts draw from (Config.Rand, else its own stream seeded with 1): the source
// itself, not the counter of the component's draws around it (Draws), so the match's one stream is the one it names.
func (c *Component) Rand() expr.Rand {
	if d, ok := c.rand.(drawCounter); ok {
		return d.r
	}
	return c.rand
}

// Draws counts the random draws the component's scripts made: a SetVar whose value took one marks its variable (Var.Drawn).
func (c *Component) Draws() uint64 { return c.draws }

// drawCounter is a component's random source counting its draws.
type drawCounter struct {
	r expr.Rand
	n *uint64
}

func (d drawCounter) IntRange(lo, hi int) int { *d.n++; return d.r.IntRange(lo, hi) }

func (d drawCounter) FloatRange(a, b float64) float64 { *d.n++; return d.r.FloatRange(a, b) }

// SetOwnerID notes that the entity server the server made for a shot is the entity client on the owner's client: the client made
// its own copy of the projectile under an id of its lease (0xB21790) and wrote that id, not the server's, into the volley's
// made-entity variable (0xAE60F0). Only the newest 64 to 128 are kept: a variable holds the newest shot's.
func (c *Component) SetOwnerID(server, client uint32) {
	if server == 0 || client == 0 {
		return
	}
	if c.ownerIDs == nil || len(c.ownerIDs) >= 64 {
		c.ownerIDsOld, c.ownerIDs = c.ownerIDs, map[uint32]uint32{}
	}
	c.ownerIDs[server] = client
}

// OwnerID is the id the owner's client holds for the server's entity (SetOwnerID); false when none was noted.
func (c *Component) OwnerID(server uint32) (uint32, bool) {
	if id, ok := c.ownerIDs[server]; ok {
		return id, true
	}
	id, ok := c.ownerIDsOld[server]
	return id, ok
}

// TakeServerCause reports, once, whether something the owner's client does not run changed what it runs since the last call:
// the links of a server-only state (graph.Node.ServerOnly) aborted a state that is not server-only at its abort plug, or a
// SetVar ran as a server-only node or from a server-only state's plug. The client cannot have done that itself; it takes such
// a change only when the server's state of it arrives. INFERRED from graph 0xD06 (Doomfist's Rocket Punch): the punch's Wait
// n10, and with it the pin n138 under the stack n22 (var #435, synced to the clients as 0x1B3), ends on a hit through the
// server-only Defer n166 (abort), the server-only TrackRays n156/n157 writing #2413/#2814 (n155/n158) that n10's transition
// n18 reads, or the server-only n100/n161 (abort); a punch that runs out ends on n10's own time, which the client runs too
// (driver.BodyScript.EndedByServerIn).
func (c *Component) TakeServerCause() bool {
	on := c.serverCause
	c.serverCause = false
	return on
}

// SpeedEntry is an entry of the client's game speed list (world +0x188, written by 0xd8e700 from the game speed state's
// begin 0xc87310 and end 0xc874c0, 24 bytes): the speed, the frame the ramp in begins and the one it ends, the frame the
// ramp out begins and the one it ends (End and EndOut 0 while the state is on). Frames are the client's command frames,
// the server's ticks.
type SpeedEntry struct {
	Speed                       float32
	Begin, BeginIn, End, EndOut uint32
}

// ForOwner runs fn with the Play-effect actions it runs kept for the body's own client too (OwnerPlays), for a body a client
// predicts: work the server does that the owner's client does not run itself (a state's enter the client skips when it
// applies the server's record of the state, as the spray's: HYPOTHESIS from its enter 0x97F950, which returns early on a
// virtual test not decoded; seen 2026-11-12, the sprayer heard no spray sound live before and hears it since).
func (c *Component) ForOwner(fn func()) {
	if !c.Predicted || c.ownerChain {
		fn()
		return
	}
	c.ownerChain = true
	defer func() { c.ownerChain = false }()
	fn()
}
