// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"testing"

	"openwatch/internal/gamehost"
)

// The words after .bot are the hero's name (which keeps its own words and a number in it) and the options at its end. After
// upstream's pull request #79 (ErikTheBorn, commit eebc8d78).
func TestBotArgumentsKeepNamesAndReadTrailingOptions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, hero string
		team       gamehost.BotTeam
		puppet     bool
	}{
		{"179", "179", gamehost.BotEnemy, false},
		{"2E0000000000179 -self 1", "2E0000000000179", gamehost.BotEnemy, true},
		{"wrecking ball self 1", "wrecking ball", gamehost.BotSelf, true},
		{"Soldier: 76 SELF 0", "Soldier: 76", gamehost.BotSelf, false},
		{"Cassidy 1", "Cassidy", gamehost.BotEnemy, true},
		{"Cassidy -self", "Cassidy", gamehost.BotEnemy, false},
	} {
		name, options := parseBotRequest(c.text)
		if name != c.hero || options.Team != c.team || options.Puppet != c.puppet {
			t.Errorf("%q: %q %+v", c.text, name, options)
		}
	}
}
