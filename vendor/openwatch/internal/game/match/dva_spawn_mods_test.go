// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/world"
)

// Catches: D.Va's pilot stepped with her riding branch's movement mods (character collision 0, gravity 0: 0x26A) from her
// first frame, while her client, which has none of her statescript before it applied a chunk with her owner frames, stepped
// her standing with gravity 1.75 and met the mech she stands in (live 2026-11-15, run 20261115-013133-dvsp: 3-5 move rows a
// spawn, client 01020000 with +0x18 1.75 against server 01000008 with +0x18 0 and the air ticks counting). The client's round
// trip is 4 ticks here, so the hand-over spans several frames.
func TestDVasPilotTakesNoMovementModsBeforeHerClientHasHerStatescript(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = floorLibrary(t, practice([2]int{1, 1}))
	})
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	// her first owner frame goes a command after her full frame, before either is acknowledged (driver.BodyScript.Frames): the window
	// in which her client has her body and none of its states is a frame at most; with that frame's datagram lost it is a round trip
	lost := false
	a.ackDelay(p, 4, func(u *world.EntityUpdate) bool {
		if !lost && p.bodyScript != nil && u.Entity == p.body && u.Chunk != nil && u.ChunkFirst > 0 {
			lost = true
			return true
		}
		return false
	})
	a.pick(p, dva)
	before, after, had := 0, 0, false
	for i := 0; i < 60 && after == 0; i++ {
		a.step()
		if p.mover == nil || p.bodyScript == nil || p.bodyScript.Stream == nil {
			continue
		}
		mods := 0 // the mods the mover takes from the next frame on
		for _, m := range p.mover.ActiveMods() {
			if !m.HasEnd {
				mods++
			}
		}
		hasBody := had // the acknowledgement is taken after the tick's commands: the next command is the first that knows it
		had = p.bodyScript.CreateArrived()
		if hasBody && p.bodyScript.Stream.Confirmed() == 0 { // her client has her body, none of its states (no owner chunk yet)
			before++
			if mods != 0 {
				t.Fatalf("tick %d: the pilot's mover has %d statescript mods (collision %v, gravity %.2f) while her client had her body and no chunk of her statescript",
					a.tick, mods, p.mover.Values().CharacterCollision, p.mover.GravityScale())
			}
		} else if p.bodyScript.Stream.Confirmed() != 0 && mods != 0 && p.mover.Values().CharacterCollision == 0 {
			after++
		}
	}
	if before == 0 || after == 0 {
		t.Fatalf("%d frames before her client had her statescript, mods on after it: %v", before, after != 0)
	}
}

// Catches: the server's pilot met nothing in the frames her client stepped her against her new mech, of which it had the
// create and no record yet (petObstacles left out a body with no record): her client touched it (0x20000, +0x24 the mech,
// pushed 1/64 m a frame) and the server's did not (live 2026-11-15, run 20261115-014142, frame 6460).
func TestDVasPilotMeetsHerNewMechBeforeAnyRecordOfIt(t *testing.T) {
	t.Parallel()
	dva := heroGUID(t, testDeps(t), "D.Va")
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = floorLibrary(t, practice([2]int{1, 1}))
	})
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.ackDelay(p, 2, nil)
	a.pick(p, dva)
	for i := 0; i < 30; i++ {
		a.step()
		if p.mover != nil && p.mover.Flags()&mover.Touching != 0 && p.mover.Values().CharacterCollision != 0 {
			return
		}
	}
	t.Fatal("the pilot, her collision on, never met the mech she stands in before her client had her statescript")
}
