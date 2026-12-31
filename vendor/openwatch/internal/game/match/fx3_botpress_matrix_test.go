// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
	"time"

	"openwatch/internal/gamehost"
)

// p110_fx3 (live run 20261103-165857, Practice Range): a passive Pharah bot pressed to fire at D.Va (autotest botpress) hit her
// mech through a held Defense Matrix: her meter drained on both sides, yet every rocket hurt (75 each). The press aimed at the
// player's own body, the pilot parked in the mech, at half its eye height: from a bot 1.1 m lower the rockets passed under the
// matrix's boxes (0x2CC n9: y -1..1 around the mech's eye, 0.8..10.25 m ahead), which a rocket at the mech's middle meets.
// Catches: a bot press aiming at a driving player's own body instead of the body the player drives (heroCommand).
func TestABotPressedToFireAtADrivingPlayerAimsAtTheDrivenBody(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	dva, pharah := heroGUID(t, deps, "D.Va"), heroGUID(t, deps, "Pharah")
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	run := func(matrix bool) float64 {
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = lib }, sceneHero{"Alpha", dva, 0})
		// the map's collision loads in the background (WorldWhenReady): a hero bot does not step before the load ends (mapLoading)
		for i := 0; i < 3000 && s.a.m.mapLoading(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		a := s.order[0]
		s.acked = map[*Player]int{}
		for i := 0; i < 20 && a.handingOver(); i++ {
			s.drive(0.1, actor{a, steady(input{})})
		}
		mech, _ := a.steered()
		if mech == a.mover {
			t.Fatal("D.Va's controls never reached the mech")
		}
		// the live run's spots: the mech on the walkway, the bot on the floor 10 m ahead and 1.1 m lower
		mech.Relocate([3]float64{54.48, 1.0244, 26.3})
		s.drive(0.3, actor{a, steady(input{yaw: 32768})})
		b := spawnBotOf(t, s, a, pharah, gamehost.BotOptions{Passive: true})
		b.mover.Relocate([3]float64{54.48, -0.121, 16.337})
		s.a.run(0.2)
		h0 := healthOf(s, a)
		mine := input{held: true, yaw: 32768}
		if matrix {
			mine.buttons = btnSecondary
		}
		s.drive(0.3, actor{a, steady(mine)})
		if _, err := s.a.m.PressWithBot(a, gamehost.BotPress{Buttons: btnPrimary, Ticks: 90}); err != nil {
			t.Fatal(err)
		}
		s.drive(1.5, actor{a, steady(mine)})
		return h0 - healthOf(s, a)
	}
	open, eaten := run(false), run(true)
	t.Logf("mech loss: open %.0f, matrix %.0f", open, eaten)
	if open <= 0 {
		t.Fatalf("the bot's rockets never hurt the open mech (%.0f): the press aims wrong", open)
	}
	if eaten != 0 {
		t.Errorf("the mech lost %.0f with Defense Matrix held: the bot aimed under the matrix", eaten)
	}
}
