// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"errors"

	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/services"
)

const (
	waitingSkirmish   = uint64(0x0630000000000108)
	waitingDeathmatch = uint64(0x0630000000000105)
)

type waitingRoom struct {
	match gamehost.MatchID
	game  catalog.GameMap
}

// WaitingRoomCards lists the queue GUIDs that the client resolves to While You Wait cards.
func (m *Matchmaker) WaitingRoomCards() []any {
	var cards []any
	if m.env.Game() != nil {
		for _, card := range []uint64{waitingSkirmish, waitingDeathmatch} {
			if m.CanHost(card) {
				cards = append(cards, card)
			}
		}
	}
	return cards
}

// PartyQueueKey is the queue entry of the party's search; nil when it has none. It finds the ticket by its party, so it
// works for a leader who is not among the ticket's members (one who joined after the search, a bot group's).
func (m *Matchmaker) PartyQueueKey(party *services.Party) content.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ticket := m.ticketOf(party); ticket != nil {
		return ticket.Key
	}
	return nil
}

// ActiveQueue reports the queue key and elapsed search seconds for an account still searching.
func (m *Matchmaker) ActiveQueue(account uint64) (key content.Message, elapsed float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for ticket := range m.searching {
		for _, member := range ticket.Members {
			if member.Account.ID == account {
				return ticket.Key, max(0, float64(m.Now().UnixNano())/1e9-ticket.Since)
			}
		}
	}
	return nil, 0
}

// InWaitingRoom reports whether the account was handed off to this side match.
func (m *Matchmaker) InWaitingRoom(account uint64, match gamehost.MatchID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return match != (gamehost.MatchID{}) && m.waitingSeats[account] == match
}

// LeftWaitingRoom removes a side seat after the game host reports its departure.
func (m *Matchmaker) LeftWaitingRoom(account uint64, match gamehost.MatchID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if match == (gamehost.MatchID{}) || m.waitingSeats[account] != match {
		return false
	}
	delete(m.waitingSeats, account)
	return true
}

func (m *Matchmaker) rememberWaitingPlayers(players []Member, match gamehost.MatchID) {
	if m.waitingSeats == nil {
		m.waitingSeats = make(map[uint64]gamehost.MatchID)
	}
	for _, member := range players {
		m.waitingSeats[member.Account.ID] = match
	}
}

// JoinWaitingRoom sends a searching party to a side match and keeps its queue ticket.
func (m *Matchmaker) JoinWaitingRoom(p Player, card uint64) error {
	if card != waitingSkirmish && card != waitingDeathmatch {
		return errors.New("this card is unavailable while you wait")
	}
	host := m.env.Game()
	if host == nil {
		return gamehost.ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	party := m.env.Social().PartyOf(p.Account())
	if party.Leader != p.Account() || m.cardOf(party) == 0 {
		return errors.New("the party leader must be searching for a match")
	}

	var players []Member
	ctx := m.callContext()
	for _, member := range m.players(party) {
		a := member.Account()
		if m.found[a.ID] != nil {
			return errors.New("the queue found a match")
		}
		in, err := host.PlayerOf(ctx, a.ID)
		if err != nil {
			return err
		}
		if in == nil {
			players = append(players, Member{Account: a})
		} else if a == p.Account() {
			if m.waitingRooms[card].match == in.Match {
				return nil
			}
			return errors.New("leave your current match first")
		}
	}

	ticket := &Ticket{Party: party, Members: players}
	if room, ok := m.waitingRooms[card]; ok {
		lineup, err := host.Lineup(ctx, room.match)
		if err != nil && !errors.Is(err, gamehost.ErrMatchEnded) {
			return err
		}
		if team := waitingRoomTeam(room.game, lineup, len(players)); err == nil && team >= 0 {
			entries, specs, _, err := m.prepare(room.game, waitingRoomRoster(ticket, team), 0)
			if err != nil {
				return err
			}
			handoffs, err := host.JoinMatch(ctx, room.match, specs)
			switch {
			case err == nil:
				m.rememberWaitingPlayers(players, room.match)
				m.sendToGame(entries, handoffs, room.game.Name, room.game.MapGUID)
				return nil
			case !errors.Is(err, gamehost.ErrMatchEnded) && !errors.Is(err, gamehost.ErrMatchFull):
				return err
			}
		}
	}

	game, _, ok := m.PickMap(m.RulesOf(card))
	if !ok {
		return errors.New("no map is available for this card")
	}
	team := waitingRoomTeam(game, nil, len(players))
	if team < 0 {
		return errors.New("the party is too large for this card")
	}
	// Card zero keeps the side match out of queue progression and leave penalties.
	game.RulesCard = card
	match, err := m.start(game, waitingRoomRoster(ticket, team), 0)
	if err == nil {
		if match == (gamehost.MatchID{}) {
			return errors.New("the game server did not give the party seats")
		}
		if m.waitingRooms == nil {
			m.waitingRooms = make(map[uint64]waitingRoom, 2)
		}
		m.waitingRooms[card] = waitingRoom{match, game}
		m.rememberWaitingPlayers(players, match)
	}
	return err
}

func waitingRoomTeam(game catalog.GameMap, lineup []gamehost.LineupEntry, size int) int {
	used := [2]int{}
	for _, p := range lineup {
		if p.Team >= 0 {
			if game.FreeForAll {
				used[0]++
			} else if p.Team < len(used) {
				used[p.Team]++
			}
		}
	}
	team := -1
	for n, capacity := range game.TeamSizes {
		if used[n]+size <= capacity && (team < 0 || used[n] < used[team]) {
			team = n
		}
	}
	return team
}

func waitingRoomRoster(ticket *Ticket, team int) *Roster {
	seats := make([]Seat, len(ticket.Members))
	for i, member := range ticket.Members {
		seats[i] = Seat{Ticket: ticket, Account: member.Account}
	}
	teams := make([][]Seat, team+1)
	teams[team] = seats
	return &Roster{Teams: teams}
}
