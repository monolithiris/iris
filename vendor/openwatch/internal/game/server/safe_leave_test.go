// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"io"
	"slices"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

type noticePlayer struct {
	*s103Player
	account uint64
	team    int
}

func (p *noticePlayer) Account() uint64 { return p.account }
func (p *noticePlayer) Team() int       { return p.team }

type noticeMatch struct {
	*s103Match
	players []Player
}

func (m *noticeMatch) Players() []Player { return m.players }
func (m *noticeMatch) FreePlaces() []int { return []int{1, 1} }

func TestRankedSafeLeaveQueuesTheLocalizedNoticeOnlyForTheTeam(t *testing.T) {
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	s := NewDetached(Config{Messages: codec, Log: logx.New(io.Discard)}, discardConn{})
	r := s.newRunner()
	m := &noticeMatch{s103Match: &s103Match{r: r}}
	r.id, r.match = m.ID(), m
	for i, team := range []int{0, 0, 1, 0} {
		account := uint64(i + 1)
		p := &noticePlayer{s103Player: &s103Player{}, account: account, team: team}
		m.players = append(m.players, p)
		if account != 1 {
			r.clients[account] = &Client{runner: r, match: m, player: p, server: s, open: true}
		}
	}
	r.sentHome[m.players[3]] = true
	r.start()
	notify := func() []uint64 {
		t.Helper()
		var sent []uint64
		var err error
		done := make(chan struct{})
		go func() {
			defer close(done)
			sent, err = s.NotifySafeLeave(t.Context(), m.ID(), 1, 0, []uint64{1, 2, 3, 4})
		}()
		s.ServeCall()
		<-done
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	if sent := notify(); !slices.Equal(sent, []uint64{2}) {
		t.Fatalf("notice recipients %v, want only account 2", sent)
	}
	messagesSent := r.clients[2].reliable
	if len(messagesSent) != 1 || len(r.clients[3].reliable) != 0 || len(r.clients[4].reliable) != 0 {
		t.Fatal("only the eligible teammate should have a reliable message queued")
	}
	id, value, err := codec.ReadMessage(messagesSent[0].Message)
	if err != nil || id != messages.SystemNoticeID || jamcodec.UintAt(value, "+0x78") != 0x0DE0000000007EDA {
		t.Fatalf("got message %d, payload %v, error %v; want 20309 with the client's 07C/7EDA text", id, value, err)
	}

	r.clients[1] = &Client{runner: r, match: m, player: m.players[0], server: s, open: true}
	if sent := notify(); len(sent) != 0 {
		t.Fatalf("a reconnected leaver still triggered notices: %v", sent)
	}
	delete(r.clients, 1)
	m.over = true
	if sent := notify(); len(sent) != 0 {
		t.Fatalf("a finished match still triggered notices: %v", sent)
	}
}
