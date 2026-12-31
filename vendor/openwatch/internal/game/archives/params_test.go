// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: an override looked up by another key than the data's ("33C1", the identifier's index in upper hex), so every
// entry plays its schema defaults.
func TestAnEntrysOverridesAreFoundByTheirIdentifiers(t *testing.T) {
	e := Entry{Params: map[string]any{"33C1": 3.0, "352B": "0x0D80000000001234"}}
	if got := e.Num(guidname.IdentifierStartDelay); got != 3 {
		t.Errorf("start delay %v, want the entry's 3", got)
	}
	if got := e.Num(guidname.IdentifierMaxFightDuration); got != 30 {
		t.Errorf("longest %v, want the schema's 30", got)
	}
	if got := e.Text(guidname.IdentifierNextEntry); got != "0x0D80000000001234" {
		t.Errorf("next entry %q", got)
	}
}
