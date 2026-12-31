// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"io"
	"testing"

	"openwatch/internal/logx"
)

// retiringMatch is a match a restart replaces (Retirer): it counts its retirements.
type retiringMatch struct {
	Match
	retired int
}

func (m *retiringMatch) Update(float64, int, int) {}
func (m *retiringMatch) Ended() bool              { return m.retired > 0 }
func (m *retiringMatch) Players() []Player        { return nil }
func (m *retiringMatch) Label() string            { return "retiring" }
func (m *retiringMatch) Retire()                  { m.retired++ }

// A restart retires the match it replaces, once, and not the new one, and lets go of it as the finished custom game: the old
// match's players moved on without leaving it, so without this its files stay open and the session recording and the finish keep
// it. Catches: the old match never told (a file and a whole match kept for every restart), the new one retired in its place, or
// the finished old match kept for the new one's whole length (about 140 MB measured for a 2-player 65 s custom game).
func TestARestartRetiresTheMatchItReplaces(t *testing.T) {
	s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1}, discardConn{})
	old, next := &retiringMatch{}, &retiringMatch{}
	r := s.newRunner()
	r.match, r.finishedMatch = old, old // a custom game whose finish the lobby was told of
	r.restart(old, next, nil)
	if r.finishedMatch != nil {
		t.Fatal("the runner still holds the old match as its finished one")
	}
	if old.retired != 1 || next.retired != 0 || r.match != next {
		t.Fatalf("old retired %d times, new %d, the runner's match is the new one: %v", old.retired, next.retired, r.match == next)
	}
}

// A match given up after its ticks kept failing is retired once, after its games were sent home: its input recording and traces
// are closed at once, not whenever the GC finds them. Catches: a given-up match never told.
func TestAGivenUpMatchIsRetired(t *testing.T) {
	s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1}, discardConn{})
	m := &retiringMatch{}
	r := s.newRunner()
	r.match = m
	r.giveUp(m)
	if m.retired != 1 {
		t.Fatalf("the given-up match retired %d times, want 1", m.retired)
	}
}
