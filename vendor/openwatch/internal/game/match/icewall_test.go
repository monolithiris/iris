// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
)

// iceWallPillar is the definition 0x622's five creates (n133/136/139/142/145) make.
const iceWallPillar = 0x400000000000932

// iceWallPieces aims Mei's Ice Wall (E, 0x622) at the ground ahead, confirms it with fire and reports the pieces' X positions
// (the wall runs across her aim, along X here) 0.5 s later. extra adds collision triangles to the practice floor.
func iceWallPieces(t *testing.T, extra []collision.Triangle9) []float64 {
	t.Helper()
	library := floorLibrary(t, practice([2]int{1, 1}))
	if extra != nil {
		library = solidLibrary(t, practice([2]int{1, 1}), extra)
	}
	_, _, _, pieces := iceWallScene(t, library, tankHero)
	var xs []float64
	for _, e := range pieces {
		xs = append(xs, e.Position.X)
	}
	return xs
}

// iceWallScene is iceWallPieces on a library of its own: the scene, Mei, the foe (standing 30 m beyond her) and the pieces.
func iceWallScene(t *testing.T, library *collision.Library, foeHero uint64) (*scene, *Player, *Player, []*entities.Entity) {
	t.Helper()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0}, sceneHero{"Bravo", foeHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 60})
	look := input{pitch: 2500} // positive pitch looks down: the aim finds the ground about 5 m ahead
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 2500})}, actor{foe, steady(input{})})
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: 2500})}, actor{foe, steady(input{})})
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	var pieces []*entities.Entity
	for _, e := range s.madeAll() {
		if e.Definition == iceWallPillar {
			pieces = append(pieces, e)
		}
	}
	return s, a, foe, pieces
}

// On flat open ground the wall stands all five pieces, 2 * #6274 = 3.1 m apart at the ends: the side gates n67..n70 read the
// sweep's clear lengths (1164/1168) and the probes' heights (6320..6323) that the casts found at the confirm, after the stack
// switch to n50 has ended the casting states (probes.go, run). Without the kept casts only the centre piece n139 stands.
func TestMeisIceWallStandsFivePiecesOnFlatGround(t *testing.T) {
	t.Parallel()
	xs := iceWallPieces(t, nil)
	if len(xs) != 5 {
		t.Fatalf("Ice Wall stood %d pieces at x %v, want 5", len(xs), xs)
	}
	lo, hi := xs[0], xs[0]
	for _, x := range xs {
		lo, hi = min(lo, x), max(hi, x)
	}
	if w := hi - lo; w < 6.1 || w > 6.3 {
		t.Fatalf("Ice Wall pieces span %.2f m (x %v), want 4 * 1.55 = 6.2 m", w, xs)
	}
}

// A wall 2 m to one side of the aimed centre leaves the sweep less than 1.5 * #6274 clear on that side: n67 or n70 fails and the
// outer piece there is not made; the inner one (0.5 * #6274) still is.
func TestMeisIceWallDropsTheOuterPieceNextToAWall(t *testing.T) {
	t.Parallel()
	flat := iceWallPieces(t, nil)
	if len(flat) != 5 {
		t.Fatalf("flat Ice Wall stood %d pieces, want 5", len(flat))
	}
	centre := 0.0
	for _, x := range flat {
		centre += x / 5
	}
	wx := centre + 2.0
	tri := func(a, b, c [3]float64) collision.Triangle9 {
		return collision.Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2]}
	}
	p, q, r, w := [3]float64{wx, -20, 0}, [3]float64{wx, -20, 200}, [3]float64{wx, 20, 200}, [3]float64{wx, 20, 0}
	side := []collision.Triangle9{tri(p, q, r), tri(p, r, w), tri(p, r, q), tri(p, w, r)}
	xs := iceWallPieces(t, side)
	if len(xs) != 4 {
		t.Fatalf("Ice Wall next to a wall at x %.2f stood %d pieces at x %v, want 4", wx, len(xs), xs)
	}
	for _, x := range xs {
		if x > wx {
			t.Fatalf("a piece stood at x %.2f behind the wall at x %.2f", x, wx)
		}
	}
}
