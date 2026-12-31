// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"io"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/stats"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

// cardPlayer is a player with a client, a body and the numbers given.
func cardPlayer(body uint32, hero uint64, numbers map[uint64]float64) (*Player, *testBox) {
	box := &testBox{}
	p := &Player{stats: stats.NewRecord(), body: body, out: box}
	p.name, p.entity, p.hero.GUID, p.team = fmt.Sprintf("player %d", body), body+0x100, hero, int(body%2)
	for stat, value := range numbers {
		p.stats.Set(stat, value)
	}
	return p, box
}

func cardMatch(players ...*Player) *Match {
	return &Match{deps: &Deps{Log: logx.New(io.Discard)}, players: players}
}

// Catches: a player with two cards, a card for a number nobody has, or cards that change with the order the players joined in.
// Oracle: the rule of the C++ server, whose cards two clients showed (pickCards), inferred.
func TestACardGoesToTheBestPlayerOfEachStatWhoHasNone(t *testing.T) {
	const elims, objective, damage, healing, kills = guidname.StatEliminations, guidname.StatObjectiveTime, guidname.StatHeroDamage,
		guidname.StatHealing, guidname.StatObjectiveKills
	const hero = guidname.HeroSoldier76
	type player struct {
		body    uint32
		hero    uint64
		numbers map[uint64]float64
	}
	type card struct {
		stat uint64
		body uint32
	}
	for _, c := range []struct {
		name    string
		players []player
		want    []card
	}{
		{"nobody", nil, nil},
		{"one leads twice, the second stat goes to the next", []player{{1, hero, map[uint64]float64{elims: 9, damage: 900}},
			{2, hero, map[uint64]float64{elims: 5, damage: 500}}}, []card{{elims, 1}, {damage, 2}}},
		{"a tie goes to the lower entity", []player{{7, hero, map[uint64]float64{elims: 3}}, {4, hero, map[uint64]float64{elims: 3}}},
			[]card{{elims, 4}}},
		{"no hero, and a number of 0", []player{{1, 0, map[uint64]float64{elims: 9}}, {2, hero, map[uint64]float64{elims: 0}}}, nil},
		{"four at most", []player{{1, hero, map[uint64]float64{elims: 1}}, {2, hero, map[uint64]float64{objective: 1}},
			{3, hero, map[uint64]float64{damage: 1}}, {4, hero, map[uint64]float64{healing: 1}}, {5, hero, map[uint64]float64{kills: 1}}},
			[]card{{elims, 1}, {objective, 2}, {damage, 3}, {healing, 4}}},
	} {
		players := []*Player{{}} // one without numbers is left out
		for _, p := range c.players {
			made, _ := cardPlayer(p.body, p.hero, p.numbers)
			players = append(players, made)
		}
		var got []card
		for _, picked := range pickCards(players) {
			got = append(got, card{picked.stat, picked.entity})
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: the cards (stat, body) are %v, want %v", c.name, got, c.want)
		}
	}
}

// Catches: a client that gets no cards or gets them twice, and cards or votes whose fields its message tables refuse.
// Oracle: the client's 25800 and 25803 (handlers 0xAEB560 and 0xAEB480), found.
func TestTheCardsGoOnceToEveryClient(t *testing.T) {
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	best, first := cardPlayer(1, guidname.HeroSoldier76, map[uint64]float64{guidname.StatEliminations: 12.5})
	other, second := cardPlayer(2, guidname.HeroMercy, nil)
	gone, _ := cardPlayer(3, guidname.HeroMercy, nil)
	gone.out = nil
	m := cardMatch(best, other, gone)
	m.dealCards()
	m.dealCards()
	m.CardVote(other, jamcodec.Message{"+0x78": entityField(1), "+0x80": uint64(guidname.StatEliminations)})
	for _, box := range []*testBox{first, second} {
		dealt := sentMessagesOf(box, messages.PostGameCardsID)
		if len(dealt) != 1 {
			t.Fatalf("a client got the cards %d times, want once", len(dealt))
		}
		if counted := sentMessagesOf(box, messages.CardVoteCountedID); len(counted) != 1 {
			t.Fatalf("a client got %d counted votes, want 1", len(counted))
		}
		for _, sent := range box.sent {
			wire, err := codec.Encode(sent.id, sent.value)
			if err != nil {
				t.Fatalf("message %d does not encode: %v", sent.id, err)
			}
			_, back, err := codec.ReadMessage(wire)
			if err != nil {
				t.Fatalf("message %d does not read back: %v", sent.id, err)
			}
			card := back
			if sent.id == messages.PostGameCardsID {
				list, _ := back["+0x78"].([]any)
				if len(list) != 1 {
					t.Fatalf("25800 holds %d cards, want 1", len(list))
				}
				card, _ = list[0].(jamcodec.Message)
				if hero, value, team := jamcodec.UintAt(card, "+0x0"), card["+0x3C"], jamcodec.UintAt(card, "+0x44"); hero != guidname.HeroSoldier76 ||
					value != 12.5 || team != 1 || card["+0x58"] != "player 1" {
					t.Errorf("the card reads back as %v", card)
				}
				if entity := jamcodec.UintAt(jamcodec.MessageAt(card, "+0x38"), "+0x0"); entity != 1 || jamcodec.UintAt(card, "+0x8") != guidname.StatEliminations {
					t.Errorf("the card is for entity %d, stat %v", entity, card["+0x8"])
				}
			} else if entity := jamcodec.UintAt(jamcodec.MessageAt(card, "+0x78"), "+0x0"); entity != 1 ||
				jamcodec.UintAt(card, "+0x80") != guidname.StatEliminations || jamcodec.UintAt(card, "+0x88") != 0 {
				t.Errorf("the vote reads back as %v", card)
			}
		}
	}

	quiet, box := cardPlayer(1, guidname.HeroMercy, nil)
	cardMatch(quiet).dealCards()
	dealt := sentMessagesOf(box, messages.PostGameCardsID)
	if len(dealt) != 1 {
		t.Fatalf("with no numbers the cards went %d times, want an empty list once", len(dealt))
	}
	if list, ok := dealt[0]["+0x78"].([]any); !ok || len(list) != 0 {
		t.Errorf("with no numbers the list is %v, want an empty one", dealt[0]["+0x78"])
	}
}

// Catches: a player who counts twice, or whose vote for nothing uses his vote up.
// Oracle: the client sends one vote at most and shows it when the server counted it (0x9E9BC0), found.
func TestAPlayersVoteForACardCountsOnce(t *testing.T) {
	const stat = uint64(guidname.StatEliminations)
	best, box := cardPlayer(1, guidname.HeroSoldier76, map[uint64]float64{stat: 12})
	voter, voterBox := cardPlayer(2, guidname.HeroMercy, nil)
	m := cardMatch(best, voter)
	good := jamcodec.Message{"+0x78": entityField(1), "+0x80": stat}
	counted := func(step string, want int) {
		t.Helper()
		for _, b := range []*testBox{box, voterBox} {
			if got := len(sentMessagesOf(b, messages.CardVoteCountedID)); got != want {
				t.Fatalf("%s: a client was told of %d votes, want %d", step, got, want)
			}
		}
	}
	m.CardVote(voter, good)
	counted("before the cards", 0)
	m.dealCards()
	m.CardVote(voter, jamcodec.Message{})
	m.CardVote(voter, jamcodec.Message{"+0x78": entityField(2), "+0x80": stat})
	m.CardVote(voter, jamcodec.Message{"+0x78": entityField(1), "+0x80": uint64(guidname.StatHealing)})
	counted("votes for no card", 0)
	m.CardVote(voter, good)
	counted("the first vote for a card", 1)
	m.CardVote(voter, good)
	counted("the same player again", 1)
	m.CardVote(best, good)
	counted("another player", 2)
}
