// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Reinhardt's Charge (graph 0x7D) carries a training bot it catches (n140 pushes, #562/#536) into a wall 6 m behind it: the
// charge's wall test n9 (STUStatescriptStateTrackSlamming, out #559) turns the phase #59 to 2 (n11 -> n14), whose switch n3 begins the pin
// n10 -> n19 -> #29321 = #536 (n202) -> wait n200 -> n201 -> the pin package n30 (300, once), capped by the bot's 200.
func TestTheChargePinsATrainingBotIntoAWall(t *testing.T) {
	t.Parallel()
	_, _, b, _ := knockBotScene(t, "Reinhardt", 4, nil)
	at := b.Position
	tune := func(d *Deps) {
		d.Collision = solidLibrary(t, practice([2]int{1, 0}), wallPlane([3]float64{at[0], at[1], at[2] + 6}, 0))
	}
	travelled, lost, _ := knockBotWith(t, "Reinhardt", 4, btnShift, 1, 150, tune)
	if lost != math.Min(300, botHealth) || travelled > 6 {
		t.Fatalf("charged into a wall 6 m behind it the bot lost %.1f and went %.2f m: want the pin's 300 (n30) capped by %.0f, stopped at the wall", lost, travelled, botHealth)
	}
}
