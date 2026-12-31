// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"
)

// Catches: the server's entity of a projectile taken away when the flight ends without an explosion, though the entity runs
// graphs of its own. Sombra's Translocator 0x1575 (e: sticks with fuse 0 under a volley lifetime) and Mei's Blizzard drone
// 0x0946 (ult: lands on the floor; graph 0x065E is the storm, TrackTargets + ModifyHealth) both went 0.13-0.16 s after the
// throw (me5 sweep): no translocator to go back to, no storm on the server. Fails without combat.keepStopped keeping them.
func TestTranslocatorAndBlizzardOutliveTheirProjectile(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, c := range []struct {
		hero, entity string
		buttons      int
		ult          bool
	}{{"Sombra", "1575", zBtnE, false}, {"Mei", "0946", btnUltimate, true}} {
		var guid uint64
		for _, h := range deps.Heroes.All() {
			if h.Name == c.hero {
				guid = h.GUID
			}
		}
		rows := me5Run(t, guid, c.buttons, c.ult)
		found := false
		for _, r := range rows {
			f := strings.Split(r, ",")
			if len(f) > 7 && f[0] == c.entity {
				found = true
				// Mei's storm ends itself by its graph: 065E n13 0.2 s, n0 MoveTo 0.2 s, n19 chase 4.25 to 0 at rate 1, n12 0.5 s
				// = 5.15 s from message.flight_ended, about 0.2 s of flight after the throw these rows count from (TestBlizzardsDroneRisesAndItsCopyStandsAtIt).
				if !strings.HasPrefix(f[6], "alive@end") && !strings.HasPrefix(f[6], "removed@5.3") {
					t.Errorf("%s: entity %s went with its projectile (%s), want it standing after the flight", c.hero, c.entity, f[6])
				}
			}
		}
		if !found {
			t.Errorf("%s: no entity %s made (rows %v)", c.hero, c.entity, rows)
		}
	}
}
