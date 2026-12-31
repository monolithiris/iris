// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// Catches: Surgical Strike's filter (combat.onlyCriticalsCode) applied to the hitscan rays alone., which clears a
// hit's entity on a region whose multiplier is 1.0, is the hit routine of the projectile component's step handler, and the
// only caller of the struck region's multiplier, so a projectile's direct impact takes it too: Genji's shurikens
// at a Trooper's body take nothing on the card (58 on the All Heroes card), and one at its head takes its critical.
// Assisted: the player and the unit are placed.
func TestSurgicalStrikeFiltersAProjectilesDirectImpact(t *testing.T) {
	for _, c := range []struct {
		card       uint64
		rise, want float64
	}{
		{guidname.CardRetributionAllHeroesNormal, 1, 58},
		{guidname.CardSurgicalStrike, 1, 0},
		{guidname.CardSurgicalStrike, 2, 58}, // the first shuriken at the head (2 x 29), the second at the body
	} {
		if took := burstAtUnit(t, c.card, guidname.HeroGenji, c.rise); took != c.want {
			t.Errorf("card %X: a burst aimed %.0f m over the unit's feet took %v, want %v", c.card, c.rise, took, c.want)
		}
	}
}

// burstAtUnit is how much health one press of the hero's primary fire takes from a Trooper 8 m ahead of him, aimed rise
// metres over its feet, over the half second its projectiles fly.
func burstAtUnit(t *testing.T, card, hero uint64, rise float64) float64 {
	a, p := retributionBench(t, card)
	a.pick(p, hero)
	u := a.runToFight(guidname.HeroTrooper)[0]
	_ = a.m.Teleport(p, a.unitFeet(u))
	a.play(p, 0, 0.2)
	here := p.mover.Position
	a.m.putSpawned(u, [3]float64{here[0], here[1], here[2] + 8}, 180)
	a.run(0.3)
	const turn = 65536 / (2 * math.Pi) // command units a radian
	feet := a.unitFeet(u)
	dx, dz := feet[0]-p.feet()[0], feet[2]-p.feet()[2]
	up := feet[1] + rise - (p.feet()[1] + 1.55)
	yaw, pitch := int(math.Atan2(dx, dz)*turn), int(-math.Atan2(up, math.Hypot(dx, dz))*turn)
	v := a.m.combat.VitalsAt(u.ID)
	before := v.Total()
	p.TakeCommands([]commands.Command{{Frame: p.lastCommand.Frame + 1, Buttons: btnPrimary, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
	a.run(0.016)
	a.play(p, 0, 0.5)
	return before - v.Total()
}
