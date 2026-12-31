// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// Catches: a moored boat the clients stand on simulated as a physics ball. Rialto's canal boats 0x210C (seven on the Escort map)
// have STURigidBodyMoverComponent and also the carry marker and a mirrored idle animation whose model has a deck: the client's
// ground probe stands a hero on that deck and parents him to the boat (mapobjs.Table.Carries). The server took every rigid body for
// a 0.2 m ball of mass 1, so the deck was not there: a hero who stepped onto a boat fell through it into the canal on the server
// (the user, 2026-12-07: "the boat is fake rialto"), and a shot could knock the boat away.
func TestARialtoCanalBoatHasADeckToStandOn(t *testing.T) {
	a, p := modeMatch(t, guidname.MapRialto, guidname.ModeEscort, "Escort", nil)
	const boat = 0x040000000000210C
	w := a.m.collisionWorld()
	var at [3]float64
	n := 0
	for _, o := range a.m.statics.list {
		if o.Definition != boat {
			continue
		}
		n++
		if a.m.physProps[o.Entity()] != nil {
			t.Errorf("boat %08X is a physics ball", o.Entity())
		}
		g, ok := w.Ground(o.Position[0], o.Position[2], o.Position[1]+5, o.Position[1]-5, collision.Mover)
		if !ok || g.Y < o.Position[1] {
			t.Errorf("boat %08X at %.1f %.1f %.1f: no deck over its keel (ground %.2f %v)", o.Entity(), o.Position[0], o.Position[1], o.Position[2], g.Y, ok)
			continue
		}
		if o.Entity() == 0x80000219 {
			at = [3]float64{o.Position[0], g.Y + 0.05, o.Position[2]}
		}
	}
	if n != 7 {
		t.Fatalf("%d boats 0x210C on the map, want 7", n)
	}
	if at == ([3]float64{}) {
		t.Fatal("no deck on boat 80000219")
	}
	if err := a.m.Teleport(p, at); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	if y := p.mover.Position[1]; y < at[1]-0.3 {
		t.Errorf("a hero put on the deck at y %.2f is at y %.2f a second later: he fell through the boat", at[1], y)
	}
}
