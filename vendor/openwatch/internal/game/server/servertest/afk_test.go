// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest_test

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

type afkTestMatch struct {
	*servertest.Match
	mu     sync.Mutex
	onBoot func(server.Player, string)
	pauses []float64
}

var (
	_ server.BootReporter  = (*afkTestMatch)(nil)
	_ server.AFKPauseTaker = (*afkTestMatch)(nil)
)

func (m *afkTestMatch) ReportBoots(f func(server.Player, string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onBoot = f
}

func (m *afkTestMatch) PauseAFK(_ server.Player, seconds float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pauses = append(m.pauses, seconds)
}

func (m *afkTestMatch) TriggerBoot(p server.Player, reason string) {
	m.mu.Lock()
	f := m.onBoot
	m.mu.Unlock()
	if f != nil {
		f(p, reason)
	}
}

func (m *afkTestMatch) Pauses() []float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.pauses)
}

func TestAFKPauseAndBootWireFlow(t *testing.T) {
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var made []*afkTestMatch
	newMatch := func(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
		var base servertest.Factory
		raw, err := base.NewMatch(spec, card, onLeave)
		if err != nil {
			return nil, err
		}
		m := &afkTestMatch{Match: raw.(*servertest.Match)}
		mu.Lock()
		made = append(made, m)
		mu.Unlock()
		return m, nil
	}

	s := server.New(server.Config{Host: "127.0.0.1", NewMatch: newMatch, Messages: codec, Log: logx.New(io.Discard)})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	spec := gamehost.MapSpec{MapGUID: guidname.MapTempleOfAnubis, ModeGUID: guidname.ModeAssault, ModeName: "Assault", TeamSizes: [2]int{6, 6}}
	handoffs, err := s.CreateMatch(ctx, spec, []gamehost.PlayerSpec{
		{Account: 1, Name: "Connected", Team: 0},
		{Account: 2, Name: "Offline", Team: 1},
	}, 7)
	if err != nil {
		t.Fatal(err)
	}

	g := servertest.NewGame(t, codec, s.Port(), handoffs[0])
	g.Connect()
	g.SendMessage(messages.MapLoadedID, jamcodec.Message{})
	g.SendMessage(messages.PauseAFKID, jamcodec.Message{"+0x78": float32(15)})

	mu.Lock()
	m := made[0]
	mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	for len(m.Pauses()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pauses := m.Pauses(); len(pauses) != 1 || pauses[0] != 15 {
		t.Fatalf("PauseAFKID delivered %v, want [15]", pauses)
	}

	// Booting the connected player sends 20304 LeaveGameID cleanly.
	players := m.Players()
	m.TriggerBoot(players[0], "booted for inactivity")
	ids := g.IDsUntil(messages.LeaveGameID, 2*time.Second)
	if !slices.Contains(ids, messages.LeaveGameID) {
		t.Fatalf("expected LeaveGameID (20304), got %v", ids)
	}

	// Booting an offline seat leaves immediately.
	m.TriggerBoot(players[1], "booted for inactivity")
	if len(m.FreePlaces()) == 0 || m.FreePlaces()[1] != 6 {
		t.Fatalf("offline booted seat not released: free places = %v", m.FreePlaces())
	}
}
