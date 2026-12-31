// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

func registerActions(r *runtime.Registry) {
	r.Handler(setVar, "STUStatescriptActionSetVar")
	r.Handler(followOutOnly, "STUStatescriptActionNoOp", "STUStatescriptActionDebugText")
	r.Handler(rayCast, "STUStatescriptActionSingleRaycast")
	r.Handler(setVars, "STUStatescriptActionSetVars")
	r.Handler(cycleIndex, "STUStatescriptActionCycleIndex")
	r.Handler(repeat, "STUStatescriptActionRepeat")
	r.Handler(actionSwitch, "STUStatescriptActionSwitch")
	r.Handler(stopAbility, "STUStatescriptActionStopAbility")
	r.Handler(sendGameMessage, "STUStatescriptActionSendGameMessage")
	r.Handler(stopVoiceCategory, "STUStatescriptActionVoiceStopCurrentLine")
	r.Handler(playEffect, "STUStatescriptActionEffect", "STUStatescriptActionGlobalSound")
	r.Handler(broadcastMessage, "STUStatescriptActionBroadcastGameMessage")
	r.Handler(sendToWorld, "STUStatescriptActionBroadcastClientOnlyGameMessage")
	r.Handler(clientsMessage, "STUStatescriptActionSendClientOnlyGameMessage", "STUStatescriptActionSendClientGlobalGameMessage", "STUStatescriptActionBroadcastChat")
	r.Handler(weightedChoice, "STUStatescriptActionRandomSelectByWeight")
	r.Handler(conditionalBroadcast, "STUStatescriptActionSendClientAutomationGameMessage")
	r.Handler(getAllPets, "STUStatescriptActionGetAllPets")
	r.Handler(trackStat, "STUStatescriptActionTrackStat")
	r.Handler(actionFinished, "STUStatescriptActionCGLogicActionDone")
	r.Handler(workshopFlow, "STUStatescriptActionAbortCGLogicAction", "STUStatescriptActionLoopCGLogicAction")
}

// clientsMessage is a game message only the clients take: STUStatescriptActionSendClientOnlyGameMessage (SendClientOnlyGameMessage) gives it to entities of the
// client, STUStatescriptActionSendClientGlobalGameMessage to the client's own player. Every node of the two classes that is not client-only has a remote-sync index
// (177 and 88 in the data; the 149 and 22 client-only ones have none), as every Play effect has, and an RM item that names an
// action runs the action's presentation hook on the client (as menkai's notes read the client; its server sends the Chat action
// STUStatescriptActionBroadcastChat so). So the server runs nothing of it and keeps it as it keeps an effect, for an entity whose actions the other
// clients are told of (Component.RecordPlays: the mode entity, the map's objects, the entities the graphs make, and every body the
// others are sent, whose remote instances another client runs no node of and plays only from an RM item, CODE RVA 0xA0CCA0, after
// LeSqueed's vm-casc-parser commit 01b2eea7). INFERRED, not read in the client: that the hook of the two classes sends their message. The
// mode graphs' setup countdown is one (0xF4A pos 529 to 533: 0xFD3 with 5 to 1, the number the HUD's 0x2056 shows, its pos 16).
// STUStatescriptActionBroadcastChat "Show a text" goes the same way (the comm wheel's lines in 0x5AD, "%1$s wants to attack the objective!" in 0xE8E,
// CTF's and Lucioball's callouts: 58 nodes with a remote index, none server-only). Read in the client: the RM reader 0xA0CCA0
// runs a small item's node through 0x1B73B90, which calls the node's Execute (instance vtable 0x2651590 slot 10, 0xAD15D0: it
// evaluates the text and its arguments on the client's copy of the instance and posts the line); the class's type (0x2D13CE8)
// has the action type 0x2EAC9F0 as parent, so the reader's isA test passes. A big item instead calls slot 7, the empty stub
// 0x1CE5640 for this class (and for SetVar, StateStack and STUStatescriptActionSendClientOnlyGameMessage), so it is the small item that shows the text. The
// variables the text names (m_remoteSyncVars_Prereqs / m_remoteSyncVars_Dynamic, e.g. var 40 "the player") are in each graph's sync_vars in the install, so
// the record carries them ahead of its RM block.
func clientsMessage(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if node.Remote >= 0 {
		inst.Comp.KeepClientMessage(runtime.Play{Instance: inst.ID, Node: node}) // and the body's own client's (from main)
	}
	return noOp(inst, node, caller)
}

// setVar is SetVar: the value (failure: int 0), then a keyed insert, an element write or a plain
// assignment with the value's own type; then m_outPlug.
func setVar(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	draws := inst.Comp.Draws()
	value := inst.EvalFieldOf(node.Class, node.Fields, "m_value", nil, true)
	store(inst, node.Fields["m_out_Var"], value, node.Fields["m_index"], node.Fields["m_key"])
	if target, ok := expr.Lvalue(node.Fields["m_out_Var"]); ok {
		if v := inst.FindVar(target.Scope, target.ID, false); v != nil {
			v.Drawn = inst.Comp.Draws() != draws
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

func store(inst *runtime.Instance, outCfg any, value expr.Value, indexCfg, keyCfg any) {
	target, ok := expr.Lvalue(outCfg)
	if !ok {
		if place, steps, inside := expr.Place(outCfg, inst.Context(nil)); inside {
			if put, done := expr.Put(inst.FindVar(place.Scope, place.ID, true).Value(), steps, value); done {
				inst.Write(place, true, put)
			}
		}
		return
	}
	if keyCfg != nil {
		// the entry of an equal key takes the value in its place; a missing key is appended (0x1B6D300: ss_value_equal over
		// the entries, the value written at the entry's +0x10)
		key := inst.Evaluate(keyCfg, nil)
		current := inst.FindVar(target.Scope, target.ID, true).Value()
		var items []expr.MapItem
		if m, isMap := current.(expr.Map); isMap {
			items = slices.Clone(m.Items)
		}
		at := slices.IndexFunc(items, func(item expr.MapItem) bool { return expr.Equal(item.Key, key) })
		if at < 0 {
			items, at = append(items, expr.MapItem{Key: key}), len(items)
		}
		items[at].Value = value
		inst.Write(target, true, expr.Map{Items: items})
		return
	}
	if indexCfg != nil {
		var index int
		if _, isConfig := indexCfg.(data.Object); isConfig {
			index = expr.Int(inst.Evaluate(indexCfg, nil))
		} else {
			index = data.Int(indexCfg)
		}
		// a negative index writes nothing (0x1B6D300), nor one of 1000 or more (the path store 0x1BA5310); the element step
		// 0xF65340 drops a value that is no list for an empty list and grows a short one with elements that read Int 0
		// (0x9E9600)
		if index < 0 || index >= 1000 {
			return
		}
		var items []expr.Value
		if x, ok := inst.FindVar(target.Scope, target.ID, true).Value().(expr.Array); ok {
			items = append(items, x...)
		}
		for len(items) <= index {
			items = append(items, 0)
		}
		items[index] = value
		inst.Write(target, true, expr.Array(items))
		return
	}
	inst.Write(target, true, value)
}

// rayCast is STUStatescriptActionSingleRaycast, the RayCast action: one cast from m_startPosWS along m_dirWS for m_castLength. The client's
// Execute (0xc85820) hands m_ignoreEntities (+0x90), the start (+0xa0), direction (+0xa8), length (+0xb0), m_castRadius
// (+0xb8), m_castFilter (+0xd0) and m_type (+0x100) to the cast 0xc8dda0 that the RayCast state's update (0xc843a2) calls
// too (which makes the direction a unit vector: castDirection), so a world that casts a state's ray (RayCaster) casts this
// one the same way; then it writes m_out_HitSomething (+0xd8, 0x1ba47c0), m_out_HitEntity (+0xe0, 0x1ba4940: the null entity
// on a miss too, CODE 0xc85a0e) and, only when it hit, m_out_HitPointWS (+0xf0) and m_out_HitNormal (+0xf8, both 0x1ba5660);
// then m_outPlug. A world without RayCaster casts the map only (World.Cast). MEASURED (kit sweeps 2026-11-13/14, Roadhog 0x1C8
// n100 #3094): with HitEntity written on a hit only, the client's record held the null entity against the server's unset
// variable, one ss_rollback a sweep.
func rayCast(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	fields := node.Fields
	start, startOK := pointValue(inst, inst.Evaluate(fields["m_startPosWS"], nil))
	direction, dirOK := inst.Evaluate(fields["m_dirWS"], nil).(expr.Vec3)
	length := expr.Float(inst.Evaluate(fields["m_castLength"], nil))
	var point, normal expr.Vec3
	var entity uint32
	hit := false
	if dirOK {
		direction = castDirection(direction)
	}
	if startOK && dirOK && length > 0.0 {
		res, ran := castAction(inst, fields, start, direction, length)
		if ran {
			point, normal, entity, hit = res.Point, res.Normal, res.Entity, res.Hit
		} else {
			point, normal, hit = inst.Comp.World.Cast(start, direction, length, filterAsset(fields["m_castFilter"]))
		}
	}
	// a line for each cast with the matrix log only (eventlog.On), as grapple's: a live host wrote one for every cast, up to 15
	// a second (975 in the 2026-11-28 logs)
	if startOK && dirOK && eventlog.On {
		inst.Comp.Logf("[script] cast from (%.2f, %.2f, %.2f) along (%.3f, %.3f, %.3f) for %.1f m: %s",
			start.X, start.Y, start.Z, direction.X, direction.Y, direction.Z, length, describeHit(start, point, normal, hit))
	}
	store(inst, fields["m_out_hitSomething"], hit, nil, nil)
	store(inst, fields["m_out_hitEntity"], hitEntity(entity), nil, nil)
	if hit {
		store(inst, fields["m_out_hitPointWS"], point, nil, nil)
		store(inst, fields["m_out_hitNormal"], normal, nil, nil)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// castAction is the RayCast action's cast in a world that casts a state's ray: the query rayCastState makes.
func castAction(inst *runtime.Instance, fields data.Object, start, direction expr.Vec3, length float64) (RayResult, bool) {
	world, ok := inst.Comp.World.(RayCaster)
	if !ok {
		return RayResult{}, false
	}
	filter, asset := filterOf(fields["m_castFilter"])
	q := RayQuery{Origin: start, End: vAdd(start, vScale(direction, length)), Ignore: ignoredBy(inst, fields["m_ignoreEntities"]),
		Filter: filter, Asset: asset, Caster: inst.Comp.Entity, Nav: data.Int(fields["m_type"]) == 1}
	if cfg := fields["m_castRadius"]; cfg != nil {
		q.Radius = expr.Float(inst.Evaluate(cfg, nil))
	}
	q.Ignore = withCaster(q.Ignore, q.Caster)
	res := world.CastRay(q)
	return res, res.Ran
}

// pointValue is the point a value of a start position stands for: a vector is itself, an entity value (STUConfigVarGetEntityHeadPos gives
// "the eye of this entity") is its eye where the world knows it, else its place. After LeSqueed's vm-casc-parser commit
// 3cc08e1c: a RayCast action that read only vectors never cast from an entity's eye (the dash's aim ray of 0x1DB n8 met
// nothing and its destination was the end of its range under the floor).
func pointValue(inst *runtime.Instance, v expr.Value) (expr.Vec3, bool) {
	switch x := v.(type) {
	case expr.Vec3:
		return x, true
	case expr.Entity:
		if !expr.ValidEntity(x.ID) {
			return expr.Vec3{}, false
		}
		if eyes, ok := inst.Comp.World.(runtime.EyeWorld); ok && x.Eye {
			if at, known := eyes.EyePosition(x.ID); known {
				return at, true
			}
		}
		return inst.Comp.World.Position(x.ID), true
	}
	return expr.Vec3{}, false
}

func describeHit(start, point, normal expr.Vec3, hit bool) string {
	if !hit {
		return "no hit"
	}
	away := math.Sqrt(math.Pow(start.X-point.X, 2) + math.Pow(start.Y-point.Y, 2) + math.Pow(start.Z-point.Z, 2))
	return sprintf("hit (%.2f, %.2f, %.2f) normal (%.2f, %.2f, %.2f), %.2f m away",
		point.X, point.Y, point.Z, normal.X, normal.Y, normal.Z, away)
}

// setVars is SetVars: every {m_out_Var, m_value} pair in order.
func setVars(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	for _, item := range data.Lst(node.Fields["m_varValuePairs"]) {
		// Stock 0x1b6b560 (slot 9): a pair without m_out_Var is skipped; the value goes into a temporary that starts as
		// Int 0 (0xf672d0 tag 2), so a pair without m_value writes Int 0 ("Clear values").
		if pair, ok := item.(data.Object); ok && pair["m_out_Var"] != nil {
			// The value is read by its reference (vt+0x28 at 0x1b6b61c, as the store 0x1ba4fb0 reads its own): a list stays whole.
			var value expr.Value = int(0)
			if cfg := pair["m_value"]; cfg != nil {
				if got := inst.EvaluateRef(cfg, nil); got != nil {
					value = got
				} else if ref, dynamic := expr.Dynamic(cfg); dynamic && ref.ID != 0 {
					// A variable never set: the ref read 0x1b768a0 -> 0x1ba3c80 is given the running state, so its lookup
					// 0x1ba6be0/0x1ba6af0 makes the variable (0x1ba6070, empty, tag 0xFF) and answers its value; the
					// temporary copies that empty value (0xf638a0), not Int 0. Hanzo's 01B/B9 n153/n156 copy Ability2Active
					// (entity 0x28E9) into UseVolleyArrow 0x4A00 and AddedDamageTag 0x36E9 into 0x4A0B: the live client had
					// both empty where the server wrote Int 0 (20261108-live_7cc6ed57, 19+7 B9 rollbacks).
					inst.FindVar(ref.Scope, ref.ID, true)
					value = nil
				}
			}
			store(inst, pair["m_out_Var"], value, nil, nil)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// cycleIndex: from the current index (m_out_Index) step forward or back (m_cycleBackwards) through [0, count) and keep the
// first candidate whose condition holds; the candidate is the parameter the condition reads. None: the fail index
// (m_failIndex, -1).
// Stock Execute 0x1b6c240 (fields +0x90 count, +0x98 condition, +0xa0 backwards via 0x90bfc0, +0xa8 index, +0xb0 fail; store
// 0x1ba4a80): a negative current index starts at 0, count-1 caps it; the current index is the last candidate.
// maxScriptCount is the largest count 0x1b95d00 accepts (cmp edx, 0xc8); a larger one is reported and refused.
const maxScriptCount = 200

func cycleIndex(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	count := expr.Int(inst.EvalFieldOf(node.Class, node.Fields, "m_count", nil, false))
	target, hasTarget := expr.Lvalue(node.Fields["m_out_Index"])
	backwards := expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, "m_cycleBackwards", nil, false))
	result, found := -1, false
	// 0x1b95d00(count) refuses a count over 200 (reports it): the node then writes the fail index.
	if count > 0 && count <= maxScriptCount && hasTarget {
		current := expr.Int(inst.FindVar(target.Scope, target.ID, true).Value())
		current = min(max(current, 0), count-1)
		step := 1
		if backwards {
			step = -1
		}
		for k := 1; k <= count; k++ {
			candidate := ((current+step*k)%count + count) % count
			inst.Params = append(inst.Params, &runtime.Params{HasWildcard: true, Wildcard: candidate})
			ok := expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, "m_condition", nil, false))
			inst.Params = inst.Params[:len(inst.Params)-1]
			if ok {
				result, found = candidate, true
				break
			}
		}
	}
	// Stock 0x1b6c240 reads the fail index only when no candidate passed, into -1 (0xf65260 default -1): an unanswered
	// m_failIndex leaves -1, not 0.
	if fail := node.Fields["m_failIndex"]; fail != nil && !found {
		if v := inst.Evaluate(fail, nil); v != nil {
			result = expr.Int(v)
		}
	}
	if hasTarget {
		inst.Write(target, true, result)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// StatTracker is a world that keeps the players' stats (the board's numbers) for the graphs' TrackStat.
type StatTracker interface {
	// TrackStat adds an amount to a stat of the player an entity is (its body, or its player entity); false when it is none.
	TrackStat(entity uint32, stat uint64, amount float64) bool
}

// SecondaryStatTracker records the denominator input of a graph's ratio stat.
type SecondaryStatTracker interface {
	TrackSecondaryStat(entity uint32, stat uint64, amount float64) bool
}

// trackStat is TrackStat (STUStatescriptActionTrackStat), after LeSqueed's vm-casc-parser commit c6a7e5c6 (nodes/actions.go): m_amount is added
// to m_stat and to each of m_stats of the player m_targets names (the entity itself, or each entity of a list); then m_outPlug.
// The stats are an ability's own (a weapon's final blows, a dash's kills): the player stats (eliminations, damage, healing,
// deaths) are the engine's. MEASURED (d31 graph cache): 491 nodes in 208 graphs, none client-only; the blade's final blow 0x304 n70 adds 1 to
// 0x...2B3 and 0x...2B4. HYPOTHESIS (gap-graph-damage): the client's handler adds the amount as the board shows it (no client reader read);
// refuted by a board whose ability stat moves by another amount than the node's.
func trackStat(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	tracker, primary := inst.Comp.World.(StatTracker)
	secondaryTracker, secondary := inst.Comp.World.(SecondaryStatTracker)
	if primary || secondary {
		amount := expr.Float(inst.EvalFieldOf(node.Class, node.Fields, "m_amount", nil, false))
		var stats []uint64
		if stat := data.GUID(node.Fields["m_stat"]); stat != 0 {
			stats = append(stats, stat)
		}
		for _, item := range data.Lst(node.Fields["m_stats"]) {
			if stat := data.GUID(item); stat != 0 {
				stats = append(stats, stat)
			}
		}
		secondaryStats := data.Lst(node.Fields["m_secondaryStats"])
		if amount != 0 && (len(stats) > 0 || len(secondaryStats) > 0) {
			for _, target := range expr.Entities(inst.EvalFieldOf(node.Class, node.Fields, "m_targets", nil, true)) {
				if primary {
					for _, stat := range stats {
						tracker.TrackStat(target, stat, amount)
					}
				}
				if secondary {
					for _, item := range secondaryStats {
						if stat := data.GUID(item); stat != 0 {
							secondaryTracker.TrackSecondaryStat(target, stat, amount)
						}
					}
				}
			}
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// repeat is STUStatescriptActionRepeat (client Execute 0x1b6cb20). m_count is an int expression, read once before the first pass
// and 0 when it cannot be read. Pass i of 0 to count-1 pushes i as the loop index the expressions see
// (the same parameter cycleIndex gives its condition), m_out_Var is set to m_value (evaluated under that index), and the
// body plug m_afterEachSetPlug is followed. The store is 0x1ba4fb0(m_out_Var, m_value): no m_out_Var stores nothing; the value is
// read into a temporary preset to Int 0 (0xf672d0 tag 2), so a node without m_value, or a value left unanswered, writes Int 0. Only after the last pass does the node follow m_outPlug
// (0x1b6eba0). The client puts no upper limit on the count. The mode graphs walk their teams with this node.
func repeat(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	count := expr.Int(inst.EvalFieldOf(node.Class, node.Fields, "m_count", nil, false))
	value := node.Fields["m_value"]
	for i := 0; i < count && !inst.Stopped; i++ {
		inst.Params = append(inst.Params, &runtime.Params{HasWildcard: true, Wildcard: i})
		if out := node.Fields["m_out_Var"]; out != nil {
			var v expr.Value = int(0)
			if value != nil {
				if got := inst.EvaluateRef(value, nil); got != nil { // 0x1ba4fb0 reads it by reference (vt+0x28)
					v = got
				}
			}
			store(inst, out, v, nil, nil)
		}
		inst.Follow(node, "m_afterEachSetPlug", nil)
		inst.Params = inst.Params[:len(inst.Params)-1]
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// actionSwitch is ActionSwitch (client Execute 0x1b6cd50): the switch value m_switchValue (+0xa8) and each case's m_value are read
// into temporaries preset to Int 0 (tag 2), so an unanswered or absent value is 0; a case without m_value stands for its own
// index when m_nullCaseBehavior (+0xb8) is 1, else for 0 (0x1b6ceaa, 0xf66e10). Every case equal to the value (0xf638c0) is followed
// in order (0x1b740e0); unless m_allowMultipleOutputPulses (+0xa0, read as a bool by 0xf64940) is set the first match ends the walk. With no
// match the default m_defaultPlug (+0xb0) is followed, then m_outPlug.
func actionSwitch(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	every := expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, "m_allowMultipleOutputPulses", nil, false))
	value := orIntZero(inst.EvalFieldOf(node.Class, node.Fields, "m_switchValue", nil, false))
	byIndex := data.Int(node.Fields["m_nullCaseBehavior"]) == 1
	matched := false
	for number, item := range data.Lst(node.Fields["m_casePlugs"]) {
		c, ok := item.(data.Object)
		if !ok {
			continue
		}
		var want expr.Value = int(0)
		if c["m_value"] != nil {
			want = orIntZero(inst.Evaluate(c["m_value"], nil))
		} else if byIndex {
			want = number
		}
		if expr.Equal(value, want) {
			inst.Follow(node, sprintf("m_casePlugs[%d]", number), nil)
			matched = true
			if !every {
				break
			}
		}
	}
	if !matched {
		inst.Follow(node, "m_defaultPlug", nil)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// orIntZero is a value read into a temporary preset to Int 0: an unanswered value stays 0.
func orIntZero(v expr.Value) expr.Value {
	if v == nil {
		return int(0)
	}
	return v
}

func messageParams(inst *runtime.Instance, node *graph.Node) *runtime.Params {
	return messageParamsIn(node, func(cfg any) expr.Value { return inst.EvaluateRef(cfg, nil) })
}

// messageParamsIn is messageParams with the values evaluated by evaluate.
func messageParamsIn(node *graph.Node, evaluate func(cfg any) expr.Value) *runtime.Params {
	params := &runtime.Params{}
	items := data.Lst(node.Fields["m_params"])
	if len(items) > 0 { // a send with none reads no map
		params.ByID = make(map[int]expr.Value, len(items))
	}
	for _, item := range items {
		if o, ok := item.(data.Object); ok {
			params.ByID[int(data.GUID(o["m_def"])&0xFFFF)] = evaluate(o["m_value"])
		}
	}
	return params
}

// sendMessage sends a game message: to this entity's own instances, or through the world to another entity. The message
// is the value of m_gameMessage: a game message config var, or an expression that gives one (0x5AD n165 takes it from a
// map by the option).
func sendMessage(inst *runtime.Instance, node *graph.Node, caller *runtime.State) {
	message := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_gameMessage", nil, false))
	if message == 0 {
		return
	}
	comp := inst.Comp
	targets := messageTarget(node)
	var target expr.Value = expr.Entity{ID: comp.Entity}
	if targets != nil { // read whole: the client's execute 0x905f80 walks the targets with the list iterator 0x1b7e940/0x1b7f680/0x1b7f700
		target = inst.EvaluateRef(targets, nil)
	}
	// every one of a list, in any world: the client's execute (0x905f80) has no world test, a hero's and a made entity's graphs send to
	// lists too (the notice targets STUConfigVarSeenByEntitiesList)
	entities := expr.Entities(target)
	// the client's execute (0x905f80) splits the targets into "self" (a flag, so the own entity gets the message once however
	// often the list names it) and the others, and builds the message only when one is left: parameters after the targets
	self, others := false, make([]uint32, 0, len(entities))
	for _, entity := range entities {
		switch {
		case entity == comp.Entity:
			self = true
		case entity != expr.InvalidEntity:
			others = append(others, entity)
		}
	}
	if !self && len(others) == 0 {
		return
	}
	params := messageParams(inst, node)
	params.Instigator, params.HasInstigator = messageInstigator(inst, node), true // one message object for every target
	if self {
		comp.SendMessage(message, params, comp.Entity)
	}
	for _, entity := range others {
		comp.World.SendMessage(entity, message, params, comp.Entity)
	}
}

// messageInstigator is the instigator a sent game message carries (0x905f80 -> 0x1ba7e30, the message's +0x9c, which a receiving
// entry's m_out_Instigator takes): the value of m_instigatorOverride when the node has one (224E n163), else the sending instance's own
// instigator (0x1b92e50, instance +0x234). An invalid one is replaced by the sender when the message is read (0x1ba7e60).
func messageInstigator(inst *runtime.Instance, node *graph.Node) uint32 {
	if cfg := node.Fields["m_instigatorOverride"]; cfg != nil {
		return expr.ToEntity(inst.Evaluate(cfg, nil))
	}
	return inst.Instigator
}

// sendGameMessage is ActionSendGameMessage (0x905f80): a node with no target expression sends nothing (its target walk,
// 0x1b803d0, gives no entity for a null expression, and the execute returns before it builds the message; CE4 n125), then
// m_outPlug.
func sendGameMessage(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if messageTarget(node) != nil {
		sendMessage(inst, node, caller)
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// Broadcaster is a world that gives a game message to every entity that listens for it.
type Broadcaster interface {
	// Broadcast gives the message to the entities of the world, from the entity whose graph sends it.
	Broadcast(message uint64, params *runtime.Params, sender uint32)
}

// broadcastMessage is ActionBroadcastGameMessage (STUStatescriptActionBroadcastGameMessage, no client code): the message goes to every entity. A world that
// is not a Broadcaster (a hero's body: the emotes' graphs send with it) sends it as SendGameMessage does.
func broadcastMessage(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	b, ok := inst.Comp.World.(Broadcaster)
	if !ok { // the broadcast has no target field: sendMessage's own entity
		sendMessage(inst, node, caller)
		return noOp(inst, node, caller)
	}
	// m_gameMessage evaluated, a literal or a variable: Storm Rising's 0x198D n10 broadcasts #20255, which the mission record
	// 0x0308000000000001 overrides with 0xDB9 for its flow graph 0xFF9, and the map's 0x1A51, 0x1A52 and 0x1CF4 wait for it
	if message := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_gameMessage", nil, false)); message != 0 {
		b.Broadcast(message, messageParams(inst, node), inst.Comp.Entity)
	}
	return noOp(inst, node, caller)
}

// sendToWorld is STUStatescriptActionBroadcastClientOnlyGameMessage: an action with the fields of ActionBroadcastGameMessage and no other (m_gameMessage, m_params and
// m_instigatorOverride, which none of its ten nodes in the data sets): a game message with no target. In a world that is a Broadcaster (the
// mode's, a map object's) it is given to every entity, as STUStatescriptActionBroadcastGameMessage's is; in any other the action only follows m_outPlug.
//
// Stock slot 10 0x9064b0 (vq6): m_gameMessage (+0xa0) evaluated, nothing sent when it gives none; message built (0x1ba7970) with
// the own entity as sender (0xd0d880 -> 0x1ba7e60), the instigator m_instigatorOverride (+0xa8) or the instance's (0x1b92e50 -> 0x1ba7e30;
// carried in the params, Params.Instigator, vq7) and every m_params entry (0x1ba7c60); then every entity of the
// owner's world (vt+0x70 -> +0x240, iterated 0x60b0c0) gets it through 0x1b8c580, the sender included (flag target != sender,
// unread). Shape first seen in the one place a graph the server runs has both: Control's mode
// runs it straight after a STUStatescriptActionBroadcastGameMessage of the same message (0xEC2 pos 395 then 396, message 0xC4F). Nothing on the server takes what it sends
// today: four of its ten nodes are the clients' alone, and the listeners the data has for the messages of the other six are
// client-only entries of other graphs (0x7F1, sent by 0xD28, 0x100B and 0x180A: 0xD1D, 0xD29, 0xD57, 0xF45, 0x194F, 0x1A52; 0x96C
// and 0x96D, sent by 0x112A: 0x1135); 0xC4F has none.
func sendToWorld(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if b, ok := inst.Comp.World.(Broadcaster); ok {
		if message := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_gameMessage", nil, false)); message != 0 {
			params := messageParams(inst, node)
			params.Instigator, params.HasInstigator = messageInstigator(inst, node), true
			b.Broadcast(message, params, inst.Comp.Entity)
		}
	}
	return noOp(inst, node, caller)
}

// stopVoiceCategory is the action that cuts short what its targets are saying: the client's execute 0xcb9c70 has the voice system
// (0xb1b460) stop the current line of m_category for every entity of m_targets. The server keeps no record of the lines that play,
// so it has none to stop; it records that the node ran, as playEffect does, for the clients that run the graph (Component.RecordPlays).
// HYPOTHESIS: nothing more is needed, because the emote graph 0x69A is run by its owner's client alone and bodies record no plays;
// refuted by a retail server that has to send this node.
func stopVoiceCategory(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	inst.Comp.KeepPlay(runtime.Play{Instance: inst.ID, Node: node})
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// stopAbility is ActionStopAbility: the running abilities of the instance stop (one per graph in the hero data).
//
// Stock 0xc84040 (slot 9) only queues a timeline event with param 3 at now+0 (0x1b714e0) on every Ability node of the
// instance and then follows the out plug (tail 0x1b6eba0); the Ability's event slot 18 (0xc846d0, param 3 -> 0xc96550)
// stops it when the event is due. So the out plug runs first, with the abilities still on, and they stop afterwards.
func stopAbility(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	inst.Follow(node, "m_outPlug", nil)
	for _, state := range inst.States() {
		if a, ok := stateOf[*Ability](state); ok && state.Active {
			a.Stop()
		}
	}
	return true
}

// noOp is the actions with no effect on the server's graph state (effects, stats, client-only messages).
// playEffect is Play effect: the server plays nothing, but an entity whose effects other clients are told to play keeps that
// it ran (Component.RecordPlays), and follows m_outPlug. STUStatescriptActionGlobalSound is a second play-effect action (vtable 0x262CAB0): its
// execute (slot 10, 0x97EA70) and slot 11 (0x97F0D0) evaluate m_soundEffect to an effect asset and file a play request
// (0x6027B0, 0x1B4EC40, 0xA08880), writing nothing back (vq6); every one of its nodes the server runs has a remote-sync index
// (58 of 58 in the install, as 768 of the 783 STUStatescriptActionEffect nodes do), the RM item that tells the other clients
// to play it (TestPlayEffectActionsTheServerRunsHaveARemoteIndex).
func playEffect(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	inst.Comp.KeepPlay(runtime.Play{Instance: inst.ID, Node: node})
	return noOp(inst, node, caller)
}

// actionFinished is STUStatescriptActionCGLogicActionDone, the last node of the Workshop action graphs (0x1D7B n1 after its send; Wait 0x1370 after its
// StateWait): the action is over (Instance.Finished, which workshop.Executor reads), then m_outPlug. HYPOTHESIS from the graphs'
// shape (no client code read): whether stock also ends the instance's states here.
func actionFinished(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	inst.Finished = true
	return noOp(inst, node, caller)
}

// workshopFlow is the Workshop flow nodes Abort STUStatescriptActionAbortCGLogicAction and Loop STUStatescriptActionLoopCGLogicAction (the only node besides entry, "action
// finished" and the If of the "... If" forms in the catalogue's graphs 0x1377/0x1378/0x1D9F/0x1DA0 and 0x1DA1..0x1DA3/0x1DA6):
// they ask the rule executor to stop or restart the rule (Instance.Flow), the byte fields m_onlyIfConditionIsTrue (+0x90) / m_onlyIfConditionIsFalse
// (+0x91) naming the "If Condition Is True" / "If Condition Is False" forms, then m_outPlug. No client impl record
// (stock.csv: failed, the stock client never runs them): server code, semantics from the catalogue names.
func workshopFlow(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	f := runtime.Flow{Kind: runtime.FlowAbort, When: runtime.FlowAlways}
	if node.Class == "STUStatescriptActionLoopCGLogicAction" {
		f.Kind = runtime.FlowLoop
	}
	if data.Truthy(node.Fields["m_onlyIfConditionIsTrue"]) {
		f.When = runtime.FlowIfTrue
	} else if data.Truthy(node.Fields["m_onlyIfConditionIsFalse"]) {
		f.When = runtime.FlowIfFalse
	}
	inst.Flow = f
	return noOp(inst, node, caller)
}

func noOp(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// weightedChoice is STUStatescriptActionRandomSelectByWeight: one of the plugs of m_weightedPlugs (each with a weight m_weight) is followed, then m_outPlug.
//
// Stock slot 9 0x1b6d010: each entry's m_weight is evaluated to a float (0xf64c80, default 0; a null entry or an unanswered
// weight is 0, a negative weight is not clamped) into a running sum c[i]; the draw is 0x439060(0, sum), the first entry with
// draw < c[i] is followed (0x1b740e0, before the base tail 0x1b6eba0 follows m_outPlug) and none is when no c[i] passes (a sum
// of 0, a trailing "none" share). HYPOTHESIS: a negative sum draws 0 (0x439060 with max < min is unread).
func weightedChoice(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	entries := data.Lst(node.Fields["m_weightedPlugs"])
	weights := make([]float64, len(entries))
	total := 0.0
	for i, item := range entries {
		if o, ok := item.(data.Object); ok {
			weights[i] = expr.Float(inst.Evaluate(o["m_weight"], nil))
		}
		total += weights[i]
	}
	draw := 0.0
	if total > 0 {
		draw = inst.Context(nil).Rand().FloatRange(0, total)
	}
	if i := weightedPick(weights, draw); i >= 0 {
		if o, ok := entries[i].(data.Object); ok {
			inst.FollowPlug(o, nil)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// weightedPick is the stock pick of 0x1b6d010: the first index whose running sum of weights is above draw, -1 when none is.
func weightedPick(weights []float64, draw float64) int {
	sum := 0.0
	for i, w := range weights {
		sum += w
		if draw < sum {
			return i
		}
	}
	return -1
}

// PetLister is a world that knows an entity's pets: STUStatescriptActionGetAllPets's list.
type PetLister interface {
	// PetsOf are the entities whose pet master is the entity; known false where the world keeps no pets.
	PetsOf(master uint32) (pets []uint32, known bool)
}

// getAllPets is STUStatescriptActionGetAllPets {m_forEntity, m_outPets}: the pets of the entity m_forEntity names, as a list in the
// variable m_outPets names, then m_outPlug. The class has no client vtable (server-only, no PC code for it): the list is
// INFERRED from its name and its uses, which all read the variable as a list (an ArrayChoose's m_array, then a DestroyEntity
// or a ForEachTarget): the death graph's 0x5D1 (the mode's order back at a round's change) 0x1CB n70 -> n84 (1 server frame)
// -> n72 GetAllPets(PrimaryPossessor(owner)) -> n255 ArrayChoose(candidate != owner) -> n73 DestroyEntity -> n74 -> n206/n162
// -> n163 0x685 (the spawn request), so every pet of the player but the body goes before the body comes back; Echo's
// Duplicate 0x19EB n45 / n164 -> n151 / n165 -> n152 ForEachTarget -> n153 DestroyEntity. A world with no pets (no
// PetLister, or one that does not know) gets the old reading: the entity itself, left as it is when it gives nothing.
func getAllPets(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if cfg := node.Fields["m_forEntity"]; cfg != nil {
		if value := inst.Evaluate(cfg, nil); value != nil {
			if lister, ok := inst.Comp.World.(PetLister); ok {
				if master := expr.Entities(value); len(master) == 1 {
					if pets, known := lister.PetsOf(master[0]); known {
						list := expr.Array{}
						for _, pet := range pets {
							list = append(list, expr.Entity{ID: pet})
						}
						value = list
					}
				}
			}
			store(inst, node.Fields["m_outPets"], value, nil, nil)
		}
	}
	return noOp(inst, node, caller)
}

// conditionalBroadcast is STUStatescriptActionSendClientAutomationGameMessage: the broadcast action STUStatescriptActionBroadcastGameMessage's fields with m_condition (null in every use in
// the data): the message goes to every entity when the condition is absent or true; then m_outPlug. HYPOTHESIS for the
// condition's reading (it is the only field the two classes do not share).
func conditionalBroadcast(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if cfg := node.Fields["m_condition"]; cfg != nil && !expr.Truthy(inst.Evaluate(cfg, nil)) {
		return noOp(inst, node, caller)
	}
	return broadcastMessage(inst, node, caller)
}

// followOutOnly is an action whose stock execute only follows m_outPlug: STUStatescriptActionNoOp keeps the base action's slots (vtable
// 0x27ac260, stock catalog base-default, no own slot), and STUStatescriptActionDebugText ("Log a value") has slot 9 0x9095a0 -> the shared
// executor 0x1b6eba0, which calls the node's hooks and follows the plug at +0x88 (0x1b73fa0); the retail client logs nothing.
func followOutOnly(i *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	i.Follow(node, "m_outPlug", nil)
	return true
}
