// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/services"
)

// CustomDefault is a map of the Quick Play card with a ruleset it is played in there: what a new custom game room
// offers.
type CustomDefault struct {
	Map   uint64
	Rules Ruleset
}

// CustomDefaults are the Quick Play card's maps the server can host, each with every ruleset of the card it is played
// in, in the card's order.
func (m *Matchmaker) CustomDefaults() []CustomDefault {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.customDefaults()
}

func (m *Matchmaker) customDefaults() []CustomDefault {
	card := m.rules[guidname.CardQuickPlay]
	var out []CustomDefault
	for _, item := range card.Maps {
		for _, rules := range card.Rulesets {
			if rules.GUID == 0 || !slices.Contains(item.Modes, rules.Mode) {
				continue
			}
			if _, ok := m.maps.Find(item.Map, rules.Mode, rules.ModeName, rules.FreeForAll, rules.TeamSizes); ok {
				out = append(out, CustomDefault{Map: item.Map, Rules: rules})
			}
		}
	}
	return out
}

// Names are a map's and a game mode's names as the client's map list gives them, "" for one it does not name. The
// catalog does not change once loaded, so no lock is taken.
func (m *Matchmaker) Names(mapGUID, modeGUID uint64) (mapName, modeName string) {
	mapName, _ = m.maps.Name(mapGUID)
	return mapName, m.maps.ModeName(modeGUID)
}

// ModeNameGUID is the client string GUID for a custom room's game mode.
func (m *Matchmaker) ModeNameGUID(modeGUID uint64) uint64 { return m.maps.ModeNameGUID(modeGUID) }

// CustomHostable are the maps the server can host a custom game on: every map of the data that Find takes in one of its
// modes, as StartCustom would (six against six, or free for all as a queue card plays the mode), in the data's order, but
// the menu scenes and nameless event variants the editor would show twice (catalog.GameMaps.CustomGameMap).
func (m *Matchmaker) CustomHostable() []uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	cards := m.cardsInOrder()
	var maps []uint64
	for _, choice := range m.maps.Catalog() {
		mapGUID, err := guid.Parse(choice.GUID)
		if err != nil || mapGUID == catalog.PracticeRange.MapGUID || !m.maps.CustomGameMap(mapGUID) {
			continue
		}
		for _, mode := range m.maps.Modes(mapGUID) {
			ruleset, _ := m.rulesetOf(mode, cards)
			sizes := []int{customTeamSize, customTeamSize}
			if ruleset.FreeForAll {
				sizes = []int{2 * customTeamSize}
			}
			if _, ok := m.maps.Find(mapGUID, mode, "Custom Game", ruleset.FreeForAll, sizes); ok {
				maps = append(maps, mapGUID)
				break
			}
		}
	}
	// The Practice Range map has a separate custom mode (05A.0C5). The stock mode stays hidden in the editor.
	return append(maps, guidname.MapPracticeRange)
}

// CustomChoice is a map the server can host a custom game on in one of its modes (as StartCustom would), with the mode's
// ruleset from the first queue card that plays it (GUID 0 when none does) and the names the client's map list gives.
type CustomChoice struct {
	Map               uint64
	MapName, ModeName string
	Rules             Ruleset
}

// CustomChoices matches the custom modes and maps a Workshop export can name.
func (m *Matchmaker) CustomChoices() []CustomChoice {
	m.mu.Lock()
	defer m.mu.Unlock()
	cards := m.cardsInOrder()
	var out []CustomChoice
	for _, choice := range m.maps.Catalog() {
		mapGUID, err := guid.Parse(choice.GUID)
		if err != nil || mapGUID == catalog.PracticeRange.MapGUID || !m.maps.CustomGameMap(mapGUID) {
			continue
		}
		name, _ := m.maps.Name(mapGUID)
		for _, mode := range m.maps.Modes(mapGUID) {
			ruleset, _ := m.rulesetOf(mode, cards)
			ruleset.Mode = mode
			sizes := []int{customTeamSize, customTeamSize}
			if ruleset.FreeForAll {
				sizes = []int{2 * customTeamSize}
			}
			if _, ok := m.maps.Find(mapGUID, mode, "Custom Game", ruleset.FreeForAll, sizes); ok {
				out = append(out, CustomChoice{Map: mapGUID, MapName: name, ModeName: m.maps.ModeName(mode), Rules: ruleset})
			}
		}
	}
	practice := catalog.PracticeRange
	return append(out, CustomChoice{
		Map: practice.MapGUID, MapName: practice.Name, ModeName: practice.ModeName,
		Rules: Ruleset{Mode: guidname.ModeRecorded, ModeName: practice.ModeName},
	})
}

// ChooseCustomDefault picks the map a new room shows, at random among CustomDefaults.
func (m *Matchmaker) ChooseCustomDefault() (CustomDefault, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	choices := m.customDefaults()
	if len(choices) == 0 {
		return CustomDefault{}, errors.New("the Quick Play card has no map the server can host")
	}
	return choices[m.Pick(len(choices))], nil
}

// customTeamSize is how many players a team of a custom game room holds.
const customTeamSize = 6

// CustomSetup is what a custom game room's mode entry gives its match.
type CustomSetup struct {
	// TeamSizes are the most players each team takes, in team order; a size missing or past customTeamSize is
	// customTeamSize. A free-for-all mode takes them all together.
	TeamSizes []int
	// FreeForAllSeats is the limit from the native FFA team entry.
	FreeForAllSeats int
	// HeroSettings are the hero settings, per team.
	HeroSettings [2]gamehost.TeamSettings
	// ModeRules are the mode settings.
	ModeRules []gamehost.HeroSetting
	// PremadeRuleset is the mode entry's selected ruleset.
	PremadeRuleset uint64
	// PauseOnDisconnect is the room's lobby setting Pause Game on Player Disconnect.
	PauseOnDisconnect bool
	// MinimumLatencyNS is the room's lobby setting Minimum Latency, in nanoseconds.
	MinimumLatencyNS int64
	WorkshopNative   json.RawMessage
}

// TeamLimits gives the mode's team sizes or the defaults.
func (s CustomSetup) TeamLimits() [2]int {
	out := [2]int{customTeamSize, customTeamSize}
	for i := range out {
		if i < len(s.TeamSizes) && s.TeamSizes[i] >= 0 && s.TeamSizes[i] <= customTeamSize {
			out[i] = s.TeamSizes[i]
		}
	}
	return out
}

// StartCustom starts the match of a custom game room on its map and mode (customMatch). The room plays the match it made
// (room.Match) from then on.
func (m *Matchmaker) StartCustom(party *services.Party, mapGUID, modeGUID uint64, setup CustomSetup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	game, roster, err := m.customMatch(party, mapGUID, modeGUID, setup)
	if err != nil {
		return err
	}
	match, err := m.start(game, roster, 0)
	if err != nil {
		return err
	}
	party.Custom.Match = [2]int64(match)
	return nil
}

// RestartCustom makes the room's match again in place from the room's settings as they are now (customMatch), its players
// staying in it (gamehost.GameHost.RestartMatch). A map or a mode other than the match's own cannot be had in place: the
// game server refuses it (gamehost.ErrRestartElsewhere), and so does it a match it does not know.
func (m *Matchmaker) RestartCustom(party *services.Party, mapGUID, modeGUID uint64, setup CustomSetup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	host := m.env.Game()
	if host == nil {
		return errors.New("the game server is off (--game-port 0)")
	}
	game, roster, err := m.customMatch(party, mapGUID, modeGUID, setup)
	if err != nil {
		return err
	}
	_, specs, spec, err := m.prepare(game, roster, 0)
	if err != nil {
		return err
	}
	custom, err := gamehost.Custom(host)
	if err != nil {
		return err
	}
	return custom.RestartMatch(m.callContext(), gamehost.MatchID(party.Custom.Match), spec, specs)
}

// customMatch is the match of a custom game room on its map and mode: the members in the teams' section play on their team,
// and so do the AI the room seats there, which the game server plays; the spectators watch it, and the unassigned do not
// go. In a
// free-for-all mode (a queue card's ruleset of the mode says so) every one of them plays on a team of their own, as a
// queue's free-for-all match does. A team with more players than its size refuses it. The caller holds m.mu.
func (m *Matchmaker) customMatch(party *services.Party, mapGUID, modeGUID uint64, setup CustomSetup) (catalog.GameMap, *Roster, error) {
	room := party.Custom
	if room == nil {
		return catalog.GameMap{}, nil, errors.New("the party has no custom game room")
	}
	sizes := setup.TeamLimits()
	ruleset, _ := m.rulesetOf(modeGUID, m.cardsInOrder())
	teamSizes := sizes[:]
	if ruleset.FreeForAll {
		seats := sizes[0] + sizes[1]
		if setup.FreeForAllSeats > 0 {
			seats = min(setup.FreeForAllSeats, 2*customTeamSize)
		}
		teamSizes = []int{seats}
	}
	game, ok := m.maps.Find(mapGUID, modeGUID, "Custom Game", ruleset.FreeForAll, teamSizes)
	if !ok {
		return catalog.GameMap{}, nil, fmt.Errorf("map 0x%X cannot be hosted in mode 0x%X yet", mapGUID, modeGUID)
	}
	game.PremadeRuleset = setup.PremadeRuleset
	roster := &Roster{
		Teams: make([][]Seat, 2), Custom: true, Owner: party.RoomOwner().ID, PauseOnDisconnect: setup.PauseOnDisconnect,
		MinimumLatencyNS: setup.MinimumLatencyNS, HeroSettings: setup.HeroSettings, ModeRules: setup.ModeRules,
		WorkshopNative: setup.WorkshopNative,
	}
	var counts [2]int
	roster.AI = RoomAI(room)
	for _, ai := range roster.AI {
		counts[ai.Team]++
	}
	var seated []Seat
	for _, member := range party.RoomMembers() {
		p := m.env.Player(member.ID)
		if member.Virtual || p == nil {
			continue
		}
		place, ok := room.Slots[p.Account().ID]
		if ok && place.Section == services.SectionSpectators {
			a := p.Account()
			roster.Spectators = append(roster.Spectators, Seat{Ticket: &Ticket{Party: party, Members: []Member{{Account: a}}}, Account: a})
			continue
		}
		if !ok || place.Section != services.SectionTeams {
			continue
		}
		if place.Team < 0 || place.Team >= len(roster.Teams) {
			return catalog.GameMap{}, nil, fmt.Errorf("%s sits on team %d, which the room does not have", p.Account().Name, place.Team)
		}
		a := p.Account()
		ticket := &Ticket{Party: party, Members: []Member{{Account: a}}}
		seat := Seat{Ticket: ticket, Account: a}
		roster.Teams[place.Team] = append(roster.Teams[place.Team], seat)
		seated = append(seated, seat)
		counts[place.Team]++
	}
	switch {
	case ruleset.FreeForAll && counts[0]+counts[1] > teamSizes[0]:
		return catalog.GameMap{}, nil, fmt.Errorf("%d players sit on the teams, and the mode takes %d", counts[0]+counts[1], teamSizes[0])
	case ruleset.FreeForAll:
		roster.Teams = make([][]Seat, len(seated))
		for i, seat := range seated {
			roster.Teams[i] = []Seat{seat}
		}
	case counts[0] > game.TeamSizes[0] || counts[1] > game.TeamSizes[1]:
		return catalog.GameMap{}, nil, fmt.Errorf("the teams have %d and %d players, and the mode takes %d and %d", counts[0], counts[1], game.TeamSizes[0], game.TeamSizes[1])
	}
	return game, roster, nil
}

// RoomAI are the room's AI players that sit on a team, which its match plays (Start's roster, SetAI while it plays).
func RoomAI(room *services.CustomRoom) []gamehost.AISpec {
	var out []gamehost.AISpec
	for _, ai := range room.AI {
		if place := room.Slots[ai.ID]; place.Section == services.SectionTeams && (place.Team == 0 || place.Team == 1) {
			out = append(out, gamehost.AISpec{ID: ai.ID, Hero: ai.Hero, Team: place.Team, Difficulty: int(ai.Difficulty)})
		}
	}
	return out
}

// JoinCustom puts a player who joined a custom game room while its match is on in that match, on the team the room
// seats them on, or as a spectator. A player the room seats nowhere stays in the room.
func (m *Matchmaker) JoinCustom(party *services.Party, account uint64, match gamehost.MatchID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	room := party.Custom
	if room == nil {
		return errors.New("the party has no custom game room")
	}
	place, seated := room.Slots[account]
	if !seated || (place.Section != services.SectionTeams && place.Section != services.SectionSpectators) {
		return nil
	}
	team := place.Team
	if place.Section == services.SectionSpectators {
		team = gamehost.SpectatorTeam
	}
	return m.joinLocked(party, account, match, team)
}

// JoinPlayer puts a connected player in a running match on a team, as JoinCustom does but with no room: the test act
// match.join, which seats a second game of this PC in another account's match.
func (m *Matchmaker) JoinPlayer(account uint64, match gamehost.MatchID, team int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.env.Player(account)
	if p == nil {
		return fmt.Errorf("player %X is not connected", account)
	}
	return m.joinLocked(m.env.Social().PartyOf(p.Account()), account, match, team)
}

func (m *Matchmaker) joinLocked(party *services.Party, account uint64, match gamehost.MatchID, team int) error {
	host := m.env.Game()
	if host == nil {
		return errors.New("the game server is off (--game-port 0)")
	}
	p := m.env.Player(account)
	if p == nil {
		return fmt.Errorf("player %X is not connected", account)
	}
	entries := []entry{{p, &Ticket{Party: party, Members: []Member{{Account: p.Account()}}}, team, 0}}
	specs, err := m.gamePlayers(entries, 0)
	if err != nil {
		return err
	}
	handoffs, err := host.JoinMatch(m.callContext(), match, specs)
	if err != nil {
		return fmt.Errorf("joining match %s: %w", match.Label(), err)
	}
	m.sendToGame(entries, handoffs, "Custom Game", 0)
	return nil
}
