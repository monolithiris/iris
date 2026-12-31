// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: Deadeye dealing 0. 022F n11 ApplyAura (aura 0x56, graph 01EE) names a host in m_overrideApplicationEntity (GetOwner) and passes
// the target as parameter 0x5C (param(0x5C)): the mark runs on Cassidy, one instance per target, #536 the target (
// deadeye.md 1/3; 01EE reads 0x9F7/0x8D0/0x9C8 as owner variables only 022F writes). Run on the target with 0x5C unbound,
// 01EE n28 `!hidden(#536, self)` read a null entity, the mark never charged, and the click at 1 s fired nothing.
func TestDeadeyeMarkRunsOnCassidyAndDamagesTheFoe(t *testing.T) {
	t.Parallel()
	var cassidy uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Cassidy" {
			cassidy = h.GUID
		}
	}
	if cassidy == 0 {
		t.Skip("no Cassidy in the data")
	}
	b := os1Bits[37]
	row, loss := os1Run(t, cassidy, 37, b.bits, b.held, true, false, 0)
	// 01DC n5 charges the mark at 100 a second (ChaseVar; 275 only once the owner's 0x8D0 is set): a click at ~1 s deals
	// more than 0 and at most ~110 (100/s x the 1 s + 0.066 s volley delay of 01EE n11).
	if loss <= 0 || loss > 110 {
		t.Fatalf("Deadeye at a foe ahead, primary at 1 s: foe lost %.0f, want (0, 110] (row %s)", loss, row)
	}
	t.Logf("foe loss %.1f; row %s", loss, row)
}
