// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// A body's own explosion at its feet pushes it (Soldier: 76's Helix Rockets, Zarya's grenade, Pharah's rocket, looking down):
// the push is the server's alone (the owner's client takes a push's velocity only from the server's stream: receiver
// , its one caller; mover.KnockedUntil), so the owner is corrected from the push until its mod ends. Without
// that the server's body flew 0.6 to 1.1 m that the owner's client never had (ds1/ds4 probes, ServerMoves 0).
func TestASelfKnockCorrectsTheOwnerForThePushWindow(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, c := range []struct {
		name    string
		buttons int
		pitch   int
	}{{"Soldier: 76", 0x02, 6000}, {"Zarya", 0x02, 12000}, {"Pharah", 0x01, 6000}} {
		// Zarya's grenade (0x0241 n41) leaves 0.1 above the aim (launch model m_verticalOffset = #7396, lifted; the client's spawn
		// context adds it too): at 33 degrees down (6000) it leaves at 28 and bursts out of the
		// self-push reach, so she looks 66 degrees down (12000) to put it at her feet as a player does.
		r := ds4Run(t, heroGUID(t, deps, c.name), c.buttons, false, c.pitch, 0, 1)
		moved := unitDist(r.pos[1], r.pos[ds4Ticks])
		corrected := 0
		for f := uint32(1); f <= ds4Ticks; f++ {
			if r.sm[f] {
				corrected++
			}
		}
		if moved < 0.3 {
			t.Fatalf("%s: the explosion at the feet moved the body %.3f m, want a push", c.name, moved)
		}
		// the push's mod lasts mover.knockback_time (20 ticks); the owner is corrected through it
		if corrected < 20 {
			t.Errorf("%s: pushed %.3f m, owner corrected %d frames, want >= 20 (the push window)", c.name, moved, corrected)
		}
	}
}
