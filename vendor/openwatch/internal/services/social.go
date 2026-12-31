// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	crand "crypto/rand"
	"encoding/binary"
	"io"
	"strings"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
)

// Friends, parties and chat for several players on one lobby server.
//
// Friends are added by BattleTag and saved in both profiles. The virtual bot joins parties on invitation.
//
// A chat channel is {"+0x0": id, "+0x10": type, "+0x14": index}. Types 1 and 2 are red and yellow system lines; the
// admins' Staff room is a channel of type 2 too, which the client names "System".
// Type 4 is for a party (the id is the party id), 5 for a team of a match (the id is the match id, the index the
// team), 6 for the players of a match (the id is the match id) and 7 for General. Whispers (type 3) use their own
// messages. 5 is the team chat: a 1.74 client joined to {match, 5, team} switched its chat to the team channel and
// joined the team's voice channel, which it names after that channel (2026-11-07, gap-voice). That 6 is the match
// ("All") chat is not confirmed yet.

// Chat channel types.
const (
	ChannelSystem        = 1
	ChannelSystemMessage = 2
	ChannelGroup         = 4
	ChannelTeam          = 5
	ChannelMatch         = 6
	ChannelGeneral       = 7
)

const (
	// A party entity id carries this type and tag in its high bytes, like the one in NewIdentity.
	partyEntityType uint64 = 0x1D << 40
	idHighTag       uint64 = 1 << 56
	// socialSettings is the saved block of the Social options (22202).
	socialSettings = "+0x10D"
	// inviteSeconds: a party invite waits this long for an answer, as the invitee's popup does.
	inviteSeconds = 25
)

// Session is what Social needs to know of a logged-in client: whose it is.
type Session interface {
	Account() *accounts.Account
}

// Social is the online presence, parties and chat channels shared by every session.
type Social struct {
	registry *accounts.Registry
	content  *content.Content
	random   io.Reader
	now      func() time.Time

	mu           sync.Mutex // guards the maps below; parties' own fields belong to the lobby's lock
	sessions     map[uint64]Session
	parties      map[uint64]*Party
	partyOrder   []uint64 // account ids in the order they first got a party
	matchChats   map[uint64][2]uint64
	matchChannel map[uint64]content.Message
	teamChats    map[uint64]teamSeat
	// teams is the team each account plays on in each match, as the game server pushes it (the lobby's
	// SetMatchTeam from gamehost.Joined and TeamChanged, LeaveMatchTeam at gamehost.Left), seeded with the matchmaker's
	// teams at the match's start (OpenTeamChat). Unlike a seat it does not go with a client that goes.
	teams map[[2]uint64]map[uint64]int

	// General is the menu's default chat channel.
	General     content.Message
	generalLeft map[uint64]bool
	// Staff is the chat channel of the accounts IsStaff holds for (nil: for none).
	Staff   content.Message
	IsStaff func(*accounts.Account) bool

	// Left, when set, is told of every party, team or match chat channel an account leaves (its party left, removed or
	// merged away, another party joined, its team's seat moved, given up or gone with its client, its match's chat left or
	// replaced by a later match's), after the Social's lock is
	// released: the voice rooms named after those channels follow (lobby.Server.VoiceRooms). gone holds them until
	// then: every leave of a party (leaveLocked), every seat taken away (dropSeatLocked) and every match chat left records one, and a function
	// that may make one releases the lock with unlockTelling.
	Left func(accountLo uint64, chat content.Message)
	// FriendActivity reports the connected friend’s lobby activity under the lobby state lock.
	FriendActivity func(*accounts.Account) content.PresenceActivity
	gone           []leftChat
}

// leftChat is a party, team or match chat channel an account left.
type leftChat struct {
	account uint64
	chat    content.Message
}

// unlockTelling releases the lock, then tells Left of the channels left meanwhile.
func (s *Social) unlockTelling() {
	gone := s.gone
	s.gone = nil
	s.mu.Unlock()
	if s.Left == nil {
		return
	}
	for _, g := range gone {
		s.Left(g.account, g.chat)
	}
}

// dropSeatLocked takes the account's team seat away and records the channel it leaves.
func (s *Social) dropSeatLocked(accountLo uint64) (teamSeat, bool) {
	seat, ok := s.teamChats[accountLo]
	if ok {
		delete(s.teamChats, accountLo)
		s.gone = append(s.gone, leftChat{accountLo, TeamChannel(seat.match, seat.team)})
	}
	return seat, ok
}

// NewSocial returns a Social over the account registry. random is the source of ids (nil: the system's) and
// now the clock for invite deadlines (nil: the system's).
func NewSocial(registry *accounts.Registry, c *content.Content, random io.Reader, now func() time.Time) *Social {
	if random == nil {
		random = crand.Reader
	}
	if now == nil {
		now = time.Now
	}
	s := &Social{
		registry: registry, content: c, random: random, now: now,
		sessions: map[uint64]Session{}, parties: map[uint64]*Party{},
		matchChats: map[uint64][2]uint64{}, matchChannel: map[uint64]content.Message{},
		teamChats: map[uint64]teamSeat{}, teams: map[[2]uint64]map[uint64]int{},
	}
	// General's and Staff's ids are the server's own, drawn once.
	s.General = content.Message{"+0x0": jamcodec.ID16Hi(s.randomU64(), s.randomU64()), "+0x10": ChannelGeneral, "+0x14": 0}
	s.Staff = content.Message{"+0x0": jamcodec.ID16Hi(s.randomU64(), s.randomU64()), "+0x10": ChannelSystemMessage, "+0x14": 0}
	return s
}

func (s *Social) randomU64() uint64 {
	var b [8]byte
	if _, err := io.ReadFull(s.random, b[:]); err != nil {
		panic(err) // the system's random source does not fail; a test's has enough bytes
	}
	return binary.LittleEndian.Uint64(b[:])
}

func (s *Social) randomU32() uint32 {
	var b [4]byte
	if _, err := io.ReadFull(s.random, b[:]); err != nil {
		panic(err)
	}
	return binary.LittleEndian.Uint32(b[:])
}

// setParty records the party of an account, remembering the order accounts first got one.
func (s *Social) setParty(accountLo uint64, p *Party) {
	if _, ok := s.parties[accountLo]; !ok {
		s.partyOrder = append(s.partyOrder, accountLo)
	}
	s.parties[accountLo] = p
}

func (s *Social) delParty(accountLo uint64) {
	delete(s.parties, accountLo)
	for i, id := range s.partyOrder {
		if id == accountLo {
			s.partyOrder = append(s.partyOrder[:i:i], s.partyOrder[i+1:]...)
			break
		}
	}
}

// Register records a logged-in client.
func (s *Social) Register(account *accounts.Account, session Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[account.ID] = session
	delete(s.generalLeft, account.ID)
}

// Unregister forgets a client that left, and its team chat seat: its next client holds no team chat.
func (s *Social) Unregister(accountLo uint64) {
	s.mu.Lock()
	defer s.unlockTelling()
	delete(s.sessions, accountLo)
	delete(s.generalLeft, accountLo)
	s.dropSeatLocked(accountLo)
}

// SessionOf is the logged-in client of an account, if any.
func (s *Social) SessionOf(accountLo uint64) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[accountLo]
	return session, ok
}

// Online lists the accounts of every logged-in client, then the bot.
func (s *Social) Online() []*accounts.Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.onlineLocked()
}

func (s *Social) onlineLocked() []*accounts.Account {
	out := make([]*accounts.Account, 0, len(s.sessions)+1)
	for _, session := range s.sessions {
		out = append(out, session.Account())
	}
	return append(out, s.registry.Bot)
}

// FriendsOf returns the saved accounts in the player's friends list.
func (s *Social) FriendsOf(me *accounts.Account) ([]*accounts.Account, error) {
	if len(me.Profile.Friends) == 0 {
		return nil, nil
	}
	friends := make([]*accounts.Account, 0, len(me.Profile.Friends))
	saved := map[string]string{}
	for _, name := range s.registry.AllSaved() {
		saved[strings.ToLower(name)] = name
	}
	for _, name := range me.Profile.Friends {
		if accounts.SameName(name, accounts.BotName) {
			friends = append(friends, s.registry.Bot)
			continue
		}
		if full, ok := saved[strings.ToLower(name)]; ok {
			friend, err := s.registry.Get(full)
			if err != nil {
				return nil, err
			}
			friends = append(friends, friend)
		}
	}
	return friends, nil
}

// PlayerRecord is the card of an account.
func (s *Social) PlayerRecord(account *accounts.Account) content.Message {
	return s.content.Player.Record(account.Profile, content.IdentityFor(account.ID))
}

// IsOnline reports whether the account is connected (the bot always is).
func (s *Social) IsOnline(account *accounts.Account) bool {
	if account.Virtual {
		return true
	}
	_, ok := s.SessionOf(account.ID)
	return ok
}

// EffectiveStatus is how friends see the account: offline when not connected, else its chosen status (which may
// be appear-offline). The bot is always online.
func (s *Social) EffectiveStatus(account *accounts.Account) int {
	if account.Virtual {
		return content.StatusOnline
	}
	if _, ok := s.SessionOf(account.ID); !ok {
		return content.StatusOffline
	}
	return account.Status
}

// FriendCards are the cards of the player's visible online friends, for 20809.
func (s *Social) FriendCards(me *accounts.Account) ([]any, error) {
	friends, err := s.FriendsOf(me)
	if err != nil {
		return nil, err
	}
	cards := []any{}
	for _, friend := range friends {
		if s.EffectiveStatus(friend) != content.StatusOffline {
			cards = append(cards, s.content.Player.FriendCard(friend.Profile, content.IdentityFor(friend.ID)))
		}
	}
	return cards, nil
}

// SetStatus sets the status picked in the dropdown.
func (s *Social) SetStatus(account *accounts.Account, status int) { account.Status = status }

// Presence is the account's presence as its friends see it (27113, 27100 +0xA8).
func (s *Social) Presence(account *accounts.Account) []any {
	p := presenceOf(account, s.EffectiveStatus(account), false)
	if p.Status != content.StatusOffline && s.FriendActivity != nil {
		p.Activity = s.FriendActivity(account)
	}
	return p.Records()
}

// OwnPresence is the account's presence as its own client is to see it: the status picked in the dropdown, which
// the dropdown and the name card show only once it comes back here.
func (s *Social) OwnPresence(account *accounts.Account) []any {
	return presenceOf(account, account.Status, true).Records()
}

// OfflinePresence is the presence of the friends the player sees offline: those not connected and those who appear
// offline.
func (s *Social) OfflinePresence(me *accounts.Account) ([]any, error) {
	records := []any{}
	friends, err := s.FriendsOf(me)
	if err != nil {
		return nil, err
	}
	for _, friend := range friends {
		if s.EffectiveStatus(friend) == content.StatusOffline {
			records = append(records, s.Presence(friend)...)
		}
	}
	return records, nil
}

func presenceOf(account *accounts.Account, status int, own bool) content.Presence {
	last := account.Profile.LastOnline
	if last == 0 {
		last = account.Created
	}
	return content.Presence{AccountLo: account.ID, BattleTag: account.BattleTag(), LastOnline: last, Status: status, Own: own}
}

// FriendsState is message 27100: friends, incoming friend requests, and presence: the player's own, then every
// friend's, online or not (the client lists only the friends it has presence for), and the ignore list.
func (s *Social) FriendsState(me *accounts.Account) (content.Message, error) {
	friends, err := s.FriendsOf(me)
	if err != nil {
		return nil, err
	}
	entries := []any{}
	records := s.OwnPresence(me)
	for _, friend := range friends {
		entries = append(entries, FriendEntry(friend))
		records = append(records, s.Presence(friend)...)
	}
	requests, err := s.requestsFor(me)
	if err != nil {
		return nil, err
	}
	ignored := make([]any, 0, len(me.Profile.Ignored))
	for _, id := range me.Profile.Ignored {
		ignored = append(ignored, content.Message{"+0x0": jamcodec.ID16(id)})
	}
	return content.Message{"+0x78": entries, "+0x90": requests, "+0xA8": records, "+0xC0": ignored}, nil
}

// FriendEntry is one friend of the list (27100 +0x78, 27105).
func FriendEntry(friend *accounts.Account) content.Message {
	// +0x10 is not a time: with the current time in it every friend showed as a favorite.
	return content.Message{"+0x0": jamcodec.ID16(friend.ID), "+0x10": 0, "+0x18": 0}
}

func (s *Social) requestsFor(me *accounts.Account) ([]any, error) {
	out := []any{}
	for _, name := range me.Profile.FriendRequests {
		if accounts.SameName(name, accounts.BotName) {
			continue
		}
		inviter, err := s.registry.Get(name)
		if err != nil {
			return nil, err
		}
		out = append(out, RequestRecord(me, inviter))
	}
	return out, nil
}

// RequestRecord is one friend request to me (27100 +0x90, 27107).
func RequestRecord(me, inviter *accounts.Account) content.Message {
	return content.Message{
		"+0x0":  jamcodec.ID16(inviter.ID),
		"+0x10": jamcodec.ID16(me.ID),
		"+0x20": inviter.ID, // the request id: one request per inviter
		"+0x28": 0,
		"+0x30": inviter.BattleTag(),
		"+0x58": me.BattleTag(),
	}
}
