// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
)

const (
	competitiveGroup       = 2 // listing +0x76 of a competitive group
	arcadeCompetitiveGroup = 3 // a competitive Arcade card's group (a cup), the card in +0x68
)

// num reads a number out of a message, 0 when it is missing.
func num(m content.Message, key string) uint64 {
	n, _ := jamcodec.Uint(m[key])
	return n
}

// sub reads a nested message, empty when it is missing.
func sub(m content.Message, key string) content.Message {
	v, _ := m[key].(content.Message)
	return v
}

func text(m content.Message, key string) string {
	s, _ := m[key].(string)
	return s
}

// groupRating is the rating a competitive group's spread compares: the best role rating, or the rating on the
// group's competitive Arcade card. ok is false when the group has none.
func groupRating(account *accounts.Account, listing content.Message) (rating int, ok bool) {
	gameType := num(listing, "+0x76")
	if listing["+0x76"] != nil && gameType == competitiveGroup {
		best := 0
		for _, queue := range []string{"tank", "damage", "support"} {
			best = max(best, content.RatingOf(account.Profile, queue))
		}
		return best, true
	}
	if gameType == arcadeCompetitiveGroup {
		if queue := content.EventQueueOf(num(listing, "+0x68")); queue != "" {
			return content.RatingOf(account.Profile, queue), true
		}
	}
	return 0, false
}

// InviteWait is how long an invite waits for an answer.
const InviteWait = inviteSeconds * time.Second

// Invite is a party invite waiting for an answer.
type Invite struct {
	Inviter *accounts.Account
	Invitee *accounts.Account
	Sent    time.Time
	now     func() time.Time
}

// RemainingMS is the time the invite has left, in milliseconds.
func (i *Invite) RemainingMS() int {
	left := i.Sent.Add(inviteSeconds * time.Second).Sub(i.now())
	return max(0, int(left.Milliseconds()))
}

// Party is a group of players with its group finder listing and role queue state. Its fields belong to the
// lobby's lock, not to Social's.
type Party struct {
	PartyID [2]uint64
	Entity  [2]uint64
	Leader  *accounts.Account
	Members []*accounts.Account
	Invites []*Invite // in the order they were sent

	Listing    content.Message // the group finder entry the leader made (52201), nil when not listed
	Searching  bool            // the listing is open in the group finder (party state +0x9A)
	SlotTypes  map[uint64][]int
	Queue      content.Message // the key of the role queue the party is in, else nil
	QueueState int             // the queue entry state (content.QueuePicking, QueueStarting, QueueSearching)

	Roles        map[uint64][]uint64 // account id to chosen role numbers
	Accepted     map[uint64]bool     // members on the role screen
	Ready        map[uint64]bool     // members who pressed Ready
	PassRoles    map[uint64]uint64   // account id to the role a pass is used for
	PassesTaken  map[uint64]bool     // accounts whose pass this search holds
	MergeInvites map[uint64]bool     // leaders asked to merge in (20703)

	Custom *CustomRoom // the custom game room the leader set up; nil outside one
}

func newParty(id, entity [2]uint64, leader *accounts.Account) *Party {
	return &Party{
		PartyID: id, Entity: entity, Leader: leader, Members: []*accounts.Account{leader},
		SlotTypes: map[uint64][]int{}, Roles: map[uint64][]uint64{}, Accepted: map[uint64]bool{},
		Ready: map[uint64]bool{}, PassRoles: map[uint64]uint64{}, PassesTaken: map[uint64]bool{},
		MergeInvites: map[uint64]bool{},
	}
}

// ChatChannel is the party's chat channel.
func (p *Party) ChatChannel() content.Message {
	return content.Message{"+0x0": jamcodec.ID16Hi(p.PartyID[0], p.PartyID[1]), "+0x10": ChannelGroup, "+0x14": 0}
}

// HasMember reports whether the account is in the party.
func (p *Party) HasMember(account *accounts.Account) bool { return slices.Contains(p.Members, account) }

// InviteFor is the pending invite of an account, or nil.
func (p *Party) InviteFor(account *accounts.Account) *Invite {
	for _, i := range p.Invites {
		if i.Invitee == account {
			return i
		}
	}
	return nil
}

func (p *Party) dropInvite(account *accounts.Account) *Invite {
	for i, inv := range p.Invites {
		if inv.Invitee == account {
			p.Invites = append(p.Invites[:i:i], p.Invites[i+1:]...)
			return inv
		}
	}
	return nil
}

// PartyIfAny is the account's party, or nil when it has none yet.
func (s *Social) PartyIfAny(account *accounts.Account) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.parties[account.ID]
}

// PartyOf is the account's party, creating a party of one on first use.
func (s *Social) PartyOf(account *accounts.Account) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.partyOfLocked(account)
}

func (s *Social) partyOfLocked(account *accounts.Account) *Party {
	if party, ok := s.parties[account.ID]; ok {
		return party
	}
	id := [2]uint64{s.randomU64(), s.randomU64()}
	sequence := uint64(s.randomU32())
	entity := [2]uint64{sequence | partyEntityType | idHighTag, s.randomU64()}
	party := newParty(id, entity, account)
	s.setParty(account.ID, party)
	return party
}

// PartyState is 20700 for the party, with the role queue entry and choices while it is in one. Players invited
// and not answered yet come last, as pending tiles.
func (s *Social) PartyState(party *Party) content.Message {
	state := s.membersState(party)
	inner := state["+0x78"].(content.Message)
	records := inner["+0x0"].([]any)
	for _, invite := range party.Invites {
		invitee := invite.Invitee
		records = append(records, s.content.Player.Invitee(invitee.Profile, content.IdentityFor(invitee.ID), invite.RemainingMS()))
	}
	inner["+0x0"] = records
	return state
}

func (s *Social) membersState(party *Party) content.Message {
	members := make([]content.PartyPlayer, len(party.Members))
	for i, m := range party.Members {
		members[i] = content.PartyPlayer{Profile: m.Profile, Identity: content.IdentityFor(m.ID)}
	}
	state := s.content.Player.PartyStateFor(members, party.PartyID, party.Entity, nil)
	inner := state["+0x78"].(content.Message)
	inner["+0x60"] = jamcodec.ID16Hi(party.PartyID[0], party.PartyID[1])
	var room [2]uint64 // the custom game room the party is in, zero when none
	if party.Custom != nil {
		room = party.Custom.ID
	}
	inner["+0x80"] = content.Message{"+0x0": []any{room[0], room[1]}}
	inner["+0x94"] = MembersMayInvite(party)
	records := inner["+0x0"].([]any)
	if party.Listing != nil {
		inner["+0x30"] = []any{party.Listing}
		// +0x9A on: the group is looking for players. The client then refreshes its search, and the leader's
		// panel button reads "Done" and closes the search with 52202 (graphs 01B/164B, 01B/1661). Off, the panel
		// offers "Find more players".
		inner["+0x9A"] = party.Searching
		for i, member := range party.Members {
			if slots := party.SlotTypes[member.ID]; len(slots) > 0 {
				records[i].(content.Message)["+0xA0"] = []any{content.GroupSlot(slots)}
			}
		}
	}
	if party.Queue != nil {
		inner["+0x18"] = []any{content.QueueEntry(party.Queue, party.QueueState)}
		pool := s.PassPool(party)
		for i, member := range party.Members {
			lo := member.ID
			choice := content.RoleChoice(party.Roles[lo], party.Accepted[lo], party.Ready[lo],
				content.PassCount(member.Profile, pool), party.PassRoles[lo])
			records[i].(content.Message)["+0xC8"] = []any{choice}
		}
	}
	return state
}

// Invite invites a player to the inviter's party, creating the party on first use.
func (s *Social) Invite(inviter, target *accounts.Account) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	party := s.partyOfLocked(inviter)
	invite := &Invite{Inviter: inviter, Invitee: target, Sent: s.now(), now: s.now}
	for i, old := range party.Invites {
		if old.Invitee == target { // a new invite replaces an old one in its place
			party.Invites[i] = invite
			return party
		}
	}
	party.Invites = append(party.Invites, invite)
	return party
}

// CancelInvite drops an invite that was not answered yet and returns it, or nil when there is none.
func (s *Social) CancelInvite(party *Party, invitee *accounts.Account) *Invite {
	s.mu.Lock()
	defer s.mu.Unlock()
	return party.dropInvite(invitee)
}

// ExpireInvite drops an invite nobody answered. False when it was answered or replaced by a newer one.
func (s *Social) ExpireInvite(party *Party, invite *Invite) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if party.InviteFor(invite.Invitee) != invite {
		return false
	}
	party.dropInvite(invite.Invitee)
	return true
}

// Join puts the account in a party, leaving its old one.
func (s *Social) Join(account *accounts.Account, party *Party) {
	s.mu.Lock()
	defer s.unlockTelling()
	s.joinLocked(account, party)
}

func (s *Social) joinLocked(account *accounts.Account, party *Party) {
	if old, ok := s.parties[account.ID]; ok && old != party {
		s.leaveLocked(account)
	}
	if !party.HasMember(account) {
		party.Members = append(party.Members, account)
	}
	party.dropInvite(account)
	if party.Custom != nil && !account.Virtual {
		// A guest of the room who joins its party is a member now, in the same place: in the room once.
		party.Custom.Guests = slices.DeleteFunc(party.Custom.Guests, func(g *accounts.Account) bool { return g == account })
		party.Custom.Seat(account.ID) // a full room keeps the member in the party, without a place
	}
	s.setParty(account.ID, party)
}

// Leave removes the account from its party and returns that party, or nil when it had none. A party left empty
// closes its group finder listing, so the caller tells the players who picked it.
func (s *Social) Leave(account *accounts.Account) *Party {
	s.mu.Lock()
	defer s.unlockTelling()
	return s.leaveLocked(account)
}

func (s *Social) leaveLocked(account *accounts.Account) *Party {
	party, ok := s.parties[account.ID]
	if !ok {
		return nil
	}
	s.delParty(account.ID)
	s.gone = append(s.gone, leftChat{account.ID, party.ChatChannel()})
	if i := slices.Index(party.Members, account); i >= 0 {
		party.Members = slices.Delete(party.Members, i, i+1)
	}
	delete(party.SlotTypes, account.ID)
	if room := party.Custom; room != nil {
		// A seated member who leaves the party while the room's match plays (a kick from the group, another group's join)
		// stays in the room as a guest in its seat: its game stays in the match, and Back to Lobby and Restart take it out
		// with the room. Callers whose player leaves the room as well (Leave Game, Remove From Game) drop that place.
		if _, seated := room.Slots[account.ID]; seated && room.Starting && room.Match != [2]int64{} && !account.Virtual {
			if !slices.Contains(room.Guests, account) {
				room.Guests = append(room.Guests, account)
			}
		} else {
			delete(room.Slots, account.ID)
		}
	}
	if len(party.Members) > 0 && party.Leader == account {
		party.Leader = party.Members[0]
	}
	if len(party.Members) == 0 {
		party.Listing = nil
		party.Searching = false
	}
	return party
}
