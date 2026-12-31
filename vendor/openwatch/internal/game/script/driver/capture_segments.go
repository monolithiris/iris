// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"fmt"
	"os"
	"slices"
	"sync/atomic"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// snapCheck (OW_SNAP_CHECK=on) builds every capture's segments anew and panics where a kept one differs: the proof that
// what the counts say did not change did not.
var snapCheck = os.Getenv("OW_SNAP_CHECK") == "on"

// varSegment is what a capture put of an instance's variables, kept for the next capture while nothing it read changed: no
// variable set, linked or made (runtime.Instance.Changes), the same owner. A linked variable reads its linked state's output, which
// changes with no write: the segment keeps the others, and the linked ones are read every time (the count says when the set of
// them changes).
type varSegment struct {
	changes      uint64
	owner        uint32
	ownerWritten bool
	// for the entity's: what its rules read (ServerOnlyIn, NotSent: caches refreshed when the instances change)
	structure  uint64
	entitySent bool
	serverOnly int
	linked     []*runtime.Var
	entries    Table[VarKey, SnapVar] // the variables with no link
	stamp      uint64                 // this fill's, unique (Snapshot.VarRuns)
}

// stamps numbers the segment fills of every match (they run on several goroutines).
var stamps atomic.Uint64

// newVarSegment keeps the instance's variables with no link of entries, their run, in room when there is one (the segment it replaces:
// a snapshot copies the entries it puts, so nothing else holds them), else in a new segment.
func newVarSegment(inst *runtime.Instance, entries Table[VarKey, SnapVar], room *varSegment) *varSegment {
	seg := fillVarSegment(room, inst.Vars(), entries)
	seg.changes, seg.owner, seg.ownerWritten = inst.Changes(), inst.Owner, inst.OwnerWritten()
	return seg
}

// fillVarSegment empties room (nil, or in check mode where the old one is compared after: a new one) and puts the linked variables
// of vars and the entries of the others in it.
func fillVarSegment(room *varSegment, vars []*runtime.Var, entries Table[VarKey, SnapVar]) *varSegment {
	if room == nil || snapCheck {
		room = &varSegment{}
	}
	linked, kept := room.linked[:0], room.entries[:0]
	*room = varSegment{}
	for _, v := range vars {
		if len(v.Links) > 0 {
			linked = append(linked, v)
		}
	}
	for _, e := range entries {
		if !slices.ContainsFunc(linked, func(v *runtime.Var) bool { return v.ID == e.Key[1] }) {
			putVar(&kept, e.Key, &e.Value)
		}
	}
	room.linked, room.entries, room.stamp = linked, kept, stamps.Add(1)
	return room
}

// holds reports whether the segment is still what a capture would put, the linked variables apart.
func (s *varSegment) holds(inst *runtime.Instance) bool {
	return s != nil && s.changes == inst.Changes() && s.owner == inst.Owner && s.ownerWritten == inst.OwnerWritten()
}

// check panics when the kept variables differ from a fresh capture's (all, the instance's whole run).
func (s *varSegment) check(inst *runtime.Instance, all Table[VarKey, SnapVar]) {
	fresh := newVarSegment(inst, all, nil).entries
	same := len(fresh) == len(s.entries)
	for i := 0; same && i < len(fresh); i++ {
		a, b := s.entries[i], fresh[i]
		same = a.Key == b.Key && expr.Same(a.Value.Value, b.Value.Value) && len(a.Value.Bindings) == 0 && len(b.Value.Bindings) == 0
	}
	if !same {
		panic(fmt.Sprintf("OW_SNAP_CHECK: instance %d (graph %04X) kept variables %v, a fresh capture puts %v", inst.ID, inst.Graph.Index, s.entries, fresh))
	}
}

// captureCache is what a capture keeps of an instance (runtime.Instance.CaptureCache).
type captureCache struct {
	parent *[2]int // InstanceInfo.Parent
	proxy  *codecs.IndexProxy
	made   []int // ownersMadeVars of the instance's graph, which never changes
	vars   *varSegment
	states *stateSegment

	memo         varMemo
	sites        statescript.Sites // the graph's, which never change, nor do its keptIn lists
	outputs, own map[int]bool
}

// varMemo is what the last capture put of each variable of a list (the entity's or an instance's, by id), for the captures whose
// segment does not hold: a variable that did not change since (runtime.Var.Version) and has no link puts what it put then, while the
// list is the same (no variable made) and so is what else the puts read (rules: what the segment's holds compares). A variable with a
// link reads its linked state's output, and one whose put reads more than itself is not kept (known false): both are put anew.
type varMemo struct {
	vars  []*runtime.Var // the list the slots go with: the same array while no variable was made
	rules [3]uint64
	slots []memoSlot
}

type memoSlot struct {
	v       *runtime.Var // the variable the slot answers for: a list's slot can be given another (same array, written in place)
	version uint64
	known   bool // the slot answers for the variable at version
	put     bool // the put added an entry, of value
	value   expr.Value
}

// take readies the slots for vars under rules: they are kept when both are those of the last capture, else emptied.
func (m *varMemo) take(vars []*runtime.Var, rules [3]uint64) {
	if len(vars) > 0 && len(vars) == len(m.vars) && &vars[0] == &m.vars[0] && rules == m.rules {
		return
	}
	m.vars, m.rules = vars, rules
	m.slots = slices.Grow(m.slots[:0], len(vars))[:len(vars)]
	clear(m.slots)
}

// reuse puts what slot i holds for v when it answers for v as it is now, and reports whether it did (never in check mode: note
// compares the slot with the put there).
func (m *varMemo) reuse(snap *Snapshot, owner, i int, v *runtime.Var) bool {
	slot := &m.slots[i]
	if snapCheck || !slot.answers(v) {
		return false
	}
	if slot.put {
		PutVar(&snap.Vars, VarKey{owner, v.ID}, &SnapVar{Value: slot.value})
	}
	return true
}

func (slot *memoSlot) answers(v *runtime.Var) bool {
	return slot.known && slot.v == v && slot.version == v.Version() && len(v.Links) == 0
}

// note keeps in slot i what the put of v added to the snapshot past from; known says the put read v alone. In check mode a slot
// that answered for v panics when it differs.
func (m *varMemo) note(snap *Snapshot, from, i int, v *runtime.Var, known bool) {
	slot := &m.slots[i]
	put := snap.Vars.Len() > from
	var value expr.Value
	if put {
		value = snap.Vars.flat[from].Value.Value
	}
	if snapCheck && slot.answers(v) && (put != slot.put || !expr.Same(value, slot.value)) {
		panic(fmt.Sprintf("OW_SNAP_CHECK: variable %d of instance %d kept put %v %v, a fresh capture puts %v %v", v.ID, v.Instance, slot.put, slot.value, put, value))
	}
	*slot = memoSlot{v: v, version: v.Version(), known: known && len(v.Links) == 0, put: put, value: value}
}

func ruleWord(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// stateSegment is the states a capture sent of an instance, in order, with their families: while none went on or off or
// counted again (runtime.Instance.StateChanges), a capture sends the same ones, their payloads
// read again. A polled switch is sent only while every native it read is trusted: one that read a new native is looked at again.
type stateSegment struct {
	changes uint64
	states  []sentState
	// polled are those of states that are polled switches, the ones holds looks at: a capture asks holds twice of each instance
	// (fillWaitingPrereqs, then its own loop), and the walk of every sent state for them was 0.44 s of a 60 s fight bench's two runs
	polled []*runtime.State
	// waits is true when a state was kept back because a prerequisite variable had no value (prereqsHeld). Then a
	// change to a variable (runtime.Instance.Changes, varChanges when captured) makes the capture look again.
	waits      bool
	varChanges uint64
}

type sentState struct {
	state  *runtime.State
	family string
}

func (s *stateSegment) holds(inst *runtime.Instance) bool {
	if s == nil || s.changes != inst.StateChanges || s.waits && s.varChanges != inst.Changes() {
		return false
	}
	for _, state := range s.polled {
		if len(state.Natives) != state.TrustedNatives {
			return false
		}
	}
	return true
}

func (s *stateSegment) check(inst *runtime.Instance, fresh *stateSegment) {
	same := len(s.states) == len(fresh.states)
	for i := 0; same && i < len(s.states); i++ {
		same = s.states[i] == fresh.states[i]
	}
	if !same {
		panic(fmt.Sprintf("OW_SNAP_CHECK: instance %d (graph %04X) kept %d sent states, a fresh capture sends %d", inst.ID, inst.Graph.Index, len(s.states), len(fresh.states)))
	}
}

// newEntitySegment is newVarSegment for the entity's own variables, entries their run.
func newEntitySegment(b *BodyScript, entries Table[VarKey, SnapVar], room *varSegment) *varSegment {
	seg := entityVarSegment(b.Comp, entries, room)
	seg.entitySent, seg.serverOnly = b.entitySent, len(b.serverOnly)
	return seg
}

// entityVarSegment keeps the component's entity variables with no link of entries, their run.
func entityVarSegment(comp *runtime.Component, entries Table[VarKey, SnapVar], room *varSegment) *varSegment {
	seg := fillVarSegment(room, comp.EntityVars(), entries)
	seg.changes, seg.structure = comp.EntityChanges(), comp.Structure
	return seg
}

func (s *varSegment) holdsEntity(b *BodyScript) bool {
	return s != nil && s.changes == b.Comp.EntityChanges() && s.structure == b.Comp.Structure && s.entitySent == b.entitySent &&
		s.serverOnly == len(b.serverOnly)
}

// checkAgainst panics when the kept variables differ from fresh ones.
func (s *varSegment) checkAgainst(fresh *varSegment, what string) {
	same := len(fresh.entries) == len(s.entries)
	for i := 0; same && i < len(fresh.entries); i++ {
		a, b := s.entries[i], fresh.entries[i]
		same = a.Key == b.Key && expr.Same(a.Value.Value, b.Value.Value) && len(a.Value.Bindings) == 0 && len(b.Value.Bindings) == 0
	}
	if !same {
		panic(fmt.Sprintf("OW_SNAP_CHECK: %s kept variables %v, a fresh capture puts %v", what, s.entries, fresh.entries))
	}
}

// VarSegment is varSegment for another snapshot of the instance's variables (observers' remote one), which reads them by the same
// rules a capture does: what it put stays while the instance's change count and owner hold, its linked variables apart.
type VarSegment struct{ seg *varSegment }

// KeepVars keeps what a snapshot put of the instance's variables, entries its sorted run.
// old is the segment it replaces (or the zero one), whose room it reuses.
func KeepVars(inst *runtime.Instance, entries Table[VarKey, SnapVar], old VarSegment) VarSegment {
	return VarSegment{newVarSegment(inst, entries, old.seg)}
}

// Holds reports whether the kept variables are still what the snapshot would put, the linked ones apart.
func (s VarSegment) Holds(inst *runtime.Instance) bool { return s.seg.holds(inst) }

// Entries are the kept variables with no link; Linked the ones to read again.
func (s VarSegment) Entries() Table[VarKey, SnapVar] { return s.seg.entries }
func (s VarSegment) Linked() []*runtime.Var          { return s.seg.linked }

// Check panics when the kept variables differ from a fresh snapshot's run (OW_SNAP_CHECK).
func (s VarSegment) Check(inst *runtime.Instance, all Table[VarKey, SnapVar]) { s.seg.check(inst, all) }

// KeepEntityVars keeps what a snapshot put of the component's entity variables, entries their sorted run, for a snapshot whose
// rules read only the instances (their graphs' lists) and notSent, whether a NotSent rule is applied: what it put stays while the
// entity's change count and the instances hold, the linked variables apart.
func KeepEntityVars(comp *runtime.Component, entries Table[VarKey, SnapVar], notSent bool, old VarSegment) VarSegment {
	seg := entityVarSegment(comp, entries, old.seg)
	seg.entitySent = notSent
	return VarSegment{seg}
}

// HoldsEntity is Holds for a segment KeepEntityVars made.
func (s VarSegment) HoldsEntity(comp *runtime.Component, notSent bool) bool {
	return s.seg != nil && s.seg.changes == comp.EntityChanges() && s.seg.structure == comp.Structure && s.seg.entitySent == notSent
}

// CheckEntity is Check for a segment KeepEntityVars made.
func (s VarSegment) CheckEntity(comp *runtime.Component, all Table[VarKey, SnapVar]) {
	s.seg.checkAgainst(entityVarSegment(comp, all, nil), "a remote snapshot's entity")
}

// StampRun records in the snapshot that the owner's run is the segment's entries, when that is all it holds (no linked variables).
func (s VarSegment) StampRun(snap *Snapshot, owner int) { snap.stampRun(owner, s.seg) }

// KeepStamp gives the segment the stamp of old, which a check found to hold the same entries (check mode, where every capture
// makes its segments anew: so the snapshots' runs share stamps there too, and WalkVars' steps over them are checked).
func (s VarSegment) KeepStamp(old VarSegment) {
	if s.seg != nil && old.seg != nil {
		s.seg.stamp = old.seg.stamp
	}
}

// SortVarRuns is Snapshot.sortVarRuns, for a snapshot made elsewhere.
func SortVarRuns(snap *Snapshot) { snap.sortVarRuns() }

// SnapCheck is whether OW_SNAP_CHECK is on.
func SnapCheck() bool { return snapCheck }
