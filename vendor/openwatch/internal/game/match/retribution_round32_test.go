// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/decode"
)

// Round 32 (docs/RETRIBUTION.md).

// clientCopies are the statescript of entities as one client has them, from the chunks its box was sent.
type clientCopies struct {
	t      testing.TB
	box    *testBox
	dec    *decode.Decoder
	heroes map[uint32]uint64 // entity -> its hero, for its initial graphs
	bodies map[uint32]*decode.ClientBody
	read   int
}

func newClientCopies(t testing.TB, a *bench, viewer *Player, heroes map[uint32]uint64) *clientCopies {
	return &clientCopies{t: t, box: a.boxes[viewer], dec: &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs},
		heroes: heroes, bodies: map[uint32]*decode.ClientBody{}}
}

// apply reads the chunks sent since the last call, the way the transport hands them on.
func (c *clientCopies) apply() {
	c.t.Helper()
	for ; c.read < len(c.box.entities); c.read++ {
		u := c.box.entities[c.read]
		if stream, ok := u.Stream.(interface{ Arrived(int) }); ok {
			stream.Arrived(u.ChunkLast)
		}
		hero, ok := c.heroes[u.Entity]
		if !ok || u.Chunk == nil {
			continue
		}
		body := c.bodies[u.Entity]
		if body == nil {
			var err error
			if body, err = c.dec.BodyForHero(hero); err != nil {
				c.t.Fatal(err)
			}
			c.bodies[u.Entity] = body
		}
		raw, _ := u.Chunk.Bytes()
		if _, err := body.Apply(raw, u.Chunk.Len()); err != nil {
			c.t.Fatalf("the client cannot read %08X's chunk: %v", u.Entity, err)
		}
	}
}

// on reports whether the entity's copy has a state of an instance of the graph on.
func (c *clientCopies) on(entity uint32, index, state int) bool {
	b := c.bodies[entity]
	if b == nil {
		return false
	}
	for id, g := range b.Instances {
		if g == index && b.On()[[2]int{id, state}] {
			return true
		}
	}
	return false
}
