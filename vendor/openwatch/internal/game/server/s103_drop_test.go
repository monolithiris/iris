// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// s103Player is a match player with an account, a team and a role.
type s103Player struct{ Player }

func (p *s103Player) Account() uint64  { return 7 }
func (p *s103Player) Name() string     { return "Alpha" }
func (p *s103Player) Team() int        { return 1 }
func (p *s103Player) Role() int        { return 2 }
func (p *s103Player) Gone() bool       { return false }
func (p *s103Player) Describe() string { return p.Name() }

// s103Match is a ranked match whose Leave tells the runner, as the match's onLeave does.
type s103Match struct {
	Match
	r        *runner
	player   Player
	over     bool
	unranked bool // Ranked false: a match outside competitive play
}

func (m *s103Match) ID() gamehost.MatchID     { return gamehost.MatchID{3} }
func (m *s103Match) Label() string            { return "competitive match" }
func (m *s103Match) Card() uint64             { return 0x121 }
func (m *s103Match) Ranked() bool             { return !m.unranked }
func (m *s103Match) Ended() bool              { return false }
func (m *s103Match) GameOver() bool           { return m.over }
func (m *s103Match) Started() float64         { return 0 } // made long ago: a leave cancels nothing
func (m *s103Match) Update(float64, int, int) {}
func (m *s103Match) Players() []Player        { return []Player{m.player} }
func (m *s103Match) Leave(p Player, _ string) { m.r.playerLeft(p) }
func (m *s103Match) AddPlayer(gamehost.PlayerSpec) (Player, error) {
	return m.player, nil
}

// A game whose link dropped while it played leaves its match Dropped, with its team and role, so the lobby offers Rejoin Match
// (handlers' keepDrop); a game sent home first (20304, the leave menu's TakeOut) leaves not Dropped. Catches: no Left of the game
// server ever Dropped, so no dropped competitive player was offered REJOIN MATCH.
func TestS103ADroppedGameLeavesDroppedWithItsTeamAndRole(t *testing.T) {
	for _, home := range []bool{false, true} {
		s := New(Config{Log: logx.New(io.Discard)})
		r := s.newRunner()
		p := &s103Player{}
		m := &s103Match{r: r, player: p}
		r.match = m
		c := &Client{runner: r, match: m, player: p, server: s, open: true}
		if home {
			now := time.Now()
			c.leavingSince = &now
		}
		r.drop(c)
		if len(r.left) != 1 {
			t.Fatalf("home %v: %d leaves", home, len(r.left))
		}
		got, _ := r.left[0].(gamehost.Left)
		if got.Dropped == home || got.Team != 1 || got.Role != 2 || !got.Ranked || got.Card != 0x121 || got.Account != 7 {
			t.Errorf("home %v: left %+v", home, got)
		}
		if r.dropping != nil {
			t.Errorf("home %v: still dropping %v", home, r.dropping)
		}
	}
}

func TestACompetitiveGameOverClosesRejoinAfterQueuedDrops(t *testing.T) {
	s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1}, discardConn{})
	r := s.newRunner()
	p := &s103Player{}
	m := &s103Match{r: r, player: p}
	r.id, r.match = m.ID(), m
	r.start()
	r.drop(&Client{runner: r, match: m, player: p, server: s, open: true})
	m.over = true
	s.TickAt(0)
	select {
	case ev := <-s.Events():
		if e, ok := ev.(gamehost.Left); !ok || !e.Dropped || e.Account != p.Account() {
			t.Fatalf("first event = %+v, want the drop", ev)
		}
	default:
		t.Fatal("no drop reported")
	}
	select {
	case ev := <-s.Events():
		if e, ok := ev.(gamehost.Finished); !ok || !e.RejoinsClosed || e.Match != m.ID() {
			t.Fatalf("second event = %+v, want the rejoin close", ev)
		}
	default:
		t.Fatal("no rejoin close reported")
	}
	s.TickAt(0.016)
	select {
	case ev := <-s.Events():
		t.Fatalf("second tick reported %+v", ev)
	default:
	}
}

func TestAMatchAtGameOverTakesNoJoinDuringItsEndSequence(t *testing.T) {
	s := started(t)
	r := s.newRunner()
	m := &s103Match{r: r, player: &s103Player{}, over: true}
	r.id, r.match = m.ID(), m
	r.start()
	if _, err := s.JoinMatch(context.Background(), m.ID(), []gamehost.PlayerSpec{{Account: 7}}); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Fatalf("join during the end sequence = %v, want ErrMatchEnded", err)
	}
}

func TestACompetitiveJoinCannotDuplicateASeatedAccount(t *testing.T) {
	s := started(t)
	r := s.newRunner()
	p := &s103Player{}
	m := &s103Match{r: r, player: p}
	r.id, r.match = m.ID(), m
	r.start()
	if handoffs, err := s.JoinMatch(context.Background(), m.ID(), []gamehost.PlayerSpec{{Account: p.Account(), Rank: &gamehost.Rank{}}}); len(handoffs) != 0 ||
		!errors.Is(err, gamehost.ErrAlreadySeated) {
		t.Fatalf("duplicate ranked join returned %d handoffs and %v, want ErrAlreadySeated", len(handoffs), err)
	}
}

// teamPlayer is a match player of an account on a team.
type teamPlayer struct {
	Player
	account uint64
	team    int
}

func (p *teamPlayer) Account() uint64 { return p.account }
func (p *teamPlayer) Team() int       { return p.team }

// A match's team changes reach the lobby in order with the leaves, as gamehost.TeamChanged: one not sent yet is replaced
// by a later one of the same player, so the queue holds the latest team, but never across that player's leave or another
// match, and another player's change keeps its own place.
func TestATeamChangeReachesTheLobbyLatestFirstInOrder(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	a, b := &teamPlayer{account: 7, team: 1}, &teamPlayer{account: 8, team: 0}
	match, other := gamehost.MatchID{3}, gamehost.MatchID{4}
	r.teamSet(match, a)
	r.teamSet(match, b)
	a.team = 0
	r.teamSet(match, a) // replaces a's first: still before b's
	r.left = append(r.left, gamehost.Left{Account: 7, Match: match})
	a.team = 1
	r.teamSet(other, a) // after its leave: its own place
	r.teamSet(match, b) // b's last event is its change: replaced in place
	want := []gamehost.Event{
		gamehost.TeamChanged{Account: 7, Match: match, Team: 0},
		gamehost.TeamChanged{Account: 8, Match: match, Team: 0},
		gamehost.Left{Account: 7, Match: match},
		gamehost.TeamChanged{Account: 7, Match: other, Team: 1},
	}
	if len(r.left) != len(want) {
		t.Fatalf("queued %+v, want %+v", r.left, want)
	}
	for i := range want {
		if r.left[i] != want[i] {
			t.Fatalf("event %d is %+v, want %+v", i, r.left[i], want[i])
		}
	}
	r.reportLeaves()
	s.mu.Lock()
	sent := slices.Clone(s.outbox)
	s.mu.Unlock()
	if !slices.Equal(sent, want) || len(r.left) != 0 {
		t.Fatalf("handed to the lobby %+v, want %+v (%d left in the queue)", sent, want, len(r.left))
	}
}

// reportingMatch is a match that tells its team changes (TeamReporter).
type reportingMatch struct {
	s103Match
	tell func(Player)
}

func (m *reportingMatch) ReportTeams(f func(Player)) { m.tell = f }

// The server hands every match it makes that tells its teams the runner's queue, under the match's id.
func TestTheServerTakesTheTeamsOfEveryMatchItMakes(t *testing.T) {
	var made *reportingMatch
	s := New(Config{Log: logx.New(io.Discard), NewMatch: func(gamehost.MapSpec, uint64, func(Player)) (Match, error) {
		made = &reportingMatch{}
		return made, nil
	}})
	r := s.newRunner()
	if _, err := s.newMatch(gamehost.MapSpec{}, 0, r); err != nil || made.tell == nil {
		t.Fatalf("made %v, %v: no team function", made, err)
	}
	made.tell(&teamPlayer{account: 9, team: 1})
	if len(r.left) != 1 || r.left[0] != (gamehost.TeamChanged{Account: 9, Match: gamehost.MatchID{3}, Team: 1}) {
		t.Fatalf("queued %+v", r.left)
	}
}

// What a team the match sets costs its tick: queuing the change (here replacing the one not yet sent, as a burst of
// moves of one player does).
func BenchmarkATeamChangeQueued(b *testing.B) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	p := &teamPlayer{account: 7, team: 1}
	match := gamehost.MatchID{3}
	r.teamSet(match, p)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.teamSet(match, p)
	}
}

// A player the match booted for inactivity leaves Dropped, with its team and role, so the lobby offers it Rejoin Match as it
// does a dropped game; a player sent home for anything else (TakeOut) does not. Catches: an AFK kick from a competitive match
// left the player no way back into it.
func TestAnIdleBootLeavesDroppedForARejoin(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	p := &s103Player{}
	m := &s103Match{r: r, player: p}
	r.match = m
	r.bootPlayer(p, "booted for inactivity")
	if len(r.left) != 1 {
		t.Fatalf("%d leaves", len(r.left))
	}
	if got, _ := r.left[0].(gamehost.Left); !got.Dropped || got.Team != 1 || got.Role != 2 || !got.Ranked {
		t.Errorf("left %+v, want Dropped on its team and role", got)
	}
	for _, c := range []struct {
		name           string
		over, unranked bool
	}{{"after the game over", true, false}, {"from a match that is not ranked", false, true}} {
		r := s.newRunner()
		p := &s103Player{}
		r.match = &s103Match{r: r, player: p, over: c.over, unranked: c.unranked}
		r.bootPlayer(p, "booted for inactivity")
		if len(r.left) != 1 {
			t.Fatalf("%s: %d leaves, want 1", c.name, len(r.left))
		}
		if got, _ := r.left[0].(gamehost.Left); got.Dropped {
			t.Errorf("an idle boot %s left Dropped: %+v", c.name, got)
		}
	}
}
