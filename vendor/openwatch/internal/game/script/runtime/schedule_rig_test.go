// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// The rig of the scheduler's order tests: a graph written as the graph data's JSON whose states and actions write what
// happens to them in one log, in the order it happens.

const (
	logStateClass  = "STUStatescriptStateOrderLog"
	logFinishClass = "STUStatescriptStateOrderLogFinishing" // finishes itself at now from its enter hook
	logTickClass   = "STUStatescriptStateOrderLogTicking"   // ticks while on; a tick requests the begin of the state m_tickBegin
	logDeferClass  = "STUStatescriptStateOrderLogDeferred"  // waits in its instance's deferred list; its run follows m_onDeferredPlug
	logActionClass = "STUStatescriptActionOrderLog"
	setClass       = "STUStatescriptActionOrderSet"      // writes the int m_value to the instance variable m_var
	ifVarClass     = "STUStatescriptConditionOrderIfVar" // follows m_outPlug when its m_watch reads true
)

type orderLog struct {
	lines []string
	// answer is what the rig's world answers the config var class orderAnswerClass; a state's timer of param 2 clears it.
	answer bool
}

// orderAnswerClass is a config var the rig's world answers (orderWorld): no variable, so a state reading it is polled.
const orderAnswerClass = "STUConfigVarOrderAnswer"

// orderWorld answers orderAnswerClass with the log's answer.
type orderWorld struct {
	BaseWorld
	log *orderLog
}

// PassesEntryFilter admits a message entry's sender while the rig's world answers true.
func (w *orderWorld) PassesEntryFilter(*Instance, data.Object, uint32) bool { return w.log.answer }

func (w *orderWorld) Native(cfg expr.Config, inst *Instance) expr.Value {
	if cfg["$"] == orderAnswerClass {
		return w.log.answer
	}
	return w.BaseWorld.Native(cfg, inst)
}

func (l *orderLog) add(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *orderLog) String() string { return strings.Join(l.lines, ", ") }

// logState writes its begin, its end, its ticks and the changes of what it watches (the config var of its field m_watch,
// read at its begin); with m_timer it sets a timer of param 2 that far ahead, whose run clears the world's answer.
type logState struct {
	Base
	log       *orderLog
	finishing bool
}

func (s logState) OnEnter() {
	s.log.add("begin n%d", s.Node.Pos)
	if s.finishing {
		s.RequestFinish(0)
	}
	if s.Node.Class == logTickClass {
		s.Ticks()
	}
	if s.Node.Class == logDeferClass {
		s.Inst.AddDeferred(0, s.Counter, s.State)
	}
	if delay, ok := s.Node.Fields["m_timer"]; ok {
		s.TimerAt(data.Int(delay), 2, false)
	}
	if cfg, ok := s.Node.Fields["m_watch"]; ok {
		s.Evaluate(cfg, true)
	}
}

func (s logState) DependencyChanged() { s.log.add("changed n%d", s.Node.Pos) }

func (s logState) OnEnd(finished bool) {
	if finished {
		s.log.add("finish n%d", s.Node.Pos)
	} else {
		s.log.add("abort n%d", s.Node.Pos)
	}
}

func (s logState) Tick() {
	if s.Node.Class == logTickClass {
		s.log.add("tick n%d at %d", s.Node.Pos, s.Now())
	}
	if pos, ok := s.Node.Fields["m_tickBegin"]; ok {
		s.Inst.NodeState(s.Inst.Graph.Node(data.Int(pos))).Request(Begin, 0)
	}
	s.Base.Tick()
}

func (s logState) Timer(param int) {
	if param == 2 {
		s.log.add("timer n%d", s.Node.Pos)
		s.log.answer = false
		return
	}
	if s.Node.Class == logDeferClass {
		s.log.add("deferred n%d", s.Node.Pos)
		s.Inst.Follow(s.Node, "m_onDeferredPlug", s.State)
	}
}

// orderRig is a component of one instance of graph 1 of the given nodes (states numbered by their "state" fields), whose
// log classes write to the returned log; nothing is run.
func orderRig(t *testing.T, states, entries []int, nodes ...string) (*Component, *Instance, *orderLog) {
	t.Helper()
	list := func(xs []int) string {
		parts := make([]string, len(xs))
		for k, x := range xs {
			parts[k] = fmt.Sprint(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	store, err := graph.Parse([]byte(fmt.Sprintf(`{"graphs": [{"index": 1, "fields": {}, "states": %s, "entries": %s, "nodes": [%s]}],
		"bodies": {}}`, list(states), list(entries), strings.Join(nodes, ",\n"))))
	if err != nil {
		t.Fatal(err)
	}
	log := &orderLog{}
	registry := NewRegistry()
	registry.State(func(s *State) Hooks { return logState{Base{s}, log, false} }, logStateClass, logTickClass, logDeferClass)
	registry.State(func(s *State) Hooks { return logState{Base{s}, log, true} }, logFinishClass)
	registry.Handler(func(inst *Instance, node *graph.Node, _ *State) bool {
		log.add("run n%d", node.Pos)
		inst.Follow(node, "m_outPlug", nil)
		return true
	}, logActionClass)
	registry.Handler(func(inst *Instance, node *graph.Node, _ *State) bool {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: data.Int(node.Fields["m_var"])}, true, data.Int(node.Fields["m_value"]))
		inst.Follow(node, "m_outPlug", nil)
		return true
	}, setClass)
	registry.Handler(func(inst *Instance, node *graph.Node, caller *State) bool {
		if !expr.Truthy(inst.Evaluate(node.Fields["m_watch"], caller.TransitionWatcher())) {
			return false
		}
		return inst.Follow(node, "m_outPlug", nil)
	}, ifVarClass)
	c := NewComponent(Config{Entity: 1, Names: scripttest.Names(), Registry: registry, Graphs: store, World: &orderWorld{log: log}})
	inst, err := c.Create(store.Graph(1), NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return c, inst, log
}

// stateJSON is a state node at a position with its m_states index and its fields (each led by a comma).
func stateJSON(pos, state int, class, fields string) string {
	return fmt.Sprintf(`{"pos": %d, "rid": %d, "uid": %d, "state": %d, "remote": -1, "class": %q, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": 1%s}}`, pos, pos, pos, state, class, fields)
}

// actionJSON is an action node at a position with its fields (each led by a comma).
func actionJSON(pos int, class, fields string) string {
	return fmt.Sprintf(`{"pos": %d, "rid": %d, "uid": %d, "state": null, "remote": -1, "class": %q, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": 0, "m_isAction": 1%s}}`, pos, pos, pos, class, fields)
}

// entryJSON is a plain entry at a position whose out plug leads to the begin of the given nodes.
func entryJSON(pos int, to ...int) string {
	return fmt.Sprintf(`{"pos": %d, "rid": %d, "uid": %d, "state": null, "remote": -1, "class": "STUStatescriptEntry",
		"client_only": 0, "server_only": 0, "fields": {"m_isState": 0, "m_outPlug": %s}}`, pos, pos, pos, beginPlugTo(to...))
}

// beginPlugTo is an output plug to the begin plugs of the given nodes (an action's in plug takes it the same way).
func beginPlugTo(to ...int) string {
	parts := make([]string, len(to))
	for k, pos := range to {
		parts[k] = fmt.Sprintf(`[%d, "m_beginPlug"]`, pos)
	}
	return `{"$": "STUStatescriptOutputPlug", "links": [` + strings.Join(parts, ", ") + `]}`
}

// transitionTo is a transition plug list of one plug to the begin plugs of the given nodes.
func transitionTo(to ...int) string { return `[` + beginPlugTo(to...) + `]` }

// watchVar is an m_watch field of an instance variable.
func watchVar(id int) string {
	return fmt.Sprintf(`, "m_watch": {"$": "STUConfigVarDynamic", "m_identifier": %d, "m_global": 0}`, id)
}

// setJSON is an action at a position that writes value to the instance variable id and goes on to the begin of the given nodes.
func setJSON(pos, id, value int, to ...int) string {
	return actionJSON(pos, setClass, fmt.Sprintf(`, "m_var": %d, "m_value": %d, "m_outPlug": %s`, id, value, beginPlugTo(to...)))
}

// ifVarJSON is a condition at a position that goes on to the begin of the given nodes while the instance variable id is true.
func ifVarJSON(pos, id int, to ...int) string {
	return fmt.Sprintf(`{"pos": %d, "rid": %d, "uid": %d, "state": null, "remote": -1, "class": %q, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": 0%s, "m_outPlug": %s}}`, pos, pos, pos, ifVarClass, watchVar(id), beginPlugTo(to...))
}

// ifAnswerJSON is a condition at a position that goes on to the begin of the given nodes while the rig's world answers true.
func ifAnswerJSON(pos int, to ...int) string {
	return fmt.Sprintf(`{"pos": %d, "rid": %d, "uid": %d, "state": null, "remote": -1, "class": %q, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": 0, "m_watch": {"$": %q}, "m_outPlug": %s}}`, pos, pos, pos, ifVarClass,
		orderAnswerClass, beginPlugTo(to...))
}

// messageEntryJSON is a game message entry at a position, with a filter, for message, whose out plug leads to the given nodes.
func messageEntryJSON(pos int, message uint64, to ...int) string {
	return fmt.Sprintf(`{"pos": %d, "rid": %d, "uid": %d, "state": null, "remote": -1, "class": "STUStatescriptEntryGameMessage",
		"client_only": 0, "server_only": 0, "fields": {"m_isState": 0, "m_gameMessage": {"$": "STUConfigVarGameMessage",
		"m_gameMessage": "0x%016X"}, "m_filter": {"$": "STUStatescriptEntryFilter"}, "m_outPlug": %s}}`, pos, pos, pos, message,
		beginPlugTo(to...))
}
