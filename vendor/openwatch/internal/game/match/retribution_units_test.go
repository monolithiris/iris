// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// Catches (live: "bullets sometimes don't register"): every unit's hit volumes, walking or standing, reach its chest: a ray at the chest of
// each hits the body it is aimed at. Under the Enforcer's walking clip 0x5190 its volumes lay within 0.3 m of the floor and the ray passed.
func TestARetributionUnitsAreHitAtTheChestWalkingOrStanding(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	for _, kind := range []uint64{guidname.HeroTrooper, guidname.HeroEnforcer, guidname.HeroSniper, guidname.HeroAssassin, guidname.HeroHeavyAssault} {
		u := unitAt(a, p, kind, 12)
		if u == nil {
			t.Fatalf("no unit of %X", kind)
		}
		data, _ := a.m.deps.Movers.Find(u.Definition, nil)
		a.live(2, p) // a special's intro clip first
		for i := 0; i < 20; i++ {
			a.combatHeal(p)
			a.live(0.2, p)
			shown := combat.Target{Entity: u.ID, Team: 1, Feet: a.unitFeet(u), Height: data.StandHeight, Radius: data.StandRadius, Eye: data.Eye,
				Volumes: arena{a.m}.BodyVolumes(u.ID, u.Definition), Yaw: u.Yaw}
			// a pose may lean or a limb swing off any one ray: the body is somewhere in this patch of its chest
			hit := false
			for _, y := range []float64{0.45, 0.6, 0.75} {
				for _, x := range []float64{-0.4, -0.2, 0, 0.2, 0.4} {
					from := addVec(a.unitFeet(u), [3]float64{x, y * data.StandHeight, -8})
					_, _, h := shown.Trace(from, [3]float64{0, 0, 1}, 30)
					hit = hit || h
				}
			}
			if !hit {
				t.Fatalf("%s %.1f s in: every ray at its chest passes (%d hit volumes)", u.Name(), float64(i)*0.2, len(shown.Volumes))
			}
		}
		a.m.scriptHealth(u.ID, -1e6)
		a.live(4, p)
	}
}

// Catches: a mission's rules on the bodies reaching other modes (the user: "I want main's Moira"): outside a mission a blocked body's record
// is its mover's velocity, as on main. Main keeps each client's ring of the other bodies in every mode since its retribution merge
// (84410dc6: sawBodyRecord no longer gated on m.waves; obstaclesFor and SeenFeet pose a body where its client has it, whatever the
// mode), so the ring is main's rule now and no longer checked here.
func TestAMatchOutsideAMissionKeepsMainsRulesOnTheBodies(t *testing.T) {
	a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 2}, nil)
	for i := 0; i < 60; i++ {
		enemy.TakeCommands([]commands.Command{{Frame: moiraFrame(enemy) + 1, Forward: 127, Yaw: turnAround, Subframe: commands.NoSubframe}})
		m.TakeCommands([]commands.Command{{Frame: moiraFrame(m) + 1, Subframe: commands.NoSubframe}})
		ally.TakeCommands([]commands.Command{{Frame: moiraFrame(ally) + 1, Subframe: commands.NoSubframe}})
		a.run(0.016)
		a.m.RemoteMovements(m)
		if got := a.m.movementOf(enemy.mover, enemy.bodyGUID(), false).Velocity; got != enemy.mover.Velocity {
			t.Fatalf("the record's velocity %v, the mover's %v", got, enemy.mover.Velocity)
		}
	}
}
