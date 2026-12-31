// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// meiAtPing is Mei casting Ice Wall (press 0x10, confirm with the primary) and Blizzard (ultimate, then the throw) among two foes,
// her client trip ticks away (ackDelay). lost, when set, says which of her body's owner chunks the network loses (by chunk
// number): her client never applies them, and the stream is told Lost. Each tick her client is checked against what the newest
// chunk it applied leaves it with (agree). It returns the owner chunks' bits in the 2 s of storm after the throw's first second.
func meiAtPing(t *testing.T, trip int, lost func(chunk int) bool) []int {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"A", tankHero, 1}, sceneHero{"B", tankHero, 1})
	mei, a, b := s.order[0], s.order[1], s.order[2]
	s.placeFrom(mei, mei, [3]float64{0, 0, 30})
	s.placeFrom(a, mei, [3]float64{-2, 0, 8})
	s.placeFrom(b, mei, [3]float64{2, 0, 8})
	stream := mei.bodyScript.Stream
	isLost := func(u *world.EntityUpdate) bool {
		return lost != nil && u.Entity == stream.Entity && u.Chunk != nil && !u.Resend && lost(u.ChunkLast)
	}
	s.a.ackDelay(mei, trip, isLost)
	box := s.a.boxes[mei]
	view := clientview.New(&decode.Decoder{Codecs: s.a.m.deps.Encoder.Codecs, Graphs: s.a.m.deps.Graphs})
	view.Names = s.a.m.deps.Names
	view.Fail = func(format string, args ...any) { t.Fatalf("Mei's client: "+format, args...) }
	read := 0 // from the setup on: her full frame and first owner frame go behind her create, before any acknowledgement
	var bits []int
	measure, checked := false, 0
	agree := func() {
		for ; read < len(box.entities); read++ {
			u := box.entities[read]
			if u.Entity != stream.Entity || u.Chunk == nil {
				continue
			}
			if measure {
				bits = append(bits, u.Chunk.Len())
			}
			if isLost(u) {
				continue
			}
			if err := view.Take(clientview.Sent{Tick: box.ticks[read], Update: u}); err != nil {
				t.Fatalf("tick %d: %v", box.ticks[read], err)
			}
		}
		if e := view.Entity(stream.Entity); e == nil || e.Body == nil || e.Body.Applied != stream.Last() {
			return // the newest chunk is lost, or refused after a lost one: the client holds an older one
		}
		checked++
		body := view.Entity(stream.Entity).Body
		snap := stream.LastSent()
		for _, entry := range snap.Vars.Flat() {
			key, want := entry.Key, entry.Value.Value
			got, ok := body.Vars[[2]int(key)]
			if !ok || !sameOnWire(got, want) {
				t.Fatalf("tick %d, chunk %d: Mei's client has var %v = %v (held %v), the chunk leaves it with %v", s.a.tick, stream.Last(), key, got, ok, want)
			}
		}
		for _, entry := range snap.States.Flat() {
			key, want := entry.Key, entry.Value.Active
			if got := body.States[[2]int(key)]; got != want {
				t.Fatalf("tick %d, chunk %d: Mei's client has state %v on %v, the chunk leaves it with %v", s.a.tick, stream.Last(), key, got, want)
			}
		}
	}
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	step := func(seconds float64, in input) {
		for i := 0; i < int(seconds/0.016); i++ {
			s.drive(0.016, actor{mei, steady(in)}, idle(a), idle(b))
			agree()
		}
	}
	step(0.5, input{pitch: 2500})
	for i := 0; i < 8; i++ { // taps of the primary shorter than a round trip: states on and off again before any acknowledgement
		step(0.048, input{buttons: btnPrimary, held: true, pitch: 2500})
		step(0.048, input{pitch: 2500})
	}
	step(0.5, input{pitch: 2500})
	step(0.05, input{buttons: btnAbility2, held: true, pitch: 2500})
	step(0.3, input{pitch: 2500})
	step(0.05, input{buttons: btnPrimary, held: true, pitch: 2500})
	step(1, input{pitch: 2500})
	if len(s.madeOf(iceWallPillar)) == 0 {
		t.Fatal("Ice Wall stood no piece")
	}
	if _, err := s.a.m.FillUltimate(mei, 1); err != nil {
		t.Fatal(err)
	}
	step(0.3, input{pitch: 4000, held: true})
	step(0.1, input{buttons: btnUltimate, pitch: 4000, held: true})
	step(0.5, input{pitch: 4000, held: true})
	step(0.1, input{buttons: btnPrimary, pitch: 4000, held: true})
	step(1, input{pitch: 4000, held: true})
	measure = true
	step(2, input{pitch: 4000, held: true})
	if testing.Verbose() {
		fmt.Printf("trip %d: the client was checked after %d chunks\n", trip, checked)
	}
	return bits
}

// sameOnWire compares a value the client read with the server's: a float goes as a 32-bit one.
func sameOnWire(got, want expr.Value) bool {
	if g, ok := got.(float64); ok {
		if w, ok := want.(float64); ok {
			return g == w || math.Abs(g-w) <= 1e-5*math.Max(1, math.Abs(w))
		}
	}
	return expr.Same(got, want)
}

func mean(xs []int) float64 {
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return float64(sum) / float64(max(1, len(xs)))
}

// Catches: an owner delta at a high ping carrying every key the body ever changed (G10: Mei's own body delta 9.5 kbit a tick
// after Blizzard at 230 ms, live 2026-11-03; 300 kbit/s for one body, two datagrams a tick). A stream counted as carried
// (Touched) every key a chunk carried, and a delta carries the carried keys again: with a chunk going before the last one was
// acknowledged, each new chunk carried the key because the unacknowledged ones did, forever. In the storm the delta at a
// 230 ms trip is about as long as one whose chunks are each acknowledged before the next goes.
func TestAnOwnerDeltaAtAHighPingCarriesOnlyWhatChangedSinceTheAcknowledgedChunk(t *testing.T) {
	t.Parallel()
	near := mean(meiAtPing(t, 0, nil))
	far := mean(meiAtPing(t, pingTrip, nil))
	t.Logf("owner chunk in the storm: %.0f bits acknowledged at once, %.0f bits at a %d-tick trip", near, far, pingTrip)
	if far > 1.5*near+200 {
		t.Errorf("at a %d-tick trip the owner chunk is %.0f bits in the storm, acknowledged at once %.0f: it carries keys no chunk since the acknowledged one changed", pingTrip, far, near)
	}
}

// Every chunk a client applies at 230 ms, a third of them lost, leaves it with what the server says it does: a key carried no
// more once no unacknowledged chunk changes it is one every snapshot the client may hold agrees on.
func TestAnOwnerDeltaAtAHighPingWithLossLeavesTheClientWithItsSnapshot(t *testing.T) {
	t.Parallel()
	bits := meiAtPing(t, pingTrip, func(chunk int) bool { return chunk%3 == 0 })
	if testing.Verbose() {
		fmt.Printf("owner chunk with loss: %.0f bits\n", mean(bits))
	}
}
