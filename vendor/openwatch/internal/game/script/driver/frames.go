// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/bits"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

// TreeFrame is the plain full frame (step 2) and what the client has after it: the instances, no values, every networked
// state off, no timers. The values go in the first owner frame, where they are changes: only a packet's write that changes a
// variable fills the client's shadow table (0x97a620 asks for the change, then 0x97a6d0 -> 0x1ba4300), which that frame makes
// empty (0xa0e4b8 -> 0x97a410). A value the full frame gave stayed out of the table, so the first C = 1 that undid a variable's
// first predicted write left it with no value: Genji's clip #53 was 0 in the re-run of his first shot (LIVE 2026-11-07).
func (b *BodyScript) TreeFrame() (*bits.Writer, *Snapshot, error) {
	snap := b.Snapshot()
	graphs := b.Graphs()
	wires := map[int]*statescript.InstanceWire{}
	var list []*statescript.InstanceWire
	for id, info := range snap.Instances {
		wires[id] = statescript.NewInstanceWire(id, graphs[id], info.Parent)
		wires[id].Owner = info.Owner
		wires[id].IndexProxy = info.IndexProxy
		list = append(list, wires[id])
	}
	entity := map[int]statescript.VarWire{}
	base := snap.cloneInstances()
	base.Vars = TableOf(make(Table[VarKey, SnapVar], 0, snap.Vars.Len()))
	frame, err := statescript.BodyFullFrame(list, entity, graphs)
	return frame, base, err
}

// SpawnFrames is the full frame that puts the body's statescript on the client (it goes in the queue behind the body's create or
// once the client has the body, and again when its datagram is lost).
func (b *BodyScript) SpawnFrames() ([]*world.EntityUpdate, error) {
	b.Comp.TakeWrites(func(*runtime.Var) {}) // the first owner frame holds every value: the client predicts nothing before it
	clear(b.written)
	clear(b.given)
	b.unfilled, b.takeUnfilled = nil, false // the first owner frame gives every value as a change (TreeFrame)
	frame, base, err := b.TreeFrame()
	if err != nil {
		return nil, err
	}
	if b.fullNowhere {
		b.Stream.forget() // the client had no body for any chunk sent so far (beforeCreate)
		b.fullNowhere = false
	}
	b.hasFirstOwner = false // the first owner frame goes after this full frame
	update := b.Stream.Full(frame, base)
	b.hookBeforeCreate(update)
	return []*world.EntityUpdate{update}, nil
}

// Frames are this tick's body frames: the full frame once the body's create arrived, then the first owner frame (C = 0) once
// the full frame arrived, then, after SettleFrames, an owner frame whenever the client's command frame moved on: C = 1 for a
// body, or a plain acknowledgement (C = 0, nothing listed) when the frame changes nothing the client holds (delta,
// Stream.mayAck), and for an entity that is no body (a controller) C = 1 only as rollback.go decides.
//
// A body whose create is hooked by Created sends its full frame behind the create at once, which saves the create's round
// trip. Its first owner frame goes at the next command past the full frame's packet frame (about a round trip), before the full
// frame is acknowledged, so a lost or late acknowledgement does not hold it back. The frames after it wait for that
// acknowledgement: first owner frame to first C = 1 is about max(round trip, SettleFrames), which is fine while the round trip
// stays under the client's undo age (undoAge, 40 frames).
func (b *BodyScript) Frames() ([]*world.EntityUpdate, error) {
	b.framesAsked = true
	stream := b.Stream
	if b.retired || b.createDropped {
		return nil, nil
	}
	if stream.last == 0 || b.fullNowhere {
		if b.createArrived || b.createHooked {
			stream.NumberAfter(b.NumberAfter) // a script made again on an entity the client has frames of (ContinueAfter)
			return b.SpawnFrames()
		}
		return nil, nil
	}
	from := stream.base
	if b.createHooked {
		if b.hasFirstOwner && stream.NeverArrives(b.firstLast) {
			// its datagram was lost, or the client skips it behind its full frame's resend (SentIn): the next goes as the first again
			b.hasFirstOwner = false
		}
		from = stream.From()
	}
	if from == nil || b.Frame <= stream.cmfd || b.Frame <= stream.plainSent || b.hasFirstOwner && stream.base == nil {
		// the client skips an owner chunk whose CmFD is not past the packet frame of the last plain chunk it applied (SentIn): a
		// pet's first, whose script ran on the set's frames until the hand-over, waits for a command past it, and a new body's
		// for the command after its full frame's datagram. Before the full frame's acknowledgement only the first goes.
		return nil, nil
	}
	first := !b.hasFirstOwner
	correction := true
	switch {
	case first:
		b.firstOwnerFrame, b.hasFirstOwner = b.Frame, true
		correction = false
		if b.takeUnfilled {
			b.takeUnfilled = false
			b.unfilled = KeySet{}
			for _, e := range b.Snapshot().Vars.Flat() {
				// a variable no node the client runs names takes no predicted write: its undo cannot leave it at none
				if inst := b.Comp.Instance(e.Key[0]); inst != nil && e.Value.Value != nil && clientNamedInstanceVars(inst.Graph)[e.Key[1]] {
					b.unfilled[Key{Kind: KindVar, A: e.Key[0], B: e.Key[1]}] = true
					eventlog.Unfilled(b.Frame, e.Key[0], e.Key[1])
				}
			}
		}
	case b.Frame < b.firstOwnerFrame+SettleFrames:
		return nil, nil
	}
	touched := stream.Touched()
	if b.rollback != nil {
		correction = b.rollback.decide(b, correction)
		b.captured = b.rollback.seen // nothing runs before Delta asks for it
		b.rollback.seenSent = true
		if correction {
			touched = touched.and(b.rollback.sinceConfirm)
		} else if again := b.rollback.repeats(b); len(again) > 0 {
			touched = touched.and(again)
		}
	}
	if b.rollback != nil && b.Frame != b.firstOwnerFrame && !correction && b.finishDue(b.Frame, b.captured) {
		correction = true // a carried finish (carryFinishes)
		touched = touched.and(b.rollback.sinceConfirm)
	}
	cmfd := b.Frame
	if b.rollback != nil {
		cmfd = b.rollback.names(b)
	}
	b.takeWritten()
	if correction {
		// the client undoes its record of the first write of each of these to no value (runtime.WriteLog: its shadow table
		// has none), so the confirmation gives every one of them that the snapshot holds, changed or not (Delta)
		b.giving = b.written
		b.written, b.writtenRoom = b.writtenRoom, nil
	}
	frame, keys, snap, ack, err := b.delta(from, touched, cmfd, correction, true)
	if err != nil {
		return nil, err
	}
	var update *world.EntityUpdate
	if ack {
		update = stream.ownerAck(frame, b.Frame)
	} else {
		update = stream.ownerDelta(frame, snap, keys, b.Frame, b.lastRM)
	}
	statescript.FreeFrame(frame) // the update has a copy of it (statescript.Chunk)
	if first {
		b.firstLast = stream.last
	}
	b.hookBeforeCreate(update)
	b.noteServerMoves(stream.last)
	if b.rollback != nil {
		b.rollback.sent(b, snap, keys, correction, stream.last)
	}
	b.TraceFeedFrame(keys, "its owner", stream.last)
	b.reportCount++
	b.addReport(Report{b.reportCount, b.Frame, stream.last, keys, b.lastRM})
	return []*world.EntityUpdate{update}, nil
}

// addReport puts a frame at the end of the reports. With MaxReports of them the oldest goes: its keys were only the report's by now
// (delta). The list walks through its room, twice as long, and moves back to the start only at the end of it: moved at every frame,
// its 128 maps and slices went through the garbage collector's write barrier each time while it marked.
func (b *BodyScript) addReport(r Report) {
	if len(b.reports) == MaxReports {
		keepRoom(b.reports[0].Keys)
		b.reports[0] = Report{}
		b.reports = b.reports[1:]
	}
	if len(b.reports) == cap(b.reports) {
		if b.reportRoom == nil {
			b.reportRoom = make([]Report, 2*MaxReports)
		}
		n := copy(b.reportRoom, b.reports)
		clear(b.reportRoom[n:])
		b.reports = b.reportRoom[:n]
	}
	b.reports = append(b.reports, r)
}

// takeWritten moves the component's logged writes into written, but for the variables a correction already gave for a write:
// the client's predicted write of a variable puts its value in the shadow table (0x97a6d0 -> 0x1ba4300 after the record),
// so only a variable's first predicted write since the table was made empty undoes to no value. (A packet's write fills the
// table too when it changes the variable, TreeFrame; a variable a delta carried for a change still goes once for its first write.)
func (b *BodyScript) takeWritten() {
	b.Comp.TakeWrites(func(v *runtime.Var) {
		key := Key{Kind: KindVar, A: v.Instance, B: v.ID}
		if b.given[key] {
			return
		}
		if b.written == nil {
			b.written = map[Key]*runtime.Var{}
		}
		b.written[key] = v
	})
}

// noteGiven notes a variable a correction carries for its write: written leaves it out from now on.
func (b *BodyScript) noteGiven(key Key) {
	if b.given == nil {
		b.given = KeySet{}
	}
	b.given[key] = true
}

// Own turns a script whose client followed it by plain frames on stream into one that client owns (its player now drives the
// pet). The owner frames go on from what the client acknowledged there: no full frame, and the first with C = 0. One stream holds
// both kinds, as an entity's chunk numbers run on whatever their H, and the acknowledged chunk a delta builds on may be of either.
func (b *BodyScript) Own(stream *Stream) {
	b.Stream, b.hasFirstOwner = stream, false
	clear(b.given) // the client's shadow tables are made again when the entity turns local (0xa0fd40, 0x97a410)
	clear(b.written)
	b.createHooked = false // the client has the entity and its frames on stream
	// The turn-local copies the entity's variables into its new table (0x97a410 -> 0x1ba43d0) but makes each instance's table new
	// and empty (0x99b8c0 -> 0x1eb2620), and a value a packet repeats unchanged does not fill it (LIVE 2026-11-18: every
	// variable in the first owner frame after Own, the row stayed). The plain frames gave the instance values before, so the
	// client's first predicted write of each undoes to no value, and the server's write that gives it may come a correction after
	// the one that undoes it: D.Va's Defense Matrix began at K on both sides, the correction of K-1 undid the client's K and left
	// the charge #87 at none (0x2CC n104 chased from 0, n47 `#87 > 0` failed, n52/n53 ended the matrix a frame; live
	// DVa_boost_matrix_underfire, 2 of 4 runs).
	b.takeUnfilled = true
	b.unfilled = nil
	// a write from before the turn-local was no predicted write of the client's: given for it, a variable would leave unfilled with
	// no value in the client's table
	b.Comp.TakeWrites(func(*runtime.Var) {})
}

// TraceFeedFrame logs each frame that carries the kill feed's pulser (01CF state 108) to a client (OW174_STATE_TRACE=on): a
// delta re-carries every key the unacknowledged chunks carried, so one pulse may ride in several frames. chunk is the
// stream's chunk number of the frame.
func (b *BodyScript) TraceFeedFrame(keys KeySet, to string, chunk int) {
	if !b.stateTrace || b.Comp.Warn() == nil || b.Comp.Warn().Log == nil {
		return
	}
	for _, inst := range b.Comp.Instances() {
		if inst.Graph.Index == FeedGraph && keys[Key{Kind: KindState, A: inst.ID, B: 108}] {
			b.Comp.Warn().Log("[feed] a frame (chunk %d, script frame %d) to %s carries the kill feed pulser", chunk, b.Frame, to)
		}
	}
}
