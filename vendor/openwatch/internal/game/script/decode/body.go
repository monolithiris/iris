// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"fmt"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Record is what the client's network record of an instance holds.
type Record struct {
	Graph      int
	Parent     *[2]int
	IndexProxy *codecs.IndexProxy
}

// InitialGraphs are the graphs the client builds for a hero's body itself (its statescript component's initial graphs,
// in definition order; graph.NoGraph for an empty entry).
func (d *Decoder) InitialGraphs(hero uint64) ([]int, error) {
	for _, guid := range d.Graphs.BodyGUIDs() {
		body := d.Graphs.Bodies()[guid]
		if body.Hero == hero {
			out := make([]int, len(body.Graphs))
			for i, g := range body.Graphs {
				out[i] = g.Graph
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("decode: no statescript data for the hero %016X", hero)
}

// ClientBody is a body's statescript as the client keeps it from chunk to chunk: its instance table, the network
// records, and the states and variables the frames set.
//
// The client builds the body's initial graphs itself when it gets the create (the networked create,
// component vt+0x78, gives each the highest id + 1: 1..N in definition order). A full frame records every instance it
// lists, keeps an instance of the same id, graph and parent and makes the others, then
// destroys the networked instances it did not list; a delta makes the instances it gives a descriptor and destroys the
// gone ones. Every chunk is read by this table (ReadChunk), so one that would crash the client fails with a
// *ClientCrash.
type ClientBody struct {
	d         *Decoder
	Instances map[int]int // id -> graph index
	Records   map[int]Record
	States    map[[2]int]bool
	Vars      map[[2]int]expr.Value
	Applied   int
}

// NewClientBody is a body that has built these graphs (graph.NoGraph makes nothing and takes no id).
func (d *Decoder) NewClientBody(initial []int) *ClientBody {
	b := &ClientBody{d: d, Instances: map[int]int{}, Records: map[int]Record{}, States: map[[2]int]bool{}, Vars: map[[2]int]expr.Value{}}
	for _, index := range initial {
		if index != graph.NoGraph {
			highest := 0
			for id := range b.Instances {
				highest = max(highest, id)
			}
			b.Instances[highest+1] = index
		}
	}
	return b
}

// BodyForHero is a ClientBody that has built a hero's initial graphs.
func (d *Decoder) BodyForHero(hero uint64) (*ClientBody, error) {
	initial, err := d.InitialGraphs(hero)
	if err != nil {
		return nil, err
	}
	return d.NewClientBody(initial), nil
}

// Apply reads one body chunk (its bytes and its length in bits) as the client and applies it.
func (b *ClientBody) Apply(data []byte, bitCount int) (*Frame, error) {
	records := map[int]bool{}
	for id := range b.Records {
		records[id] = true
	}
	frame, err := b.d.ReadChunk(data, bitCount, ChunkParams{b.Instances, 16, records, true})
	if err != nil {
		return nil, err
	}
	if !frame.Full() && (frame.First > b.Applied+1 || b.orphans(frame)) {
		frame.Refused = true
		return frame, nil
	}
	if frame.Full() { // it nulls what the network set, and only remote-synced states can stay on (H = 0)
		b.Records = map[int]Record{}
		for number, item := range frame.Instances {
			b.Records[number] = Record{item.Graph, item.Parent, item.IndexProxy}
		}
		for id := range b.Instances {
			if _, ok := b.Records[id]; !ok {
				delete(b.Instances, id)
			}
		}
		b.States = map[[2]int]bool{}
		b.Vars = map[[2]int]expr.Value{}
	}
	for number, item := range frame.Instances {
		if item.Gone {
			delete(b.Instances, number)
			delete(b.Records, number)
			for key := range b.States {
				if key[0] == number {
					delete(b.States, key)
				}
			}
			for key := range b.Vars {
				if key[0] == number {
					delete(b.Vars, key)
				}
			}
			continue
		}
		if item.Descriptor {
			b.Instances[number] = item.Graph
			b.Records[number] = Record{item.Graph, item.Parent, item.IndexProxy}
		}
		for index, state := range item.States {
			b.States[[2]int{number, index}] = state.Active
		}
		for id, v := range item.Vars {
			b.Vars[[2]int{number, id}] = v.Value
		}
	}
	for id, v := range frame.EntityVars {
		b.Vars[[2]int{0, id}] = v.Value
	}
	b.Applied = max(b.Applied, frame.Last)
	return frame, nil
}

// orphans reports a delta that names an instance whose parent the client has no record of: the frame validator
// looks up the parent of every listed entry, a gone one among them, in the records the client holds before it destroys any
// , and the
// dispatcher then skips the chunk without advancing its count of applied chunks, so every later delta
// of the entity falls outside the range it applies. MEASURED in a stock client's capture of an earlier attempt: a wave
// instance gone a chunk after its parent left the mode entity's later chunks unapplied. An entry's parent is its descriptor's,
// else its record's.
func (b *ClientBody) orphans(frame *Frame) bool {
	for id, item := range frame.Instances {
		parent := item.Parent
		if !item.Descriptor {
			parent = b.Records[id].Parent
		}
		if parent == nil {
			continue
		}
		if _, held := b.Records[parent[0]]; !held {
			if listed := frame.Instances[parent[0]]; listed == nil || !listed.Descriptor {
				return true
			}
		}
	}
	return false
}

// On is the states the frames left active, by (instance, state).
func (b *ClientBody) On() map[[2]int]bool {
	on := map[[2]int]bool{}
	for key, active := range b.States {
		if active {
			on[key] = true
		}
	}
	return on
}

// ApplyInstanceList applies only the instances a chunk makes and destroys: the client applies that list before it reads
// any payload, so a chunk it misreads still changes its instance table.
func (b *ClientBody) ApplyInstanceList(data []byte) {
	r := &reader{Reader: bits.NewReader(data)}
	first := wU32(r)
	codecs.WVar(r.Reader)
	r.Bit()
	codecs.WVar(r.Reader)
	r.Bit()      // lead
	if r.Bit() { // H: C, CmFD and in a delta LBSS
		r.Bit()
		codecs.WVar(r.Reader)
		if first != 0 {
			codecs.WVar(r.Reader)
		}
	}
	index := 0
	for {
		step := codecs.WU16(r.Reader)
		if step == 0 || r.Err() != nil {
			return
		}
		index += step
		if r.Bit() {
			delete(b.Instances, index)
			delete(b.Records, index)
		} else if r.Bit() {
			item := &Instance{ID: index}
			if err := b.d.readDescriptor(r, item); err != nil {
				return
			}
			b.Instances[index] = item.Graph
			b.Records[index] = Record{item.Graph, item.Parent, item.IndexProxy}
		}
	}
}
