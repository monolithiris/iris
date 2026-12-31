// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

type endingMatch struct {
	Match
	ended bool
}

func (m *endingMatch) Update(float64, int, int) {}
func (m *endingMatch) Ended() bool              { return m.ended }
func (m *endingMatch) Players() []Player        { return nil }

// A match that ended is let go whole, since it holds worlds and frames: with no link left of it, its runner has nothing more to do.
func TestAnEndedMatchIsLetGo(t *testing.T) {
	s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1}, discardConn{})
	for _, m := range []*endingMatch{{}, {ended: true}} {
		r := s.newRunner()
		r.match = m
		r.start()
	}
	s.TickAt(0)
	runners := s.listedRunners()
	if len(runners) != 1 || runners[0].match == nil || runners[0].match.Ended() {
		t.Fatalf("runners left: %d", len(runners))
	}
}

type discardConn struct{ net.PacketConn }

func (discardConn) LocalAddr() net.Addr { return &net.UDPAddr{} }

// finishingMatch is a finished match (Finisher) that counts its players' leaves; custom says it is a custom game's.
type finishingMatch struct {
	Match
	custom bool
	player Player
	left   int
}

func (m *finishingMatch) ID() gamehost.MatchID     { return gamehost.MatchID{4} }
func (m *finishingMatch) Label() string            { return "a match" }
func (m *finishingMatch) Update(float64, int, int) {}
func (m *finishingMatch) Ended() bool              { return false }
func (m *finishingMatch) Finished() bool           { return true }
func (m *finishingMatch) IsCustom() bool           { return m.custom }
func (m *finishingMatch) Players() []Player        { return []Player{m.player} }
func (m *finishingMatch) Leave(Player, string)     { m.left++ }

// A custom game's finished match is told to the lobby once (gamehost.Finished), whose room's lobby rules say what comes
// next, and sends its players home only finishWait later; a queue match sends them home at once. Catches: no Finished was
// ever sent, so Return to Lobby Never, map rotation and team swaps never ran and every match end went back to the room.
func TestACustomGamesFinishGoesToTheLobbyFirst(t *testing.T) {
	for _, custom := range []bool{false, true} {
		clock := time.Unix(1000, 0)
		s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1, Now: func() time.Time { return clock }}, discardConn{})
		m := &finishingMatch{custom: custom, player: &s103Player{}}
		r := s.newRunner()
		r.id, r.match = m.ID(), m
		r.start()
		s.TickAt(0)
		told := 0
		for len(s.Events()) > 0 {
			if _, ok := (<-s.Events()).(gamehost.Finished); ok {
				told++
			}
		}
		if !custom {
			if told != 0 || m.left != 1 {
				t.Fatalf("a queue match: Finished told %d times, %d leaves; want 0 and 1", told, m.left)
			}
			continue
		}
		if told != 1 || m.left != 0 {
			t.Fatalf("a custom game: Finished told %d times, %d leaves at once; want 1 and 0", told, m.left)
		}
		clock = clock.Add(finishWait - time.Second)
		s.TickAt(0.016)
		if m.left != 0 {
			t.Fatalf("sent home %v after the finish, before finishWait", finishWait-time.Second)
		}
		clock = clock.Add(time.Second)
		s.TickAt(0.032)
		for len(s.Events()) > 0 {
			if _, ok := (<-s.Events()).(gamehost.Finished); ok {
				t.Fatal("Finished told again")
			}
		}
		if m.left != 1 {
			t.Fatalf("%d leaves at finishWait, want 1", m.left)
		}
	}
}

// A finished match takes no join while it waits for the lobby (matchFinished): the game would load into its end.
func TestAFinishedMatchTakesNoJoin(t *testing.T) {
	s := started(t)
	m := &finishingMatch{custom: true, player: &s103Player{}}
	r := s.newRunner()
	r.id, r.match = m.ID(), m
	r.start()
	if _, err := s.JoinMatch(context.Background(), m.ID(), []gamehost.PlayerSpec{{Account: 9}}); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Fatalf("a join of a finished match: %v, want ErrMatchEnded", err)
	}
}
