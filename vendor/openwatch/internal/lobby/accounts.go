// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"openwatch/internal/accounts"
	"openwatch/internal/content"
)

// LeaderboardPlayers is every saved account, as the leaderboard ranks them.
func (s *Server) LeaderboardPlayers() []content.BoardPlayer {
	var players []content.BoardPlayer
	for _, name := range s.Accounts.AllSaved() {
		account, err := s.Accounts.Get(name)
		if err != nil {
			s.log().Warnf("[lobby] Could not read the profile of %s: %v", name, err)
			continue
		}
		players = append(players, content.BoardPlayer{Name: account.Name, Profile: account.Profile, Identity: content.IdentityFor(account.ID)})
	}
	return players
}

func (s *Server) top500Places(p *accounts.Profile) map[string]int {
	for _, queue := range content.QueueNames {
		if s.Content.Ranked.OnBoard(p, queue) {
			return s.Content.Leaderboard.Places(p, s.LeaderboardPlayers())
		}
	}
	return nil
}
