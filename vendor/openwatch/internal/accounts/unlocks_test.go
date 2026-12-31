// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"bytes"
	"encoding/json"
	"testing"
	"unsafe"
)

// Two accounts with the same unlocks hold the same texts, read from a file or given by an admin, and save what they did before.
func TestUnlockTextsAreShared(t *testing.T) {
	const saved = `["0x0250000000000001","0x0250000000000002",7]`
	read := func() *Profile {
		p := &Profile{}
		if err := json.Unmarshal([]byte(`{"unlocked_items":`+saved+`}`), p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, given := read(), read(), New()
	given.ChangeUnlocks([]uint64{0x0250000000000001, 0x0250000000000002}, false)
	for i := range 2 {
		text := unsafe.StringData(a.UnlockedItems[i].(string))
		if unsafe.StringData(b.UnlockedItems[i].(string)) != text || unsafe.StringData(given.UnlockedItems[i].(string)) != text {
			t.Errorf("unlock %d is a text of its own in each account", i)
		}
	}
	if out, err := json.Marshal(a.UnlockedItems); err != nil || !bytes.Equal(out, []byte(saved)) {
		t.Errorf("the unlocks are saved as %s (%v), want %s", out, err, saved)
	}
}
