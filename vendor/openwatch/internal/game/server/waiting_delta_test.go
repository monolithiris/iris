// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

func deltaOf(entity uint32, stream any, last int) *world.EntityUpdate {
	chunk := &bits.Writer{}
	chunk.Bits(uint64(last), 16)
	return &world.EntityUpdate{Entity: entity, Chunk: chunk, ChunkLast: last, Stream: stream}
}

func lastsOf(c *Client) []int {
	var out []int
	for _, u := range c.entities {
		out = append(out, u.ChunkLast)
	}
	return out
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A delta takes the place of its stream's delta that waits: the queue keeps one per stream, in the order the streams first waited,
// each the newest. At the queue's end a stream that sends every tick would never reach the front.
func TestADeltaTakesThePlaceOfItsStreamsWaitingOne(t *testing.T) {
	a, b := new(int), new(int)
	c := &Client{}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 1), deltaOf(2, b, 2)})
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 3), deltaOf(2, b, 4)})
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 5)})
	if got := lastsOf(c); !sameInts(got, []int{5, 4}) {
		t.Fatalf("waiting chunks %v, want [5 4]", got)
	}
	if c.entities[0].Entity != 1 || c.entities[1].Entity != 2 {
		t.Fatalf("the places moved: entities %d, %d", c.entities[0].Entity, c.entities[1].Entity)
	}
}

// Nothing but a delta of the same stream is replaced, and nothing replaces across a record of the entity that came between.
func TestOnlyAWaitingDeltaOfTheSameStreamIsReplaced(t *testing.T) {
	a, b := new(int), new(int)
	full := func(entity uint32, last int) *world.EntityUpdate {
		u := deltaOf(entity, a, last)
		u.Resend = true
		return u
	}
	destroy := func(entity uint32) *world.EntityUpdate {
		u := world.NewEntityUpdate(entity)
		u.Op = world.OpDestroy
		return u
	}
	for _, tc := range []struct {
		name    string
		updates []*world.EntityUpdate
		want    int
	}{
		{"a full frame stays, and the delta goes after it", []*world.EntityUpdate{full(1, 1), deltaOf(1, a, 2)}, 2},
		{"a full frame after a delta goes after it", []*world.EntityUpdate{deltaOf(1, a, 1), full(1, 2), deltaOf(1, a, 3)}, 3},
		{"another stream of the entity", []*world.EntityUpdate{deltaOf(1, a, 1), deltaOf(1, b, 2)}, 2},
		{"a destroy between them", []*world.EntityUpdate{deltaOf(1, a, 1), destroy(1), deltaOf(1, a, 2)}, 3},
		{"no stream", []*world.EntityUpdate{deltaOf(1, nil, 1), deltaOf(1, nil, 2)}, 2},
	} {
		c := &Client{}
		c.QueueEntities(tc.updates)
		if len(c.entities) != tc.want {
			t.Errorf("%s: %d records wait, want %d", tc.name, len(c.entities), tc.want)
		}
	}
}

// A delta that went is not replaced: the next one goes after it.
func TestADeltaThatWentIsNotReplaced(t *testing.T) {
	a := new(int)
	c := &Client{}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 1)})
	sent := c.entities[0]
	done := c.takeQueued(nil, world.Written{Sent: []int{0}}, c.entities)
	if len(done) != 1 || done[0] != sent || len(c.entities) != 0 {
		t.Fatalf("done %d, %d wait", len(done), len(c.entities))
	}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 2)})
	if sent.ChunkLast != 1 || !sameInts(lastsOf(c), []int{2}) {
		t.Fatalf("the one in flight says %d, waiting %v", sent.ChunkLast, lastsOf(c))
	}
}

// longDelta is a delta of a chunk that goes in parts: about two datagrams' worth, as Mei's owner body under Blizzard (9.6 kbit).
func longDelta(entity uint32, stream any, last int) *world.EntityUpdate {
	long := &bits.Writer{}
	for range maxPayload + maxPayload/2 {
		long.Bits(0xA5, 8)
	}
	return &world.EntityUpdate{Entity: entity, Chunk: wholeChunk(long), ChunkLast: last, Stream: stream}
}

// A delta in parts takes the place of its stream's waiting delta, whole or in parts, while none of its parts went.
func TestADeltaInPartsTakesTheWaitingPlace(t *testing.T) {
	a, b := new(int), new(int)
	c := loggingClient()
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 1), deltaOf(2, b, 2)})
	c.QueueEntities([]*world.EntityUpdate{longDelta(1, a, 3)})
	if got := lastsOf(c); !sameInts(got, []int{3, 3, 2}) {
		t.Fatalf("waiting chunks %v, want [3 3 2]: the parts in the whole one's place", got)
	}
	c.QueueEntities([]*world.EntityUpdate{longDelta(1, a, 4)})
	if got := lastsOf(c); !sameInts(got, []int{4, 4, 2}) {
		t.Fatalf("waiting chunks %v, want [4 4 2]", got)
	}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, a, 5)})
	if got := lastsOf(c); !sameInts(got, []int{5, 2}) {
		t.Fatalf("waiting chunks %v, want [5 2]", got)
	}
}

// A delta in parts with a part gone keeps its other parts, so the client can join it; the next delta goes after it.
func TestADeltaWithAPartGoneKeepsItsParts(t *testing.T) {
	a := new(int)
	c := loggingClient()
	c.QueueEntities([]*world.EntityUpdate{longDelta(1, a, 1)})
	rest := c.entities[1]
	c.takeQueued(nil, world.Written{Sent: []int{0}}, c.entities)
	c.QueueEntities([]*world.EntityUpdate{longDelta(1, a, 2)})
	if c.entities[0] != rest || !sameInts(lastsOf(c), []int{1, 2, 2}) {
		t.Fatalf("waiting chunks %v, want the rest of 1 then 2's parts", lastsOf(c))
	}
	c.QueueEntities([]*world.EntityUpdate{longDelta(1, a, 3)})
	if c.entities[0] != rest || !sameInts(lastsOf(c), []int{1, 3, 3}) {
		t.Fatalf("waiting chunks %v, want the rest of 1 then 3's parts", lastsOf(c))
	}
}

// A stream whose delta goes in two parts every tick, with a frame taking one record a tick, keeps the queue bounded, and the client
// gets every chunk it starts whole. Before, each delta went behind the last: the queue grew a record a tick and the game was dropped
// at 2048 (Mei's Blizzard at 230 ms, live 2026-11-03 13:01:17).
func TestADeltaInPartsEveryTickKeepsTheQueueBounded(t *testing.T) {
	a := new(int)
	c := loggingClient()
	started := map[int]int{}
	most := 0
	const ticks = maxQueuedEntities + 200
	for tick := 1; tick <= ticks; tick++ {
		c.QueueEntities([]*world.EntityUpdate{longDelta(1, a, tick)})
		if c.overfull {
			t.Fatalf("tick %d: the game is dropped", tick)
		}
		most = max(most, len(c.entities))
		for _, u := range c.takeQueued(nil, world.Written{Sent: []int{0}}, c.entities) {
			started[u.ChunkLast]++
		}
	}
	if most > 4 {
		t.Fatalf("at most %d records waited, want a few", most)
	}
	whole := 0
	for last, n := range started {
		if n != 2 && !(n == 1 && last >= ticks-1) {
			t.Fatalf("chunk %d: %d of its 2 parts went", last, n)
		}
		whole++
	}
	if whole < ticks/2 {
		t.Fatalf("%d chunks went in %d ticks, want one every two ticks", whole, ticks)
	}
}

// wholeChunk is a chunk in the form statescript.Parts can split: its header around the payload.
func wholeChunk(payload *bits.Writer) *bits.Writer { return statescript.Chunk(payload, 1, 1) }

// loggingClient is a client whose lines go nowhere: QueueEntities says when a chunk goes in parts.
func loggingClient() *Client {
	s := &Server{cfg: Config{Log: quietLog{}}}
	return &Client{server: s, runner: &runner{server: s}, addr: &net.UDPAddr{}, player: namedPlayer{}}
}

type namedPlayer struct{ Player }

func (namedPlayer) Name() string { return "P" }

type quietLog struct{}

func (quietLog) Infof(string, ...any) {}
func (quietLog) Warnf(string, ...any) {}

// acks is a stream whose chunks in it are owner acks (driver.Stream.AckOnly), and that notes the chunks lost.
type acks struct {
	ack  map[int]bool
	lost []int
}

func (s *acks) AckOnly(last int) bool { return s.ack[last] }
func (s *acks) Lost(last int)         { s.lost = append(s.lost, last) }

// A delta that begins past a waiting one of its stream (driver.Stream.Join: two command frames between two ticks) goes after it,
// as the client takes both; a later one from the base covers both and takes the place of both.
func TestADeltaThatBeginsPastAWaitingOneGoesAfterIt(t *testing.T) {
	s := &acks{}
	c := &Client{}
	from := func(first, last int) *world.EntityUpdate {
		u := deltaOf(1, s, last)
		u.ChunkFirst = first
		return u
	}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(2, new(int), 9), from(5, 7)})
	c.QueueEntities([]*world.EntityUpdate{from(6, 8)})
	if got := lastsOf(c); !sameInts(got, []int{9, 7, 8}) || len(s.lost) != 0 {
		t.Fatalf("waiting chunks %v, lost %v: want [9 7 8], none lost", got, s.lost)
	}
	c.QueueEntities([]*world.EntityUpdate{from(5, 9)})
	if got := lastsOf(c); !sameInts(got, []int{9, 9}) || !sameInts(s.lost, []int{7, 8}) || c.entities[1].Entity != 1 {
		t.Fatalf("waiting chunks %v, lost %v: want entity 2's 9 then 1's 9 in 7's place, 7 and 8 lost", got, s.lost)
	}
}

// An owner ack does not take a waiting data delta's place: it begins past that delta, so a client without it cannot take the ack
// either. The ack goes unsent (lost) and the data delta waits on; a later data delta still takes its place.
func TestAnAckDoesNotTakeAWaitingDataDeltasPlace(t *testing.T) {
	s := &acks{ack: map[int]bool{2: true}}
	c := &Client{}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, s, 1)})
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, s, 2)})
	if got := lastsOf(c); !sameInts(got, []int{1}) || !sameInts(s.lost, []int{2}) {
		t.Fatalf("waiting chunks %v, lost %v: want [1] waiting and the ack 2 lost", got, s.lost)
	}
	c.QueueEntities([]*world.EntityUpdate{deltaOf(1, s, 3)})
	if got := lastsOf(c); !sameInts(got, []int{3}) || !sameInts(s.lost, []int{2, 1}) {
		t.Fatalf("waiting chunks %v, lost %v: want [3] waiting, 1 lost after 2", got, s.lost)
	}
}
