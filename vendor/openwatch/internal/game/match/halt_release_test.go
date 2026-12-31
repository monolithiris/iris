// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/world"
)

func TestHaltReleasesTheVictimsMovement(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		nearAlly bool
		blocked  bool
		pullEnd  int
	}{
		{name: "open", pullEnd: mover.PullArrived},
		{name: "near ally", nearAlly: true, pullEnd: mover.PullArrived},
		{name: "obstructed", blocked: true, pullEnd: mover.PullStopped},
	} {
		t.Run(c.name, func(t *testing.T) {
			sizes := [2]int{1, 1}
			heroes := []sceneHero{{"Orisa", guidname.HeroOrisa, 0}, {"Victim", tankHero, 1}}
			if c.nearAlly {
				sizes[1]++
				heroes = append(heroes, sceneHero{"Ally", tankHero, 1})
			}
			var wall []collision.Triangle9
			if c.blocked {
				// The orb fits below this wall. The victim's capsule hits its front as the pull lifts it.
				wall = wallPlane([3]float64{54.5654296875, 0, 42.1474609375 + 30 + 3.6}, 0)
				for i := range wall {
					for j := 1; j < len(wall[i]); j += 3 {
						if wall[i][j] < 0 {
							wall[i][j] = 2.95
						}
					}
				}
			}
			s := newSceneTuned(t, sizes, func(d *Deps) {
				d.Collision = solidLibrary(t, practice(sizes), wall)
				d.Settings.Corrector = correction.New(bodyscript.NewSettings(func(name string) string {
					if name == bodyscript.EnvCorrection {
						return "always"
					}
					return ""
				}))
			}, heroes...)
			caster, victim := s.order[0], s.order[1]
			s.acked = map[*Player]int{}
			view := viewOf(t, s.a, victim)
			s.placeFrom(caster, caster, [3]float64{0, 0, 30})
			s.placeFrom(victim, caster, [3]float64{0, 0, 2})
			actors := []actor{{caster, steady(input{})}, {victim, steady(input{})}}
			if c.nearAlly {
				ally := s.order[2]
				s.placeFrom(ally, caster, [3]float64{1.25, 0, 5.08})
				actors = append(actors, actor{ally, steady(input{})})
			}
			s.drive(0.5, actors...)
			start := victim.mover.Position
			const haltVictim = 0x0CCE
			pin := s.a.m.deps.Graphs.Graph(haltVictim).Node(2).State
			status, releaseFrame := 0, 0
			var own *world.Movement
			var pinned, moved, ownerPulled, nearRelease bool
			for i := 0; i < 145; i++ {
				fire := input{}
				if i == 0 || i == 21 {
					fire.buttons = btnSecondary
				}
				actors[0].in = steady(fire)
				if i == 110 {
					actors[1].in = steady(input{side: 127})
				}
				s.drive(0.016, actors...)
				pinned = pinned || view.State(victim.body, haltVictim, pin)
				for _, u := range s.a.m.RemoteMovements(victim) {
					if u.Entity == victim.body && u.Movement != nil {
						own = u.Movement
						ownerPulled = ownerPulled || own.Flags&world.PulledFlag != 0 && own.Pull != nil
					}
				}
				if pull := victim.mover.PullRecord(); pull != nil {
					status = int(pull.Status)
					moved = moved || eventDist(start, victim.mover.Position) > 0.5
				} else if status != 0 && releaseFrame == 0 {
					releaseFrame = int(victim.lastCommand.Frame)
					nearRelease = victim.mover.Snapshot(releaseFrame).NearBody
					if own == nil || own.Flags&world.PulledFlag != 0 || own.Pull != nil {
						t.Errorf("frame %d: server released the pull beside another body=%v, owner's last record still has the pull", releaseFrame, nearRelease)
					}
				}
			}
			if !pinned || !moved || !ownerPulled || status != c.pullEnd || releaseFrame == 0 {
				t.Fatalf("pin=%v, moved=%v, owner pulled=%v, terminal status=%d (want %d), release frame=%d", pinned, moved, ownerPulled, status, c.pullEnd, releaseFrame)
			}
			if c.nearAlly && !nearRelease {
				t.Fatal("the victim had no character nearby at release")
			}
			if view.State(victim.body, haltVictim, pin) {
				t.Error("the owner's StateScript prediction pin is still active")
			}
			for _, left := range view.Entity(victim.body).LeftOn {
				if left.Graph == haltVictim && left.State == pin {
					t.Error("the owner's prediction pin instance was removed while the pin was active")
				}
			}
			if end := victim.mover.Position; end[0] > start[0]-1 {
				t.Errorf("sideways input after release moved the victim from %.3f to %.3f", start, end)
			}
		})
	}
}
