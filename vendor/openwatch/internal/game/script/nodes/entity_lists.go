// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The classes that let a mode graph find the map's objects and talk to them: lists of entities (arrays and tag specs), the filter
// state that keeps such a list, and the state that gives an entity target tags. They need a world that knows its entities
// (runtime.Directory, runtime.Tagger) for their tag specs and tags; in any other world the states do nothing (as they did
// before they were modelled). The array actions (ArrayAdd, ArrayClear, ArrayRemove) work on their list of values in every
// world, a hero body's among them, after LeSqueed's vm-casc-parser commit 91f8bac6: they act on plain values, and both sides
// run them (MEASURED there over the install's 500 nodes of the four classes: 374 on both sides, 55 client-only, 71
// server-only); a body that left them plain kept a list its graph clears (the charge graph 0x7D n29 and n31: the caught enemy
// in #562 and the knocked ones in #563 stayed after the run, and the release, n28's false plug, never came). Only an ArrayAdd
// of a tag spec needs the world's directory (listValue), and is skipped with a note where there is none.

// knowsEntities reports whether the component's world knows its entities: only then do the entity collections work.
func knowsEntities(inst *runtime.Instance) bool {
	_, ok := inst.Comp.World.(runtime.Directory)
	return ok
}

func registerEntityLists(r *runtime.Registry) {
	// STUStatescriptActionArrayAddDeep has ArrayAdd's own fields (m_out_Array, m_value); the match's end appends its last steps
	// with it (0x180A pos 19 to 21).
	r.Handler(arrayAdd, stuname.STUStatescriptActionArrayAdd, addOneClass)
	r.Handler(arrayClear, stuname.STUStatescriptActionArrayClear)
	r.Handler(arrayRemove, stuname.STUStatescriptActionArrayRemove)
	r.Handler(collectEntities, collectClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &filterEntities{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateFilterArray)
	r.State(func(s *runtime.State) runtime.Hooks { return &applyTags{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateApplyTargetTags)
	r.Handler(addTargetTags, stuname.STUStatescriptActionAddTargetTags)
	r.Handler(removeTargetTags, stuname.STUStatescriptActionRemoveTargetTags)
}

// scriptCountCap is the client's script count cap (0x1b95d00: a count over 200, 0xc8, is reported and refused).
const scriptCountCap = 200

// addOneClass is the ArrayAdd class that adds its value as a single entry (stock slot 15 0x1b6bcb0).
const addOneClass = stuname.STUStatescriptActionArrayAddDeep

// tagSpecClass is a tag spec: the placed entities that carry any of m_acceptTargetTags, all of m_requireTargetTags and none of m_rejectTargetTags.
const tagSpecClass = runtime.TagSpecClass

// a tag spec read as a value anywhere (runtime.BaseWorld.Native) names the same entities as one an array action adds.
func init() { runtime.TagSpecEntities = tagSpecEntities }

// tagSpecEntities are the entities a tag spec names; false when the world does not know its entities.
func tagSpecEntities(inst *runtime.Instance, spec data.Object) ([]uint32, bool) {
	dir, ok := runtime.DirectoryOf(inst.Comp.World)
	if !ok {
		return nil, false
	}
	any := expr.Tags(inst.EvaluateRef(spec[stuname.M_acceptTargetTags], nil))
	all := expr.Tags(inst.EvaluateRef(spec[stuname.M_requireTargetTags], nil))
	none := expr.Tags(inst.EvaluateRef(spec[stuname.M_rejectTargetTags], nil))
	if len(any) == 0 && len(all) == 0 {
		// no tag but a filter of flags: the bodies that carry one of m_acceptBitmask and pass the filter's other masks (all of
		// m_requiresBitmask, none of m_rejectBitmask: Control's mode lists each team's heroes so, 0xEC2 pos 270 and 271), after LeSqueed's
		// vm-casc-parser commit 3e2fe804. The filter's condition is tested on each body as on a tagged one (passing): Lockdown's
		// 0xF4A n457 keeps the winning team's bodies of the round's snapshot (GetTeam(param 8) == v7525 && ArrayContains(v7300, param 8)).
		if filter, isFilter := spec["m_filter"].(data.Object); isFilter {
			if mask := uint32(data.Int(filter[stuname.M_acceptBitmask])); mask != 0 {
				if flags, ok := inst.Comp.World.(runtime.FlagDirectory); ok {
					return expr.Entities(passing(inst, filter, entityArray(flags.WithFlags(mask)))), true
				}
				if flags, ok := runtime.FlagDirectoryOf(inst.Comp.World); ok {
					return expr.Entities(passing(inst, filter, entityArray(bodiesPassing(inst.Comp.World, inst.Comp.Entity, flags, filter, flags.WithFlags(mask))))), true
				}
			}
		}
	}
	found := TaggedBy(dir, TagFilter{Any: any, All: all, None: none})
	// the tag query 0xdb32e0 hands every tagged entity to the spec's m_filter (+0x28) as well (its test vt+0x150 at 0xdb35e7),
	// stock tag-spec value 0xcde880
	if filter, isFilter := spec["m_filter"].(data.Object); isFilter {
		return expr.Entities(passing(inst, filter, entityArray(found))), true
	}
	return found, true
}

func entityArray(entities []uint32) expr.Array {
	out := make(expr.Array, len(entities))
	for i, e := range entities {
		out[i] = expr.Entity{ID: e}
	}
	return out
}

// listValue is the value of an array action's m_value: a tag spec is the entities it names, anything else is read as a
// reference, so a variable that holds a list is the whole list. The client never reads m_value by value (slot 4, which gives a
// list's first element): ArrayRemove 0x1b6beb0 hands the config var itself (+0xA8) to 0x1b6ea20, and ArrayAdd's 0x1b6ba40
// does the same; both walk it with the iterator 0x1b7e940/0x1b7f680, whose step 0x1b7f8bd goes over every 32-byte entry of
// a list value. Read by value, the ball graph 0x1203's n171 (#1184 -= #1182) removed only #1182's first entity, so n172
// (#375 -= #1184) took still-tracked entities out of Targets #375 (gr2).
func listValue(inst *runtime.Instance, field any) (expr.Value, bool) {
	if o, ok := field.(data.Object); ok && data.Str(o["$"]) == tagSpecClass {
		entities, known := tagSpecEntities(inst, o)
		if !known {
			return nil, false
		}
		return entityArray(entities), true
	}
	return inst.EvaluateRef(field, nil), true
}

// current is the array in the variable an array action works on. A variable that holds no array is an empty one: the
// client's var lookup 0x1ba56c0 coerces the slot with 0xf672d0(slot, 0xc), which drops a value of another type (a scalar
// does not become a one-element list).
func current(inst *runtime.Instance, target expr.VarRef) expr.Array {
	if x, ok := inst.FindVar(target.Scope, target.ID, true).Value().(expr.Array); ok {
		return slices.Clone(x)
	}
	return expr.Array{}
}

// listIndex is an array action's m_index: -1 (none: append / match by value) when the field is absent or its evaluator
// leaves it unanswered (ArrayAdd 0x1b6b720 and ArrayRemove 0x1b6beb0 both default the index to -1).
func listIndex(inst *runtime.Instance, node *graph.Node) int {
	if node.Fields["m_index"] == nil {
		return -1
	}
	v := inst.EvalFieldOf(node.Class, node.Fields, "m_index", nil, false)
	if v == nil {
		return -1
	}
	return expr.Int(v)
}

// arrayClear is ArrayClear: m_out_Array becomes an empty array.
func arrayClear(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if target, ok := expr.Lvalue(node.Fields[stuname.M_out_Array]); ok {
		inst.Write(target, true, expr.Array{})
	}
	return noOp(inst, node, caller)
}

// arrayAdd is ArrayAdd: each element of m_value (a non-array is one element) goes into the array m_out_Array at m_index (then the
// next place), else at the end; with m_addOnlyIfUnique set an element that is there already is skipped.
func arrayAdd(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	target, ok := expr.Lvalue(node.Fields[stuname.M_out_Array])
	if !ok || node.Fields["m_value"] == nil { // 0x1b6b720: no m_value (+0xa8), nothing is added
		return noOp(inst, node, caller)
	}
	index := listIndex(inst, node)
	if index > scriptCountCap { // 0x1b95d00(inst, index): a count over 200 is reported and nothing is added
		return noOp(inst, node, caller)
	}
	if node.Fields["m_key"] != nil {
		// m_key (+0xa0) replaces the list add (0x1b6b7fb..0x1b6b96e): an unanswered key (0xf663a0 false) adds nothing; a set
		// key overwrites the value of the first entry with an equal key or adds {key, value} at the end (0x687a30), the value
		// being m_value's slot (vt+0x28) as one entry, Int 0 when unanswered (0xf672d0 tag 2). Index and m_addOnlyIfUnique are unused.
		key := inst.EvalFieldOf(node.Class, node.Fields, "m_key", nil, false)
		if !keySet(key) {
			return noOp(inst, node, caller)
		}
		entry := inst.EvaluateRef(node.Fields["m_value"], nil)
		if entry == nil {
			entry = int(0)
		}
		held := inst.FindVar(target.Scope, target.ID, true).Value()
		inst.Write(target, true, addEntries(held, expr.Map{Items: []expr.MapItem{{Key: key, Value: entry}}}, false, -1))
		return noOp(inst, node, caller)
	}
	value, known := listValue(inst, node.Fields["m_value"])
	if !known {
		inst.Comp.Warn().Once("arrayadd-tags", "ArrayAdd of a tag spec in a world that does not know its entities")
		return noOp(inst, node, caller)
	}
	array := current(inst, target)
	unique := expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_addOnlyIfUnique, nil, false))
	elements := expr.Array{value}
	if node.Class == addOneClass {
		// STUStatescriptActionArrayAddDeep overrides ArrayAdd's add (vt slot 15, called by 0x1b6b720 with value cfg, unique, list, insert, index):
		// its 0x1b6bcb0 reads the value into a temporary preset to Int 0 (0xf672d0 tag 2) and adds it as ONE entry, a list
		// value included; the base slot 15 0x1b6ba40 walks the value's entries.
		// The value is the slot itself (vt+0x28 returns a pointer), so a list variable stays whole.
		if o, isObj := node.Fields["m_value"].(data.Object); !isObj || data.Str(o["$"]) != tagSpecClass {
			value = inst.EvaluateRef(node.Fields["m_value"], nil)
		}
		if value == nil {
			value = int(0)
		}
		elements = expr.Array{value}
	} else if list, isList := value.(expr.Array); isList {
		elements = list
	} else if entries, isMap := value.(expr.Map); isMap {
		inst.Write(target, true, addEntries(inst.FindVar(target.Scope, target.ID, true).Value(), entries, unique, index))
		return noOp(inst, node, caller)
	}
	for _, element := range elements {
		if unique && slices.ContainsFunc(array, func(x expr.Value) bool { return expr.Equal(x, element) }) {
			continue
		}
		if index >= 0 && index < len(array) {
			array = slices.Insert(array, index, element)
			index++
		} else {
			array = append(array, element)
		}
	}
	inst.Write(target, true, array)
	return noOp(inst, node, caller)
}

// addEntries is ArrayAdd's base add (vt slot 15, 0x1b6ba40) of a keyed value: the client's container is one list of
// {key, value} entries, and the add walks the value's entries (0x1b7e940/0x1b7f680/0x1b7f700). An entry whose key is set
// (0xf663a0: the key's type is none of bool 1, int 2, float 3, array 12, map 13, null 0xff) overwrites the value of the
// first entry with a set, equal key (0x1b6bae5..0x1b6bb37, 0xf638c0 then 0xf638a0) and adds nothing; otherwise, unless
// m_addOnlyIfUnique finds an entry with an equal value (0x1b6bb3d..0x1b6bb73), the {key, value} goes in at the index (0x1b6e690,
// index+1) or at the end (0x1b6bb8f..0x1b6bbec). An Array the variable held becomes entries without keys.
func addEntries(held expr.Value, value expr.Map, unique bool, index int) expr.Map {
	var items []expr.MapItem
	switch x := held.(type) {
	case expr.Map:
		items = slices.Clone(x.Items)
	case expr.Array:
		for _, element := range x {
			items = append(items, expr.MapItem{Value: element})
		}
	}
	for _, entry := range value.Items {
		if keySet(entry.Key) {
			at := slices.IndexFunc(items, func(item expr.MapItem) bool { return keySet(item.Key) && expr.Equal(item.Key, entry.Key) })
			if at >= 0 {
				items[at].Value = entry.Value
				continue
			}
		}
		if unique && slices.ContainsFunc(items, func(item expr.MapItem) bool { return expr.Equal(item.Value, entry.Value) }) {
			continue
		}
		if index >= 0 && index < len(items) {
			items = slices.Insert(items, index, entry)
			index++
		} else {
			items = append(items, entry)
		}
	}
	return expr.Map{Items: items}
}

// keySet is 0xf663a0 on an entry's key (type bits 0x300e and 0xff answer false).
func keySet(key expr.Value) bool {
	switch key.(type) {
	case nil, bool, int, float64, expr.Array, expr.Map:
		return false
	}
	return true
}

// arrayRemove is ArrayRemove (client Execute 0x1b6beb0). Without m_index every entry that equals an element of m_value goes, a
// value that is no list being its own one element; with it the entry at that place goes. The client hands m_value to
// 0x1b6ea20, which walks it by the iterator (0x1b7e940, 0x1b7f680, 0x1b7f700) of ArrayAdd's InsertValues 0x1b6ba40, so a list
// that was added is taken out by removing the same list: the payload graph 0x1225 (pos 190 and 192) moves the
// doors of #2235 between its two route lists that way. An index of 0 or more removes that entry when it is in the array and
// nothing otherwise; only a negative index (or none) reaches m_value (CODE, 0x1B6BEB0: m_index +0x90, m_out_Array +0x98, m_key
// +0xA0, m_value +0xA8, after LeSqueed's vm-casc-parser commit 7683779d). m_key, which the client tests first (of the
// install's 61 ArrayRemove nodes only 0x1CA n218 sets it), replaces both: the client's container is one list of
// {key, value} entries (32 bytes, key +0, value +0x10; ArrayAdd's 0x1b6ba40 upserts by a set key), and 0x1b6bf38..0x1b6bfe3
// removes the first entry whose key equals the answered m_key (0xf638c0, then 0xd56020(list, index, 1)); an unanswered
// key (0xf663a0 false) changes nothing. Here a Map holds the keyed entries, and an Array's entries carry no key. With
// neither m_key nor m_value nor m_index nothing is written (0x1b6bf22).
func arrayRemove(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	target, ok := expr.Lvalue(node.Fields[stuname.M_out_Array])
	if !ok {
		return noOp(inst, node, caller)
	}
	if node.Fields["m_key"] != nil {
		key := inst.EvalFieldOf(node.Class, node.Fields, "m_key", nil, false)
		// the key is read into a temporary preset to Int 0 and tested with 0xf663a0 (0x1b6bf63): a bool, int, float, list or
		// map key is not a set key, so it removes nothing
		if m, isMap := inst.FindVar(target.Scope, target.ID, true).Value().(expr.Map); isMap && keySet(key) {
			if at := slices.IndexFunc(m.Items, func(item expr.MapItem) bool { return expr.Equal(item.Key, key) }); at >= 0 {
				inst.Write(target, true, expr.Map{Items: slices.Delete(slices.Clone(m.Items), at, at+1)})
			}
		}
		return noOp(inst, node, caller)
	}
	if node.Fields["m_value"] == nil && node.Fields["m_index"] == nil {
		return noOp(inst, node, caller)
	}
	array := current(inst, target)
	index := listIndex(inst, node)
	switch {
	case index >= 0:
		if index < len(array) {
			array = slices.Delete(array, index, index+1)
		}
	case node.Fields["m_value"] != nil:
		value, known := listValue(inst, node.Fields["m_value"])
		if !known {
			inst.Comp.Warn().Once("arrayremove/tags", "ArrayRemove of a tag spec in a world that does not know its entities: nothing is removed")
			return noOp(inst, node, caller)
		}
		elements := expr.Array{value}
		if list, isList := value.(expr.Array); isList {
			elements = list
		}
		array = slices.DeleteFunc(array, func(item expr.Value) bool {
			return slices.ContainsFunc(elements, func(element expr.Value) bool { return expr.Equal(item, element) })
		})
	}
	inst.Write(target, true, array)
	return noOp(inst, node, caller)
}

// filterEntities is STUStatescriptStateFilterArray (client vtable 0x27AF900, begin 0x1B97870, end 0x1B978A0): while it is on, the variable m_out_array holds the entities of its source
// (m_array: a tag spec, or a list of entities) that pass m_filter, and follows the source as entities gain and lose tags.
// m_filter (STUConfigVarFilter) keeps the entities that pass it (passing).
type filterEntities struct {
	runtime.Base
	last expr.Array
	set  bool
	// buf is refresh's list of the source, kept for the next: the variable is given a copy, so nobody else holds it
	buf expr.Array
}

func (f *filterEntities) OnBegin() {
	if !f.runs() {
		return
	}
	f.set = false
	f.Ticks()
	f.refresh()
}

func (f *filterEntities) Tick() {
	if f.runs() {
		f.refresh()
	}
}

// runs: the client's state (begin 0x1B97870) has no world test and most of the install's 120 run on both sides, in made entities
// and heroes too, not only the mode's: the Blizzard's 0x65E n17 keeps who is in the storm for ApplyAura n3. A source that is a list
// needs nothing of the world; a tag spec needs the match's directory (tagSpecEntities), which a body's world can reach.
func (f *filterEntities) runs() bool {
	if o, isSpec := f.Field(stuname.M_array).(data.Object); isSpec && data.Str(o["$"]) == tagSpecClass {
		_, ok := runtime.DirectoryOf(f.Inst.Comp.World)
		return ok
	}
	return true
}

// OnEnd empties the variable when m_clearArrayWhenStateEnds says so: the client's end (0x1B978A0) tests the byte at +0x110 and, when set,
// finds m_out_array (+0xF8) through 0x1BA56C0 and resets it to its type's default through 0x1BA5C40 (0x1BA6E40); unset, the
// variable keeps the last entities.
func (f *filterEntities) OnEnd(finished bool) {
	f.last, f.set = nil, false
	if !data.Truthy(f.Field(stuname.M_clearArrayWhenStateEnds)) {
		return
	}
	if target, ok := expr.Lvalue(f.Field(stuname.M_out_array)); ok {
		f.Inst.Write(target, true, expr.Array{})
	}
}

func (f *filterEntities) refresh() {
	target, ok := expr.Lvalue(f.Field(stuname.M_out_array))
	if !ok {
		return
	}
	source := f.Field(stuname.M_array)
	if f.buf == nil {
		f.buf = expr.Array{} // a list read is never nil, as entityArray's
	}
	var found expr.Array
	if o, isSpec := source.(data.Object); isSpec && data.Str(o["$"]) == tagSpecClass {
		entities, known := tagSpecEntities(f.Inst, o)
		if !known {
			return
		}
		found = entityArrayOver(f.buf, entities)
	} else {
		found = appendSourceItems(f.buf[:0], f.EvaluateRef(source, false))
	}
	f.buf = found
	if filter, isFilter := f.Field("m_filter").(data.Object); isFilter {
		found = passingItems(f.Inst, filter, found)
	}
	if f.set && expr.Equal(found, f.last) {
		return
	}
	found = slices.Clone(found) // the list may be buf's
	f.last, f.set = found, true
	f.Inst.Write(target, true, found)
}

// entityArrayOver is entityArray written over out, a list nobody else holds: an entry that holds its entity already keeps it,
// so a list that stays boxes no entity again.
func entityArrayOver(out expr.Array, entities []uint32) expr.Array {
	if out == nil || cap(out) < len(entities) {
		return entityArray(entities)
	}
	out = out[:len(entities)]
	for i, e := range entities {
		if out[i] != (expr.Entity{ID: e}) {
			out[i] = expr.Entity{ID: e}
		}
	}
	return out
}

// appendSourceItems appends to out the items of a list source of STUStatescriptStateFilterArray in order, of any type (a function, not a
// closure made for every list): the client's refresh 0x1B9E450 walks the
// source with the config-var iterator (0x1b7e940/0x1b7f680/0x1b7f700, every entry of a list value) and keeps every item, not
// only entities. An entity (value type 10) is kept when the filter passes it (the component's test, vt+336); any other value
// when the state has no filter, its filter no condition (+0x50), or the condition (0x90BFC0) holds with the item as the
// candidate (0xF638A0 pushes it at +0x4F8 of the context). So 0C90 n1073/n1082/n1099/n1107 copy the teammates' heroes
// (HeroBlacklist #8429 and the mode's #10474/#10475, hero assets) into #10476, the block list of the hero limit's "Filter
// categories" n179 (s86: read as entities they were dropped and #10476 stayed empty, so the hero limit never held). An entity
// whose id is invalid is left out, as before.
func appendSourceItems(out expr.Array, v expr.Value) expr.Array {
	switch x := v.(type) {
	case nil:
	case expr.Array:
		for _, item := range x {
			out = appendSourceItems(out, item)
		}
	case expr.Entity:
		switch {
		case x.ID == expr.InvalidEntity:
		case x.Eye:
			out = append(out, expr.Entity{ID: x.ID}) // the id, as the entity list it was before
		default:
			out = append(out, v) // already Entity{ID: x.ID}: not boxed again
		}
	default:
		out = append(out, x)
	}
	return out
}

// passingItems is passing for a list of any values (appendSourceItems): entities take the whole filter, other values its condition only.
// The entities go through passing as one list (its tag lists are evaluated once), and the list keeps the source's order.
func passingItems(inst *runtime.Instance, filter data.Object, items expr.Array) expr.Array {
	isOther := func(item expr.Value) bool { _, isEntity := item.(expr.Entity); return !isEntity }
	if !slices.ContainsFunc(items, isOther) {
		return passing(inst, filter, items)
	}
	entities := slices.DeleteFunc(slices.Clone(items), isOther)
	passed := map[expr.Entity]int{}
	for _, item := range passing(inst, filter, entities) {
		passed[item.(expr.Entity)]++
	}
	var kept expr.Array
	for _, item := range items {
		if e, isEntity := item.(expr.Entity); isEntity {
			if passed[e] > 0 {
				passed[e]--
				kept = append(kept, item)
			}
			continue
		}
		if data.Str(filter["$"]) == "STUConfigVarFilter" && filter["m_condition"] != nil &&
			!expr.Truthy(expr.Evaluate(filter["m_condition"], expr.CandidateContext(inst.Context(nil), item))) {
			continue
		}
		kept = append(kept, item)
	}
	return kept
}

// candidateVar is the parameter (and variable) number a filter's condition reads the entity under test from.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
const candidateVar = 142

// candidate is a context in which the filter's candidate entity is a variable.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
type candidate struct {
	expr.Context
	entity expr.Value
}

//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (c candidate) Var(scope, id int) expr.Value {
	if id == candidateVar {
		return c.entity
	}
	return c.Context.Var(scope, id)
}

// KnowsEntities: the filter runs where the world does.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (c candidate) KnowsEntities() bool { return true }

// RayDistance casts in the world the filter runs in.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (c candidate) RayDistance(from, to expr.Vec3, instigator uint32, filter data.Object) (float64, bool) {
	r, ok := c.Context.(expr.RayDistancer)
	if !ok {
		return 0, false
	}
	return r.RayDistance(from, to, instigator, filter)
}

// InstanceNumber is the number of the instance the filter runs in.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (c candidate) InstanceNumber() (int, bool) {
	n, ok := c.Context.(expr.InstanceNumbered)
	if !ok {
		return 0, false
	}
	return n.InstanceNumber()
}

// Param is the entity too: a filter's condition reads the entity under test as its parameter (the opcode that reads a parameter of
// the message being handled; the number it names, 142 or 8, is whatever the filter's author gave it).
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (c candidate) Param(id int) expr.Value { return c.entity }

// passingMasks is the entities that pass the filter's six masks for the graph's entity: the world's own mask test where it is a
// runtime.MaskTester (the client's test 0xd0da20 is the component's, so the instance's entity asks: its words, the relation
// Entity_IsHostile gives and the filter gate, p110_word3), else runtime.PassesMasks of the flags the world knows, whose relations
// need an asking entity and so leave the entity in. A world that knows neither keeps every entity. After LeSqueed's
// vm-casc-parser commit 3e2fe804 (nodes/entity_lists.go): Elimination's two lists of living bodies (0xD0B n57 and n58, a
// TrackTargets each) keep a team's by the team flag in the second mask, where only the first mask was tested and both held
// everyone, so its round could not end by the kills. The answer is in the room of entities, a list of the caller's own.
func passingMasks(world runtime.World, asker uint32, filter data.Object, entities expr.Array) expr.Array {
	masks, read := runtime.FilterMasks(filter)
	flags, known := world.(runtime.FlagDirectory)
	_, tester := world.(runtime.MaskTester)
	if !read || (!known && !tester) {
		return entities
	}
	kept := entities[:0]
	for _, item := range entities {
		entity := expr.ToEntity(item)
		pass, settled := runtime.MasksOf(world, filter, masks, asker, entity, func() (uint64, bool) {
			if !known {
				return 0, false
			}
			return uint64(flags.FlagsOf(entity)), true
		})
		if pass || !settled {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		return nil // as a list never added to
	}
	return kept
}

// bodiesPassing are the bodies of a list that pass the filter's masks (passingMasks: the world's own test, else the flags of the
// world's index).
func bodiesPassing(world runtime.World, asker uint32, flags runtime.FlagDirectory, filter data.Object, entities []uint32) []uint32 {
	masks, read := runtime.FilterMasks(filter)
	if !read {
		return entities
	}
	var kept []uint32
	for _, entity := range entities {
		pass, settled := runtime.MasksOf(world, filter, masks, asker, entity, func() (uint64, bool) { return uint64(flags.FlagsOf(entity)), true })
		if pass || !settled {
			kept = append(kept, entity)
		}
	}
	return kept
}

// tagReader is a directory that reads an entity's tags out as a list with no map made (modescript.World.TagsRead).
type tagReader interface {
	TagsRead(entity uint32) ([]uint64, bool)
}

// tagScratchReader is a tagReader that builds a list it has to make in a scratch the caller keeps (modescript.World.TagsReadInto).
type tagScratchReader interface {
	TagsReadInto(entity uint32, scratch *[]uint64) ([]uint64, bool)
}

// passing is the entities that pass a filter (STUConfigVarFilter): they pass its masks (passingMasks), carry any of the tags of
// m_acceptTargetTags (when it names some), all of m_requireTargetTags and none of m_rejectTargetTags, and make m_condition true when it is tested with the
// entity as variable 142. The filter's other fields are not read. The answer is in the room of entities, a list of the caller's own:
// a list made for each filter of each tick was 14 KB a tick of a fight, and a context for each entity another 6 (MEASURED 2026-12-28).
func passing(inst *runtime.Instance, filter data.Object, entities expr.Array) expr.Array {
	if data.Str(filter["$"]) != "STUConfigVarFilter" {
		return entities
	}
	dir, hasDirectory := runtime.DirectoryOf(inst.Comp.World)
	entities = passingMasks(inst.Comp.World, inst.Comp.Entity, filter, entities)
	any := expr.Tags(inst.Evaluate(filter[stuname.M_acceptTargetTags], nil))
	all := expr.Tags(inst.Evaluate(filter[stuname.M_requireTargetTags], nil))
	none := expr.Tags(inst.Evaluate(filter[stuname.M_rejectTargetTags], nil))
	tagged := len(any) > 0 || len(all) > 0 || len(none) > 0
	reader, reads := dir.(tagReader)
	scratchReader, scratches := dir.(tagScratchReader)
	var scratch *[]uint64 // read within one candidate's test only; made only when tags are read (it escapes through the call)
	if tagged && scratches {
		scratch = new([]uint64)
	}
	var candidates *expr.Candidates
	if filter["m_condition"] != nil && len(entities) > 0 {
		candidates = expr.NewCandidates(inst.Context(nil))
	}
	kept := entities[:0]
	for _, item := range entities {
		var tags map[uint64]bool
		var list []uint64
		known := false
		switch {
		case !hasDirectory || !tagged: // with no tag list the answer goes unread, and a directory makes a map for it
		case scratches:
			list, known = scratchReader.TagsReadInto(expr.ToEntity(item), scratch)
		case reads:
			list, known = reader.TagsRead(expr.ToEntity(item))
		default:
			tags, known = dir.TagsOf(expr.ToEntity(item))
		}
		if !known && tagged {
			continue
		}
		carries := func(tag uint64) bool { return tags[tag] || slices.Contains(list, tag) }
		keep := len(any) == 0
		for _, tag := range any {
			keep = keep || carries(tag)
		}
		for _, tag := range all {
			keep = keep && carries(tag)
		}
		for _, tag := range none {
			keep = keep && !carries(tag)
		}
		if keep && candidates != nil {
			keep = expr.Truthy(expr.Evaluate(filter["m_condition"], candidates.Of(item)))
		}
		if keep {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		return nil // as a list never added to
	}
	return kept
}

// collectClass is STUStatescriptActionFindEntities: an action that looks entities up and writes the list of them to a variable.
const collectClass = stuname.STUStatescriptActionFindEntities

// collectEntities is STUStatescriptActionFindEntities, in a world that knows its entities: the variable m_out_Entities gets the list of the entities that
// carry any of the tags m_acceptTargetTags, all of m_requireTargetTags and none of m_rejectTargetTags, the members a tag spec has (STUConfigVarFindEntities), and that
// pass m_filter; with no tag, the bodies of the kinds the filter's masks name. Then m_outPlug. An empty list is written as one, so
// that the graph's counts of it read 0.
//
// The reading is the graphs' own use of the list: Control's mode keeps the objects of the round's part of the map in it (0xEC2 pos
// 255: the tag is the round's, one of three in the list its entry pos 253 makes) and holds the doors' order 0x702 and the spawn
// rooms' 0x724 up for exactly that list (pos 9, 20, 24, 30, 156, 157 and pos 254: a target set STUStatescriptGameMessageTargetSpecific of the variable); the
// payload adds what it finds by a route waypoint's tag to the lists of doors to open and to shut that it hands the mode (0x1225 pos
// 189 and 191), and a point does the same with its own two tags (0xE8E pos 144 and 146, ArrayAdd and ArrayRemove of the
// variable); the mode lists each team's heroes with it by the team's filter flag (0xEC2 pos 270 and 271). HYPOTHESIS for the
// order of the list (entity order, as a tag spec's): those graphs use a list whole or go through it element by element (0xEC2 pos
// 277 and 282), and none reads an element at a place of its own.
//
// An EntityLister (find_once.go) is asked before all this, and its list is the answer: the reading above is for a world that
// knows no more of its entities than their tags and flags.
func collectEntities(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	target, ok := expr.Lvalue(node.Fields[stuname.M_out_Entities])
	if !ok {
		return noOp(inst, node, caller)
	}
	if lister, ok := inst.Comp.World.(EntityLister); ok {
		if found, listed := listedEntities(lister, inst, node); listed {
			inst.Write(target, true, found)
			return noOp(inst, node, caller)
		}
	}
	filter, filtered := node.Fields["m_filter"].(data.Object)
	var entities []uint32
	if tagged := node.Fields[stuname.M_acceptTargetTags] != nil || node.Fields[stuname.M_requireTargetTags] != nil; tagged || !filtered {
		entities, _ = tagSpecEntities(inst, data.Object{
			stuname.M_acceptTargetTags: node.Fields[stuname.M_acceptTargetTags], stuname.M_requireTargetTags: node.Fields[stuname.M_requireTargetTags], stuname.M_rejectTargetTags: node.Fields[stuname.M_rejectTargetTags],
		})
	} else {
		entities = bodiesOfKinds(inst.Comp.World, filter)
	}
	found := entityArray(entities)
	if filtered {
		found = passing(inst, filter, found)
	}
	if found == nil {
		found = expr.Array{}
	}
	inst.Write(target, true, found)
	return noOp(inst, node, caller)
}

// anyKind is the value of a filter's m_acceptBitmask that takes an entity of any kind.
const anyKind = 0x3FFFFFFF

// bodiesOfKinds are the bodies whose filter flags pass a filter's three masks of kinds, in entity order: one of m_acceptBitmask (or any
// kind), all of m_requiresBitmask and none of m_rejectBitmask, the client's own test of a filter word against them (package driver's filter.go
// has the read). A hero's body carries the player flag and its team's (runtime.FlagDirectory), so "kind 1, all of 0x800000" is the
// heroes of team 0. The three masks of relations a filter may have besides need a body that asks; a list a mode keeps has none,
// and they are not tested. A filter with no mask of kinds names no body.
func bodiesOfKinds(world runtime.World, filter data.Object) []uint32 {
	flags, ok := runtime.FlagDirectoryOf(world)
	if !ok {
		return nil
	}
	one, all, none := uint32(data.Int(filter[stuname.M_acceptBitmask])), uint32(data.Int(filter[stuname.M_requiresBitmask])), uint32(data.Int(filter[stuname.M_rejectBitmask]))
	if one == 0 {
		return nil
	}
	if one == anyKind {
		one = ^uint32(0)
	}
	var out []uint32
	for _, entity := range flags.WithFlags(one) {
		if word := flags.FlagsOf(entity); word&all == all && word&none == 0 {
			out = append(out, entity)
		}
	}
	return out
}

// applyTags is ApplyTargetTags (STUStatescriptStateApplyTargetTags): while it is on, the entity m_entities has the tags m_targetTags.
type applyTags struct {
	runtime.Base
	entity uint32
	tags   []uint64
}

func (a *applyTags) OnBegin() {
	tagger, ok := a.Inst.Comp.World.(runtime.Tagger)
	if !ok {
		return
	}
	a.entity = expr.ToEntity(a.EvalField(stuname.M_entities, false))
	a.tags = expr.Tags(a.EvalField("m_targetTags", false))
	if a.entity != 0 && len(a.tags) > 0 {
		tagger.AddTags(a.entity, a.tags)
	}
}

func (a *applyTags) OnEnd(finished bool) {
	if tagger, ok := a.Inst.Comp.World.(runtime.Tagger); ok && a.entity != 0 && len(a.tags) > 0 {
		tagger.RemoveTags(a.entity, a.tags)
	}
	a.tags = nil
}

// targetTagsOf are the entity (m_entities) and the tags (m_targetTags) an add-or-remove action names: MEASURED, the two
// fields of all 17 add and 7 remove actions of the data.
func targetTagsOf(inst *runtime.Instance, node *graph.Node) (uint32, []uint64) {
	return expr.ToEntity(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_entities, nil, false)), expr.Tags(inst.EvalFieldOf(node.Class, node.Fields, "m_targetTags", nil, false))
}

// addTargetTags is STUStatescriptActionAddTargetTags: the entity gets the tags for good (its twin 85438EDF takes them away; graph 0xEC's wall: the
// message that raises the wall's variable adds, the one that lowers it removes).
func addTargetTags(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if tagger, ok := inst.Comp.World.(runtime.Tagger); ok {
		if entity, tags := targetTagsOf(inst, node); entity != 0 && len(tags) > 0 {
			tagger.AddTags(entity, tags)
		}
	}
	return noOp(inst, node, caller)
}

// removeTargetTags is STUStatescriptActionRemoveTargetTags: the entity loses the tags.
func removeTargetTags(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if tagger, ok := inst.Comp.World.(runtime.Tagger); ok {
		if entity, tags := targetTagsOf(inst, node); entity != 0 && len(tags) > 0 {
			tagger.RemoveTags(entity, tags)
		}
	}
	return noOp(inst, node, caller)
}
