// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
)

// Winston's Barrier Projector (0xFA n26: dome 003:1C3 made 0.1 m over his base position, about 0.6 m over his feet) lands with its point on the floor Winston
// stands on: the definition's STUSimpleMovementComponent moves it as a point (m_radius 0), and its point is the centre of the
// dome's sphere and of the projector effect (entities.restLift). On the bench's flat floor (top y = 1, floorLibrary) a
// projector deployed there is at y 1 within 1 cm a second later, not 1.1. Catches: s160 (user, live 7cc6ed57: "the physics object that sits
// in center of bubble floats above the floor slightly").
func TestWinstonsProjectorStandsOnTheFloorHeDeploysItOn(t *testing.T) {
	t.Parallel()
	const winston uint64 = guidname.HeroWinston
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Winston", winston, 0}, sceneHero{"Other", tankHero, 1})
	w := s.order[0]
	s.placeFrom(w, w, [3]float64{0, 0, 30})
	feet := w.mover.Position[1]
	s.drive(0.1, actor{w, steady(input{buttons: zBtnE})}, actor{s.order[1], steady(input{})})
	s.drive(1, actor{w, steady(input{})}, actor{s.order[1], steady(input{})})
	var dome *entities.Entity
	if s.a.m.made != nil {
		for _, e := range s.a.m.made.Entities() {
			if e.Definition == guidname.EntityBarrierProjector { // the Practice Range's rooms make entities of their own before it
				dome = e
			}
		}
	}
	if dome == nil {
		t.Fatal("Winston's barrier was not made")
	}
	if math.Abs(feet-1) > 0.01 {
		t.Fatalf("Winston stands at y %.3f, want the bench floor 1", feet)
	}
	if y := dome.Position.Y; math.Abs(y-1) > 0.01 {
		t.Errorf("the projector stands at y %.3f with Winston's feet at %.3f, want its point on the floor (1)", y, feet)
	}
}
