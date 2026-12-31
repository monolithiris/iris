// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
	"reflect"
	"slices"
	"strings"
)

// Hooks are what a state class does at the points the runtime calls it. The plain state does nothing, which is what
// the presentation classes (UXPresenter, DataFlowMapping, Effect, ...) do on a server. A class embeds Base and
// overrides the hooks it has; the client's vtable offsets are in the comments.
type Hooks interface {
	// OnBegin runs at a begin, before the base plugs (vt+0xB8).
	OnBegin()
	// OnEnter runs at a begin that the state is not active for yet (vt+0x60).
	OnEnter()
	// Reentry is a begin while active (vt+0x68).
	Reentry()
	// OnEnd is OnFinish/OnAbort and OnEnd (vt+0xA0/0xA8, vt+0xB0).
	OnEnd(finished bool)
	// Timer is a timer of an active state (vt+0x90).
	Timer(param int)
	// TimerInactive is a timer of an inactive state (vt+0x98).
	TimerInactive(param int)
	// Tick runs once per update while the state is registered as ticking (vt+0x70); a polled state re-checks.
	Tick()
	// DependencyChanged is a variable the class read changing (vt+0xC8); one only its transitions read checks them instead.
	DependencyChanged()
	// Button is a logical-button edge (vt+0x128), active or not.
	Button(button int, pressed bool)
	// Message is a game message for this state (GameMessageEntry).
	Message(message uint64, params *Params, sender uint32)
	// VarWritten is someone writing a variable this state is linked to (vt+0xD0).
	VarWritten(v *Var)
	// StackChanged is an entry pushed on or popped from a stack variable this state is on (vt+0xD8).
	StackChanged(v *Var)
	// Output is the value this state gives a variable it is linked to (vt+0x188).
	Output(slot int) expr.Value
	// Payload is the class's owner-frame payload, as the values the encoder writes.
	Payload() Payload
	// PlugEnter is a link entering the state (base client routine): the abort plug asks for an abort, others a begin.
	PlugEnter(inputPath string) bool
}

// Restarter is a state that can go on from a new value of a variable it is linked to, even where its own rule for
// foreign writes lets the variable go (a ChaseVar with m_onVarInterrupt 0). Only Instance.WriteRestarting, the way of
// the debug commands, asks it; no graph does.
type Restarter interface{ Restart(v *Var) }

// Payload is a state's owner-frame payload: field names to values the encoder writes (bool, int, float64, Vec3,
// nil, slices).
type Payload map[string]any

// PayloadItem is one payload field.
type PayloadItem struct {
	Name  string
	Value any
}

// ItemPayload is a class that builds its payload as the sorted list directly (no map made per snapshot): the hot per-tick
// classes. Its list is exactly Payload's fields sorted by name.
type ItemPayload interface {
	PayloadItems() []PayloadItem
}

// OutputLinker is a state class whose client copy links the output of the slot to its variable itself, at its begin, on every
// client that runs it (a remote-synced state runs on the clients that do not own the body too), so a frame should give that
// variable bound to the client's copy of the state, with the value under it: a frame with the value alone cuts the client's
// link (the store 0x1BA78A0 -> 0x1BA7420), and the variable then holds the server's value instead of the copy's.
type OutputLinker interface {
	LinksOutput(slot int) bool
}

// RemotePayloader is a state whose payload to the clients that do not own it is not its payload now: false for the latter. The map is
// never written once returned: a payload that changed is a new one.
type RemotePayloader interface {
	RemotePayload() (Payload, bool)
	// JoinItems is what a client first told of the state now is told instead, sorted by name: where it stands by now.
	JoinItems() []PayloadItem
}

// RemoteItems is a remote payload of the state as the list sorted by name, the one list while the payload is the same map.
func (s *State) RemoteItems(p Payload) []PayloadItem {
	if of := reflect.ValueOf(p).Pointer(); s.remoteOf == nil || reflect.ValueOf(s.remoteOf).Pointer() != of {
		s.remoteOf, s.remoteItems = p, PayloadItemsOf(p)
	}
	return s.remoteItems
}

// PayloadList is a state class's payload as the list sorted by name, which snapshots hold and compare.
func PayloadList(h Hooks) []PayloadItem {
	if ip, ok := h.(ItemPayload); ok {
		return ip.PayloadItems()
	}
	return PayloadItemsOf(h.Payload())
}

// PayloadItemsOf is a payload map as the list sorted by name.
func PayloadItemsOf(p map[string]any) []PayloadItem {
	if len(p) == 0 {
		return nil
	}
	items := make([]PayloadItem, 0, len(p))
	for name, value := range p {
		items = append(items, PayloadItem{name, value})
	}
	if len(items) > 1 {
		slices.SortFunc(items, func(a, b PayloadItem) int { return strings.Compare(a.Name, b.Name) })
	}
	return items
}

// Base is the plain state: it implements Hooks by doing nothing, and a class embeds it. State is the state it is the
// behaviour of.
type Base struct{ *State }

func (Base) OnBegin()                        {}
func (Base) OnEnter()                        {}
func (Base) Reentry()                        {}
func (Base) OnEnd(finished bool)             {}
func (Base) Timer(param int)                 {}
func (Base) TimerInactive(param int)         {}
func (Base) DependencyChanged()              {}
func (Base) Button(button int, pressed bool) {}
func (Base) Message(uint64, *Params, uint32) {}
func (Base) VarWritten(v *Var)               {}
func (Base) StackChanged(v *Var)             {}
func (Base) Output(slot int) expr.Value      { return nil }
func (Base) Payload() Payload                { return nil }

// Tick is the base tick: a state whose class read an answer of the world that is no variable re-checks (the server's stand-in
// for the client's subscriptions to the world, which tell the class's own dependency node, 0xBDBA60 -> 0x1B8EE70). Its
// transitions are polled at the update's start instead (Instance.pollStates).
func (b Base) Tick() {
	if b.pollsClass {
		if p, ok := b.H.(PollChecker); ok {
			p.PollChanged()
			return
		}
		b.H.DependencyChanged()
	}
}

// PollChecker is a class whose poll (Base.Tick) asks its reads again itself and tells its dependency node only when one
// answers otherwise, as the client's world wakes a subscribed state only on an event of what it read.
type PollChecker interface{ PollChanged() }

// PlugEnter is the client's 0x1B73D80: the abort plug runs slot +0x138 (abort), every other one slot +0x130 (begin). A
// begin asked for while the state tries its own transitions (flag 4 at +0x40) also sets flag 8: a transition led back to
// the state's own begin, and TryComplete keeps it on. Classes with a plug handler of their own (slot +0x198) reach
// neither; here they override this and do not call it.
func (b Base) PlugEnter(inputPath string) bool {
	if inputPath == abortPlug {
		b.Request(Abort, 0)
	} else {
		b.Request(Begin, 0)
		if b.trying {
			b.reentered = true
		}
	}
	return true
}

// State is a state node's runtime object. Its class's behaviour is H.
type State struct {
	// first what the tick walk and runOwn read of every ticking state at every update (tickStates), in one cache line
	Inst      *Instance
	Node      *graph.Node
	H         Hooks
	TickedAt  int
	Index     int
	Active    bool
	Ending    bool
	HasTicked bool
	Polled    bool
	// Told is whether its last begin was told (Event.Told): its ticks and its deferred runs are told too.
	Told bool
	// pollsClass says its class read an answer of the world that is no variable outside TryComplete (pollsTransitions says it of its
	// transitions): its ticks tell the class (Base.Tick).
	pollsClass bool

	Counter int // activation counter (u16)
	Start   int
	EndedAt int
	// Begun numbers its last begin among its component's, in the order they happened (the order the client keeps the
	// view locks in, client routine).
	Begun int
	// Natives are the classes of the world's config vars it read (see the driver).
	Natives map[string]bool
	// lastNatives are the classes poll last found or put in Natives, the newest at nextNative-1 (round): a polled state asks the
	// same few at nearly every update
	lastNatives [4]string
	nextNative  uint8
	// TrustedNatives is how many of Natives the driver found it can send the state with, all of them when it equals their count.
	TrustedNatives int

	remoteOf    Payload // the payload remoteItems lists (RemoteItems)
	remoteItems []PayloadItem

	watched      orderedSet[*Var]
	context      InstanceContext // what its instance's Context gives for this watcher
	reads        []fieldRead     // evalField's field reads
	flagsChanged bool
	flagsCheck   bool
	taken        bool // a transition was taken: the state's abort is queued and no transition is tried again
	// trying: TryComplete is on its transitions (flag 4 at +0x40); reentered: a link entered its begin meanwhile (flag 8)
	trying, reentered bool
	// pollsTransitions says its transitions read an answer of the world that is no variable (InstanceContext.poll while trying:
	// a controller the world does not know yet), so they are tried again at each update's start (Instance.pollStates). CODE: stock 0xcdbde0's miss (no component 43)
	// watches the entity table (0xbdba60, 0x2e), which tells its reader when the entity changes. s116: Echo's copy of D.Va began
	// 0x26A n149 while it had no controller (the possession settles frames later), its transition n150 (the controller's
	// validity) failed once and was never tried again, so the copy never spawned its mech (n172 -> n211 -> n7).
	pollsTransitions bool
	// noBasePlugs is the client's flag 0x4000 of the state's +0x40 cleared (FollowNoBasePlugs): set by the base constructor
	// 0x1B6F760 and cleared only by the ForEach family's begin in its own section, after which the state's begin follows no
	// m_onBeginPlug nor m_subgraphPlug and tries no transition (0x1B70790, 0x1B71570) and its end follows no end plug
	// (0x1B70480, 0x1B70B10).
	noBasePlugs bool
	// plugAborted: something outside the state aborts it through its abort plug (Instance.within), which MemberAborters
	// hear of when it ends. AbortedFrom is where that abort comes from, nil for no state.
	plugAborted bool
	AbortedFrom *State
}

func initState(s *State, inst *Instance, node *graph.Node, index int, factory StateFactory) {
	s.Inst, s.Node, s.Index = inst, node, index
	if factory != nil {
		s.H = factory(s)
	} else {
		s.H = Base{s}
	}
}

// String names the state for logs.
func (s *State) String() string {
	on := "off"
	if s.Active {
		on = "on"
	}
	return "<State i" + itoa(s.Inst.ID) + " st" + itoa(s.Index) + " " + on + ">"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// Field is a field of the node.
func (s *State) Field(name string) any { return s.Node.Fields[name] }

// Networked reports whether the state is neither client-only nor server-only.
func (s *State) Networked() bool { return !s.Node.ClientOnly && !s.Node.ServerOnly }

// Now is the component's time in ms.
func (s *State) Now() int { return s.Inst.Comp.Now }

// Request queues a state operation at now + delay (events at now).
func (s *State) Request(op, delay int) {
	s.Inst.Post(&Event{Time: s.Now() + delay, Kind: StateOp, State: s, Op: op})
}

// RequestFinish queues a finish at now + delay.
func (s *State) RequestFinish(delay int) { s.Request(Finish, delay) }

// RequestServerFinish is RequestFinish for a finish that is the server's to send (Event.Server): the owner's client takes it
// only from a frame's events (nodes' stopwatch without m_predictFinish), so a frame that first queues it goes with data
// (driver's landing window). After glorp-doom's RequestFinishSent, whose wait for a frame main does not take.
func (s *State) RequestServerFinish(delay int) {
	s.Inst.Post(&Event{Time: s.Now() + delay, Kind: StateOp, State: s, Op: Finish, Server: true})
}

// TimerAt queues a timer event at now + delay.
func (s *State) TimerAt(delay, param int, transient bool) {
	s.Inst.Post(&Event{Time: s.Now() + delay, Kind: Timer, State: s, Param: param, Transient: transient})
}

// TimerPending reports whether a timer event of the state with this param is already queued: the client's walk of the
// instance queue +0xC8 for an event of type 1, this state's index and the param (0x1B935A0) before it posts one.
func (s *State) TimerPending(param int) bool {
	for _, e := range s.Inst.queue {
		if e.Kind == Timer && e.State == s && e.Param == param {
			return true
		}
	}
	return false
}

// CancelTimer drops the first timer of the state with this param, and no other event: the client's walk of the instance queue
// +0xC8 for an event of type 1, this state's index (+0x34) and the param (+0x30), unlinked at the first match (0x1B703E0).
// It reports whether one went.
func (s *State) CancelTimer(param int) bool {
	k := slices.IndexFunc(s.Inst.queue, func(e *Event) bool { return e.Kind == Timer && e.State == s && e.Param == param })
	if k < 0 {
		return false
	}
	s.Inst.setQueue(slices.Delete(s.Inst.queue, k, k+1))
	return true
}

// CheckAt queues a completion check of the state's transitions at an absolute time (ms): a gate whose answer changes with
// the clock asks for the moment it turns, as a variable it reads would. A time already past checks now.
func (s *State) CheckAt(at int) {
	s.Inst.Post(&Event{Time: at, Kind: Check, State: s, Transient: true})
}

// ExclusiveStates is the field of a state node that lists the states its begin ends: STUStatescriptState's int array m_exclusiveStateIndices
// (the schema names it by hash only; offset 160 of the node). CODE: before a state that is not on begins, DoBeginState calls
// 0x1B6FB20 (RVA; image base client routine), which reads the node's array at +160, aborts each state it names that is on
// (0x1B70480, the abort of the event dispatcher 0x1B91690) and drops their begins queued at now (0x1B910F0). MEASURED over the
// graphs of the cache (graph.Store, 2026-10-15): four nodes have it, the attack modes' pairs 0xF4A n137/n230 and 0x29A6
// n136/n229, each naming the other; it is how an Assault map's second point is named the objective (n137's begin ends n230 and
// with it the selector n145 under it, whose re-begin then follows the point case again for the new objective).
const ExclusiveStates = stuname.M_exclusiveStateIndices

// BeginHook, when set, is told of every state begin in the process (test instrumentation: the e2e hero sweep's state
// coverage, OPENWATCH_STATECOV). Set it before any game runs; it is called from every game's goroutine.
var BeginHook func(inst *Instance, node *graph.Node)

// RanHook, when set, is told of every action, condition and entry that runs, every message an entry takes and every state that
// begins, in the process (test instrumentation: cmd/listeners' headless run, OW_LISTENERS_OUT). Set it before any game runs.
var RanHook func(inst *Instance, node *graph.Node)

// Begin is DoBeginState (client routine; RVA 0x1B70790); backdate starts the state that many ms earlier.
func (s *State) Begin(backdate int) {
	s.Inst.Comp.gen++
	defer s.Inst.Comp.pushWriter(s.Inst, s.Node)()
	if s.Active {
		s.H.Reentry()
		return
	}
	s.Counter = (s.Counter + 1) & 0xFFFF
	s.Inst.StateChanges++
	if s.Inst.Comp.Trace != nil {
		s.Inst.Comp.Trace(fmt.Sprintf("i%d t%d begin n%d %s", s.Inst.ID, s.Now(), s.Node.Pos, s.Node.Class))
	}
	if sink := Census; sink != nil {
		s.Inst.censusRan(sink, s.Node)
	}
	var exclusive []*State
	for _, index := range s.Node.Exclusive() {
		exclusive = append(exclusive, s.Inst.State(index))
	}
	var present []*State
	for _, state := range exclusive {
		if state != nil {
			present = append(present, state)
			if state.Active {
				state.End(false)
			}
		}
	}
	s.Inst.dropBegins(present)
	s.flagsChanged, s.flagsCheck, s.taken = false, false, false
	s.Active = true
	s.Inst.StateChanges++
	s.Start = s.Now() - backdate
	s.Begun = s.Inst.Comp.nextBegin()
	s.Inst.Comp.noteBegin(s)
	// Every begin ticks in its own update: CODE the begin 0x1B70790 stores -1 as the last tick time (+0x58, the store at
	// 0x1B70927), and the tick pass 0x1B925F0, after the drain that began it, ticks a state whose stamp is not the update's time
	// (0x1B9266F). LIVE (probe on 0x1B70790/0x1B925F0/0xC85560, 2026-11-15): Genji's 0x304 n98 Ability begun mid-frame at 38982
	// and Mei's 0x5E6 n62 begun at 62928 and at a frame's last ms both ticked and started at their begin ms (0xC85560 from
	// 0x1B9269C).
	s.TickedAt, s.HasTicked = 0, false
	if s.Inst.Comp.Ran != nil {
		s.Inst.Comp.Ran(s.Inst, s.Node)
	}
	if hook := RanHook; hook != nil {
		hook(s.Inst, s.Node)
	}
	if hook := BeginHook; hook != nil {
		hook(s.Inst, s.Node)
	}
	s.H.OnBegin()
	s.H.OnEnter()
	if !s.Active || s.noBasePlugs {
		return
	}
	s.Inst.Follow(s.Node, "m_onBeginPlug", s)
	s.Inst.Follow(s.Node, "m_subgraphPlug", s)
	if s.Active {
		s.TryComplete()
	}
}

// AfterEnder releases resources that must remain readable to a state's end plugs.
type AfterEnder interface{ AfterEnd() }

// End is DoFinishState (finished) / DoAbortState (client routine / client routine).
func (s *State) End(finished bool) {
	s.Inst.Comp.gen++
	defer s.Inst.Comp.pushWriter(s.Inst, s.Node)()
	if !s.Active || s.Ending {
		return
	}
	s.Ending = true
	s.Inst.cancel(s)
	s.flagsChanged, s.flagsCheck = false, false // their events were dropped with the rest
	s.Inst.ExitSubgraph(s.Node, "m_subgraphPlug")
	s.H.OnEnd(finished)
	s.unwatch()
	s.Polled, s.pollsTransitions, s.pollsClass = false, false, false
	s.Inst.removePolling(s)
	s.Inst.removeTicking(s)
	s.Inst.Comp.removeLate(s)
	s.Active = false
	s.Inst.StateChanges++
	s.Ending = false
	s.EndedAt = s.Now()
	if hook, ok := s.H.(AfterEnder); ok {
		defer hook.AfterEnd()
	}
	if s.Inst.Teardown {
		return
	}
	if !s.noBasePlugs {
		plug := "m_onAbortPlug"
		if finished {
			plug = "m_onFinishedPlug"
		}
		if e, ok := s.H.(EndPlugger); ok {
			plug = e.EndPlug(finished)
		}
		s.Inst.Follow(s.Node, plug, s)
		s.Inst.Follow(s.Node, "m_onEndPlug", s)
	}
	if s.plugAborted {
		s.plugAborted = false
		if !finished {
			s.Inst.memberAborted(s)
		}
		s.AbortedFrom = nil
	}
}

// EndPlugger is a state class whose end follows a plug of its own rather than m_onAbortPlug / m_onFinishedPlug: the client's
// abort and finish follow the class's slot 52 / 53 (0x1B70480 at 0x1B706AC, 0x1B70B10 at 0x1B70D42), which most classes
// override with a follow of those two fields or leave as the stub. EndPlug is the plug the end follows ("" for none).
type EndPlugger interface{ EndPlug(finished bool) string }

// MemberAborter is a state that hears that another state of its instance was ended from outside at its abort plug. The
// call comes after the ended state's own plugs ran. An interruptible Ability stops itself by it.
type MemberAborter interface{ MemberAborted(member *State) }

// TryComplete is TryComplete: when IsComplete, the state queues its own abort at now, ahead of what the
// transition's path queued, and its finish queued at now goes (Instance.postTransitionAbort), unless the transition's path
// entered the state's own begin meanwhile (0x1b7158e clears flag 8, flag 4 is on around IsComplete, 0x1b71632 tests flag 8
// before the abort): then it stays on, its begin is a re-entry, and its transitions are tried again at the next check.
// Once one transition is taken, none is tried again before the state ends.
func (s *State) TryComplete() {
	if !s.Active || s.Ending || s.taken || s.noBasePlugs {
		return
	}
	s.trying, s.reentered = true, false
	mark := s.Inst.Comp.seq // the component's event counter before IsComplete (0x1B715BB)
	complete := s.isComplete()
	s.trying = false
	if complete && !s.reentered {
		s.taken = true
		s.Inst.postTransitionAbort(s, mark)
	}
	s.reentered = false
}

// FollowNoBasePlugs clears the state's flag 0x4000 for good (the ForEach family's begin in its own section, 0xD45C4C):
// from then on it follows none of its base plugs and tries no transition.
func (s *State) FollowNoBasePlugs() { s.noBasePlugs = true }

// TransitionWatcher is the state as the watcher of what the actions on its transition path read, while it tries its
// transitions (TryComplete), else nil. The client's plug follow 0x1B740E0 hands the following state on to the linked
// actions (0x1B74220, rsi) only while the state's flag 4 (set by TryComplete 0x1B71570 around IsComplete, vt+0x20) is
// on; outside it the state is zeroed (0x1B74128) and the actions run with no state. TryComplete then compares the
// state's dependency count (+0x168) from before IsComplete and keeps it re-checked when it grew (+0x1B4): what a
// Condition on a transition path reads makes the state try its transitions again when it changes.
func (s *State) TransitionWatcher() *State {
	if s != nil && s.trying {
		return s
	}
	return nil
}

// requestCheck queues a completion check (event 2) at now for an active state that waits on transitions: a variable
// its transitions read changed, so they are tried again.
func (s *State) requestCheck() {
	if s.flagsCheck && s.Inst.Comp.told {
		s.Inst.tellPending(Check, s)
	}
	if !s.Active || s.Ending || s.flagsCheck || s.taken || !s.hasTransitions() {
		return
	}
	s.flagsCheck = true
	s.Inst.Post(&Event{Time: s.Now(), Kind: Check, State: s})
}

func (s *State) hasTransitions() bool {
	for _, plug := range data.Lst(s.Node.Fields["m_transitionPlug"]) {
		if graph.IsPlug(plug) && len(graph.LinksOf(plug.(data.Object))) > 0 {
			return true
		}
	}
	return false
}

// isComplete is the base IsComplete: the first transition plug that takes a link.
func (s *State) isComplete() bool {
	for number, plug := range data.Lst(s.Node.Fields["m_transitionPlug"]) {
		if graph.IsPlug(plug) && s.Inst.Follow(s.Node, "m_transitionPlug["+itoa(number)+"]", s) {
			return true
		}
	}
	return false
}

// Watch registers the state as a watcher of a variable while it is active: on its transition node while it tries its
// transitions, else on its own (watcher).
func (s *State) Watch(v *Var) {
	if s.Active && !s.Ending {
		v.watchers.add(watcher{s, s.trying})
		s.watched.add(v)
	}
}

// Watched is the variables the state reads (Watch) while it is active.
func (s *State) Watched() []*Var { return s.watched.list() }

func (s *State) unwatch() {
	for _, v := range s.watched.list() {
		v.watchers.removeState(s)
	}
	s.watched = orderedSet[*Var]{}
	s.Inst.Comp.setWatchers.remove(watcher{s, false})
	s.Inst.Comp.setWatchers.remove(watcher{s, true})
}

// EvaluateRef is State.Evaluate as a reference (lists stay whole), for list consumers.
func (s *State) EvaluateRef(cfg any, watch bool) expr.Value {
	if watch {
		return s.Inst.EvaluateRef(cfg, s)
	}
	return s.Inst.EvaluateRef(cfg, nil)
}

// EvaluateReadingRef is EvaluateRef of cfg, whose expr.ReadingOf is r: for a caller that reads the same config var again and
// again (the zero Reading reads cfg as EvaluateRef does).
func (s *State) EvaluateReadingRef(cfg any, r expr.Reading, watch bool) expr.Value {
	var watcher *State
	if watch {
		watcher = s
	}
	if !r.Has() {
		return s.Inst.EvaluateRef(cfg, watcher)
	}
	return s.Inst.evaluateReadingRef(cfg, r, watcher)
}

// Evaluate is the value of a config var; with watch, the variables it reads become watched by this state.
func (s *State) Evaluate(cfg any, watch bool) expr.Value {
	if watch {
		return s.Inst.Evaluate(cfg, s)
	}
	return s.Inst.Evaluate(cfg, nil)
}

// StackPriority is the priority of a StackPriority config var, from the record it names in the graph data.
func (s *State) StackPriority(cfg any) expr.Priority {
	return expr.StackPriorityOf(cfg, s.Inst.Context(nil))
}

// pollRead is a read of an answer of the world that is no variable: the state is polled, its transitions at every update's
// start when they read it (Instance.pollStates), its class from its ticks when the class did.
func (s *State) pollRead() {
	if s.trying {
		if !s.pollsTransitions {
			s.pollsTransitions = true
			s.Inst.polling = append(s.Inst.polling, s)
		}
	} else {
		s.pollsClass = true
	}
	if !s.Polled {
		s.Polled = true
		s.Ticks()
	}
}

// Ticks registers the state to be ticked at every update.
func (s *State) Ticks() { s.Inst.addTicking(s) }

// PayloadChanged marks a change to the replicated state without a begin or end.
func (s *State) PayloadChanged() { s.Inst.Comp.gen++ }

// Later is a state class with a late update: Late runs once per command frame, after the frame's updates, while the state
// is registered with LateTicks (vt+0x80: the component's late pass client routine walks its list at +0x4C8). What it writes
// acts at the next frame's updates (after glorp-doom's runtime).
type Later interface{ Late() }

// LateTicks registers the state for the component's late pass (client routine with true): its Late runs at the end of every
// command frame until the state ends.
func (s *State) LateTicks() { s.Inst.Comp.addLate(s) }

// Link makes the state override a variable while it is active (a Stack entry, a ChaseVar, a volley output).
func (s *State) Link(target expr.VarRef, slot int, priority float64, above, stack bool) *Var {
	s.Inst.Comp.gen++
	v := s.Inst.FindVar(target.Scope, target.ID, true)
	before := v.Value()
	insertLink(v, Link{State: s, Slot: slot, Priority: priority, Above: above, Stack: stack})
	s.Inst.Comp.StackMoved(v, before)
	for _, link := range v.Links {
		link.State.H.StackChanged(v)
	}
	return v
}

// bakeValue is what the bake writes: the value read 0x1BA3380 takes the resolved value (+0x60) of a bound variable, where the
// last active binding's output wins (resolver 0x1BA70B0), and the ending state's own binding no longer counts. So another
// state's active link gives its output (not Orisa's spread chase 0xBD4 n76: the volley's publish lets it go first, chaseVar.VarWritten); with none
// the state's own output, which the client's chase has written to the base as it stepped (INFERRED for the base).
func (s *State) bakeValue(v *Var) expr.Value {
	var top *Link
	for i, link := range v.Links {
		if link.State != s && link.State.Active && !link.State.Ending {
			top = &v.Links[i]
		}
	}
	if top == nil {
		return s.H.Output(0)
	}
	if r, ok := top.State.H.(LinkReader); ok {
		r.OutputRead(top.Slot) // the resolver reads it through its getter, as any read (a chase steps to now)
	}
	return top.State.H.Output(top.Slot)
}

// Unlink drops the state's links from a variable; with bake the variable keeps the value it reads as its base (bakeValue).
//
// The bake is a write by the state, made while it is still bound (stock 0x1B74520: the value read 0x1BA3380, the write
// 0x1BA4E00 -> 0x1BA7550 -> 0x1BA6E40, then the unbind 0x1BA4550). The write tells every binding of the variable (vt+0xD0,
// 0x1BA701A, changed or not) as any write does: another chase bound to it lets it go or goes on from the baked value
// (ChaseVar 0x1B981A0, by m_onVarInterrupt). The ending state is not told: its active flag is off by then (ChaseVar +0x274,
// cleared by its end 0x1B97EF0 before the bake). MEASURED: D.Va's mech 0x50A n281 (var 261 toward 1 while firing) aborts
// n285 (toward 0 after the release) from its begin plug; n285's bake let n281 go and the client's var 261 stood unbound at
// n285's value, the server's stayed bound to n281 (playtest 20261108-live_7cc6ed57, 25 rows, s142).
func (s *State) Unlink(v *Var, bake bool) {
	s.Inst.Comp.gen++
	before := v.Value()
	if bake {
		v.SetBase(s.bakeValue(v))
		for _, link := range slices.Clone(v.Links) {
			if link.State != s && link.State.Active && !link.State.Ending {
				link.State.H.VarWritten(v)
			}
		}
	}
	if had := len(v.WithoutLinksOf(s)); had != len(v.Links) {
		s.Inst.Comp.StackMoved(v, before)
	} else {
		s.Inst.Changed(v, before)
	}
	for _, link := range v.Links {
		link.State.H.StackChanged(v)
	}
}
