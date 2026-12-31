// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
	"openwatch/internal/services"
)

// PartyQueued reports whether the party searches a queue.
func (m *Matchmaker) PartyQueued(party *services.Party) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ticketOf(party) != nil
}

// searching is every party that searches: those in the queue and those whose ticket a pop's call is about. The caller holds m.mu.
func (m *Matchmaker) searching(yield func(*Ticket) bool) {
	for _, tickets := range [2][]*Ticket{m.tickets, m.flying} {
		for _, t := range tickets {
			if !yield(t) {
				return
			}
		}
	}
}

// Search puts the party in this queue (every member ready).
func (m *Matchmaker) Search(party *services.Party, key content.Message, card uint64) {
	var members []Member
	for _, p := range m.players(party) {
		var roles []int
		for _, r := range party.Roles[p.Account().ID] {
			roles = append(roles, int(r))
		}
		members = append(members, Member{p.Account(), roles})
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for t := range m.searching {
		if t.Party == party && t.Card != card {
			m.noteSearch(t) // its search of another card ends
		}
	}
	m.cancel(party)
	shown := m.shownWaits(card) // before the ticket counts: what the party saw when it searched
	m.tickets = append(m.tickets, &Ticket{Party: party, Key: key, Card: card, Since: float64(m.Now().UnixNano()) / 1e9, Members: members, shown: shown})
	m.env.Infof("[MM] %s's party (%d) searches card 0x%X", party.Leader.Name, len(members), card)
	m.reportWaits(card)
	m.tryMatch(card)
}

// Cancel takes the party out of the queue. Members in "Game Found!" whose lobby connection closed give their
// seat in the match back at once; the others still go (the client itself cannot cancel then).
func (m *Matchmaker) Cancel(party *services.Party) {
	m.mu.Lock()
	defer m.mu.Unlock()
	card := m.cardOf(party)
	for t := range m.searching {
		if t.Party == party {
			m.noteSearch(t) // a search that ends still tells of the card's demand
		}
	}
	m.cancel(party)
	for _, member := range party.Members {
		found, ok := m.found[member.ID]
		if ok && !m.online(found) {
			delete(m.found, member.ID)
			m.freeSeat(found.Handoff)
			found.Player.Logf(`[MM] Left during "Game Found!": the seat in the match is free`)
		}
	}
	if card != 0 {
		m.reportWaits(card)
	}
}

// cardOf is the queue card a party searches, or 0. The caller holds m.mu.
func (m *Matchmaker) cardOf(party *services.Party) uint64 {
	if t := m.ticketOf(party); t != nil {
		return t.Card
	}
	return 0
}

func (m *Matchmaker) ticketOf(party *services.Party) *Ticket {
	for t := range m.searching {
		if t.Party == party {
			return t
		}
	}
	return nil
}

// cancel drops the party's ticket. One that is flying stays out of the queue, and the pop that holds it gives its seats back. The caller
// holds m.mu.
func (m *Matchmaker) cancel(party *services.Party) {
	m.tickets = slices.DeleteFunc(m.tickets, func(t *Ticket) bool { return t.Party == party })
	m.flying = slices.DeleteFunc(m.flying, func(t *Ticket) bool { return t.Party == party })
}

// Waiting is the number of players searching.
func (m *Matchmaker) Waiting() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for t := range m.searching {
		n += len(t.Members)
	}
	return n
}

// Queued is the card each searching player's party chose, by account.
func (m *Matchmaker) Queued() map[uint64]uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uint64]uint64{}
	for t := range m.searching {
		for _, member := range t.Members {
			out[member.Account.ID] = t.Card
		}
	}
	return out
}

// CanHost says whether the server can host a map of the card in one of its modes.
func (m *Matchmaker) CanHost(card uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	card = queuePool(card)
	if hostable, ok := m.hostable[card]; ok {
		return hostable
	}
	rules, known := m.rules[card]
	m.hostable[card] = known && len(m.mapChoices(m.chosenRules(card, rules).Maps, rules.Rulesets)) > 0
	return m.hostable[card]
}

// FitsATeam reports whether a party with these role picks fits one team of the card. A role queue team holds at most
// its slots of each role (2 tanks, 2 damage, 2 support), so three tank-only players never fit and would wait forever.
func (m *Matchmaker) FitsATeam(card uint64, picks [][]int) bool {
	slots := m.RulesOf(card).Roles
	if len(slots) == 0 {
		return true
	}
	_, ok := matchRoles(picks, slots)
	return ok
}

// RulesOf are the card's rules; a card the data does not know plays like Quick Play.
func (m *Matchmaker) RulesOf(card uint64) QueueRules {
	if r, ok := m.rules[card]; ok {
		return m.chosenRules(card, r)
	}
	if r, ok := m.rules[guidname.CardQuickPlay]; ok {
		return r
	}
	return QueueRules{Rulesets: []Ruleset{DefaultRuleset()}}
}

// tryMatch has a pop place the card's waiting parties: at once, or, when one runs already, when that one has done. The caller holds
// m.mu.
func (m *Matchmaker) tryMatch(card uint64) {
	card = queuePool(card)
	if _, on := m.popping[card]; on {
		m.popping[card] = true
		return
	}
	if !slices.ContainsFunc(m.tickets, func(t *Ticket) bool { return queuePool(t.Card) == card }) {
		return
	}
	m.popping[card] = false
	m.Schedule(0, func() { m.pop(card) })
}

// pop lets the card's waiting parties join its matches that have room, and the rest start a new one once enough of them wait. A card
// has one pop at a time, on a goroutine of its own, which holds no lock of the lobby during a call to the game server: a match that is
// behind makes that call wait up to its timeout (and a match is being made), and every player's chat, party and login wait for the
// state lock. A ticket a call is about is in m.flying for that time. A panic gives the card's flying tickets back and ends only the pop.
// It goes on while it makes matches: the searches that came during a call are one mark in m.popping, and may be many matches' players.
func (m *Matchmaker) pop(card uint64) {
	over := false
	defer func() {
		if !over {
			m.locked(func() {
				delete(m.popping, card)
				m.putBack(slices.DeleteFunc(slices.Clone(m.flying), func(t *Ticket) bool { return queuePool(t.Card) != card }))
				m.tryAgainLater(card, failedRetry)
			})
		}
	}()
	for !over {
		m.joinOpenMatches(card)
		started := m.startMatch(card)
		m.locked(func() {
			if started || m.popping[card] {
				m.popping[card] = false
				return
			}
			delete(m.popping, card)
			over = true
		})
	}
}

// locked runs f with the lobby's state lock and m.mu held, in that order, as every step that runs on a timer takes them.
func (m *Matchmaker) locked(f func()) {
	lock := m.env.StateLock()
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
}

// take moves tickets out of the queue for a call to the game server. The caller holds m.mu.
func (m *Matchmaker) take(taken []*Ticket) {
	m.tickets = slices.DeleteFunc(m.tickets, func(t *Ticket) bool { return slices.Contains(taken, t) })
	m.flying = append(m.flying, taken...)
	m.reportWaitsOf(taken)
}

// putBack returns to the queue, by their age, those of the tickets that are still flying; the ones that are not were cancelled while
// the call was out. The caller holds m.mu.
func (m *Matchmaker) putBack(taken []*Ticket) {
	var back []*Ticket
	for _, t := range taken {
		if i := slices.Index(m.flying, t); i >= 0 {
			m.flying = slices.Delete(m.flying, i, i+1)
			m.tickets = append(m.tickets, t)
			back = append(back, t)
		}
	}
	slices.SortStableFunc(m.tickets, func(a, b *Ticket) int { return cmp.Compare(a.Since, b.Since) })
	m.reportWaitsOf(back)
}

// matchPlan is a match a pop asks the game server for, and whose tickets wait for the answer in m.flying.
type matchPlan struct {
	host    gamehost.GameHost
	game    catalog.GameMap
	spec    gamehost.MapSpec
	specs   []gamehost.PlayerSpec
	entries []entry
	taken   []*Ticket
	rated   map[uint64]seatRating
}

// createWait bounds a call that makes a queue's match. It holds only the pop, so it can be long, and a longer one leaves fewer calls
// given up on: such a call still makes its match, whose seats wait for a game until the server's handoff wait is over.
const createWait = 30 * time.Second

// startMatch starts a match of the card's waiting parties, once enough of them wait, and says whether it did. Any failure leaves them
// searching, as their clients show, and asks again later.
func (m *Matchmaker) startMatch(card uint64) bool {
	var plan *matchPlan
	m.locked(func() { plan = m.planMatch(card) })
	if plan == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(m.callContext(), createWait)
	defer cancel()
	handoffs, err := plan.host.CreateMatch(ctx, plan.spec, plan.specs, card)
	if err != nil {
		err = m.warnErr(fmt.Errorf("the match could not be created: %w", err))
		m.locked(func() {
			flying := slices.DeleteFunc(slices.Clone(plan.entries), func(e entry) bool { return !slices.Contains(m.flying, e.ticket) })
			m.putBack(plan.taken)
			m.tellRefused(flying, err, true, false)
			if m.callContext().Err() == nil { // no retries once the server shuts down
				m.tryAgainLater(card, retryAfter(err))
			}
		})
		return false
	}
	m.land(plan.entries, plan.taken, handoffs, plan.game.Name, plan.game.MapGUID, plan.rated)
	return true
}

// planMatch is the match of the card's waiting parties that can start now, whose tickets it takes; nil when there is none. The caller
// holds both locks.
func (m *Matchmaker) planMatch(card uint64) *matchPlan {
	rules := m.RulesOf(card)
	var waiting []*Ticket
	for _, t := range m.tickets {
		if queuePool(t.Card) == card {
			waiting = append(waiting, t)
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	byPriority(waiting)
	chosen, ruleset, ok := m.PickMap(rules)
	if !ok {
		m.env.Infof("[MM] Card 0x%X (%s): no map the server can host yet", card, rules.Name)
		return nil
	}
	minimum := m.PlayersToStart(card)
	if minimum == 0 && len(rules.AI) > 0 {
		minimum = 1 // a card that gives a team to the AI starts with whoever waits: it needs no other players to fill its teams
	}
	// the AI's teams take no player: the roster is built for the seats left (a Play vs AI card starts with one party)
	human := ruleset
	human.TeamSizes = rules.HumanSizes(ruleset.TeamSizes, ruleset.FreeForAll)
	avoid := apartOf(waiting, m.now())
	sk := m.skillsOf(card, waiting)
	pick := pickBySkill(waiting, sk, float64(m.now().UnixNano())/1e9, human, rules.Roles, minimum, avoid)
	roster := pick.roster
	if roster == nil && pick.inRange < pick.waiting && BuildRoster(waiting, human, rules.Roles, minimum, avoid) != nil {
		m.skillHeld(card, rules.Name, pick)
		return nil
	}
	if roster != nil && !pick.fair {
		m.skillHeld(card, rules.Name, pick)
		return nil
	}
	if roster == nil {
		count, full := 0, 0
		for _, t := range waiting {
			count += len(t.Members)
		}
		for _, n := range human.TeamSizes {
			full += n
		}
		needed := full
		if minimum != 0 {
			needed = min(minimum, full)
		}
		if pairs := avoid.among(waiting); count >= needed && pairs > 0 && BuildRoster(waiting, human, rules.Roles, minimum, nil) != nil {
			m.env.Infof("[MM] Card 0x%X (%s): %d players waiting, but no teams keep the %d avoided pairs among them apart", card, rules.Name, count, pairs)
			return nil
		}
		m.env.Infof("[MM] Card 0x%X (%s): %d of %d players waiting", card, rules.Name, count, needed)
		return nil
	}
	var taken []*Ticket
	for _, team := range roster.Teams {
		for _, s := range team {
			if !slices.Contains(taken, s.Ticket) {
				taken = append(taken, s.Ticket)
			}
		}
	}
	host := m.env.Game()
	entries, specs, spec, err := m.prepare(chosen, roster, card)
	if err == nil && host == nil {
		err = errors.New("the game server is off (--game-port 0)")
	}
	if err != nil {
		m.tellRefused(entries, m.warnErr(err), true, false)
		m.tryAgainLater(card, failedRetry)
		return nil
	}
	if pick.anchor != nil {
		m.skillStarted(card, rules.Name, pick)
	}
	m.take(taken)
	return &matchPlan{host, chosen, spec, specs, entries, taken, ratedSeats(roster, sk)}
}

const (
	// fullRetry is how often a queue the machine has no room for asks again. A refusal costs the game server next to nothing.
	fullRetry = 2 * time.Second
	// failedRetry is how often a queue whose match failed for another reason asks again: making a match costs the machine what a
	// refusal does not, and a failure that lasts writes a warning each time.
	failedRetry = 15 * time.Second
)

func retryAfter(err error) time.Duration {
	if errors.Is(err, gamehost.ErrAtCapacity) {
		return fullRetry
	}
	return failedRetry
}

// tryAgainLater places the card's waiting parties again after wait: room comes when a match of any card ends, and no event says so
// of another card's queue. The caller holds m.mu.
func (m *Matchmaker) tryAgainLater(card uint64, wait time.Duration) {
	if m.retrying[card] {
		return
	}
	if m.retrying == nil {
		m.retrying = map[uint64]bool{}
	}
	m.retrying[card] = true
	time.AfterFunc(wait, func() {
		m.locked(func() {
			delete(m.retrying, card)
			m.tryMatch(card)
		})
	})
}

// joinOpenMatches lets waiting parties, oldest first and those with a priority pass before the others, join the card's matches that have room: a match that still
// waits for its players on any card, one that is on only where FillsRunning says so. A party goes whole into one
// team. With full teams a role queue keeps its role slots. The rooms are as the game server listed them, less the pop's own joins: only
// this pop joins parties to the card's matches, and a room that filled otherwise refuses the join, which leaves that party searching.
func (m *Matchmaker) joinOpenMatches(card uint64) {
	var game gamehost.GameHost
	m.locked(func() {
		if slices.ContainsFunc(m.tickets, func(t *Ticket) bool { return queuePool(t.Card) == card }) {
			game = m.env.Game()
		}
	})
	if game == nil {
		return
	}
	rooms, err := game.OpenMatches(m.callContext(), card)
	if err != nil {
		m.env.Warnf("[MM] No open matches: %v", err)
		return
	}
	for _, info := range rooms {
		room := Room{Free: slices.Clone(info.Free), Roles: make([]map[int]int, len(info.Roles)), Accounts: make([][]uint64, len(info.Accounts))}
		for i, r := range info.Roles {
			room.Roles[i] = maps2clone(r)
		}
		for i, a := range info.Accounts {
			room.Accounts[i] = slices.Clone(a)
		}
		tried := map[*Ticket]bool{}
		for {
			var j *joining
			m.locked(func() { j = m.nextJoin(info, room, tried, card) })
			if j == nil {
				break
			}
			handoffs, err := game.JoinMatch(m.callContext(), info.Match, j.specs)
			if err != nil {
				m.locked(func() { m.putBack([]*Ticket{j.ticket}) })
				continue
			}
			m.land(j.entries, []*Ticket{j.ticket}, handoffs, info.MapName, info.MapGUID, j.rated)
			room.Free[j.team] -= len(j.ticket.Members)
			for _, role := range j.given {
				room.Roles[j.team][role]++
			}
			if j.team < len(room.Accounts) {
				for _, member := range j.ticket.Members {
					room.Accounts[j.team] = append(room.Accounts[j.team], member.Account.ID)
				}
			}
		}
	}
}

func maps2clone(in map[int]int) map[int]int {
	out := make(map[int]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// entry is a player of a match about to start.
type entry struct {
	player Player
	ticket *Ticket
	team   int
	role   int
}

// joining is a party a pop asks an open match to take, whose ticket waits for the answer in m.flying.
type joining struct {
	ticket  *Ticket
	team    int
	given   map[int]int
	entries []entry
	specs   []gamehost.PlayerSpec
	rated   map[uint64]seatRating
}

// seatsOf is the room with the players who may rejoin the match on their teams, and the avoids of every player of it,
// whether or not he is in the lobby: a player put next to an avoided one who is away would be on his team again at his
// Rejoin. The caller holds the lobby's state lock.
func (m *Matchmaker) seatsOf(match gamehost.MatchID, room Room, now time.Time) (Room, Apart) {
	teams := make([][]uint64, len(room.Accounts))
	for i, t := range room.Accounts {
		teams[i] = slices.Clone(t)
	}
	for account, team := range m.env.Rejoinable(match) {
		if team >= 0 && team < len(teams) && !slices.Contains(teams[team], account) {
			teams[team] = append(teams[team], account)
		}
	}
	room.Accounts = teams
	avoid := Apart{}
	for _, team := range teams {
		for _, account := range team {
			avoid.Add(m.env.Account(account), now)
		}
	}
	return room, avoid
}

// nextJoin is the oldest ticket not tried yet in this room that fits it, those with a priority pass first (byPriority), which it takes; nil when there is none. The caller holds both
// locks.
func (m *Matchmaker) nextJoin(info gamehost.RoomInfo, room Room, tried map[*Ticket]bool, card uint64) *joining {
	if !info.Waiting && !m.FillsRunning(card) {
		return nil
	}
	slots := m.RulesOf(card).Roles
	order := slices.Clone(m.tickets)
	byPriority(order)
	now := m.now()
	room, avoid := m.seatsOf(info.Match, room, now)
	for _, ticket := range order {
		if queuePool(ticket.Card) != card || tried[ticket] {
			continue
		}
		tried[ticket] = true
		ticketAvoid := maps.Clone(avoid)
		for _, member := range ticket.Members {
			ticketAvoid.Add(member.Account, now)
		}
		team, given, ok := place(ticket.Members, room, slots, ticketAvoid, yetiPreferredTeam(ticket.Card))
		if !ok {
			continue
		}
		var entries []entry
		for i, member := range ticket.Members {
			if p := m.env.Player(member.Account.ID); p != nil {
				entries = append(entries, entry{p, ticket, team, given[i]})
			}
		}
		if len(entries) == 0 {
			continue
		}
		specs, err := m.gamePlayers(entries, card)
		if err != nil {
			m.env.Warnf("[MM] %v", err)
			continue
		}
		rated := m.joinRatings(info.Match, room, ticket, team, given, m.skillsOf(card, []*Ticket{ticket}))
		m.take([]*Ticket{ticket})
		return &joining{ticket, team, given, entries, specs, rated}
	}
	return nil
}

// land gives the players of a queue's match the seats the game server made for them: they end their searches and see "Game Found!" first,
// then the 20600. Who cancelled while the call was out, or whose lobby connection closed, is not sent and gives the seat back. Two steps
// ask the game server, off the locks: taking a game out of another match (the Practice Range played while searching) and the lineup of a
// competitive card. No event of a seat can overtake its 20600 but the end of the server's handoff wait (60 s), as its game needs the
// handoff's keys to connect; one player's stuck old match can use up to 20 s of that wait. It is called with neither the
// state lock nor m.mu held: it takes both itself, and the lobby's QueueFound runs on the state lock alone.
func (m *Matchmaker) land(entries []entry, taken []*Ticket, handoffs []gamehost.Handoff, mapName string, mapGUID uint64, rated map[uint64]seatRating) {
	var found []Found
	ranked := false
	m.locked(func() {
		found = m.popped(entries, taken, handoffs, mapName, mapGUID, rated)
		ranked = len(found) > 0 && m.ranked(found[0])
	})
	if len(found) == 0 {
		return
	}
	m.queuesFound(found)
	away := m.leaveOtherGames(found)
	var roster []gamehost.LineupEntry
	if ranked {
		roster, _ = m.env.Game().Lineup(m.callContext(), found[0].Handoff.Match)
	}
	m.locked(func() {
		var going []Found
		for i := range found {
			account := found[i].Player.Account().ID
			if m.found[account] != &found[i] {
				continue // the seat is gone (SeatLeft), or .map took the player elsewhere
			}
			delete(m.found, account)
			if m.online(&found[i]) {
				going = append(going, found[i])
			} else {
				m.freeSeat(found[i].Handoff)
			}
		}
		switch {
		case len(going) == 0:
		case m.settings.FoundSeconds > 0 || away:
			wait := m.settings.FoundSeconds
			if away {
				wait = max(wait, AwaySeconds)
			}
			m.gameFound(going, mapName, wait, roster)
		default:
			m.enterGame(going, mapName)
		}
	})
}

// queuesFound tells the lobby of each player whose queue's match was found, on the state lock alone: the lobby's
// handlers ask the matchmaker (a friend's Join Game asks whether the player is queued), which would wait on m.mu.
func (m *Matchmaker) queuesFound(found []Found) {
	lock := m.env.StateLock()
	lock.Lock()
	defer lock.Unlock()
	for _, f := range found {
		m.env.QueueFound(f.Player.Account().ID)
	}
}

// popped ends the searches of the players still there and shows their clients the popped queue, and returns those it reached; the taken
// tickets leave m.flying. Each player reached keeps his seat's rating snapshot. The caller holds both locks.
func (m *Matchmaker) popped(entries []entry, taken []*Ticket, handoffs []gamehost.Handoff, mapName string, mapGUID uint64, rated map[uint64]seatRating) []Found {
	var players []Found
	for i, e := range entries {
		if i >= len(handoffs) {
			break
		}
		f := Found{e.player, e.ticket, handoffs[i], mapName, mapGUID, e.team}
		if slices.Contains(m.flying, e.ticket) && m.online(&f) {
			players = append(players, f)
			m.recordWait(e.ticket.Card, e.role, e.ticket.Since, e.ticket.Party != nil && e.ticket.Party.PassesTaken[e.player.Account().ID])
			m.noteEarning(e, f.Handoff.Match)
			m.noteRated(e.player.Account().ID, f.Handoff.Match, rated)
			m.noteAccuracyOf(e)
		} else {
			m.freeSeat(f.Handoff)
		}
	}
	for _, t := range taken {
		if slices.Contains(m.flying, t) { // a ticket cancelled during the call was noted by Cancel
			m.noteSearch(t)
		}
	}
	m.flying = slices.DeleteFunc(m.flying, func(t *Ticket) bool { return slices.Contains(taken, t) })
	m.reportWaitsOf(taken) // the card's waits now hold the real waits of the players it took
	ended := map[*Ticket]bool{}
	for _, p := range players {
		if !ended[p.Ticket] {
			ended[p.Ticket] = true
			m.endSearch(p.Ticket)
		}
	}
	var delivered []Found
	for _, p := range players {
		popMsg := content.Message{"+0x78": p.Ticket.Key, "+0xA8": QueuePopped}
		if m.deliver(p.Player, p.Handoff, msg{jamgroups.Queue, 44202, popMsg}) {
			delivered = append(delivered, p)
		}
	}
	for i := range delivered { // from now on SeatLeft finds them
		m.found[delivered[i].Player.Account().ID] = &delivered[i]
	}
	return delivered
}

// choice is a map the server can host with the ruleset it is played in.
type choice struct {
	game    catalog.GameMap
	ruleset Ruleset
}

// PickMap picks a map of the card that the server can host, with the ruleset it is played in. If the operator
// forced a map, that one is used with any of the card's rulesets it supports; when the forced map can't be
// hosted in any of them, that is logged and the card plays its own maps: those of its rules, which RulesOf gives with
// the operator's choices. Each map and ruleset that can be hosted is as likely as any other. The caller holds m.mu.
func (m *Matchmaker) PickMap(rules QueueRules) (catalog.GameMap, Ruleset, bool) {
	if m.forcedMap != 0 {
		if forced := m.mapChoices([]MapRules{{Map: m.forcedMap}}, rules.Rulesets); len(forced) > 0 {
			c := forced[m.Pick(len(forced))]
			return c.game, c.ruleset, true
		}
		m.env.Warnf("[MM] The forced map %s does not fit %s, which plays its own maps instead", m.namedMap(m.forcedMap), nameOr(rules.Name))
	}
	choices := m.mapChoices(rules.Maps, rules.Rulesets)
	if len(choices) == 0 {
		return catalog.GameMap{}, Ruleset{}, false
	}
	c := choices[m.Pick(len(choices))]
	return c.game, c.ruleset, true
}

func nameOr(name string) string {
	if name == "" {
		return "this card"
	}
	return name
}

// mapChoices are the maps the server can host from these. No modes allows any ruleset mode (so a forced map is
// tried against every mode the card plays).
func (m *Matchmaker) mapChoices(maps []MapRules, rulesets []Ruleset) []choice {
	var out []choice
	for _, item := range maps {
		for _, r := range rulesets {
			if !item.allows(r.Mode) || !slices.Contains(m.played[item.Map], r.Mode) {
				continue
			}
			if g, ok := m.maps.Find(item.Map, r.Mode, r.ModeName, r.FreeForAll, r.TeamSizes); ok {
				out = append(out, choice{g, r})
			}
		}
	}
	return out
}

// players are the members who can play: online, not the bot.
func (m *Matchmaker) players(party *services.Party) []Player {
	var out []Player
	for _, member := range party.Members {
		if member.Virtual {
			continue
		}
		if p := m.env.Player(member.ID); p != nil {
			out = append(out, p)
		}
	}
	return out
}
