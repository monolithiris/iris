// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"slices"
	"sync/atomic"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Event kinds.
const (
	StateOp = 0 // begin, finish or abort a state
	Timer   = 1
	Check   = 2
	Entry   = 3
	// SetVar is a queued variable write: the variable takes the event's value when the event runs, not when it was queued
	// (the client's kind 4: 0x1B8D150 stamps it with the component's clock +0x1E0 and queues it; the drain 0x1B91690, case
	// 0x1B91916, applies it through 0x1BA50C0; 0x1B8DE30 runs one that is due in the past at the clock of the next stop).
	SetVar  = 4
	Button  = 8
	Changed = 9
	Message = 10
)

// State operations of a StateOp event.
const (
	Begin  = 0
	Finish = 1
	Abort  = 2
)

// NoButton is the button of no edge.
const NoButton = 171

// eventsPerTime is how many events one instance may queue at one time: the client stops an instance that queues more.
const eventsPerTime = 1000

// Plug fields the runtime follows.
const (
	abortPlug      = "m_abortPlug"
	subgraphStates = "m_subgraphStateIndices"
	setVarClass    = "STUStatescriptActionSetVar"
)

// Params are the parameters a game message or a CycleIndex candidate gives the expressions that run under it: by
// identifier, and optionally one value that answers every identifier.
type Params struct {
	ByID        map[int]expr.Value
	HasWildcard bool
	Wildcard    expr.Value
	// Instigator is the instigator the message carries (the client's message +0x9c): stock builds one message object
	// (0x1ba7970) with the parameters, the sender and the instigator, and gives that object to every target (0x905f80,
	// 0x9064b0), so it travels with the parameters through every world and host. HasInstigator: the sender set it.
	Instigator    uint32
	HasInstigator bool
}

// ByIDOK is the value of one parameter and whether the message carries it, null included. The wildcard does not count.
func (p *Params) ByIDOK(id int) (expr.Value, bool) {
	if p == nil {
		return nil, false
	}
	v, ok := p.ByID[id]
	return v, ok
}

func (p *Params) get(id int) (expr.Value, bool) {
	if p == nil {
		return nil, false
	}
	if v, ok := p.ByID[id]; ok {
		return v, true
	}
	if p.HasWildcard {
		return p.Wildcard, true
	}
	return nil, false
}

// EntityParam is the parameter by which an expression that is evaluated once per entity of a list reads that entity. A
// TrackTargets state's search does so per candidate: the client's scan 0xcae3b0 puts a provider on the stack at 0xcaf510
// that answers 0x5C (vtable 0x2658aa0, getter 0x1b8d870) and takes it off at 0xcaf685. ModifyHealth evaluates its
// package for its target the same way; it has no client class, so its number is a HYPOTHESIS.
const EntityParam = 92

// CandidateParam and SenderParam are the parameters of a message entry's filter: the entity under test and the sender,
// in practice the same one. The client's 0x1b932f0 answers 9 (id 0x0A40000000000009) before the message's own.
const (
	CandidateParam = 8
	SenderParam    = 9
)

// WithParam gives the expressions evaluated from now on one parameter, until end is called.
func (i *Instance) WithParam(id int, value expr.Value) (end func()) {
	i.Params = append(i.Params, &Params{ByID: map[int]expr.Value{id: value}})
	return func() { i.Params = i.Params[:len(i.Params)-1] }
}

// Delivery is a game message (or a PlayScript launch) on its way to a node: the message GUID, its parameters, the
// sender entity and, when it carries one, the instigator.
type Delivery struct {
	Message       uint64
	Params        *Params
	Sender        uint32
	Instigator    uint32
	HasInstigator bool
	// Held says this is the delivery of a held message (Component.HoldMessage): a state takes it only while a source is
	// still there.
	Held bool
	// Filtered says the receiving entry's filter admitted it at the delivery (Instance.filterAtDelivery): not tested again.
	Filtered bool
	// From is the state that holds the message, the zero key for a hold of the host itself.
	From SourceKey
	// Priority and Above are the level and the flag of the sending state's m_priority, 0 and false without one.
	Priority float64
	Above    bool
	// Order is the source's order key (bestSource), the same for as long as the state is on.
	Order uint64
}

// SourceKey names a state that holds a message on an entity.
type SourceKey struct {
	Entity   uint32
	Instance int
	Node     int
}

// SourceOf is the key of a state as a source.
func SourceOf(s *State) SourceKey {
	return SourceKey{Entity: s.Inst.Comp.Entity, Instance: s.Inst.ID, Node: s.Node.Pos}
}

// sourceOrder counts the sources raised (SourceOrderAt).
var sourceOrder atomic.Uint64

// SourceOrderAt is the order key of a source that a state of a component at frame frame holds first. The client keys a source
// with the sending component's frame at the state's first send (0xd4c3e0 +0x10 from 0x1b71860 = component +464, which
// ss_comp_set_frame 0x1b8e650 writes) and its place among that frame's adds (+0x14, the store's counter). The frames are each
// component's own: a player's body counts its client's command frames, which run ahead of the frames the client has of
// another entity. So at the same moment the body's source has the higher key, and the other entity's source wins (Brigitte's
// self heal, 0x8AA: the client takes the ally bot as the sender, 2026-11-21 matrix rows 1248 n98 and Baptiste 1932 n86).
func SourceOrderAt(frame int) uint64 {
	return uint64(max(frame, 0))&0x7FFFFFFF<<32 | sourceOrder.Add(1)&0xFFFFFFFF
}

// bestSource is the source a receiver takes, false when there is none (the client's EntityListener_FindBest 0xd9ad40).
// The higher priority wins. At equal priority a set flag beats a clear one whatever the order keys are (0xd9aea2,
// 0xd9aea7). At equal flags the lower key wins with the flag clear and the higher with it set (0xd9aeac to 0xd9aeb8). So
// where no source has a priority the oldest sender wins.
func bestSource(list []Delivery) (Delivery, bool) {
	best := -1
	for i := range list {
		if best < 0 || betterSource(list[i], list[best]) {
			best = i
		}
	}
	if best < 0 {
		return Delivery{}, false
	}
	return list[best], true
}

// SourcesByRank is a copy of the sources, the best first (betterSource): the order an entry joins their parameters in
// (nodes.bindSources, m_paramBehavior 1 and 2). MEASURED (live 2026-11-21, Brigitte's 0x1248 n99 and Baptiste's 0x1932, message
// 0x8AA): the client's joined #40 started with the ally bot (the better key), not with the hero whose source came first. The
// server's arrival order gave about 60 rows a run; this order gives 0 for Brigitte and 1 for Baptiste. INFERRED: the client's
// list is in best-first order, because the add 0xd9a770 appends but keeps one list per post kind (its key: entity, kind,
// message), and the kinds it reads were not followed.
func SourcesByRank(list []Delivery) []Delivery {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b Delivery) int {
		switch {
		case betterSource(a, b):
			return -1
		case betterSource(b, a):
			return 1
		}
		return 0
	})
	return out
}

// betterSource reports whether d beats best (bestSource).
func betterSource(d, best Delivery) bool {
	if d.Priority != best.Priority {
		return d.Priority > best.Priority
	}
	if d.Above != best.Above {
		return d.Above
	}
	return (d.Order < best.Order) != d.Above
}

// sourceIndex is the place of a sender's source in the list, -1 for none.
func sourceIndex(list []Delivery, from SourceKey) int {
	return slices.IndexFunc(list, func(d Delivery) bool { return d.From == from })
}

// Event is something that happens to an instance at a time.
type Event struct {
	Time    int
	Seq     int
	Kind    int
	State   *State
	Op      int
	Param   int
	Node    *graph.Node // an Entry, or a message entry
	Button  int
	Pressed bool
	Message *Delivery
	// Target and Value are a SetVar's variable and the value it takes.
	Target    expr.VarRef
	Value     expr.Value
	Transient bool // never in an owner frame's event list: a re-check at now, or a timer the class keeps to itself
	// Server marks a finish that is the server's to send (RequestServerFinish): the client's class does not finish the state itself.
	Server bool
	// Told says the event came from outside RunFrame or follows from one that did (told.go): a message from elsewhere (the
	// client, the match, another entity), a watcher after a write by the match, a changed source of a held message, and all
	// that is posted while a told event runs. Not told are the Entries an instance's start queues and the messages the
	// component's own graphs send it in a frame, unless what sent them was told.
	Told bool
}
