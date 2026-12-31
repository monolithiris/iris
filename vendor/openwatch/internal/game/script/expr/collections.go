// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"slices"
)

func index(obj, idx Value) Value {
	switch idx.(type) {
	case nil, bool, int, float64:
		number := Int(idx)
		if arr, ok := obj.(Array); ok {
			if number >= 0 && number < len(arr) {
				return arr[number]
			}
			return nil
		}
		if number == 0 {
			return obj
		}
		return nil
	}
	if arr, ok := obj.(Array); ok {
		for _, item := range arr {
			if Equal(item, idx) {
				return item
			}
		}
	}
	if m, ok := obj.(Map); ok { // a map by any other key: its value (0x5AD n165 takes a message by the option)
		return m.Get(idx)
	}
	return nil
}

func member(obj Value, key int, ctx Context) Value {
	isEntity := false
	if _, ok := obj.(Entity); ok {
		isEntity = true
	} else if arr, ok := obj.(Array); ok && len(arr) > 0 {
		_, isEntity = arr[0].(Entity)
	}
	if isEntity {
		entity := ToEntity(obj)
		if ValidEntity(entity) {
			return ctx.Member(entity, key)
		}
		return nil
	}
	if a, ok := obj.(Asset); ok && a.GUID>>48 == targetTagType {
		// a target tag stands for the entity that carries it (FindEntityByTags, the tag index's first, as entityOfTag asks
		// it): the tutorial's 0xB59 keeps its point as the tag 0x2A1 and reads its captured flag, "ControlPoint's 0x2694"
		// (n622, n635; main's collections.go). A world that does not know its entities, or no entity, gives nothing.
		finder, ok := ctx.(interface {
			FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool)
		})
		if !ok || !(knowsEntities(ctx) || looksUpTags(ctx)) {
			return nil
		}
		if entity, known := finder.FirstTagged([]uint64{a.GUID}, nil, nil); known && ValidEntity(entity) {
			return ctx.Member(entity, key)
		}
		return nil
	}
	if m, ok := obj.(Map); ok {
		if v := m.Get(key); v != nil {
			return v
		}
		return m.identifier(key)
	}
	return nil
}

// identifier is the entry of a map by identifier (STUConfigVarObject) that a member names: the map keys its entries by the
// identifier's GUID (0x0D8...), the member by the identifier's number (OpIdentifier, or an asset's low word as member takes
// it). MEASURED: the closing sequence 0x180A waits for the member 0xD7 (n44) and tests the member 0xA13 (n45) of its phase,
// an entry its phases' maps (n55..n62) key 0x0D800000000000D7 and 0x0D80000000000A13.
func (m Map) identifier(key int) Value {
	for _, item := range m.Items {
		if a, ok := item.Key.(Asset); ok && a.GUID>>52 == 0x0D8 && int(a.GUID&0xFFFF) == key {
			return item.Value
		}
	}
	return nil
}

// Put is a copy of obj with the place the steps name set to value: an array grown with nulls to an index past its end
// (a single value taken as element 0, as index reads it and SetVar's index writes it), a structure (a map by member key,
// as member reads it) made where there is none, the rest of obj kept. false where a member step meets another kind of
// value (an entity's members are its variables, which are not written this way).
func Put(obj Value, steps []Step, value Value) (Value, bool) {
	if len(steps) == 0 {
		return value, true
	}
	s := steps[0]
	if s.Member {
		var items []MapItem
		switch m := obj.(type) {
		case nil:
		case Map:
			items = slices.Clone(m.Items)
		default:
			return nil, false
		}
		at := slices.IndexFunc(items, func(item MapItem) bool { return Equal(item.Key, s.Key) })
		var inner Value
		if at >= 0 {
			inner = items[at].Value
		}
		put, ok := Put(inner, steps[1:], value)
		if !ok {
			return nil, false
		}
		if at >= 0 {
			items[at].Value = put
		} else {
			items = append(items, MapItem{Key: s.Key, Value: put})
		}
		return Map{Items: items}, true
	}
	if s.Index < 0 {
		return nil, false
	}
	var items []Value
	switch a := obj.(type) {
	case nil:
	case Array:
		items = slices.Clone(a)
	default:
		items = []Value{obj}
	}
	for len(items) <= s.Index {
		items = append(items, nil)
	}
	put, ok := Put(items[s.Index], steps[1:], value)
	if !ok {
		return nil, false
	}
	items[s.Index] = put
	return Array(items), true
}

// concat is opcode 22: the client's makes the left value a list (a value that is not one, null included, its one
// element), then appends the right one: a list item by item, any other value, null included, as one element while the
// list holds fewer than 1000.
func concat(a, b Value) Value {
	out := []Value{a}
	if list, ok := a.(Array); ok {
		out = slices.Clone(list)
	}
	switch x := b.(type) {
	case Array:
		out = append(out, x...)
	default:
		if len(out) < maxConcatItems {
			out = append(out, b)
		}
	}
	if out == nil {
		out = []Value{}
	}
	return Array(out)
}

// maxConcatItems is the count below which concat appends a value that is not a list (: `*(a1 + 8) < 1000`).
const maxConcatItems = 1000

// CollectionItems is what the client's collection walk visits of v: a list's items, a value
// that is not a list as the one item, nothing for none.
func CollectionItems(v Value) []Value {
	switch x := v.(type) {
	case nil:
		return nil
	case Array:
		return x
	}
	return []Value{v}
}

// listOrZero is m_array as the list classes' slot 5 read it: the value starts as
// the int 0 when the field is absent or gives nothing, and a value that is not a list becomes its one
// element.
func listOrZero(v Value) []Value {
	if v == nil {
		v = I32(0)
	}
	return CollectionItems(v)
}

// targetTagType is the type bits of an 06C target tag GUID (main's collections.go).
const targetTagType = 0x0D60
