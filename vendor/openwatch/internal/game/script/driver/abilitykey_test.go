// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"fmt"
	"strings"
	"testing"
)

// An ability whose cooldown starts lights its key: (shared Ability code, called from event 4 and
// the cooldown re-base, no client-side gate) writes the entity variable 0x195A / 0x195B (start button 35 / 36) to 2.
// Winston (0x10A, button 35, shift at frame 50), Pharah (shift) and Soldier: 76 (E, button 36). The trace names the
// running action as the writer (the SetVar that wrote the cooldown), so the line is matched without it.
func TestAnAbilityWhoseCooldownStartsLightsItsKey(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	cases := []struct {
		name, hero string
		id         int
	}{
		{"winston", "0x02E0000000000009", 0x195A},
		{"pharah", "0x02E0000000000008", 0x195A},
		{"soldier", "0x02E000000000006E", 0x195B},
	}
	for _, c := range cases {
		s, err := parseAgreeScript([]byte(fmt.Sprintf(`{"hero":%q,"frames":110,"inputs":[{"from":10,"to":40,"buttons":1},{"from":50,"to":52,"buttons":8},{"from":70,"to":72,"buttons":16}]}`, c.hero)))
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`"g":"entity","id":%d,"k":"var","o":0,"v":2,`, c.id)
		lit := false
		for _, line := range agreeTrace(t, f, s) {
			if strings.Contains(line, want) {
				lit = true
				break
			}
		}
		if !lit {
			t.Errorf("%s: no write of 2 to entity variable %#x", c.name, c.id)
		}
	}
}

// An idle hero's ability keys are unlit, not absent: every Ability update begins with the cooldown re-base
// , which calls and so writes 1 to the entity variable of
// its start button (35 / 36 / 37 0x195A / 0x195B / 0x195C); the begin sets the state ticking, so
// the first update follows it. With no write the server's owner bag never had the variables and every packet undid the
// client's own 1 (DLL desync, idle rows of every hero). Reinhardt, Genji, Tracer: no input.
func TestAnIdleHerosAbilityKeysAreUnlit(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	for _, hero := range []string{"0x02E0000000000007", "0x02E0000000000029", "0x02E0000000000003"} {
		s, err := parseAgreeScript([]byte(fmt.Sprintf(`{"hero":%q,"frames":20,"inputs":[]}`, hero)))
		if err != nil {
			t.Fatal(err)
		}
		trace := agreeTrace(t, f, s)
		for _, id := range []int{0x195A, 0x195B, 0x195C} {
			want := fmt.Sprintf(`"g":"entity","id":%d,"k":"var","o":0,"v":1,`, id)
			found := false
			for _, line := range trace {
				if strings.Contains(line, want) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("hero %s: no write of 1 to entity variable %#x", hero, id)
			}
		}
	}
}
