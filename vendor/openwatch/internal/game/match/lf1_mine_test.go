// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// Catches (lf1, user live w153): "Junkrat concussion mine sends him up even if he is not even near the concussion mine". The
// mine's damage 0x096B n2 lands on the entities its TrackTargets n1 lists (#375), a search of 3 m (#6252, n46) round the mine;
// its knockback rings (r 999) do not limit it. His own self-knock is his graph's: 0x096A n37 #431 = STUConfigVarGetProjectileLogicalPosition{#5875}, the
// mine's place, then n27 dist(owner(), #431) <= 3.5 -> n26 the movement action 15 x away + (0, 15, 0). The server had no answer
// for STUConfigVarGetProjectileLogicalPosition, so #431 was none, dist read it as 0 and the test passed at any distance. A mine detonated 11 m from Junkrat must not move him, and must still push the
// bot it lies beside.
func TestLf1AFarConcussionMineLeavesJunkratInPlace(t *testing.T) {
	t.Parallel()
	var c knockCase
	for _, k := range knockCases {
		if k.ability == "Concussion Mine" {
			c = k
		}
	}
	a, p, b, frame := knockBotScene(t, c.hero, c.gap, knockTune(t, c))
	raiseHero(a, p, c)
	var self, bot float64
	var from, botFrom [3]float64
	for si, s := range c.steps {
		for i := 0; i < s.ticks; i++ {
			if si == 2 && i == 0 {
				from, botFrom = p.mover.Position, b.Position
			}
			frame++
			p.TakeCommands([]commands.Command{knockCommand(frame, s)})
			a.run(0.016)
			if si >= 2 {
				d := [3]float64{p.mover.Position[0] - from[0], p.mover.Position[1] - from[1], p.mover.Position[2] - from[2]}
				self = math.Max(self, math.Sqrt(d[0]*d[0]+d[1]*d[1]+d[2]*d[2]))
				bot = math.Max(bot, math.Hypot(b.Position[0]-botFrom[0], b.Position[2]-botFrom[2]))
			}
		}
	}
	t.Logf("after the detonation Junkrat (%x) moved %.2f m, the bot (%x) %.2f m", p.body, self, b.Entity, bot)
	if self > 0.25 {
		t.Errorf("a mine detonated %v m away moved Junkrat %.2f m; want him left in place (search radius 3 m)", c.gap, self)
	}
	if bot < 0.5 {
		t.Errorf("the mine moved the bot beside it %.2f m; want it pushed", bot)
	}
}
