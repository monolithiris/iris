// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/statescript"
)

// The reels keep a key of every chunk of every body each viewer is sent, for 13 s (match reelKeep), so that a reel cut at any tick of
// that window can open with what the viewer's client held of each body (ReelKeyer). A key that held its snapshot kept every snapshot
// of those 13 s alive, and a body's snapshot is a whole copy of its tables on each tick any entry of them changed
// (Replica.settle): MEASURED 2026-11-25, e2e TestPerfFight (12 players, King's Row, heap profiles at 30 to 120 s), 220 to 278 MB of
// a match's 400, 16,400 snapshots. A key is cut a few times a match, so a key node keeps only the entries that differ from the
// body's previous node, and its snapshot is put together again when a reel asks for it. MEASURED, the same day, a 60 s bot fight
// on Gibraltar (12 bodies, 44,617 body ticks): a body's snapshot is 217 variables and 121 states, of which 2.0 and 1.1 differ from
// the tick before; the whole tables come to 14.9 KB. With the nodes, the same TestPerfFight: 8 to 10 MB of snapshots and 9 to 13
// MB of nodes, the bytes every client was sent the same (its sums). A node that kept a whole table each time an instance came or
// went (entries by place, not by key) still held 63 to 81 MB.
//
// The nodes keep their entries as bytes (keyBlock): MEASURED 2026-12-28, the same run at 40 s, the nodes with their entries as tables were
// 78,000 objects and 15 MB of pointers of a match, the largest part of what a garbage collection marked of it.

// keyAnchor is how many nodes a block has room for at most: a snapshot put together again applies at most this many nodes' entries, and a
// node's chain holds no node of an earlier block.
const keyAnchor = 64

// keyNode is a reel key's snapshot (reelKey), as snapshot puts it together.
type keyNode struct {
	block        *keyBlock
	at           int32 // its place in the block's nodes
	prev         int32 // the node before it in the block's nodes, -1 for a node that holds both tables whole
	set          int32 // its instances, in the block's sets
	vars, states int32 // its tables' places in the block's data (keyTable)
	// end makes the node's full frame (Full), set by its first key (reelKey), which sets keyed: a key is the node itself, when it went at the
	// frame end of the node's first key
	end   int
	keyed bool
}

// keyBlock holds a run of a body's nodes, one with whole tables first. The entries are written one after another (keywire.go), so the
// collector reads none of them.
type keyBlock struct {
	obs   *Observers
	nodes []keyNode // never grown: the keys point to its nodes
	data  []byte
	names []string // the states' classes and payload names, and the values that are text
	refs  []any    // the values of the other kinds, as they are
	sets  []keySet
}

// keySet is the instances of a snapshot, one for all nodes of the block with the same ones, and their graphs, set by the first key (reelKey).
type keySet struct {
	instances map[int]driver.InstanceInfo
	graphs    statescript.Graphs
}

// Full is the full frame of the node's snapshot, put together again (reel.KeyFrame).
func (n *keyNode) Full() (*bits.Writer, error) {
	room := keyRooms.Get().(*keyRoom)
	defer keyRooms.Put(room) // the frame holds nothing of the snapshot
	return n.block.obs.fullFrame(n.block.sets[n.set].graphs, n.snapshotIn(room), n.end)
}

// again is the node with the frame end of a later key of it: the block's newest when that is it, else one more; nil when the block is full.
func (n *keyNode) again(end int) *keyNode {
	b := n.block
	if last := &b.nodes[len(b.nodes)-1]; last.vars == n.vars && last.end == end && last.keyed {
		return last
	}
	if len(b.nodes) == cap(b.nodes) {
		return nil
	}
	b.nodes = append(b.nodes, *n)
	last := &b.nodes[len(b.nodes)-1]
	last.at, last.end = int32(len(b.nodes)-1), end
	return last
}

// Part is the node's block and its place in it (reel.KeyPart), which the reels keep of a key.
func (n *keyNode) Part() (reel.KeyWhole, int) { return n.block, int(n.at) }

// Frame is the node at a place (reel.KeyWhole).
func (b *keyBlock) Frame(at int) reel.KeyFrame { return &b.nodes[at] }

// keyTable is one table of a key node, whole or what differs from the previous node's by key (a table is sorted by key, each key once:
// driver.Table): the entries new or changed, and the keys gone (an instance that ended).
type keyTable[K ~[2]int, V any] struct {
	whole bool // edits are all the snapshot's entries
	edits driver.Table[K, V]
	gone  []K
}

// keyHead is an entity's newest key node and the snapshot it is, and the nodes made this tick, by snapshot: the viewers of a body
// mostly hold the same snapshot of a tick, but a viewer whose frame left a state as its client had it holds a copy of its own
// (deltaFrame.left).
type keyHead struct {
	snap  *driver.Snapshot
	node  *keyNode
	block *keyBlock        // where the next node goes
	names map[string]int32 // the places in the block's names
	tick  int
	made  map[*driver.Snapshot]*keyNode
	// room for a node's tables before they are written into the block
	vars   keyTable[driver.VarKey, driver.SnapVar]
	states keyTable[driver.StateKey, driver.StateInfo]
}

// keyNodeOf is the node of snap, the snapshot a viewer's client holds of entity after its newest chunk.
func (o *Observers) keyNodeOf(entity uint32, snap *driver.Snapshot) *keyNode {
	return o.keyHeadOf(entity).nodeOf(o, snap, o.roster.Tick())
}

// keyHeadOf is the entity's head, made when it has none, after the heads of bodies gone quiet are swept: every write of the map,
// which flush makes before its threads (keyAhead), so a thread writes only its own body's head.
func (o *Observers) keyHeadOf(entity uint32) *keyHead {
	tick := o.roster.Tick()
	if o.keyHeads == nil {
		o.keyHeads = map[uint32]*keyHead{}
	}
	if tick-o.keysSwept >= keyAnchor {
		for id, h := range o.keyHeads { // a body gone (a husk's ghost): its nodes live on in the keys alone
			if tick-h.tick >= keyAnchor {
				delete(o.keyHeads, id)
			}
		}
		o.keysSwept = tick
	}
	h := o.keyHeads[entity]
	if h == nil {
		h = &keyHead{made: map[*driver.Snapshot]*keyNode{}, names: map[string]int32{}}
		o.keyHeads[entity] = h
	}
	return h
}

// nodeOf is keyNodeOf of the head's entity at tick.
func (h *keyHead) nodeOf(o *Observers, snap *driver.Snapshot, tick int) *keyNode {
	if h.tick != tick {
		clear(h.made)
		h.tick = tick
	}
	if snap == h.snap {
		return h.node // Replica.settle's snapshot of a tick with nothing changed is the last one itself
	}
	if n := h.made[snap]; n != nil {
		h.snap, h.node = snap, n // the next tick's snapshot is the tick's own changed, not a viewer's left copy of it
		return n
	}
	b := h.block
	if b == nil || len(b.nodes) == cap(b.nodes) {
		b = h.newBlock(o)
	}
	node := keyNode{block: b, at: int32(len(b.nodes)), prev: -1, set: b.setOf(snap.Instances)}
	if h.node == nil || h.node.block != b {
		h.vars.fill(snap.Vars)
		h.states.fill(snap.States)
	} else {
		node.prev = h.node.at
		h.vars.keep(h.snap.Vars, snap.Vars, sameKeyVar)
		h.states.keep(h.snap.States, snap.States, sameKeyState)
	}
	node.vars = int32(len(b.data))
	keyWrite(h, &h.vars, h.putVar)
	node.states = int32(len(b.data))
	keyWrite(h, &h.states, h.putState)
	b.nodes = append(b.nodes, node)
	n := &b.nodes[len(b.nodes)-1]
	if driver.SnapCheck() {
		checkKeyNode(n.snapshot(), snap)
	}
	h.snap, h.node = snap, n
	h.made[snap] = n
	return n
}

// newBlock is an empty block for the head's next nodes: with the room the last one took, and place for few nodes when it is the body's
// first, as most bodies change seldom.
func (h *keyHead) newBlock(o *Observers) *keyBlock {
	places, room := 4, 0
	if h.block != nil {
		h.block.data = slices.Clip(h.block.data)
		places, room = min(4*cap(h.block.nodes), keyAnchor), len(h.block.data)
	}
	h.block = &keyBlock{obs: o, nodes: make([]keyNode, 0, places), data: make([]byte, 0, room)}
	clear(h.names)
	return h.block
}

// setOf is the place of the instances in the block's sets. A chunk that ends instances leaves its client with a copy of its own
// (deltaFrame.left), the same for each viewer.
func (b *keyBlock) setOf(instances map[int]driver.InstanceInfo) int32 {
	for i, s := range slices.Backward(b.sets) {
		if reflect.ValueOf(s.instances).Pointer() == reflect.ValueOf(instances).Pointer() || maps.Equal(s.instances, instances) {
			return int32(i)
		}
	}
	b.sets = append(b.sets, keySet{instances: instances})
	return int32(len(b.sets) - 1)
}

// fill sets t to all of now.
func (t *keyTable[K, V]) fill(now driver.SnapTable[K, V]) {
	t.whole, t.edits, t.gone = true, t.edits[:0], t.gone[:0]
	for e := range now.All() {
		t.edits = append(t.edits, *e)
	}
}

// keep sets t to now against before, the previous node's table, walked side by side by key: the entries new or changed and the
// keys gone, or now whole when a quarter of it changed.
func (t *keyTable[K, V]) keep(before, now driver.SnapTable[K, V], same func(a, b *V) bool) {
	t.whole, t.edits, t.gone = false, t.edits[:0], t.gone[:0]
	if now.Same(before) {
		return // the same table: Replica.settle shares one that did not change
	}
	cb, cn := before.Cursor(), now.Cursor()
	for !cb.Done() || !cn.Done() {
		switch {
		case cn.Done() || !cb.Done() && keyBefore(cb.At().Key, cn.At().Key):
			t.gone = append(t.gone, cb.At().Key)
			cb.Next()
		case cb.Done() || keyBefore(cn.At().Key, cb.At().Key):
			t.edits = append(t.edits, *cn.At())
			cn.Next()
		default:
			if cn.SkipShared(&cb) { // a run settle shared: nothing in it changed
				continue
			}
			x, y := cn.At(), cb.At()
			if !same(&x.Value, &y.Value) {
				t.edits = append(t.edits, *x)
			}
			cb.Next()
			cn.Next()
		}
	}
	if (len(t.edits)+len(t.gone))*4 > now.Len() {
		t.fill(now)
	}
}

// keyBefore is a table's order (driver comparePair): by instance, then by id.
func keyBefore[K ~[2]int](a, b K) bool { return a[0] < b[0] || a[0] == b[0] && a[1] < b[1] }

// keyApply is table with a node's entries and gone keys: each in its place by key. It is written into room, no part of table, or into a
// new table when room is too small.
func keyApply[K ~[2]int, V any](room, table, edits driver.Table[K, V], gone []K) driver.Table[K, V] {
	out := room[:0]
	if need := len(table) + len(edits); cap(out) < need {
		out = make(driver.Table[K, V], 0, need+need/8)
	}
	i, e, g := 0, 0, 0
	for i < len(table) || e < len(edits) {
		switch {
		case i < len(table) && g < len(gone) && table[i].Key == gone[g]:
			i, g = i+1, g+1
		case e == len(edits) || i < len(table) && keyBefore(table[i].Key, edits[e].Key):
			out = append(out, table[i])
			i++
		case i == len(table) || keyBefore(edits[e].Key, table[i].Key):
			out = append(out, edits[e])
			e++
		default: // changed
			out = append(out, edits[e])
			i, e = i+1, e+1
		}
	}
	return out
}

// snapshot puts the node's snapshot together: what fullFrame reads of it.
func (n *keyNode) snapshot() *driver.Snapshot { return n.snapshotIn(&keyRoom{}) }

// keyRoom is room for putting a node's snapshot together (snapshotIn). MEASURED 2026-12-28, e2e TestPerfFight at 60 s: the tables of the
// recording's keys, one of every entity a second, were 26 KB of the 533 KB a match allocated in a tick.
type keyRoom struct {
	vars     keyTables[driver.VarKey, driver.SnapVar]
	states   keyTables[driver.StateKey, driver.StateInfo]
	bindings []statescript.Binding // the variables' of the snapshot, one after another
	items    []driver.PayloadItem  // the states' payloads
}

// keyTables is keyRoom's part for one kind of table.
type keyTables[K ~[2]int, V any] struct {
	out, spare driver.Table[K, V]
	read       keyTable[K, V]
	after      []keyReader
}

var keyRooms = sync.Pool{New: func() any { return &keyRoom{} }}

// snapshotIn is snapshot with its tables in room, which the next call with that room writes over.
func (n *keyNode) snapshotIn(room *keyRoom) *driver.Snapshot {
	room.bindings, room.items = room.bindings[:0], room.items[:0]
	return &driver.Snapshot{Instances: n.block.sets[n.set].instances,
		Vars:   driver.TableOf(keyTableAt(n, &room.vars, func(n *keyNode) keyReader { return keyReader{n.block, int(n.vars), room} }, (*keyReader).variable)),
		States: driver.TableOf(keyTableAt(n, &room.states, func(n *keyNode) keyReader { return keyReader{n.block, int(n.states), room} }, (*keyReader).state))}
}

// keyTableAt is a table of node n: the newest whole one at or before it, with the entries of the nodes after it applied, oldest
// first. It is in room.
func keyTableAt[K ~[2]int, V any](n *keyNode, room *keyTables[K, V], of func(*keyNode) keyReader, value func(*keyReader) V) driver.Table[K, V] {
	after := room.after[:0]
	r := of(n)
	for at := n; !r.whole(); r = of(at) {
		after = append(after, r)
		at = &n.block.nodes[at.prev]
	}
	room.after = after
	whole := keyTable[K, V]{edits: room.out}
	keyRead(&r, &whole, value)
	out, spare := whole.edits, room.spare // spare is the table before last, written over
	for i := range slices.Backward(after) {
		later := &room.read
		keyRead(&after[i], later, value)
		if len(later.edits)+len(later.gone) == 0 || len(later.gone) == 0 && keyPatch(out, later.edits) {
			continue
		}
		spare, out = out, keyApply(spare, out, later.edits, later.gone)
	}
	room.out, room.spare = out, spare
	return out
}

// keyPatch puts edits in their places in table when every one's key is in it already (a value that changed, the most of a node's
// entries: a reel cut puts a key together on the tick); it leaves the table as it was and answers false when a key is new.
func keyPatch[K ~[2]int, V any](table, edits driver.Table[K, V]) bool {
	at := func(k K) (int, bool) {
		return slices.BinarySearchFunc(table, k, func(e driver.Entry[K, V], k K) int {
			if e.Key == k {
				return 0
			}
			if keyBefore(e.Key, k) {
				return -1
			}
			return 1
		})
	}
	for _, e := range edits {
		if _, ok := at(e.Key); !ok {
			return false
		}
	}
	for _, e := range edits {
		i, _ := at(e.Key)
		table[i] = e
	}
	return true
}

// sameKeyVar is whether a variable is the other to the bit, so a node may keep the older entry in its place: the value as
// identical has it, and the bindings field by field, their priority by its bits.
func sameKeyVar(a, b *driver.SnapVar) bool {
	if !identical(a.Value, b.Value) || len(a.Bindings) != len(b.Bindings) || (a.Bindings == nil) != (b.Bindings == nil) {
		return false
	}
	for i := range a.Bindings {
		x, y := a.Bindings[i], b.Bindings[i]
		if math.Float64bits(x.Priority) != math.Float64bits(y.Priority) {
			return false
		}
		x.Priority, y.Priority = 0, 0
		if x != y {
			return false
		}
	}
	return true
}

// sameKeyState is whether a state is the other to the bit, as identicalStates has it.
func sameKeyState(a, b *driver.StateInfo) bool {
	return a.Class == b.Class && a.Active == b.Active && identicalItems(a.Payload, b.Payload) && identicalItems(a.Join, b.Join)
}

// checkKeyNode (OW_SNAP_CHECK=on) refuses a node's snapshot, put together at once, that is not snap's tables entry for entry.
func checkKeyNode(got, snap *driver.Snapshot) {
	if got.Vars.Len() != snap.Vars.Len() || got.States.Len() != snap.States.Len() {
		panic(fmt.Sprintf("OW_SNAP_CHECK: a reel key put together has %d variables and %d states, its snapshot %d and %d",
			got.Vars.Len(), got.States.Len(), snap.Vars.Len(), snap.States.Len()))
	}
	gotVars, snapVars := got.Vars.Flat(), snap.Vars.Flat()
	for i := range snapVars {
		a, b := &gotVars[i], &snapVars[i]
		if a.Key != b.Key || !sameCheckedVar(&a.Value, &b.Value) {
			panic(fmt.Sprintf("OW_SNAP_CHECK: a reel key put together has variable %v = %#v at %d, its snapshot %v = %#v", a.Key, a.Value, i, b.Key, b.Value))
		}
	}
	gotStates, snapStates := got.States.Flat(), snap.States.Flat()
	for i := range snapStates {
		a, b := &gotStates[i], &snapStates[i]
		if a.Key != b.Key || !sameKeyState(&a.Value, &b.Value) && fmt.Sprintf("%#v", a.Value) != fmt.Sprintf("%#v", b.Value) {
			panic(fmt.Sprintf("OW_SNAP_CHECK: a reel key put together has state %v = %#v at %d, its snapshot %v = %#v", a.Key, a.Value, i, b.Key, b.Value))
		}
	}
}

// sameCheckedVar is sameKeyVar, or the same text for a pair it refuses to call one (a NaN: an entry a node took from the snapshot
// itself).
func sameCheckedVar(a, b *driver.SnapVar) bool {
	return sameKeyVar(a, b) || (fmt.Sprintf("%#v", a.Value) == fmt.Sprintf("%#v", b.Value) && slices.EqualFunc(a.Bindings, b.Bindings,
		func(x, y statescript.Binding) bool { return fmt.Sprintf("%#v", x) == fmt.Sprintf("%#v", y) }))
}
