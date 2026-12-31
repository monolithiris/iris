// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// hk4: a search finds the pet a player drives (D.Va's mech) as the player's hero body (searchWorld.drivenFacts): Zarya's
// beam and Winston's Tesla Cannon hurt the mech. Before, the mech was a made entity with filter word 0 and radius 0 that
// every search passed, and the searches found only the parked pilot inside it: 0 to the mech (hk1 matrix noref). The mech's
// armour halves those small ticks (30 of Zarya's 60 to a Soldier: 76 in 0.8 s, 24 of the Tesla's 48).
func TestHk4BeamsAndTheTeslaHurtTheDrivenMech(t *testing.T) {
	t.Parallel()
	mech := hk1Defender{name: "DVa", hero: "D.Va"}
	for _, a := range []hk1Attacker{{"Zarya", "Zarya", "beam", btnPrimary, false, 0}, {"Winston", "Winston", "search", btnPrimary, false, 0}} {
		if loss := hk1Loss(t, mech, a, false); loss < 10 {
			t.Errorf("%s vs D.Va's mech: loss %.1f in 0.8 s at 6 m, want the mech hurt", a.name, loss)
		}
	}
}
