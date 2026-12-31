// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"fmt"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
)

// ChunkParams are what a chunk is read against: Known is the client's instance table (id -> graph index), FrameMS the
// tick length in ms, Records (optional, nil for none) the ids the client has a network record of, the only ones a delta
// may name without a descriptor (else it refuses the frame) when CheckRecords is set.
type ChunkParams struct {
	Known        map[int]int
	FrameMS      int
	Records      map[int]bool
	CheckRecords bool
}

// chunkRead is a chunk being read: the reader, the frame it fills, the graph of each instance the client has, and the
// instances the frame lists, in order.
type chunkRead struct {
	d      *Decoder
	r      *reader
	p      ChunkParams
	frame  *Frame
	graphs map[int]int
	order  []*Instance
	lbss   int // where the owner body ends, from its length prefix
}

// ReadChunk reads a chunk as statescript.Chunk wrote it (its bytes and its length in bits).
func (d *Decoder) ReadChunk(data []byte, bitCount int, p ChunkParams) (*Frame, error) {
	c := &chunkRead{d: d, r: &reader{Reader: bits.NewReader(data)}, p: p}
	if err := c.readHeader(bitCount); err != nil {
		return nil, err
	}
	if err := c.readInstanceList(); err != nil {
		return nil, err
	}
	if err := c.eof(); err != nil {
		return nil, err
	}
	c.applyListed()
	if err := d.readEntityVars(c.r, c.frame, c.graphs); err != nil {
		return nil, err
	}
	if err := c.readBodies(); err != nil {
		return nil, err
	}
	if c.frame.Owner && !c.frame.Full() {
		if err := c.readOwnerTail(); err != nil {
			return nil, err
		}
	}
	if err := c.readRuns(); err != nil {
		return nil, err
	}
	if err := c.eof(); err != nil {
		return nil, err
	}
	return c.frame, nil
}

// readRuns reads the frame's run-item block as statescript's writeRM and writeOwnerRM encode it: frame groups
// (a 1 bit, frame WU32, items size VarB, items, a 0 bit), a 0 bit, then loose run items (a 1 bit, small item
// 8-bit length counted from the length field itself, instance, and node), then a 0 bit. Owner records (H = 1)
// name nodes by m_nodes index in m_nodesBitCount bits; remote records use m_remoteSyncNodes in
// m_remoteSyncNodesBitCount bits. Length mismatches or unknown nodes fail here.
func (c *chunkRead) readRuns() error {
	r := c.r
	for r.Bit() {
		frame := wU32(r)
		size := int(r.VarB())
		from := r.Pos()
		if err := c.readRunItems(frame); err != nil {
			return err
		}
		if r.Pos()-1-from != size {
			return errf("a frame group of frame %d of %d bits says it has %d", frame, r.Pos()-1-from, size)
		}
	}
	return c.readRunItems(0)
}

// readRunItems reads run items up to their closing 0 bit, each in the frame group of frame (0: loose).
func (c *chunkRead) readRunItems(frame int) error {
	r := c.r
	for r.Bit() {
		if r.Bit() {
			return errf("a run item that is not a small one")
		}
		from := r.Pos()
		length := int(r.Bits(8))
		if !r.Bit() {
			return errf("a run item that names no instance")
		}
		instance := codecs.WU16(r.Reader)
		index, ok := c.graphs[instance]
		if !ok {
			return errf("a run item of instance %d, which the body does not have", instance)
		}
		g, err := c.d.graphOf(index)
		if err != nil {
			return err
		}
		width := g.RemoteBits()
		if c.frame.Owner {
			width = g.NodesBits()
		}
		place := int(r.Bits(width))
		if err := c.eof(); err != nil {
			return err
		}
		if r.Pos()-from != length {
			return errf("a run item of instance %d (graph %04X, owner record %v) takes %d bits, its length says %d", instance, index,
				c.frame.Owner, r.Pos()-from, length)
		}
		node := g.RemoteNode(place)
		if c.frame.Owner {
			node = g.ByRID(place)
		}
		if node == nil {
			return errf("a run item names node %d, which graph %04X does not have (owner record %v)", place, index, c.frame.Owner)
		}
		c.frame.Runs = append(c.frame.Runs, Run{Instance: instance, Node: node.RID, Frame: frame})
	}
	return nil
}

func (c *chunkRead) eof() error {
	if c.r.Err() != nil {
		return errf("the frame ends inside its body (%w)", c.r.Err())
	}
	return nil
}

// readHeader reads the chunk's frame range, its payload size and the frame's own header.
func (c *chunkRead) readHeader(bitCount int) error {
	r := c.r
	first := wU32(r)
	span := codecs.WVar(r.Reader)
	if r.Bit() {
		return errf("fragments")
	}
	size := codecs.WVar(r.Reader)
	if err := c.eof(); err != nil {
		return err
	}
	if r.Pos()+size > bitCount {
		return errf("the payload runs past the chunk")
	}
	r.base = r.Pos()
	r.Bit() // lead
	c.frame = &Frame{First: first, Last: first + span, Owner: r.Bit(), Instances: map[int]*Instance{}, EntityVars: map[int]Var{}}
	r.remote = !c.frame.Owner
	if c.frame.Owner {
		c.frame.Correction = r.Bit()
		c.frame.CMFD = codecs.WVar(r.Reader)
		if !c.frame.Full() {
			c.lbss = codecs.WVar(r.Reader) // the body's length: a stale sub-frame is skipped by it
			c.lbss += r.Pos()
		}
	}
	c.graphs = map[int]int{}
	for k, v := range c.p.Known {
		c.graphs[k] = v
	}
	return nil
}

// readInstanceList reads the instances the frame names, each with its descriptor, its gone mark or neither.
func (c *chunkRead) readInstanceList() error {
	r, frame := c.r, c.frame
	index := 0
	for {
		step := codecs.WU16(r.Reader)
		if step == 0 || r.Err() != nil {
			break
		}
		index += step
		item := &Instance{ID: index, Graph: c.graphs[index], Vars: map[int]Var{}, States: map[int]StateRead{}}
		switch {
		case frame.Full():
			item.Descriptor = true
			if err := c.d.readDescriptor(r, item); err != nil {
				return err
			}
		case r.Bit():
			item.Gone = true
		case r.Bit():
			item.Descriptor = true
			if err := c.d.readDescriptor(r, item); err != nil {
				return err
			}
		case c.p.CheckRecords && !c.p.Records[index]:
			return &FrameRefused{fmt.Sprintf("instance %d is named without a descriptor and has no record", index)}
		}
		frame.Instances[index] = item
		c.order = append(c.order, item)
	}
	return nil
}

// applyListed creates new instances and removes gone instances before reading bodies.
func (c *chunkRead) applyListed() {
	for _, item := range c.order {
		if item.Gone {
			delete(c.graphs, item.ID)
		} else if item.Descriptor {
			c.graphs[item.ID] = item.Graph
		}
	}
}

// readBodies reads each listed instance's variables and states (and, in a full owner frame, its events).
func (c *chunkRead) readBodies() error {
	r, frame, frameMS := c.r, c.frame, c.p.FrameMS
	for _, item := range c.order {
		if item.Gone {
			continue
		}
		if _, ok := c.graphs[item.ID]; !ok {
			return &ClientCrash{r.pos(), "instance_missing", fmt.Sprintf("instance %d is listed, it has none", item.ID)}
		}
		if err := c.d.readInstanceVars(r, item, c.graphs, frame.Full()); err != nil {
			return err
		}
		if frame.Owner {
			if err := c.d.readOwnerStates(r, item, frame, frameMS, c.graphs); err != nil {
				return err
			}
			if frame.Full() {
				if err := c.d.readEvents(r, item, frame, frameMS); err != nil {
					return err
				}
			}
		} else if err := c.d.readRemoteStates(r, item, frame, frameMS, c.graphs); err != nil {
			return err
		}
	}
	return nil
}

// readOwnerTail reads the events of an owner delta, and checks the body's end against its length prefix.
func (c *chunkRead) readOwnerTail() error {
	r := c.r
	if r.Bit() {
		if err := c.readDeltaEvents(); err != nil {
			return err
		}
	}
	if err := c.eof(); err != nil {
		return err
	}
	if r.Pos() != c.lbss {
		return errf("LBSS says the body ends at %d, it ends at %d", c.lbss, r.Pos())
	}
	if r.Bit() {
		return errf("more sub-frames")
	}
	return nil
}

func (c *chunkRead) readDeltaEvents() error {
	r, frame := c.r, c.frame
	current := 0
	for {
		step := signedU16(r)
		if step == 0 || r.Err() != nil {
			return nil
		}
		current += step
		if _, ok := c.graphs[current]; !ok {
			return &ClientCrash{r.pos(), "events_missing_instance", fmt.Sprintf("events of instance %d: none", current)}
		}
		item := frame.Instances[current]
		if item == nil {
			item = &Instance{ID: current, Graph: c.graphs[current], Vars: map[int]Var{}, States: map[int]StateRead{}}
		}
		frame.Instances[current] = item
		if err := c.d.readEvents(r, item, frame, c.p.FrameMS); err != nil {
			return err
		}
	}
}
