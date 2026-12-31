// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strconv"
	"strings"
	"testing"
)

// Catches: Junkrat's RIP-Tire running unwired. The tire (003:039C, made and possessed by his graph 0x0234) has a character
// mover and a first-person component but no hero record names it, so it was no body: its body statescript ran unwired
// (madeHost.WireBody never ran) and its graphs 004B/01CA/01CF/0B8B read STUConfigVarGetEntityPassesFilter, STUConfigVarSeenByEntitiesList, STUConfigVarHasHighlightStat and
// STUConfigVarGetMasterEntity as null, and its detonation hurt nobody. The ult is pressed, the tire detonated with the primary 1 s later,
// with the foe 6 m ahead (os1Run). Before the fix the tire stood still (self_move 0) and the four classes were null.
func TestJunkratsRipTireRunsAsAWiredBodyPet(t *testing.T) {
	deps := testDeps(t)
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Junkrat" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Junkrat in the data")
	}
	t.Setenv("OS1_SECS", "3")
	out, _ := os1Run(t, hero, 38, btnUltimate, false, true, false, -1)
	row := strings.Split(out, ",")
	move, err := strconv.ParseFloat(row[5], 64) // target, pitch, foe_loss, ally_gain, self_hp, self_move
	if err != nil {
		t.Fatalf("row %v: %v", row, err)
	}
	t.Logf("row %v", row)
	for _, col := range row {
		if strings.HasPrefix(col, "STU_") {
			t.Errorf("the tire's graphs read %s as null: its body script is unwired (row %v)", col, row)
		}
	}
	if move < 1 {
		t.Errorf("the driven tire moved %.2f m, want it to roll as a wired body pet (row %v)", move, row)
	}
	// fx15: the detonate buttons are 0233's n20/n21 (0234's n33/n36 are the jump, button 11), armed 1.6 s after the cast;
	// os1Run presses the tire's primary once it is armed (os1PetArmed), and the blast reaches the foe 6 m ahead.
	if loss, _ := strconv.ParseFloat(row[2], 64); loss <= 0 {
		t.Errorf("the foe 6 m from the detonated tire lost %v, want the blast's damage (row %v)", row[2], row)
	}
}
