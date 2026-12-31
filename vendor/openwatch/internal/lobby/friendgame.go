// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"reflect"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// RefreshFriendGames updates the actions a session can use after its room changes.
func (s *Session) RefreshFriendGames() {
	if s.Server.FriendGameDescriptor == nil || !s.LoggedIn() {
		return
	}
	for _, name := range s.Profile().Friends {
		if friend := s.Server.onlineFriend(name); friend != nil {
			s.UpdateFriendGame(friend.Account())
		}
	}
}

// UpdateFriendGame sends or withdraws the target's entry for the stock Join Game and Spectate actions.
// The caller holds the state lock.
func (s *Session) UpdateFriendGame(target *accounts.Account) {
	if s.Server.FriendGameDescriptor == nil || !s.LoggedIn() {
		return
	}
	descriptor := s.Server.FriendGameDescriptor(s.Server, s.Account(), target)
	previous := s.friendGames[target.ID]
	if reflect.DeepEqual(descriptor, previous) {
		return
	}

	id := jamcodec.ID16(target.ID)
	update := content.Message{}
	if descriptor == nil {
		update["+0xA8"] = []any{id}
	} else {
		// 31801 keys the record by +0x130 and passes the copied descriptor to join requests (52900).
		update["+0x78"] = []any{content.Message{
			"+0x0":   descriptor,
			"+0x60":  content.Message{"+0x0": s.Server.Social.PlayerRecord(target)},
			"+0x130": content.Message{"+0x0": id},
		}}
	}
	if s.Send(jamgroups.PlatformFriends, 31801, update) {
		if descriptor == nil {
			delete(s.friendGames, target.ID)
		} else {
			if s.friendGames == nil {
				s.friendGames = make(map[uint64]content.Message)
			}
			s.friendGames[target.ID] = descriptor
		}
	}
}

// NotifyFriendGame refreshes a target's match availability after its room or seat changes.
// The caller holds the state lock.
func (s *Server) NotifyFriendGame(target *accounts.Account) {
	s.notifyFriendUpdates(target, false, s.FriendGameDescriptor != nil && !target.Virtual)
}
