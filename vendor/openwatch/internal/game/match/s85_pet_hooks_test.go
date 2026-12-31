// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/mover"
)

// s85: the hooks of a body statescript's kit act on the body the script runs on, as the client runs a graph on its own entity
// (the movement action hangs on its entity's mover; the concealment is its entity's word; the mover parent
// asks the entity named). A body pet's script (Echo's copy, D.Va's mech) is wired with its master's reach, and the hooks that
// were bound to the master (wireKitMoves, wireWorld, the filter word) acted on the master's parked body instead.

// s85Entry is a movement action's entry with an id no graph gives.
var s85Entry = mover.VelocityEntry{ID: [4]int{0x5885, 1, 0, 0}, Op: mover.OpAdd}

// s85Hung reports whether the mover holds s85Entry.
func s85Hung(mv *mover.Mover) bool {
	for _, e := range mv.Pushes() {
		if e.ID[0] == s85Entry.ID[0] && e.ID[1] == s85Entry.ID[1] {
			return true
		}
	}
	return false
}

// s85CheckPet checks the hooks of the driven pet's script and of the player's own parked body's.
func s85CheckPet(t *testing.T, m *Match, p *Player, what string) {
	t.Helper()
	d := p.driven()
	if d == nil || d.script == nil {
		t.Fatalf("%s: no driven pet with a statescript", what)
	}
	// its filter word is the one its create says (BodyWord), not the master's own body's (player kind)
	if want := (madeHost{m}).BodyWord(d.pet) &^ (concealBit | concealAllBit); d.script.World.Filter != want {
		t.Errorf("%s: the pet's script holds filter word %#x, its create says %#x", what, d.script.World.Filter, want)
	}
	// the mover parent of the pet is its own mover's
	if d.script.World.MoveParent == nil {
		t.Fatalf("%s: the pet's script has no mover parent", what)
	}
	if _, known := d.script.World.MoveParent(d.pet.ID); !known {
		t.Errorf("%s: the mover parent of the pet %08X is not answered", what, d.pet.ID)
	}
	// a movement action of the parked body's own script (a launch, outside the command) hangs on the parked body, not the pet
	p.bodyScript.World.Pushes([]mover.VelocityEntry{s85Entry})
	if s85Hung(d.mover) {
		t.Errorf("%s: the parked body's movement action hung on the pet's mover", what)
	}
	if !s85Hung(p.mover) {
		t.Errorf("%s: the parked body's movement action is not on its own mover", what)
	}
}

// Catches: the copy's stealth (Sombra's, Shift) hiding Echo's parked body instead of the copy (wireKitMoves bound World.Concealed to
// the master); its filter word with the master's player kind; its mover parent unanswered (bodyOwner knew players' bodies only);
// a movement action of Echo's own parked script hung on the copy she drives (hangLaunchedPushes takes the steered mover).
func TestS85EchoCopyHooksActOnTheCopy(t *testing.T) {
	t.Parallel()
	x := s76New(t, "Sombra")
	s76Ult(x)
	s76Copy(t, x, "Sombra")
	x.idle(0.4)
	s85CheckPet(t, x.a.m, x.me, "Echo's copy of Sombra")
	d := x.me.driven()
	own, copyWas := x.me.concealBits(), d.pet.ConcealBits() // her own graph hides her parked body from all (bit 9) while she copies
	yaw, pitch := x.aim(x.foe)
	x.play(0.05, input{buttons: btnShift, yaw: yaw, pitch: pitch})
	x.play(1.0, input{yaw: yaw, pitch: pitch})
	if x.me.driven() == nil || x.me.driven().pet != d.pet {
		t.Fatal("Echo no longer drives the copy after its stealth")
	}
	if bits := d.pet.ConcealBits(); bits&concealBit == 0 {
		t.Errorf("the copy's stealth left the copy's word unconcealed (bits %#x, before %#x)", bits, copyWas)
	}
	if bits := x.me.concealBits(); bits != own {
		t.Errorf("the copy's stealth changed Echo's own parked body's concealment (bits %#x, before %#x)", bits, own)
	}
}

// Catches: the same hooks on D.Va's mech, the pet her controls drive while the pilot (her own body) rides parked in it.
func TestS85DVaMechHooksActOnTheMech(t *testing.T) {
	t.Parallel()
	s, a, _ := mechVersus(t, heroGUID(t, testDeps(t), "Soldier: 76"))
	s85CheckPet(t, s.a.m, a, "D.Va's mech")
}
