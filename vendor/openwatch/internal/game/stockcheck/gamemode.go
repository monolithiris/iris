// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"

	"openwatch/internal/game/world"
)

// CheckGameMode checks component 114's m_gameRulesetGUID (field 2) against the ruleset in GameSetup.
// It must be 0 or an STUGameRuleset (0C0) GUID matching the loaded ruleset.
func CheckGameMode(c world.Component, setupRuleset uint64) error {
	if c.Index != 114 {
		return nil
	}
	var ruleset uint64
	if len(c.Values) >= 3 && c.Values[2] != nil {
		value, ok := c.Values[2].(uint64)
		if !ok {
			return fmt.Errorf("component 114 field 2 is a %T, want a 0C0 GUID or 0", c.Values[2])
		}
		ruleset = value
	}
	if ruleset != 0 && ruleset>>48 != 0x0FD0 {
		return fmt.Errorf("component 114 m_gameRulesetGUID = %016X, want an STUGameRuleset or 0", ruleset)
	}
	if ruleset != setupRuleset {
		return fmt.Errorf("component 114 m_gameRulesetGUID = %016X, want the loaded ruleset %016X", ruleset, setupRuleset)
	}
	return nil
}
