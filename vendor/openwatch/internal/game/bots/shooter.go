// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package bots

import (
	"openwatch/internal/game/guidname"
)

// Shooter reports whether the bot's spawner gives it the shooter's behaviour, guidname.GraphShooter (0B92): three of the
// Practice Range's bots have it (see the package comment). When one fires, and along what, is its graph's (match/botai.go
// runs it for the bot's controller): it waits, keeps its place and holds its trigger in bursts of 1.75 to 2.5 s, and the
// engine's "spawned" quiets it for 2.75 s. The weapon (0BA3) fires a shot every 0.3 s while the button is held, from the
// bot's two guns in turn (match.botGun).
func (b *Bot) Shooter() bool {
	for _, g := range b.spawner.Graphs {
		if parseHex(g) == guidname.GraphShooter {
			return true
		}
	}
	return false
}
