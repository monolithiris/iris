// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
)

// CustomRoom is the custom game room a party's leader set up: its settings as the client edits them, who sits where,
// and the match it plays once started. The party keeps it from Create to Leave, through any number of matches.
type CustomRoom struct {
	// ID is the room's id: the party's id when the room was made. The client keeps it as its active room (53000) and
	// the party state names it (+0x80).
	ID [2]uint64
	// Settings are the room's settings in the layout of CustomGames 23300: the map list (+0x0), the mode list
	// (+0x18), the room's name and its policies.
	Settings             content.Message
	workshop             content.Message // Workshop part (23304 +0x380) for the editor
	workshopExport       string
	workshopExportError  error
	workshopTextRules    bool
	workshopPrepared     json.RawMessage
	workshopPrepareError error
	workshopPreparedKey  [2][32]byte
	// WorkshopEditing holds Start until the last part of the editor's rule update.
	WorkshopEditing   bool
	WorkshopEditRules bool
	WorkshopEditText  bool
	// Rules are the editor's rule-tree parts (24012) of its last edit, in order, echoed as 23316 with every settings snapshot.
	Rules        []content.Message
	RulesDropped int // parts past the handler's bound, for its warning
	// RulesBudget is how many rule parts the room's settings snapshots may resend (handlers' sendSettingsSnapshot), as of
	// RulesBudgetAt; RulesWithheld counts the snapshots sent without them, and EchoesWithheld the parts not echoed to a
	// member whose connection had no room, for the handlers' warnings.
	RulesBudget    float64
	RulesBudgetAt  time.Time
	RulesWithheld  int
	EchoesWithheld int
	// Imports counts the codes imported into the room, so that a code fetched for an earlier import is not applied over a
	// later one, whoever made it. SettingsVersion increments on any room settings/Workshop edit so unlocked imports do not
	// silently overwrite concurrent room edits.
	Imports         uint64
	SettingsVersion uint64
	// Launch collects the settings the client uploads (40802 and the 40803 and 40804 continuations) until the last
	// part arrived; nil between uploads. LaunchUpload is the 40802 that began it without its settings: kind 1 is
	// Start's upload, kind 0 a preset's save.
	Launch       content.Message
	LaunchUpload content.Message
	// LaunchRules are the upload's Workshop rules (40806, one rule each, after the maps, modes and heroes).
	LaunchRules   []content.Message
	LaunchConn    int
	LaunchDropped uint64
	// Slots is where each member sits.
	Slots      map[uint64]CustomSlot
	teamLimits *[2]int
	ffaSeats   int
	// Guests are the players who joined the room from the game browser: they are in the room, not in its party, and
	// keep a party of their own.
	Guests []*accounts.Account
	// Owner is who Make Owner made the room's owner; nil while it is the party's leader.
	Owner *accounts.Account
	// Invited are the accounts a member invited (24001), whom Open Custom Game To lets join until they join or decline.
	Invited map[uint64]bool
	// AI are the room's Add AI selections, not connected accounts: Start sends those seated on a team to the match,
	// whose game server plays them.
	AI     []CustomAI
	NextAI uint64
	// Teams are Team 1's and Team 2's names and colors as the room's owner set them (24019 kinds 2 to 5); a zero team
	// shows the client's own.
	Teams [2]CustomTeam
	// Starting is set from Start until every player is back in the room: a second Start does nothing meanwhile.
	Starting bool
	// Restart starts the room again once every player in Returning is back (the client's Restart), RestartAfter later
	// (0: the handlers' restartDelay).
	Restart      bool
	RestartAfter time.Duration
	// Returning are the players the room took out of its match and waits for.
	Returning map[uint64]bool
	// Rejoining are the players the room took out of its match (by the match's id) to join it again in their seats: the
	// game server moves no one between a team and the spectators while a match runs (handlers' rejoinRoomMatch).
	Rejoining map[uint64][2]int64
	// Match is the match the room plays, zero before its first player joined it.
	Match [2]int64
	// FriendAvailability is the room state last used to refresh friends' match actions.
	FriendAvailability FriendGameAvailability
	// MapGUID is the map the room plays next: one of its map list, the first when it is 0 or not in it. The lobby's map
	// rules move it on after a match (handlers' nextMap).
	MapGUID uint64
	// MapMode is the mode of MapGUID's entry: one map has an entry per mode it is played in. 0, or a mode the map has no
	// entry of, is the map's first entry.
	MapMode uint64
	// MapMatches is how many matches of a mirror the room played on its map (handlers' matchesPerMap).
	MapMatches int
	// PlayingMap is the map of the room's match (Start's, or a restart's).
	PlayingMap uint64
	// PlayingSetup is the setup the room's match was started with (handlers' setupKey): its games hold it from the match's
	// 20300, which a restart in place does not send again.
	PlayingSetup string
	// NoticedAt is when the room last told its members that its settings changed while its match was on, in Unix
	// seconds (handlers' settingsChanged): one edit sends several messages, and the notice goes once.
	NoticedAt float64
	// MapsPlayed counts the matches the room played on each map, by map GUID (the next map rule Calculated).
	MapsPlayed map[uint64]int
}

type FriendGameAvailability struct {
	Match                     [2]int64
	FriendsOnlyOwner          *accounts.Account
	Public, BlockQueued       bool
	TeamsFull, SpectatorsFull bool
}

// CustomAI is an Add AI selection; its position is kept in Slots, including after a swap.
type CustomAI struct {
	ID, Hero   uint64
	Difficulty uint8
}

// CustomTeam is a team's name and color: Color is an STUTeamColor GUID (asset type 0CE), 0 for the client's own.
type CustomTeam struct {
	Name  string
	Color uint64
}

// Section is a part of the room's roster. The values are the client's: the roster record's +0xAC.
type Section int

// The roster's sections.
const (
	SectionTeams      Section = 0 // the two teams of six that play
	SectionUnassigned Section = 1
	SectionSpectators Section = 2
)

// CustomSlot is a place in the room's roster: a team (0 or 1) and a slot (0 to 5) in the teams' section, or a slot of
// the spectators.
type CustomSlot struct {
	Section    Section
	Team, Slot int
}

// roomTeamSize is how many players a team of the room seats.
const roomTeamSize = 6

// CustomFreeForAllTeam is the wire team of a playable free-for-all seat.
const CustomFreeForAllTeam = 2

// FFASeats is the number of playable rows in the free-for-all layout.
func (r *CustomRoom) FFASeats() int { return r.ffaSeats }

// TeamLimits gives the room's two team sizes.
func (r *CustomRoom) TeamLimits() [2]int {
	if r.teamLimits == nil {
		return [2]int{roomTeamSize, roomTeamSize}
	}
	return *r.teamLimits
}

func (r *CustomRoom) teamLimit(team int) int {
	if team < 0 || team > 1 {
		return 0
	}
	if r.ffaSeats > 0 {
		return (r.ffaSeats + 1 - team) / 2
	}
	return r.TeamLimits()[team]
}

// WireSlot maps the two internal seat lanes to one free-for-all list.
func (r *CustomRoom) WireSlot(place CustomSlot) CustomSlot {
	if r.ffaSeats > 0 && place.Section == SectionTeams {
		place.Slot, place.Team = 2*place.Slot+place.Team, CustomFreeForAllTeam
	}
	return place
}

// SlotFromWire maps a playable free-for-all row to its seat.
func (r *CustomRoom) SlotFromWire(place CustomSlot) CustomSlot {
	if r.ffaSeats > 0 && place.Section == SectionTeams && place.Team == CustomFreeForAllTeam {
		place.Team, place.Slot = place.Slot%2, place.Slot/2
	}
	return place
}

// SetLayout applies the active mode and moves only seats the new layout lacks.
func (r *CustomRoom) SetLayout(teams [2]int, ffaSeats int) {
	if r.TeamLimits() != teams {
		r.teamLimits = &teams
	}
	r.ffaSeats = min(max(ffaSeats, 0), 2*roomTeamSize)
	var outside []uint64
	for id, place := range r.Slots {
		if place.Section == SectionTeams && !r.HasSlot(place) {
			outside = append(outside, id)
		}
	}
	if len(outside) == 0 {
		return
	}
	taken := make(map[CustomSlot]bool, len(r.Slots))
	for _, place := range r.Slots {
		taken[place] = true
	}
	slices.SortFunc(outside, func(a, b uint64) int {
		left, right := r.WireSlot(r.Slots[a]), r.WireSlot(r.Slots[b])
		if left.Team != right.Team {
			return left.Team - right.Team
		}
		return left.Slot - right.Slot
	})
	for _, id := range outside {
		place, ok := r.freeTeamSeat(taken, r.Slots[id].Team)
		if !ok {
			place, _ = freeSlot(taken, SectionUnassigned, 0, len(r.Slots)+1)
		}
		r.Slots[id], taken[place] = place, true
	}
}

func (r *CustomRoom) freeTeamSeat(taken map[CustomSlot]bool, preferred int) (CustomSlot, bool) {
	if r.ffaSeats > 0 {
		return r.freeFFASeat(taken)
	}
	for _, team := range [2]int{preferred, 1 - preferred} {
		if slot, ok := freeSlot(taken, SectionTeams, team, r.teamLimit(team)); ok {
			return slot, true
		}
	}
	return CustomSlot{}, false
}

func (r *CustomRoom) freeFFASeat(taken map[CustomSlot]bool) (CustomSlot, bool) {
	for slot := range r.ffaSeats {
		place := r.SlotFromWire(CustomSlot{Section: SectionTeams, Team: CustomFreeForAllTeam, Slot: slot})
		if !taken[place] {
			return place, true
		}
	}
	return CustomSlot{}, false
}

// The room's spectators: its lobby setting Max Spectators (CGTeamRules.maxObservers, settings +0x1D0 +0x8), at most 12
// (the client refuses more, 0x4381D0 error 40), 6 for a room whose settings have none.
const (
	maxObservers     = 12
	defaultObservers = 6
)

// Observers is how many spectators the room seats.
func (r *CustomRoom) Observers() int {
	n, ok := jamcodec.Uint(jamcodec.MessageAt(r.Settings, "+0x1D0")["+0x8"])
	if !ok {
		return defaultObservers
	}
	return int(min(n, maxObservers))
}

func (r *CustomRoom) sectionSize(section Section, team int) int {
	switch section {
	case SectionTeams:
		return r.teamLimit(team)
	case SectionSpectators:
		return r.Observers()
	default:
		return roomTeamSize
	}
}

// HasSlot reports whether the place is one the room has: team 0 or 1 of the teams' section, the unassigned or the
// spectators, with a slot its section holds.
func (r *CustomRoom) HasSlot(p CustomSlot) bool {
	if p.Slot < 0 || p.Slot >= r.sectionSize(p.Section, p.Team) {
		return false
	}
	switch p.Section {
	case SectionTeams, SectionUnassigned, SectionSpectators:
		return true
	}
	return false
}

// Workshop is the editor's Workshop part. The caller treats it as read-only.
func (r *CustomRoom) Workshop() content.Message { return r.workshop }

// WorkshopScript is the editor's original export when it declares rules.
func (r *CustomRoom) WorkshopScript() string {
	if r.workshopTextRules {
		return r.workshopExport
	}
	return ""
}

func (r *CustomRoom) WorkshopExport() (string, error) {
	return r.workshopExport, r.workshopExportError
}

func (r *CustomRoom) PreparedWorkshop() (json.RawMessage, error) {
	if r.WorkshopEditing {
		return nil, errors.New("the Workshop editor upload has not finished")
	}
	return r.workshopPrepared, r.workshopPrepareError
}

func (r *CustomRoom) PreparedWorkshopFor(key [2][32]byte) bool {
	return key != [2][32]byte{} && r.workshopPreparedKey == key
}

func (r *CustomRoom) PreparedWorkshopForExport(key [32]byte) bool {
	return key != [32]byte{} && r.workshopPreparedKey[1] == key
}

func (r *CustomRoom) WorkshopSourceMatchesExport(key [32]byte) bool {
	return !r.WorkshopEditing && r.workshopPreparedKey[1] == key
}

func (r *CustomRoom) SetPreparedWorkshop(key [2][32]byte, script json.RawMessage, err error) {
	r.workshopPreparedKey, r.workshopPrepared, r.workshopPrepareError = key, slices.Clone(script), err
}

// HasWorkshopRules reports whether the room holds text or native editor rules.
func (r *CustomRoom) HasWorkshopRules() bool {
	return r.workshopTextRules || len(r.Rules) != 0 || len(r.workshopPrepared) != 0
}

func (r *CustomRoom) SetWorkshopPart(part content.Message) {
	r.workshop = part
	r.SettingsVersion++
}

func (r *CustomRoom) SetWorkshopExport(text string, hasRules bool, err error) {
	r.workshopExport, r.workshopTextRules, r.workshopExportError = text, hasRules, err
}

// NewCustomRoom is a room for the party, its members seated in the teams' section in order: six to a team.
func NewCustomRoom(p *Party) *CustomRoom {
	room := &CustomRoom{ID: p.PartyID, Slots: map[uint64]CustomSlot{}}
	for i, member := range p.Members {
		room.Slots[member.ID] = CustomSlot{Section: SectionTeams, Team: i / roomTeamSize, Slot: i % roomTeamSize}
	}
	return room
}

// Seat gives an account that joins the room a place: the first free slot of the team with fewer players, or of the
// spectators when both teams are full. It reports false when the room has no free place; an account already seated
// keeps its place.
func (r *CustomRoom) Seat(account uint64) bool {
	return r.seat(account, true, true)
}

func (r *CustomRoom) seat(account uint64, teams, spectators bool) bool {
	if place, ok := r.Slots[account]; ok {
		return teams && spectators || teams && place.Section == SectionTeams || spectators && place.Section == SectionSpectators
	}
	taken := map[CustomSlot]bool{}
	sizes := [2]int{}
	for _, place := range r.Slots {
		taken[place] = true
		if place.Section == SectionTeams && (place.Team == 0 || place.Team == 1) {
			sizes[place.Team]++
		}
	}
	preferred := 0
	if sizes[1] < sizes[0] {
		preferred = 1
	}
	if teams {
		if place, ok := r.freeTeamSeat(taken, preferred); ok {
			r.Slots[account] = place
			return true
		}
	}
	// The spectators' section is the client's team 2.
	if spectators {
		if place, ok := freeSlot(taken, SectionSpectators, int(SectionSpectators), r.Observers()); ok {
			r.Slots[account] = place
			return true
		}
	}
	return false
}

// FreeSlot is the first free place of a team (or of the spectators) in the room.
func (r *CustomRoom) FreeSlot(section Section, team int) (CustomSlot, bool) {
	taken := map[CustomSlot]bool{}
	for _, place := range r.Slots {
		taken[place] = true
	}
	if section == SectionTeams && r.ffaSeats > 0 && team == CustomFreeForAllTeam {
		return r.freeFFASeat(taken)
	}
	return freeSlot(taken, section, team, r.sectionSize(section, team))
}

func freeSlot(taken map[CustomSlot]bool, section Section, team, size int) (CustomSlot, bool) {
	for slot := range size {
		place := CustomSlot{Section: section, Team: team, Slot: slot}
		if !taken[place] {
			return place, true
		}
	}
	return CustomSlot{}, false
}

// AddGuest takes a player from the game browser into the room and seats them; it reports false when the player is
// in the room already or the room has no free place.
func (r *CustomRoom) AddGuest(a *accounts.Account) bool {
	return r.addGuest(a, true, true)
}

func (r *CustomRoom) AddGuestAs(a *accounts.Account, section Section) bool {
	return r.addGuest(a, section == SectionTeams, section == SectionSpectators)
}

func (r *CustomRoom) addGuest(a *accounts.Account, teams, spectators bool) bool {
	if slices.Contains(r.Guests, a) || !r.seat(a.ID, teams, spectators) {
		return false
	}
	r.Guests = append(r.Guests, a)
	return true
}

// RemoveGuest takes a guest out of the room and its place; it reports whether the player was one.
func (r *CustomRoom) RemoveGuest(a *accounts.Account) bool {
	i := slices.Index(r.Guests, a)
	if i < 0 {
		return false
	}
	r.Guests = slices.Delete(r.Guests, i, i+1)
	delete(r.Slots, a.ID)
	if r.Owner == a {
		r.Owner = nil
	}
	return true
}

// RoomMembers are the players in the party's custom game room: its members, then the room's guests. Outside a room
// they are the party's members.
func (p *Party) RoomMembers() []*accounts.Account {
	if p.Custom == nil {
		return p.Members
	}
	return append(slices.Clone(p.Members), p.Custom.Guests...)
}

// RoomOwner is who owns the party's room and may change it: Make Owner's choice, else the party's leader.
func (p *Party) RoomOwner() *accounts.Account {
	if p.Custom != nil && p.Custom.Owner != nil && slices.Contains(p.RoomMembers(), p.Custom.Owner) {
		return p.Custom.Owner
	}
	return p.Leader
}
