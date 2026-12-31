// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

// OnlineCount counts logged-in accounts, excluding the virtual bot.
func (s *Social) OnlineCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}
