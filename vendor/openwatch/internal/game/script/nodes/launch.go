// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"
	"slices"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Launcher is a world that finds the script component of any entity, the asking one's too; nil when the server runs none for it.
type Launcher interface {
	LaunchOn(entity uint32) *runtime.Component
}

func registerLaunch(r *runtime.Registry) {
	r.Handler(playScript, "STUStatescriptActionPlayScript")
	r.Handler(stopScript, "STUStatescriptActionStopScript")
}

// playScript is PlayScript (STUStatescriptActionPlayScript), client 0x906D50: a graph is launched on every target, then m_outPlug
// follows whatever came of it.
func playScript(inst *runtime.Instance, node *graph.Node, _ *runtime.State) bool {
	if world, ok := inst.Comp.World.(Launcher); ok {
		launchOnTargets(inst, node, world)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// launchOnTargets launches the graph a PlayScript names on each entity of m_targets that has a script component.
func launchOnTargets(inst *runtime.Instance, node *graph.Node, world Launcher) {
	index, schema, ok := launchGraph(inst, node)
	if !ok {
		return
	}
	g := inst.Comp.Graphs().Graph(index)
	if g == nil {
		inst.Comp.Warn().Once(fmt.Sprintf("launch/nograph/%04X", index), "PlayScript: the data holds no graph %04X", index)
		runtime.CensusLackedGraph(node.Class, index)
		return
	}
	targets := entitiesOf(inst.EvalFieldOf(node.Class, node.Fields, "m_targets", nil, true))
	if len(targets) == 0 {
		return
	}
	l := runtime.Launch{
		Graph:      g,
		Policy:     data.Int(node.Fields["m_stackingBehavior"]),
		Schema:     schema,
		Params:     messageParams(inst, node),
		Sender:     inst.Comp.Entity,
		Instigator: instigatorOf(inst, node),
		// m_persistIfIdle 0 (node +0xC4, the record byte +200 of 0x906D50) makes the instance stop itself once idle (0x64CD10)
		IdleStop:  !data.Truthy(node.Fields["m_persistIfIdle"]),
		ServerRun: inst.ServerRun,
		FromAura:  inst.FromAura(),
	}
	for _, target := range targets {
		comp := world.LaunchOn(target)
		if comp == nil {
			inst.Comp.Warn().Once(fmt.Sprintf("launch/noscript/%04X", index), "PlayScript: entity %08X has no script to run graph %04X on",
				target, index)
			continue
		}
		runAhead(inst, node, g, target, comp.World)
		comp.Launch(launchFor(l, target, comp))
		eventlog.ScriptOnOther(index, inst.Comp.Entity, target)
	}
}

// launchFor is l for target on comp: For names the target when comp is another entity's (runtime.Launch.For).
func launchFor(l runtime.Launch, target uint32, comp *runtime.Component) runtime.Launch {
	if target != comp.Entity {
		l.For = target
	}
	return l
}

// launchGraph is the graph a PlayScript names and the schema values the new instance gets: m_graphWithOverridesHandle evaluated in the
// launching instance, when it gives a map whose GraphOverridesKey item is a graph (STUConfigVarGraphWithOverrides {m_graphWithOverrides: {m_graph,
// m_overrides}}, expr graphWithOverrides), that graph with every other item of the map as a schema value, else m_script's graph
// (STUConfigVarStatescriptGraph {m_graph}, or a config var that gives the graph).
func launchGraph(inst *runtime.Instance, node *graph.Node) (int, []runtime.VarValue, bool) {
	return launchGraphIn(node, func(cfg any) expr.Value { return inst.Evaluate(cfg, nil) })
}

// launchGraphIn is launchGraph with the node's fields evaluated by the function given (for a for-each, whose body reads them in its element's
// scope, endsequence.go). The client's 0xd05510 evaluates m_graphWithOverridesHandle (vt+0x28) and takes a type-13 value's 0x4065 item as the
// graph; 0xd055d0 copies the map's other items as {id, value}, the zeroed value of an override that gave nothing (I32 0)
// included, and the new instance gets them after the graph's defaults (0xbe90c0 / 0xd50010: 0x1b8cfe0). A key set twice
// keeps the later value.
func launchGraphIn(node *graph.Node, evaluate func(cfg any) expr.Value) (int, []runtime.VarValue, bool) {
	if cfg := node.Fields["m_graphWithOverridesHandle"]; cfg != nil {
		// a map that names no graph launches nothing (older graph fixtures use the decoded .01B extension in the type slot,
		// installed records the stored 0x0580 type)
		value := evaluate(cfg)
		if with, isMap := value.(expr.Map); isMap {
			if g, ok := with.Get(expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}).(expr.Asset); ok && (validGraph(g.GUID) || g.GUID>>48 == 0x01B0 && g.GUID&0xFFFF != 0) {
				if index, schema, ok := graphOfMap(value); ok {
					return index, schema, true
				}
			}
		}
	}
	// Configured and dynamic graph values use the same map as a literal graph
	// with overrides. Resolve it in the launching instance so nested schemas
	// retain their values, including false and integer zero.
	if index, schema, ok := graphValue(evaluate(node.Fields["m_graphWithOverridesHandle"])); ok {
		return index, schema, true
	}
	if node.Fields["m_graphWithOverridesHandle"] != nil {
		if index, ok := firstPairGraph(evaluate(node.Fields["m_graphWithOverridesHandle"])); ok {
			return index, nil, true
		}
	}
	script, isObject := node.Fields["m_script"].(data.Object)
	if !isObject {
		return 0, nil, false
	}
	if named, has := script["m_graph"]; has { // the graph stands in the record itself: nothing to evaluate
		guid := data.GUID(named)
		return int(guid & 0xFFFF), nil, guid != 0
	}
	if asset, ok := evaluate(script).(expr.Asset); ok && asset.GUID>>48 == graph.GraphType {
		return int(asset.GUID & 0xFFFF), nil, true
	}
	return 0, nil, false
}

// firstPairGraph is the graph of a graph with a subscript configuration (expr.GraphEntriesClass) handed to a PlayScript: CODE, the
// client's 0xD05510 finds no type-13 map with the 0x4065 item in it and falls back (0xD05586) to 0x8F6A90 with type 27, which
// evaluates the handle again and takes ss_value_to_id (0xF65540) of it: for a list (type 12, 0xF6554E) the id of its first
// element's value (+0x10 of the 32-byte pair 0x687A30 appends). The subscript configuration's value (0xD05A80) is such a list
// of pairs whose first is (int 0, graph); the server holds it as a Map whose first key is I32(0). The fallback hands the launch
// no map (0xD0559A: a4[3] = 0), so no schema value goes with it. DATA: the units' body graph 0xE62 n118 to n122 take their
// graphs so from the definition's overrides (the Trooper 0x1D40: #9706 = 0xE20, #9707 = 0xE5E, #9711 = 0x1231).
func firstPairGraph(v expr.Value) (int, bool) {
	with, ok := v.(expr.Map)
	if !ok || len(with.Items) == 0 || with.Items[0].Key != expr.I32(0) {
		return 0, false
	}
	g, ok := with.Items[0].Value.(expr.Asset)
	if !ok || !validGraph(g.GUID) {
		return 0, false
	}
	return int(g.GUID & 0xFFFF), true
}

// graphOfMap is the graph and schema values of a graph-with-overrides value (expr.GraphWithOverridesClass's map): its
// GraphOverridesKey item is the graph, every other item a schema value of the instance variable its key's low 16 bits name (a key
// set twice keeps the later value). False for any other value.
func graphOfMap(v expr.Value) (int, []runtime.VarValue, bool) {
	with, ok := v.(expr.Map)
	if !ok {
		return 0, nil, false
	}
	g, ok := with.Get(expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}).(expr.Asset)
	if !ok || g.GUID == 0 {
		return 0, nil, false
	}
	var schema []runtime.VarValue
	for _, item := range with.Items {
		key, ok := item.Key.(expr.Asset)
		if !ok || key.GUID == guidname.IdentifierGraphOverridesKey || item.Value == nil {
			continue
		}
		id := int(key.GUID & 0xFFFF)
		schema = slices.DeleteFunc(schema, func(v runtime.VarValue) bool { return v.ID == id })
		schema = append(schema, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: item.Value})
	}
	return int(g.GUID & 0xFFFF), schema, true
}

// instigatorOf is the entity behind what a node launches or applies: the one m_overrideInstigatorEntity gives, else the one behind
// this instance, else the instance's owner, be it an entity or not.
func instigatorOf(inst *runtime.Instance, node *graph.Node) uint32 {
	if override := node.Fields["m_overrideInstigatorEntity"]; override != nil {
		if entity := expr.ToEntity(inst.Evaluate(override, nil)); expr.ValidEntity(entity) {
			return entity
		}
	}
	if expr.ValidEntity(inst.Instigator) {
		return inst.Instigator
	}
	return inst.Owner
}

// entitiesOf is the valid entities a value names, an entity or a list of them, each once and in the list's order. What else stands in
// a list is passed over, a list within it too.
func entitiesOf(v expr.Value) []uint32 { return appendEntitiesOf(nil, v) }

// appendEntitiesOf appends entitiesOf(v) to found, an empty list.
func appendEntitiesOf(found []uint32, v expr.Value) []uint32 {
	items, isList := v.(expr.Array)
	if !isList {
		items = expr.Array{v}
	}
	for _, item := range items {
		if e, ok := item.(expr.Entity); ok && expr.ValidEntity(e.ID) && !slices.Contains(found, e.ID) {
			found = append(found, e.ID)
		}
	}
	return found
}

// stopScript is StopScript (STUStatescriptActionStopScript), stock 0x1b6c8f0 (slot 9): m_instanceID (+0x90) is read as an int (0xf65260) and cut
// to 16 bits (movzx); a non-zero id stops that instance of the component (0x1b8d3b0 -> 0x1b92c30), none when no instance has
// the id; an absent field or id 0 stops the own instance, root or child alike (runtime Component.Stop). Then m_parentPulseToFire (+0x98,
// an identifier, 0xf65540) goes to 0x1b949a0 with the OWN instance whatever was stopped: see stopExit. Then m_outPlug (tail
// 0x1b6eba0), which a stopped instance does not follow.
func stopScript(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	target := inst
	if other := node.Fields["m_instanceID"]; other != nil {
		if id := expr.Int(inst.Evaluate(other, nil)) & 0xFFFF; id != 0 && id != inst.ID {
			target = inst.Comp.Instance(id)
		}
	}
	inst.Comp.Stop(target)
	if exit := node.Fields["m_parentPulseToFire"]; exit != nil {
		if id, ok := inst.Evaluate(exit, nil).(expr.Asset); ok {
			stopExit(inst, id.GUID)
		}
	}
	if !inst.Stopped {
		inst.Follow(node, "m_outPlug", nil)
	}
	return true
}

// stopExit is stock 0x1b949a0 (instance, identifier): with a non-zero identifier and a parent instance (+0x28, looked up by id
// 0x1b8d3b0) it takes the parent's state at the instance's parent state index (+0x2c), that state's node (0x1b71c90) and its
// exit list at node +0x110 (the SubScript's m_subScriptNotificationPulses, STUStatescriptOutputPlugSubScript plugs); the first exit whose m_identifier (+0x28) is the
// identifier is fired on that state (0x1b71470: an output event, kind 1, at now with the exit's index; skipped while the parent
// instance has flag 0x4 at +0x318, not modelled). The one data use, 0xDC7 n8 under 0x102F's SubScript (exit 0x0D8000000000244F),
// has no links on that exit.
func stopExit(inst *runtime.Instance, id uint64) {
	if id == 0 || inst.Parent == nil || inst.ParentState < 0 {
		return
	}
	state := inst.Parent.State(inst.ParentState)
	if state == nil || state.Node == nil {
		return
	}
	for _, item := range data.Lst(state.Node.Fields["m_subScriptNotificationPulses"]) {
		plug, ok := item.(data.Object)
		if ok && data.GUID(plug["m_identifier"]) == id {
			inst.Parent.FollowPlug(plug, state)
			return
		}
	}
}
