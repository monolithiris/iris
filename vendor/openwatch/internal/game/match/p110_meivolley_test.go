// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: owner frames that never give Mei's client Blizzard's made-entity variable (#5875, 0x64A n9 m_out_ProjectileID). Her client
// writes its own projectile's id there (its lease id for the throw's frame: the spawn callback queues it through
// after the frame's update) in none of its records, and its re-run of the throw's frame (n33 writes 0 there, and a
// re-run spawns nothing) leaves 0 until a chunk carries the id: kept from the owner (4b86829a), none did, and Blizzard's
// stacks n17/n27 ("the projectile exists") were off on her client four frames after the throw while on on the server
// (run 20261103-204208 frames 3471/3475 at 230 ms). The owner's frames carry the client's id of the server's entity.
func TestBlizzardsOwnerFramesGiveTheClientsOwnProjectileId(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"A", tankHero, 1})
	mei, a := s.order[0], s.order[1]
	s.placeFrom(mei, mei, [3]float64{0, 0, 30})
	s.placeFrom(a, mei, [3]float64{0, 0, 8})
	s.a.ackDelay(mei, pingTrip, nil)
	stream := mei.bodyScript.Stream
	pro := s.a.m.combat.Projectiles()
	leases := map[uint32]bool{}
	var given []expr.Value
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	step := func(seconds float64, in input) {
		for i := 0; i < int(seconds/0.016); i++ {
			s.drive(0.016, actor{mei, steady(in)}, idle(a))
			for _, shot := range pro.Shots() {
				if shot.Body == mei.Body() && !shot.Local && !shot.Server {
					for _, id := range pro.LeaseIDs(shot.Player, shot.Definition, shot.Frame, shot.Count) {
						leases[id] = true
					}
				}
			}
			snap := stream.LastSent()
			if snap == nil {
				continue
			}
			for _, e := range snap.Vars.Flat() {
				if e.Key[0] != 0 && e.Key[1] == 5875 && snap.Instances[e.Key[0]].Graph == 0x64A {
					if id, ok := e.Value.Value.(expr.Entity); ok && !leases[id.ID] {
						t.Fatalf("Mei's client is given #5875 = %#x, not an id her client gave a projectile (%v)", id.ID, leases)
					}
					given = append(given, e.Value.Value)
				}
			}
		}
	}
	if _, err := s.a.m.FillUltimate(mei, 1); err != nil {
		t.Fatal(err)
	}
	step(0.3, input{pitch: 4000, held: true})
	step(0.1, input{buttons: btnUltimate, pitch: 4000, held: true}) // the throw follows its 0.5 s wait (0x64A n6)
	step(0.5, input{pitch: 4000, held: true})
	step(0.1, input{buttons: btnPrimary, pitch: 4000, held: true})
	step(1, input{pitch: 4000, held: true})
	if len(leases) == 0 {
		t.Fatal("Blizzard's throw made no leased shot")
	}
	for _, v := range given {
		if _, ok := v.(expr.Entity); ok {
			return
		}
	}
	t.Fatalf("no owner frame gave Mei's client Blizzard's projectile in #5875 (given %v)", given)
}
