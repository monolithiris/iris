// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/commands"
	"testing"

	"openwatch/internal/game/correction"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// While a player's controls drive a pet (D.Va in her mech), their own body is no longer the client's to predict: component
// 44's slot 0 leaving it makes the stock client reset its movement-state ring as a remote body's (
// ), so the server sends its movement records, as another player's body's. Without them D.Va's pilot, attached to
// the mech, stood on her owner's client at the spawn point. Headless D.Va spawn on the Practice Range: once the mech is
// driven and has walked, the RemoteMovements to her own client carry the pilot body, at the place the server holds it on
// the mech (its Attach), not at the spawn.
func TestADrivenPetsOwnerGetsTheParkedBodysMovement(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 0}), nil)
	dva := heroGUID(t, a.m.deps, "D.Va")
	p := a.join(1, "blue", 0)
	acked := 0
	var last *world.EntityUpdate // the newest record of the parked body the client was sent
	a.onTick = func() {          // the client acknowledges every create and frame, and is sent the tick's movement records
		box := a.boxes[p]
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
		for _, u := range a.m.RemoteMovements(p) {
			if u.Entity == p.body && u.Movement != nil {
				last = u
			}
		}
	}
	a.spawn(p)
	a.pick(p, dva)
	for i := 0; i < 30*62 && (!p.hasBody || p.hero.GUID != dva || p.driven() == nil); i++ {
		a.step()
	}
	if p.driven() == nil {
		t.Fatalf("D.Va's controls drive no pet (body %v hero %X)", p.hasBody, p.hero.GUID)
	}
	start := p.mover.Position
	pet := p.driven().mover
	for i := 0; i < 90; i++ { // the mech walks forward; the client sends a command every tick
		pet.Relocate([3]float64{pet.Position[0] + 0.05, pet.Position[1], pet.Position[2]})
		a.now += 0.016
		a.tick++
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick), Subframe: commands.NoSubframe}})
		a.m.Update(a.now, a.tick, a.every)
		a.onTick()
	}
	place, _, _, parent, ok := a.m.attachment(p.bodyScript.Comp)
	t.Logf("attachments %+v; held at %v by %08X %v; pet %08X", nodes.ActiveAttachments(p.bodyScript.Comp), place, parent, ok, p.driven().pet.ID)
	var got []float64
	if u := last; u != nil {
		got = []float64{float64(u.Movement.Position[0]), float64(u.Movement.Position[1]), float64(u.Movement.Position[2])}
		if u.Movement.Frame == nil || *u.Movement.Frame != a.tick {
			t.Errorf("the parked body's record is of frame %v, want the newest command frame %d (a frame the client ran)", u.Movement.Frame, a.tick)
		}
	}
	if got == nil {
		t.Fatalf("no movement record of the parked pilot body %08X to its own client while it drives the pet", p.body)
	}
	moved := math.Hypot(got[0]-start[0], got[2]-start[2])
	held := math.Hypot(got[0]-pet.Position[0], got[2]-pet.Position[2])
	t.Logf("pilot record %v, start %v, mech %v (moved %.2f m, %.2f m from the mech)", got, start, pet.Position, moved, held)
	if held > 1 {
		t.Errorf("the pilot's record is %.2f m from the mech it is attached to", held)
	}
	p.giveBack()
	// control back ((body, player) leaves the ring as the records left it): a correction of the body is of a later
	// command, never of its history from before the drive, which is not above the parked records' newest frame
	if s, ok := correction.SnapshotFor(p.mover, a.tick); ok && last != nil && s.Frame <= *last.Movement.Frame {
		t.Errorf("after the drive the body's correction is of frame %d, not above the parked records' newest %d", s.Frame, *last.Movement.Frame)
	}
	for _, u := range a.m.RemoteMovements(p) {
		if u.Entity == p.body && u.Movement != nil && p.driven() == nil {
			t.Errorf("a movement record of the player's own body while it drives no pet (its client predicts it)")
		}
	}
}
