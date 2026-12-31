// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// subScriptOverrides is STUStatescriptStateAITask, a SubScript (STUStatescriptStateSubScript: the same client slots, the same mirror, the same wire codec) whose
// graph reference sits in a graph-with-overrides config (m_subscriptConfiguration.m_graphWithOverrides): the child graph m_graph is made at the begin, its
// variables set from m_overrides (each entry an identifier m_decl, whose low 16 bits are the variable, and the value m_value),
// and destroyed at the end.
type subScriptOverrides struct {
	subScript
	part uint64 // the graph an AITask's begin wrote into runningPartVar, which its end clears
}

func (ss *subScriptOverrides) OnBegin() {
	index, values, ok := ss.configuration()
	if !ok {
		// CODE: the SubScript's begin ends the state (vt+0xC0, operation 8) when its child cannot be made (
		// returns false). An objective's AITasks take their graphs from an array by index (Storm Rising's 0x19C7 n25..n40: #18145[1]
		// to [8]) that holds fewer graphs than there are tasks; the tasks past it end at once, and the sequencer steps on to its
		// last, empty step and its m_onTasksFinishedPlug. INFERRED for the empty configuration: the maker's failure return past
		// is not read.
		ss.RequestFinish(0)
		return
	}
	found := ss.Inst.Comp.Graphs().Graph(index)
	if found == nil {
		ss.Inst.Warn(ss.Node).Once(fmt.Sprintf("sub%d", index), "SubScript graph %04X is not in the data", index)
		return
	}
	// the child's own public schema first, as the client starts its instances: 0x1457's #9472 = 4, the most players
	// "Get in the Dropship" waits for (n12: #10088 = max(1, min(#9472, the living players)))
	values = append(ss.Inst.Comp.PublicSchema(found), values...)
	child, err := ss.Inst.Comp.CreateMade(found, runtime.NoID, ss.Inst, ss.Index, values, true, runtime.MadeByUs)
	if err != nil {
		ss.Inst.Warn(ss.Node).Once("subscript"+err.Error(), "SubScript: %v", err)
		return
	}
	ss.child = child
	if ss.Node.Class == stuname.STUStatescriptStateAITask && knowsEntities(ss.Inst) {
		ss.part = uint64(graph.GraphType)<<48 | uint64(index)
		writeRunningPart(ss.Inst, ss.part)
	}
	ss.Ticks()
}

// configuration is the child's graph and schema values. m_subscriptConfiguration is a config var (types_174: STUConfigVar at +336 of
// STUStatescriptStateSubScript): a literal graph with overrides (STUConfigVarGraphWithOverrides) is read as the data holds it (schemaValues); any other
// config var is evaluated, and a graph-with-overrides value (the map that class gives) names the graph and its values: Storm Rising's
// flow 0x1954 hands each card its graph so, from the schema values its mission record launched it with (n5's #18047, the
// record's 0x467F: graph 0x1279 and its 13 values).
func (ss *subScriptOverrides) configuration() (int, []runtime.VarValue, bool) {
	value := ss.Node.Field(stuname.M_subscriptConfiguration + "." + stuname.M_graphWithOverrides + ".m_graph")
	if data.IsGUIDText(value) {
		if data.GUID(value) == 0 {
			return 0, nil, false
		}
		return int(data.GUID(value) & 0xFFFF), ss.schemaValues(), true
	}
	return graphOfMap(ss.Evaluate(ss.Node.Field(stuname.M_subscriptConfiguration), false))
}

// OnEnd is the SubScript's end and then, for an AITask that wrote its part, clearRunningPart: the client's AITask end
// runs the SubScript's end first.
func (ss *subScriptOverrides) OnEnd(finished bool) {
	ss.subScript.OnEnd(finished)
	if ss.part != 0 {
		clearRunningPart(ss.Inst, ss.part)
		ss.part = 0
	}
}

// schemaValues are the child's values m_overrides, each entry an identifier m_decl (its low 16 bits the variable) and a value
// m_value, taken whole as expr.GraphWithOverridesClass takes them (by reference: an objective's task list, Storm Rising's 0x1279 n0 0x46E1,
// reaches its child 0x19C7 as a list, which its tasks index). A tag spec is the entities it names (0x105C n13 hands "Get in the Dropship" its zone, the entity tagged 0x53C, so).
func (ss *subScriptOverrides) schemaValues() []runtime.VarValue {
	if ss.Node.Field("m_subscriptConfiguration.m_graphWithOverrides") == nil {
		_, values, _ := graphValue(ss.Evaluate(ss.Field("m_subscriptConfiguration"), false))
		return values
	}
	var values []runtime.VarValue
	for _, item := range data.Lst(ss.Node.Field(stuname.M_subscriptConfiguration + "." + stuname.M_graphWithOverrides + "." + stuname.M_overrides)) {
		o, isObject := item.(data.Object)
		if !isObject {
			continue
		}
		id := int(data.GUID(o[stuname.M_decl]) & 0xFFFF)
		if id == 0 {
			continue
		}
		value := ss.EvaluateRef(o["m_value"], false)
		if spec, isSpec := o["m_value"].(data.Object); isSpec && data.Str(spec["$"]) == tagSpecClass && knowsEntities(ss.Inst) {
			value, _ = listValue(ss.Inst, o["m_value"])
		}
		replaced := false
		for i := range values {
			if values[i].ID == id {
				values[i].Value, replaced = value, true
			}
		}
		if !replaced {
			values = append(values, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
		}
	}
	return values
}

// Tick gives the child the values that changed since: a target its parent finds after the step began (0x105C's #13847, the breach
// prompt, which the child 0x1424 passes on as #13628). INFERRED from the mission's graphs.
func (ss *subScriptOverrides) Tick() {
	if ss.child == nil {
		return
	}
	_, values, _ := ss.configuration()
	for _, v := range values {
		if v.Value == nil {
			continue
		}
		if was := ss.child.FindVar(v.Scope, v.ID, true); !expr.Equal(was.Value(), v.Value) {
			ss.child.Write(expr.VarRef{Scope: v.Scope, ID: v.ID}, true, v.Value)
		}
	}
}

// subScriptCard is STUStatescriptStateAIMissionFlowObjective: a SubScript (STUStatescriptStateSubScript > STUStatescriptStateSubScriptBase; sync codec "subscript", the same wire as the
// SubScript's: the child's id and a bit) that plays the graph of a graph-with-overrides config (m_subscriptConfiguration.m_graphWithOverrides, as
// STUStatescriptStateAITask does) and is a step of an indexed sequencer (STUStatescriptStateAIMissionFlow: all five cards of the data are the steps of the one
// in graph 0x105C). It has two plugs of its own: m_onObjectiveActivatedPlug, followed when the sequencer reaches the card (activation,
// : node offset 0x168), and m_onObjectiveDeactivatedPlug, followed when the sequencer lets it go; the
// offsets are the type's field table's (CODE). The tutorial graph wires them as a pair: the first begins the states that go
// with the card (a hint, a wait, a voice line) and the second aborts them. The string m_missionFlowObjName is a label. Its own begin
// and end make and destroy the child as a SubScript's; the activation's other work (the card's registration with the
// client's card system, nested cards) is the client's.
type subScriptCard struct {
	subScriptOverrides
	active  bool             // activated and not let go
	armed   *stepSequence    // the sequencer of the child the activation armed (+0x1F0)
	mission *missionTaskList // the mission task list activated when no sequencer is
}

// activate is the sequencer reaching the card: the first step sequencer that is on in the card's child is armed (
// ), then m_onObjectiveActivatedPlug is followed. release is the sequencer letting the card go: the armed sequencer is
// disarmed, then m_onObjectiveDeactivatedPlug is followed.
func (c *subScriptCard) activate() {
	if !c.Active {
		return
	}
	c.active, c.mission = true, nil
	c.armChild()
	c.Inst.Follow(c.Node, stuname.M_onObjectiveActivatedPlug, c.State)
}

func (c *subScriptCard) armChild() {
	c.armed = firstOnSequence(c.child)
	if c.armed != nil {
		c.armed.arm()
	} else if c.mission = firstOnMission(c.child); c.mission != nil {
		c.mission.activate()
	}
}

func (c *subScriptCard) Tick() {
	c.subScriptOverrides.Tick()
	// The server drains the child's entries after the parent can activate
	// the card. Bind its sequencer or wrapper once those entries have run.
	if c.active && c.armed == nil && c.mission == nil {
		c.armChild()
	}
}

func (c *subScriptCard) release() {
	c.active = false
	if seq := c.armed; seq != nil {
		c.armed = nil
		if seq.Active && seq.armed {
			seq.disarm()
		}
	} else if ml := c.mission; ml != nil {
		c.mission = nil
		if ml.Active && ml.active {
			ml.release()
		}
	}
	if !c.Inst.Teardown {
		c.Inst.Follow(c.Node, stuname.M_onObjectiveDeactivatedPlug, c.State)
	}
}

func registerSubScriptOverrides(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &subScriptOverrides{subScript: subScript{Base: runtime.Base{State: s}}}
	}, stuname.STUStatescriptStateAITask)
	r.State(func(s *runtime.State) runtime.Hooks {
		return &subScriptCard{subScriptOverrides: subScriptOverrides{subScript: subScript{Base: runtime.Base{State: s}}}}
	}, stuname.STUStatescriptStateAIMissionFlowObjective)
}
