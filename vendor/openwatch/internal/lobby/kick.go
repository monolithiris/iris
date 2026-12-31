// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

// KickAccount ends the lobby session of an account, if it has one, with a reason the client shows (a text of the client's
// own, by its id: guidname.TextKickedByAdmin, TextKickedBanned, TextKickedSuspended); true when there was a session.
func (s *Server) KickAccount(accountLo uint64, reason uint64) bool {
	sess := s.SessionOf(accountLo)
	if sess == nil {
		return false
	}
	sess.Logf("[>>>] Kicked by the admin")
	sess.Kick(reason)
	return true
}
