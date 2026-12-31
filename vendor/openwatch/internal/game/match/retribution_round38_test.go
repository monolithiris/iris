// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// Round 38 (docs/RETRIBUTION.md).

// Catches (the extraction dropship, live round 37: "the ship we're supposed to get on to end the mission doesn't appear"): the
// dropship object (placeable 1802, graph 0x146E) is created for the clients; on 0xA1A (the landing) its landing clip (n10, state
// 2, 16.67 s) is on in the client's copy, and on the server it ends at the clip's length, so the landed states follow (n17,
// state 9; before, the server knew no length and the landing never ended); on 0xA18 its lift-off clip (n13, state 5) reaches
// the client.
func TestARetributionDropshipLandsAndLeavesForTheClients(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	dec := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Placeable == 1802 {
			ship = r
		}
	}
	if ship == nil {
		t.Fatal("no dropship object (placeable 1802)")
	}
	copyOf := dec.NewClientBody([]int{0x146E})
	read, created := 0, false
	seen := map[int]bool{}
	a.onTick = func() {
		box := a.boxes[p]
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
			if u.Entity != ship.Entity() {
				continue
			}
			created = created || u.Op == world.OpCreate
			if u.Chunk != nil {
				raw, _ := u.Chunk.Bytes()
				if _, err := copyOf.Apply(raw, u.Chunk.Len()); err != nil {
					t.Fatalf("the client cannot read the dropship's chunk: %v", err)
				}
			}
		}
		for key := range copyOf.On() {
			seen[key[1]] = true
		}
	}
	a.runToPlay()
	ship.Comp.SendMessage(guidname.MessageDropshipFlyIn, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
	landed := false
	for end := a.now + 20; a.now < end && !landed; {
		a.live(0.1, p)
		in := ship.Roots[0]
		landed = in.State(9) != nil && in.State(9).Active
	}
	ship.Comp.SendMessage(guidname.MessageDropshipLiftOff, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
	a.live(1, p)
	if !created || !seen[2] || !landed || !seen[5] {
		t.Fatalf("created %v, landing clip on the client %v, landed on the server %v, lift-off on the client %v", created, seen[2],
			landed, seen[5])
	}
}
