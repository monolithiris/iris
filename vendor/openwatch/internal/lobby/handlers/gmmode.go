// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// deliverAsGM is deliver for a line of an admin in GM mode. A client keeps the name of a line's sender in its player
// cache, where it looks up a name the player types, so the player's own card follows the line. The admin's own
// client draws the line itself with the name its cache has, which another message may have made plain again: it gets the marked card.
func deliverAsGM(s *lobby.Server, members []*accounts.Account, message jamcodec.Message, gm *accounts.Account) {
	sender := jamcodec.MessageAt(jamcodec.MessageAt(message, "+0x90"), "+0x0")
	sender["+0x40"] = services.GMTag(gm.BattleTag())
	deliver(s, members, message, gm.ID)
	for _, account := range members {
		recipient := s.SessionOf(account.ID)
		if recipient != nil && account == gm {
			recipient.SendAll(recipient.OwnCard())
		}
		if recipient != nil && account != gm {
			recipient.Send(jamgroups.Lobby, playerRecord, content.Message{"+0x78": s.Social.PlayerRecord(gm)})
			recipient.Send(jamgroups.Lobby, removeNearbyPlayer, content.Message{"+0x78": jamcodec.ID16(gm.ID)})
		}
	}
}

// gmModeCommand turns GM mode on or off for the admin who types it. It is kept in the profile.
func gmModeCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	if rest != "" {
		return answer{"Use .gmmode alone: it turns GM mode on or off.", commandUsage}
	}
	p := sess.Profile()
	p.GMMode = !p.GMMode
	sess.Save()
	sess.SendAll(sess.OwnCard())
	if p.GMMode {
		return answer{"GM mode is on: your name in chat is red with the Overwatch logo, for the others and for you.", commandDone}
	}
	return answer{"GM mode is off: your name in chat is plain again.", commandDone}
}
