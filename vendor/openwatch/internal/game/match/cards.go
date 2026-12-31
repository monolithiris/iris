// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

// The cards of the end of a match: about 26 s after the game over the client shows up to four, each a player with its best number, and
// the players vote on them (graph 0x283, presenter STUStatescriptStateUXMatchRecap).
//   - 25800 (handler 0xAEB560 -> 0x5FF6C0) replaces the client's list of cards. It shows them in the order sent (0x9EA130).
//   - 25700 (0x9E9BC0) is a click on a card. A client sends one at most, and shows a vote only when the server has counted it.
//   - 25803 (handler 0xAEB480 -> 0x5FE380) adds a vote to the card of that entity and stat.

// maxCards is how many card entities the step's graph makes.
const maxCards = 4

// cardStats are the stats a card can be for, in the order the cards are dealt and shown.
var cardStats = [...]uint64{guidname.StatEliminations, guidname.StatObjectiveTime, guidname.StatHeroDamage, guidname.StatHealing,
	guidname.StatObjectiveKills, guidname.StatFinalBlows, guidname.StatKillstreakBest}

// postGame is the cards of a match, once dealt, and who has voted.
type postGame struct {
	dealt bool
	cards []postGameCard
	voted map[uint32]bool // by the player's entity
}

// postGameCard is a player's card. entity is its body. HYPOTHESIS: the client takes the name from this entity and asks it for the AI
// component (0x9E8B80), which fits a body; a card without a name, though one was sent, refutes it.
type postGameCard struct {
	hero, stat uint64
	entity     uint32
	value      float64
	team       int
	name       string
}

// pickCards are the cards of a match: for each stat in turn, until there are maxCards, the player with the highest value above 0 who
// has no card yet, of equal ones the lower entity. HYPOTHESIS: retail's rule is in no client data. This is the C++ server's, which two
// clients showed with their votes; a retail recording with other cards refutes it.
func pickCards(players []*Player) []postGameCard {
	var cards []postGameCard
	carded := map[*Player]bool{}
	for _, stat := range cardStats {
		if len(cards) == maxCards {
			break
		}
		var best *Player
		var most float64
		for _, p := range players {
			if p.stats == nil || p.hero.GUID == 0 || carded[p] {
				continue
			}
			if value := p.stats.Value(stat); value > most || best != nil && value == most && p.body < best.body {
				best, most = p, value
			}
		}
		if best != nil {
			carded[best] = true
			cards = append(cards, postGameCard{hero: best.hero.GUID, stat: stat, entity: best.body, value: most, team: best.team, name: best.name})
		}
	}
	return cards
}

// record is the card in 25800. The hero must resolve on the client: one that does not holds the whole screen back (0x9E7360). The team
// gives the colour, and the name is used when the client finds none by the entity.
func (c postGameCard) record() jamcodec.Message {
	return jamcodec.Message{"+0x0": c.hero, "+0x8": c.stat, "+0x38": entityField(c.entity), "+0x3C": c.value, "+0x44": int32(c.team),
		"+0x58": c.name}
}

// entityField is an entity as the messages hold one: a struct of its four bytes.
func entityField(entity uint32) jamcodec.Message { return jamcodec.Message{"+0x0": entity} }

// dealCards picks the cards at the game over and sends every player the same list, once a match. It comes before the summary, which
// counts them (careerEnd).
func (m *Match) dealCards() {
	if m.postGame.dealt {
		return
	}
	m.postGame = postGame{dealt: true, cards: pickCards(m.players), voted: map[uint32]bool{}}
	records := []any{}
	var said strings.Builder
	for _, c := range m.postGame.cards {
		records = append(records, c.record())
		fmt.Fprintf(&said, "; stat %s = %g of %08X", hex(c.stat), c.value, c.entity)
	}
	m.logf("%d post-game cards%s", len(records), said.String())
	m.queueToAll(messages.PostGameCardsID, jamcodec.Message{"+0x78": records})
}

// CardVote implements server.CardVoter: it takes one vote (25700) from each player and sends the new count to everyone.
// HYPOTHESIS: the first of the client's two counters (25803 +0x88: 0, else the second) is enough, since the card shows their sum; a
// card that shows fewer votes than were sent refutes it.
func (m *Match) CardVote(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil || !m.postGame.dealt {
		return
	}
	entity, stat := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"), jamcodec.UintAt(value, "+0x80")
	shown := slices.ContainsFunc(m.postGame.cards, func(c postGameCard) bool { return uint64(c.entity) == entity && c.stat == stat })
	switch {
	case !shown:
		m.logf("%s votes for stat %s of %08X, which is no card", p.name, hex(stat), entity)
		return
	case m.postGame.voted[p.entity]:
		m.logf("%s votes for a card again: not counted", p.name)
		return
	}
	m.postGame.voted[p.entity] = true
	m.queueToAll(messages.CardVoteCountedID, jamcodec.Message{"+0x78": entityField(uint32(entity)), "+0x80": stat, "+0x88": int32(0)})
}

// queueToAll sends one message reliably to every player with a client.
func (m *Match) queueToAll(id uint32, value jamcodec.Message) {
	for _, p := range m.players {
		if p.out != nil {
			p.out.QueueReliable(id, value)
		}
	}
}
