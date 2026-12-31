// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"cmp"
	"fmt"
	"os"
	"slices"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Deferred is a state waiting in an instance's deferred list. At is the clock when it was put there: the time of the timer
// event the client builds for the entry then (0xCC6F60).
type Deferred struct {
	Priority float64
	Counter  int
	State    *State
	At       int
}

func compareDeferred(a, b Deferred) int {
	if a.Priority < b.Priority {
		return -1
	}
	if b.Priority < a.Priority {
		return 1
	}
	return 0
}

// Instance is one graph instance.
type Instance struct {
	Comp  *Component
	ID    int
	Graph *graph.Graph
	// serverRun counts the server-only nodes running now (RunNode): what their links do the clients do not (Component.serverCause).
	serverRun int
	answerNote
	Parent      *Instance
	ParentState int // the parent graph's m_states index of the SubScript state, -1 for none
	// ParentCounter is that state's begin counter when the instance was made (the client's +0x30): the stop finishes the
	// state only in that begin (Component.Stop).
	ParentCounter int
	// Above is the instance a section child (CreateSection) reads one level up when it has no Parent: the instance whose
	// per-target or per-index state made it, on whatever component that is. Nil for none.
	Above *Instance
	// Below are the sections made below this instance (CreateSection), on any component; some may be gone (Held).
	Below []*Instance
	// For is the entity a section child was made for when its component is another entity's (0: the component's own): a per-target
	// state over the players (STUConfigVarGameParticipantsList, their entities) makes its children on each player's entity statescript, which the
	// server runs on the player's body when his controller does not run from its graph (match objectHost.LaunchOn). The child's
	// owner is that entity, as the stock child's is the target's (nodes/pertarget.go): the computer's gallery relays its pick to
	// STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner} (0x265F n29), the player entity's component 44.
	For uint32
	// origin is the state whose plug began the links being followed, through the actions in between too, which follow their
	// plugs with no caller. It tells where an abort comes from (within).
	origin *State
	// via is the node and the plug being followed, joins what arrived at each join so far, by its position (join.go)
	via   joinSource
	joins map[int][]joinSource

	vars    orderedMap[int, *Var]
	states  []*State        // in the order they were made; none is ever taken out
	context InstanceContext // what Context gives for no watcher
	changes uint64          // Changes
	// StateChanges counts what changes a snapshot's view of the instance's states: one on or off, a counter, a state made. A
	// payload changes with none of these, so a snapshot reads the payloads of what it sends every time.
	StateChanges uint64
	// messages is mayTake's messagesOf(Graph), kept
	messages *graphMessages
	// CaptureCache is the driver's, for what its last capture of the instance read (driver.varSegment)
	CaptureCache any
	// RemoteCache is the observers', for what their last snapshot of the instance read (observers.remoteInstanceCache)
	RemoteCache     any
	stateAt         []*State // the same states by index, for MadeState: asked many times a frame
	madeRemoteNodes []*graph.Node
	madeRemoteFor   int      // number of states made when madeRemoteNodes was last filled
	queue           []*Event // in queueRoom, past the queueTaken places whose events ran (takeEvent)
	queueRoom       []*Event
	queueTaken      int
	ticking         []*State
	// tickWalk is on while Update walks ticking: a state that goes off it leaves a hole (nil) there until the walk ends, so
	// the walk's place holds, as the client's linked list's does.
	tickWalk, tickHoles bool
	// polling are the states whose transitions read an answer of the world that is no variable: the client's poll list
	// (+0x200), tried at each update's start (pollStates).
	polling []*State

	Deferred []Deferred
	// deferAdds counts the adds to Deferred in this update (+0x31C, cleared at the update's start 0x1B927D8).
	deferAdds int
	Params    []*Params
	// ButtonListeners are the states that take button edges through a listener they register at their begin instead of
	// through the graph's m_logicalButtonStateIndices (STUStatescriptStateLogicalButtonClientOnly: begin 0xa05bc0 registers, end 0xa05ef0 unregisters,
	// the edge comes in as message 1 = down / 2 = up on slot 18, 0xa061c0). buttonEdge calls their Button hook after the list.
	ButtonListeners []*State
	Stopped         bool
	// answeredNone is set by AnswerNone while the world answers a config var (InstanceContext.Native clears it before).
	answeredNone bool
	Teardown     bool
	// replaying: a jump runs the actions of the states it passes (jump.go); a link into a state is not followed
	replaying   bool
	Initialized bool
	// Updated: the instance had an update (its queued Entries ran); a made instance that never had one has done nothing yet.
	Updated bool
	Start   int
	// Made is who made the instance.
	Made Maker
	// Sent says a frame may have carried the instance to a client (Component.Sending).
	Sent bool

	// IdleStop is the client's instance flag 0x800: the instance stops itself at the end of an update once it is idle (stopIfIdle).
	// The constructor 0x1B90800 sets it from its fifth argument (0x1B90A43); of the makers only the play queue 0x64CD10 passes it
	// on (mgr vt+0x70 0x64C9E0, its third argument = the queued record's byte +200 == 0), and that record's only producer is the
	// PlayScript action 0x906D50 (0x64D2C0), whose byte is the node's m_persistIfIdle (+0xC4). A SubScript's child has it clear
	// (0xD53DF3).
	IdleStop bool
	// startFrame is the command frame of the clock at Init (+0x58 = component +0x1D0, the clock over the frame length).
	startFrame int
	// Launched is a root a PlayScript launch made while the entity ran; Aura the 053 record of the aura whose graph it
	// runs, 0 for none. Either belongs to the entity, not to whoever made it, and goes when it stops itself.
	Launched bool
	// From is the entity whose graph launched a Launched root (the launch's sender; LaunchedByOther).
	From       uint32
	Aura       uint64
	auraLaunch bool
	// ServerRun says no client runs the instance's own flow: the Workshop's executor made it (no client has one,
	// docs/WORKSHOP.md 2), or such an instance launched it (Launch.ServerRun). A client makes its copy from the server's
	// frames, and that copy runs no EntryPlayScript: Init (0x1B93F00) queues only the entries whose vt+0x50 passes, and
	// EntryPlayScript's (0x123CC10) answers false.
	ServerRun bool
	// beginNext: a new aura instance that begins before the entity's next step with what was launched on it
	// (Component.StartLaunched), not in the entity's own frame
	beginNext bool
	// Finished: the graph ran its "action finished" node (STUStatescriptActionCGLogicActionDone, nodes.actionFinished): a Workshop action is over for
	// its rule even while a state of it is still on (Small Message 0x1D7B's remote-sync state n3).
	Finished bool
	// Flow: the graph ran a Workshop flow node (Abort / Loop, nodes.workshopFlow) for its rule's executor.
	Flow Flow
	// AuraSubject is the entity a hosted application of the aura is about (Aura.Subject), 0 for one on its target itself.
	AuraSubject uint32
	// Instigator is the entity its launch or aura names as the one behind it (0: none): its own PlayScript launches and
	// auras pass it on when their nodes name none.
	Instigator uint32
	// Owner is the entity the instance is bound to, its variable 0x1B (OwnerVar): see Create. A graph that writes 0x1B
	// changes the variable, not the owner.
	Owner uint32
	// Expires says the aura ends at Until (ms) once nothing holds it: the life of an application nothing held.
	Expires bool
	Until   int

	holders      []Aura // an aura's: what holds it on (ApplyAura states), each with its newest application
	lives        []int  // an aura's: the end (ms) of each application in force that nothing holds and that has a life
	inForce      any    // an aura's: the holder whose application its 0x0F entries took last (nil: a hit's, or none)
	held         bool   // something held it once
	ownerWritten bool   // a graph wrote 0x1B (OwnerWritten)

	// Section is the number of the per-target plug (m_proxyUniqueID) this instance runs, 0 for a whole graph (section.go).
	Section int
	// Scope says the instance is a for-each element's scope (CreateScope): never sent, no entries.
	Scope bool
	// Orphaned says a per-target state that aborted itself on its begin kept this section running after it ended
	// (Orphan): SweepIdleSections drops it once nothing of it is on.
	Orphaned bool
	// Told says the maker's wire payload names this section child (0xD46790).
	Told bool
	// IndexProxy is the per-target or counted state that made this child.
	IndexProxy *State
	// Unheld says its maker let go of it before a frame could carry it (a counted state aborted by its own begin, Repair
	// Pack 0xEDD n77): its descriptor names its section and no holder. The client copies the descriptor's references into
	// the child's holder list (+0x328, ss_frame_create_instances 0xA0F200), which the maker's drop empties (0xD259F0).
	Unheld bool
}

// Orphan keeps the section running after the per-target state that made it ended (nodes.perTarget).
func (i *Instance) Orphan() {
	i.Orphaned = true
	i.Comp.orphans++
}

// Busy reports whether a state of the instance is on or an event of it is queued (a state its plug just began).
func (i *Instance) Busy() bool { return len(i.queue) > 0 || i.AnyActive() }

// AnyActive reports whether a state of the instance is on.
func (i *Instance) AnyActive() bool {
	for _, st := range i.States() {
		if st.Active {
			return true
		}
	}
	return false
}

// Unsent says the frames never carry the instance: a for-each element's scope, or a section child no mirror names (Told). Each
// client makes its own.
// An orphaned child (Orphan: a Workshop presentation kept past its per-target state) goes to the clients as an instance of
// its own, so it is sent.
func (i *Instance) Unsent() bool { return i.Scope || i.Section != 0 && !i.Told && !i.Orphaned }

// OwnerWritten reports whether a graph wrote the instance's 0x1B, which from then on is a variable like the others.
func (i *Instance) OwnerWritten() bool { return i.ownerWritten }

// Rebody names body where the instance names old as its owner (and in 0x1B), instigator or sender.
func (i *Instance) Rebody(old, body uint32) {
	if i.Owner == old {
		i.Owner = body
	}
	if v := i.FindVar(expr.InstanceScope, OwnerVar, false); v != nil && expr.Same(v.Base(), expr.Entity{ID: old}) {
		v.SetBase(expr.Entity{ID: body})
	}
	if i.Instigator == old {
		i.Instigator = body
	}
	if i.From == old {
		i.From = body
	}
}

func newInstance(c *Component, id int, g *graph.Graph, parent *Instance, parentState int) *Instance {
	return &Instance{Comp: c, ID: id, Graph: g, Parent: parent, ParentState: parentState}
}

// String names the instance for logs.
func (i *Instance) String() string { return "<Instance " + itoa(i.ID) + ">" }

// FindVar is a variable of the entity or this instance; with create the variable is made when it is missing, else
// nil.
func (i *Instance) FindVar(scope, id int, create bool) *Var {
	if scope == expr.EntityScope {
		return i.Comp.EntityVar(id, create)
	}
	found, ok := i.vars.get(id)
	if !ok && create {
		found = newVar(i.ID, id, &i.changes, &i.Comp.writes)
		i.vars.set(id, found)
	}
	return found
}

// Vars are this instance's variables in creation order.
func (i *Instance) Vars() []*Var { return i.vars.list() }

// VarsByID are this instance's variables in the order of their ids: a snapshot's run of them, which sorts by id, made in order.
func (i *Instance) VarsByID() []*Var { return i.vars.keyOrder(cmp.Compare[int]) }

// Changes counts the changes to what a snapshot reads of the instance's variables: a value set, a link added or dropped, a variable
// made. A variable with a link reads its linked state's output, which changes with no write, so a snapshot reads such a one again
// whatever the count says.
func (i *Instance) Changes() uint64 { return i.changes }

// Context is the evaluation context of this instance: variable reads register watcher (a state) when one is given.
func (i *Instance) Context(watcher *State) *InstanceContext {
	switch {
	case watcher == nil: // contexts never change once made, and a tick asks for one per read
		if i.context.inst == nil {
			i.context.inst = i
		}
		return &i.context
	case watcher.Inst == i:
		if watcher.context.inst == nil {
			watcher.context = InstanceContext{inst: i, watcher: watcher}
		}
		return &watcher.context
	}
	return &InstanceContext{inst: i, watcher: watcher}
}

// EvaluateRef is a config var read as a reference (lists stay whole), for list consumers.
func (i *Instance) EvaluateRef(cfg any, watcher *State) expr.Value {
	i.auditRead(cfg, true)
	return expr.EvaluateRef(cfg, i.Context(watcher))
}

// Evaluate is the value of a config var, read as this instance does.
func (i *Instance) Evaluate(cfg any, watcher *State) expr.Value {
	i.auditRead(cfg, false)
	return expr.Evaluate(cfg, i.Context(watcher))
}

// evaluateReading is Evaluate of cfg, whose readings the caller kept (expr.ReadingOf).
func (i *Instance) evaluateReading(cfg any, r expr.Reading, watcher *State) expr.Value {
	i.auditRead(cfg, false)
	return r.Evaluate(i.Context(watcher))
}

// evaluateReadingRef is EvaluateRef of cfg, whose expr.Reading r is.
func (i *Instance) evaluateReadingRef(cfg any, r expr.Reading, watcher *State) expr.Value {
	i.auditRead(cfg, true)
	return r.EvaluateRef(i.Context(watcher))
}

// namedMessage is what a node's m_gameMessage holds: whether it has a config var there, and the message when that is a constant
// (0: an expression picks it).
type namedMessage struct {
	has      bool
	constant uint64
}

// messageNamed is the node's namedMessage, as the node read it once (graph.Node.GameMessage): a message held up for every
// object of a map asks each of them for the message of its nodes at every change.
func messageNamed(n *graph.Node) namedMessage {
	constant, has := n.GameMessage()
	return namedMessage{has: has, constant: constant}
}

// MessageOf is the game message a node names: its constant, or the value of the expression that picks it (a listener of one of two
// messages by a variable).
func (i *Instance) MessageOf(n *graph.Node) uint64 {
	named := messageNamed(n)
	if !named.has || named.constant != 0 {
		return named.constant
	}
	if asset, ok := i.EvalFieldOf(n.Class, n.Fields, "m_gameMessage", nil, false).(expr.Asset); ok {
		return asset.GUID
	}
	return 0
}

// Write is a plain assignment with the value's own type. A variable numbered 0 is none: a frame ends its
// lists of variables with id 0, so none is kept (graph 2B7A's EntryPlayScript names its sender so).
func (i *Instance) Write(target expr.VarRef, ok bool, value expr.Value) {
	if !ok || target.ID == 0 {
		return
	}
	v := i.FindVar(target.Scope, target.ID, true)
	before := v.Value()
	v.SetBase(value)
	if target.Scope == expr.InstanceScope && target.ID == OwnerVar && !i.ownerWritten {
		i.ownerWritten = true
		i.Comp.gen++ // the capture takes 0x1B from now on (OwnerBound), also when this write is its old value (Changed)
	}
	for _, link := range v.Links {
		if link.State.Active {
			link.State.H.VarWritten(v)
		}
	}
	i.Changed(v, before)
}

// WriteNextFrame writes a variable as the client's queued write from a system of the frame (0x1B8D150, kind 4): stamped with
// the clock the frame's Statescript update leaves, 16F+15. Written from inside the frame (a volley's begin: the projectile
// spawn 0xB3E490 -> 0xAE60F0 puts the projectile in m_out_ProjectileID) it runs at the frame's last stop, 16F+15, so the variable's
// watchers and what they begin are in frame F's record: the live client had Doomfist's 0xD0A n66 -> Wait n68 on at the end
// of every press shot's frame (20261108-live_7cc6ed57, 34 of 34 rollbacks; the server's write at 16(F+1) had it off), and
// its n68 still on at shot+3 (p110). Written after the frame (combat's write of its own entity) it is in the past and runs
// at the next frame's first stop (0x1B8DE30).
func (i *Instance) WriteNextFrame(target expr.VarRef, ok bool, value expr.Value) {
	if !ok || target.ID == 0 {
		return
	}
	i.Post(&Event{Time: (i.Comp.Frame+1)*i.Comp.FrameMS - 1, Kind: SetVar, Target: target, Value: value})
}

// WriteQueued writes a variable as the client's queued write does (0x1B8D150 with the ordered queue, its last argument 0):
// the event is stamped with the component's clock (+0x1E0) and put after every event of that time (0x1B8CD30 / 0x1B92990),
// so it lands at the next stop of the component's update. Inside the update that is after what is running now; from outside
// (another entity's graph: the Workshop's Set Ability Cooldown on a body) the clock is where the component's last update left
// it, and the write lands at its next update's first stop, before anything that update runs.
func (i *Instance) WriteQueued(target expr.VarRef, ok bool, value expr.Value) {
	if !ok || target.ID == 0 {
		return
	}
	i.Post(&Event{Time: i.Comp.Now, Kind: SetVar, Target: target, Value: value})
}

// WriteRestarting writes a variable for the server itself. Linked states do not hear of a foreign write (VarWritten),
// which could make them let the variable go: every active Restarter among them goes on from the value instead.
func (i *Instance) WriteRestarting(target expr.VarRef, value expr.Value) {
	if target.ID == 0 {
		return
	}
	v := i.FindVar(target.Scope, target.ID, true)
	before := v.Value()
	v.SetBase(value)
	for _, link := range v.Links {
		if !link.State.Active {
			continue
		}
		if r, ok := link.State.H.(Restarter); ok {
			r.Restart(v)
		}
	}
	i.Changed(v, before)
}

// Changed tells a variable's watchers that it changed.
func (i *Instance) Changed(v *Var, before expr.Value) { i.Comp.Changed(v, before) }

// State is the runtime state of an m_states index, made on first use; nil when the graph has none.
func (i *Instance) State(index int) *State {
	if found := i.MadeState(index); found != nil { // stateAt holds every state states does
		return found
	}
	node := i.Graph.State(index)
	if node == nil {
		return nil
	}
	return i.makeState(new(State), node, index)
}

// MakeStates makes every state of the graph that was not made yet, in index order, in one block: a body holds some 800 of them, each an
// object of its own for the garbage collector when State makes it.
func (i *Instance) MakeStates() {
	var room []State
	for index, node := range i.Graph.States {
		if node == nil || i.MadeState(index) != nil {
			continue
		}
		if room == nil {
			room = make([]State, len(i.Graph.States)-len(i.states))
		}
		i.makeState(&room[0], node, index)
		room = room[1:]
	}
}

func (i *Instance) makeState(found *State, node *graph.Node, index int) *State {
	initState(found, i, node, index, i.Comp.registry.states[node.Class])
	i.states = append(i.states, found)
	i.StateChanges++
	i.Comp.ofClass = i.Comp.ofClass[:0]
	i.Comp.Structure++
	if i.stateAt == nil {
		i.stateAt = make([]*State, len(i.Graph.States))
	}
	i.stateAt[index] = found
	return found
}

// MadeState is the state of the index if it was made (State makes it), nil otherwise.
func (i *Instance) MadeState(index int) *State {
	if index < 0 || index >= len(i.stateAt) {
		return nil
	}
	return i.stateAt[index]
}

// MadeRemoteNodes is the graph's remote state list filtered to states the instance has made, in wire order.
func (i *Instance) MadeRemoteNodes() []*graph.Node {
	count := len(i.states)
	if count != i.madeRemoteFor {
		i.madeRemoteFor = count
		i.madeRemoteNodes = i.madeRemoteNodes[:0]
		for _, node := range i.Graph.RemoteStates() {
			if i.MadeState(node.State) != nil {
				i.madeRemoteNodes = append(i.madeRemoteNodes, node)
			}
		}
	}
	return i.madeRemoteNodes
}

// States are the states made so far, in the order they were made. A state made later goes past the end of the slice, so a caller looping
// over it keeps what it was given.
func (i *Instance) States() []*State { return i.states[:len(i.states):len(i.states)] }

// NodeState is the runtime state of a state node.
func (i *Instance) NodeState(node *graph.Node) *State {
	if node.State == graph.NoState {
		return nil
	}
	return i.State(node.State)
}

// Post queues an event: never in the past, after every event of the same time: from the tail toward the head
// over the events of a later time, linked after the first that is not.
func (i *Instance) Post(e *Event) {
	i.stamp(e)
	at := len(i.queue)
	for at > 0 && i.queue[at-1].Time > e.Time {
		at--
	}
	i.insertEvent(at, e)
}

// stamp readies an event for the queue: told or not, never in the past, its sequence number taken from the component's
// counter (the allocation 0x9781F0 numbers +0x24 from the component's +0x328).
func (i *Instance) stamp(e *Event) {
	e.Told = e.Told || i.Comp.told || !i.Comp.running && e.Kind != Entry
	i.Comp.notePost(e)
	e.Time = max(e.Time, i.Comp.Now)
	e.Seq = i.Comp.nextSeq()
}

// postTransitionAbort queues the abort of a state whose transition was taken, as the client's TryComplete does
// (0x1B71570): mark is the component's event counter read before IsComplete (0x1B715BB). From the queue's tail it finds
// the last event at now, steps toward the head over the events at now numbered from mark on (what the transition's path
// queued: 0x1B71720..0x1B71734, `cmp [event+0x24], edi`) and links the abort after the first one numbered before it
// (0x1B71739 -> 0x1B92AA0); with none, the abort is the new head (0x1B716F4 -> 0x1B92B60). So the state ends before the
// states its path began. Then its finish queued at now is dropped (0x1B71705 -> 0x1B91220: every event of type 0, op 1,
// of the state at that time): the state ends aborted, not finished.
func (i *Instance) postTransitionAbort(s *State, mark int) {
	e := &Event{Time: i.Comp.Now, Kind: StateOp, State: s, Op: Abort}
	i.stamp(e)
	now := e.Time
	k := len(i.queue) - 1
	for k >= 0 && i.queue[k].Time != now {
		k--
	}
	for k >= 0 && i.queue[k].Time == now && i.queue[k].Seq >= mark {
		k--
	}
	at := 0
	if k >= 0 && i.queue[k].Time == now {
		at = k + 1
	}
	i.insertEvent(at, e)
	i.CancelWhere(func(x *Event) bool { return x.Kind == StateOp && x.Op == Finish && x.State == s && x.Time == now })
}

// FrontChanger is a state whose stock dependency hook (slot 25) puts its re-check at the head of its instance's queue, not after
// the events of its time: the selector STUStatescriptStateSwitch (0x1B995C0 -> 0x1B92B60) and the value watch STUStatescriptStateWatch (0x1B98D60 ->
// 0x1B9EF20, an inlined copy of it). The BooleanSwitch's (0x1B991D0) goes in order (0x1B92990).
type FrontChanger interface{ ChangedAtFront() bool }

// TimerChanger is a state whose stock dependency hook (slot 25) posts a timer event of its own, not a change event: its run
// tries the state's transitions after the class's timer (0x1B91690 case 1). The BooleanSwitch's (0x1B991D0: type 1,
// param 1, deduplicated by 0x1B935A0) is one.
type TimerChanger interface{ ChangesByTimer() bool }

// WriteNoticer is a state whose stock dependency hook (slot 25) decides at the write whether the write is a change, and posts
// its change only then: the value watch STUStatescriptStateWatch (0x1B98D60 compares the watched value with the list it saw and returns
// on a write of its own Previous variable). NoticeWrite says whether the write of v posts the change; its drain then follows
// without comparing again.
type WriteNoticer interface{ NoticeWrite(v *Var) bool }

// PostFront queues an event at the head of the queue (0x1B92B60: time max(the clock, its own), linked as the head with no
// compare): it runs next, ahead of an event of an earlier time still queued (one posted at a clock the component has since
// passed) too.
func (i *Instance) PostFront(e *Event) {
	i.stamp(e)
	i.insertEvent(0, e)
}

// tellPending makes the queued events of a kind of a state told. A state has at most one Changed and one Check waiting,
// so a told change that finds one queued posts none of its own and leaves its mark here.
func (i *Instance) tellPending(kind int, s *State) {
	for _, e := range i.queue {
		if e.Kind == kind && e.State == s {
			e.Told = true
		}
	}
}

// cancel drops every queued event of a state.
func (i *Instance) cancel(s *State) {
	i.CancelWhere(func(e *Event) bool { return e.State == s })
}

// CancelWhere drops the queued events that match.
func (i *Instance) CancelWhere(match func(*Event) bool) {
	if slices.ContainsFunc(i.queue, match) {
		i.setQueue(slices.DeleteFunc(i.queue, match))
	}
}

// setQueue gives the instance its waiting events: some of those it had, in the same places from the same first one, or none.
func (i *Instance) setQueue(events []*Event) {
	if events == nil {
		i.queueRoom, i.queueTaken = nil, 0
	}
	i.queue = events
	i.Comp.eventKnown = false
}

// takeEvent drops the queue's head. The others stay where they are: moved up at every event, each of them was a pointer written, which
// costs about 0.1 us while the garbage collector marks. Their room is not lost, insertEvent uses it again.
func (i *Instance) takeEvent() {
	i.queue[0] = nil
	if len(i.queue) == 1 {
		i.queue, i.queueTaken = i.queueRoom[:0], 0
	} else {
		i.queue = i.queue[1:]
		i.queueTaken++
	}
	i.Comp.eventKnown = false
}

// insertEvent puts the event at place at of the queue.
func (i *Instance) insertEvent(at int, e *Event) {
	i.Comp.eventKnown = false
	if i.queueTaken > 0 && at <= len(i.queue)/2 { // the fewer events move: the timers behind stay
		i.queueTaken--
		i.queue = i.queueRoom[i.queueTaken : i.queueTaken+1+len(i.queue)]
		copy(i.queue, i.queue[1:at+1])
		i.queue[at] = e
		return
	}
	if len(i.queue) == cap(i.queue) {
		if i.queueTaken > 0 { // full only past the taken places
			all := i.queueRoom[:i.queueTaken+len(i.queue)]
			n := copy(all, i.queue)
			clear(all[n:])
			i.queue, i.queueTaken = all[:n], 0
		} else {
			i.queueRoom = slices.Grow(i.queue, 1)
			i.queue = i.queueRoom
		}
	}
	i.queue = slices.Insert(i.queue, at, e)
}

// dropBegins drops the begin requests queued at now for these states.
func (i *Instance) dropBegins(states []*State) {
	if len(states) == 0 {
		return
	}
	now := i.Comp.Now
	i.CancelWhere(func(e *Event) bool {
		return e.Kind == StateOp && e.Op == Begin && e.Time == now && slices.Contains(states, e.State)
	})
}

// Timers visits the pending timers and finish requests an owner frame can carry, in queue order.
func (i *Instance) Timers(yield func(*Event) bool) {
	for _, e := range i.queue {
		if e.State != nil && !e.Transient && (e.Kind == Timer || (e.Kind == StateOp && e.Op == Finish)) && e.State.Networked() {
			if !yield(e) {
				return
			}
		}
	}
}

// Queue is the read-only list of waiting events, in the order they will run.
func (i *Instance) Queue() []*Event { return i.queue }

// Postpone moves every event of the component's instances that is due after now ms later: a clock held back (a game speed below
// 1 stretches the waits of the entity it is on). Every event moved by the same amount keeps the queue's order.
func (c *Component) Postpone(ms int) {
	c.eventKnown = false
	for _, inst := range c.instances.list() {
		for _, e := range inst.queue {
			if e.Time > c.Now {
				e.Time += ms
			}
		}
	}
}

func (i *Instance) addTicking(s *State) {
	if !slices.Contains(i.ticking, s) {
		i.ticking = append(i.ticking, s)
	}
}

func (i *Instance) removeTicking(s *State) {
	at := slices.Index(i.ticking, s)
	switch {
	case at < 0:
	case i.tickWalk:
		i.ticking[at], i.tickHoles = nil, true
	default:
		i.ticking = slices.Delete(i.ticking, at, at+1)
	}
}

// pollStates is ss_inst_poll_states (0x1B95C20), at the update's start before the drain (0x1B927C0): every state of the poll
// list tries its transitions (vt+0x148, TryComplete); when the entry at the place changed meanwhile, the place is taken again.
func (i *Instance) pollStates() {
	for k := 0; k < len(i.polling) && !i.Comp.released; k++ {
		s := i.polling[k]
		if !i.Comp.serverTime || s.Node.ServerOnly { // a time the client has no update at (serverOnlyDue)
			s.TryComplete()
		}
		if k < len(i.polling) && i.polling[k] != s {
			k--
		}
	}
}

func (i *Instance) removePolling(s *State) {
	if at := slices.Index(i.polling, s); at >= 0 {
		i.polling = slices.Delete(i.polling, at, at+1)
	}
}

// tickStates is the tick walk (0x1B925F0): every active state of the list whose tick stamp is not the clock is ticked and
// stamped, one begun in this update too (its begin cleared the stamp). The walk reads an entry's next before ticking it, so
// an entry added during the tick of the list's last is left to the next walk, and one added during an earlier entry's tick
// is reached.
func (i *Instance) tickStates() {
	i.tickWalk = true
	FetchStates(i.ticking)
	for k := 0; k < len(i.ticking) && !i.Comp.released; k++ {
		last := k == len(i.ticking)-1
		state := i.ticking[k]
		ticks := state != nil && (!i.Comp.serverTime || state.Node.ServerOnly) // a time the client has no event at (serverOnlyDue)
		if ticks && state.Active && (!state.HasTicked || state.TickedAt != i.Comp.Now) {
			state.TickedAt, state.HasTicked = i.Comp.Now, true
			pop := i.Comp.pushWriter(i, state.Node)
			i.Comp.runOwn(state, state.H.Tick)
			pop()
		}
		if last {
			break
		}
	}
	i.tickWalk = false
	if i.tickHoles {
		i.tickHoles = false
		i.ticking = slices.DeleteFunc(i.ticking, func(s *State) bool { return s == nil })
	}
}

// Init is Init: every Entry that runs on the server is queued at the start time.
func (i *Instance) Init() {
	i.Initialized = true
	i.Start = i.Comp.Now
	i.startFrame = i.Comp.Now / i.Comp.FrameMS
	for _, node := range i.Graph.Entries {
		if node != nil && !node.ClientOnly && isEntryClass(node.Class) && i.takesEntry(node) {
			i.Post(&Event{Time: i.Start, Kind: Entry, Node: node})
		}
	}
}

// Update is one update at the component's now.
func (i *Instance) Update() {
	if i.Stopped || !i.Initialized || i.Comp.released {
		return
	}
	i.Updated = true
	i.deferAdds = 0
	i.pollStates()
	for n := 0; n < 1000; n++ {
		i.drain()
		i.tickStates()
		if i.Comp.released {
			return
		}
		if !i.runDeferred() {
			i.stopIfIdle()
			break
		}
	}
}

// stopIfIdle is 0x1B95440, at the end of an update whose deferred phase queued nothing (0x1B927C0): an instance with IdleStop,
// nothing in its queue (+0xD8 == 0), not stopped, initialised, no entry of its graph left that it has not taken and that is no
// message or play entry (0x1B935D0 over +0x2E0, the classes by 0xF5B660), two frames past its start (+0x58 + 1 below the
// component's frame, else nothing this time) and no state on in m_states stops itself (vt+0x170, the stop 0x1B95240).
func (i *Instance) stopIfIdle() {
	if !i.IdleStop || len(i.queue) > 0 || i.Stopped || !i.Initialized || i.entryLeft() {
		return
	}
	if i.startFrame+1 >= i.Comp.Now/i.Comp.FrameMS {
		return
	}
	for _, s := range i.stateAt {
		if s != nil && s.Active {
			return
		}
	}
	i.Comp.Stop(i)
}

// entryLeft reports whether the graph has an entry the instance has not taken that holds it on (0x1B935D0): one Init did not
// queue (another section's, takesEntry; the init 0x1B93F00 marks +0x2E0 for each it queues) that is no
// STUStatescriptEntryGameMessage or STUStatescriptEntryPlayScript (0xF5B660: every other class holds it, the client-shared
// variables entry and the subscript entry included). The entries Init queued have run once the queue is empty; a client-only
// one the client takes too.
func (i *Instance) entryLeft() bool {
	for _, node := range i.Graph.Entries {
		if node == nil || node.Class == messageEntryClass || node.Class == playEntryClass {
			continue
		}
		if !isEntryClass(node.Class) || !i.takesEntry(node) {
			return true
		}
	}
	return false
}

// drain is the client's drain (0x1B921F0): it re-reads the queue head after every event and runs each event due by now
// (read once), so an event posted at now while draining (a Wait whose timeout is 0, OnEnter 0x1B97570 -> 0x1B712E0) runs
// in the same update, not the next frame. The count of events is per event time: it starts again whenever the next
// event's time differs from the last one's (0x1B922EB..0x1B922F7); past 1000 at one time the instance is stopped
// (0x1B92430: log, vt+0x170).
func (i *Instance) drain() {
	now := i.Comp.Now
	count := 0
	last, seen := 0, false
	for len(i.queue) > 0 && i.queue[0].Time <= now && !i.Stopped && !i.Comp.released {
		event := i.queue[0]
		i.takeEvent()
		if !seen || event.Time != last {
			last, seen, count = event.Time, true, 0
		}
		count++
		if count > eventsPerTime {
			i.Comp.Logf("[script] instance %d: too many events at %d ms (graph %s %s)", i.ID, now, graphName(i.Graph), eventNode(event))
			i.Stopped = true
			i.Comp.eventKnown = false
			return
		}
		i.dispatch(event)
		// a button edge and a variable's change are done once run (dispatchNow reads the event before the class's code runs): the
		// component posts them again (spent), unless a watched run noted it (notePost), which keeps it until the run ends
		if (event.Kind == Button || event.Kind == Changed) && !i.Comp.watching {
			event.State = nil // the state may be gone before the event is posted again
			i.Comp.spent = append(i.Comp.spent, event)
		}
	}
}

// eventNode names the node an event belongs to for the "too many events" log ("n<pos>" of its state, else of its entry), so
// a test can tell a known loop from a new one.
func eventNode(e *Event) string {
	switch {
	case e.State != nil && e.State.Node != nil:
		return "n" + itoa(e.State.Node.Pos)
	case e.Node != nil:
		return "n" + itoa(e.Node.Pos)
	}
	return "n?"
}

func graphName(g *graph.Graph) string {
	if g == nil {
		return "?"
	}
	return fmt.Sprintf("0x%X", g.Index)
}

func (i *Instance) dispatch(e *Event) {
	i.Comp.underTold(e.Told, func() { i.dispatchNow(e) })
}

func (i *Instance) dispatchNow(e *Event) {
	state := e.State
	if state != nil {
		defer i.Comp.pushWriter(state.Inst, state.Node)()
	}
	switch e.Kind {
	case StateOp:
		if e.Op == Begin {
			state.Begin(0)
		} else {
			state.End(e.Op == Finish)
		}
	case Timer:
		if state.Active {
			state.H.Timer(e.Param)
			state.TryComplete()
		} else {
			state.H.TimerInactive(e.Param)
		}
	case Check:
		state.flagsCheck = false
		if state.Active {
			state.TryComplete()
		}
	case Changed:
		// a change event runs the class's hook alone (0x1B91690 case 9: vt+0xC8, no TryComplete); a class whose hook posts
		// a timer instead has that timer's run try the transitions after it (case 1: vt+0x90, then vt+0x148)
		state.flagsChanged = false
		if state.Active {
			state.H.DependencyChanged()
			if t, ok := state.H.(TimerChanger); ok && t.ChangesByTimer() {
				state.TryComplete()
			}
		}
	case Entry:
		i.RunNode(e.Node, nil)
	case SetVar:
		i.Write(e.Target, true, e.Value)
	case Button:
		i.buttonEdge(e.Button, e.Pressed)
	case Message:
		owner := e.Message != nil && i.Comp.OwnerMessages[e.Message.Message]
		i.Comp.ownerChain = owner
		i.deliver(e)
		i.Comp.ownerChain = false
	}
}

// buttonEdge is event 8, the case 0x1B91A86 of the dispatch 0x1B91690: the held list changes (0x1B8E320), the states that
// wait on a button condition try their transitions (ifButtonEdge, graph record +0xC0), and last every state of
// m_logicalButtonStateIndices (record +0xD0: LogicalButton, Ability) gets its button hook, slot +0x128, on or off.
func (i *Instance) buttonEdge(button int, pressed bool) {
	c := i.Comp
	c.Button, c.ButtonDown = button, pressed
	if pressed && !slices.Contains(c.Held, button) {
		c.Held = append(c.Held, button)
	} else if !pressed {
		if at := slices.Index(c.Held, button); at >= 0 {
			c.Held = slices.Delete(c.Held, at, at+1)
		}
	}
	i.ifButtonEdge(button)
	for _, index := range i.Graph.ButtonStates {
		if state := i.State(data.Int(index)); state != nil {
			state.H.Button(button, pressed)
		}
	}
	for _, state := range slices.Clone(i.ButtonListeners) {
		state.H.Button(button, pressed)
	}
	c.Button = NoButton
}

// ifButtonEdge lets the states that wait on a button condition of this edge try their transitions (client 0x1B91AC1 to
// 0x1B91BAF, the match 0x1B8F110). m_logicalButtonConditionIndices holds m_nodes indices (read through the element array,
// 0xF52FA0 at 0x1B91B13); 12 graphs have such conditions, and each one's list names all of them. The active states of a
// matching node's m_interestedStateIndices run TryComplete (slot +0x148, 0x1B71570) at once, while Comp.Button is still
// the edge. Nothing is queued: a transition that is not taken now waits for its next check.
func (i *Instance) ifButtonEdge(button int) {
	edge := "m_buttonComingUp"
	if i.Comp.ButtonDown {
		edge = "m_buttonGoingDown"
	}
	for _, rid := range i.Graph.ButtonConditions {
		node := i.Graph.ByRID(data.Int(rid))
		if node == nil || expr.Int(i.EvalFieldOf(node.Class, node.Fields, "m_logicalButton", nil, false)) != button {
			continue
		}
		if !data.Truthy(node.Fields["m_buttonIsDown"]) && !data.Truthy(node.Fields["m_buttonIsUp"]) && !data.Truthy(node.Fields[edge]) {
			continue
		}
		for _, index := range data.Lst(node.Fields["m_interestedStateIndices"]) {
			if state := i.MadeState(data.Int(index)); state != nil && state.Active {
				state.TryComplete()
			}
		}
	}
}

// runDeferred is the deferred phase (0x1B928F0): from the last entry down, each entry's timer event (built when the entry was
// made, 0xCC6F60: type 1, param 1, the clock then) is queued with the FIFO insert (0x1B92990), after what the ticks queued at
// now; the update then drains it, the state's timer and then its transitions (0x1B91690 case 1). It reports whether it
// queued something.
func (i *Instance) runDeferred() bool {
	if len(i.Deferred) == 0 {
		return false
	}
	work := i.Deferred
	i.Deferred = nil
	for k := len(work) - 1; k >= 0; k-- {
		state := work[k].State
		i.Post(&Event{Time: work[k].At, Kind: Timer, State: state, Param: 1, Told: state.Told || state.Polled})
	}
	return true
}

// maxDeferAdds is how many states an instance's deferred list takes in one update (0x1B90D20 against 0x1F4).
const maxDeferAdds = 500

// AddDeferred puts a state in the deferred list, ordered by priority, up to maxDeferAdds in one update.
func (i *Instance) AddDeferred(priority float64, counter int, s *State) {
	if i.deferAdds >= maxDeferAdds { // 0x1B90D3E: the add is dropped with a log, no more
		i.Comp.Logf("[script] instance %d: more than %d deferred states in one update (graph %s)", i.ID, maxDeferAdds, graphName(i.Graph))
		return
	}
	i.deferAdds++
	i.Deferred = append(i.Deferred, Deferred{priority, counter, s, i.Comp.Now})
	slices.SortStableFunc(i.Deferred, compareDeferred)
}

// RemoveDeferred takes a state out of the deferred list.
func (i *Instance) RemoveDeferred(s *State) {
	i.Deferred = slices.DeleteFunc(slices.Clone(i.Deferred), func(d Deferred) bool { return d.State == s })
}

// accepts is the server's node filter: everything that is not client-only.
func accepts(node *graph.Node) bool { return node != nil && !node.ClientOnly }

// Follow follows a plug of a node. It reports whether a link was taken.
func (i *Instance) Follow(node *graph.Node, path string, caller *State) bool {
	links, plug := node.PlugLinks(path)
	if !plug {
		return false
	}
	before := i.via
	i.via = joinSource{node.Pos, path}
	defer func() { i.via = before }()
	return i.followLinks(links, caller)
}

// maxFollowDepth is how deep plugs may be followed within each other (FollowPlug inside FollowPlug, through the actions they
// run and the states that follow a plug as a link enters them). Graph data whose links loop with no state begin between them
// recursed until the goroutine's stack overflowed, a fatal error no recover catches, and the process's every match ended with
// it. Past it the instance stops, as drain's event limit stops it. The deepest in the 2026-11-28 recordings' replay windows and
// the fight bench was 24 (probe, 2026-11-30); a level takes about 760 bytes of stack.
const maxFollowDepth = 1 << 12

// FollowPlug follows the links of a plug object (a plug in a list field, such as a transition plug).
func (i *Instance) FollowPlug(plug data.Object, caller *State) bool {
	return i.followLinks(graph.LinksOf(plug), caller)
}

func (i *Instance) followLinks(links []graph.Link, caller *State) bool {
	c := i.Comp
	if c.follows >= maxFollowDepth {
		i.Warn(nil).Once("follow depth", "instance %d: plugs followed more than %d deep (links that loop): the instance stops", i.ID, maxFollowDepth)
		i.Stopped = true
		return false
	}
	c.follows++
	defer func() { c.follows-- }()
	if caller != nil {
		before := i.origin
		i.origin = caller
		defer func() { i.origin = before }()
	}
	taken := false
	for _, link := range links {
		if i.Stopped {
			break
		}
		var target *graph.Node
		if link.Pos >= 0 {
			target = i.Graph.Node(link.Pos)
		}
		if target == nil {
			taken = true
			continue
		}
		if !accepts(target) {
			continue
		}
		if target.IsState() && i.replaying {
			taken = true // a jump's replay of its chain's actions (jump.go): the chain holds the states they would begin
			continue
		}
		if target.IsState() {
			// An entity can destroy itself and still finish its action chain (10FF n5).
			if i.Comp.released {
				continue
			}
			if state := i.NodeState(target); state != nil {
				if link.Input == abortPlug && state.Active && !i.within(state.Node, i.origin) {
					state.plugAborted, state.AbortedFrom = true, i.origin
				}
				if link.Input == abortPlug && state.Active && !state.Node.ServerOnly && i.serverOrigin() {
					i.Comp.serverCause = true // Component.TakeServerCause
					eventlog.ServerEnd(i.Comp.Frame, i.Graph.Index, state.Node.Pos)
				}
				if state.H.PlugEnter(link.Input) {
					taken = true
				}
			}
			continue
		}
		var who *State
		if !target.IsAction() {
			who = caller
		}
		if i.RunNode(target, who) {
			taken = true
		}
	}
	return taken
}

// FollowStates are the states a subgraph plug lists (m_subgraphStateIndices).
func (i *Instance) FollowStates(node *graph.Node, path string) []*State {
	plug := node.Field(path)
	if !graph.IsPlug(plug) {
		return nil
	}
	var found []*State
	for _, index := range data.Lst(plug.(data.Object)[subgraphStates]) {
		if index == nil {
			continue
		}
		if state := i.State(data.Int(index)); state != nil {
			found = append(found, state)
		}
	}
	return found
}

// ExitSubgraph aborts the states of a subgraph and drops their begins queued at now; not while the
// instance is torn down.
func (i *Instance) ExitSubgraph(node *graph.Node, path string) {
	if i.Teardown {
		return
	}
	states := i.FollowStates(node, path)
	for _, state := range states {
		if state.Active {
			state.End(false)
		}
	}
	i.dropBegins(states)
}

// entryAdmits reports whether a message node's m_filter lets the delivery's sender through; no filter, or a world that
// tests none (EntryFilterer), does. The client tests before anything of the entry runs (0x1b91f6f, before the parameters
// are bound) and skips the test for the invalid sender (0x1b91f8f). Message states take it per source of a held message
// (Admitted).
func (i *Instance) entryAdmits(node *graph.Node, d *Delivery) bool {
	filter, ok := node.Field("m_filter").(data.Object)
	if !ok || d.Sender == 0 {
		return true
	}
	w, ok := i.Comp.World.(EntryFilterer)
	return !ok || w.PassesEntryFilter(i, filter, d.Sender)
}

// filterAtDelivery is a message entry's filter test when a game message is delivered to the instance: the client's delivery
// 0x1B91D70 tests the entry's m_filter (+0xC0) against the sender then (0x1B91F6F), with the message's parameters, before it
// queues the bindings and the entry (instance slot 53), so what the events between the delivery and the entry's run change
// does not undo it. It reports whether the entry takes the message, and marks it tested.
func (i *Instance) filterAtDelivery(node *graph.Node, d *Delivery) bool {
	i.Params = append(i.Params, d.Params)
	admits := i.entryAdmits(node, d)
	i.Params = i.Params[:len(i.Params)-1]
	d.Filtered = admits
	return admits
}

// Admitted is a new list of the sources the node's filter lets through, in order. A listening state of the client
// (0xd514b0) asks twice with its filter, for the best source (0xd9ad40, called at 0xd5165f) and for the list it joins and
// counts (0xd9aa50). Both test every source (vt+0x150, at 0xd9afa5 and 0xd9ac04) with that source's sender as the
// candidate and its state as the context (+0x4f8). So a refused source is neither the best nor joined nor counted, while
// another one may be.
func (i *Instance) Admitted(node *graph.Node, list []Delivery) []Delivery {
	if _, ok := node.Field("m_filter").(data.Object); !ok {
		return slices.Clone(list)
	}
	var admitted []Delivery
	for k := range list {
		i.Params = append(i.Params, list[k].Params)
		if i.entryAdmits(node, &list[k]) {
			admitted = append(admitted, list[k])
		}
		i.Params = i.Params[:len(i.Params)-1]
	}
	return admitted
}

// Warn is the component's Warner at the instance's graph and the node (nil: none): its lines name them, and each graph
// warns once of a kind.
func (i *Instance) Warn(node *graph.Node) *expr.Warner {
	if i == nil || i.Comp == nil {
		return nil
	}
	index, pos := -1, -1
	if i.Graph != nil {
		index = i.Graph.Index
	}
	if node != nil {
		pos = node.Pos
	}
	return i.Comp.warn.At(i.Comp.Entity, index, pos)
}

// RunNode runs an action, condition or entry now; it reports whether it took a path.
func (i *Instance) RunNode(node *graph.Node, caller *State) bool {
	i.Comp.gen++
	if i.Comp.Ran != nil {
		i.Comp.Ran(i, node)
	}
	if hook := RanHook; hook != nil {
		hook(i, node)
	}
	if i.Comp.Trace != nil {
		i.Comp.Trace(fmt.Sprintf("i%d t%d run n%d %s", i.ID, i.Comp.Now, node.Pos, node.Class))
	}
	handler := i.Comp.registry.handlers[node.Class]
	if sink := Census; sink != nil && !isEntryClass(node.Class) && node.Class != messageEntryClass {
		i.censusRan(sink, node)
	}
	if i.replaying && makers[node.Class] { // a jump's replay makes nothing a passed lesson made (jump.go)
		i.Follow(node, "m_outPlug", nil)
		return true
	}
	if handler == nil {
		if !isEntryClass(node.Class) && node.Class != messageEntryClass {
			i.Warn(node).Once(node.Class, "node class %s has no model: it only follows m_outPlug", node.Class)
		}
		i.Follow(node, "m_outPlug", nil)
		return true
	}
	if node.ServerOnly {
		i.serverRun++
		defer func() { i.serverRun-- }()
	}
	if node.Class == setVarClass && i.serverOrigin() {
		i.Comp.serverCause = true // Component.TakeServerCause: a variable the clients read, written by what they do not run
	}
	defer i.Comp.pushWriter(i, node)()
	return handler(i, node, caller)
}

func (i *Instance) deliver(e *Event) {
	node := e.Node
	if node == nil {
		return
	}
	d := e.Message
	admitted := false
	if d.Held {
		// the best source counts when the event runs, as the client picks it at the entry's refresh
		list := i.Comp.held(d.Message)
		if node.IsState() {
			list, admitted = i.Admitted(node, list), true
		}
		best, held := bestSource(list)
		if !held { // dropped before this ran, or the filter lets none through
			return
		}
		d = &best
	}
	i.Params = append(i.Params, d.Params)
	defer func() { i.Params = i.Params[:len(i.Params)-1] }()
	if !admitted && !d.Filtered && !i.entryAdmits(node, d) {
		return
	}
	if node.IsState() {
		if state := i.NodeState(node); state != nil && state.Active {
			state.H.Message(d.Message, d.Params, d.Sender)
		}
		return
	}
	if i.Comp.Ran != nil {
		i.Comp.Ran(i, node)
	}
	if hook := RanHook; hook != nil {
		hook(i, node)
	}
	// the sender goes to the variable m_out_Sender names (graph 0x46: 0x1F71); a play entry skips a null sender (its binding
	// 0x1b95960 compares message +0x98 with the null entity 0x3241288 before the write at 0x1b95b46; the message entry's
	// 0x1b955f0 writes it unchecked)
	if node.Class == messageEntryClass || (node.Class == playEntryClass && d.Sender != expr.InvalidEntity) {
		if target, has := expr.Lvalue(node.Field("m_out_Sender")); has {
			i.Write(target, true, expr.Entity{ID: d.Sender})
		}
	}
	// m_out_Instigator takes the message's instigator, whatever sent it (the entry binding 0x1b955f0: field +0xb0 <- message +0x9c, no
	// condition); a message without a valid one carries its sender there (0x1ba7e60/0x1ba7e30)
	// m_out_InstigatorMaster (+0xb8) then takes instance vt+0x1e0(message +0x9c) (0x1b958bc..0x1b958dc); the instance vtable 0x27aee28 has
	// one implementation of that slot, 0x1b92fd0, which returns the id it is given: the same instigator
	if node.Class == messageEntryClass {
		by := d.Sender
		if d.HasInstigator && d.Instigator != expr.InvalidEntity {
			by = d.Instigator
		}
		for _, field := range [...]string{"m_out_Instigator", "m_out_InstigatorMaster"} {
			if target, has := expr.Lvalue(node.Field(field)); has {
				i.Write(target, true, expr.Entity{ID: by})
			}
		}
	}
	for _, item := range data.Lst(node.Field("m_params")) {
		o, ok := item.(data.Object)
		if !ok {
			continue
		}
		target, ok := expr.Lvalue(o["m_out_Var"])
		key := int(data.GUID(o["m_def"]) & 0xFFFF)
		// a parameter the message does not have leaves its variable alone: the binding (0x1b955f0, 0x1ba7b80) loops over
		// what the message has
		if value, has := d.Params.ByIDOK(key); has && ok {
			i.Write(target, true, value)
		}
	}
	i.Follow(node, "m_outPlug", nil)
}

// memberAborted tells the instance's other active states that one of them was ended from outside at its abort plug
// (MemberAborter).
func (i *Instance) memberAborted(member *State) {
	for _, state := range i.States() {
		if state == member || !state.Active {
			continue
		}
		if m, ok := state.H.(MemberAborter); ok {
			m.MemberAborted(member)
		}
	}
}

// Within reports whether a state is the node's own or runs under one of its subgraph plugs, at any depth.
func (i *Instance) Within(node *graph.Node, s *State) bool { return i.within(node, s) }

// within is Within; false for no state. An abort that comes from there is the state's own doing, as when a gate in its
// subgraph leaves, and none from outside. It walks the graph's nodes, since asking for the states would make them.
func (i *Instance) within(node *graph.Node, s *State) bool {
	if s == nil {
		return false
	}
	if s.Node == node {
		return true
	}
	seen := map[int]bool{}
	todo := []*graph.Node{node}
	for len(todo) > 0 {
		from := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, field := range from.Fields { // the plugs that are fields themselves, none inside a list or an object
			plug := data.Obj(field)
			if data.Str(plug["$"]) != subgraphClass {
				continue
			}
			for _, item := range data.Lst(plug[subgraphStates]) {
				index := data.Int(item)
				if index == s.Index {
					return true
				}
				if seen[index] {
					continue
				}
				seen[index] = true
				if child := i.Graph.State(index); child != nil {
					todo = append(todo, child)
				}
			}
		}
	}
	return false
}

// answerNote records how the last config var the instance asked was answered (AnswerNone, the class default).
type answerNote struct {
	answeredDefault bool
}

// nativeCensus is the opt-in log of every config var answered null or by its class default (OW174_NATIVECENSUS=on).
var nativeCensus = os.Getenv("OW174_NATIVECENSUS") == "on"

// serverOrigin reports whether what runs now runs under a server-only node: a server-only node's own run, or the links of a
// server-only state (Component.TakeServerCause).
func (i *Instance) serverOrigin() bool {
	return i.serverRun > 0 || i.origin != nil && i.origin.Node != nil && i.origin.Node.ServerOnly
}
