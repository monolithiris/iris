// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"

	"openwatch/internal/game/world"
)

// A client a round trip away gets the Tutorial's own mode frame and nothing of a hand-written one, and has it before its hero.
// The hero's HUD graph 0x1CF decides on the mode entity's variables as its body begins: n1 (client-only, STUConfigVarIsInTutorialMode() &&
// the settings' 0x171B) keeps the HUD off while the Tutorial's mode holds 0x171B (0xB41 n42, from the start). So the client must
// have the mode's graph frame before the hero's body: the controller (whose hero the client asks for) waits until the client
// acknowledged the mode entity's create, after which the full frame goes at once. A remote client (its acknowledgement a round
// trip away) got the body first live and showed the HUD, the objective banner and the ammo on the intro (p110_tutintro).
// Catches: the controller started at sendController whatever the mode's frame, the body's create queued before the mode's full
// frame, a full frame without 0x171B.
func TestTheTutorialsHeroComesAfterTheModesFrameThatHidesItsHUD(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	box := a.boxes[p]
	box.holdModeCreate = true
	view := viewOf(t, a, p)
	a.m.MapLoaded(p, a.now)
	a.run(1.5) // the world went at 0.6 s; a client a round trip away has not acknowledged the mode's create
	if p.controller != nil || p.hasBody {
		t.Fatalf("the controller started (body %v) before the client acknowledged the mode entity's create", p.hasBody)
	}
	var create *world.EntityUpdate
	for _, u := range box.entities {
		if u.Entity == GameModeEntity && u.Op == world.OpCreate {
			create = u
		}
	}
	if create == nil {
		t.Fatal("no create of the mode entity went")
	}
	create.Stream.(modeCreated).Arrived(create.ChunkLast)
	// from here the client is near: what goes to it arrives (and is acknowledged) before the next 0.1 s
	acked := 0
	for waited := 0.0; !p.hasBody; waited += 0.1 {
		if waited > 3 {
			t.Fatal("no hero 3 s after the acknowledgement")
		}
		a.run(0.1)
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Entity == GameModeEntity && u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
	}
	full, body := -1, -1
	for i, u := range box.entities {
		if full < 0 && u.Entity == GameModeEntity && u.Chunk != nil {
			full = i
		}
		if body < 0 && u.Entity == p.body && u.Op == world.OpCreate {
			body = i
		}
	}
	if full < 0 || body < 0 || full > body || box.ticks[full] >= box.ticks[body] {
		t.Fatalf("the mode's full frame (update %d) does not go before the body's create (update %d)", full, body)
	}
	for i, u := range box.entities {
		if _, graph := u.Stream.(*driver.Stream); u.Entity == GameModeEntity && u.Chunk != nil && !graph {
			t.Errorf("update %d (tick %d) is a hand-written frame of the mode entity (combat.ModeFrame: 0xF4A's UI for the Tutorial)", i, box.ticks[i])
		}
	}
	if v, ok := view.Var(GameModeEntity, 0, 0x171B).(bool); !ok || !v {
		t.Fatalf("the client's mode entity has 0x171B %v when the body comes, want true (the HUD hidden)", view.Var(GameModeEntity, 0, 0x171B))
	}
}

// A client that never acknowledges the mode's create still gets its controller and hero, modeFrameWait late.
func TestAControllerStartsWhenTheModesCreateIsNeverAcknowledged(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	a.boxes[p].holdModeCreate = true
	a.m.MapLoaded(p, a.now)
	a.run(sendController + modeFrameWait + 1)
	if p.controller == nil {
		t.Fatal("no controller once the wait for the mode's acknowledgement ran out")
	}
}
