// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/breakables"
	"openwatch/internal/game/mapobjs"
)

// standFence stands a fence panel of health over the floor, between ahead and ahead + 0.2 m along the player's view (+z): a test's
// own prop, as the scene's map has none, with the zone a level above 0 when level says so.
func standFence(s *scene, p *Player, ahead, health float64, level int) *solid {
	const placeable, bit = 900001, 7
	m := s.a.m
	if m.props == nil {
		m.props = &breakables.State{Field: breakables.NewField(64), Zones: map[int]*breakables.Zone{}}
	}
	at := p.mover.Position
	m.props.Zones[placeable] = &breakables.Zone{Slot: breakables.Slot{Placeable: placeable, Bit: bit, Bits: 1, Client: true}, Health: health, Level: level}
	m.solids = append(m.solids, solid{
		object: mapobjs.Object{Placeable: placeable}, prop: true, bit: bit,
		low: [3]float64{at[0] - 1, at[1], at[2] + ahead}, high: [3]float64{at[0] + 1, at[1] + 2, at[2] + ahead + 0.2},
	})
	return &m.solids[len(m.solids)-1]
}

// Catches: a source that hits through a target search (TrackTargets + ModifyHealth, every melee, charge and search beam) leaving the
// map's props whole because a prop is no candidate of the search: the bug the user saw, fences that shots break and melee does not.
func TestASearchsDamageBreaksTheFenceInItsVolume(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, hero string
		buttons    int
		ahead      float64
		seconds    float64
		release    int // ticks to hold the button: 0 for the whole time
	}{
		{"QuickMelee", "Soldier: 76", hk4Melee, 1, 0.6, 0},
		{"MercysStaff", "Mercy", hk4Melee, 1, 0.6, 0},
		{"ReinhardtsHammer", "Reinhardt", btnPrimary, 1.5, 1.5, 0},
		{"TorbjornsMelee", "Torbjörn", hk4Melee, 1, 0.6, 0},
		{"BrigittesFlail", "Brigitte", btnPrimary, 2, 1.5, 0},
		{"WinstonsBeam", "Winston", btnPrimary, 3, 1, 0},
		{"SwiftStrike", "Genji", btnShift, 3, 1, 0},
		{"DoomfistsPunch", "Doomfist", btnSecondary, 3, 1.5, 15},
		// Moira's beam (btnSecondary) has no blast: it broke fences only by dm1's guess, retired in s74
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), c.hero), 0}, sceneHero{"Bravo", tankHero, 1})
			a, e := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(e, a, [3]float64{40, 0, 0})
			s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
			fence := standFence(s, a, c.ahead, 25, 0)
			tick := 0
			s.drive(c.seconds, actor{a, func(int) input {
				tick++
				if c.release > 0 && tick > c.release {
					return input{}
				}
				return input{buttons: c.buttons, held: true}
			}}, actor{e, steady(input{})})
			if !fence.broken || s.a.m.props.Field.Intact(fence.bit) {
				t.Fatalf("%s left the panel %.1f m ahead whole (health %v, broken %v)", c.name, c.ahead, s.a.m.props.Zones[900001].Health, fence.broken)
			}
		})
	}
}

// Catches: the strike reaching past the swing's volume, taking a zone above its level, or the same activation striking twice.
func TestAQuickMeleeLeavesWhatItsVolumeAndLevelDoNotTake(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		ahead, health float64
		level         int
		left          float64
	}{
		{"SixMetresAway", 6, 25, 0, 25},
		{"AboveItsLevel", 1, 25, 10, 25},
		{"OnceASwing", 1, 500, 0, 500 - 30},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", tankHero, 1})
			a, e := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(e, a, [3]float64{40, 0, 0})
			s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
			fence := standFence(s, a, c.ahead, c.health, c.level)
			pressed := 0
			s.drive(0.5, actor{a, func(int) input {
				pressed++
				if pressed == 1 {
					return input{buttons: hk4Melee}
				}
				return input{}
			}}, actor{e, steady(input{})})
			if left := s.a.m.props.Zones[900001].Health; left != c.left || fence.broken {
				t.Fatalf("the zone has %v left (broken %v), want %v", left, fence.broken, c.left)
			}
		})
	}
}
