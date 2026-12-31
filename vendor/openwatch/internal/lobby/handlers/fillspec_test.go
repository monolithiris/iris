// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

// specHost keeps the specs of the matches it is asked to make and refuses them (the match is the game server's).
type specHost struct {
	gamehost.GameHost
	mu    sync.Mutex
	specs []gamehost.MapSpec
}

func (h *specHost) CreateMatch(_ context.Context, spec gamehost.MapSpec, _ []gamehost.PlayerSpec, _ uint64) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.specs = append(h.specs, spec)
	return nil, errors.New("kept by the test")
}

// Catches: the lobby starting a Play vs AI match without telling the game server which team is the AI's and at what level (the
// match then has an empty opposing team), a card with no AI team getting one, and the operator's FillBots setting not reaching
// the match. Over four cards: three Play vs AI levels (which fill the players' seats whatever the setting says), Quick Play (with the setting off), and an Elimination card with it on.
func TestTheMatchSpecNamesTheAITeamsAndTheFillOfTheCard(t *testing.T) {
	t.Parallel()
	const (
		quickPlay   = guidname.CardQuickPlay
		elimination = guidname.CardCompetitive6v6EliminationSeason1
	)
	modes := filepath.Join(t.TempDir(), "matchmaking.json")
	if err := os.WriteFile(modes, []byte(`{"0x063000000000006C":{"players_to_start":0,"fill_running":false,"fill_bots":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFixtureWith(t, matchmaker.Settings{ModesPath: modes}, lobby.Settings{})
	a := f.login("Alpha")
	host := &specHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct {
		name  string
		card  uint64
		ai    []gamehost.AITeam
		fill  bool
		order int
	}{
		{"Play vs AI level 1", guidname.CardPlayVsAIAILevel1, []gamehost.AITeam{{Team: 1, Level: 1}}, true, 0},
		{"Play vs AI level 2", guidname.CardPlayVsAIAILevel2, []gamehost.AITeam{{Team: 1, Level: 2}}, true, 1},
		{"Play vs AI level 3", guidname.CardPlayVsAIAILevel3, []gamehost.AITeam{{Team: 1, Level: 3}}, true, 2},
		{"Quick Play", quickPlay, nil, false, 3},
		{"Elimination with fill", elimination, nil, true, 4},
	} {
		// a map of the card's own list and its first mode: the data names them, the game server is not asked to host them here
		rules := f.mm.RulesOf(c.card)
		item := rules.Maps[0]
		choice := catalog.GameMap{Name: c.name, MapGUID: item.Map, ModeGUID: item.Modes[0], ModeName: "Test", TeamSizes: [2]int{6, 6}}
		ticket := &matchmaker.Ticket{Party: f.h.Server.Social.PartyOf(a.account), Members: []matchmaker.Member{{Account: a.account}}}
		f.mm.Start(choice, &matchmaker.Roster{Teams: [][]matchmaker.Seat{{{Ticket: ticket, Account: a.account}}, nil}}, c.card)
		host.mu.Lock()
		if len(host.specs) != c.order+1 {
			host.mu.Unlock()
			t.Fatalf("%s: %d matches asked for, want %d", c.name, len(host.specs), c.order+1)
		}
		spec := host.specs[c.order]
		host.mu.Unlock()
		if len(spec.AI) != len(c.ai) || (len(c.ai) > 0 && spec.AI[0] != c.ai[0]) || spec.Fill != c.fill {
			t.Errorf("%s: the spec has AI %+v and fill %v, want %+v and %v", c.name, spec.AI, spec.Fill, c.ai, c.fill)
		}
		// the bots' role slots reach the match with the fill (matchmaker.RoleMix: two of each in a team of six), and a card that fills
		// nothing carries none
		wantRoles := c.fill || len(c.ai) > 0
		if got := spec.Roles; wantRoles != (got["Tank"] == 2 && got["Damage"] == 2 && got["Support"] == 2) || (!wantRoles && len(got) > 0) {
			t.Errorf("%s: the spec's role slots are %v with fill %v and AI %+v", c.name, got, spec.Fill, spec.AI)
		}
	}
}
