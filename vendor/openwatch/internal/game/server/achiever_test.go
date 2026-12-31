// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"io"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// achievingMatch is a match that reports achievements' criteria (Achiever).
type achievingMatch struct {
	Match
	pending []gamehost.Progress
}

func (m *achievingMatch) Update(float64, int, int) {}
func (m *achievingMatch) Ended() bool              { return false }
func (m *achievingMatch) Players() []Player        { return nil }
func (m *achievingMatch) TakeProgress() []gamehost.Progress {
	out := m.pending
	m.pending = nil
	return out
}

// The criteria a match reports reach the lobby as events after the tick, each once, in order.
func TestTheAchievementsCriteriaOfAMatchReachTheLobby(t *testing.T) {
	s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1}, discardConn{})
	m := &achievingMatch{pending: []gamehost.Progress{
		{Account: 1, Criteria: []uint64{0x0D80000000001B63}},
		{Account: 2, Criteria: []uint64{0x0D80000000000001}},
	}}
	r := s.newRunner()
	r.match = m
	r.start()
	s.TickAt(0)
	var got []gamehost.Progress
	for len(s.Events()) > 0 {
		if e, ok := (<-s.Events()).(gamehost.Progress); ok {
			got = append(got, e)
		}
	}
	if len(got) != 2 || got[0].Account != 1 || got[0].Criteria[0] != 0x0D80000000001B63 || got[1].Account != 2 {
		t.Fatalf("the lobby got %+v", got)
	}
	s.TickAt(0.016)
	for len(s.Events()) > 0 {
		if e, ok := (<-s.Events()).(gamehost.Progress); ok {
			t.Fatalf("reported again: %+v", e)
		}
	}
}
