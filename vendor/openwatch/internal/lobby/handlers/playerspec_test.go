// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

// playerHost keeps what the last match it was asked for is made of, and refuses the match.
type playerHost struct {
	gamehost.GameHost
	mu      sync.Mutex
	mapGUID uint64
	players []gamehost.PlayerSpec
}

func (h *playerHost) CreateMatch(_ context.Context, spec gamehost.MapSpec, players []gamehost.PlayerSpec, _ uint64) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mapGUID, h.players = spec.MapGUID, players
	return nil, errors.New("kept by the test")
}

// variantFirst is listInstall with an event variant that has the name of its base map but for the letter case. The variant stands
// before the base in the client's list, and without its event the game does not play it.
type variantFirst struct{ listInstall }

const lijiangControlCenter, itsVariant = 0x0800000000000744, 0x080000000000071A

func (i variantFirst) EventName(g uint64) string {
	if g == itsVariant {
		return "LIJIANG CONTROL CENTER"
	}
	return i.listInstall.EventName(g)
}

// Catches: .map of a name that two maps share loading the one the game does not play, and a profile's side that does not reach the match
// or, when the text is no side, stops it.
func TestAMatchGetsThePlayedMapAndThePlayersSide(t *testing.T) {
	t.Parallel()
	f := newFixtureOver(t, matchmaker.Settings{}, lobby.Settings{}, variantFirst{})
	a := f.login("Alpha")
	host := &playerHost{GameHost: f.h.Server.Game}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	f.h.Server.Game = host
	for text, want := range map[string]gamehost.Side{"attack": gamehost.SideAttack, "defend": gamehost.SideDefend, "": gamehost.SideNone, "sideways": gamehost.SideNone} {
		a.account.Profile.Side = text
		if _, err := f.mm.StartFor(a.account.ID, "Lijiang Control Center", matchmaker.MapRequest{}); !errors.Is(err, matchmaker.ErrNotStarted) {
			t.Fatal(err)
		}
		host.mu.Lock()
		if host.mapGUID != lijiangControlCenter || len(host.players) != 1 || host.players[0].Side != want {
			t.Errorf("side %q: map %#x with the players %+v; want the played map and side %q", text, host.mapGUID, host.players, want)
		}
		host.mu.Unlock()
	}
}
