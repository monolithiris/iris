// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strconv"
	"strings"
	"testing"
)

// Brigitte's Repair Pack (0x0EDD): E with a teammate 6 m ahead who lost 250 throws the pack. The counted per-index state
// n77 (STUStatescriptStateForEachIndex) is aborted by its own begin and only launches its section (n73 copies parent1.#536/#420, n17 flies
// the pack, n23 plays 0x0EE1 on the teammate, n72 stops the section); 0x0EE1 heals #420 = 110 (0EDD n74) over its time.
// Before the fix the abort dropped the section in the tick it was made and the teammate got nothing.
func TestBrigittesRepairPackHealsTheTeammateItsDataAmount(t *testing.T) {
	t.Setenv("OS1_SECS", "3")
	deps := testDeps(t)
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Brigitte" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Brigitte in the data")
	}
	out, _ := os1Run(t, hero, 36, zBtnE, false, false, true, 0)
	row := strings.Split(out, ",")
	gain, err := strconv.ParseFloat(row[3], 64) // target, pitch, foe_loss, ally_gain
	if err != nil {
		t.Fatalf("row %v: %v", row, err)
	}
	if gain < 109 || gain > 111 {
		t.Fatalf("teammate healed %.0f, want the pack's 110 (row %v)", gain, row)
	}
}
