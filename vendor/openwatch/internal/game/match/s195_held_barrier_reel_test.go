// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// Catches (s195, public match AD60, Route 66: in an Orisa bot's Play of the Game the bot Sigma's held barrier stood upright and
// visible in front of him): a reel cut from a client's views, an ally's or a foe's, after the bot Sigma died and respawned
// , and with the window
// starting long after the pet's last chunk, must open with the pet's create, its word with bit 9 (in the create or the update
// the snapshot replays) and its statescript as a full chunk (0x1A2A's Set Invisible n51 then runs in the replay world).
func TestS195AReelHoldsSigmasRespawnedHeldBarrierHidden(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	for _, team := range []int{0, 1} {
		s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) {
			d.Collision = floorLibrary(t, practice([2]int{2, 1}))
			d.Messages = codec
		}, sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", tankHero, team})
		a, viewer := s.order[0], s.order[1]
		acked := 0
		s.a.onTick = func() {
			if s.a.m.tick%7 == 0 { // lagging acknowledgements, as a live client's
				box := s.a.boxes[viewer]
				for ; acked < len(box.entities)-3; acked++ {
					if u := box.entities[acked]; u.Stream != nil {
						if ar, ok := u.Stream.(interface{ Arrived(int) }); ok {
							ar.Arrived(u.ChunkLast)
						}
					}
				}
			}
			s.a.m.RemoteMovements(viewer)
		}
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(viewer, a, [3]float64{30, 0, 0})
		s.drive(3, actor{a, steady(input{})}, actor{viewer, steady(input{})})
		if !s.a.m.combat.Kill(a, nil) {
			t.Fatal("the kill of Sigma was refused")
		}
		s.drive(2, actor{viewer, steady(input{})})
		s.a.m.controllerRespawn(a, nodes.RespawnRequest{Controller: a.entity, Targets: []uint32{a.body}})
		a.Attach(nil) // a bot from here on
		s.drive(20, actor{a, steady(input{})}, actor{viewer, steady(input{})})
		var barrier uint32
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2D25 && !e.Gone() && !e.Died() {
				barrier = e.ID
			}
		}
		if barrier == 0 {
			t.Fatalf("team %d: no held barrier pet after the respawn", team)
		}
		data, err := s.a.m.cutReel(viewer, a.body, s.a.m.tick-60, s.a.m.tick, codec)
		if err != nil || data == nil {
			t.Fatalf("reel: %v", err)
		}
		r, err := servertest.ReadReelWith(data, codec)
		if err != nil {
			t.Fatal(err)
		}
		created, concealed, full := false, false, false
		for _, e := range r.Frames[0].Records {
			if e.Entity != barrier {
				continue
			}
			if e.Op == world.OpCreate && e.Create != nil {
				created = true
				if w, ok := e.Create.Components.Uint(26, 0); ok && w&0x200 != 0 {
					concealed = true
				}
			}
			if e.Update != nil {
				if w, ok := e.Update.Uint(26, 0); ok && w&0x200 != 0 {
					concealed = true
				}
			}
			if e.Chunk != nil && e.Chunk.First == 0 {
				full = true
			}
		}
		if !created || !concealed || !full {
			t.Errorf("team %d: the reel's first frame: create %v, word bit 9 %v, full chunk %v", team, created, concealed, full)
		}
	}
}
