// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"errors"
	"fmt"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server/servertest"
)

// checkControllerFrames reads each controller's owner frames far enough to say whether one carries anything.
//
// At a C = 1 frame the client undoes its records and runs the frames after the frame's CmFD again, and makes or removes no
// cosmetic entity meanwhile. So an empty C = 1 that confirms nothing only does harm: live 2026-10-16 21:07 on King's Row, one
// at each command frame kept the hero select preview models and emptied the skin label. It fails a C = 1 that carries nothing (is
// empty), unless it confirms a C = 0 change: then dropping the records is its job (0xA0A780 frees every record), and what
// that change made on the client needs no carrying again (a server frame is applied before the tick opens its record,
// 0xA093E0: 0xA0942A < 0xA09450, so the undo 0xA0F5D0 takes back no instance it made; type-5 records 0xA0A016).

// controllerStream is what a controller's chunks have told so far.
type controllerStream struct {
	instances map[int]int // id -> graph
	last      int         // the newest chunk taken
	parts     *bits.Writer
	waiting   int // the CmFD of a C = 0 change no C = 1 has confirmed, 0 for none
}

// ownerFrame is what the rule needs of a frame.
type ownerFrame struct {
	full, correction, carries bool
	cmfd                      int
}

// readMask reports whether a mask over size entries has anything set; above 8 entries the group bits are enough.
func readMask(r *bits.Reader, size int) bool {
	if size <= 8 {
		set := false
		for range size {
			set = r.Bit() || set
		}
		return set
	}
	groups := ((size - 1) >> 3) + 1
	present := make([]bool, groups)
	set := false
	for g := range present {
		present[g] = r.Bit()
		set = set || present[g]
	}
	for g := 0; g < groups; g++ {
		if present[g] {
			for index := 8 * g; index < min(size, 8*g+8); index++ {
				r.Bit()
			}
		}
	}
	return set
}

var errDescriptor = errors.New("an instance descriptor with a flag, which this reader does not follow")

// readDescriptor reads an instance's descriptor (client client routine) and returns its graph.
func readDescriptor(r *bits.Reader) (int, error) {
	g := int(r.Bits(16))
	if r.Bit() {
		r.EntityID()
	}
	if r.Bit() {
		return g, errDescriptor
	}
	if r.Bit() {
		r.VarB()
		r.VarB()
	}
	codecs.ReadIndexProxy(r)
	return g, r.Err()
}

func readOwnerFrame(payload *bits.Writer, first int, s *controllerStream, graphs *graph.Store) (ownerFrame, error) {
	f := ownerFrame{full: first == 0}
	text, err := payload.Bytes()
	if err != nil {
		return f, err
	}
	r := bits.NewReader(text)
	r.Bit() // lead
	h := r.Bit()
	if !h && !f.full {
		return f, errors.New("a delta of H = 0")
	}
	if h {
		f.correction = r.Bit()
		f.cmfd = int(r.VarB())
	}
	if f.full {
		instances := map[int]int{}
		for id := 0; ; {
			step := int(r.WU16())
			if step == 0 || r.Err() != nil {
				break
			}
			id += step
			g, err := readDescriptor(r)
			if err != nil {
				return f, err
			}
			instances[id] = g
		}
		s.instances = instances
		return f, r.Err()
	}
	r.VarB() // the body's length
	var listed []int
	for id := 0; ; {
		step := int(r.WU16())
		if step == 0 || r.Err() != nil {
			break
		}
		id += step
		switch {
		case r.Bit(): // gone
			delete(s.instances, id)
			f.carries = true
		case r.Bit(): // new
			g, err := readDescriptor(r)
			if err != nil {
				return f, err
			}
			s.instances[id] = g
			listed = append(listed, id)
			f.carries = true
		default:
			listed = append(listed, id)
		}
	}
	if !f.carries {
		f.carries = r.Bit() // entity variables
	}
	for _, id := range listed {
		if f.carries {
			break
		}
		index, ok := s.instances[id]
		var g *graph.Graph
		if ok {
			g = graphs.Graph(index)
		}
		if g == nil {
			return f, fmt.Errorf("instance %d is of an unknown graph", id)
		}
		f.carries = readMask(r, len(g.SyncVars)) || r.Bit() || readMask(r, len(g.States))
	}
	return f, r.Err()
}

// checkControllerFrames follows the chunks of the mode's team controllers in each game.
func (rep *report) checkControllerFrames() (empty *rule) {
	empty = &rule{name: "controller_c1_carries", client: "a controller's C = 1 frame that confirms no C = 0 change carries a change: the client undoes its records at a C = 1 frame and re-simulates after its CmFD, making and removing no cosmetic entity meanwhile (the C++ server's notes on client prediction); one that carries nothing confirms nothing and kept the hero select preview models and emptied the skin label (live 2026-10-16 21:07)"}
	controllers := map[int]bool{}
	mode, _ := rep.s.deps.Graphs.Mode(rep.spec.ModeGUID)
	for _, team := range mode.Teams {
		if team.Controller != graph.NoGraph {
			controllers[team.Controller] = true
		}
	}
	graphs := rep.s.deps.Graphs
	for _, g := range rep.games {
		streams := map[uint32]*controllerStream{}
		for _, taken := range g.frames {
			for _, e := range taken.frame.Entities {
				if e.Chunk == nil {
					continue
				}
				controllerChunk(g.name, taken.tick, e.Entity, e.Chunk, streams, controllers, graphs, empty)
			}
		}
	}
	return empty
}

func controllerChunk(name string, tick int, entity uint32, c *servertest.Chunk, streams map[uint32]*controllerStream, controllers map[int]bool, graphs *graph.Store, empty *rule) {
	s := streams[entity]
	if s == nil {
		s = &controllerStream{}
		streams[entity] = s
	}
	if c.Last() <= s.last {
		return
	}
	payload := c.Payload
	if c.Part >= 0 {
		if s.parts == nil {
			s.parts = &bits.Writer{}
		}
		s.parts.Append(c.Payload)
		if !c.LastPart {
			return
		}
		payload = s.parts
	}
	s.parts = nil
	s.last = c.Last()
	if c.First != 0 && len(s.instances) == 0 {
		return
	}
	f, err := readOwnerFrame(payload, c.First, s, graphs)
	if c.First == 0 {
		if err != nil || !controllers[s.instances[1]] {
			s.instances = nil
		}
		s.waiting = 0 // a full frame releases the client's records (client-prediction.md 4.2)
		return
	}
	if err != nil {
		empty.cannot("unreadable", "%s, tick %d: the frame of entity %08X: %v", name, tick, entity, err)
		return
	}
	switch {
	case f.correction:
		empty.checked++
		// a confirmation may carry nothing: it drops the client's records (0xA0A780 frees them all) and a server frame's
		// instance is no record its undo takes back (the type-5 record, 0xA0A016, needs the record 0xA093E0 opens after the apply)
		if !f.carries && s.waiting == 0 {
			empty.fail("%s, tick %d: entity %08X's controller frame at CmFD %d is C = 1 and carries nothing", name, tick, entity, f.cmfd)
		}
		s.waiting = 0
	case f.carries && s.waiting == 0:
		s.waiting = f.cmfd
	}
}
