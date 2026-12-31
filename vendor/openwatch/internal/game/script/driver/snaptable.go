// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"iter"
	"slices"
	"sort"
	"unsafe"

	"openwatch/internal/game/script/expr"
)

// SnapTable is a Snapshot's variables or states. It is a Table, or, in a snapshot a mirror settled (TableOfRuns), the
// table's runs of one owner (Key[0]) each, in key order, which settled snapshots share where an owner's run stayed the
// same: nothing writes a run once settled, so a run is copied only where it changed. Edit makes it one Table again.
type SnapTable[K ~[2]int, V any] struct {
	flat Table[K, V]
	runs []Table[K, V] // when not nil: the table is these runs in a row, and flat is nil
	n    int           // the runs' entries
}

// TableOf is the SnapTable of a Table, which it holds as it is.
func TableOf[K ~[2]int, V any](t Table[K, V]) SnapTable[K, V] { return SnapTable[K, V]{flat: t} }

// TableOfRuns is the SnapTable of runs that are a sorted table in a row, each of one owner and not empty.
func TableOfRuns[K ~[2]int, V any](runs []Table[K, V]) SnapTable[K, V] {
	n := 0
	for _, r := range runs {
		n += len(r)
	}
	if runs == nil {
		runs = []Table[K, V]{}
	}
	return SnapTable[K, V]{runs: runs, n: n}
}

// Len is the number of entries.
func (s SnapTable[K, V]) Len() int {
	if s.runs != nil {
		return s.n
	}
	return len(s.flat)
}

// Flat is the entries as one Table: the table itself, or a copy of the runs in a row, which the caller may keep.
func (s SnapTable[K, V]) Flat() Table[K, V] {
	if s.runs == nil {
		return s.flat
	}
	out := make(Table[K, V], 0, s.n)
	for _, r := range s.runs {
		out = append(out, r...)
	}
	return out
}

// Runs are the table's runs when it is held as runs (TableOfRuns), nil when it is one Table.
func (s SnapTable[K, V]) Runs() []Table[K, V] { return s.runs }

// Edit is the table as one Table to write: a table held as runs is first copied into one.
func (s *SnapTable[K, V]) Edit() *Table[K, V] {
	if s.runs != nil {
		s.flat, s.runs, s.n = s.Flat(), nil, 0
	}
	return &s.flat
}

// All are the entries in key order, each the table's own, which the caller does not write.
func (s SnapTable[K, V]) All() iter.Seq[*Entry[K, V]] {
	return func(yield func(*Entry[K, V]) bool) {
		if s.runs == nil {
			for i := range s.flat {
				if !yield(&s.flat[i]) {
					return
				}
			}
			return
		}
		for _, r := range s.runs {
			for i := range r {
				if !yield(&r[i]) {
					return
				}
			}
		}
	}
}

// Get is the key's value, and whether the table has it.
func (s SnapTable[K, V]) Get(k K) (V, bool) {
	if s.runs == nil {
		return s.flat.Get(k)
	}
	// the last run whose first key is not after k
	i := sort.Search(len(s.runs), func(i int) bool { return comparePair([2]int(s.runs[i][0].Key), [2]int(k)) > 0 }) - 1
	if i < 0 {
		var zero V
		return zero, false
	}
	return s.runs[i].Get(k)
}

// Set gives the key the value (Table.Set). In a table held as runs a key it has changes in a copy of its run alone, as other
// snapshots may share the run and the list of runs.
func (s *SnapTable[K, V]) Set(k K, v V) {
	if s.runs != nil {
		i := sort.Search(len(s.runs), func(i int) bool { return comparePair([2]int(s.runs[i][0].Key), [2]int(k)) > 0 }) - 1
		if i >= 0 {
			if at, ok := s.runs[i].find(k); ok {
				s.runs = slices.Clone(s.runs)
				s.runs[i] = slices.Clone(s.runs[i])
				s.runs[i][at].Value = v
				return
			}
		}
	}
	s.Edit().Set(k, v)
}

// Put adds a key the table does not have (Table.Put); Sort must follow before the table is read.
func (s *SnapTable[K, V]) Put(k K, v V) { s.Edit().Put(k, v) }

// PutState is Put of a state, which writes only what differs from the entry a past filling of the table's room left at the place,
// most often the same state's: a pointer written while the garbage collector marks costs about 0.1 us (the old and the new object
// are marked), and one body's states are put for its owner at every command.
func PutState(s *SnapTable[StateKey, StateInfo], k StateKey, class string, active bool, payload, join []PayloadItem) {
	t := s.Edit()
	n := len(*t)
	if n == cap(*t) {
		*t = append(*t, Entry[StateKey, StateInfo]{k, StateInfo{Class: class, Active: active, Payload: payload, Join: join}})
		return
	}
	*t = (*t)[:n+1]
	e := &(*t)[n]
	e.Key, e.Value.Active = k, active
	if e.Value.Class != class {
		e.Value.Class = class
	}
	if !sameList(e.Value.Payload, payload) {
		e.Value.Payload = payload
	}
	if !sameList(e.Value.Join, join) {
		e.Value.Join = join
	}
}

// PutVar is Put of a variable, which writes only what differs from the entry at the place (PutState).
func PutVar(s *SnapTable[VarKey, SnapVar], k VarKey, v *SnapVar) { putVar(s.Edit(), k, v) }

func putVar(t *Table[VarKey, SnapVar], k VarKey, v *SnapVar) {
	n := len(*t)
	if n == cap(*t) {
		t.Put(k, *v)
		return
	}
	*t = (*t)[:n+1]
	setVar(&(*t)[n], k, v)
}

func setVar(e *Entry[VarKey, SnapVar], k VarKey, v *SnapVar) {
	e.Key = k
	if !sameBits(e.Value.Value, v.Value) {
		e.Value.Value = v.Value
	}
	if !sameList(e.Value.Bindings, v.Bindings) {
		e.Value.Bindings = v.Bindings
	}
}

// AppendVars puts the entries, a kept segment's, last in the table, as PutVar does each.
func AppendVars(t *Table[VarKey, SnapVar], entries Table[VarKey, SnapVar]) {
	n := len(*t)
	*t = slices.Grow(*t, len(entries))[:n+len(entries)]
	for i := range entries {
		setVar(&(*t)[n+i], entries[i].Key, &entries[i].Value)
	}
}

// sameList reports whether the two are one list, of one block.
func sameList[T any](a, b []T) bool {
	if len(a) != len(b) || cap(a) != cap(b) || (a == nil) != (b == nil) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

// sameBits reports whether the two are one value in memory: of one type and, when it is not held in place, one block.
func sameBits(a, b expr.Value) bool {
	return *(*[2]uintptr)(unsafe.Pointer(&a)) == *(*[2]uintptr)(unsafe.Pointer(&b))
}

// Delete takes the key out.
func (s *SnapTable[K, V]) Delete(k K) { s.Edit().Delete(k) }

// Sort puts a table filled with Put in key order (Table.Sort); runs are in order already.
func (s SnapTable[K, V]) Sort() {
	if s.runs == nil {
		s.flat.Sort()
	}
}

// Same reports whether the two are one table: the same block of entries, or the same list of runs (a table two settled
// snapshots share); two empty tables are one, however each is held.
func (s SnapTable[K, V]) Same(o SnapTable[K, V]) bool {
	if s.Len() != o.Len() {
		return false
	}
	if s.Len() == 0 {
		return true
	}
	if (s.runs == nil) != (o.runs == nil) {
		return false
	}
	if s.runs != nil {
		return len(s.runs) == len(o.runs) && (len(s.runs) == 0 || &s.runs[0] == &o.runs[0])
	}
	return len(s.flat) == 0 || &s.flat[0] == &o.flat[0]
}

// Find is the block of the table that holds k or would (the table, or the run of k's owner and its neighbours' place), k's
// place in it, and whether k is there.
func (s SnapTable[K, V]) Find(k K) (Table[K, V], int, bool) {
	if s.runs == nil {
		i, ok := s.flat.find(k)
		return s.flat, i, ok
	}
	i := sort.Search(len(s.runs), func(i int) bool { return comparePair([2]int(s.runs[i][0].Key), [2]int(k)) > 0 }) - 1
	if i < 0 {
		return nil, 0, false
	}
	at, ok := s.runs[i].find(k)
	return s.runs[i], at, ok
}

// Cursor walks a table's entries in key order, for walking two tables side by side.
type Cursor[K ~[2]int, V any] struct {
	cur  Table[K, V] // the block the cursor is in: the table, or a run
	rest []Table[K, V]
	i    int
}

// Cursor is a cursor at the table's first entry.
func (s SnapTable[K, V]) Cursor() Cursor[K, V] {
	if s.runs == nil {
		return Cursor[K, V]{cur: s.flat}
	}
	c := Cursor[K, V]{rest: s.runs}
	c.load()
	return c
}

// CursorAt is a cursor at k's place: at k, or at the first key after it when the table does not have k.
func (s SnapTable[K, V]) CursorAt(k K) Cursor[K, V] {
	if s.runs == nil {
		i, _ := s.flat.find(k)
		return Cursor[K, V]{cur: s.flat, i: i}
	}
	i := max(sort.Search(len(s.runs), func(i int) bool { return comparePair([2]int(s.runs[i][0].Key), [2]int(k)) > 0 })-1, 0)
	if i >= len(s.runs) {
		return Cursor[K, V]{}
	}
	at, _ := s.runs[i].find(k)
	c := Cursor[K, V]{cur: s.runs[i], rest: s.runs[i+1:], i: at}
	c.load()
	return c
}

// load moves past the end of a block to the next block that has entries.
func (c *Cursor[K, V]) load() {
	for c.i >= len(c.cur) && len(c.rest) > 0 {
		c.cur, c.rest, c.i = c.rest[0], c.rest[1:], 0
	}
}

// Done reports whether the cursor is past the last entry.
func (c *Cursor[K, V]) Done() bool { return c.i >= len(c.cur) }

// At is the entry at the cursor, the table's own, which the caller does not write.
func (c *Cursor[K, V]) At() *Entry[K, V] { return &c.cur[c.i] }

// Next moves the cursor to the next entry.
func (c *Cursor[K, V]) Next() {
	c.i++
	if c.i >= len(c.cur) {
		c.load()
	}
}

// ownerRunEnd is the end in the cursor's block of the owner's run that starts at the cursor.
func (c *Cursor[K, V]) ownerRunEnd() int {
	owner, i := c.cur[c.i].Key[0], c.i
	for i < len(c.cur) && c.cur[i].Key[0] == owner {
		i++
	}
	return i
}

// skipOwner moves the cursor past every entry of the owner it is at, in however many blocks they are.
func (c *Cursor[K, V]) skipOwner() {
	for owner := c.cur[c.i].Key[0]; !c.Done() && c.cur[c.i].Key[0] == owner; {
		c.skipTo(c.ownerRunEnd())
	}
}

// ownerRun is what skipOwner steps over, in one block.
func (c Cursor[K, V]) ownerRun() Table[K, V] {
	var run Table[K, V]
	for owner := c.cur[c.i].Key[0]; !c.Done() && c.cur[c.i].Key[0] == owner; {
		end := c.ownerRunEnd()
		run = append(run, c.cur[c.i:end]...)
		c.skipTo(end)
	}
	return run
}

// ownerRunStarts reports whether the cursor is at the first entry of its owner's run.
func (c *Cursor[K, V]) ownerRunStarts() bool {
	return c.i == 0 || c.cur[c.i-1].Key[0] != c.cur[c.i].Key[0]
}

// skipTo moves the cursor to end in its block.
func (c *Cursor[K, V]) skipTo(end int) {
	c.i = end
	if c.i >= len(c.cur) {
		c.load()
	}
}

// WalkTables is Walk of two SnapTables.
func WalkTables[K ~[2]int, V any](a, b SnapTable[K, V], f func(k K, av, bv *V)) {
	ca, cb := a.Cursor(), b.Cursor()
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
			switch c := comparePair([2]int(x.Key), [2]int(y.Key)); {
			case c == 0:
				f(x.Key, &x.Value, &y.Value)
				ca.Next()
				cb.Next()
			case c < 0:
				f(x.Key, &x.Value, nil)
				ca.Next()
			default:
				f(y.Key, nil, &y.Value)
				cb.Next()
			}
		}
	}
}

// SkipShared moves c and o past the block both are at the start of when it is one block of entries (a run two settled
// snapshots share), and reports whether it did. Such a run holds only what equals itself (Replica.settle shares only
// identical runs), so a walk that looks for differences finds none in it.
func (c *Cursor[K, V]) SkipShared(o *Cursor[K, V]) bool {
	if c.i != 0 || o.i != 0 || len(c.cur) == 0 || len(c.cur) != len(o.cur) || &c.cur[0] != &o.cur[0] {
		return false
	}
	c.skipTo(len(c.cur))
	o.skipTo(len(o.cur))
	return true
}
