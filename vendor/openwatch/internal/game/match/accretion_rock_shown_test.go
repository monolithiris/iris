// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
)

// TestAccretionRockIsShownWhereItExplodesNotAtTheThrow (s161b, user: Accretion "launches at the speed of light"): Sigma's rock entity
// 0x18B7 (0x1BBB n9, graph 1EB9) has no movement component, so a client draws it where it was created unless a shot record names it
// . Shown from the throw unnamed, every client had a
// second, still rock at her hand beside the flying copy. It is the shot now (combat.drawnByItsEntity): every client that has it in
// flight is named it by the record, so its component 50 flies it, and it stands where it exploded after, where its graph's states
// (Wait 3, blasts) play.
func TestAccretionRockIsShownWhereItExplodesNotAtTheThrow(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = floorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}}
	s.order = append(s.order, s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1))
	views := []*clientview.Client{viewOf(t, s.a, s.order[0]), viewOf(t, s.a, s.order[1])}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	s.a.pick(s.order[0], heroNamed(t, "Sigma"))
	s.a.pick(s.order[1], tankHero)
	s.a.run(1)
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 20})
	at := foe.mover.Position
	at[1] += 1.0
	yaw, pitch, _ := toward(a, at)
	look := input{yaw: yaw, pitch: pitch, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	acked := map[*Player]int{}
	rock := uint32(0)
	hit, shownAfter := false, false
	named := map[int]bool{}
	for i := 0; i < 200 && !shownAfter; i++ {
		in := look
		if i < 3 {
			in.buttons = zBtnE
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		for _, p := range s.order {
			box := s.a.boxes[p]
			for ; acked[p] < len(box.entities); acked[p]++ {
				if u := box.entities[acked[p]]; u.Stream != nil {
					if ar, ok := u.Stream.(interface{ Arrived(int) }); ok {
						ar.Arrived(u.ChunkLast)
					}
				}
			}
		}
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x18B7 {
				rock = e.ID
			}
		}
		if rock == 0 {
			continue
		}
		hit = hit || healthOf(s, foe) < before
		for v, view := range views {
			if !view.Exists(rock) {
				continue
			}
			if !hit {
				if !namedTo(s, rock, s.order[v].slot) {
					t.Fatalf("client %d has the rock %08X at tick %d, during its flight, and no record names it", v, rock, i)
				}
				named[v] = true
				continue
			}
			if named[v] {
				continue // its client flies the named rock (component 50) to the finish's place, which this model does not
			}
			where := view.Entity(rock).Position
			if d := math.Hypot(where[0]-foe.mover.Position[0], where[2]-foe.mover.Position[2]); d > 3 {
				t.Errorf("client %d has the rock at %v, %.1f m from the foe it exploded on", v, where, d)
			}
			shownAfter = true
		}
	}
	if rock == 0 || !hit {
		t.Fatalf("no rock (%08X) or no hit (%v)", rock, hit)
	}
	if !shownAfter {
		t.Errorf("no client was shown the rock %08X after its explosion", rock)
	}
}

// namedTo says a shot in flight names the entity to the client of the slot in its record (projectiles.Shot.BoundIDs).
func namedTo(s *scene, entity uint32, slot int) bool {
	for _, sh := range s.a.m.combat.Projectiles().Shots() {
		for _, b := range sh.BoundIDs {
			if b[1] == entity && int(b[0]) == slot {
				return true
			}
		}
	}
	return false
}
