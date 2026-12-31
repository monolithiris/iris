// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math/rand"
	"testing"

	"openwatch/internal/bits"
)

// What a stream keeps of its chunks' keys is always what gathering them from the chunks would find, whatever order they go and
// arrive in, repeats and an acknowledgement of an old or unknown chunk included.
func TestCarriedKeysAreThoseOfThePendingChunks(t *testing.T) {
	r := rand.New(rand.NewSource(174))
	for round := 0; round < 300; round++ {
		s := NewStream(1)
		for step := 0; step < 200; step++ {
			if r.Intn(3) == 0 {
				s.Arrived(s.Last() - r.Intn(8) + 2)
			} else {
				keys := KeySet{}
				for i := r.Intn(5); i > 0; i-- {
					keys[Key{Kind: KeyKind(1 + r.Intn(4)), A: r.Intn(3), B: r.Intn(3)}] = true
				}
				s.Delta(&bits.Writer{}, newSnapshot(0), keys)
			}
			want := map[Key]int32{}
			for _, e := range s.pending.list {
				for _, key := range e.p.keys.all() {
					want[key]++
				}
			}
			got := s.Touched()
			if len(got) != len(want) {
				t.Fatalf("round %d step %d: %d keys, the chunks carry %d", round, step, len(got), len(want))
			}
			for key, n := range want {
				if got[key] != n {
					t.Fatalf("round %d step %d: %v counted %d, the chunks carry it %d times", round, step, key, got[key], n)
				}
			}
		}
	}
}

// Streams sent each tick's frame through one Twin (DeltaTwin) get the records and keep the keys that streams sent it by Delta do,
// whatever each one acknowledged, though the streams that stand alike share one chunk and one list of changed keys. A quiet tick
// sends the last tick's frame through the last tick's Twin (a quiet snapshot keeps its share), after a twin's list went back as
// room; the lists do go back.
func TestTwinStreamsMatchPlainOnes(t *testing.T) {
	r := rand.New(rand.NewSource(174))
	recycled := 0
	for round := 0; round < 100; round++ {
		var twins, plain [4]*Stream
		for i := range twins {
			twins[i], plain[i] = NewStream(1), NewStream(1)
		}
		var twin Twin
		var snap *Snapshot
		var keys KeySet
		var frame *bits.Writer
		for tick := 0; tick < 60; tick++ {
			for i := range twins {
				if r.Intn(3) == 0 {
					last := twins[i].Last() - r.Intn(4)
					twins[i].Arrived(last)
					plain[i].Arrived(last)
				}
			}
			if quiet := snap != nil && r.Intn(3) == 0; !quiet {
				snap = newSnapshot(tick)
				for id := r.Intn(4); id > 0; id-- {
					snap.Instances[id] = InstanceInfo{Graph: r.Intn(2)}
				}
				keys = KeySet{}
				for i := r.Intn(5); i > 0; i-- {
					keys[Key{Kind: []KeyKind{KindInstance, KindRM}[r.Intn(2)], A: r.Intn(4), C: tick + r.Intn(3)}] = true
				}
				frame = &bits.Writer{}
				frame.Bits(uint64(tick), 8)
				twin = Twin{}
			}
			if room := listRooms.Get().(*changedKeys); cap(room.keys) > 0 {
				if len(room.keys) != 0 {
					t.Fatalf("round %d tick %d: a list in the rooms holds %v", round, tick, room.keys)
				}
				recycled++
				keepList(room)
			}
			for i := range twins {
				if r.Intn(4) == 0 {
					continue // not sent this tick
				}
				a, b := twins[i].DeltaTwin(frame, snap, keys, &twin), plain[i].Delta(frame, snap, keys)
				ab, _ := a.Chunk.Bytes()
				bb, _ := b.Chunk.Bytes()
				if string(ab) != string(bb) || a.ChunkFirst != b.ChunkFirst || a.ChunkLast != b.ChunkLast {
					t.Fatalf("round %d tick %d stream %d: twin chunk %d..%d %x, plain %d..%d %x", round, tick, i, a.ChunkFirst, a.ChunkLast, ab,
						b.ChunkFirst, b.ChunkLast, bb)
				}
			}
			for i := range twins {
				got, want := twins[i].Touched(), plain[i].Touched()
				if len(got) != len(want) || twins[i].LastSent() != plain[i].LastSent() {
					t.Fatalf("round %d tick %d stream %d: twin carries %v, plain %v", round, tick, i, got, want)
				}
				for key, n := range want {
					if got[key] != n {
						t.Fatalf("round %d tick %d stream %d: %v carried %d times, plain %d", round, tick, i, key, got[key], n)
					}
				}
			}
		}
	}
	if recycled == 0 {
		t.Fatal("no twin's list went back as room")
	}
}

// A lost newest chunk asks for a delta at once (NewestLost); one that could not be sent at all (Dropped, too big for a datagram)
// does not, or the stream would build and drop it again every tick.
func TestOnlyALostNewestChunkAsksForADeltaAtOnce(t *testing.T) {
	for _, c := range []struct {
		name    string
		lose    func(s *Stream, last int)
		resends bool
	}{
		{"lost", (*Stream).Lost, true},
		{"dropped", (*Stream).Dropped, false},
	} {
		s := NewStream(1)
		s.last = 5
		s.pending.put(5, pendingChunk{snapshot: &Snapshot{}, first: 1})
		if s.NewestLost() {
			t.Fatalf("%s: a chunk on its way asks for a delta", c.name)
		}
		c.lose(s, 5)
		if got := s.NewestLost(); got != c.resends {
			t.Errorf("%s: NewestLost %v, want %v", c.name, got, c.resends)
		}
	}
}

// A state a lost chunk turned on is owed (Owed) only while the client cannot have it: not while another chunk on its way has it
// on, nor on an owner's stream; a chunk with it on that arrives pays it, and it is given up maxOwedTicks after it was first owed.
func TestALostChunksStateIsOwedUntilAChunkWithItOnArrives(t *testing.T) {
	key := StateKey{7, 2}
	snap := func(on bool) *Snapshot {
		s := &Snapshot{Instances: map[int]InstanceInfo{7: {Graph: 0x18EB}}}
		s.States.Put(key, StateInfo{Class: "effect", Active: on})
		return s
	}
	stream := func() *Stream {
		s := NewStream(1)
		s.base, s.baseLast, s.last = snap(false), 4, 6
		s.pending.put(5, pendingChunk{snapshot: snap(true), first: 5})
		s.pending.put(6, pendingChunk{snapshot: snap(true), first: 5})
		return s
	}

	s := stream()
	s.Lost(5)
	if s.Owed() != nil {
		t.Fatal("owed while chunk 6, on its way, has it on")
	}
	s.Lost(6)
	if owed := s.Owed(); !owed[key].Active || !s.OwesUnsent() {
		t.Fatalf("owed %v after every chunk with it on was lost", owed)
	}
	s.last = 7
	s.pending.put(7, pendingChunk{snapshot: snap(true), first: 5}) // the delta that carries it on (observers' owe)
	if s.OwesUnsent() {
		t.Error("a delta with it on is on its way, yet another must go")
	}
	s.Arrived(7)
	if s.Owed() != nil {
		t.Error("still owed after a chunk with it on arrived")
	}

	s = stream()
	s.Lost(5)
	s.Lost(6)
	s.ExpireOwed(100)
	s.ExpireOwed(100 + maxOwedTicks)
	if s.Owed() == nil {
		t.Fatal("given up before maxOwedTicks")
	}
	s.ExpireOwed(101 + maxOwedTicks)
	if s.Owed() != nil {
		t.Error("still owed past maxOwedTicks")
	}

	s = stream()
	s.cmfd = 3 // an owner's stream
	s.Lost(5)
	s.Lost(6)
	if s.Owed() != nil {
		t.Error("an owner's stream owes its client a state it runs itself")
	}

	s = stream()
	s.Lost(5)
	s.Dropped(6) // too big for a datagram: a delta forcing its states on would be dropped again
	if s.Owed() != nil || s.OwesUnsent() {
		t.Errorf("owed %v after a chunk that could not be sent", s.Owed())
	}
}
