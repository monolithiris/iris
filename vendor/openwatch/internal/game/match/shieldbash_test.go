// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// shieldBashRun holds Barrier Shield (secondary) up, presses primary under it (0EE3 n22 logical button 20 going down behind
// n78 #14118), then rests; it gives how far Brigitte went along +z, how far the bot went along +z and the health it lost.
func shieldBashRun(t *testing.T, gap float64) (self, away, lost float64) {
	t.Helper()
	a, p, b, frame := knockBotScene(t, "Brigitte", gap, nil)
	vitals := func() float64 {
		if pools, ok := a.m.bodyPools(b.Entity); ok {
			return pools.Now[0] + pools.Now[1] + pools.Now[2]
		}
		return b.Health
	}
	from, bfrom, health := p.mover.Position, b.Position, vitals()
	for _, s := range []knockStep{{btnSecondary, 20}, {btnSecondary | btnPrimary, 2}, {btnSecondary, 60}} {
		for i := 0; i < s.ticks; i++ {
			frame++
			p.TakeCommands([]commands.Command{knockCommand(frame, s)})
			a.run(0.016)
			self = math.Max(self, p.mover.Position[2]-from[2])
			away = math.Max(away, b.Position[2]-bfrom[2])
			health = math.Max(health, vitals())
		}
	}
	return self, away, health - vitals()
}

// TestShieldBashDashesAndHits: Shield Bash under the held barrier (0EE3 n22 logical button 20 going down -> n21 Wait ->
// n20 MovementMod s14: speed slot 0 +5, forward intent 17 set 1, collision 22 set 0) carries Brigitte forward from 6 m and
// n15 ModifyHealth (loadout 0x1DB) deals 5. From 2 m the TrackRay n134 (ahead ((0.75 - #7726) * speed) + #7726 * #9339)
// finds the bot at the begin: n141 sets #488, n20's transition n143 ends the dash in its first tick (n84 on), the hit still
// lands. The push (n15 m_knockbackLateralImpulse without a centre) stays open (OPEN.md sb1/sb2: no stock centre rule), so it is not tested.
func TestShieldBashDashesAndHits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ gap, minSelf, maxSelf float64 }{{6, 4, 6}, {2, 0, 0.5}} {
		self, away, lost := shieldBashRun(t, c.gap)
		t.Logf("gap %.0f: self %.2f m, bot away %.2f m, lost %.1f", c.gap, self, away, lost)
		if self < c.minSelf || self > c.maxSelf {
			t.Errorf("gap %.0f: Brigitte moved %.2f m forward, want %.1f..%.1f", c.gap, self, c.minSelf, c.maxSelf)
		}
		if math.Abs(lost-5) > 0.5 {
			t.Errorf("gap %.0f: bot lost %.1f, want 5 (0EE3 n15)", c.gap, lost)
		}
	}
}
