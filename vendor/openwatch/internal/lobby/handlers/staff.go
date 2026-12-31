// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// The Staff room (services.Social.Staff) is a chat channel for the admins alone. An admin's client joins it at its login
// and stays in it in the menu, in a group and in a match: the client keeps one channel of each type, and nothing else
// joins or leaves one of type 2.

// isStaff reports whether the account is an admin: the server allows it the chat commands.
func isStaff(s *lobby.Server, account *accounts.Account) bool {
	return s.ChatCommands != nil && s.ChatCommands(account)
}

// StaffChanged puts a connected account in the Staff room when it is an admin now, else out of it (the admin surface's
// account.admin). A client takes a channel it has, or does not have, as no change. The caller holds
// the state lock.
func StaffChanged(s *lobby.Server, account uint64) {
	if s == nil || s.Social == nil {
		return
	}
	sess := s.SessionOf(account)
	if sess == nil || !sess.LoggedIn() {
		return
	}
	id := uint32(20404)
	if isStaff(s, sess.Account()) {
		id = 20402
	}
	sess.Send(jamgroups.ChatIn, id, content.Message{"+0x78": s.Social.Staff})
}

// notAStaffCommand answers a line in the Staff room that looks like a command and is none, and goes to nobody.
func notAStaffCommand(sess *lobby.Session, text string) {
	command, _, _ := strings.Cut(text, " ")
	sess.Send(jamgroups.ChatIn, 20400, services.ServerLine(fmt.Sprintf("There is no command '%s'. Nobody else sees this line.", command)))
	sess.Logf("[chat] a line in the Staff room that is no command, not delivered")
}
