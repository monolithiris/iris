// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"fmt"

	"openwatch/internal/bits"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
)

// Binding is a state a variable takes its value from while it is active, as the client read it.
type Binding struct {
	Instance int
	State    int
	Slot     int
	Priority float64
	Above    bool
	Dynamic  bool // flag A (+0x29): resolved again every frame
	Framed   bool // the bit after it (+0x2A)
}

// Var is a variable and its bindings.
type Var struct {
	Value    expr.Value
	Bindings []Binding
}

// readBindings reads a variable's binding list, reporting a ClientCrash if any binding cannot resolve.
func (d *Decoder) readBindings(r *reader, own int, graphs map[int]int, unresolved string) ([]Binding, error) {
	var found []Binding
	for n := Count(r.Reader); n > 0; n-- {
		for k := Count(r.Reader); k > 0; k-- {
			if r.Bit() {
				r.Bits(16)
			} else {
				codecs.WU16(r.Reader)
			}
		}
		pos := r.pos()
		var instance int
		switch {
		case r.Bit():
			instance = signedU16(r)
			if _, ok := graphs[instance]; !ok {
				return nil, &ClientCrash{pos, "binding_missing_instance", fmt.Sprintf("a binding names instance %d, it has none", instance)}
			}
		case unresolved != "": // own-instance binding on an unresolved variable
			return nil, &ClientCrash{pos, "binding_unresolved_var", "an own-instance binding of " + unresolved}
		case own == 0: // entity variable bag has no owning instance
			return nil, &ClientCrash{pos, "binding_entity_var", "an own-instance binding of an entity variable"}
		default:
			instance = own
		}
		g, err := d.graphOf(graphs[instance])
		if err != nil {
			return nil, err
		}
		var state int
		if r.remote {
			node := g.RemoteNode(int(r.Bits(g.RemoteBits())))
			if node == nil {
				return nil, errf("a binding of instance %d names a remote-sync node it has not", instance)
			}
			state = node.State
		} else {
			state = int(r.Bits(g.StatesBits()))
		}
		slot := 0
		if r.Bit() {
			slot = codecs.WVar(r.Reader)
		}
		priority, above := 0.0, true
		if r.Bit() {
			if r.Bit() {
				negative := r.Bit()
				if negative {
					priority = -float64(codecs.WVar(r.Reader))
				} else {
					priority = float64(codecs.WVar(r.Reader))
				}
			} else {
				priority = float64(r.F32())
			}
			above = r.Bit()
		}
		dynamic, framed := r.Bit(), false
		if dynamic {
			framed = r.Bit()
		}
		found = append(found, Binding{instance, state, slot, priority, above, dynamic, framed})
		if r.Err() != nil {
			return nil, r.Err()
		}
	}
	return found, nil
}

// readVar reads one variable of instance own (0: the entity) with variable id (hasID false: unchecked).
// Variables are resolved by (instance id, low 16 bits of id).
func (d *Decoder) readVar(r *reader, own int, graphs map[int]int, id int, hasID bool) (Var, error) {
	start := r.pos()
	unresolved := ""
	_, known := graphs[own]
	if hasID && (id&0xFFFF == 0 || (own != 0 && !known)) {
		if id&0xFFFF != 0 {
			unresolved = fmt.Sprintf("variable #%d", id)
		} else {
			unresolved = "an id-less variable"
		}
		unresolved += fmt.Sprintf(" of instance %d", own)
	}
	value, err := ReadValue(r.Reader)
	if err != nil {
		return Var{}, err
	}
	if unresolved != "" {
		unresolved += fmt.Sprintf(" (from bit %d, value %v), which does not resolve", start, value)
	}
	bindings, err := d.readBindings(r, own, graphs, unresolved)
	if err != nil {
		return Var{}, err
	}
	if unresolved != "" {
		return Var{}, &ClientCrash{start, "var_unresolved", unresolved}
	}
	return Var{value, bindings}, nil
}

// LinkedState is the linked-state field read: an instance and a state index (HasState false: the remote node had no
// state).
type LinkedState struct {
	Instance int
	State    int
	HasState bool
}

// link reads a linked-state field: a presence bit followed by the linked instance's id and state index in that
// graph's width (m_statesBitCount in an owner frame, else a remote-sync index). Naming an unknown instance fails
// with ClientCrash.
func (d *Decoder) link(r *reader, owner bool, graphs map[int]int) (any, error) {
	if !r.Bit() {
		return nil, nil
	}
	pos := r.pos()
	instance := codecs.WU16(r.Reader)
	index, ok := graphs[instance]
	if len(graphs) == 0 || !ok {
		return nil, &ClientCrash{pos, "link_missing_instance", fmt.Sprintf("a linked state names instance %d, it has none", instance)}
	}
	linked, err := d.graphOf(index)
	if err != nil {
		return nil, err
	}
	if owner {
		return &LinkedState{instance, int(r.Bits(linked.StatesBits())), true}, nil
	}
	node := linked.RemoteNode(int(r.Bits(linked.RemoteBits())))
	if node == nil {
		return &LinkedState{Instance: instance}, nil
	}
	return &LinkedState{instance, node.State, true}, nil
}

// ReadBindings reads a binding list of a variable of instance own. It is the entry for callers outside a chunk read;
// the chunk reader goes through readBindings, which needs the payload start for its crash positions.
func (d *Decoder) ReadBindings(r *bits.Reader, own int, graphs map[int]int) ([]Binding, error) {
	return d.readBindings(&reader{Reader: r}, own, graphs, "")
}
