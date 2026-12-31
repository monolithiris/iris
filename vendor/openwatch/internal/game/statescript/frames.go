// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/graph"
)

// Owner frames of a body the server runs (package script).
//
// verified in client behavior:
// - A delta (first != 0) lists only what changed: instances (w_u16 index steps; a bit "gone", else a bit "full
// descriptor follows"), the entity variables, and per listed instance a mask over its m_syncVars entries plus an
// id list, then a mask over all its m_states: a LogicalButton / WeaponVolley /
// Effect state gets X then StAc and its payload, every other state A and its payload when A = 1. Then, in an
// owner frame, the event lists (EIns), "more" and the frame's events.
// - Masks: up to 8 entries as plain bits, else one bit per group of 8 entries and the groups that
// have a bit set.
// - A variable is a tagged value and its bindings: the states whose output the variable takes while
// they are active (the client's Stack entries), each with its instance, state index (the bound instance's
// m_statesBitCount bits), output slot and its priority.

// StateWire is a state in a frame: its class, whether it is on and its payload.
type StateWire struct {
	Class   string
	Active  bool
	Payload Payload
}

// EventWire is a pending event of an instance.
type EventWire struct {
	Time   int  // absolute ms
	State  int  // m_states index
	Finish bool // a finish request, else a timer
	Param  int  // 1 for a plain timer
}

// VarWire is a variable in a frame: a value (see WriteValue) and its bindings. Remote is an H = 0 frame's.
type VarWire struct {
	Value    any
	Bindings []Binding
	Remote   bool
}

// InstanceWire is one instance in a body frame. In a delta only what changed is set; HasEvents false leaves the
// client's queue of that instance alone, true replaces its networked events with Events.
type InstanceWire struct {
	ID         int
	Graph      *graph.Graph
	Parent     *[2]int
	Owner      uint32 // the header's owner: 0 for the entity's own
	IndexProxy *codecs.IndexProxy
	Descriptor bool
	Gone       bool
	Vars       map[int]VarWire
	States     map[int]StateWire
	Events     []EventWire
	HasEvents  bool
	// FrameEnd is the end of the frame the entity's component last ran, in its clock (16 * (frame + 1)), for the times an H = 0
	// payload gives relative to it (a timed chase's last, remoteFields); 0 when not known, and then none is sent.
	FrameEnd int
}

// WirePool keeps the instance wires of a frame for the next: a frame names most of an entity's instances, and each wire was two maps
// made anew. Reset takes back every wire it gave, so none may outlive its frame.
type WirePool struct {
	wires    []*InstanceWire
	used     int
	payloads []Payload
	given    int
}

// Reset makes the wires and payloads given so far free again.
func (p *WirePool) Reset() { p.used, p.given = 0, 0 }

// Clear is Reset of a pool that is put away: it holds nothing of the frame.
func (p *WirePool) Clear() {
	for _, w := range p.wires[:p.used] {
		clear(w.Vars)
		clear(w.States)
		*w = InstanceWire{Vars: w.Vars, States: w.States}
	}
	for _, payload := range p.payloads[:p.given] {
		clear(payload)
	}
	p.Reset()
}

// Payload is an empty payload from the pool. Nothing keeps a payload past the frame written from it.
func (p *WirePool) Payload() Payload {
	if p.given == len(p.payloads) {
		p.payloads = append(p.payloads, Payload{})
	}
	payload := p.payloads[p.given]
	p.given++
	clear(payload)
	return payload
}

// New is NewInstanceWire from the pool.
func (p *WirePool) New(id int, g *graph.Graph, parent *[2]int) *InstanceWire {
	if p.used == len(p.wires) {
		p.wires = append(p.wires, NewInstanceWire(0, nil, nil))
	}
	w := p.wires[p.used]
	p.used++
	vars, states := w.Vars, w.States
	clear(vars)
	clear(states)
	*w = InstanceWire{ID: id, Graph: g, Parent: parent, Vars: vars, States: states}
	return w
}

// NewInstanceWire is an instance with nothing set.
func NewInstanceWire(id int, g *graph.Graph, parent *[2]int) *InstanceWire {
	return &InstanceWire{ID: id, Graph: g, Parent: parent, Vars: map[int]VarWire{}, States: map[int]StateWire{}}
}

// Listed reports whether the instance has anything to say in a delta.
func (i *InstanceWire) Listed() bool {
	return i.Gone || i.Descriptor || len(i.Vars) > 0 || len(i.States) > 0
}

// Graphs gives the graph of every instance of an entity (a binding names the bound instance's state with that graph's
// width).
type Graphs map[int]*graph.Graph

func (g Graphs) ownerPlace(instance, state int) (index, width int, ok bool) {
	found, ok := g[instance]
	if !ok {
		return 0, 0, false
	}
	return state, found.StatesBits(), true
}

func (g Graphs) remotePlace(instance, state int) (index, width int, ok bool) {
	found, ok := g[instance]
	if !ok {
		return 0, 0, false
	}
	for i, node := range found.RemoteNodes {
		if node.State == state {
			return i, found.RemoteBits(), true
		}
	}
	return 0, 0, false
}

func writeVar(out *bits.Writer, v VarWire, own int, graphs Graphs) error {
	if err := WriteValue(out, v.Value); err != nil {
		return err
	}
	if v.Remote {
		return WriteBindings(out, v.Bindings, own, graphs.remotePlace)
	}
	return WriteBindings(out, v.Bindings, own, graphs.ownerPlace)
}

func writeInstanceDescriptor(out *bits.Writer, item *InstanceWire) {
	writeDescriptor(out, item.Graph.Index, item.Owner, item.Parent, item.IndexProxy)
}

func writeEntityVars(out *bits.Writer, variables map[int]VarWire, graphs Graphs) error {
	if len(variables) == 0 {
		out.Bit(false)
		return nil
	}
	out.Bit(true)
	for _, id := range sortedKeys(variables) {
		if id == 0 {
			return errf("entity variable 0: the list ends with id 0")
		}
		out.VarB(uint64(id))
		if err := writeVar(out, variables[id], 0, graphs); err != nil {
			return err
		}
	}
	out.VarB(0)
	return nil
}

// syncSlots is m_syncVars entry -> var id for the instance variables this frame sends through the list.
func syncSlots(item *InstanceWire) map[int]int {
	if len(item.Vars) == 0 {
		return nil
	}
	slots := map[int]int{}
	taken := map[int]bool{}
	for _, entry := range item.Graph.SyncVars {
		_, has := item.Vars[entry.Var]
		if entry.Var != graph.NoVar && entry.Scope == 0 && has && !taken[entry.Var] {
			slots[entry.Index] = entry.Var
			taken[entry.Var] = true
		}
	}
	return slots
}

func slotted(slots map[int]int, id int) bool {
	for _, v := range slots {
		if v == id {
			return true
		}
	}
	return false
}

// slotsOf is syncSlots as a list by entry index (graph.NoVar where none) in room, with the count of indexes taken; ok is false
// when an entry's index is outside the list, which only the map form holds.
func slotsOf(item *InstanceWire, room []int) (slots []int, count int, ok bool) {
	n := len(item.Graph.SyncVars)
	slots = room[:0]
	for range n {
		slots = append(slots, graph.NoVar)
	}
	if len(item.Vars) == 0 {
		return slots, 0, true
	}
	var takenRoom [16]int
	taken := takenRoom[:0] // a variable once taken stays so, even where a later entry of its index took the slot (as the map's)
	for _, entry := range item.Graph.SyncVars {
		if entry.Var == graph.NoVar || entry.Scope != 0 || slices.Contains(taken, entry.Var) {
			continue
		}
		if _, has := item.Vars[entry.Var]; !has {
			continue
		}
		if entry.Index < 0 || entry.Index >= n {
			return nil, 0, false
		}
		if slots[entry.Index] == graph.NoVar {
			count++
		}
		slots[entry.Index] = entry.Var
		taken = append(taken, entry.Var)
	}
	return slots, count, true
}

// writeInstanceVars writes the per-instance variables: the m_syncVars entries (a presence bit per instance entry with
// an id in a full frame, a mask over the whole list in a delta), then the other ids.
func writeInstanceVars(out *bits.Writer, item *InstanceWire, graphs Graphs, presenceOnly bool) error {
	var room [256]int // 128 was too few for some graphs of a fight: 3 KB a tick (MEASURED 2026-12-28)
	if slots, count, ok := slotsOf(item, room[:]); ok {
		return writeInstanceVarsBy(out, item, graphs, presenceOnly, slots, count)
	}
	return writeInstanceVarsMap(out, item, graphs, presenceOnly)
}

// writeInstanceVarsMap is writeInstanceVars by syncSlots' map, which holds any index.
func writeInstanceVarsMap(out *bits.Writer, item *InstanceWire, graphs Graphs, presenceOnly bool) error {
	slots := syncSlots(item)
	if presenceOnly {
		for _, entry := range item.Graph.PresenceVars() {
			present := false
			if v, ok := slots[entry.Index]; ok && v == entry.Var {
				present = true
			}
			out.Bit(present)
			if present {
				if err := writeVar(out, item.Vars[entry.Var], item.ID, graphs); err != nil {
					return err
				}
			}
		}
	} else {
		var chosen map[int]bool
		if len(slots) > 0 {
			chosen = make(map[int]bool, len(slots))
			for index := range slots {
				chosen[index] = true
			}
		}
		WriteMask(out, len(item.Graph.SyncVars), chosen)
		for _, index := range sortedKeys(slots) {
			if err := writeVar(out, item.Vars[slots[index]], item.ID, graphs); err != nil {
				return err
			}
		}
	}
	var extra []int
	for id := range item.Vars {
		if !slotted(slots, id) {
			extra = append(extra, id)
		}
	}
	sort.Ints(extra)
	if len(extra) == 0 {
		out.Bit(false)
		return out.Err()
	}
	out.Bit(true)
	for _, id := range extra {
		if id == 0 {
			return errf("instance %d variable 0: the list ends with id 0", item.ID)
		}
		out.VarB(uint64(id))
		if err := writeVar(out, item.Vars[id], item.ID, graphs); err != nil {
			return err
		}
	}
	out.VarB(0)
	return out.Err()
}

// writeInstanceVarsBy is writeInstanceVars with the slots as slotsOf's list: the same bits, with no maps made.
func writeInstanceVarsBy(out *bits.Writer, item *InstanceWire, graphs Graphs, presenceOnly bool, slots []int, count int) error {
	if presenceOnly {
		for _, entry := range item.Graph.PresenceVars() {
			present := entry.Index >= 0 && entry.Index < len(slots) && slots[entry.Index] == entry.Var && entry.Var != graph.NoVar
			out.Bit(present)
			if present {
				if err := writeVar(out, item.Vars[entry.Var], item.ID, graphs); err != nil {
					return err
				}
			}
		}
	} else {
		var setRoom [256]bool
		set := setRoom[:0]
		for _, v := range slots {
			set = append(set, v != graph.NoVar)
		}
		writeMaskOf(out, set, count)
		for _, v := range slots {
			if v != graph.NoVar {
				if err := writeVar(out, item.Vars[v], item.ID, graphs); err != nil {
					return err
				}
			}
		}
	}
	var extraRoom [32]int
	extra := extraRoom[:0]
	for id := range item.Vars {
		if id == graph.NoVar || !slices.Contains(slots, id) { // an empty slot holds NoVar, which names no variable
			extra = append(extra, id)
		}
	}
	slices.Sort(extra)
	if len(extra) == 0 {
		out.Bit(false)
		return out.Err()
	}
	out.Bit(true)
	for _, id := range extra {
		if id == 0 {
			return errf("instance %d variable 0: the list ends with id 0", item.ID)
		}
		out.VarB(uint64(id))
		if err := writeVar(out, item.Vars[id], item.ID, graphs); err != nil {
			return err
		}
	}
	out.VarB(0)
	return out.Err()
}

func (e *Encoder) writeInstanceStates(out *bits.Writer, item *InstanceWire, frameTime, frameMS int) error {
	nodes := item.Graph.States
	if len(item.States) == 0 {
		WriteMask(out, len(nodes), nil)
		return out.Err()
	}
	var room [256]bool
	var set []bool
	if len(nodes) <= len(room) {
		set = room[:len(nodes)]
	} else {
		set = make([]bool, len(nodes))
	}
	chosen := 0
	for index := range item.States {
		if index < len(set) {
			set[index] = true
			chosen++
		}
	}
	writeMaskOf(out, set, chosen)
	// in index order: the mask's, then any index past the graph's states (sorted, they come last), which is an error
	for index, on := range set {
		if !on {
			continue
		}
		if err := e.writeState(out, item, index, nodes[index], item.States[index], frameTime, frameMS); err != nil {
			return err
		}
	}
	if chosen < len(item.States) {
		for _, index := range sortedKeys(item.States) {
			if index >= len(set) {
				return errf("instance %d st%d is not a networked state", item.ID, index)
			}
		}
	}
	return out.Err()
}

// writeState is one state of writeInstanceStates. The family and STEC flag come from the node's class number when the wire's class
// is the node's (FamilyOfNode, STECOfNode: the same tables by number), else from the class's name.
func (e *Encoder) writeState(out *bits.Writer, item *InstanceWire, index int, node *graph.Node, state StateWire, frameTime, frameMS int) error {
	if node == nil || node.ClientOnly || node.ServerOnly {
		return errf("instance %d st%d is not a networked state", item.ID, index)
	}
	var stec bool
	var family string
	if node.Class == state.Class {
		stec, family = e.STECOfNode(node), e.FamilyOfNode(node)
	} else {
		stec, family = e.Codecs.IsSTEC(state.Class), e.Family(state.Class)
	}
	if stec {
		out.Bit(true) // X
		out.Bit(state.Active)
		return e.writePayloadOf(out, family, state.Class, state.Payload, frameTime, frameMS)
	}
	out.Bit(state.Active)
	if state.Active {
		return e.writePayloadOf(out, family, state.Class, state.Payload, frameTime, frameMS)
	}
	return nil
}

// WriteEvents is one instance's owner event list: 2-bit codes, times from 16 * CmFD on, each the step
// from the one before.
func WriteEvents(out *bits.Writer, events []EventWire, frameTime, statesBits int) {
	last := frameTime
	byTime := func(a, b EventWire) int { return cmp.Compare(a.Time, b.Time) }
	if !slices.IsSortedFunc(events, byTime) {
		events = slices.Clone(events)
		slices.SortStableFunc(events, byTime)
	}
	for _, event := range events {
		switch {
		case event.Finish:
			out.Bits(2, 2)
		case event.Param == 1:
			out.Bits(0, 2)
		default:
			out.Bits(1, 2)
			out.Bit(event.Param == 0)
			if event.Param != 0 {
				out.WU16(uint64(event.Param))
			}
		}
		out.Bits(uint64(event.State), statesBits)
		delta := event.Time - last
		out.Bit(delta == 0)
		if delta != 0 {
			out.Bit(delta > 0)
			out.VarB(uint64(abs(delta)))
		}
		last = event.Time
	}
	out.Bits(3, 2)
}

// sortedWires are the instances in instance order: the list itself when it is, as most callers' are.
func sortedWires(instances []*InstanceWire) []*InstanceWire {
	byID := func(a, b *InstanceWire) int { return cmp.Compare(a.ID, b.ID) }
	if slices.IsSortedFunc(instances, byID) {
		return instances
	}
	out := slices.Clone(instances)
	slices.SortStableFunc(out, byID)
	return out
}

// deltaWriters are writers for the delta frames given back (FreeFrame) and for OwnerDelta's body, which is copied into the frame:
// written anew each time they grew from nothing in every frame of every body.
var deltaWriters = sync.Pool{New: func() any { return new(bits.Writer) }}

func deltaWriter() *bits.Writer {
	w := deltaWriters.Get().(*bits.Writer)
	w.Reset()
	return w
}

// FreeFrame gives back a frame OwnerDelta or RemoteDeltaRM made, for a later one: nothing may hold it any more. nil is none.
func FreeFrame(frame *bits.Writer) {
	if frame != nil {
		deltaWriters.Put(frame)
	}
}

// writeDeltaInstanceList lists the instances a delta names: each by its id step, gone or with its descriptor.
func writeDeltaInstanceList(body *bits.Writer, ordered []*InstanceWire) {
	last := 0
	for _, item := range ordered {
		if !item.Listed() {
			continue
		}
		body.WU16(uint64(item.ID - last))
		last = item.ID
		body.Bit(item.Gone)
		if !item.Gone {
			body.Bit(item.Descriptor)
			if item.Descriptor {
				writeInstanceDescriptor(body, item)
			}
		}
	}
	body.WU16(0)
}

// writeDeltaEvents writes the event lists of the instances that have one.
func writeDeltaEvents(body *bits.Writer, ordered []*InstanceWire, frameTime int) {
	listed := func(item *InstanceWire) bool { return item.HasEvents && !item.Gone }
	some := slices.ContainsFunc(ordered, listed)
	body.Bit(some)
	if some {
		last := 0
		for _, item := range ordered {
			if !listed(item) {
				continue
			}
			writeSignedU16(body, item.ID-last)
			last = item.ID
			WriteEvents(body, item.Events, frameTime, item.Graph.StatesBits())
		}
		writeSignedU16(body, 0)
	}
}

// OwnerDelta is an owner (H = 1) delta frame of a body. graphs maps every instance id of the entity to its graph.
func (e *Encoder) OwnerDelta(cmfd int, correction bool, instances []*InstanceWire, entityVars map[int]VarWire, graphs Graphs, frameMS int, rm []RM) (*bits.Writer, error) {
	if cmfd < 1 {
		return nil, ErrStale
	}
	frameTime := cmfd * frameMS
	body := deltaWriter()
	defer FreeFrame(body)
	ordered := sortedWires(instances)
	writeDeltaInstanceList(body, ordered)
	if err := writeEntityVars(body, entityVars, graphs); err != nil {
		return nil, err
	}
	for _, item := range ordered {
		if item.Listed() && !item.Gone {
			if err := writeInstanceVars(body, item, graphs, false); err != nil {
				return nil, err
			}
			if err := e.writeInstanceStates(body, item, frameTime, frameMS); err != nil {
				return nil, err
			}
		}
	}
	writeDeltaEvents(body, ordered, frameTime)
	out := deltaWriter()
	out.Reserve(body.Len() + 256)
	out.Bit(false) // lead
	out.Bit(true)  // H
	out.Bit(correction)
	out.VarB(uint64(cmfd))
	out.VarB(uint64(body.Len())) // LBSS: the body up to the "more" bit
	out.Append(body)
	out.Bit(false) // no more sub-frames
	if err := writeOwnerRM(out, rm, graphs); err != nil {
		return nil, err
	}
	return out, out.Err()
}

// writeOwnerRM writes an owner record's last block: the RM items of the effects the server ran for the owner, as
// writeRM, but each naming its node by the node's index in m_nodesBitCount bits: the RM reader reads a
// local record's node so (graph +0x16C) and a remote one's by its m_remoteSyncNodes place (+0x174). The index is the
// node's place in m_nodes (graph.Node.RID), not in m_items (Pos): another server's frames, whose hit sounds a player
// heard, name 0x1C7's body-hit sound (uid 470) 100, its RID; its Pos is 120.
func writeOwnerRM(out *bits.Writer, rm []RM, graphs Graphs) error {
	out.Bit(false) // no frame group
	for _, item := range rm {
		g := graphs[item.Instance]
		if g == nil {
			return fmt.Errorf("statescript: owner RM for instance %d, which has no graph", item.Instance)
		}
		width := g.NodesBits()
		if width < 63 && item.Node.RID >= 1<<width {
			return fmt.Errorf("statescript: node %d does not fit %d bits", item.Node.RID, width)
		}
		var id bits.Writer
		id.WU16(uint64(item.Instance))
		out.Bit(true)  // an item
		out.Bit(false) // small
		out.Bits(uint64(8+1+id.Len()+width), 8)
		out.Bit(true) // the instance follows
		out.WU16(uint64(item.Instance))
		out.Bits(uint64(item.Node.RID), width)
	}
	out.Bit(false) // no more items
	return out.Err()
}

// BodyFullFrame is a plain (H = 0) full frame of a body: every instance with its descriptor and variables, and every
// remote-synced state off (X = 0). The client rebinds the instances it built itself (same index, graph, no parent),
// makes the others, and destroys the network instances the frame does not list.
func BodyFullFrame(instances []*InstanceWire, entityVars map[int]VarWire, graphs Graphs) (*bits.Writer, error) {
	if err := checkWireParents(instances); err != nil {
		return nil, err
	}
	out := &bits.Writer{}
	out.Bit(false) // lead
	out.Bit(false) // H
	last := 0
	ordered := sortedWires(instances)
	for _, item := range ordered {
		out.WU16(uint64(item.ID - last))
		last = item.ID
		writeInstanceDescriptor(out, item)
	}
	out.WU16(0)
	if err := writeEntityVars(out, entityVars, graphs); err != nil {
		return nil, err
	}
	for _, item := range ordered {
		if err := writeInstanceVars(out, item, graphs, true); err != nil {
			return nil, err
		}
		for range item.Graph.RemoteStates() {
			out.Bit(false) // X = 0: off
		}
	}
	out.Bits(0, 2) // no frame events
	return out, out.Err()
}

// Plain (H = 0) frames with states: what every other client gets of an entity (observers, the Biotic Field entity in
// projectiles).
//
// verified in client behavior: an H = 0 frame walks the graph's m_remoteSyncNodes. In a full
// frame each state that costs bits (a networked state) has X: 0 aborts it, 1 then A (an StEC class: Y, then StAc) and,
// when on, its payload with H = 0 and full = 1. A delta has a mask over the whole raw list and per set bit A (StEC: X,
// then StAc) and the payload with full = 0. After a full frame the client aborts every active state of the instance
// that is neither remote-synced nor client-only. Payloads: the codec table's layouts with H = 0 (codecs.Write).

// writeRemoteState is one remote-synced state: in a full frame X, then Y for an StEC class (off goes as X = 0); in a
// delta X for an StEC class; then StAc (StEC) or A and the payload. state nil: the state is off.
func (e *Encoder) writeRemoteState(out *bits.Writer, state *StateWire, full bool, frameEnd int) error {
	stec := state != nil && e.Codecs.IsSTEC(state.Class)
	if full {
		// An StEC state that is off goes as X = 0 too (s91). A full frame goes to a client that has none of the body's history
		// (a viewer that came, a reel's first frame), whose state holds counter 0, and a client starts a state again for a
		// counter it has not played, so an off
		// volley sent with its counter replayed the body's last shot there: Reaper's, Cassidy's and Hanzo's one-shot volleys
		// begin and end in one tick and are only ever told that way. The next begin's counter is not 0 and goes in a delta.
		if state == nil || !state.Active {
			out.Bit(false) // X = 0: off
			return nil
		}
		out.Bit(true) // X
		if stec {
			out.Bit(true) // Y
		}
	} else if stec {
		out.Bit(true) // X
	}
	if stec {
		out.Bit(state.Active) // StAc
		return e.writeRemotePayload(out, state.Class, state.Payload, full, frameEnd)
	}
	out.Bit(state.Active) // A
	if state.Active {
		return e.writeRemotePayload(out, state.Class, state.Payload, full, frameEnd)
	}
	return nil
}

// RemoteFullFrame is a plain (H = 0) full frame with the remote-synced states that are on (item.States by m_states
// index): every instance with its descriptor and variables, then per instance its states in m_remoteSyncNodes order.
// The client rebinds its own instances, makes the others and destroys the network instances the frame does not list.
func (e *Encoder) RemoteFullFrame(instances []*InstanceWire, entityVars map[int]VarWire, graphs Graphs) (*bits.Writer, error) {
	if err := checkWireParents(instances); err != nil {
		return nil, err
	}
	out := &bits.Writer{}
	out.Bit(false) // lead
	out.Bit(false) // H
	last := 0
	ordered := sortedWires(instances)
	for _, item := range ordered {
		out.WU16(uint64(item.ID - last))
		last = item.ID
		writeInstanceDescriptor(out, item)
	}
	out.WU16(0)
	if err := writeEntityVars(out, entityVars, graphs); err != nil {
		return nil, err
	}
	for _, item := range ordered {
		if err := writeInstanceVars(out, item, graphs, true); err != nil {
			return nil, err
		}
		for _, node := range item.Graph.RemoteStates() {
			var state *StateWire
			if s, ok := item.States[node.State]; ok {
				state = &s
			}
			if err := e.writeRemoteState(out, state, true, item.FrameEnd); err != nil {
				return nil, err
			}
		}
	}
	out.Bits(0, 2) // no frame events
	return out, out.Err()
}

// RemoteDelta is a plain (H = 0) delta: the instances that changed, the variables, and per listed instance a mask over
// its raw m_remoteSyncNodes list with the states that changed (item.States by m_states index).
func (e *Encoder) RemoteDelta(instances []*InstanceWire, entityVars map[int]VarWire, graphs Graphs) (*bits.Writer, error) {
	return e.RemoteDeltaRM(instances, entityVars, graphs, nil)
}

// RM is "run the action of this node": an item of a record's last block. A remote record names the node by its place in
// the graph's m_remoteSyncNodes, so the node must be one of those (the client looks the node up and runs its
// presentation hook, which for a Play effect creates the effect: CODE, its remote branch reads the index in
// the graph's +0x174 bits and maps it through the list at +0xF0, then calls the node's vt+0x50).
type RM struct {
	Instance int
	Node     *graph.Node
	// Frame, when not 0, is the chunk the item first went in: writeRM puts it in that chunk's frame group, which the client
	// runs only while the group's frame is above the last chunk it applied (CODE compares it at with
	// the sync's +0x908, which raises to the record's last chunk only after the record is read), so an item a later
	// chunk carries again (the client may have missed the first) plays once. 0: a loose item, run whenever it is read. After
	// commit 01b2eea7.
	Frame int
}

// RemoteDeltaRM is RemoteDelta with the RM items of the effects that played: loose items, one per (instance, node).
func (e *Encoder) RemoteDeltaRM(instances []*InstanceWire, entityVars map[int]VarWire, graphs Graphs, rm []RM) (*bits.Writer, error) {
	out := deltaWriter()
	out.Bit(false) // lead
	out.Bit(false) // H
	ordered := sortedWires(instances)
	last := 0
	for _, item := range ordered {
		if !item.Listed() {
			continue
		}
		out.WU16(uint64(item.ID - last))
		last = item.ID
		out.Bit(item.Gone)
		if !item.Gone {
			out.Bit(item.Descriptor)
			if item.Descriptor {
				writeInstanceDescriptor(out, item)
			}
		}
	}
	out.WU16(0)
	if err := writeEntityVars(out, entityVars, graphs); err != nil {
		return nil, err
	}
	for _, item := range ordered {
		if !item.Listed() || item.Gone {
			continue
		}
		if err := writeInstanceVars(out, item, graphs, false); err != nil {
			return nil, err
		}
		nodes := item.Graph.RemoteNodes
		if len(item.States) == 0 {
			WriteMask(out, len(nodes), nil)
			continue
		}
		// RemoteStates are the nodes that are networked states, in the nodes' order
		var room [256]bool
		set, chosen := room[:0], 0
		if len(nodes) > len(room) {
			set = make([]bool, 0, len(nodes))
		}
		remote := item.Graph.RemoteStates()
		for _, node := range nodes {
			on := false
			if node != nil && len(remote) > 0 && remote[0] == node {
				remote = remote[1:]
				_, on = item.States[node.State]
			}
			if on {
				chosen++
			}
			set = append(set, on)
		}
		writeMaskOf(out, set, chosen)
		for index, on := range set {
			if on {
				state := item.States[nodes[index].State]
				if err := e.writeRemoteState(out, &state, false, item.FrameEnd); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := writeRM(out, rm, graphs); err != nil {
		return nil, err
	}
	return out, out.Err()
}

// writeRM writes the record's last block: the frame groups, each a 1 bit, its frame (WU32,
// read by), the size in bits of its items,
// the items and a 0 bit; a 0 bit; then the loose items and a 0 bit. An item is a 1 bit, a small item's 8-bit length counted
// from the length field itself, a 1 bit (the instance follows), the instance and the node's place in m_remoteSyncNodes in
// the graph's width. The items with a Frame go in the group of that frame, in rising frame order; the others are loose.
// Nothing to run is two zero bits. After commit 01b2eea7.
func writeRM(out *bits.Writer, rm []RM, graphs Graphs) error {
	var frames []int
	groups := map[int][]RM{}
	var loose []RM
	for _, item := range rm {
		if item.Frame == 0 {
			loose = append(loose, item)
			continue
		}
		if _, ok := groups[item.Frame]; !ok {
			frames = append(frames, item.Frame)
		}
		groups[item.Frame] = append(groups[item.Frame], item)
	}
	slices.Sort(frames)
	for _, frame := range frames {
		var items bits.Writer
		if err := writeRMItems(&items, groups[frame], graphs); err != nil {
			return err
		}
		out.Bit(true) // a frame group
		out.WU32(uint64(frame))
		out.VarB(uint64(items.Len()))
		out.Append(&items)
		out.Bit(false) // the group ends
	}
	out.Bit(false) // no more frame groups
	if err := writeRMItems(out, loose, graphs); err != nil {
		return err
	}
	out.Bit(false) // no more items
	return out.Err()
}

// writeRMItems writes items, each led by its 1 bit (no closing bit).
func writeRMItems(out *bits.Writer, rm []RM, graphs Graphs) error {
	for _, item := range rm {
		g := graphs[item.Instance]
		if g == nil {
			return fmt.Errorf("statescript: RM for instance %d, which has no graph", item.Instance)
		}
		index := slices.Index(g.RemoteNodes, item.Node)
		if index < 0 {
			return fmt.Errorf("statescript: RM for a node of graph %04X that is not remote-synced", g.Index)
		}
		width := g.RemoteBits()
		if width < 63 && index >= 1<<width {
			return fmt.Errorf("statescript: remote-sync index %d does not fit %d bits", index, width)
		}
		var id bits.Writer
		id.WU16(uint64(item.Instance))
		out.Bit(true)  // an item
		out.Bit(false) // small
		out.Bits(uint64(8+1+id.Len()+width), 8)
		out.Bit(true) // the instance follows
		out.WU16(uint64(item.Instance))
		out.Bits(uint64(index), width)
	}
	return out.Err()
}
