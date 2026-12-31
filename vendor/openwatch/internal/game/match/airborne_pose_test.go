// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/animset"
)

// clientJumpingSigma are the middles of the 17 hit capsules the client tested on a jumping Sigma (dll hitprobe hitshape, run
// 20261223-230009): metres over the feet and from the body's axis, the same whichever way he faces.
var clientJumpingSigma = [][2]float64{{1.780, 0.002}, {2.126, 0.182}, {2.058, 0.369}, {1.814, 0.541}, {1.665, 0.671},
	{2.206, 0.335}, {1.958, 0.372}, {1.786, 0.479}, {1.810, 0.656}, {2.173, 0.373}, {2.278, 0.047}, {1.872, 0.011}, {1.371, 0.103}, {0.724, 0.135},
	{1.399, 0.197}, {0.883, 0.186}, {1.548, 0.012}}

// Catches: a body in the air hit in its standing pose, Sigma's legs 40 cm off the client's. The client's animation keeps the category 0x06 of
// the ground there, which every hero's set has a clip of its own for.
func TestAJumpingBodyIsHitWhereItsClientPosesIt(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", heroGUID(t, testDeps(t), "Sigma"), 1})
	shooter, foe := s.order[0], s.order[1]
	s.drive(0.5, actor{foe, steady(input{})})
	s.drive(0.3, actor{foe, steady(input{buttons: 0x40, held: true})})
	target, ok := s.a.m.combat.BodyAt(shooter, foe.body, float64(s.a.m.tick-1))
	if !ok || !foe.mover.Airborne() || len(target.Volumes) != len(clientJumpingSigma) {
		t.Fatalf("in the air %v, %d volumes, the client tests %d", foe.mover.Airborne(), len(target.Volumes), len(clientJumpingSigma))
	}
	for i, v := range target.Volumes {
		up, out := (v.A[1]+v.B[1])/2, math.Hypot(v.A[0]+v.B[0], v.A[2]+v.B[2])/2
		if gap := math.Hypot(up-clientJumpingSigma[i][0], out-clientJumpingSigma[i][1]); gap > 0.02 {
			t.Errorf("capsule %d: %.3f up and %.3f out, the client's %.3f and %.3f (%.3f off)", i, up, out, clientJumpingSigma[i][0], clientJumpingSigma[i][1], gap)
		}
	}
}

// Catches: a running jump posed in another category than the one the body kept from the ground, a fall off an edge posed as a jump, and a
// moved body's 0x15, which counts as 0x06, taking no clip of the jump's own.
func TestABodyInTheAirKeepsItsCategoryOfTheGround(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		in       input
		fell     bool
		category float64
	}{
		{"a jump on the spot", input{buttons: 0x40, held: true}, false, 0x06},
		{"a running jump", input{forward: 127, buttons: 0x40, held: true}, false, 0x15},
		{"a fall from standing", input{}, true, 0x22E},
		{"a fall from a run", input{forward: 127}, true, 0x22F},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", heroGUID(t, testDeps(t), "Sigma"), 1})
			p := s.order[1]
			s.drive(1, actor{p, steady(input{})})
			stands := s.a.m.entityPose(p.body).clip
			s.drive(1, actor{p, steady(input{forward: c.in.forward})})
			ground := s.a.m.entityPose(p.body).clip
			if c.fell {
				at := p.mover.Position
				p.mover.Relocate([3]float64{at[0], at[1] + 6, at[2]})
			}
			s.drive(0.2, actor{p, steady(c.in)})
			if !p.mover.Airborne() || p.mover.Fell() != c.fell {
				t.Fatalf("in the air %v, fell %v", p.mover.Airborne(), p.mover.Fell())
			}
			pose := s.a.m.entityPose(p.body)
			if got := pose.in(animset.StanceParam); got != c.category {
				t.Errorf("category %#x, want %#x", int(got), int(c.category))
			}
			if pose.clip == stands || pose.clip == ground {
				t.Errorf("posed in the clip of the ground %#x", pose.clip)
			}
		})
	}
}
