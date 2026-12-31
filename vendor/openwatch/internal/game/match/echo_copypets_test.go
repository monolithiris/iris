// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
)

// madePet is the made entity of the definition whose master is the player, standing or dying, nil when there is none.
func madePet(x *s73Scene, definition uint64) *entities.Entity {
	for _, e := range x.madeAll() {
		if e.Definition == definition && e.Master == x.me.entity {
			return e
		}
	}
	return nil
}

// Catches: the pets of Echo's Duplicate copy going in the frame they are made (issue 243). A pet of the copy takes the
// copy's hero (the copied one), and the swap rule (entities.Set.swapped) compared it with Echo's own hero: "its master
// changed hero". The copy of Zarya made her Particle Barrier 0x13F4 and lost it at once (in game, 7 ms after the make);
// a real Zarya's lives its 2 s. The rule itself: entities TestThePetsOfABodyItsMasterControlsAreNoSwap.
func TestEchosCopyOfZaryaKeepsItsBarrier(t *testing.T) {
	t.Parallel()
	log := &me5Log{}
	x := s76New(t, "Zarya", func(d *Deps) { d.Log = log })
	s76Ult(x)
	s76Copy(t, x, "Zarya")
	// On the bench the copy's Shift makes nothing 1.6 s after the ultimate and works about 5.6 s after it. Why is not
	// known (out of scope here), so the press waits 4 s more.
	x.idle(4)
	var made *entities.Entity
	for frame := 0; frame < 12 && made == nil; frame++ {
		in := input{}
		if frame == 0 {
			in.buttons = btnShift
		}
		x.play(0.016, in)
		made = madePet(x, guidname.EntityParticleBarrier)
	}
	if made == nil {
		// a barrier taken away in the frame of its make is in the log only
		log.mu.Lock()
		defer log.mu.Unlock()
		for _, l := range log.lines {
			if strings.Contains(l, fmt.Sprintf("made entity %04X (", guidname.EntityParticleBarrier&0xFFFF)) && strings.Contains(l, " went: ") {
				t.Fatalf("the copy's Particle Barrier went in the frame it was made: %s", l)
			}
		}
		t.Fatal("the copy's Shift made no Particle Barrier within 0.2 s of the press")
	}
	x.idle(1)
	if made.Died() || madePet(x, guidname.EntityParticleBarrier) != made {
		t.Fatal("the copy's Particle Barrier went within 1 s of the press (a real Zarya's lives 2 s)")
	}
	for vi, v := range x.views[1:] {
		if e := v.Entity(made.ID); e == nil || !e.Created {
			t.Errorf("the %s's client has no Particle Barrier %08X", [...]string{"ally", "enemy"}[vi], made.ID)
		}
	}
}
