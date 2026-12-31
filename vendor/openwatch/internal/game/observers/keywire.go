// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"encoding/binary"
	"math"
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/statescript"
)

// How a reel key node's tables stand in its block's data: numbers as varints, texts as their places in the block's names, each value behind
// a byte that says its kind. Only this process reads it.

// The kinds of a value.
const (
	keyNil = iota
	keyFalse
	keyTrue
	keyInt
	keyFloat
	keyText
	keyAsset
	keyEntity
	keyEye // an entity's
	keyVec3
	keyHandle
	keyColor
	keyRef // any other: its place in the block's refs
)

// keyWrite writes t at the end of the head's block, and lets go of what t holds.
func keyWrite[K ~[2]int, V any](h *keyHead, t *keyTable[K, V], put func(*V)) {
	h.putBool(t.whole)
	h.putInt(len(t.gone))
	for _, k := range t.gone {
		h.putInt(k[0])
		h.putInt(k[1])
	}
	h.putInt(len(t.edits))
	for i := range t.edits {
		e := &t.edits[i]
		h.putInt(e.Key[0])
		h.putInt(e.Key[1])
		put(&e.Value)
	}
	clear(t.edits)
}

func (h *keyHead) putInt(v int) { h.block.data = binary.AppendVarint(h.block.data, int64(v)) }

func (h *keyHead) putBool(v bool) {
	b := byte(0)
	if v {
		b = 1
	}
	h.block.data = append(h.block.data, b)
}

func (h *keyHead) putFloat(v float64) {
	h.block.data = binary.LittleEndian.AppendUint64(h.block.data, math.Float64bits(v))
}

func (h *keyHead) putText(s string) {
	at, ok := h.names[s]
	if !ok {
		at = int32(len(h.block.names))
		h.names[s] = at
		h.block.names = append(h.block.names, s)
	}
	h.putInt(int(at))
}

// putLen writes a list's length, nil told from empty.
func (h *keyHead) putLen(n int, none bool) {
	if none {
		n = -1
	}
	h.putInt(n)
}

func (h *keyHead) putVar(v *driver.SnapVar) {
	h.putValue(v.Value)
	h.putLen(len(v.Bindings), v.Bindings == nil)
	for _, b := range v.Bindings {
		h.putInt(b.Instance)
		h.putInt(b.State)
		h.putInt(b.Slot)
		h.putFloat(b.Priority)
		h.putBool(b.Above)
		h.putBool(b.Dynamic)
		h.putBool(b.Framed)
	}
}

func (h *keyHead) putState(v *driver.StateInfo) {
	h.putText(v.Class)
	h.putBool(v.Active)
	h.putItems(v.Payload)
	h.putItems(v.Join)
}

func (h *keyHead) putItems(items []driver.PayloadItem) {
	h.putLen(len(items), items == nil)
	for i := range items {
		h.putText(items[i].Name)
		h.putValue(items[i].Value)
	}
}

func (h *keyHead) putValue(v any) {
	kind := func(k byte) { h.block.data = append(h.block.data, k) }
	switch x := v.(type) {
	case nil:
		kind(keyNil)
	case bool:
		if x {
			kind(keyTrue)
		} else {
			kind(keyFalse)
		}
	case int:
		kind(keyInt)
		h.putInt(x)
	case float64:
		kind(keyFloat)
		h.putFloat(x)
	case string:
		kind(keyText)
		h.putText(x)
	case expr.Asset:
		kind(keyAsset)
		h.block.data = binary.LittleEndian.AppendUint64(h.block.data, x.GUID)
	case expr.Entity:
		if x.Eye {
			kind(keyEye)
		} else {
			kind(keyEntity)
		}
		h.putInt(int(x.ID))
	case expr.Vec3:
		kind(keyVec3)
		h.putFloat(x.X)
		h.putFloat(x.Y)
		h.putFloat(x.Z)
	case expr.Handle:
		kind(keyHandle)
		h.putInt(x.Kind)
		h.putInt(x.Instance)
		h.putInt(x.State)
		h.putInt(x.Extra)
	case expr.Color:
		kind(keyColor)
		h.putInt(int(x))
	default:
		kind(keyRef)
		h.putInt(len(h.block.refs))
		h.block.refs = append(h.block.refs, v)
	}
}

// keyReader reads what a head wrote, from at on. The lists of what it reads are in room.
type keyReader struct {
	block *keyBlock
	at    int
	room  *keyRoom
}

func (n *keyNode) varTable() (t keyTable[driver.VarKey, driver.SnapVar]) {
	keyRead(&keyReader{n.block, int(n.vars), &keyRoom{}}, &t, (*keyReader).variable)
	return t
}

func (n *keyNode) stateTable() (t keyTable[driver.StateKey, driver.StateInfo]) {
	keyRead(&keyReader{n.block, int(n.states), &keyRoom{}}, &t, (*keyReader).state)
	return t
}

// whole reports whether the table r stands before is whole, and leaves r there.
func (r *keyReader) whole() bool { return r.block.data[r.at] != 0 }

// keyRead reads a table into t, over what t has room for.
func keyRead[K ~[2]int, V any](r *keyReader, t *keyTable[K, V], value func(*keyReader) V) {
	t.whole, t.gone, t.edits = r.bool(), t.gone[:0], t.edits[:0]
	for range r.int() {
		t.gone = append(t.gone, K{r.int(), r.int()})
	}
	n := r.int()
	t.edits = slices.Grow(t.edits, n)
	for range n {
		t.edits = append(t.edits, driver.Entry[K, V]{Key: K{r.int(), r.int()}, Value: value(r)})
	}
}

func (r *keyReader) int() int {
	v, n := binary.Varint(r.block.data[r.at:])
	r.at += n
	return int(v)
}

func (r *keyReader) byte() byte {
	r.at++
	return r.block.data[r.at-1]
}

func (r *keyReader) bool() bool { return r.byte() != 0 }

func (r *keyReader) word() uint64 {
	r.at += 8
	return binary.LittleEndian.Uint64(r.block.data[r.at-8:])
}

func (r *keyReader) float() float64 { return math.Float64frombits(r.word()) }

func (r *keyReader) text() string { return r.block.names[r.int()] }

func (r *keyReader) variable() driver.SnapVar {
	v := driver.SnapVar{Value: r.value()}
	if n := r.int(); n == 0 {
		v.Bindings = []statescript.Binding{} // not nil, which is another value
	} else if n > 0 {
		from := len(r.room.bindings)
		r.room.bindings = slices.Grow(r.room.bindings, n)[:from+n]
		v.Bindings = r.room.bindings[from : from+n : from+n]
		for i := range v.Bindings {
			v.Bindings[i] = statescript.Binding{Instance: r.int(), State: r.int(), Slot: r.int(), Priority: r.float(), Above: r.bool(), Dynamic: r.bool(), Framed: r.bool()}
		}
	}
	return v
}

func (r *keyReader) state() driver.StateInfo {
	return driver.StateInfo{Class: r.text(), Active: r.bool(), Payload: r.items(), Join: r.items()}
}

func (r *keyReader) items() []driver.PayloadItem {
	n := r.int()
	if n < 0 {
		return nil
	}
	if n == 0 {
		return []driver.PayloadItem{} // not nil, which is another value
	}
	from := len(r.room.items)
	r.room.items = slices.Grow(r.room.items, n)[:from+n]
	items := r.room.items[from : from+n : from+n]
	for i := range items {
		items[i] = driver.PayloadItem{Name: r.text(), Value: r.value()}
	}
	return items
}

func (r *keyReader) value() any {
	switch r.byte() {
	case keyFalse:
		return false
	case keyTrue:
		return true
	case keyInt:
		return r.int()
	case keyFloat:
		return r.float()
	case keyText:
		return r.text()
	case keyAsset:
		return expr.Asset{GUID: r.word()}
	case keyEntity:
		return expr.Entity{ID: uint32(r.int())}
	case keyEye:
		return expr.Entity{ID: uint32(r.int()), Eye: true}
	case keyVec3:
		return expr.Vec3{X: r.float(), Y: r.float(), Z: r.float()}
	case keyHandle:
		return expr.Handle{Kind: r.int(), Instance: r.int(), State: r.int(), Extra: r.int()}
	case keyColor:
		return expr.Color(r.int())
	case keyRef:
		return r.block.refs[r.int()]
	}
	return nil
}
