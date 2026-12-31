// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package runtime is the statescript runtime: graph instances on an entity, their states, variables and events, run
// the way the client runs them, so that the server reaches the same states the owning client predicts.
//
// verified in client behavior (the addresses are in the comments below):
// - Time is int64 milliseconds. Command frame K is run as the window [16K, 16K+15]: an update of every instance at
// each time an event is due, and one at the window's end.
// An update drains the instance's events up to now, ticks the ticking states and runs the deferred list, until
// the deferred list is empty.
// - Events: 0 a state op (begin, finish, abort), 1 a timer, 2 a deferred completion
// check, 3 an Entry, 8 a button edge, 9 "a watched variable changed". Inserted after every event of the same
// time (FIFO), never in the past.
// - A plug walk follows the links in order. A state target only gets a begin (or abort) request:
// an event at now, so a state never begins inside a walk. Actions and conditions run at once. The server runs
// every node that is not client-only.
// - DoBeginState: exclusive states end, OnBegin, OnEnter, m_onBeginPlug, m_subgraphPlug, then the
// completion check (the transitions; a transition that is taken ends the state). DoAbortState /
// DoFinishState: queued events dropped, the subgraph's states (the plug's m_subgraphStateIndices list)
// aborted, the class's own end, then m_onAbortPlug / m_onFinishedPlug and m_onEndPlug.
// - A variable is a base value plus links: the states that override it while they are active, in order, the last
// active one wins. A Stack's entries are its links. Every variable a state reads while
// it evaluates registers the state as a watcher; a change sends it an event.
//
// Node classes (package nodes) implement State's hooks and register their action handlers here.
//
// The server runs every node. The client follows a networked node only on instances that it predicts and that no packet
// made. A Role (Config.Role) expresses that, and Instance.Made names the maker; nothing on the server sets a role.
package runtime

import (
	"slices"

	"openwatch/internal/game/script/expr"
)

// Link is a state that overrides a variable while it is active: a Stack entry, a ChaseVar or volley output. A variable's list is
// never written in place (insertLink, WithoutLinksOf make a new one), so a loop over it is not disturbed by what a hook links.
type Link struct {
	State    *State
	Slot     int
	Priority float64
	Above    bool // among equal priorities a new entry goes above the others
	Stack    bool // a stack entry (Stack, an Ability's push): sent as a binding
}

// Var is one variable: the stored (base) value, the links that override it, the states that watch it.
type Var struct {
	// first what a snapshot reads of every variable, in one cache line or two
	base    expr.Value // Base: every write goes through SetBase, which counts it for the snapshots
	Links   []Link
	ID      int
	version uint64 // Version
	// watchers is beside the value: a state that reads the one looks itself up in the other (InstanceContext.read)
	watchers watcherList
	Instance int // the instance id, 0 for the entity
	// Drawn: the last SetVar of it took a random draw. The owning client draws its own and no draw of ours agrees with it
	// (expr.sharedRand); its confirmation still takes our value (driver.putVar).
	Drawn  bool
	logged bool // in the write log (writes)
	// changes counts what changed the snapshot's view of the variables it belongs with (the instance's, or the entity's: Instance.Changes)
	changes *uint64
	// toldAt is the frame of its last told change plus 1, 0 for none (told.go)
	toldAt int
	// writes is its component's write log (WriteLog), logged whether it is in it
	writes *WriteLog
	// stackWatchers read the order of the entries (WouldVarStackToTop), not just the value.
	stackWatchers orderedSet[*State]
}

func newVar(instance, id int, changes *uint64, writes *WriteLog) *Var {
	*changes++ // a variable more
	return &Var{Instance: instance, ID: id, changes: changes, writes: writes}
}

// WriteLog is a component's list of the variables written (SetBase, a link added or dropped) since it was last taken, each
// once, the same value written again included: what the owning client's prediction records an undo entry for. The client's
// record writer takes a variable's old value not from the variable but from its instance's shadow
// table (instance +0x388, entity: sync +0xee8), which fills with the variable's value at each recorded write
// and at each packet write that changes it, and which starts empty when the entity turns local
// . So the first write of a variable after that, when no packet changed it, is undone to
// no value at all: a confirmation must carry every variable the frames it confirms wrote, changed or
// not, or the undo leaves the client's value wrong (Reinhardt's barrier meter #586, 0x0095 n16's chase begin ~2 s after a
// hero swap: undone to no value, HUD 0/1600).
type WriteLog struct {
	on   bool
	vars []*Var
}

// Touched counts a change of the variable for the snapshots: SetBase does, and whatever changes its links.
func (v *Var) Touched() {
	v.version++
	if v.changes != nil {
		*v.changes++
	}
	if w := v.writes; w != nil && w.on && !v.logged {
		v.logged = true
		w.vars = append(w.vars, v)
	}
}

// FetchVars reads a field of each variable. A loop that works on one after the other waits for memory at each of them, as few are in
// the cache with many matches in one process; read in a row first, the processor fetches them side by side. MEASURED 2026-12-28, e2e
// TestLoadMatches with 16 matches on 8 cores: such first reads were 1.7 % of the CPU for the variables of two snapshots.
//
//go:noinline
func FetchVars(vars []*Var) (sum int) { // noinline: the compiler would drop reads whose sum nobody takes
	for _, v := range vars {
		sum += v.ID
	}
	return sum
}

// FetchStates is FetchVars of states, some of which may be nil.
//
//go:noinline
func FetchStates(states []*State) (sum int) {
	for _, s := range states {
		if s != nil {
			sum += s.Index
		}
	}
	return sum
}

// Version counts the variable's own changes (Touched): its base and its links are as they were while it holds.
func (v *Var) Version() uint64 { return v.version }

// Base is the variable's own value, under its links.
func (v *Var) Base() expr.Value { return v.base }

// SetBase sets the variable's own value.
func (v *Var) SetBase(value expr.Value) {
	v.base = value
	v.Touched()
}

// Value is what the variable reads now: the base, overridden by the last active link.
func (v *Var) Value() expr.Value {
	value := v.base
	for _, link := range v.Links {
		if link.State.Active {
			value = link.State.H.Output(link.Slot)
		}
	}
	return value
}

// LinkReader is a state whose linked output answers a graph's read through a getter that keeps what it answered (the TrackRay's
// point): it is told each read of the variable it gives.
type LinkReader interface {
	OutputRead(slot int)
}

// Read is a graph's read of the variable: the state that gives its value is told first (a stepped chase steps to now), then
// the value.
func (v *Var) Read() expr.Value {
	if len(v.Links) > 0 {
		v.noteLinkRead()
	}
	return v.Value()
}

// noteLinkRead tells the state that gives the variable its value now (the last active link) that a graph read it.
func (v *Var) noteLinkRead() {
	for i := len(v.Links) - 1; i >= 0; i-- {
		if link := v.Links[i]; link.State.Active {
			if r, ok := link.State.H.(LinkReader); ok {
				r.OutputRead(link.Slot)
			}
			return
		}
	}
}

// StackStates are the states that have a link on the variable, in order.
func (v *Var) StackStates() []*State {
	states := make([]*State, len(v.Links))
	for i, link := range v.Links {
		states[i] = link.State
	}
	return states
}

// WithoutLinksOf drops the links of a state, and returns the links as they were.
func (v *Var) WithoutLinksOf(state *State) (saved []Link) {
	saved = v.Links
	first := slices.IndexFunc(saved, func(link Link) bool { return link.State == state })
	if first < 0 || first == len(saved)-1 { // none, or the top alone: the list needs no new block, and it is never written in place
		if first >= 0 {
			v.Links = saved[:first:first]
		}
		v.Touched()
		return saved
	}
	kept := make([]Link, 0, len(saved))
	for _, link := range saved {
		if link.State != state {
			kept = append(kept, link)
		}
	}
	v.Links = kept
	v.Touched()
	return saved
}

// Unwatch drops a state from the variable's watchers.
func (v *Var) Unwatch(state *State) {
	v.watchers.removeState(state)
	v.stackWatchers.remove(state)
}

// insertLink is a Stack push: entries ascending by priority, the last
// is the top; a new entry goes after every lower priority, above the equal ones when its flag is set, below them
// otherwise. Pushing the same state again replaces its entry.
func insertLink(v *Var, link Link) {
	kept := make([]Link, 0, len(v.Links)+1)
	for _, item := range v.Links {
		if item.State != link.State {
			kept = append(kept, item)
		}
	}
	at := len(kept)
	for i, item := range kept {
		if item.Priority > link.Priority || (item.Priority == link.Priority && !link.Above) {
			at = i
			break
		}
	}
	kept = append(kept, Link{})
	copy(kept[at+1:], kept[at:])
	kept[at] = link
	v.Links = kept
	v.Touched()
}

// WouldStackToTop reports whether an entry with this priority would be the top of the stack variable now. exclude is a
// state whose entry does not count.
func WouldStackToTop(v *Var, p expr.Priority, exclude *State) bool {
	for _, link := range v.Links {
		if link.State == exclude || !link.State.Active {
			continue
		}
		if link.Priority > p.Level || (link.Priority == p.Level && !p.Above) {
			return false
		}
	}
	return true
}

// watcher is an entry of a variable's watcher array: one of a state's two dependency nodes. The client's register
// puts a read on the state's transition node (+0x148) while the state tries its transitions (+0x1B3, set by
// TryComplete around IsComplete), else on its own node (+0xE0, what its class reads); a state may have both on
// one variable. The two are told differently (Component.tellWatchers).
type watcher struct {
	state       *State
	transitions bool
}

// watcherList is a variable's watchers as the client keeps its watcher array: a new one is appended, and one
// that goes is replaced by the last, so removing changes the order
// of those left. Component.tellWatchers walks it from the last entry down.
type watcherList struct {
	items []watcher
	index map[watcher]int // made once the list is long (indexFrom)
}

func (w *watcherList) add(entry watcher) {
	if _, ok := placeOf(w.items, w.index, entry); ok {
		return
	}
	w.items = append(w.items, entry)
	w.index = indexed(w.items, w.index)
}

func (w *watcherList) remove(entry watcher) {
	at, ok := placeOf(w.items, w.index, entry)
	if !ok {
		return
	}
	last := len(w.items) - 1
	if w.index != nil {
		delete(w.index, entry)
	}
	if at != last {
		w.items[at] = w.items[last]
		if w.index != nil {
			w.index[w.items[at]] = at
		}
	}
	w.items[last] = watcher{}
	w.items = w.items[:last]
}

// indexFrom is the length from which a list or set keeps a map of its members' places: a shorter one is searched, which
// is faster than a map for the few watchers most variables have and the few variables most states read.
const indexFrom = 16

// placeOf is the place of an item in items, by the index when there is one.
func placeOf[T comparable](items []T, index map[T]int, item T) (int, bool) {
	if index != nil {
		at, ok := index[item]
		return at, ok
	}
	for at := range items {
		if items[at] == item {
			return at, true
		}
	}
	return 0, false
}

// indexed is the index after an item was appended to items: the last one added to it, or a new one when items is now
// long enough to have one.
func indexed[T comparable](items []T, index map[T]int) map[T]int {
	if index != nil {
		index[items[len(items)-1]] = len(items) - 1
	} else if len(items) >= indexFrom {
		index = make(map[T]int, len(items))
		for at, item := range items {
			index[item] = at
		}
	}
	return index
}

// removeState drops both of a state's entries.
func (w *watcherList) removeState(s *State) {
	w.remove(watcher{s, false})
	w.remove(watcher{s, true})
}

// orderedSet is a set that keeps the order its members were added in.
type orderedSet[T comparable] struct {
	items []T
	index map[T]int // made once the set is long (indexFrom)
}

func (s *orderedSet[T]) add(item T) {
	if _, ok := placeOf(s.items, s.index, item); ok {
		return
	}
	s.items = append(s.items, item)
	s.index = indexed(s.items, s.index)
}

func (s *orderedSet[T]) remove(item T) {
	i, ok := placeOf(s.items, s.index, item)
	if !ok {
		return
	}
	s.items = slices.Delete(slices.Clone(s.items), i, i+1) // a new array: a list in hand stays whole (list)
	if s.index != nil {
		delete(s.index, item)
		for j := i; j < len(s.items); j++ {
			s.index[s.items[j]] = j
		}
	}
}

// list is the members. The slice is shared: remove makes a new array and add writes past its length, so a caller looping over one
// keeps what it was given, and callers never write to it.
func (s *orderedSet[T]) list() []T { return s.items[:len(s.items):len(s.items)] }

// orderedMap is a map that keeps the order its keys were added in. Its lookups go through slots, an open-addressing table (linear
// probing, at most half full): an instance's variables are looked up many times a frame, and a Go map's lookup hashed and loaded more.
type orderedMap[K ~int | ~uint64, V any] struct {
	keys  []K
	slots []mapSlot[K, V] // a power of two of them, none while empty
	// listed is what list gave last, nil after any change. The next call builds a new slice, so a caller still ranging
	// over the old one is safe. Lists are read many times a frame and change rarely.
	listed []V
	byKey  []V // the values in the order of their keys (keyOrder), dropped as listed is
}

type mapSlot[K ~int | ~uint64, V any] struct {
	used  bool
	key   K
	value V
}

func (m *orderedMap[K, V]) home(key K) int {
	return int(uint64(key)*0x9E3779B97F4A7C15>>32) & (len(m.slots) - 1)
}

// slot is the key's slot, or the empty one where it would go.
func (m *orderedMap[K, V]) slot(key K) *mapSlot[K, V] {
	mask := len(m.slots) - 1
	for i := m.home(key); ; i = (i + 1) & mask {
		if s := &m.slots[i]; !s.used || s.key == key {
			return s
		}
	}
}

func (m *orderedMap[K, V]) get(key K) (V, bool) {
	if len(m.keys) == 0 {
		var none V
		return none, false
	}
	s := m.slot(key)
	return s.value, s.used
}

func (m *orderedMap[K, V]) set(key K, value V) {
	if 2*(len(m.keys)+1) > len(m.slots) {
		old := m.slots
		m.slots = make([]mapSlot[K, V], max(8, 2*len(old)))
		for _, s := range old {
			if s.used {
				*m.slot(s.key) = s
			}
		}
	}
	s := m.slot(key)
	if !s.used {
		s.used, s.key = true, key
		m.keys = append(m.keys, key)
	}
	s.value = value
	m.listed, m.byKey = nil, nil
}

func (m *orderedMap[K, V]) delete(key K) {
	if len(m.keys) == 0 {
		return
	}
	mask := len(m.slots) - 1
	i := m.home(key)
	for m.slots[i].used && m.slots[i].key != key {
		i = (i + 1) & mask
	}
	if !m.slots[i].used {
		return
	}
	// the hole moves on while a later slot of the run probed past it (its home is no nearer to it than the hole)
	for j := (i + 1) & mask; m.slots[j].used; j = (j + 1) & mask {
		if (j-m.home(m.slots[j].key))&mask >= (j-i)&mask {
			m.slots[i], i = m.slots[j], j
		}
	}
	m.slots[i] = mapSlot[K, V]{}
	m.listed, m.byKey = nil, nil
	for i, k := range m.keys {
		if k == key {
			m.keys = append(m.keys[:i], m.keys[i+1:]...)
			break
		}
	}
}

// keyOrder is list in the order of the keys by compare; kept as list's is.
func (m *orderedMap[K, V]) keyOrder(compare func(a, b K) int) []V {
	if m.byKey == nil && len(m.keys) > 0 {
		keys := slices.Clone(m.keys)
		slices.SortFunc(keys, compare)
		out := make([]V, 0, len(keys))
		for _, k := range keys {
			v, _ := m.get(k)
			out = append(out, v)
		}
		m.byKey = out
	}
	return m.byKey[:len(m.byKey):len(m.byKey)]
}

// list is the values in the order of their keys. The slice is shared until the next change: callers only read it, and
// its capacity ends at its length, so an append copies.
func (m *orderedMap[K, V]) list() []V {
	if m.listed == nil && len(m.keys) > 0 {
		out := make([]V, 0, len(m.keys))
		for _, k := range m.keys {
			v, _ := m.get(k)
			out = append(out, v)
		}
		m.listed = out
	}
	return m.listed[:len(m.listed):len(m.listed)]
}
