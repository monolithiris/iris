// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// The body script makes the HUD row from the body's controller as soon as the client starts it. Even a client that
// acknowledges the peer's body create in one tick needs the peer's possession before that first script frame.
func TestMissionPeerBodyScriptWaitsForPossessionAcknowledgement(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 2, false)
	for _, p := range players {
		viewOf(t, a, p)
		a.ackDelay(p, 1, nil)
	}
	a.stormToPlay(players)
	a.live(1, players...)
	for i, viewer := range players {
		peer := players[1-i]
		box := a.boxes[viewer]
		frameAt, possessionAt := -1, -1
		for j, update := range box.entities {
			if update.Entity == peer.body && update.Chunk != nil && frameAt == -1 {
				frameAt = box.ticks[j]
			}
			wire := box.records[update]
			if update.Entity != peer.entity || update.Op != world.OpUpdate || len(wire) == 0 || possessionAt != -1 {
				continue
			}
			comps, err := servertest.ReadUpdate(wire)
			if err != nil {
				t.Fatal(err)
			}
			if body, ok := comps.Uint(44, 2); ok && body == uint64(peer.body) {
				possessionAt = box.ticks[j]
			}
		}
		if possessionAt < 0 || frameAt <= possessionAt+1 {
			t.Errorf("%s received %s's first script at tick %d and possession at tick %d, want the script after the ACK", viewer.name, peer.name, frameAt, possessionAt)
		}
	}
}
