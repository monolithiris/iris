// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
)

// AvoidEntry builds one player entry for the avoid list (20821): {+0x0 PlayerID, +0x10 AccountID, +0x20 platform}.
// The client marks a player avoided when either ID matches the player record; both carry the account ID and platform 0.
func AvoidEntry(accountLo uint64) Message {
	return Message{"+0x0": jamcodec.ID16(accountLo), "+0x10": jamcodec.ID16(accountLo), "+0x20": 0}
}

// Avoided is 20821: the players the player avoids as a teammate. The client checks "Avoid as Teammate" in the menu of
// each; it keeps no time, so an avoid's end is not shown. An avoid ends by the real time, as the matchmaker reads it, not
// by the clock the client is told.
func (c *Content) Avoided(p *accounts.Profile) Message {
	list := []any{}
	for _, a := range p.ActiveAvoids(time.Now()) {
		list = append(list, AvoidEntry(accounts.ID(a.Name)))
	}
	return Message{"+0x78": list}
}
