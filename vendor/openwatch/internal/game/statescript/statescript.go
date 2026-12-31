// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package statescript writes statescript on ch1: frames that put graph instances on an entity and set their states
// and variables. The client runs the graphs; the server says which instances exist and what is on.
//
// Read in the client (the chunk reader client routine, the frame client routine):
//   - A chunk is `w_u32 first | w_var span | bit part`, for a part also `w_u16 number | bit last`, then `w_var size` (in bits) and
//     the payload. First 0 marks a full frame. A chunk too long for one datagram goes in parts (Parts, parts.go).
//     The client keeps the highest last (first + span) it applied and drops chunks at or below it, so an unchanged
//     chunk can be sent again safely.
//   - The payload starts `bit lead | bit H`; with H (an owner frame): `bit C | w_var CmFD`, and in a delta also
//     `w_var LBSS` (the body's length). An owner frame is skipped unless its CmFD is larger than the last one
//     (unsigned, so 0 never applies).
//   - A full frame lists the instances (w_u16 index steps, each with a descriptor: 16 bits graph, bit other entity,
//     bit flag, bit parent -> w_var parent instance and w_var parent STATE index, bit references), then the entity's
//     variables, then per instance its variables, one bit per state, and in an owner frame its event list; then the
//     frame's event list. It destroys the network instances it does not list and first clears the variables the
//     network set, so every full frame carries everything.
//   - In an owner frame the states are the graph's m_states minus the client-only and server-only ones. A SubScript
//     state that is on carries its child's instance id (w_u16) and a bit.
//   - Instances the server makes never run their own Entry nodes (only client-only ones run), so the server sends
//     what those would have done: the states that are on and the variables.
package statescript

import (
	"errors"
	"fmt"
	"math"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
)

// Graph is a graph as a frame needs to know it.
type Graph struct {
	Index       int // the 01B graph's 16-bit index
	OwnerStates int // state bits in an owner frame
	SyncVars    int // per-instance variable presence bits
	NodeBits    int // the width of a node index in an event (m_nodesBitCount)
	StateBits   int // the width of an authored state index in a variable binding (m_statesBitCount)
}

// The graphs the server puts on entities by hand (the counts were tested live).
var (
	// Controller is the player's controller in the Practice Range mode.
	Controller = Graph{Index: 0x13C1, OwnerStates: 43, SyncVars: 12}
	// PvPController is the controller of both teams in the PvP modes.
	PvPController = Graph{Index: 0x0C90, OwnerStates: 118, SyncVars: 29}
	// HUD is 13C1's weapon and ability HUD (0C90 starts its own).
	HUD = Graph{Index: 0x20E4, OwnerStates: 1}
	// HeroSelectHost hosts the hero select screen.
	HeroSelectHost = Graph{Index: 0x288A, OwnerStates: 6}
	// HeroSelect presents the hero select screen 008C.05A.
	HeroSelect = Graph{Index: 0x288B, OwnerStates: 30, SyncVars: 4}
	// TeamEntry is client-only: it posts its entity to the local player's team list.
	TeamEntry = Graph{Index: 0x288D}
	// MissionController is the Archives missions' team controller (the mode record's m_controllerScript 0xF44): it plays
	// PvPController in its state 2 (counts from the graph's own data: OwnerSlot, PresenceVars).
	MissionController = Graph{Index: 0x0F44, OwnerStates: 19, SyncVars: 3}
	// SkipVote is the mission controller's movie skip panel: 0xF44 state 6 plays 0x1194 (counts from the graph's own data:
	// 12 owner states, 7 presence variables). Round 47.
	SkipVote = Graph{Index: 0x1194, OwnerStates: 12, SyncVars: 7, StateBits: 5}
	// LineupCamera is 288A's state 8 graph 0x297B: while the hero select is open it holds 0xA31 to everyone, which starts the
	// staged camera 0x14A0 (its AnimatedCamera) of a map that has one.
	LineupCamera = Graph{Index: 0x297B, OwnerStates: 6}
)

// Value is a tagged value of a variable the frame writers take.
type Value interface{ Write(out *bits.Writer) }

// Bool is a bool value.
type Bool bool

// Write writes the tag and the bit.
func (v Bool) Write(out *bits.Writer) {
	out.Bits(0, 4)
	out.Bit(bool(v))
}

// Int is a 32-bit integer value.
type Int int

// Write writes the tag and the 32 bits.
func (v Int) Write(out *bits.Writer) {
	out.Bits(4, 4)
	out.Bits(uint64(uint32(v)), 32)
}

// Float is a float32 value.
type Float float64

// Write writes the tag and the float32 bits.
func (v Float) Write(out *bits.Writer) {
	out.Bits(8, 4)
	out.Bits(uint64(f32bits(float64(v))), 32)
}

// Asset is an id value (client value type 4): an asset GUID (a hero, for example) or any other id word, such as an
// Enumeration's word (expr.EnumerationWord).
type Asset uint64

// Write writes the tag and the id in the client's reader's form (tag 9 -> 0xd57a20 type 4, case 0xd57a87): a GUID
// form bit 1, its 16 type bits and, when they are not 0, the low 32 bits; an id that form cannot carry (no type bits,
// or bits 32..47 set) goes in the full form: bit 0 and the 64 bits as 0xd530e0 reads them (MaskedID).
func (v Asset) Write(out *bits.Writer) {
	out.Bits(9, 4)
	id := uint64(v)
	if id != 0 && (id>>48 == 0 || id>>32&0xFFFF != 0) {
		out.Bit(false)
		MaskedID(out, id)
		return
	}
	out.Bit(true)
	out.Bits(id>>48, 16)
	if id>>48 != 0 {
		out.VarB(id & 0xFFFFFFFF)
	}
}

// MaskedID writes a 64-bit id as the client's 0xd530e0 reads it with 64 bits: an 8-bit mask of the bytes present
// (bit i = byte i, low byte first), then each present byte's 8 bits, low byte first. Zero bytes are left out.
func MaskedID(out *bits.Writer, id uint64) {
	var mask uint64
	for i := 0; i < 8; i++ {
		if id>>(8*i)&0xFF != 0 {
			mask |= 1 << i
		}
	}
	out.Bits(mask, 8)
	for i := 0; i < 8; i++ {
		if mask>>i&1 != 0 {
			out.Bits(id>>(8*i)&0xFF, 8)
		}
	}
}

// Entity is an entity id value.
type Entity uint32

// Write writes the tag and the id.
func (v Entity) Write(out *bits.Writer) {
	out.Bits(13, 4)
	out.Bit(true)
	out.Bits(uint64(v), 32)
}

// Entities is an array of entity ids, every element tagged (WriteValue's array form).
type Entities []uint32

// Write writes the array.
func (v Entities) Write(out *bits.Writer) {
	items := make(expr.Array, len(v))
	for i, id := range v {
		items[i] = expr.Entity{ID: id}
	}
	_ = WriteValue(out, items) // only entities: no error
}

// Bools is an array of bools, every element tagged (WriteValue's array form).
type Bools []bool

// Write writes the array.
func (v Bools) Write(out *bits.Writer) {
	items := make(expr.Array, len(v))
	for i, b := range v {
		items[i] = b
	}
	_ = WriteValue(out, items) // only bools: no error
}

func f32bits(v float64) uint32 { return math.Float32bits(float32(v)) }

// WriteVariable writes a variable: its value and no bindings.
func WriteVariable(out *bits.Writer, value Value) {
	value.Write(out)
	out.Bit(false) // no bindings
}

// Subscript is the payload of a SubScript state that is on: its child instance.
func Subscript(child int) *bits.Writer {
	out := &bits.Writer{}
	out.WU16(uint64(child))
	out.Bit(false)
	return out
}

// Event is an owner-frame event: "this node ran" (read in the client at 0xA0BA30). Code 0 and 2 carry the node only,
// 1 an optional value (a variable-width u16) before it; Node is the m_nodes index (rid).
type Event struct {
	Code     int
	Node     int
	Value    int
	HasValue bool
}

// Variable is a variable id and its value, in the order a frame writes them.
type Variable struct {
	ID    int
	Value Value
}

// Instance is an instance of an owner full frame (the controller, the hero select).
type Instance struct {
	Index    int
	Graph    Graph
	Parent   *[2]int // (parent instance, the parent graph's state index)
	Presence map[int]Value
	// PresenceBindings are bindings on presence variables to states of this instance.
	PresenceBindings map[int][]Binding
	Extra            []Variable
	// Active are the owner state bits that are on; a payload is written after its bit when it is not nil.
	Active map[int]*bits.Writer
	Events []Event // owner frames only, after the states
}

// writeDescriptor writes an instance's header: its graph, its owner when it is another entity's (0: the client binds the
// entity's own, SsRepl_ReadInstanceHeader), its parent and its proxy reference.
func writeDescriptor(out *bits.Writer, graph int, owner uint32, parent *[2]int, proxy *codecs.IndexProxy) {
	out.Bits(uint64(graph), 16)
	out.Bit(owner != 0)
	if owner != 0 {
		out.EntityID(owner)
	}
	out.Bit(false) // flag
	if parent == nil {
		out.Bit(false)
	} else {
		out.Bit(true)
		out.VarB(uint64(parent[0]))
		out.VarB(uint64(parent[1]))
	}
	codecs.WriteIndexProxy(out, proxy)
}

func writeVariables(out *bits.Writer, variables []Variable) {
	for _, v := range variables {
		out.VarB(uint64(v.ID))
		WriteVariable(out, v.Value)
	}
	out.VarB(0)
}

// ErrStale is the error of a CmFD of 0, which the client always drops.
var ErrStale = errors.New("statescript: CmFD 0 is always stale")

// OwnerFullFrame is an owner (H=1) full frame. cmfd must be larger than any CmFD sent to this entity before.
func OwnerFullFrame(cmfd int, instances []Instance, entityVars []Variable) (*bits.Writer, error) {
	if cmfd < 1 {
		return nil, ErrStale
	}
	if err := checkOwnerParents(instances); err != nil {
		return nil, err
	}
	out := &bits.Writer{}
	out.Bit(false) // lead
	out.Bit(true)  // H
	out.Bit(false) // C
	out.VarB(uint64(cmfd))
	sorted := sortedInstances(instances)
	last := 0
	for _, instance := range sorted {
		out.WU16(uint64(instance.Index - last))
		last = instance.Index
		writeDescriptor(out, instance.Graph.Index, 0, instance.Parent, nil)
	}
	out.WU16(0)
	if len(entityVars) > 0 {
		out.Bit(true)
		writeVariables(out, entityVars)
	} else {
		out.Bit(false)
	}
	for _, instance := range sorted {
		if err := writeInstanceBody(out, instance); err != nil {
			return nil, err
		}
	}
	out.Bits(0, 2) // the frame's event lists: none
	return out, out.Err()
}

// writeInstanceBody writes an instance's variables, its owner state bits and its events in an owner full frame.
func writeInstanceBody(out *bits.Writer, instance Instance) error {
	for bit := 0; bit < instance.Graph.SyncVars; bit++ {
		value := instance.Presence[bit]
		ok := value != nil
		out.Bit(ok)
		if ok {
			bindings := instance.PresenceBindings[bit]
			if len(bindings) == 0 {
				WriteVariable(out, value)
				continue
			}
			value.Write(out)
			if err := WriteBindings(out, bindings, instance.Index, func(owner, state int) (int, int, bool) {
				width := instance.Graph.StateBits
				return state, width, owner == instance.Index && width > 0 && state >= 0 && uint(state)>>width == 0
			}); err != nil {
				return err
			}
		}
	}
	if len(instance.Extra) > 0 {
		out.Bit(true)
		writeVariables(out, instance.Extra)
	} else {
		out.Bit(false)
	}
	for bit := 0; bit < instance.Graph.OwnerStates; bit++ {
		payload, on := instance.Active[bit]
		out.Bit(on)
		if on && payload != nil {
			out.Append(payload)
		}
	}
	for _, event := range instance.Events {
		out.Bits(uint64(event.Code), 2)
		if event.Code == 1 {
			out.Bit(event.HasValue)
			if event.HasValue {
				out.WU16(uint64(event.Value))
			}
		}
		out.Bits(uint64(event.Node), instance.Graph.NodeBits)
		out.Bit(false) // no time offset
	}
	out.Bits(0b11, 2) // the instance's event list ends (code 3)
	return out.Err()
}

func sortedInstances(instances []Instance) []Instance {
	out := append([]Instance(nil), instances...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Index < out[j-1].Index; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// OwnerAck is an owner delta that only moves CmFD on: the client then replays fewer of its own commands when it rolls
// its prediction back.
func OwnerAck(cmfd int) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false) // lead
	out.Bit(true)  // H
	out.Bit(false) // C
	out.VarB(uint64(cmfd))
	out.VarB(7)    // LBSS: the body below, up to the "more" bit
	out.WU16(0)    // no instances
	out.Bit(false) // no entity variables
	out.Bit(false) // no instance events
	out.Bit(false) // no more sub-frames
	out.Bits(0, 2) // no frame events
	return out
}

// Chunk is a whole chunk, never a part, around a payload.
func Chunk(payload *bits.Writer, first, span int) *bits.Writer {
	return chunkPart(payload, first, span, -1, false)
}

// chunkPart is a part of a chunk, or a whole one for part -1. Order and widths are those of the client's header reader 0x996450:
// first 'SFSF' (0xd53000: 16/24/32), span 'SFDt' (0xd531b0: 8/16/32), the part bit with the number 'Part' (0xd53320: 4/8/16) and the
// last bit, 'Size' (0xd531b0), the payload.
func chunkPart(payload *bits.Writer, first, span, part int, last bool) *bits.Writer {
	out := &bits.Writer{}
	out.Reserve(payload.Len() + 128)
	out.WU32(uint64(first))
	out.VarB(uint64(span))
	out.Bit(part >= 0)
	if part >= 0 {
		out.WU16(uint64(part))
		out.Bit(last)
	}
	out.VarB(uint64(payload.Len()))
	out.Append(payload)
	return out
}

func errf(format string, args ...any) error { return fmt.Errorf("statescript: "+format, args...) }
