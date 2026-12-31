// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"maps"
	"slices"

	"openwatch/internal/game/statescript"
)

// finishCarry is a finish the server queued for a state of the owner's body (a finish event of a chunk) that no acknowledged
// chunk holds yet: the state as it was on, the event, and the chunks that carried it with whether each was lost.
type finishCarry struct {
	info   StateInfo
	time   int // the finish's time as first queued
	param  int
	chunks map[int]bool // chunk last -> lost (Stream.Lost)
}

// carryFinishes keeps every finish the server queued on the owner's chunks until a chunk carrying it is acknowledged (s178b).
//
// The owner's client finishes a state the server ends only from a chunk's finish event (events block, code 2; a code 0
// timer of param 1 does nothing without m_predictFinish), and each chunk it applies replaces the instance's pending events.
// A finish queued for one tick rides in one chunk. When that chunk never reaches the client (its datagram lost, or a newer delta
// took its place in the queue: Stream.Lost), the next delta goes from the acknowledged base, where the state was never on, so it
// says nothing of the state and carries no finish: the client never finishes it (its m_onFinishedPlug never runs; a chunk with
// the state off aborts it). So once every chunk that carried a finish the server already ran is lost, the next deltas
// put the state back on, as it was, with the finish at the request's time or the CmFD's next frame, whichever is later (a time
// in the client's past: it runs in the step that applies the chunk), until the base holds it (a chunk carrying it was
// acknowledged). The delta after that has the state off against that base, as any change.
//
// It is put back only once the chunks with it are lost, not while one is on its way: a chunk that arrives is applied (the pick
// takes any chunk whose first <= applied + 1 and whose last is past it), so a second chunk with the state on and the
// finish would begin and finish the state again on the client after its own finish, playing the m_onFinishedPlug's effects
// twice. Acknowledged is enough: a chunk carrying a finish due by the next frame is C = 1 (Frames: a body's are, but for a
// plain acknowledgement, which a chunk with a finish never is), and the apply refuses every chunk while +0x733 is set,
// which the replay of a C = 1 chunk sets and only clears after the step's instance loop, so no later chunk
// replaces its events in the step that applies it; the enqueue deletes a queued chunk only for a newer one that covers
// it, which a delta built after the acknowledgement does not (it starts past it).
//
// The carry ends without an acknowledgement when its instance is gone or the state began again with no finish queued (another
// activation).
func (d *deltaBuild) carryFinishes(cmfd int) {
	s := d.b.Stream
	snap := d.snap
	next := s.last + 1 // the number this delta gets (Stream.Delta)
	for id, events := range snap.Events {
		for _, e := range events {
			if !e.Finish {
				continue
			}
			key := StateKey{id, e.State}
			if info, ok := snap.States.Get(key); ok && info.Active {
				if c := s.finishes[key]; c == nil || c.time != e.Time {
					if s.finishes == nil {
						s.finishes = map[StateKey]*finishCarry{}
					}
					s.finishes[key] = &finishCarry{info: info, time: e.Time, param: e.Param, chunks: map[int]bool{}}
				}
			}
		}
	}
	if len(s.finishes) == 0 {
		return
	}
	var out *Snapshot
	for _, key := range slices.SortedFunc(maps.Keys(s.finishes), func(a, b StateKey) int { return comparePair(a, b) }) {
		c := s.finishes[key]
		if d.base != nil && holdsFinish(d.base, key, c.time) {
			delete(s.finishes, key) // acknowledged
			continue
		}
		if _, live := snap.Instances[key[0]]; !live {
			delete(s.finishes, key)
			continue
		}
		if holdsFinish(snap, key, c.time) {
			c.chunks[next] = false // still queued: it rides as captured
			continue
		}
		if now, ok := snap.States.Get(key); ok && now.Active {
			delete(s.finishes, key) // begun again, with no finish queued
			continue
		}
		if !c.allLost() {
			continue // a chunk with it may still arrive
		}
		if out == nil {
			copied := *snap
			copied.captured = false
			copied.States = TableOf(slices.Clone(snap.States.Flat()))
			copied.Events = maps.Clone(snap.Events)
			if copied.Events == nil {
				copied.Events = map[int][]statescript.EventWire{}
			}
			out = &copied
		}
		out.States.Set(key, c.info)
		events := slices.Clone(out.Events[key[0]])
		out.Events[key[0]] = append(events, statescript.EventWire{Time: max(c.time, (cmfd+1)*d.b.FrameMS), State: key[1], Finish: true, Param: c.param})
		c.chunks[next] = false
	}
	if out != nil {
		d.snap, d.carried = out, true
	}
}

// allLost reports whether every chunk that carried the finish is lost.
func (c *finishCarry) allLost() bool {
	for _, lost := range c.chunks {
		if !lost {
			return false
		}
	}
	return true
}

// loseFinishes marks the chunk lost in every finish it carried.
func (s *Stream) loseFinishes(last int) {
	for _, c := range s.finishes {
		if _, ok := c.chunks[last]; ok {
			c.chunks[last] = true
		}
	}
}

// holdsFinish reports whether a snapshot has the state's finish at or after time among its events.
func holdsFinish(snap *Snapshot, key StateKey, time int) bool {
	for _, e := range snap.Events[key[0]] {
		if e.Finish && e.State == key[1] && e.Time >= time {
			return true
		}
	}
	return false
}

// finishDue reports whether an owner chunk built at CmFD from snap carries a finish of the stream (carryFinishes) that is due by
// the frame after it or already ran on the server: such a chunk goes as C = 1 (Frames), so that no later chunk is applied in the
// client's step that applies it (+0x733) and its events are the ones that step runs. A finish queued further ahead rides in C = 0
// chunks too: each chunk until the acknowledgement carries it, so one that replaces another's events in a pick carries it again.
//
// Only a chunk that carries the finish: the snapshot still holds it queued, or every chunk that carried it is lost, so this one
// puts it back (carryFinishes). A finish the server already ran rides in no delta while a chunk with it is on its way, and the
// carry waits a round trip for that chunk's acknowledgement; every owner chunk of that wait went as C = 1 (s191: a controller
// at a 16-frame trip got 17 in a row at a hero select pick), each undoing the client's records of the controller and
// re-simulating them, which makes and removes no cosmetic entity, so the hero select previews stayed in the world.
func (b *BodyScript) finishDue(cmfd int, snap *Snapshot) bool {
	for key, c := range b.Stream.finishes {
		if c.time > (cmfd+2)*b.FrameMS {
			continue
		}
		if snap == nil || holdsFinish(snap, key, c.time) {
			return true
		}
		if _, live := snap.Instances[key[0]]; !live {
			continue // the carry ends (carryFinishes)
		}
		if now, ok := snap.States.Get(key); ok && now.Active {
			continue // begun again with no finish queued: the carry ends
		}
		if c.allLost() {
			return true // put back on (carryFinishes)
		}
	}
	return false
}
