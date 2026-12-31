// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerStructure(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &groupState{Base: runtime.Base{State: s}} }, groupClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &subScript{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateSubScript)
	r.State(func(s *runtime.State) runtime.Hooks { return &gameMessageEntry{Base: runtime.Base{State: s}} },
		"STUStatescriptStateGameMessageEntry")
	r.State(func(s *runtime.State) runtime.Hooks { return &sendMessageState{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateSendGameMessage)
	r.State(func(s *runtime.State) runtime.Hooks { return &activeQuery{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateRelay)
	r.State(func(s *runtime.State) runtime.Hooks { return &runtime.Base{State: s} }, stuname.STUStatescriptStateDebugMenu)
	r.Handler(runtime.Join, stuname.STUStatescriptAndGate)
}

// subScript runs a child instance of another graph while active (begin 0x1ba1b10, start slot 55 0xd53d00, end 0x1ba1f30): its
// variables from m_initSubScriptWithVars (evaluated here). The child gets the next free instance id. Every node starts its own child, even
// when the same graph already runs on the entity (another SubScript, another instance's tree): 0xd53d00 only looks for a
// recycled instance of the graph (the parent's free list 0x1b90f00, filled by 0x1b90fb0 after a reset) to reuse its memory,
// never a running one. At the end the child is destroyed unless m_continueSubScriptAfterStateEnds (STUStatescriptStateSubScriptBase +0x108, copied to node +0x1ca and sent
// as the bit after the child id, slot 42 0x1ba21a0) is set: then the node only lets go of it and the child runs on.
type subScript struct {
	runtime.Base
	child *runtime.Instance
	items []runtime.PayloadItem // PayloadItems' list
}

func (ss *subScript) OnBegin() {
	ref := data.Obj(ss.Node.Field(stuname.M_subscriptConfiguration + "." + stuname.M_subscriptConfiguration + "." + stuname.M_graphVar))
	value, declared := ref["m_graph"]
	literal, number := data.IsGUIDText(value), data.GUID(value)
	kind := data.Str(ref["$"])
	if declared && number == 0 && (literal || value == nil) &&
		(kind == stuname.STUConfigVarStatescriptGraph || kind == stuname.STUConfigVarStatescriptGraphNoDependency) {
		// RVA 0x1BA1EF3 treats an empty reference as a finished child.
		ss.finishChild()
		return
	}
	index := int(number & 0xFFFF)
	var found *graph.Graph
	if literal && number != 0 {
		found = ss.Inst.Comp.Graphs().Graph(index)
	}
	if found == nil {
		ss.Inst.Warn(ss.Node).Once(fmt.Sprintf("sub%d", index), "SubScript graph %04X is not in the data", index)
		if literal && number != 0 {
			runtime.CensusLackedGraph(ss.Node.Class, index)
		}
		return
	}
	var values []runtime.VarValue
	for _, item := range data.Lst(ss.Field(stuname.M_initSubScriptWithVars)) {
		o, isObject := item.(data.Object)
		if !isObject {
			continue
		}
		target, has := expr.Lvalue(o["m_out_Var"])
		if !has {
			continue
		}
		value := ss.Evaluate(o["m_value"], false)
		replaced := false
		for i := range values {
			if values[i].Scope == target.Scope && values[i].ID == target.ID {
				values[i].Value, replaced = value, true
			}
		}
		if !replaced {
			values = append(values, runtime.VarValue{Scope: target.Scope, ID: target.ID, Value: value})
		}
	}
	// The graph's schema values the node gives (m_subscriptConfiguration.m_subscriptConfiguration.m_inputs: identifier, value), the child's own variables
	// of those numbers: 0x100B n163 gives the movie graph 0x13A6 the movie's length 0x33C3 (#13251) its server nodes count down.
	for _, item := range data.Lst(ss.Node.Field(stuname.M_subscriptConfiguration + "." + stuname.M_subscriptConfiguration + "." + stuname.M_inputs)) {
		o, isObject := item.(data.Object)
		if !isObject || !data.IsGUIDText(o[stuname.M_decl]) || !knowsEntities(ss.Inst) { // the mode's and objects' graphs, no hero's: 289 nodes of the data
			continue
		}
		id := int(data.GUID(o[stuname.M_decl]) & 0xFFFFFFFF)
		if !slices.ContainsFunc(values, func(v runtime.VarValue) bool { return v.Scope == expr.InstanceScope && v.ID == id }) {
			values = append(values, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: ss.Evaluate(o["m_value"], false)})
		}
	}
	child, err := ss.Inst.Comp.CreateMade(found, runtime.NoID, ss.Inst, ss.Index, values, true, runtime.MadeByUs)
	if err != nil {
		ss.Inst.Warn(ss.Node).Once("subscript"+err.Error(), "SubScript: %v", err)
		return
	}
	ss.child = child
}

// keeps reports m_continueSubScriptAfterStateEnds: the child outlives the node's end.
func (ss *subScript) keeps() bool {
	return data.Truthy(ss.Node.Field(stuname.M_continueSubScriptAfterStateEnds))
}

var _ runtime.ChildHolder = (*subScript)(nil)

// ChildStopped is 0x1BA1FF0: the child that stopped is let go when it is the one held, and the state is then finished at now
// unless the node's m_continueStateAfterSubScriptEnds (STUStatescriptStateSubScriptBase +0x109) is set.
func (ss *subScript) ChildStopped(child *runtime.Instance) {
	if ss.child != child {
		return
	}
	ss.child = nil
	ss.finishChild()
}

func (ss *subScript) finishChild() {
	if !data.Truthy(ss.Node.Field("m_continueStateAfterSubScriptEnds")) {
		ss.RequestFinish(0)
	}
}

func (ss *subScript) OnEnd(finished bool) {
	if ss.child != nil {
		if !ss.keeps() {
			ss.Inst.Comp.Destroy(ss.child)
		}
		ss.child = nil
	}
}

// PayloadItems is the one list while the child stays: a capture every tick only holds and compares it (the node's keep is fixed).
func (ss *subScript) PayloadItems() []runtime.PayloadItem {
	child := 0
	if ss.child != nil {
		child = ss.child.ID
	}
	if ss.items == nil || ss.items[0].Value != child {
		ss.items = []runtime.PayloadItem{{Name: "child", Value: child}, {Name: "keep", Value: ss.keeps()}}
	}
	return ss.items
}

func (ss *subScript) Payload() runtime.Payload {
	child := 0
	if ss.child != nil {
		child = ss.child.ID
	}
	return runtime.Payload{"child": child, "keep": ss.keeps()}
}

// gameMessageEntry waits for a game message: its idle subgraph (m_idleSubgraphPlug) runs while there is none, its receive subgraph
// (m_receivingSubgraphPlug). A held message (runtime.Component.HoldMessage) is taken at its begin, and the entry follows the message's sources
// that its filter admits (runtime.Instance.Admitted), as the client does at each watch event (StateRootNode_Pair 0xd514b0). The
// best source's sender goes to m_out_Sender (null when there is none), the parameters are bound by bindSources, and
// m_out_SenderCount, if named, gets how many sources there are. The first source moves the entry from idle to receive and the
// loss of the last one back, with the state still on: nothing 0xd514b0 calls finishes or aborts it. Another best sender begins the
// receive subgraph again only with m_restartReceivingSubgraphOnSenderChange.
type gameMessageEntry struct {
	runtime.Base
	received bool
	sender   uint32 // the best source's sender while received
}

func (g *gameMessageEntry) OnBegin() {
	g.received, g.sender = false, 0
	// The held sources are taken at the begin, before the idle subgraph (stock begin 0xd4bd40 runs the lookup 0xd514b0 first
	// and follows m_idleSubgraphPlug only when it found no best source), so a held message never starts the idle subgraph.
	if !g.Node.ClientOnly {
		if sources := g.Inst.Comp.HeldFor(g.Inst, g.Node); len(sources) > 0 {
			g.received = true
			g.bind(sources)
			g.Inst.Follow(g.Node, stuname.M_receivingSubgraphPlug, g.State)
			return
		}
	}
	g.Inst.Follow(g.Node, stuname.M_idleSubgraphPlug, g.State)
}

// Message takes the message. One that is sent once has only its own parameters to bind; a held one is bound from the sources the
// filter admits.
func (g *gameMessageEntry) Message(message uint64, params *runtime.Params, sender uint32) {
	sources := g.Inst.Comp.HeldFor(g.Inst, g.Node)
	if len(sources) == 0 {
		sources = []runtime.Delivery{{Message: message, Params: params, Sender: sender}}
	}
	if g.received {
		g.bind(sources)
		return
	}
	g.Inst.ExitSubgraph(g.Node, stuname.M_idleSubgraphPlug)
	g.received = true
	g.bind(sources)
	g.Inst.Follow(g.Node, stuname.M_receivingSubgraphPlug, g.State)
}

// DependencyChanged is the entry's watch event (OnWatchEvent 0xd4ccb0): a change of the held message's sources (queued by
// runtime.Component's sourcesChanged) or of a variable its filter reads; it looks for the best source again (0xd514b0).
func (g *gameMessageEntry) DependencyChanged() {
	g.SourcesChanged(g.Inst.Comp.HeldFor(g.Inst, g.Node))
}

// SourcesChanged implements runtime.SourceBinder: the message's admitted sources are these now.
func (g *gameMessageEntry) SourcesChanged(sources []runtime.Delivery) {
	if !g.received {
		// A first delivery is on its way by itself (Message). But where the filter refused every source so far, one it admits now
		// has none coming, and is taken as a first one here, as 0xd514b0 takes it at any event.
		if _, filtered := g.Field("m_filter").(data.Object); filtered && len(sources) > 0 {
			g.Inst.Comp.TakeHeld(g.Inst, g.Node)
		}
		return
	}
	best, has := runtime.BestSource(sources)
	if !has {
		g.received = false
		g.bind(nil)
		g.Inst.ExitSubgraph(g.Node, stuname.M_receivingSubgraphPlug)
		g.Inst.Follow(g.Node, stuname.M_idleSubgraphPlug, g.State)
		return
	}
	restart := best.Sender != g.sender && expr.Truthy(g.Field(stuname.M_restartReceivingSubgraphOnSenderChange)) // bind takes the new sender
	g.bind(sources)
	if restart {
		g.Inst.ExitSubgraph(g.Node, stuname.M_receivingSubgraphPlug)
		g.Inst.Follow(g.Node, stuname.M_receivingSubgraphPlug, g.State)
	}
}

// bind writes what the sources give: the best one's sender, how many there are, and the parameters. The sender is written at every
// change (unverified: KNOWN-GAPS, gap-ported-entry-rules).
func (g *gameMessageEntry) bind(sources []runtime.Delivery) {
	best, hasBest := runtime.BestSource(sources)
	g.sender = best.Sender
	if target, ok := expr.Lvalue(g.Field(stuname.M_out_Sender)); ok {
		g.Inst.Write(target, true, expr.Entity{ID: g.sender})
	}
	if target, ok := expr.Lvalue(g.Field(stuname.M_out_SenderCount)); ok {
		g.Inst.Write(target, true, expr.I32(int64(len(sources))))
	}
	join := data.Int(g.Field(stuname.M_paramBehavior))
	for _, item := range data.Lst(g.Field("m_params")) {
		o, ok := item.(data.Object)
		if !ok {
			continue
		}
		target, ok := expr.Lvalue(o["m_out_Var"])
		if !ok {
			continue
		}
		key := int(data.GUID(o[stuname.M_def]) & 0xFFFF)
		if value, given := bindSources(sources, best, hasBest, join, key); given {
			g.Inst.Write(target, true, value)
		}
	}
}

// bindSources is the value the sources give one parameter, by m_paramBehavior (client +0x138, read in 0xd514b0). 0: the best
// source's own (0xd9ad40). When that one does not carry it nothing is written and the variable keeps its value, as the client binds
// parameter by parameter over the message's own (0x1b955f0, 0x1ba7b80).
// 1 and 2: every source's parameter of the key joined, the best source first (runtime.SourcesByRank) (StateRootNode_BindMessageParams 0xd51fc0 over
// the sources 0xd9aa50 lists); 1 takes a list apart into its elements (iterator 0x1b7e940), 2 adds it as one element, and no
// source gives an empty list. The client drives the variable with that array (0x1b749b0) and lets it fall back to its base at the
// end (0x1b743e0); here it is written at each change, which no reader can tell apart until the entry ends.
func bindSources(sources []runtime.Delivery, best runtime.Delivery, hasBest bool, join, key int) (expr.Value, bool) {
	if join == 0 {
		if !hasBest {
			return nil, false
		}
		return best.Params.ByIDOK(key)
	}
	out := expr.Array{}
	for _, d := range runtime.SourcesByRank(sources) {
		v, given := d.Params.ByIDOK(key)
		if !given || v == nil {
			continue
		}
		if join == 1 {
			if list, isList := v.(expr.Array); isList {
				out = append(out, list...)
			} else {
				out = append(out, v)
			}
		} else {
			out = append(out, v)
		}
	}
	return out, true
}

func (g *gameMessageEntry) OnEnd(finished bool) {
	g.Inst.ExitSubgraph(g.Node, stuname.M_idleSubgraphPlug)
	g.Inst.ExitSubgraph(g.Node, stuname.M_receivingSubgraphPlug)
}

// A snapshot only reads a payload list, so what is always the same is one list.
var gameMessageEntryItems = []runtime.PayloadItem{{Name: "sender"}, {Name: "stacked", Value: false}}

func (g *gameMessageEntry) PayloadItems() []runtime.PayloadItem { return gameMessageEntryItems }

func (g *gameMessageEntry) Payload() runtime.Payload {
	return runtime.Payload{"sender": nil, "stacked": false}
}

// worldSignalTarget is the target class that names no entity but the world. The client's Refresh 0xd4c3e0 makes one source for it
// under the null entity's id, where it makes one for each entity of the other class, and a listener (0xd9ad40) looks under its own
// entity and then under null. All 719 uses in the data are a StateSendGameMessage's.
const worldSignalTarget = stuname.STUStatescriptGameMessageTargetBroadcast

// WorldTarget is the target of a signal for every listener of the world.
const WorldTarget uint32 = 0

// Signals is a world that keeps a state's message up on an entity, or on every listener (WorldTarget), for as long as the state is
// on: a listener that begins meanwhile takes it (Component.HoldMessage). d.From names the state, whose source a refresh gives new
// parameters and a lowering takes down.
type Signals interface {
	RaiseSignal(target uint32, d runtime.Delivery)
	RefreshSignal(target uint32, d runtime.Delivery)
	LowerSignal(target uint32, d runtime.Delivery)
}

// SignalChange is what happened to a signal, as a world tells its host.
type SignalChange int

const (
	SignalUp SignalChange = iota
	SignalRefresh
	SignalDown
)

// TakeSignal gives a component a change of a signal that a state elsewhere holds.
func TakeSignal(c *runtime.Component, change SignalChange, d runtime.Delivery) {
	if change == SignalDown {
		c.DropFrom(d.Message, d.From)
	} else if change == SignalRefresh {
		c.RefreshHeld(d)
	} else {
		c.HoldMessage(d)
	}
}

// sendMessageState is STUStatescriptStateSendGameMessage. The client's enter registers it (0xd4c050, 0x1b70090) and its Refresh
// 0xd4c3e0 then runs at every frame, so each step evaluates the targets and the parameters anew: the message goes up on who is new
// among the targets, comes down from who left, and is refreshed on the others without starting their listeners again (the C++
// server's state_message_refresh, route_doors, session 13: the doors that a checkpoint of the cart names open so). A Signals world
// (the mode, the map's objects) or a runtime.Holder (bodies and made entities, holderSignals) holds it; any other world is sent it
// once at the begin, and nothing when it is for the world. The class's own payload has an optional reply id.
type sendMessageState struct {
	runtime.Base
	message uint64          // the message that is up; 0: none
	posted  []uint32        // the targets it is up on
	sent    *runtime.Params // its parameters as last given
	order   uint64          // the source's order key, set at the first raise and kept while the state is on; 0: none yet
	// worldNode is the node toWorld last read and world its answer: the graph data does not change, and Tick asks every step
	worldNode *graph.Node
	world     bool
	// paramsNode is the node readParams last read m_params of, params its entries and ids their parameter ids; values are
	// the step's values by id (evaluateParams): what messageParams reads and makes anew at every call
	paramsNode *graph.Node
	params     []messageParam
	ids        []int
	values     []expr.Value
	mapped     bool // the node has m_params entries: its parameters carry a map (messageParamsIn)
	// shared says sent was given to a target (raise, refresh), which keeps it: a step with new values makes new parameters,
	// and only parameters no target was given are written over
	shared bool
	spare  []uint32 // targets' list of a step that kept the last one (retarget): nobody holds it
	// recheck holds the reads of the last evaluation of the targets and the parameters, and targetsOf the targets it gave:
	// while every read answers as it did, a step has those targets and the values it left (runtime.Recheck)
	recheck   runtime.Recheck
	targetsOf []uint32
}

// messageParam is an entry of a send's m_params, read once per node: the place of its parameter id in ids (a later entry of
// an id overwrites an earlier one, as in messageParamsIn's map), its value's config var and that config var's Reading.
type messageParam struct {
	at      int
	cfg     any
	reading expr.Reading
}

func (s *sendMessageState) signals() (holderSignals, bool) {
	world := s.Inst.Comp.World
	switch w := world.(type) {
	case Signals:
		return holderSignals{direct: w}, true
	case runtime.Holder:
		return holderSignals{holder: w, world: world}, true
	}
	return holderSignals{}, false
}

// holderSignals can send directly through Signals or hold a message on an entity's script (runtime.Holder). An entity it
// has no script for gets the message once, and an entity that keeps the message takes its new parameters where the holder
// gives them (runtime.Refresher: Brigitte's Repair Pack target's health in 0xEE1's 0x8AA to her 0x1248, playtest 6 s98). A
// signal for the world (WorldTarget) is handed to the holder as one for the null entity, which the host holds for every
// listener of the match (the client's state adds one source under the world's key that every listener's lookup reads after its
// own: 0xd4c3e0, 0xd9ad40 at 0xd9b02f), after LeSqueed's vm-casc-parser commit c6a7e5c6 (match/route.go, the controller's
// MessageUp to everyone); a host that holds none leaves it, and it is never sent.
type holderSignals struct {
	direct Signals
	holder runtime.Holder
	world  runtime.World
}

func (h *holderSignals) RaiseSignal(target uint32, d runtime.Delivery) {
	if h.direct != nil {
		h.direct.RaiseSignal(target, d)
		return
	}
	if !h.holder.HoldOn(target, d) && target != WorldTarget {
		h.world.SendMessage(target, d.Message, d.Params, d.Sender)
	}
}

func (h *holderSignals) RefreshSignal(target uint32, d runtime.Delivery) {
	if h.direct != nil {
		h.direct.RefreshSignal(target, d)
	} else if r, ok := h.holder.(runtime.Refresher); ok {
		r.RefreshOn(target, d)
	}
}

func (h *holderSignals) LowerSignal(target uint32, d runtime.Delivery) {
	if h.direct != nil {
		h.direct.LowerSignal(target, d)
	} else {
		h.holder.ReleaseOn(target, d)
	}
}

// toWorld reports whether the node's target is the world.
func (s *sendMessageState) toWorld() bool {
	if s.worldNode != s.Node {
		target, _ := s.Node.Fields["m_target"].(data.Object)
		s.worldNode, s.world = s.Node, target["$"] == worldSignalTarget
	}
	return s.world
}

func (s *sendMessageState) OnBegin() {
	s.recheck.Forget()
	w, ok := s.signals()
	if !ok {
		if !s.toWorld() {
			sendMessage(s.Inst, s.Node, s.State)
		}
		return
	}
	s.message, s.posted, s.sent, s.order = 0, nil, nil, 0
	s.Ticks()
	s.retarget(&w)
}

func (s *sendMessageState) Tick() {
	if w, ok := s.signals(); ok {
		s.retarget(&w)
	}
}

func (s *sendMessageState) OnEnd(finished bool) {
	s.recheck.Forget()
	s.lowerAll()
}

// Release implements runtime.Releaser: it takes the message down from the other entities. What the own entity holds goes with its
// component; its listeners are not run again, since they could repeat the fault that retired the script.
func (s *sendMessageState) Release() {
	if w, ok := s.signals(); ok {
		for _, target := range s.posted {
			if target != s.Inst.Comp.Entity {
				s.lower(&w, target)
			}
		}
	}
	s.message, s.posted, s.sent = 0, nil, nil
}

// lowerAll takes the message down everywhere.
func (s *sendMessageState) lowerAll() {
	if w, ok := s.signals(); ok {
		for _, target := range s.posted {
			s.lower(&w, target)
		}
	}
	s.message, s.posted, s.sent = 0, nil, nil
}

// retarget raises the message on the targets that are new, lowers it on those that are gone and gives the others the
// new parameters when they changed.
func (s *sendMessageState) retarget(w *holderSignals) {
	message := s.Inst.MessageOf(s.Node)
	if s.message != 0 && s.message != message {
		s.lowerAll()
	}
	if message == 0 {
		return
	}
	targets := s.evaluated()
	changed := s.sent != nil && !s.sameParams()
	var params *runtime.Params // made for the first target given them, before anything is called out
	for _, target := range targets {
		switch {
		case !slices.Contains(s.posted, target):
			params = s.given(params)
			s.raise(w, target, message, params)
		case changed:
			params = s.given(params)
			s.refresh(w, target, message, params)
		}
	}
	if params == nil {
		params = s.kept()
	}
	s.message = message
	for _, target := range s.posted {
		if !slices.Contains(targets, target) {
			s.lower(w, target)
		}
	}
	if slices.Equal(targets, s.posted) {
		targets, s.spare = s.posted, targets[:0] // the same list: the step's goes back for the next
	}
	s.posted, s.sent = targets, params
}

// evaluated evaluates the targets and the parameters (into values), or, when every read of their last evaluation answers as it
// did, gives that evaluation's targets and leaves its values (runtime.Recheck).
func (s *sendMessageState) evaluated() (targets []uint32) {
	if s.paramsNode == s.Node && s.recheck.Same(s.State) {
		targets, s.spare = append(s.spare[:0], s.targetsOf...), nil
		return targets
	}
	s.recheck.Record(s.State, func() {
		targets = s.targets()
		s.evaluateParams()
	})
	s.targetsOf = append(s.targetsOf[:0], targets...)
	return targets
}

// readParams reads the node's m_params once (the graph data does not change), as messageParamsIn reads them at every call.
func (s *sendMessageState) readParams() {
	if s.paramsNode == s.Node {
		return
	}
	items := data.Lst(s.Node.Fields["m_params"])
	s.paramsNode, s.mapped, s.params, s.ids = s.Node, len(items) > 0, nil, nil
	s.shared = true // parameters made for another node are never written over
	for _, item := range items {
		if o, ok := item.(data.Object); ok {
			id := int(data.GUID(o["m_def"]) & 0xFFFF)
			at := slices.Index(s.ids, id)
			if at < 0 {
				at, s.ids = len(s.ids), append(s.ids, id)
			}
			s.params = append(s.params, messageParam{at, o["m_value"], expr.ReadingOf(o["m_value"])})
		}
	}
	s.values = make([]expr.Value, len(s.ids))
}

// evaluateParams evaluates the node's parameters into values, each entry in order as messageParams does.
func (s *sendMessageState) evaluateParams() {
	s.readParams()
	for _, p := range s.params {
		s.values[p.at] = s.EvaluateReadingRef(p.cfg, p.reading, false)
	}
}

// sameParams reports whether sent holds the step's values: as many parameters, each equal (expr.Equal) to the step's value of
// its id.
func (s *sendMessageState) sameParams() bool {
	if len(s.sent.ByID) != len(s.ids) {
		return false
	}
	for k, v := range s.sent.ByID {
		var now expr.Value // none: an id the step has not
		if at := slices.Index(s.ids, k); at >= 0 {
			now = s.values[at]
		}
		if !expr.Equal(v, now) {
			return false
		}
	}
	return true
}

// given are the parameters a target is given this step: params when the step made them, else new ones, which the target keeps.
func (s *sendMessageState) given(params *runtime.Params) *runtime.Params {
	if params == nil {
		params, s.shared = s.newParams(), true
	}
	return params
}

// kept are the step's parameters when no target was given them: the last ones written over when no target holds them, as
// nothing reads them but sameParams.
func (s *sendMessageState) kept() *runtime.Params {
	if s.sent == nil || s.shared {
		s.shared = false
		return s.newParams()
	}
	for at, id := range s.ids {
		s.sent.ByID[id] = s.values[at]
	}
	return s.sent
}

// newParams are the step's values as new parameters, as messageParamsIn makes them.
func (s *sendMessageState) newParams() *runtime.Params {
	params := &runtime.Params{}
	if s.mapped {
		params.ByID = make(map[int]expr.Value, len(s.ids))
		for at, id := range s.ids {
			params.ByID[id] = s.values[at]
		}
	}
	return params
}

// targets are the entities the target set names now, this one too when it is named, or WorldTarget.
// The list is spare's, which retarget gives back when the step kept the last.
func (s *sendMessageState) targets() []uint32 {
	out := s.spare[:0]
	s.spare = nil
	if s.toWorld() {
		return append(out, WorldTarget)
	}
	field := messageTarget(s.Node)
	if field == nil {
		return append(out, s.Inst.Comp.Entity) // no target: the sending entity itself
	}
	for _, entity := range expr.Entities(s.Evaluate(field, false)) {
		if entity != 0 && entity != expr.InvalidEntity && !slices.Contains(out, entity) {
			out = append(out, entity)
		}
	}
	return out
}

// source is this state as a source of the message. 0xd4c3e0 fills the key, the priority (+8 and +0xc, from the asset m_priority;
// none: 0 and clear) and the order key, this one only once.
func (s *sendMessageState) source(message uint64, params *runtime.Params) runtime.Delivery {
	if s.order == 0 {
		s.order = runtime.SourceOrderAt(s.Inst.Comp.Frame)
	}
	d := runtime.Delivery{Message: message, Params: params, Sender: s.Inst.Comp.Entity, From: runtime.SourceOf(s.State), Order: s.order}
	if graphs := s.Inst.Comp.Graphs(); graphs != nil {
		if priority, ok := graphs.StackPriority(s.Field("m_priority")); ok {
			d.Priority, d.Above = priority.Level, priority.Above()
		}
	}
	return d
}

// raise, refresh and lower put the message up, renew it and take it down on one target: on this entity directly, on any other
// through the world.
func (s *sendMessageState) raise(w *holderSignals, target uint32, message uint64, params *runtime.Params) {
	d := s.source(message, params)
	if target == s.Inst.Comp.Entity {
		s.Inst.Comp.HoldShared(d)
		return
	}
	w.RaiseSignal(target, d)
}

func (s *sendMessageState) refresh(w *holderSignals, target uint32, message uint64, params *runtime.Params) {
	d := s.source(message, params)
	if target == s.Inst.Comp.Entity {
		s.Inst.Comp.RefreshHeld(d)
		return
	}
	w.RefreshSignal(target, d)
}

func (s *sendMessageState) lower(w *holderSignals, target uint32) {
	d := s.source(s.message, nil)
	if target == s.Inst.Comp.Entity {
		s.Inst.Comp.DropFrom(s.message, d.From)
		return
	}
	w.LowerSignal(target, d)
}

// messageTarget is the config var of who a send node's message goes to: m_targets where the node has that field, even an empty one,
// else m_target. nil: the sending entity itself.
func messageTarget(node *graph.Node) any {
	if targets, has := node.Fields["m_targets"]; has {
		return targets
	}
	return node.Fields["m_target"]
}

// activeQuery: a link into its m_inPlug (an STUStatescriptInputPlugExecute input plug) does not begin it: it follows m_onPlug when
// the state is on and m_offPlug when it is off (vt+0x198 client routine, called by the base plug enter client routine
// for every input plug that is not the abort plug). 01CF st70 is one: on while 01CF waits for 0A43.025, it pulses
// st108 (the kill feed line) when 003E.025 comes.
type activeQuery struct{ runtime.Base }

func (a *activeQuery) PlugEnter(inputPath string) bool {
	if inputPath == "m_inPlug" {
		plug := stuname.M_offPlug
		if a.Active {
			plug = stuname.M_onPlug
		}
		a.Inst.Follow(a.Node, plug, a.State)
		return true
	}
	return a.Base.PlugEnter(inputPath)
}

// STUStatescriptStateDebugMenu is a plain state here: a container with two lists of plugs, m_subgraphPlugs and m_pulsePlugs, that only the mission graphs
// have (0x100B n174, 0x105C n37, n169, n197, 0x1954, 0x197B). Its plugs set the stage to each value (0x100B n175, n176, n283, n284 and
// n296, which is the mission's end) and play its cut-scenes, one after another: a designers' menu (INFERRED), and the entry that
// leads to it begins it in every mission. Begun with everything it holds, the mission ended in its first frame.

// groupClass is STUStatescriptStatePhaseOut, the Phase Out state (real name STUStatescriptStatePhaseOut, m_type STUPhaseOutType: 0 ENEMY, 1
// ENEMY_AND_FRIENDLY; names_174), after LeSqueed's vm-casc-parser commit 02f3128c (nodes/structure.go). The client runs only the
// base state's hooks for it: its begin (RVA 0x1B72530) links the state at the end of the entity's list (flag byte +480 on) and
// its end (RVA 0x1B725C0) unlinks it; the packet mirror (RVA 0x1B71D80, the codec "link") writes a reference to the previous
// entry of that list; none of them reads m_type. What it does is the server's: while it is on, the entity is phased out
// (PhasedOut). MEASURED (graph data): 73 nodes in 57 graphs; the IsPhased Stacks sit in one (Wraith Form 0x0020 n1 holds n11),
// the spawn room's server-only group 0x0C8E n33 is one, Meteor Strike's 0x0C51 n161 is type 1, and graphs with no IsPhased
// write have one on the hero (Cryo-Freeze 0x05FE n76). It begins, follows its plugs and runs its subgraph as the base state does.
const groupClass = "STUStatescriptStatePhaseOut"

// groupState is a Phase Out state; Kind is its m_type.
type groupState struct {
	runtime.Base
	kindNode *graph.Node // the node kind was read from: m_type once per node (the graph data does not change)
	kind     int
}

// Kind is the state's m_type (0 enemies, 1 enemies and allies).
func (g *groupState) Kind() int {
	if g.kindNode != g.Node {
		g.kindNode, g.kind = g.Node, data.Int(g.Field("m_type"))
	}
	return g.kind
}

// PhasedOut says an entity's statescript has a Phase Out state on (groupClass), or its IsPhased (#530, names.PhasedVar) true:
// phased leaves it out of its enemies' strikes and searches, fromAllies of its allies' too (a type 1 state). IsPhased alone
// counts as type 0 (it is the flag the graphs' conditions read, set inside the state). INFERRED (names_174): what each type
// leaves out goes by the enum's names; no retail recording of a phased body was read.
func PhasedOut(comp *runtime.Component, names *expr.Names) (phased, fromAllies bool) {
	if comp == nil {
		return false, false
	}
	for _, s := range comp.StatesOf(groupClass) {
		if g, ok := stateOf[*groupState](s); ok && s.Active && !s.Node.ClientOnly {
			phased = true
			if g.Kind() == 1 {
				return true, true
			}
		}
	}
	if !phased && names != nil {
		v := comp.EntityVar(names.PhasedVar(), false)
		phased = v != nil && expr.Truthy(v.Value())
	}
	return phased, false
}
