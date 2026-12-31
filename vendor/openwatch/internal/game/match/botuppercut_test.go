// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// TestBotUppercutLifts: a Rising Uppercut's push ([0,14,7], 0xDD8 n17) and the velocity cap its stun graph sets at its entry
// (0xE7D n5, length set 0) hang on the same mover frame of the bot, the cap folding first, so the bot flies the data's arc
// (apex 14^2 / 2g ~ 5.6 m) instead of stopping one frame after the push (0.22 m when the flight stepped before the scripts).
func TestBotUppercutLifts(t *testing.T) {
	t.Parallel()
	for _, c := range knockCases {
		if c.ability != "Rising Uppercut" {
			continue
		}
		o := runKnockCase(t, c)
		if o.up < 4 || o.away < 4 {
			t.Fatalf("Rising Uppercut lifted the bot %.2f m and carried it %.2f m; want the push's arc (>4 m up and away)", o.up, o.away)
		}
		return
	}
	t.Fatal("no Rising Uppercut case")
}
