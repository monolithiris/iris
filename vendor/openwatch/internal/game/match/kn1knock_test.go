// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches (kn1): Concussion Mine and Shield Bash moved neither a training bot nor a hero bot. The mine's damage 0x096B n2
// names its own entity as the centre (STUConfigVarGetOwner): the combat knew no body by that entity and dropped the push (knockOf now
// keeps the entity's place from the statescript's world). Shield Bash 0x0EE3 n15 names no centre and no velocity: its push is
// away from the entity that runs it (HYPOTHESIS, combat/knock.go knockOf). Each must move both targets.
func TestKn1MineAndBashMoveBothTargets(t *testing.T) {
	t.Parallel()
	for _, c := range knockCases {
		if c.ability != "Concussion Mine" && c.ability != "Shield Bash" {
			continue
		}
		t.Run(c.ability, func(t *testing.T) {
			t.Parallel()
			tr, hb := runKnockCase(t, c), runHeroBotKnockCase(t, c)
			t.Logf("%s training away %.2f up %.2f planar %.2f lost %.1f | hero bot away %.2f up %.2f planar %.2f", c.ability, tr.away, tr.up, tr.planar, tr.lost, hb.away, hb.up, hb.planar)
			if tr.planar < 0.5 || hb.planar < 0.5 || tr.lost <= 0 {
				t.Errorf("%s moved the training bot %.2f m (lost %.1f), the hero bot %.2f m; want both pushed", c.ability, tr.planar, tr.lost, hb.planar)
			}
		})
	}
}
