// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/lobby"
	"openwatch/internal/progression"
)

// The achievements, after Boi's player-progression-and-more (b503c05ff): a graph's criterion met in a queue match
// (gamehost.Progress, GameProgress), a queue match's result once its career is filed (GameResult, through the same
// progression.Apply), and the profile as it stands at login (login). Each earned one goes to the client as 28002 (its
// notice), each reward as an unlock (24301 or 24901).

// GameProgress applies the achievements a match reports or saves completion of the Range guide, including for offline players.
// The caller holds the state lock.
func GameProgress(s *lobby.Server, ev gamehost.Progress) {
	t, ok := takeReport(s, ev.Account, progression.OfProgress(ev), s.Now())
	if ok {
		logEarned(t, t.out.Earned, "28002")
	}
}

// logEarned logs each achievement a report earned and how the client got it (sent: its message).
func logEarned(t taken, earned []uint64, sent string) {
	for _, id := range earned {
		t.logf("[>>>] Achievement earned: %s (%s)", guid.Format(id), t.sent(sent))
	}
}

// withAFriend reports whether the account plays in a group with one of its friends.
func withAFriend(s *lobby.Server, account *accounts.Account) bool {
	party := s.Social.PartyIfAny(account)
	if party == nil {
		return false
	}
	for _, member := range party.Members {
		if member == account {
			continue
		}
		for _, friend := range account.Profile.Friends {
			if accounts.SameName(friend, member.Name) {
				return true
			}
		}
	}
	return false
}
