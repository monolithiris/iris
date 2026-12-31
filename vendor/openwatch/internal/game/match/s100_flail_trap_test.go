// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// s100 (s98, playtest 6: ~45 desync rows of Brigitte's flail TrackTargets 0x1248 #375 holding an enemy's made entity the server
// never listed: Junkrat's trap 0x103A, the 2D25 pool). The client's TrackTargets candidate record makes an entity
// without a character mover the bounding sphere of its model (component 4; props.ModelSphere, the trap's is 0.98 m round its
// centre 0.17 m up), where the server took the model's blocking shapes, of which the trap has none: a point at its feet that the
// flail's search sphere never reached. An enemy Junkrat throws his trap at Brigitte's feet; she swings her flail at it: her
// #375 must hold it. Fails with the shapes' size (madeSize before s100).
func TestBrigittesFlailFindsAnEnemysTrap(t *testing.T) {
	t.Parallel()
	const brigitte uint64 = guidname.HeroBrigitte
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Junkrat", heroNamed(t, "Junkrat"), 0}, sceneHero{"Brigitte", brigitte, 1})
	j, b := s.order[0], s.order[1]
	s.placeFrom(j, j, [3]float64{0, 0, 30})
	s.placeFrom(b, j, [3]float64{0, 0, 4})
	s.drive(0.3, actor{j, steady(input{yaw: hk20Yaw(j, b)})}, actor{b, steady(input{yaw: hk20Yaw(b, j)})})
	s.drive(0.016, actor{j, steady(input{buttons: btnAbility2, yaw: hk20Yaw(j, b), pitch: 4000})}, actor{b, steady(input{yaw: hk20Yaw(b, j)})})
	s.drive(2.5, actor{j, steady(input{yaw: hk20Yaw(j, b)})}, actor{b, steady(input{yaw: hk20Yaw(b, j)})})
	var trap uint32
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x103A && !e.Gone() {
			trap = e.ID
			f, _ := searchWorld{s.a.m}.Facts(e.ID)
			t.Logf("trap %#x at %v (Brigitte at %v): shape base %v radius %.2f height %.2f word %#x", e.ID, e.Position, b.mover.Position,
				f.Shape, f.Radius, f.Height, f.Word)
		}
	}
	if trap == 0 {
		t.Fatal("Junkrat's trap 0x103A was not made")
	}
	comp := b.Script().Comp
	found := false
	s.a.onTick = func() {
		for _, in := range comp.Instances() {
			if in.Graph.Index != 0x1248 {
				continue
			}
			if v := in.FindVar(expr.InstanceScope, 375, false); v != nil && v.Value() != nil && slices.Contains(expr.Entities(v.Value()), trap) {
				found = true
			}
		}
	}
	// she swings at the trap at her feet, looking down at it
	toTrap := func(int) input { return input{buttons: btnPrimary, held: true, yaw: hk20Yaw(b, j), pitch: 6000} }
	s.drive(1.5, actor{j, steady(input{yaw: hk20Yaw(j, b)})}, actor{b, toTrap})
	if !found {
		t.Fatal("Brigitte's flail search 0x1248 #375 never held the enemy's trap 0x103A")
	}
}

// The same rule for another hero's swing (s100): Reinhardt's hammer, swung at an enemy Junkrat's trap at his feet, hurts it.
// Fails with the shapes' size (the trap a point at its feet).
func TestReinhardtsHammerHurtsAnEnemysTrap(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Junkrat", heroNamed(t, "Junkrat"), 0}, sceneHero{"Reinhardt", heroNamed(t, "Reinhardt"), 1})
	j, r := s.order[0], s.order[1]
	s.placeFrom(j, j, [3]float64{0, 0, 30})
	s.placeFrom(r, j, [3]float64{0, 0, 4})
	s.drive(0.3, actor{j, steady(input{yaw: hk20Yaw(j, r)})}, actor{r, steady(input{yaw: hk20Yaw(r, j)})})
	s.drive(0.016, actor{j, steady(input{buttons: btnAbility2, yaw: hk20Yaw(j, r), pitch: 4000})}, actor{r, steady(input{yaw: hk20Yaw(r, j)})})
	s.drive(2.5, actor{j, steady(input{yaw: hk20Yaw(j, r)})}, actor{r, steady(input{yaw: hk20Yaw(r, j)})})
	var trap *entities.Entity
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x103A && !e.Gone() {
			trap = e
		}
	}
	if trap == nil {
		t.Fatal("Junkrat's trap 0x103A was not made")
	}
	before := trap.PoolsNow()
	s.drive(1.5, actor{j, steady(input{yaw: hk20Yaw(j, r)})}, actor{r, steady(input{buttons: btnPrimary, held: true, yaw: hk20Yaw(r, j), pitch: 6000})})
	after := trap.PoolsNow()
	t.Logf("trap pools %v -> %v, died %v", before, after, trap.Died())
	if !trap.Died() && after[0]+after[1]+after[2] >= before[0]+before[1]+before[2] {
		t.Fatal("Reinhardt's hammer swung at the enemy's trap at his feet did not hurt it")
	}
}
