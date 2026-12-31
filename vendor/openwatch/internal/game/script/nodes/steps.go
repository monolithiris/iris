// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"strconv"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// waitSteps is STUStatescriptStateWaitForRenderFrames, STUStatescriptStateWaitForRenderFrames, the sibling of waitFrames (STUStatescriptStateWaitForCommandFrames,
// WaitForCommandFrames) that counts the component's frame steps instead of comparing the frame number: client class image+ (sync codec "none"), OnEnter reads
// m_numFrames (node +0xE8, none = 0) into the state's counter (+448); a count of 0 or less finishes the state at once,
// else the state is put on the component's step list (list +664, flag 0x400 of the state), and its step hook (vt+0x88,
// ) decrements the counter and finishes at 0. The step hook is the one the manager runs for the registered
// states of each component once per update. A begin while on goes through the
// OnEnter again only when m_resetOnReentry is set, as the frame wait does.
//
// HYPOTHESIS for the timing: the step is taken once per command frame, after the frame's last update, so a count of 1
// begun in frame f finishes at the end of frame f. The client steps it once per update of its own (a render frame, as the
// class's name says); the server has no render frame, so its command frame stands in.
type waitSteps struct {
	runtime.Base
	left int
}

func (w *waitSteps) OnEnter() {
	w.left = 0
	if cfg := w.Field(stuname.M_numFrames); cfg != nil {
		w.left = expr.Int(w.Evaluate(cfg, false))
	}
	if w.left <= 0 {
		w.RequestFinish(0)
		return
	}
	w.Ticks()
	w.step()
}

func (w *waitSteps) Reentry() {
	if data.Truthy(w.Field(stuname.M_resetOnReentry)) {
		w.OnEnter()
	}
}

func (w *waitSteps) Tick() { w.step() }

// step takes the frame step when the update is the last of the frame's window.
func (w *waitSteps) step() {
	comp := w.Inst.Comp
	if w.left <= 0 || comp.Now != comp.Frame*comp.FrameMS+comp.FrameMS-1 {
		return
	}
	w.left--
	if w.left <= 0 {
		w.RequestFinish(0)
	}
}

func registerSteps(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &waitSteps{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateWaitForRenderFrames)
	r.State(func(s *runtime.State) runtime.Hooks { return &stepSequence{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateAIObjective)
	r.State(func(s *runtime.State) runtime.Hooks { return &indexedSequence{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateAIMissionFlow)
}

// advancePlug is the input plug of STUStatescriptStateAIObjective that a message-driven entry leads to: it takes the sequence one step on.
const advancePlug = stuname.M_nextTask

// stepSequence is STUStatescriptStateAIObjective, a step sequencer. Its fields, by the offsets
// the client reads and the type's field table: m_taskSubgraphPlug the steps (subgraph plugs, the last one
// empty, 0xF8), m_onTasksFinishedPlug the plug followed when the steps are done (0x108), m_subgraphObjectiveActive a subgraph plug that is on while the
// sequencer is armed (0x110), m_nextTask the input plug that takes the next step (0x118) and m_out_currentTaskIndex the variable that gets
// the step's number (0x120).
//
// CODE, verified in client behavior: its begin takes no step; it clears the armed byte (+0x1C0), the step (-1) and the
// step's SubScript. The sequencer is armed by the card that plays its graph: a card's activation
// arms the first sequencer that is on in the card's child, and its release disarms it (
// ). Arming follows m_subgraphObjectiveActive, sets the byte and takes the first step; disarming lets the step go, sets the step to
// -1, clears the byte and takes m_subgraphObjectiveActive's subgraph out; the sequencer's end disarms it. A step (
// ) counts up, writes the number to m_out_currentTaskIndex, follows m_onTasksFinishedPlug past the steps, follows the step's plug, and at the
// last (empty) step lets the step go and follows m_onTasksFinishedPlug; otherwise it keeps the SubScript (STUStatescriptStateAITask, the type the
// client checks, registers it) that the step's one link leads to, and a step that leads to none makes the
// sequencer abort itself. The input plug takes a step only while armed, letting the step before
// go. The four sequencers of the data are in the graphs the tutorial's five cards play
// (0x1424, 0x1428, 0x1458, 0x14D9); every step of theirs leads to a STUStatescriptStateAITask. Arming keeps the instance's graph in the
// entity's armedObjectiveVar and disarming clears it (keepGraph, dropGraph; arming writes it before it follows
// m_subgraphObjectiveActive, disarming after it takes that subgraph out). Both also register with the world's system 95 (vt+0x40,
// flag 1 and 0), which the client's system answers with a bare ret: nothing to model. Not modelled: the step number a sequencer writes to its
// parent's state of another card kind, which no sequencer of the data has.
type stepSequence struct {
	runtime.Base
	counter int
	armed   bool
	held    *subScriptOverrides // the step's SubScript (the client's back pointer, +496)
}

func (s *stepSequence) steps() []any { return data.Lst(s.Field(stuname.M_taskSubgraphPlug)) }

func (s *stepSequence) OnBegin() {
	s.counter, s.armed, s.held = -1, false, nil
	s.Ticks()
}

// Tick takes the next step when the step's part has ended: its graph completed itself (completeObjective, the mission's
// STUStatescriptActionSendAITaskComplete). CODE: the AITask's end lets its step go and takes the next one when its
// sequencer (+0x1F0) is on, armed (+0x1C0) and still holds it (+0x1C8). The server takes it at the sequencer's next update.
func (s *stepSequence) Tick() {
	if s.armed && s.held != nil && !s.held.Active {
		s.letGo()
		s.advance()
	}
}

// A sequencer that begins in the child of a card already activated is not armed: CODE, the client's order. The flow's begin
// follows every step's subgraph plug (ss_transition_plug_follow ss_plug_execute:
// the card's state is made and its plug entered, slot 9 ss_state_plug_enter, which queues its begin as an event at
// now, ss_state_request_begin ss_state_queue_op) and then posts its event 1 at now, behind
// them. The card's child is another instance: its entries are
// events of that instance's own queue, run in its own update
// , while the parent's drain runs every event up to now, event 1 among them, before it
// returns. So event 1's step activates the first card before the child's AIObjective has begun; the
// activation's search finds none and
// arms nothing, and the AIObjective's begin does not arm itself. The server
// armed it at its begin (HYPOTHESIS, gap-step-sequence), which a client recording had refuted already: the first card's steps
// do not run.

func (s *stepSequence) OnEnd(finished bool) {
	if s.armed {
		s.disarm()
	}
}

// Armed reports whether the card that plays the sequencer's graph has armed it (+0x1C0).
func (s *stepSequence) Armed() bool { return s.armed }

// arm is the card that plays the sequencer's graph reaching it; disarm the card letting it go.
func (s *stepSequence) arm() {
	if !s.Active || s.armed {
		return
	}
	if knowsEntities(s.Inst) {
		keepGraph(s.Inst, armedObjectiveVar, s.graphID())
	}
	s.Inst.Follow(s.Node, stuname.M_subgraphObjectiveActive, s.State)
	s.armed = true
	s.advance()
}

func (s *stepSequence) disarm() {
	s.letGo()
	s.counter, s.armed = -1, false
	if !s.Inst.Teardown {
		s.Inst.ExitSubgraph(s.Node, stuname.M_subgraphObjectiveActive)
	}
	if knowsEntities(s.Inst) {
		dropGraph(s.Inst, armedObjectiveVar, s.graphID())
	}
}

// graphID is the GUID of the instance's graph (the client's instance +0x1E8).
func (s *stepSequence) graphID() uint64 {
	return uint64(graph.GraphType)<<48 | uint64(s.Inst.Graph.Index)
}

// letGo lets the step go: its SubScript is no longer held and its subgraph is taken out.
func (s *stepSequence) letGo() {
	s.held = nil
	if s.counter >= 0 && s.counter < len(s.steps()) && !s.Inst.Teardown {
		s.Inst.ExitSubgraph(s.Node, stepPath(s.counter))
	}
}

// PlugEnter takes the advance plug as a step while armed and the others as a state's plugs.
func (s *stepSequence) PlugEnter(inputPath string) bool {
	if inputPath == advancePlug {
		if s.Active && s.armed {
			s.letGo()
			s.advance()
		}
		return true
	}
	return s.Base.PlugEnter(inputPath)
}

func (s *stepSequence) advance() {
	steps := s.steps()
	for s.counter++; s.counter < len(steps)-1; s.counter++ {
		part := stepTarget[*subScriptOverrides](s.Inst, steps[s.counter])
		if part == nil {
			break
		}
		cfg := part.Field(stuname.M_subscriptConfiguration)
		if data.Obj(cfg)["$"] != stuname.STUConfigVarExpressionTyped {
			break
		}
		// A configured task list has slots for more tasks than a card may
		// supply. An out-of-range expression has no task to begin or finish.
		if _, _, ok := graphValue(s.Inst.Evaluate(cfg, nil)); ok {
			break
		}
	}
	if target, ok := expr.Lvalue(s.Field(stuname.M_out_currentTaskIndex)); ok {
		s.Inst.Write(target, true, expr.I32(int64(s.counter)))
	}
	if s.counter >= len(steps) {
		s.Inst.Follow(s.Node, stuname.M_onTasksFinishedPlug, s.State)
		return
	}
	s.Inst.Follow(s.Node, stepPath(s.counter), s.State)
	if s.counter == len(steps)-1 {
		s.letGo()
		s.Inst.Follow(s.Node, stuname.M_onTasksFinishedPlug, s.State)
		return
	}
	if sub := stepTarget[*subScriptOverrides](s.Inst, steps[s.counter]); sub != nil {
		s.held = sub
		return
	}
	s.letGo()
	s.Request(runtime.Abort, 0)
}

// stepTarget is the state of class T a step's one link leads to, nil when the step has another number of links or leads to
// another class.
func stepTarget[T any](inst *runtime.Instance, step any) T {
	var none T
	plug, ok := step.(data.Object)
	if !ok {
		return none
	}
	links := graph.LinksOf(plug)
	if len(links) != 1 {
		return none
	}
	target := inst.Graph.Node(links[0].Pos)
	if target == nil || target.State == graph.NoState {
		return none
	}
	found, _ := stateOf[T](inst.State(target.State))
	return found
}

func stepPath(k int) string { return stuname.M_taskSubgraphPlug + "[" + strconv.Itoa(k) + "]" }

// The indexed sequencer's events: param 1 takes the first step, param 2 the step the index names.
const (
	sequenceFirst = 1
	sequenceJump  = 2
)

// indexedSequence is STUStatescriptStateAIMissionFlow, a step sequencer whose step can also be set by an index.
// Its fields, by the offsets the client reads and the type's field table: m_objectiveSubgraphPlug the steps
// (subgraph plugs, the last one empty), m_onObjectivesFinishedPlug the plug followed when the steps are done, m_nextObjective the input plug that
// takes the next step, m_out_currentObjectiveIndex the variable that gets the step's number and m_forceObjectiveIndex the index (watched).
//
// CODE, verified in client behavior: the begin evaluates the index, sets the step and the index seen to -1, follows every
// step's subgraph plug and posts an event that takes the first step. A
// step counts up, writes the number to m_out_currentObjectiveIndex and, past the steps or at the last (empty) one, lets its
// card go and follows m_onObjectivesFinishedPlug. Otherwise, when the step's one link leads to a card (STUStatescriptStateAIMissionFlowObjective) the card is activated
// and kept; a step that is no card makes the sequencer abort itself (slot 0x138, operation
// 2). The input plug lets the card go and takes the next step. A change of the index (slot
// 0xC8) that names a step lets the card go, takes every step's subgraph out and in again and
// posts an event that takes that step (event 2). The end lets the card go and takes the steps'
// subgraphs out. Its one node (graph 0x105C pos 1) has five cards as its steps, all on while it is (enterSteps); a release
// only lets the held card go (letGo).
type indexedSequence struct {
	runtime.Base
	step, seen int
	card       *subScriptCard
	pending    bool // the step names a card whose begin has not come yet
	every      bool // every card is on while the flow is (FlowCardsWorld); else only the card of the step that plays
}

// FlowCardsWorld is a world that says how a mission flow holds its cards. The client's begin follows every step's plug (
// ), so every card begins with the flow and is only activated and released by it: a world that says so gets that. Any
// other world keeps main's reading, only the card of the step that plays: with its five cards on, every objective's child and
// its client-only presenters ran on the clients at once and their texts overlapped (0x105C, whose rounds played so live;
// INFERRED there that the card system the client's activation registers with kept the others quiet). Both readings are kept
// until the row is settled (the join's record): the first plays the missions of the earlier restoration.
type FlowCardsWorld interface{ EveryCardOn() bool }

func (q *indexedSequence) steps() []any { return data.Lst(q.Field(stuname.M_objectiveSubgraphPlug)) }

func (q *indexedSequence) OnEnter() {
	q.step, q.seen, q.card = -1, -1, nil
	if cfg := q.Field(stuname.M_forceObjectiveIndex); cfg != nil {
		q.Evaluate(cfg, true) // the begin evaluates the index, watched, and keeps none seen
	}
	q.every = false
	if w, ok := q.Inst.Comp.World.(FlowCardsWorld); ok {
		q.every = w.EveryCardOn()
	}
	if q.every {
		q.enterSteps()
	}
	q.TimerAt(0, sequenceFirst, true)
	q.Ticks()
}

// Tick takes the next step when the card has ended: its graph completed itself (completeObjective, the mission's STUStatescriptActionSendAIObjectiveComplete),
// where the input plug has no link in the data. CODE: the card's end
// releases itself and, while its sequencer is on and still holds it (+0x1C8), clears that and takes the next step
// . The server takes it at the sequencer's next update rather than inside the card's end.
func (q *indexedSequence) Tick() {
	if q.card == nil {
		return
	}
	if q.pending {
		if q.card.Active { // its begin came after the follow of its plug
			q.pending = false
			q.card.activate()
		}
		return
	}
	if !q.card.Active {
		q.letGo()
		q.advance()
	}
}

// enterSteps follows every step's subgraph plug, in order (: ss_transition_plug_follow per entry of
// m_objectiveSubgraphPlug, m_objectiveSubgraphPlug), so every card begins with the sequencer and is only activated and released by it.
func (q *indexedSequence) enterSteps() {
	for k, step := range q.steps() {
		if graph.IsPlug(step) {
			q.Inst.Follow(q.Node, stepPathOf("m_objectiveSubgraphPlug", k), q.State)
		}
	}
}

// exitSteps takes every step's subgraph out.
func (q *indexedSequence) exitSteps() {
	for k := range q.steps() {
		q.Inst.ExitSubgraph(q.Node, stepPathOf(stuname.M_objectiveSubgraphPlug, k))
	}
}

func (q *indexedSequence) Timer(param int) {
	switch param {
	case sequenceFirst:
		q.step = -1
		q.advance()
	case sequenceJump:
		if q.seen >= 0 && q.seen < len(q.steps()) {
			q.step = q.seen - 1
			q.advance()
		}
	}
}

func (q *indexedSequence) PlugEnter(inputPath string) bool {
	if inputPath == stuname.M_nextObjective {
		if !q.Active { // no link begins it: the mission's start 0x85A comes in here (0x105C n0 -> n1), and begins it. INFERRED
			return q.Base.PlugEnter("m_beginPlug")
		}
		if q.Active {
			q.letGo()
			q.advance()
		}
		return true
	}
	return q.Base.PlugEnter(inputPath)
}

func (q *indexedSequence) DependencyChanged() {
	if !q.Active {
		return
	}
	index := -1
	if cfg := q.Field(stuname.M_forceObjectiveIndex); cfg != nil {
		if v := q.Evaluate(cfg, true); v != nil {
			index = expr.Int(v)
		}
	}
	if index == q.seen {
		return
	}
	q.seen = index
	if index >= 0 && index < len(q.steps()) {
		q.letGo()
		q.exitSteps()
		if q.every {
			q.enterSteps()
		}
		// a jump still queued is dropped before the new one is posted (: (this, 2), which unlinks the state's
		// first queued type-1 event with param 2), so two changes before the jump runs take one step, to the last index
		q.CancelTimer(sequenceJump)
		q.TimerAt(0, sequenceJump, true)
	}
}

func (q *indexedSequence) OnEnd(finished bool) {
	q.letGo()
	if !q.Inst.Teardown {
		q.exitSteps()
	}
}

// letGo releases the card the sequencer holds; the
// card's state stays on, its subgraph is only taken out with every step's (exitSteps).
func (q *indexedSequence) letGo() {
	if q.card != nil {
		card := q.card
		q.card, q.pending = nil, false
		card.release()
		if !q.every && !q.Inst.Teardown {
			q.Inst.ExitSubgraph(q.Node, stepPathOf(stuname.M_objectiveSubgraphPlug, q.step))
		}
	}
}

func (q *indexedSequence) advance() {
	q.step++
	if out, ok := expr.Lvalue(q.Field(stuname.M_out_currentObjectiveIndex)); ok {
		q.Inst.Write(out, true, q.step)
	}
	steps := q.steps()
	if q.step >= len(steps)-1 {
		q.letGo()
		q.Inst.Follow(q.Node, stuname.M_onObjectivesFinishedPlug, nil)
		return
	}
	if !q.every && graph.IsPlug(steps[q.step]) {
		q.Inst.Follow(q.Node, stepPathOf(stuname.M_objectiveSubgraphPlug, q.step), q.State)
	}
	if card := stepTarget[*subScriptCard](q.Inst, steps[q.step]); card != nil {
		q.card = card
		if q.pending = !card.Active; !q.pending {
			card.activate()
		}
		return
	}
	q.letGo()
	q.Request(runtime.Abort, 0)
}

// stepPathOf is the path of entry k of a list field of plugs.
func stepPathOf(field string, k int) string { return field + "[" + strconv.Itoa(k) + "]" }
