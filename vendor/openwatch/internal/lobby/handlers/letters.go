// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

// Letters (content.Letters): the login sends the player's letters not yet read, and the client's OK of one (43100) removes
// it from the profile, so it does not come again at the next login.

func registerLetters(s *lobby.Server) {
	s.Router.Add(jamgroups.LettersOut, 43100, letterRead)
}

// letterRead is 43100 {+0x78 {+0x0 the letter's id, u64 twice, the second 0}, +0x88 its 0EB}: the player pressed OK.
func letterRead(sess *lobby.Session, value jamcodec.Message) {
	id := jamcodec.ListAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	typ, ok := content.LetterOf(jamcodec.UintAt(value, "+0x88"))
	if len(id) == 0 || !ok {
		sess.Logf("[<<<] Letter read: not a letter, ignored")
		return
	}
	n, _ := jamcodec.Uint(id[0])
	if !sess.Profile().ReadLetter(n, typ) {
		sess.Logf("[<<<] Letter %d (0EB %X) read: not in the profile, ignored", n, typ)
		return
	}
	sess.SaveLater()
	sess.Logf("[<<<] Letter %d (0EB %X) read", n, typ)
}
