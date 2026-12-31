// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"slices"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
)

// Member is a chat member record.
func (s *Social) Member(account *accounts.Account) content.Message {
	return content.Message{"+0x0": s.PlayerRecord(account), "+0x68": 0}
}

// Who is message 20401: the channel's member list, the answer to the client's 21701.
func (s *Social) Who(channel content.Message, viewer *accounts.Account) content.Message {
	members := []any{}
	candidates := s.ChannelMembers(channel)
	if (s.IsGeneralChannel(channel) || s.IsStaffChannel(channel)) && !slices.Contains(candidates, viewer) {
		candidates = nil
	}
	for _, account := range candidates {
		members = append(members, s.Member(account))
	}
	return content.Message{"+0x78": channel, "+0x90": members}
}

// ChatMessage is a chat line in a channel.
func (s *Social) ChatMessage(channel content.Message, sender *accounts.Account, text string, flags int) content.Message {
	return content.Message{"+0x78": channel, "+0x90": s.Member(sender), "+0x100": text, "+0x128": flags}
}

// SystemLine is a chat line (20400) of the server's own: a channel of type ChannelSystem and no sender, which the client
// shows in red without a name, in whatever chat tab is open (shown in the 1.74 client 2026-11-20). Any text.
func SystemLine(text string) content.Message {
	return systemLine(ChannelSystem, text)
}

// ServerLine is a yellow system message with a Server label and no player sender.
func ServerLine(text string) content.Message {
	return systemLine(ChannelSystemMessage, "Server: "+text)
}

func systemLine(kind int, text string) content.Message {
	channel := content.Message{"+0x0": jamcodec.ID16Hi(1, 1), "+0x10": kind, "+0x14": 0}
	return content.Message{"+0x78": channel, "+0x100": text, "+0x128": 0}
}

// channelKey is the id of a channel as a pair.
func channelKey(channel content.Message) [2]uint64 {
	id, _ := channel["+0x0"].(content.Message)
	lo, _ := jamcodec.Uint(id["+0x0"])
	hi, _ := jamcodec.Uint(id["+0x8"])
	return [2]uint64{lo, hi}
}

func (s *Social) IsGeneralChannel(channel content.Message) bool {
	return jamcodec.UintAt(channel, "+0x10") == ChannelGeneral &&
		jamcodec.UintAt(channel, "+0x14") == 0 && channelKey(channel) == channelKey(s.General)
}

func (s *Social) IsStaffChannel(channel content.Message) bool {
	return jamcodec.UintAt(channel, "+0x10") == ChannelSystemMessage &&
		jamcodec.UintAt(channel, "+0x14") == 0 && channelKey(channel) == channelKey(s.Staff)
}

// GeneralEnabled reports the player's menu chat preference, also during a match.
func (s *Social) GeneralEnabled(account uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.generalLeft[account]
}

// SetGeneral changes a menu player's General membership and reports a change.
func (s *Social) SetGeneral(account uint64, join bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[account] == nil || s.matchChannel[account] != nil || join == !s.generalLeft[account] {
		return false
	}
	if join {
		delete(s.generalLeft, account)
	} else {
		if s.generalLeft == nil {
			s.generalLeft = map[uint64]bool{}
		}
		s.generalLeft[account] = true
	}
	return true
}

// ChannelMembers lists who is in a channel.
func (s *Social) ChannelMembers(channel content.Message) []*accounts.Account {
	kind, _ := jamcodec.Uint(channel["+0x10"])
	switch kind {
	case ChannelGeneral:
		if !s.IsGeneralChannel(channel) {
			return nil
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := make([]*accounts.Account, 0, len(s.sessions)+1)
		for id, sess := range s.sessions {
			if !s.generalLeft[id] && s.matchChannel[id] == nil {
				out = append(out, sess.Account())
			}
		}
		return append(out, s.registry.Bot)
	case ChannelSystemMessage:
		if s.IsStaff == nil || !s.IsStaffChannel(channel) {
			return nil
		}
		return slices.DeleteFunc(s.Online(), func(a *accounts.Account) bool { return a.Virtual || !s.IsStaff(a) })
	case ChannelMatch:
		key := channelKey(channel)
		s.mu.Lock()
		defer s.mu.Unlock()
		var out []*accounts.Account
		for _, account := range s.onlineLocked() {
			if chat, ok := s.matchChats[account.ID]; ok && chat == key {
				out = append(out, account)
			}
		}
		return out
	case ChannelTeam:
		team, _ := jamcodec.Uint(channel["+0x14"])
		seat := teamSeat{channelKey(channel), int(team)}
		s.mu.Lock()
		defer s.mu.Unlock()
		var out []*accounts.Account
		for _, account := range s.onlineLocked() {
			if in, ok := s.teamChats[account.ID]; ok && in == seat {
				out = append(out, account)
			}
		}
		return out
	case ChannelGroup:
		id, _ := channel["+0x0"].(content.Message)
		if party := s.PartyByID(id); party != nil {
			return append([]*accounts.Account(nil), party.Members...)
		}
		return nil
	}
	return nil
}

// OpenMatchChat is the chat channel of a match's players, which the game's in-match chat posts to.
func (s *Social) OpenMatchChat(matchID [2]uint64, members []*accounts.Account) content.Message {
	channel := content.Message{"+0x0": jamcodec.ID16Hi(matchID[0], matchID[1]), "+0x10": ChannelMatch, "+0x14": 0}
	s.mu.Lock()
	defer s.unlockTelling()
	for _, account := range members {
		if was := s.matchChannel[account.ID]; was != nil && channelKey(was) != channelKey(channel) {
			s.gone = append(s.gone, leftChat{account.ID, was})
		}
		s.matchChats[account.ID] = channelKey(channel)
		s.matchChannel[account.ID] = channel
	}
	return channel
}

// MatchChatOf is the match chat channel the account is in, or nil.
func (s *Social) MatchChatOf(account *accounts.Account) content.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.matchChannel[account.ID]
}

// LeaveMatchChat takes the account out of its match's chat and returns that channel. With a match id, only
// when the chat is that match's: a later match's chat stays.
func (s *Social) LeaveMatchChat(account uint64, matchID *[2]uint64) content.Message {
	s.mu.Lock()
	defer s.unlockTelling()
	channel := s.matchChannel[account]
	if channel == nil {
		return nil
	}
	if matchID != nil && channelKey(channel) != *matchID {
		return nil
	}
	delete(s.matchChats, account)
	delete(s.matchChannel, account)
	s.gone = append(s.gone, leftChat{account, channel})
	return channel
}

// teamSeat is the team chat an account is in: its match and its team there.
type teamSeat struct {
	match [2]uint64
	team  int
}

// TeamChannel is the chat channel of a team of a match: the match's id, type 5, and the team as its index.
func TeamChannel(matchID [2]uint64, team int) content.Message {
	return content.Message{"+0x0": jamcodec.ID16Hi(matchID[0], matchID[1]), "+0x10": ChannelTeam, "+0x14": team}
}

// OpenTeamChat puts the accounts in the chat of their team of a match (TeamChannel), which only the team reads, and
// returns that channel. A later match's team chat takes the place of an earlier one.
func (s *Social) OpenTeamChat(matchID [2]uint64, team int, members []*accounts.Account) content.Message {
	s.mu.Lock()
	defer s.unlockTelling()
	now := teamSeat{matchID, team}
	for _, account := range members {
		if seat, ok := s.teamChats[account.ID]; ok && seat != now {
			s.dropSeatLocked(account.ID)
		}
		s.teamChats[account.ID] = now
		s.setTeamLocked(matchID, account.ID, team)
	}
	return TeamChannel(matchID, team)
}

// SetMatchTeam records the team the game server has the account on in the match (gamehost.Joined, TeamChanged; a team
// below 0: on none) and reports whether it changed. Its seat in a team chat is the caller's to move (SetTeamChat).
func (s *Social) SetMatchTeam(matchID [2]uint64, accountLo uint64, team int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setTeamLocked(matchID, accountLo, team)
}

func (s *Social) setTeamLocked(matchID [2]uint64, accountLo uint64, team int) bool {
	teams := s.teams[matchID]
	if teams == nil {
		teams = map[uint64]int{}
		s.teams[matchID] = teams
	}
	was, had := teams[accountLo]
	teams[accountLo] = team
	return !had || was != team
}

// MatchTeam is the team the game server has the account on in the match, false when it has told none (the account
// plays there no more, or never did). A team below 0 is none: a spectator.
func (s *Social) MatchTeam(matchID [2]uint64, accountLo uint64) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	team, ok := s.teams[matchID][accountLo]
	return team, ok
}

// TeamMembers appends to dst the accounts the game server has on the team of the match, in no set order.
func (s *Social) TeamMembers(matchID [2]uint64, team int, dst []uint64) []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for account, t := range s.teams[matchID] {
		if t == team {
			dst = append(dst, account)
		}
	}
	return dst
}

// MatchPlayers appends to dst the accounts the game server has on a team of the match (no spectator), in no set order.
func (s *Social) MatchPlayers(matchID [2]uint64, dst []uint64) []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for account, team := range s.teams[matchID] {
		if team >= 0 {
			dst = append(dst, account)
		}
	}
	return dst
}

// LeaveMatchTeam forgets the account's team in the match (its game left it); a match with no one left is forgotten.
func (s *Social) LeaveMatchTeam(matchID [2]uint64, accountLo uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if teams := s.teams[matchID]; teams != nil {
		delete(teams, accountLo)
		if len(teams) == 0 {
			delete(s.teams, matchID)
		}
	}
}

// TeamChatOf is the team chat channel the account is in, or nil.
func (s *Social) TeamChatOf(account *accounts.Account) content.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	seat, ok := s.teamChats[account.ID]
	if !ok {
		return nil
	}
	return TeamChannel(seat.match, seat.team)
}

// SetTeamChat puts the account in the chat of a team of a match, as the game server has it now, and returns the channel
// it left (nil when it held none, or that one already) and the one it joined (nil when it held that one already). A seat
// of another match, or of the other team, is the one left.
func (s *Social) SetTeamChat(account *accounts.Account, matchID [2]uint64, team int) (left, joined content.Message) {
	s.mu.Lock()
	defer s.unlockTelling()
	now := teamSeat{matchID, team}
	if seat, ok := s.teamChats[account.ID]; ok {
		if seat == now {
			return nil, nil
		}
		s.dropSeatLocked(account.ID)
		left = TeamChannel(seat.match, seat.team)
	}
	s.teamChats[account.ID] = now
	return left, TeamChannel(matchID, team)
}

// LeaveTeamChat takes the account out of its team chat and returns that channel, or nil. With a match id, only when the
// chat is that match's: a later match's stays. It takes the account's id, so a game that left while its player was
// offline gives its seat up too.
func (s *Social) LeaveTeamChat(accountLo uint64, matchID *[2]uint64) content.Message {
	s.mu.Lock()
	defer s.unlockTelling()
	if seat, ok := s.teamChats[accountLo]; !ok || matchID != nil && seat.match != *matchID {
		return nil
	}
	seat, _ := s.dropSeatLocked(accountLo)
	return TeamChannel(seat.match, seat.team)
}
