// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

const (
	cardCompetitive = guidname.CardCompetitive6v6EliminationSeason2 // 6v6 Elimination, season 2
	cardElimination = guidname.CardCompetitive6v6EliminationSeason1 // 6v6 Elimination, season 1
)

// Catches: queue card AI teams missing, applied to non-AI queues, or assigned the wrong difficulty level.
// data/game_queue_ai_174.json assigns team 1 at levels 1, 2, and 3 for the three Play vs AI cards only.
func TestTheQueueCardsGiveTheAITheirOwnTeamsAndLevels(t *testing.T) {
	t.Parallel()
	rules, err := LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	for card, level := range map[uint64]int{guidname.CardPlayVsAIAILevel1: 1, guidname.CardPlayVsAIAILevel2: 2, guidname.CardPlayVsAIAILevel3: 3} {
		r := rules[card]
		if len(r.AI) != 1 || r.AI[0] != (AITeam{Team: 1, Level: level}) || !r.IsAI(1) || r.IsAI(0) {
			t.Errorf("card %#x gives the AI %+v, want team 1 at level %d", card, r.AI, level)
		}
	}
	for card, r := range rules {
		if len(r.AI) > 0 && card != guidname.CardPlayVsAIAILevel1 && card != guidname.CardPlayVsAIAILevel2 && card != guidname.CardPlayVsAIAILevel3 {
			t.Errorf("card %#x (%s) gives the AI %+v", card, r.Name, r.AI)
		}
	}
	for _, card := range []uint64{guidname.CardQuickPlay, cardCompetitive, cardElimination} {
		if _, ok := rules[card]; !ok {
			t.Fatalf("no rules for card %#x", card)
		}
	}
}

// Catches: a roster that asks for twelve humans on a card whose red team is the AI's, and one that puts a player on that team.
// Over the three kinds of card (Play vs AI, Quick Play, a competitive card): the AI's team has no human seat, the others keep
// their sizes, and a lone party starts a Play vs AI match while the other cards still wait for their full teams.
func TestTheRosterOfAnAICardHoldsNoSeatForTheAIsTeam(t *testing.T) {
	t.Parallel()
	rules, err := LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	ticket := func(n int) *Ticket {
		tk := &Ticket{}
		for i := 0; i < n; i++ {
			tk.Members = append(tk.Members, Member{Account: &accounts.Account{ID: uint64(i + 1)}})
		}
		return tk
	}
	for _, c := range []struct {
		name    string
		card    uint64
		sizes   []int
		party   int
		minimum int
		starts  bool
		team0   int
	}{
		{"Play vs AI level 1, a lone player", guidname.CardPlayVsAIAILevel1, []int{6, 0}, 1, 1, true, 1},
		{"Play vs AI level 3, a party of three", guidname.CardPlayVsAIAILevel3, []int{6, 0}, 3, 1, true, 3},
		{"Quick Play, a lone player waits", guidname.CardQuickPlay, []int{6, 6}, 1, 0, false, 0},
		{"competitive, a lone player waits", cardCompetitive, []int{6, 6}, 1, 0, false, 0},
	} {
		r := rules[c.card]
		ruleset := r.Rulesets[0]
		human := ruleset
		human.TeamSizes = r.HumanSizes(ruleset.TeamSizes, ruleset.FreeForAll)
		if !slices.Equal(human.TeamSizes, c.sizes) {
			t.Errorf("%s: the humans' seats are %v, want %v", c.name, human.TeamSizes, c.sizes)
		}
		roster := BuildRoster([]*Ticket{ticket(c.party)}, human, nil, c.minimum, nil)
		if (roster != nil) != c.starts {
			t.Errorf("%s: started %v, want %v", c.name, roster != nil, c.starts)
			continue
		}
		if roster != nil && (len(roster.Teams[0]) != c.team0 || len(roster.Teams[1]) != 0) {
			t.Errorf("%s: the roster holds %d and %d, want %d and 0", c.name, len(roster.Teams[0]), len(roster.Teams[1]), c.team0)
		}
	}
}
