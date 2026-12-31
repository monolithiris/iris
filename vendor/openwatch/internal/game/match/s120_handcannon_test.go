// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// s120: Doomfist's Hand Cannon "sometimes shows no shooting animation". The fire states of graph 0xD0A (the volley n5 s2 and
// the fire anims n51 s31 / n54 s34, alias 0x22A) must play on the shooter's and the other players' clients as often as the
// server began them: single clicks, a held trigger through the magazine, the first shot after the regeneration, over a clean
// and a lossy link. (n38 s20, alias 0x491, is the regeneration's per-shell anim under the Wait n34: not a fire state; its
// begin that ends in the same tick, when a shell comes back as a shot goes, never reaches a client.)
func TestS120HandCannonFireStatesPlayOnEveryShot(t *testing.T) {
	t.Parallel()
	for _, net := range []s91Net{{}, {delay: 6, lose: 5}} {
		f := s91Fire{"Doomfist", []knockStep{{btnPrimary, 1}, {0, 40}, {btnPrimary, 1}, {0, 40}, {btnPrimary, 1}, {0, 40}, {btnPrimary, 120}, {0, 120}, {btnPrimary, 1}, {0, 40}}}
		out, table := s91Run(t, f, net)
		t.Logf("net %+v:\n%s", net, table)
		for _, k := range [][2]int{{0xD0A, 2}, {0xD0A, 31}, {0xD0A, 34}} {
			c := out[k]
			if c.server == 0 || c.shooter != c.server || c.ally != c.server || c.foe != c.server {
				t.Errorf("net %+v: %04X s%d plays %d/%d/%d times on the shooter's/ally's/foe's clients, the server began it %d times", net, k[0], k[1], c.shooter, c.ally, c.foe, c.server)
			}
		}
	}
}
