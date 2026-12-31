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

// cancelPlayer is one of a cancel test's two players.
type cancelPlayer struct {
	Player
	account uint64
	gone    bool
}

func (p *cancelPlayer) Account() uint64  { return p.account }
func (p *cancelPlayer) Name() string     { return "P" }
func (p *cancelPlayer) Team() int        { return int(p.account % 2) }
func (p *cancelPlayer) Role() int        { return 1 }
func (p *cancelPlayer) Gone() bool       { return p.gone }
func (p *cancelPlayer) Describe() string { return p.Name() }

// cancelMatch is a ranked match of two players, whose Leave tells the runner as the match's onLeave does.
type cancelMatch struct {
	Match
	r         *runner
	players   []Player
	played    float64 // the seconds since its doors opened
	cancelled bool    // the runner cancelled it (Canceller)
	cheat     bool    // for a cheater
	over      bool
}

func (m *cancelMatch) ID() gamehost.MatchID     { return gamehost.MatchID{9} }
func (m *cancelMatch) Label() string            { return "competitive match" }
func (m *cancelMatch) Card() uint64             { return 0x121 }
func (m *cancelMatch) Ranked() bool             { return true }
func (m *cancelMatch) Ended() bool              { return false }
func (m *cancelMatch) GameOver() bool           { return m.over }
func (m *cancelMatch) Started() float64         { return 0 } // made long ago: only the time played counts
func (m *cancelMatch) PlayedFor() float64       { return m.played }
func (m *cancelMatch) Update(float64, int, int) {}
func (m *cancelMatch) Players() []Player        { return m.players }
func (m *cancelMatch) Cancel(cheat bool)        { m.cancelled, m.cheat = true, cheat }
func (m *cancelMatch) HasResult() bool          { return true }
func (m *cancelMatch) Leave(p Player, _ string) {
	m.r.playerLeft(p)
	p.(*cancelPlayer).gone = true
}

// A player who drops out of a ranked match before its doors open or in its first earlyLeave of play cancels it at the next
// tick: the match is told (it files no result), every other player is sent home Cancelled and not Dropped (the lobby counts
// them no leave), and the one who dropped leaves Dropped and not Cancelled (its leave counts when its rejoin closes). A drop
// after earlyLeave cancels nothing.
// Catches: a match one player left at its start, or in a long hero select and setup, went on four against five (#752).
func TestALeaveInARankedMatchsFirstSecondsCancelsIt(t *testing.T) {
	for _, after := range []float64{0, earlyLeave - 1, earlyLeave + 5} {
		s := New(Config{Log: logx.New(io.Discard)})
		r := s.newRunner()
		leaver, other := &cancelPlayer{account: 1}, &cancelPlayer{account: 2}
		m := &cancelMatch{r: r, players: []Player{leaver, other}, played: after}
		r.match = m
		r.drop(&Client{runner: r, match: m, player: leaver, server: s, open: true})
		r.runTick(0)
		var dropped, home bool
		for _, ev := range r.left {
			if l, ok := ev.(gamehost.Left); ok {
				switch l.Account {
				case 1:
					dropped = l.Dropped && !l.Cancelled
				case 2:
					home = !l.Dropped && l.Cancelled
				}
			}
		}
		cancel := after < earlyLeave
		if !dropped {
			t.Errorf("%.0f s in: the leaver did not leave Dropped and not Cancelled (left %v)", after, r.left)
		}
		if home != cancel || r.sentHome[other] != cancel || m.cancelled != cancel || m.cheat {
			t.Errorf("%.0f s in: the other player sent home Cancelled %v (sent home %v), the match cancelled %v, want %v (left %v)",
				after, home, r.sentHome[other], m.cancelled, cancel, r.left)
		}
	}
}

// CancelMatch cancels a ranked match at any time for a cheater: the lobby hears of it before the rejoins close, so that the player
// whose game had dropped is no leaver, and then of each player's Left, Cancelled. The next tick cancels nothing again, and a match
// that is over stays as it is. Catches: a dropped player's leave counted by the close of the rejoins.
func TestACheaterCancelsARankedMatchBeforeItsRejoinsClose(t *testing.T) {
	for _, over := range []bool{false, true} {
		s := New(Config{Log: logx.New(io.Discard)})
		s.detached = true
		r := s.newRunner()
		dropped, cheater, other := &cancelPlayer{account: 1}, &cancelPlayer{account: 2}, &cancelPlayer{account: 3}
		m := &cancelMatch{r: r, players: []Player{dropped, cheater, other}, played: 10 * earlyLeave}
		r.id, r.match, r.accounts = m.ID(), m, map[uint64]bool{1: true, 2: true, 3: true}
		s.runners = []*runner{r}
		r.drop(&Client{runner: r, match: m, player: dropped, server: s, open: true})
		r.runTick(0)
		r.reportLeaves()
		m.over = over
		for len(s.Events()) > 0 {
			<-s.Events()
		}
		done := make(chan error, 1)
		go func() { done <- s.CancelMatch(context.Background(), 2, 2) }()
		s.ServeCall()
		err := <-done
		r.runTick(0)
		r.reportLeaves()
		var got []gamehost.Event
		for len(s.Events()) > 0 {
			got = append(got, <-s.Events())
		}
		if over {
			if !errors.Is(err, gamehost.ErrMatchEnded) || m.cancelled || r.sentHome[other] {
				t.Errorf("a match that is over: %v, cancelled %v, events %+v", err, m.cancelled, got)
			}
			continue
		}
		if err != nil || !m.cancelled || !m.cheat {
			t.Fatalf("the cancel: %v, the match cancelled %v for a cheater %v", err, m.cancelled, m.cheat)
		}
		if len(got) != 4 {
			t.Fatalf("events %+v, want the cancel, the close of the rejoins and two leaves", got)
		}
		if ev, ok := got[0].(gamehost.Cancelled); !ok || ev.Cheater != 2 || ev.Match != m.ID() || !slices.Equal(ev.Accounts, []uint64{2, 3}) {
			t.Errorf("the first event is %+v, want the match cancelled for 2 with players 2 and 3", got[0])
		}
		if ev, ok := got[1].(gamehost.Finished); !ok || !ev.RejoinsClosed {
			t.Errorf("the second event is %+v, want the rejoins closed", got[1])
		}
		for _, ev := range got[2:] {
			if left, ok := ev.(gamehost.Left); !ok || !left.Cancelled || left.Dropped {
				t.Errorf("%+v, want a Left that is Cancelled", ev)
			}
		}
	}
}

type sparedPlayer struct{ *cancelPlayer }

func (*sparedPlayer) Spared() bool { return true }

func TestMatchCancellationSparesTheRemainingPlayers(t *testing.T) {
	r := New(Config{Log: logx.New(io.Discard)}).newRunner()
	p := &sparedPlayer{&cancelPlayer{account: 1, gone: true}}
	r.match = &cancelMatch{r: r, players: []Player{p}}
	r.playerLeft(p)
	if len(r.left) != 1 || !r.left[0].(gamehost.Left).Cancelled {
		t.Fatalf("the match cancelled before the runner sent the player home, got %v", r.left)
	}
}

// Catches: a player whose game never connected leaving the match as any other does, so that the lobby lets it search again, or a
// seat the lobby gave back itself (ReleaseHandoff) taken for one; and a ranked match that went on without that player (#752).
func TestAPlayerWhoseGameNeverConnectsLeavesAsANoShow(t *testing.T) {
	for name, c := range map[string]struct {
		deadline time.Time
		noShow   bool
	}{"the wait is over": {time.Now().Add(-time.Second), true}, "the lobby gave the seat back": {time.Time{}, false}} {
		r := New(Config{Log: logx.New(io.Discard)}).newRunner()
		p := &cancelPlayer{account: 1}
		m := &cancelMatch{r: r, players: []Player{p, &cancelPlayer{account: 2}}}
		r.match = m
		r.handoffs[1] = &handoff{conn: 1, player: p, match: m, deadline: c.deadline}
		r.runTick(0)
		if len(r.left) != 2 || r.noShow != nil {
			t.Fatalf("%s: left %+v, want both players", name, r.left)
		}
		first, other := r.left[0].(gamehost.Left), r.left[1].(gamehost.Left)
		if first.NoShow != c.noShow || first.Cancelled || !other.Cancelled || !m.cancelled {
			t.Errorf("%s: left %+v (match cancelled %v), want NoShow %v for the first and the match cancelled for the other", name, r.left, m.cancelled, c.noShow)
		}
	}
}
