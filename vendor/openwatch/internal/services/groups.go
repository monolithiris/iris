// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"cmp"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
)

// Group finder slot types.
const (
	AnySlot     = 1
	TankSlot    = 2
	SupportSlot = 3
	DamageSlot  = 4
)

// Group finder filters (52200 +0x78), found by changing one filter at a time on the client's filter screen
// (05A/0668). The client does not filter the found groups itself. +0x8 is the row picked in the game type list
// (0 any, 1 quick play, 2 competitive, 3 arcade, 4 versus AI); +0xC is that type as the listings carry it in
// +0x76 (0, 1, 2, 4, 5; seen in game). +0x0 u64 and +0x11 bool are unknown.
var (
	// yesNoFilters are roles assigned and voice chat: 0 any, 1 no, 2 yes.
	yesNoFilters = []struct{ filter, flag string }{{"+0xD", "+0x77"}, {"+0xE", "+0x78"}}
	// freeSlotFilters are the free tank, damage and support slots asked for.
	freeSlotFilters = []struct {
		filter   string
		slotType int
	}{{"+0x12", TankSlot}, {"+0x13", DamageSlot}, {"+0x14", SupportSlot}}
)

// Group is a listed party as the group finder shows it (52300): its party state.
func (s *Social) Group(party *Party) content.Message {
	return s.membersState(party)["+0x78"].(content.Message)
}

// ListedGroups are the parties whose listing is open in the group finder.
func (s *Social) ListedGroups() []*Party {
	s.mu.Lock()
	parties := s.uniquePartiesLocked()
	s.mu.Unlock()
	var out []*Party
	for _, p := range parties {
		if p.Listing != nil && p.Searching {
			out = append(out, p)
		}
	}
	return out
}

// uniquePartiesLocked lists each party once, in the order its first member was added.
func (s *Social) uniquePartiesLocked() []*Party {
	seen := map[*Party]bool{}
	var out []*Party
	for _, id := range s.partyOrder {
		if p, ok := s.parties[id]; ok && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// FreeSlotTypes are the listed group's slots nobody fills yet, as slot types.
func (s *Social) FreeSlotTypes(party *Party) []int {
	var free []int
	if party.Listing != nil {
		if slots, ok := party.Listing["+0x80"].([]any); ok {
			for _, v := range slots {
				n, _ := jamcodec.Uint(v)
				free = append(free, int(n))
			}
		}
	}
	for _, member := range party.Members {
		taken := party.SlotTypes[member.ID]
		if len(taken) == 0 {
			continue
		}
		if i := slices.Index(free, taken[0]); i >= 0 {
			free = slices.Delete(free, i, i+1)
		}
	}
	return free
}

// PassPool is the priority pass pool of the queue the party is in.
func (s *Social) PassPool(party *Party) uint64 {
	return s.content.Arcade.PassPool(num(sub(party.Queue, "+0x0"), "+0x0"))
}

// MatchesFilters reports whether a listed group passes the filters of a search: +0xC game type (+0x0 its
// competitive Arcade card for type 3), +0xD roles assigned, +0xE voice chat, +0xF minimum endorsement the group
// asks for, +0x10 minimum players, +0x12/+0x13/+0x14 free tank/damage/support slots, +0x15 free slots of any
// role, +0x18 slot types that must be free, +0x30 texts to find in the name or the creator. +0x11 is
// "only players of my platform" (forced on for competitive games, hidden without crossplay); every player here
// is on PC, so it filters nothing.
func (s *Social) MatchesFilters(party *Party, wanted content.Message) bool {
	listing := party.Listing
	if listing == nil {
		listing = content.Message{}
	}
	if gameType := num(wanted, "+0xC"); gameType != 0 {
		if t := num(listing, "+0x76"); t != 0 && t != gameType {
			return false
		}
	}
	if card := num(wanted, "+0x0"); card != 0 {
		if c := num(listing, "+0x68"); c != 0 && c != card {
			return false
		}
	}
	for _, f := range yesNoFilters {
		if w := num(wanted, f.filter); w != 0 {
			flag, _ := listing[f.flag].(bool)
			if flag != (w == 2) {
				return false
			}
		}
	}
	if num(listing, "+0x70") < num(wanted, "+0xF") || uint64(len(party.Members)) < num(wanted, "+0x10") {
		return false
	}
	return matchesFreeSlots(s.FreeSlotTypes(party), wanted) && matchesNames(listing, wanted)
}

// matchesFreeSlots checks the free-slot filters (+0x12 to +0x15 and +0x18) against the party's free slot types.
func matchesFreeSlots(free []int, wanted content.Message) bool {
	for _, f := range freeSlotFilters {
		count := 0
		for _, t := range free {
			if t == f.slotType || t == AnySlot {
				count++
			}
		}
		if uint64(count) < num(wanted, f.filter) {
			return false
		}
	}
	if uint64(len(free)) < num(wanted, "+0x15") {
		return false
	}
	if required, ok := wanted["+0x18"].([]any); ok {
		for _, v := range required {
			n, _ := jamcodec.Uint(v)
			if !slices.Contains(free, int(n)) && !slices.Contains(free, AnySlot) {
				return false
			}
		}
	}
	return true
}

// matchesNames checks the texts to find (+0x30) against the group's name and its creator.
func matchesNames(listing, wanted content.Message) bool {
	creator, _, _ := strings.Cut(text(sub(listing, "+0x0"), "+0x40"), "#")
	names := strings.ToLower(text(listing, "+0xA0") + " " + creator)
	if entries, ok := wanted["+0x30"].([]any); ok {
		for _, e := range entries {
			entry, _ := e.(content.Message)
			if !strings.Contains(names, strings.ToLower(text(entry, "+0x0"))) {
				return false
			}
		}
	}
	return true
}

// CanJoin reports whether the player meets the group's requirements: its minimum endorsement level (+0x70)
// and, for a competitive group, its rating spread (+0x74, the "+/- 150" slider). The client checks neither
// (tested in game; it only sorts the found groups by them), so the search hides the group and a join is
// refused. The spread is measured between the ratings of the player and the leader: the best role ones, or
// those on the group's competitive Arcade card.
func CanJoin(party *Party, account *accounts.Account) bool {
	if account.Virtual {
		return true
	}
	listing := party.Listing
	if listing == nil {
		listing = content.Message{}
	}
	if uint64(account.Profile.EndorsementLevel()) < num(listing, "+0x70") {
		return false
	}
	spread := int(num(listing, "+0x74"))
	mine, ok := groupRating(account, listing)
	if spread == 0 || !ok {
		return true
	}
	leader, _ := groupRating(party.Leader, listing)
	diff := mine - leader
	if diff < 0 {
		diff = -diff
	}
	return diff <= spread
}

// MembersMayInvite reports whether the members may invite too: the leader's "Members can invite to group", one
// of the Social options (05E/0268) that the group finder shows as well (05E/0359). It is +0x0 of the block
// 22202 saves (20802 +0x10D), which followed it on/off/on/off in game; on until the leader saves it. The party
// state carries it in +0x94: the client offers "Invite" to a member only when it is on.
func MembersMayInvite(party *Party) bool {
	block, ok := party.Leader.Profile.Settings[socialSettings].(content.Message)
	if !ok || block == nil {
		return true
	}
	v, present := block["+0x0"]
	if !present {
		return true
	}
	switch b := v.(type) {
	case bool:
		return b
	}
	n, _ := jamcodec.Uint(v)
	return n != 0
}

// MayInvite reports whether the account may invite players to the party.
func (s *Social) MayInvite(party *Party, account *accounts.Account) bool {
	return party.Leader == account || MembersMayInvite(party)
}

// UpdateSearch stops a full group from looking for players; the client then offers to play.
func (s *Social) UpdateSearch(party *Party) {
	if party.Listing != nil && len(s.FreeSlotTypes(party)) == 0 {
		party.Searching = false
	}
}

// TakeFreeSlot gives a member joining a listed group its first free slot.
func (s *Social) TakeFreeSlot(party *Party, account *accounts.Account) {
	if free := s.FreeSlotTypes(party); len(free) > 0 {
		party.SlotTypes[account.ID] = []int{free[0]}
	}
	s.UpdateSearch(party)
}

// BotListing is a group finder listing (52201) of the bot, shaped like the ones the client makes: +0x0 the
// leader's card, +0x68 the queue card, +0x76 the game type, +0x80 the slot types.
func (s *Social) BotListing(name string, queueCard uint64, gameType int, slotTypes []int) content.Message {
	slots := make([]any, len(slotTypes))
	for i, t := range slotTypes {
		slots[i] = t
	}
	return content.Message{
		"+0x0": s.PlayerRecord(s.registry.Bot), "+0x68": queueCard, "+0x70": 1, "+0x74": 150, "+0x76": gameType,
		"+0x77": true, "+0x78": false, "+0x79": true, "+0x80": slots, "+0x98": false, "+0xA0": name,
	}
}

// ListBotGroup makes the bot lead a listed group of its own, so the group finder has someone else's group.
func (s *Social) ListBotGroup(listing content.Message) *Party {
	bot := s.registry.Bot
	s.mu.Lock()
	defer s.unlockTelling()
	if party, ok := s.parties[bot.ID]; ok && party.Leader != bot {
		s.leaveLocked(bot)
	}
	party := s.partyOfLocked(bot)
	party.Listing = listing
	party.Searching = true
	party.SlotTypes = map[uint64][]int{}
	s.TakeFreeSlot(party, bot)
	return party
}

// MergeInto moves every member of a party into a listed group and gives each a free slot.
func (s *Social) MergeInto(party, into *Party) {
	s.mu.Lock()
	defer s.unlockTelling()
	for _, member := range append([]*accounts.Account(nil), party.Members...) {
		s.joinLocked(member, into)
		s.TakeFreeSlot(into, member)
	}
}

// RemoveBotGroup makes the bot leave whatever group it is in. It returns that group (closed when the bot was
// alone).
func (s *Social) RemoveBotGroup() *Party { return s.Leave(s.registry.Bot) }

// PartyByID finds a party by the party id of a chat channel (an id16 message).
func (s *Social) PartyByID(id content.Message) *Party {
	lo, _ := jamcodec.Uint(id["+0x0"])
	hi, _ := jamcodec.Uint(id["+0x8"])
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, party := range s.parties {
		if party.PartyID[0] == lo && party.PartyID[1] == hi {
			return party
		}
	}
	return nil
}

// CustomRooms are the parties with a custom game room, each once, oldest room first by party id.
func (s *Social) CustomRooms() []*Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Party
	for _, party := range s.parties {
		if party.Custom != nil && party.Custom.Settings != nil && !slices.Contains(out, party) {
			out = append(out, party)
		}
	}
	slices.SortFunc(out, func(a, b *Party) int { return cmp.Compare(a.PartyID[0], b.PartyID[0]) })
	return out
}

// RoomByID is the party whose custom game room has the id's low half, or nil.
func (s *Social) RoomByID(low uint64) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, party := range s.parties {
		if party.Custom != nil && party.Custom.ID[0] == low {
			return party
		}
	}
	return nil
}

// GuestRoom is the party whose custom game room has the account as a guest, or nil.
func (s *Social) GuestRoom(a *accounts.Account) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, party := range s.parties {
		if party.Custom != nil && slices.Contains(party.Custom.Guests, a) {
			return party
		}
	}
	return nil
}

// HandOverRoom moves a custom game room whose party has no member left to the party of its first guest that has no
// room of its own, which then owns it; the guest's party members get places in it. It returns the party that has the
// room now: the same party when it keeps it.
func (s *Social) HandOverRoom(from *Party) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	room := from.Custom
	if room == nil || len(from.Members) > 0 {
		return from
	}
	if to := s.passRoomLocked(from); to != nil {
		return to
	}
	return from
}

// PassRoomToGuests leaves the party together when its queue finds a game.
func (s *Social) PassRoomToGuests(from *Party) *Party {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.passRoomLocked(from)
}

func (s *Social) passRoomLocked(from *Party) *Party {
	room := from.Custom
	for _, guest := range room.Guests {
		if to := s.partyOfLocked(guest); to.Custom == nil {
			for _, member := range from.Members {
				delete(room.Slots, member.ID)
			}
			handOverLocked(from, to)
			return to
		}
	}
	return nil
}

// HandOverRoomTo moves a custom game room whose party has no member left to the given party, as HandOverRoom does, when
// that party has a guest of the room and no room of its own. It reports whether it did.
func (s *Social) HandOverRoomTo(from, to *Party) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	room := from.Custom
	if room == nil || len(from.Members) > 0 || to.Custom != nil || !slices.ContainsFunc(room.Guests, to.HasMember) {
		return false
	}
	handOverLocked(from, to)
	return true
}

func handOverLocked(from, to *Party) {
	room := from.Custom
	// The party's members are the room's members now: none of them stays a guest.
	room.Guests = slices.DeleteFunc(slices.Clone(room.Guests), to.HasMember)
	room.Owner = nil
	to.Custom, from.Custom = room, nil
	for _, member := range to.Members {
		if !member.Virtual {
			room.Seat(member.ID)
		}
	}
}
