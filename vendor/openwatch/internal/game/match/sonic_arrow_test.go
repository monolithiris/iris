// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches (user 2026-11-02: "going off on where it is shot, not where it lands, and not applying the proper effect"): Hanzo's Sonic Arrow,
// frame by frame on a floor with a foe 3.2 m past the landing and another 12 m past it.
// 1. Its entity 0x020D has no movement component: a shot record names it from the throw, so its component 50 flies it to the stuck point
// (shots.go carriedToItsStick), and Stuck records carry it on a moving foe.
// 2. 0x00C3 n11's search grows from 0 to #422 = 9 m in 0.75 s: read as radius 0 it found nobody, so no aura 0x3E, no graph 0x10E, no effect 0x520 on a foe.
// 3. The sonar's 6 s and its end (n9, n15 0x295, n5, n6 0.2 s, n1) outlive the arrow's 5 s stay (keepAfterLetGo).
func TestSonicArrowGoesOffWhereItLands(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 2}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Hanzo"), 0}, sceneHero{"Near", tankHero, 1}, sceneHero{"Far", tankHero, 1})
	s.acked = map[*Player]int{}
	a, near, far := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(near, a, [3]float64{0, 0, 6})
	s.placeFrom(far, a, [3]float64{0, 0, 15})
	look := input{pitch: 4000, held: true}
	still := []actor{{near, steady(input{})}, {far, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(look)}}, still...)...)

	arrow := func() *entities.Entity {
		for _, e := range s.madeAll() {
			if d := e.Definition & 0xFFFF; d == 0x20D || d == 0x149 {
				return e
			}
		}
		return nil
	}
	sees010E := func(p *Player) bool {
		if c := s.a.m.entityScript(p.body); c != nil {
			for _, inst := range c.Instances() {
				if inst.Graph.Index == 0x10E {
					return true
				}
			}
		}
		return false
	}
	created := func(id uint32) bool {
		for _, u := range s.a.boxes[a].entities {
			if u.Entity == id && u.Op == world.OpCreate {
				return true
			}
		}
		return false
	}
	var id uint32
	var thrown, stuck [3]float64
	stuckAt, createdAt, nearAt, goneAt := -1, -1, -1, -1
	var createdPlace [3]float64
	for i := 0; i < 700 && goneAt < 0; i++ {
		in := look
		if i < 3 {
			in.buttons = btnShift
		}
		if i >= 63 && i < 66 {
			in.buttons = btnPrimary
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, still...)...)
		e := arrow()
		switch {
		case e == nil && id != 0:
			goneAt = i
			continue
		case e == nil:
			continue
		}
		place := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		if id == 0 {
			id, thrown = e.ID, place
		}
		if stuckAt < 0 && place == stuck && place != thrown {
			stuckAt = i // it stood still for a frame
		}
		stuck = place
		if createdAt < 0 && created(id) {
			createdAt, createdPlace = i, place
		}
		if nearAt < 0 && sees010E(near) {
			nearAt = i
		}
	}
	if id == 0 || stuckAt < 0 {
		t.Fatalf("no sonic arrow stuck (id %08X, stuck frame %d)", id, stuckAt)
	}
	if createdAt < 0 || createdAt > stuckAt || unitDist(createdPlace, thrown) > 2 {
		t.Errorf("the arrow's create (frame %d, stuck at %d) is at %v, thrown from %v: its record names it from the throw", createdAt, stuckAt, createdPlace, thrown)
	}
	// The foe's capsule is about 3.2 m from the centre at most (less its radius): 3.2 / 9 x 0.75 s = 0.27 s is the longest, 2 frames for a scan.
	if nearAt < 0 || float64(nearAt-stuckAt)*0.016 > 0.35 {
		t.Errorf("the foe 3.2 m from the arrow took the aura at frame %d, it stuck at %d", nearAt, stuckAt)
	}
	if sees010E(far) {
		t.Error("the foe 12 m from the arrow took the aura")
	}
	// 6 s, then 0.2 s; a frame or two for the destroy.
	if life := float64(goneAt-stuckAt) * 0.016; goneAt < 0 || math.Abs(life-6.2) > 0.2 {
		t.Errorf("the arrow went %.2f s after it stuck (frame %d), want 6.2 s", life, goneAt)
	}
}
