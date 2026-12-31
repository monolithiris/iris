// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/testutil"
)

// Catches: a reel seen from a client whose Sigma is a bot (no client: a bot's Play of the Game is cut from the first client's
// views, potgCut) that loses the barrier's throw. User 2026-11-09 (s193b): in an Orisa bot's Play of the Game the barrier stood
// on Sigma for the whole replay. The reel must carry, for the pet 0x2D25, a record held on Sigma at the window's start, then
// records with no parent once he throws it, and its statescript as a full chunk then deltas that apply in order (first <=
// applied + 1). The viewer's acknowledgements lag (every 7 ticks, the newest 3 updates unacknowledged), as a live client's.
func TestABotSigmasThrowReachesAClientsReel(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
		d.Collision = floorLibrary(t, practice([2]int{1, 1}))
		d.Messages = codec
	}, sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	a.Attach(nil) // Sigma as a bot
	acked := 0
	s.a.onTick = func() {
		if s.a.m.tick%7 == 0 {
			box := s.a.boxes[foe]
			for ; acked < len(box.entities)-3; acked++ {
				if u := box.entities[acked]; u.Stream != nil {
					if ar, ok := u.Stream.(interface{ Arrived(int) }); ok {
						ar.Arrived(u.ChunkLast)
					}
				}
			}
		}
		s.a.m.RemoteMovements(foe)
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{30, 0, 0})
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	tick := func(n int, in input) {
		for i := 0; i < n; i++ {
			s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		}
	}
	held := s.a.m.tick
	tick(30, input{buttons: btnSecondary, held: true})
	tick(155, input{})
	var barrier uint32
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x2D25 && !e.Gone() {
			barrier = e.ID
		}
	}
	if barrier == 0 {
		t.Fatal("no barrier pet 0x2D25")
	}
	data, err := s.a.m.cutReel(foe, a.body, held-10, s.a.m.tick, codec)
	if err != nil || data == nil {
		t.Fatalf("reel: %v", err)
	}
	r, err := servertest.ReadReelWith(data, codec)
	if err != nil {
		t.Fatal(err)
	}
	applied, heldFirst, free := -1, false, 0
	for i, f := range r.Frames {
		for _, e := range f.Records {
			if e.Entity != barrier {
				continue
			}
			if c := e.Chunk; c != nil {
				switch {
				case c.First == 0:
					applied = c.Last()
				case applied < 0 || c.First > applied+1:
					t.Errorf("frame %d: the barrier's chunk %d+%d does not apply after %d", i, c.First, c.Span, applied)
				default:
					applied = max(applied, c.Last())
				}
			}
			if m := e.Movement; m != nil {
				if i == 1 {
					heldFirst = m.Parent != nil && m.Parent.Entity == a.body
				} else if m.Parent == nil {
					free++
				}
			}
		}
	}
	if applied < 0 {
		t.Error("no full chunk of the barrier")
	}
	if !heldFirst {
		t.Error("the barrier's first record is not held on Sigma")
	}
	if free == 0 {
		t.Error("no record of the thrown barrier (no parent) in the reel")
	}
}
