// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"sort"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/graph"
)

// Instance is an instance of a decoded frame.
type Instance struct {
	ID         int
	Graph      int
	Parent     *[2]int
	Owner      uint32 // the owner its header names; 0: the entity's own
	IndexProxy *codecs.IndexProxy
	Gone       bool
	Descriptor bool
	Vars       map[int]Var
	States     map[int]StateRead // m_states index -> (active, payload)
	Events     []EventRead
	HasEvents  bool
}

// StateRead is a state of a decoded frame.
type StateRead struct {
	Active  bool
	Payload Payload
}

// EventRead is an event of a decoded instance.
type EventRead struct {
	Time   int
	State  int
	Finish bool
	Param  int
}

// Frame is a decoded chunk.
type Frame struct {
	First, Last int
	Owner       bool
	Correction  bool
	CMFD        int
	Instances   map[int]*Instance
	EntityVars  map[int]Var
	// Runs are the nodes whose action the frame runs (an effect that played), in its order.
	Runs []Run
	// Refused is set by ClientBody.Apply for a delta the client does not apply: its first is past the chunk after the last one
	// applied, as an owner acknowledgement after a lost chunk
	// with data is.
	Refused bool
}

// Run is a node that a frame runs: the instance and the node's index in m_nodes (graph.Node.RID). Node is that index for every
// record, though the wire has two ways to name it: owner records write the index, remote records the place in m_remoteSyncNodes.
type Run struct {
	Instance int
	Node     int
	// Frame is the frame group's frame the item came in (0: a loose item): the client runs it only while that frame is above
	// the last chunk it applied.
	Frame int
}

// Full reports whether the frame is a full frame.
func (f *Frame) Full() bool { return f.First == 0 }

func (d *Decoder) readDescriptor(r *reader, item *Instance) error {
	item.Graph = int(r.Bits(16))
	if r.Bit() {
		item.Owner = r.EntityID()
	}
	r.Bit()
	if r.Bit() {
		a := codecs.WVar(r.Reader)
		b := codecs.WVar(r.Reader)
		item.Parent = &[2]int{a, b}
	}
	item.IndexProxy = codecs.ReadIndexProxy(r.Reader)
	return nil
}

func (d *Decoder) readEntityVars(r *reader, frame *Frame, graphs map[int]int) error {
	if !r.Bit() {
		return nil
	}
	for {
		id := codecs.WVar(r.Reader)
		if id == 0 || r.Err() != nil {
			return r.Err()
		}
		v, err := d.readVar(r, 0, graphs, id, true)
		if err != nil {
			return err
		}
		frame.EntityVars[id] = v
	}
}

// readInstanceVars reads the per-instance variables by the graph the client has under this id: in a full frame a
// presence bit per entry with an id, in a delta a mask over every m_syncVars entry (: an
// entry without an id gives variable id 0).
func (d *Decoder) readInstanceVars(r *reader, item *Instance, graphs map[int]int, full bool) error {
	g, err := d.graphOf(item.Graph)
	if err != nil {
		return err
	}
	if full {
		for _, entry := range g.PresenceVars() {
			if r.Bit() {
				v, err := d.readVar(r, item.ID, graphs, entry.Var, true)
				if err != nil {
					return err
				}
				item.Vars[entry.Var] = v
			}
		}
	} else {
		chosen := Mask(r.Reader, len(g.SyncVars))
		sort.Ints(chosen)
		for _, index := range chosen {
			entry := g.SyncVars[index]
			id := entry.Var
			if id == graph.NoVar {
				id = 0
			}
			v, err := d.readVar(r, item.ID, graphs, id, true)
			if err != nil {
				return err
			}
			if entry.Var != graph.NoVar {
				item.Vars[entry.Var] = v
			}
		}
	}
	if r.Bit() {
		for {
			id := codecs.WVar(r.Reader)
			if id == 0 || r.Err() != nil {
				break
			}
			v, err := d.readVar(r, item.ID, graphs, id, true)
			if err != nil {
				return err
			}
			item.Vars[id] = v
		}
	}
	return r.Err()
}

// readStateBits reads one state after its mask bit: StEC classes have X then StAc, others A.
