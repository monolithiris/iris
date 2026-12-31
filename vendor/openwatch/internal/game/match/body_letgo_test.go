// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"runtime"
	"testing"
	"weak"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// A body's script is big and holds the body's whole world, so a match that keeps the script of every hero a player has left grows for
// as long as it lasts. Past the reels' window nothing the match holds keeps a body that is gone.
func TestTheScriptOfAGoneBodyIsLetGo(t *testing.T) {
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	game, ok := testDeps(t).Maps.Find(ecopointMap, eliminationMode, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Elimination data")
	}
	a := newBenchWith(t, game, nil)
	player, foe := a.join(1, "A", 0), a.join(2, "B", 1)
	a.spawn(player)
	a.spawn(foe)
	a.pick(player, chargeHero)
	a.pick(foe, chargeHero)
	for sec := 0; sec < 60 && player.bodyScript == nil; sec++ {
		a.run(1)
	}
	var gone []weak.Pointer[driver.BodyScript]
	for i := range 6 {
		if player.bodyScript == nil {
			t.Fatalf("no script on body %d", i)
		}
		gone = append(gone, weak.Make(player.bodyScript))
		a.m.SwitchHero(player, []uint64{strikeHero, chargeHero}[i%2])
		a.run(1)
	}
	for range reelKeep + 2*62 {
		a.step()
	}
	for _, box := range a.boxes {
		box.entities = nil // the bench's own record of what was sent holds the creates
	}
	runtime.GC()
	for i, w := range gone {
		if w.Value() != nil {
			t.Errorf("the script of body %d of %d is still held", i, len(gone))
		}
	}
	for _, script := range a.m.modePlay.scripts {
		if script.Retired() {
			t.Error("the mode's list keeps a retired script")
		}
	}
	runtime.KeepAlive(a)
}
