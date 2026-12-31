// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"
)

// frozenBy reports whether the player runs the freeze graph (0x5E7 n23 plays 0x224E at #2427 >= 1).
func frozenBy(p *Player) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == freezeGraph {
			return true
		}
	}
	return false
}

// Catches: Blizzard freezing only the first of several foes (PR #110: "not freezing as expected on multiple targets"). The storm
// (0x65E) searches who is in it (n2/n17, filter 0x065E n2 lists no barrier tag 0x3A) and ApplyAura n3 gives each one the chill;
// 0xB77 builds each one's amount to 1 in about 2.5 s. Three foes stand in the storm, the third behind an enemy Reinhardt's
// barrier held between it and the drone: every one of them freezes.
func TestBlizzardFreezesEveryFoeInItEvenBehindABarrier(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 4}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 4})) },
		sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"A", tankHero, 1}, sceneHero{"B", tankHero, 1},
		sceneHero{"C", tankHero, 1}, sceneHero{"Rein", heroNamed(t, "Reinhardt"), 1})
	mei, a, b, c, rein := s.order[0], s.order[1], s.order[2], s.order[3], s.order[4]
	s.placeFrom(mei, mei, [3]float64{0, 0, 30})
	s.placeFrom(a, mei, [3]float64{-2, 0, 6})
	s.placeFrom(b, mei, [3]float64{2, 0, 6})
	s.placeFrom(rein, mei, [3]float64{0, 0, 9})
	s.placeFrom(c, mei, [3]float64{0, 0, 11})
	eye := mei.mover.Position
	eye[1] += 1.6
	yaw, pitch, _ := toward(rein, eye)
	shield := input{buttons: btnSecondary, yaw: yaw, pitch: pitch, held: true}
	idle := func(p *Player) actor { return actor{p, steady(input{held: true})} }
	s.drive(0.3, actor{mei, steady(input{held: true})}, idle(a), idle(b), idle(c), actor{rein, steady(shield)})
	if _, err := s.a.m.FillUltimate(mei, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.3, actor{mei, steady(input{pitch: 4000, held: true})}, idle(a), idle(b), idle(c), actor{rein, steady(shield)})
	s.drive(0.1, actor{mei, steady(input{buttons: btnUltimate, pitch: 4000, held: true})}, idle(a), idle(b), idle(c), actor{rein, steady(shield)})
	frozen := map[string]float64{}
	foes := map[string]*Player{"A": a, "B": b, "C behind the barrier": c}
	for at := 0.0; at < 6.5; at += 0.05 {
		s.drive(0.05, actor{mei, steady(input{pitch: 4000, held: true})}, idle(a), idle(b), idle(c), actor{rein, steady(shield)})
		for name, p := range foes {
			if _, ok := frozen[name]; !ok && frozenBy(p) {
				frozen[name] = at
			}
		}
		if testing.Verbose() && int(at*20)%10 == 0 {
			fmt.Printf("%.2f A %.3f B %.3f C %.3f\n", at, entityFloat(a, freezeAmountVar), entityFloat(b, freezeAmountVar), entityFloat(c, freezeAmountVar))
		}
	}
	for name := range foes {
		if _, ok := frozen[name]; !ok {
			t.Errorf("%s never froze (froze: %v)", name, frozen)
		}
	}
}

// Catches: Mei's stream reaching through an enemy barrier (the coordinator's addition to PR #110: the stream is blocked by an
// enemy barrier, Blizzard is not). Mei holds her primary on a foe straight behind an enemy Reinhardt's barrier, held up toward her:
// the foe gets no chill; the same stream on the same foe with no barrier between chills him (the control).
func TestMeisStreamStopsAtAnEnemyBarrier(t *testing.T) {
	t.Parallel()
	chill := func(barrier bool) float64 {
		s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 2})) },
			sceneHero{"Mei", heroNamed(t, "Mei"), 0}, sceneHero{"Foe", tankHero, 1}, sceneHero{"Rein", heroNamed(t, "Reinhardt"), 1})
		mei, foe, rein := s.order[0], s.order[1], s.order[2]
		s.placeFrom(mei, mei, [3]float64{0, 0, 30})
		s.placeFrom(foe, mei, [3]float64{0, 0, 7})
		if barrier {
			s.placeFrom(rein, mei, [3]float64{0, 0, 5})
		} else {
			s.placeFrom(rein, mei, [3]float64{8, 0, 5})
		}
		eye := mei.mover.Position
		eye[1] += 1.6
		ry, rp, _ := toward(rein, eye)
		shield := input{buttons: btnSecondary, yaw: ry, pitch: rp, held: true}
		at := foe.mover.Position
		at[1] += 1
		yaw, pitch, _ := toward(mei, at)
		s.drive(0.5, actor{mei, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{foe, steady(input{held: true})}, actor{rein, steady(shield)})
		s.drive(1.5, actor{mei, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})}, actor{foe, steady(input{held: true})},
			actor{rein, steady(shield)})
		if barrier && len(s.madeAll()) == 0 {
			t.Fatal("no barrier stands")
		}
		return entityFloat(foe, freezeAmountVar)
	}
	if open := chill(false); open <= 0 {
		t.Fatalf("the stream chilled the foe in the open by %.3f: the control fails", open)
	}
	if behind := chill(true); behind > 0 {
		t.Errorf("the stream chilled the foe behind an enemy barrier by %.3f, want 0", behind)
	}
}
