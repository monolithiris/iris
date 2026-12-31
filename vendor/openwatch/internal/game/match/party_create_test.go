// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/world"
)

// The player create context adds component 29 and its dependency 44. A peer body must reach the client's
// reverse possessor lookup without its own 44, while keeping its movement state.
func TestAMissionPeerBodyCreateKeepsMovementAndUsesItsController(t *testing.T) {
	a, first := newStormRisingStory(t)
	players := []*Player{first, a.join(2, "Second", 0)}
	for _, p := range players {
		viewOf(t, a, p)
		a.ackDelay(p, 1, nil)
	}
	for _, p := range players {
		a.spawn(p)
	}
	a.stormToPlay(players)
	a.live(1, players...)
	for i, viewer := range players {
		peer := players[1-i]
		seen := creates(t, a.boxes[viewer])
		body, controller := seen[peer.body].create, seen[peer.entity].create
		if body == nil || controller == nil {
			t.Fatalf("%s has no complete create for %s", viewer.name, peer.name)
		}
		if body.Flags&world.PlayerPath != 0 {
			t.Errorf("%s's peer body flags are %02X: the player context makes it its own possessor", peer.name, body.Flags)
		}
		if body.Movement == nil || body.Flags&world.WithMovement == 0 {
			t.Errorf("%s's peer body create lost its movement state", peer.name)
		}
		if hero, _ := body.Components.Uint(123, 0); hero != peer.hero.GUID {
			t.Errorf("%s's peer body carries hero %X, want %X", peer.name, hero, peer.hero.GUID)
		}
		if controller.Flags&world.PlayerPath == 0 || controller.Flags&world.WithParticipant == 0 {
			t.Errorf("%s's peer controller flags are %02X: the client must build its player controller", peer.name, controller.Flags)
		}
	}
}
