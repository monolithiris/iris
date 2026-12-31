// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/services"
)

func TestSearchingIncludesTicketsWithPendingHandoffs(t *testing.T) {
	t.Parallel()
	waiting, pending := &services.Party{}, &services.Party{}
	m := &Matchmaker{
		tickets: []*Ticket{{Party: waiting, Card: 1, Members: []Member{{Account: &accounts.Account{ID: 11}}}}},
		flying:  []*Ticket{{Party: pending, Card: 2, Members: []Member{{Account: &accounts.Account{ID: 22}}}}},
	}
	if n := m.Searching(); n != 2 || !m.PartyQueued(waiting) || !m.PartyQueued(pending) {
		t.Fatalf("searching %d, want both parties counted and found", n)
	}
	if got := m.Queued(); len(got) != 2 || got[11] != 1 || got[22] != 2 {
		t.Fatalf("queued players = %v, want both parties' players", got)
	}
}

func BenchmarkQueueStatus(b *testing.B) {
	m := &Matchmaker{}
	for range 1000 {
		m.tickets = append(m.tickets, &Ticket{Party: &services.Party{}})
	}
	pending := &services.Party{}
	m.flying = []*Ticket{{Party: pending}}
	b.ReportAllocs()
	for b.Loop() {
		if m.Searching() != 1001 || !m.PartyQueued(pending) {
			b.Fatal("failed to find the pending party")
		}
	}
}
