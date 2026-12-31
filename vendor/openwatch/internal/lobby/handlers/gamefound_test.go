// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lineup"
	"openwatch/internal/lobby/matchmaker"
)

// A popped Quick Play queue sends 53000 (type 4), then 53001 with map (+0x288) and unranked instance type (+0x2A4 = 1),
// then 53003 with reason GameFound. Quick Play does not send a 53002 VERSUS roster.
//
// Catches: 53001 omitted for Quick Play, missing map, or sent after 53003 (must arrive while lobby type is 4).
func TestAPoppedQuickPlayQueueSetsTheInstanceServiceWithTheMap(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{FoundSeconds: 2 * time.Second, MinimumPlayers: 1})
	host := &mapSpy{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	p := f.login("Alpha")
	p.enterQueue() // a queue's match pops through the queue (land), not Start
	var order []uint32
	var settings jamcodec.Message
	var lobbyType uint64
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && !containsID(order, 53003) {
		for _, m := range p.Collect(200 * time.Millisecond) {
			if m.CRC != jamgroups.MatchLobby {
				continue
			}
			order = append(order, m.ID)
			switch m.ID {
			case 53000:
				lobbyType = jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x60")
			case 53001:
				settings = jamcodec.MessageAt(m.Value, "+0x78")
			}
		}
	}
	for _, m := range p.Collect(300 * time.Millisecond) {
		if m.CRC == jamgroups.MatchLobby {
			order = append(order, m.ID)
		}
	}
	if len(order) < 3 || order[0] != 53000 || order[1] != 53001 || order[2] != 53003 {
		t.Fatalf("match lobby messages %v, want 53000 53001 53003", order)
	}
	if containsID(order, 53002) {
		t.Errorf("Quick Play sent a VERSUS roster (53002): %v", order)
	}
	if lobbyType != matchmaker.GameQueue {
		t.Errorf("53000 type %d, want %d (GAME_QUEUE)", lobbyType, matchmaker.GameQueue)
	}
	mapGUID := host.mapGUID()
	if got := jamcodec.UintAt(jamcodec.MessageAt(settings, "+0x288"), "+0x0"); got != mapGUID || got == 0 {
		t.Errorf("53001 +0x288 (the map) is %#x, want the created match's %#x: %v", got, mapGUID, settings)
	}
	if got := jamcodec.UintAt(settings, "+0x2A4"); got != lineup.Unranked {
		t.Errorf("53001 instance type %d, want %d (unranked)", got, lineup.Unranked)
	}
}

// Catches: a player who starts the Practice Range during "Game Found!" losing the seat in the queue's match, which then starts one
// player short.
func TestTrainingDuringGameFoundKeepsTheSeatInTheMatch(t *testing.T) {
	for name, kind := range map[string]uint64{"Practice Range": 2, "Tutorial": 3} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{FoundSeconds: 2 * time.Second, MinimumPlayers: 1})
			p := f.login("Alpha")
			p.enterQueue()
			p.Expect(jamgroups.MatchLobby, 53003) // "Game Found!"
			match := matchOf(f, p)
			p.Send(jamgroups.GameRequest, 24000, jamcodec.Message{"+0x78": kind, "+0xA8": uint64(4)})
			p.Expect(jamgroups.Handoff, 20600)
			if got := matchOf(f, p); got != match {
				t.Errorf("the player is in match %v, want the queue's %v", got, match)
			}
		})
	}
}

func containsID(ids []uint32, id uint32) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// mapSpy is a game server that keeps the map of the last match it was asked to create.
type mapSpy struct {
	gamehost.GameHost
	mu  sync.Mutex
	got uint64
}

func (h *mapSpy) CreateMatch(ctx context.Context, spec gamehost.MapSpec, players []gamehost.PlayerSpec, card uint64) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	h.got = spec.MapGUID
	h.mu.Unlock()
	return h.GameHost.CreateMatch(ctx, spec, players, card)
}

func (h *mapSpy) mapGUID() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.got
}
