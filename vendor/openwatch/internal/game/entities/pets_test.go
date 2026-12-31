// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
)

// Ported from main's gamedata TestThePetLimitsAreTheInstalls (#80): main ships the install's STUPetComponent m_maxNumPetsThisType
// per definition as data/; ours reads the same field from the parsed definitions at load
// (entities.MostPets). Main's file (testdata/pet_limits_main.json) is the oracle: every definition with a pet component
// has main's limit, and no other definition has one (a turret's 3, 0x2658).
func TestThePetLimitsAreTheInstalls(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/pet_limits_main.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Pets map[string]int `json:"pets"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	want := map[uint64]int{}
	for key, most := range file.Pets {
		guid, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(key), "0x"), 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		want[guid] = most
	}
	s := gamedatatest.Graphs(t)
	got := map[uint64]int{}
	for guid, e := range s.Entities() {
		if most, ok := entities.MostPets(e); ok {
			got[guid] = most
		}
	}
	for guid, most := range want {
		if got[guid] != most {
			t.Errorf("definition %016X keeps %d pets, main's install file %d", guid, got[guid], most)
		}
	}
	for guid, most := range got {
		if _, ok := want[guid]; !ok {
			t.Errorf("definition %016X keeps %d pets, main's install file has no limit", guid, most)
		}
	}
	if got[guidname.EntitySentryTurret] != 3 {
		t.Errorf("a turret's limit is %d, want 3", got[guidname.EntitySentryTurret])
	}
}
