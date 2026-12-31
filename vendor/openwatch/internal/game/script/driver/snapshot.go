// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"fmt"
	"math"
	"reflect"
	"slices"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// InstanceInfo is an instance as the client has it: its graph, its parent and its owner (WireOwner).
type InstanceInfo struct {
	Graph      int
	Parent     *[2]int
	Owner      uint32
	IndexProxy *codecs.IndexProxy
}

// IndexProxyOf gives the child's section and maker reference (none for an Unheld child).
func IndexProxyOf(inst *runtime.Instance) *codecs.IndexProxy {
	source := inst.IndexProxy
	switch {
	case source == nil:
		return nil
	case inst.Unheld:
		return &codecs.IndexProxy{Section: inst.Section}
	}
	return &codecs.IndexProxy{Section: inst.Section, Entity: source.Inst.Comp.Entity, Instance: source.Inst.ID, State: source.Node.State}
}

// WireOwner is the owner an instance's header names: its owner when that is another entity, 0 for its own entity's
// (which the client takes when the header names none, SsRepl_ReadInstanceHeader).
func WireOwner(inst *runtime.Instance) uint32 {
	if inst.Owner == inst.Comp.Entity || !expr.ValidEntity(inst.Owner) {
		return 0
	}
	return inst.Owner
}

// OwnerBound reports whether a variable is the instance's owner variable as it was bound, which the client binds itself
// (StatescriptInstance_BindOwnerEntity, from the instance's header; for an initial graph it builds itself, its own
// entity is a reading) and is not sent. Once a graph wrote it, it is sent like any variable.
func OwnerBound(inst *runtime.Instance, v *runtime.Var) bool {
	return v.Instance != 0 && v.ID == runtime.OwnerVar && !inst.OwnerWritten() && len(v.Links) == 0 &&
		expr.Same(v.Value(), expr.Entity{ID: inst.Owner})
}

// VarKey names a variable: its instance (0: the entity) and id.
type VarKey [2]int

// StateKey names a state: its instance and m_states index.
type StateKey [2]int

// StateInfo is a state as the client should have it.
type StateInfo struct {
	Class   string
	Active  bool
	Payload []PayloadItem // sorted by name
	Join    []PayloadItem // what a full frame tells instead, when the client runs the state itself (RemotePayloader)
}

// PayloadItem is a payload field.
type PayloadItem = runtime.PayloadItem

// SnapVar is a variable as the client should have it.
type SnapVar struct {
	Value    expr.Value
	Bindings []statescript.Binding
}

// Entry is a Table's key and value.
type Entry[K ~[2]int, V any] struct {
	Key   K
	Value V
}

// Table is a Snapshot's variables or states, sorted by key. A body's snapshot is captured and compared with others several times per
// command, and few of its keys differ: two sorted lists are walked side by side, with none of the hashing, growing and sorting of the
// maps this took before.
type Table[K ~[2]int, V any] []Entry[K, V]

// find is where the key is, or where it goes.
func (t Table[K, V]) find(k K) (int, bool) {
	lo, hi := 0, len(t)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		switch c := comparePair([2]int(t[mid].Key), [2]int(k)); {
		case c == 0:
			return mid, true
		case c < 0:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return lo, false
}

// Get is the key's value, and whether the table has it.
func (t Table[K, V]) Get(k K) (V, bool) {
	if i, ok := t.find(k); ok {
		return t[i].Value, true
	}
	var zero V
	return zero, false
}

// Set gives the key the value. Keys that come in order cost one append each.
func (t *Table[K, V]) Set(k K, v V) {
	if n := len(*t); n == 0 || comparePair([2]int((*t)[n-1].Key), [2]int(k)) < 0 {
		*t = append(*t, Entry[K, V]{k, v})
		return
	}
	i, ok := t.find(k)
	if ok {
		(*t)[i].Value = v
		return
	}
	*t = slices.Insert(*t, i, Entry[K, V]{k, v})
}

// Put adds a key the table does not have, in any order; Sort must follow before the table is read.
func (t *Table[K, V]) Put(k K, v V) { *t = append(*t, Entry[K, V]{k, v}) }

// Sort puts the table in the order of its keys once it was filled with Put.
func (t Table[K, V]) Sort() {
	order := func(a, b Entry[K, V]) int { return comparePair([2]int(a.Key), [2]int(b.Key)) }
	if !slices.IsSortedFunc(t, order) {
		slices.SortFunc(t, order)
	}
}

// SortRuns is Sort for a table filled in runs each in order whose keys do not overlap (an owner's), which is every snapshot: the runs change
// places whole, by way of scratch, which is the caller's to keep. Anything else takes Sort.
func (t Table[K, V]) SortRuns(scratch *Table[K, V]) {
	var runs [96]int32
	count := 0
	for i := 1; i < len(t); i++ {
		if comparePair([2]int(t[i-1].Key), [2]int(t[i].Key)) >= 0 {
			if count == len(runs) {
				t.Sort()
				return
			}
			runs[count] = int32(i)
			count++
		}
	}
	if count == 0 {
		return
	}
	// each run as its start and its end, in the order of their first keys
	var order [97][2]int32
	from := int32(0)
	for i := 0; i <= count; i++ {
		end := int32(len(t))
		if i < count {
			end = runs[i]
		}
		j := i
		for ; j > 0 && comparePair([2]int(t[order[j-1][0]].Key), [2]int(t[from].Key)) > 0; j-- {
			order[j] = order[j-1]
		}
		order[j] = [2]int32{from, end}
		from = end
	}
	for i := 0; i < count; i++ {
		if comparePair([2]int(t[order[i][1]-1].Key), [2]int(t[order[i+1][0]].Key)) >= 0 {
			t.Sort()
			return
		}
	}
	out := (*scratch)[:0]
	for _, run := range order[:count+1] {
		out = append(out, t[run[0]:run[1]]...)
	}
	copy(t, out)
	*scratch = out
}

// SortRun sorts one run of a table being filled.
func (t Table[K, V]) SortRun() { t.sortRun() }

// sortRun sorts a run of a table, in which the keys are mostly in order (a kept segment with a few read again): each key out of
// place moves to where it belongs. A long run with many out of place goes to Sort.
func (t Table[K, V]) sortRun() {
	if len(t) > 48 {
		out := 0
		for i := 1; i < len(t); i++ {
			if comparePair([2]int(t[i-1].Key), [2]int(t[i].Key)) > 0 {
				out++
			}
		}
		if out == 0 {
			return
		}
		if out > 8 {
			t.Sort()
			return
		}
		for i := 1; i < len(t); i++ {
			if comparePair([2]int(t[i-1].Key), [2]int(t[i].Key)) <= 0 {
				continue
			}
			e := t[i]
			lo, hi := 0, i-1 // the first of t[:i] after e
			for lo < hi {
				m := int(uint(lo+hi) >> 1)
				if comparePair([2]int(t[m].Key), [2]int(e.Key)) > 0 {
					hi = m
				} else {
					lo = m + 1
				}
			}
			copy(t[lo+1:i+1], t[lo:i])
			t[lo] = e
		}
		return
	}
	for i := 1; i < len(t); i++ {
		if comparePair([2]int(t[i-1].Key), [2]int(t[i].Key)) <= 0 {
			continue
		}
		e := t[i]
		j := i - 1
		for j > 0 && comparePair([2]int(t[j-1].Key), [2]int(e.Key)) > 0 {
			j--
		}
		copy(t[j+1:i+1], t[j:i])
		t[j] = e
	}
}

// Delete takes the key out.
func (t *Table[K, V]) Delete(k K) {
	if i, ok := t.find(k); ok {
		*t = slices.Delete(*t, i, i+1)
	}
}

// Walk calls f with each key of the two tables in order, and its value in each: nil where the table has none. The values are
// the tables' own, which f does not write (passed by pointer: a state's is several words, copied twice per key it was a fifth
// of the diffs).
func Walk[K ~[2]int, V any](a, b Table[K, V], f func(k K, av, bv *V)) {
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case j == len(b):
			f(a[i].Key, &a[i].Value, nil)
			i++
		case i == len(a):
			f(b[j].Key, nil, &b[j].Value)
			j++
		case a[i].Key == b[j].Key: // nearly every key
			f(a[i].Key, &a[i].Value, &b[j].Value)
			i, j = i+1, j+1
		default:
			switch c := comparePair([2]int(a[i].Key), [2]int(b[j].Key)); {
			case c < 0:
				f(a[i].Key, &a[i].Value, nil)
				i++
			default:
				f(b[j].Key, nil, &b[j].Value)
				j++
			}
		}
	}
}

// Snapshot is the body as the client has it (or will, after a chunk): instances, variables, states, timers.
type Snapshot struct {
	K         int
	Instances map[int]InstanceInfo
	Vars      SnapTable[VarKey, SnapVar]
	States    SnapTable[StateKey, StateInfo]
	Events    map[int][]statescript.EventWire
	// VarRuns are the owners whose run of Vars is a kept segment's entries and nothing else, by owner: two snapshots with the same
	// stamp for an owner have the same run (WalkVars). Whatever changes a snapshot's Vars after it was made drops them.
	VarRuns []RunStamp
	// bindings is the block Vars' bindings are cut from (putVar): only the snapshot's own entries hold it
	bindings   []statescript.Binding
	eventWires []statescript.EventWire // the block the captured Events lists are cut from
	// captured says capture made it and only the snapshot itself holds its tables (deltaBuild.left's copy shares them, so it says
	// no): once its chunk is past (Stream.Arrived) they are room for another capture.
	captured bool
}

// RunStamp says an owner's run of variables is the entries of the segment fill that made the stamp (varSegment.stamp).
type RunStamp struct {
	Owner int
	Stamp uint64
}

// stampOf is the stamp of the owner's run, 0 for none.
func (s *Snapshot) stampOf(owner int) uint64 {
	i, found := slices.BinarySearchFunc(s.VarRuns, owner, func(r RunStamp, owner int) int { return r.Owner - owner })
	if !found {
		return 0
	}
	return s.VarRuns[i].Stamp
}

// stampRun records the owner's run as the entries of a segment, when that is all it holds.
func (s *Snapshot) stampRun(owner int, seg *varSegment) {
	if seg != nil && seg.stamp != 0 && len(seg.linked) == 0 {
		if s.VarRuns == nil {
			s.VarRuns = make([]RunStamp, 0, 8) // about what a snapshot has: growing from none takes several blocks each
		}
		s.VarRuns = append(s.VarRuns, RunStamp{owner, seg.stamp})
	}
}

// sortVarRuns puts VarRuns in owner order once they are all recorded.
func (s *Snapshot) sortVarRuns() {
	slices.SortFunc(s.VarRuns, func(a, b RunStamp) int { return a.Owner - b.Owner })
}

// WalkVars is Walk of the two snapshots' variables, which steps over an owner's run where both have it from the same segment
// fill (VarRuns): the same entries, which f would be called with as equal pairs. In check mode such a run is compared first.
func WalkVars(a, b *Snapshot, f func(k VarKey, av, bv *SnapVar)) {
	stamped := len(a.VarRuns) != 0 && len(b.VarRuns) != 0
	ca, cb := a.Vars.Cursor(), b.Vars.Cursor()
	for !ca.Done() || !cb.Done() {
		switch {
		case cb.Done():
			e := ca.At()
			f(e.Key, &e.Value, nil)
			ca.Next()
		case ca.Done():
			e := cb.At()
			f(e.Key, nil, &e.Value)
			cb.Next()
		default:
			x, y := ca.At(), cb.At()
			if x.Key == y.Key { // nearly every key
				if owner := x.Key[0]; ca.ownerRunStarts() && cb.ownerRunStarts() { // both runs start here
					// the same run of two settled snapshots (Replica.settle shares one that did not change), or one segment fill's
					if ca.i == 0 && cb.i == 0 && a.Vars.runs != nil && b.Vars.runs != nil && len(ca.cur) == len(cb.cur) && &ca.cur[0] == &cb.cur[0] {
						ca.skipTo(len(ca.cur))
						cb.skipTo(len(cb.cur))
						continue
					}
					if stamped {
						if stamp := a.stampOf(owner); stamp != 0 && stamp == b.stampOf(owner) {
							// all of the owner's entries in both: one can hold them in one block and the other in several (runPiece)
							if snapCheck {
								checkSameRun(owner, ca.ownerRun(), cb.ownerRun())
							}
							ca.skipOwner()
							cb.skipOwner()
							continue
						}
					}
				}
				f(x.Key, &x.Value, &y.Value)
				ca.Next()
				cb.Next()
			} else if comparePair([2]int(x.Key), [2]int(y.Key)) < 0 {
				f(x.Key, &x.Value, nil)
				ca.Next()
			} else {
				f(y.Key, nil, &y.Value)
				cb.Next()
			}
		}
	}
}

// checkSameRun panics when two runs WalkVars stepped over differ.
func checkSameRun(owner int, a, b Table[VarKey, SnapVar]) {
	same := len(a) == len(b)
	for k := 0; same && k < len(a); k++ {
		same = a[k].Key == b[k].Key && expr.Same(a[k].Value.Value, b[k].Value.Value) && sameBindings(a[k].Value.Bindings, b[k].Value.Bindings)
	}
	if !same {
		panic(fmt.Sprintf("OW_SNAP_CHECK: owner %d: two runs of one stamp differ: %v and %v", owner, a, b))
	}
}

func newSnapshot(k int) *Snapshot {
	return &Snapshot{
		K: k, Instances: map[int]InstanceInfo{}, Events: map[int][]statescript.EventWire{},
	}
}

func (s *Snapshot) cloneInstances() *Snapshot {
	out := newSnapshot(s.K)
	for k, v := range s.Instances {
		out.Instances[k] = v
	}
	return out
}

// pyEqual compares the values a payload holds: bools, ints and floats compare as numbers (true is 1), anything else by
// deep equality.
func pyEqual(a, b any) bool {
	if equal, compared := EqualPayloadNumbers(a, b); compared {
		return equal
	}
	return reflect.DeepEqual(a, b)
}

// EqualPayloadNumbers compares numeric payload values and reports whether either was numeric.
func EqualPayloadNumbers(a, b any) (equal, compared bool) {
	na, aNumber := PayloadNumber(a)
	nb, bNumber := PayloadNumber(b)
	return aNumber && bNumber && na == nb, aNumber || bNumber
}

// PayloadNumber gives a wire number or boolean its numeric value.
func PayloadNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case int:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

func sameState(a, b *StateInfo) bool {
	if a.Class != b.Class || a.Active != b.Active || len(a.Payload) != len(b.Payload) {
		return false
	}
	if a.Class == abilityClass {
		return SameCooldown(a.Payload, b.Payload)
	}
	for i := range a.Payload {
		if a.Payload[i].Name != b.Payload[i].Name || !pyEqual(a.Payload[i].Value, b.Payload[i].Value) {
			return false
		}
	}
	return true
}

// SameCooldown compares two Ability payloads as the client counts its cooldown from them. Every update of the client's
// Ability begins with the re-base (+0x268 left = max(0, left - float(now - last) * 0.001f * rate), +0x260 last =
// now, -; the rate +0x26c re-read after it), and the mirror takes left, rate and last from the
// payload; so the re-base moves cur and last at every update and leaves the end, last + cur / rate * 1000 ms, where it was
// (and the re-base at the end leaves cur 0 at the end's time, which the client's own re-base reaches too). Two payloads are
// one when the flags match and: neither has any cooldown left; or
// their ends (last alone with none left) agree to within the 1 ms a step's float32 rounding moves them, both with some
// left needing the same rate, and at a rate of at most the client's epsilon 1.1920929e-05 (no end timer, the
// cooldown stands still) the same cur. Compared by value, an Ability on cooldown went in every owner delta, at each
// tick's re-base.
func SameCooldown(a, b []PayloadItem) bool {
	field := func(items []PayloadItem, name string) float64 {
		for _, item := range items {
			if item.Name == name {
				n, _ := PayloadNumber(item.Value)
				return n
			}
		}
		return 0
	}
	if field(a, "flags") != field(b, "flags") {
		return false
	}
	curA, curB := field(a, "cur"), field(b, "cur")
	if curA <= 0 && curB <= 0 {
		return true
	}
	if curA > 0 && curB > 0 {
		rate := field(a, "rate")
		if rate != field(b, "rate") {
			return false
		}
		if rate <= 1.1920929e-05 {
			return curA == curB
		}
	}
	end := func(items []PayloadItem, cur float64) float64 {
		if cur <= 0 {
			return field(items, "last")
		}
		rate := field(items, "rate")
		if rate <= 1.1920929e-05 {
			return math.Inf(1) // standing still: no end
		}
		return field(items, "last") + cur/rate*1000
	}
	return math.Abs(end(a, curA)-end(b, curB)) <= 1
}

// SameBindings reports whether two binding lists are one to the client.
func SameBindings(a, b []statescript.Binding) bool { return sameBindings(a, b) }

func sameBindings(a, b []statescript.Binding) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Instance != b[i].Instance || a[i].State != b[i].State || a[i].Slot != b[i].Slot ||
			a[i].Above != b[i].Above || !(a[i].Priority == b[i].Priority || (math.IsNaN(a[i].Priority) && math.IsNaN(b[i].Priority))) {
			return false
		}
	}
	return true
}

// sameVar compares two variables as the client would see a change: the value exactly (type and all) and the bindings.
func sameVar(a, b *SnapVar) bool {
	return expr.Same(a.Value, b.Value) && sameBindings(a.Bindings, b.Bindings)
}

// PayloadItems is a payload as a list of fields sorted by name, the form snapshots compare.
func PayloadItems(p map[string]any) []PayloadItem {
	return runtime.PayloadItemsOf(p)
}

// PayloadMap is a payload list as the map the encoder writes.
func PayloadMap(items []PayloadItem) map[string]any {
	out := make(map[string]any, len(items))
	for _, item := range items {
		out[item.Name] = item.Value
	}
	return out
}

// PayloadOf is PayloadMap, in a map of the pool.
func PayloadOf(pool *statescript.WirePool, items []PayloadItem) map[string]any {
	if len(items) == 0 {
		return nil
	}
	out := pool.Payload()
	for _, item := range items {
		out[item.Name] = item.Value
	}
	return out
}

// Key is what a frame carried: an instance, a variable or a state, for the deltas that cover what was sent after the
// last chunk the client acknowledged.
type Key struct {
	Kind KeyKind
	A, B int
	C    int // an "rm" key's chunk it first went in (the item's frame group); 0 for the other kinds
}

// KeyKind says what a Key names. A number and as wide as the key's others, so that a key has no padding and hashes as one block of
// memory: the key sets are the deltas' busiest maps.
type KeyKind int

const (
	KindInstance KeyKind = iota + 1
	KindVar
	KindState
	KindRM // the observers': instance, remote-sync index
)

// String is the kind as the trace names it.
func (k KeyKind) String() string {
	switch k {
	case KindInstance:
		return "inst"
	case KindVar:
		return "var"
	case KindState:
		return "state"
	case KindRM:
		return "rm"
	}
	return "?"
}

// KeySet is a set of keys.
type KeySet map[Key]bool
