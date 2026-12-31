// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/props"
)

// Catches: a hero left on the old capsule because its volumes are in its impact model (m_hitVolumeOverride), or read from the inline list
// when the client reads the impact one. Every hero's body has a critical and a non-critical volume, and exactly the
// shapes of the file the client takes them from, straight from the install.
func TestEveryHeroHasTheCriticalAndBodyVolumesOfItsImpactModel(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	src := gamedatatest.Source(t)
	critical := deps.Names.CriticalRegion()
	for _, h := range deps.Heroes.All() {
		body, known := deps.Graphs.Bodies()[h.Body]
		if !known || body.Model == 0 || h.NPC {
			continue
		}
		raw, err := src.Open(body.Model)
		if err != nil {
			t.Fatalf("%s: model %X: %v", h.Name, body.Model, err)
		}
		impact, err := props.ModelImpact(raw)
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		file := raw
		if impact != 0 {
			if file, err = src.Open(impact); err != nil {
				t.Fatalf("%s: impact %X: %v", h.Name, impact, err)
			}
		}
		want, err := props.ModelHitShapes(file)
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		got := deps.Models.HitVolumes(body.Model, 0)
		heads, others := 0, 0
		for _, v := range got {
			if v.Region == critical {
				heads++
			} else {
				others++
			}
		}
		if len(got) != len(want) || heads == 0 || others == 0 {
			t.Errorf("%s: model %X impact %X: %d volumes (%d critical, %d not), the client's file has %d", h.Name, body.Model, impact,
				len(got), heads, others, len(want))
		}
		for k := range min(len(got), len(want)) {
			if got[k].Bone != want[k].Bone || got[k].Region != want[k].Region || got[k].Radius != want[k].Radius {
				t.Errorf("%s: volume %d is %+v, the client's file has %+v", h.Name, k, got[k], want[k])
				break
			}
		}
		t.Logf("%s %X: %d volumes, %d critical", h.Name, h.Body, len(got), heads)
	}
}

// critOf is the height of the middle of the critical volume, false for none.
func critOf(volumes []combat.Volume) (float64, bool) {
	for _, v := range volumes {
		if v.Head {
			return (v.A[1] + v.B[1]) / 2, true
		}
	}
	return 0, false
}

// Catches: a crouched body's crit left at standing height. On every hero whose eye sinks when crouched (the mover's eye heights,
// the client's own), the critical volume goes down at least half as far.
func TestEveryHeroCrouchedHasItsCritDownWithItsEye(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a := arena{s.a.m}
	for _, h := range deps.Heroes.All() {
		if h.NPC {
			continue
		}
		body, known := deps.Graphs.Bodies()[h.Body]
		if !known || body.Model == 0 {
			continue
		}
		mover, found := s.a.m.deps.Movers.Find(h.Body, quiet{})
		if !found {
			continue
		}
		drop := mover.Eye - mover.EyeCrouched
		standing, _ := deps.Models.BaseClip(deps.Models.ModelBlendSet(h.Body), 0)
		stand, ok := critOf(combat.VolumesOf(deps.Models.HitVolumes(body.Model, standing), combat.CritTableOf(deps.Graphs, h.Body)))
		if !ok {
			t.Errorf("%s: no critical volume standing", h.Name)
			continue
		}
		crouched := a.CrouchedVolumes(0, h.Body, drop)
		if drop <= 0 {
			if len(crouched) != 0 {
				t.Errorf("%s: its eye does not sink, its volumes changed", h.Name)
			}
			continue
		}
		crouch, ok := critOf(crouched)
		if !ok {
			t.Errorf("%s: no critical volume crouched", h.Name)
			continue
		}
		if stand-crouch < drop/2 {
			t.Errorf("%s: the crit goes %.2f -> %.2f, its eye falls %.2f", h.Name, stand, crouch, drop)
		}
		t.Logf("%s: eye %.2f/%.2f crit %.2f -> %.2f", h.Name, mover.Eye, mover.EyeCrouched, stand, crouch)
	}
}

// Catches: a crouched player's crit left at the standing head in a real shot, through the command, its view time and the body's
// record (the full path of the two tests above): a rifle at the head height of the crouch crits, the same rifle where the
// standing head was does not.
func TestARifleCritsACrouchedFoeAtItsCrouchedHead(t *testing.T) {
	t.Parallel()
	soldier := heroGUID(t, testDeps(t), "Soldier: 76")
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", soldier, 0}, sceneHero{"Bravo", soldier, 1})
	shooter, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(foe, foe, [3]float64{0, 0, 30})
	s.placeFrom(shooter, foe, [3]float64{0, 0, 10})
	down := steady(input{buttons: commands.Crouch, held: true})
	s.drive(0.5, actor{foe, down})
	if !foe.Crouched() {
		t.Fatal("the foe does not crouch")
	}
	data, _ := s.a.m.deps.Movers.Data(foe.bodyGUID())
	crit, ok := critOf(arena{s.a.m}.CrouchedVolumes(foe.body, foe.bodyGUID(), data.Eye-data.EyeCrouched))
	if !ok {
		t.Fatal("no crouched crit")
	}
	shoot := func(height float64) float64 {
		f, at := shooter.mover.Position, foe.mover.Position
		dx, dy, dz := at[0]-f[0], at[1]+height-f[1]-data.Eye, at[2]-f[2]
		yaw := int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)))
		pitch := int(math.Round(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))
		before := healthOf(s, foe)
		s.drive(0.1, actor{shooter, steady(input{yaw: yaw, pitch: pitch})}, actor{foe, down})
		s.drive(0.05, actor{shooter, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch})}, actor{foe, down})
		s.drive(0.5, actor{shooter, steady(input{yaw: yaw, pitch: pitch})}, actor{foe, down})
		return before - healthOf(s, foe)
	}
	if lost := shoot(crit); lost != 40 {
		t.Errorf("a shot at the crouched crit (%.2f m) took %v, want 40", crit, lost)
	}
	if lost := shoot(data.Eye + 0.05); lost >= 40 {
		t.Errorf("a shot where the standing head was took %v, want no crit", lost)
	}
}
