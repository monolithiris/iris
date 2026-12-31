// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: a unit's hit reaction sent with no part labels, so the clip searches of its hit graph 0xE20 never find a
// part-specific clip. 0xE20 n4 binds 0x77A's 0x404 to #9571, which its FindAnimation searches (n34, n35, n41, n52) read as
// m_hitPartLabels; the struck part was known only after the reaction had gone (combat.partHurt). Genji's first shuriken at a
// Trooper's head (58, its critical: 0x1231 n6's flinch 0x255F takes 40 to 70) leaves the head's label in #9571. Assisted: the
// player and the unit are placed.
func TestAUnitsHitReactionNamesThePartStruck(t *testing.T) {
	if parts := partsAfterBurst(t, guidname.HeroGenji, 2); len(parts) == 0 {
		t.Fatal("after a shuriken at its head, the Trooper's 0xE20 #9571 holds no part label")
	}
}

// partsAfterBurst fires one press of the hero's primary at a Trooper 8 m ahead, aimed rise metres over its feet, and gives
// what 0xE20's #9571 on its body holds half a second after it.
func partsAfterBurst(t *testing.T, hero uint64, rise float64) expr.Array {
	t.Helper()
	a, p := retributionBench(t, guidname.CardRetributionAllHeroesNormal)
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
	p.TakeCommands([]commands.Command{{Frame: p.lastCommand.Frame + 1, Buttons: btnPrimary, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
	a.run(0.016)
	a.play(p, 0, 0.5)
	in := u.Script().Comp.Running(0xE20)
	if in == nil {
		t.Fatal("the Trooper's body runs no 0xE20")
	}
	v := in.FindVar(expr.InstanceScope, 9571, false)
	if v == nil {
		return nil
	}
	parts, _ := v.Value().(expr.Array)
	return parts
}
