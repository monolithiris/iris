// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
)

// ErrNoMap is PlayMap's answer when the text names no map; ErrManyMaps when it names several (the error lists them).
var (
	ErrNoMap    = errors.New("no such map")
	ErrManyMaps = errors.New("more than one map")
	ErrNoMode   = errors.New("no mode the server can host on that map")
	// ErrGroupTooBig is a group with more players than the match has places; the error says how many of each.
	ErrGroupTooBig = errors.New("the group does not fit the match")
	// ErrInRoom is a player in a custom game room: its group's clients would lose the room, and the room would keep them out of every queue.
	ErrInRoom = errors.New("the player is in a custom game")
	// ErrNotStarted is a match the game server did not make.
	ErrNotStarted = errors.New("the match did not start")
)

// MapRequest is what the .map command asks for: the map (a name, a part of one, initials, its short hex id or full
// GUID), the mode (0: the map's own choice) and the players of a team (0: as many as the mode has). Of maps that share a
// name, those the game plays matches on are tried first.
type MapRequest struct {
	Map     string
	Mode    uint64
	Players int
	// Card is the queue card the match is made for (0: none, an operator's test): its premade ruleset for the mode plays, as
	// a queued match of the card would (match.playedRules: a competitive card's Competitive Rules, two rounds of an escort).
	Card uint64
}

// MaxMapPlayers is the most players per team a request may give.
const MaxMapPlayers = 12

// PlayMap starts a match of the map the request names for the player and its group (every connected member), as the
// operator's test of a map: the player and as many members as fit on the blue team, the others on the red one. A match
// with too few places for them is refused. Each game in another match goes to the menu first, and a group's search ends;
// a player alone goes on searching, as in the Practice Range. A match that does not start changes none of it. A text that names no map of the data
// or the client's list but is a map GUID (0x0800... or its short hex id) is loaded anyway, loose. Without a mode the
// map plays its main mode the server can host, with the team sizes of a queue card that plays that mode; with one,
// that mode, properly when the data has the map in it and loose otherwise. Players sets every team to that many
// places (free for all: the player count), so the match does not wait on a full team. It returns the map and mode
// it started; when the match does not start, the map's name and ErrNotStarted.
func (m *Matchmaker) PlayMap(p Player, req MapRequest) (string, error) {
	game, err := m.requestedGame(req)
	if err != nil {
		return game.Name, err
	}
	social := m.env.Social()
	ticket := &Ticket{Party: social.PartyOf(p.Account()), Since: float64(m.Now().UnixNano()) / 1e9}
	if ticket.Party.Custom != nil || social.GuestRoom(p.Account()) != nil {
		return game.Name, ErrInRoom
	}
	ticket.Members = []Member{{Account: p.Account()}}
	for _, other := range m.players(ticket.Party) {
		if other.Account().ID != p.Account().ID {
			ticket.Members = append(ticket.Members, Member{Account: other.Account()})
		}
	}
	if game.MapGUID == catalog.PracticeRange.MapGUID {
		game.TeamSizes[0] = max(game.TeamSizes[0], len(ticket.Members)) // it has a place for the whole group, as in Practice
	}
	roster := &Roster{Teams: make([][]Seat, len(game.TeamSizes)), Priority: m.isAdmin(p.Account()) && game.MapGUID != catalog.PracticeRange.MapGUID}
	left := ticket.Members
	for team, places := range m.RulesOf(req.Card).HumanSizes(game.TeamSizes[:], game.FreeForAll) {
		for range min(places, len(left)) {
			roster.Teams[team] = append(roster.Teams[team], Seat{ticket, left[0].Account, 0})
			left = left[1:]
		}
	}
	if len(left) > 0 {
		return "", fmt.Errorf("%w: %d players, %d places", ErrGroupTooBig, len(ticket.Members), len(ticket.Members)-len(left))
	}
	m.mu.Lock()
	entries, handoffs, err := m.create(game, roster, req.Card)
	m.mu.Unlock()
	if err != nil {
		return game.Name, fmt.Errorf("%w: %w", ErrNotStarted, err)
	}
	if len(ticket.Members) > 1 {
		m.env.EndSearch(p.Account().ID) // it takes m.mu, and its 44202 goes before the 20600
	}
	for _, member := range ticket.Members {
		m.env.QueueFound(member.Account.ID) // a guest in another group's custom game leaves it
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, member := range ticket.Members {
		delete(m.found, member.Account.ID) // no 20600 follows its "Game Found!": sendToGame frees that seat
	}
	m.sendToGame(entries, handoffs, game.Name, game.MapGUID)
	note := ""
	if game.Loose {
		note = " (loose: no proper match data for it, scripts, spawns and collision may be missing)"
	}
	sizes := fmt.Sprintf("%dv%d", game.TeamSizes[0], game.TeamSizes[1])
	if game.FreeForAll {
		sizes = fmt.Sprintf("%d players", game.TeamSizes[0])
	}
	return fmt.Sprintf("%s (0x%016X), %s (0x%016X), %s%s", game.Name, game.MapGUID, game.ModeName, game.ModeGUID, sizes, note), nil
}

// requestedGame is the map of a request as the server hosts it. With ErrNoMode it has the map's name alone.
func (m *Matchmaker) requestedGame(req MapRequest) (catalog.GameMap, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.maps == nil {
		return catalog.GameMap{}, ErrNoMap
	}
	if req.Players < 0 || req.Players > MaxMapPlayers {
		return catalog.GameMap{}, fmt.Errorf("%w: players per team is 1 to %d", ErrBadRequest, MaxMapPlayers)
	}
	found, ok := m.maps.Lookup(req.Map)
	if !ok && len(found) > 1 {
		names := make([]string, 0, len(found))
		for _, x := range found {
			if !slices.Contains(names, x.Name) {
				names = append(names, x.Name)
			}
		}
		if len(names) > 8 {
			names = append(names[:8], "...")
		}
		return catalog.GameMap{}, fmt.Errorf("%w: %s", ErrManyMaps, strings.Join(names, ", "))
	}
	if len(found) == 0 {
		g, isMap := mapGUID(req.Map)
		if !isMap {
			return catalog.GameMap{}, ErrNoMap
		}
		found = []catalog.MapMatch{{GUID: g, Name: fmt.Sprintf("0x%016X", g)}}
	}
	unplayed := func(x catalog.MapMatch) int {
		if m.isPlayed(x.GUID) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(found, func(a, b catalog.MapMatch) int { return unplayed(a) - unplayed(b) })
	for _, x := range found {
		game, ok := m.mapGame(x.GUID, req.Mode)
		if !ok {
			continue
		}
		if game.Name == "" {
			game.Name = x.Name
		}
		if req.Players > 0 && game.MapGUID != catalog.PracticeRange.MapGUID {
			if game.FreeForAll {
				game.TeamSizes[0] = req.Players
			} else {
				for team, places := range game.TeamSizes {
					if places > 0 { // the monsters' team of a mission has none
						game.TeamSizes[team] = req.Players
					}
				}
			}
		}
		return game, nil
	}
	return catalog.GameMap{Name: found[0].Name}, ErrNoMode
}

// ErrBadRequest is a request PlayMap cannot take as it is.
var ErrBadRequest = errors.New("bad map request")

// mapGUID reads a text as a 002 map GUID: the full one (0x0800...) or its short hex id.
func mapGUID(text string) (uint64, bool) {
	g, err := guid.Parse(strings.TrimSpace(text))
	if err != nil || g == 0 {
		return 0, false
	}
	if g < 1<<48 {
		g |= guidname.TypeMap
	}
	return g, g&typeMask == guidname.TypeMap
}

// The type bits of the GUIDs .map takes: 002 maps (as the server keeps them, the type bits reversed) and 0C5 modes.
const (
	typeMask uint64 = 0xFFFF000000000000
)

// ModeGUID reads a text as a 0C5 game mode GUID: the full one (0x0230...), its short hex id with 0x ("0x14") or with
// the type ("14.0C5").
func ModeGUID(text string) (uint64, bool) {
	text = strings.TrimSpace(text)
	lower := strings.ToLower(text)
	short := strings.HasSuffix(lower, ".0c5")
	if short {
		text = text[:len(text)-4]
	} else if !strings.HasPrefix(lower, "0x") {
		return 0, false
	}
	g, err := guid.Parse(text)
	if err != nil || g == 0 {
		return 0, false
	}
	if g < 1<<48 {
		g |= guidname.TypeMode
	}
	return g, g&typeMask == guidname.TypeMode
}

// cardsInOrder are the queue cards, Quick Play first, then by GUID.
func (m *Matchmaker) cardsInOrder() []uint64 {
	cards := make([]uint64, 0, len(m.rules))
	for card := range m.rules {
		cards = append(cards, card)
	}
	slices.Sort(cards)
	if _, ok := m.rules[guidname.CardQuickPlay]; ok {
		cards = slices.Insert(slices.DeleteFunc(cards, func(c uint64) bool { return c == guidname.CardQuickPlay }), 0, guidname.CardQuickPlay)
	}
	return cards
}

// rulesetOf is the first ruleset of the cards that plays the mode.
func (m *Matchmaker) rulesetOf(mode uint64, cards []uint64) (Ruleset, bool) {
	for _, card := range cards {
		for _, r := range m.rules[card].Rulesets {
			if r.Mode == mode {
				return r, true
			}
		}
	}
	return Ruleset{}, false
}

// mapGame is the map as the server can host it. Without a mode: in its first mode a queue card plays and the server
// can load, else loose in its first mode (Skirmish when it has none). With a mode: in
// that mode, properly when the data has the map in it, else loose; the team sizes and free for all of a card that
// plays the mode (6v6 when none does).
func (m *Matchmaker) mapGame(mapGUID, mode uint64) (catalog.GameMap, bool) {
	if mapGUID == catalog.PracticeRange.MapGUID && (mode == 0 || mode == guidname.ModePracticeRange) {
		return catalog.PracticeRange, true
	}
	cards := m.cardsInOrder()
	if mode != 0 {
		r, ok := m.rulesetOf(mode, cards)
		if !ok {
			r = Ruleset{Mode: mode, TeamSizes: []int{6, 6}}
		}
		if r.ModeName == "" {
			r.ModeName = m.maps.ModeName(mode)
		}
		if r.ModeName == "" {
			r.ModeName = fmt.Sprintf("mode 0x%016X", mode)
		}
		if game, ok := m.maps.Find(mapGUID, mode, r.ModeName, r.FreeForAll, r.TeamSizes); ok {
			return game, true
		}
		return m.maps.Loose(mapGUID, mode, r.ModeName, r.FreeForAll, r.TeamSizes), true
	}
	for _, mode := range m.maps.Modes(mapGUID) {
		for _, card := range cards {
			for _, r := range m.rules[card].Rulesets {
				if r.Mode != mode {
					continue
				}
				if game, ok := m.maps.Find(mapGUID, r.Mode, r.ModeName, r.FreeForAll, r.TeamSizes); ok {
					return game, true
				}
			}
		}
	}
	// No proper way: the map loose, in its first mode (Skirmish when it has none). A map
	// in neither the data nor the client's list (a GUID typed in) loads in Skirmish.
	modes := m.maps.Modes(mapGUID)
	if !slices.Contains(modes, guidname.ModeSkirmish) {
		modes = append(modes, guidname.ModeSkirmish)
	}
	mode = modes[0]
	if r, ok := m.rulesetOf(mode, cards); ok {
		return m.maps.Loose(mapGUID, r.Mode, r.ModeName, r.FreeForAll, r.TeamSizes), true
	}
	name := m.maps.ModeName(mode)
	if name == "" {
		name = "Skirmish"
	}
	return m.maps.Loose(mapGUID, mode, name, false, []int{6, 6}), true
}
