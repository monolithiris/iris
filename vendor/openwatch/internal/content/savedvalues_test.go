// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"encoding/json"
	"testing"

	"openwatch/internal/accounts"
)

// Catches: the profile's saved values (20802 +0x130, as the profile file decodes them: json.Number) not read by key.
func TestSavedValuesReadsTheProfilesKeyValueList(t *testing.T) {
	t.Parallel()
	var p accounts.Profile
	if err := json.Unmarshal([]byte(`{"settings":{"+0x130":[{"+0x0":238,"+0x8":14712687},{"+0x0":0,"+0x8":14687816},{"+0x0":5}]}}`), &p); err != nil {
		t.Fatal(err)
	}
	got := SavedValues(&p)
	if len(got) != 2 || got[0xE07F6F] != 238 || got[0xE01E48] != 0 {
		t.Fatalf("saved values %v", got)
	}
	if SavedValues(nil) != nil || SavedValues(accounts.Default()) != nil {
		t.Fatal("values from nothing")
	}
}
