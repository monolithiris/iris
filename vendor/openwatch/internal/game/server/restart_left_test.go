// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"io"
	"slices"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// leftPlayer is a match player of an account.
type leftPlayer struct {
	Player
	account uint64
}

func (p *leftPlayer) Account() uint64 { return p.account }
func (p *leftPlayer) Name() string    { return "Alpha" }
func (p *leftPlayer) Team() int       { return 1 }
func (p *leftPlayer) Role() int       { return 0 }
func (p *leftPlayer) Gone() bool      { return false }

// leftMatch is a match whose Leave tells the runner as the onLeave newMatch gives it does: with the match it is of.
type leftMatch struct {
	Match
	r       *runner
	players []Player
}

func (m *leftMatch) ID() gamehost.MatchID { return gamehost.MatchID{5} }
func (m *leftMatch) Card() uint64         { return 0x121 }
func (m *leftMatch) Ranked() bool         { return false }
func (m *leftMatch) Ended() bool          { return false }
func (m *leftMatch) Label() string        { return "left" }
func (m *leftMatch) Update(float64, int, int) {
}
func (m *leftMatch) Players() []Player { return m.players }
func (m *leftMatch) Leave(p Player, _ string) {
	m.r.playerLeftOf(m, p)
	m.players = slices.DeleteFunc(m.players, func(q Player) bool { return q == p })
}

func leftAccounts(r *runner) []uint64 {
	var out []uint64
	for _, e := range r.left {
		if l, ok := e.(gamehost.Left); ok {
			out = append(out, l.Account)
		}
	}
	return out
}

// A player of a match a restart replaced who leaves it after the restart (sent home before it, so not moved) is still a Left
// for the lobby, under the kept id; one whose account plays on in the new match is not, as that Left would end the new seat.
// Catches: the leave checked against the runner's new match and dropped, so the room's teams and lobby kept the seat.
func TestALeaveOfAReplacedMatchStillReachesTheLobby(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	gone, stays := &leftPlayer{account: 7}, &leftPlayer{account: 8}
	old := &leftMatch{r: r, players: []Player{gone, stays}}
	next := &leftMatch{r: r, players: []Player{&leftPlayer{account: 8}}}
	r.match = next
	old.Leave(gone, "left")
	old.Leave(stays, "left")
	if got := leftAccounts(r); !slices.Equal(got, []uint64{7}) {
		t.Fatalf("leaves %v, want [7]", got)
	}
	if l := r.left[0].(gamehost.Left); l.Match != old.ID() {
		t.Errorf("left of match %v, want %v", l.Match, old.ID())
	}
}

// A hand-off to the old match that the restart names no seat for leaves it, so the lobby hears of it. Catches: its link let go
// with its player still in the old match and no Left ever made.
func TestARestartWithoutASeatForAHandOffLeavesIt(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	p := &leftPlayer{account: 7}
	old := &leftMatch{r: r, players: []Player{p}}
	next := &leftMatch{r: r}
	r.match = old
	r.handoffs = map[uint64]*handoff{9: {conn: 9, player: p, match: old}}
	r.restart(old, next, nil)
	if got := leftAccounts(r); !slices.Equal(got, []uint64{7}) || len(r.handoffs) != 0 {
		t.Fatalf("leaves %v, hand-offs %d: want [7] and none", got, len(r.handoffs))
	}
}
