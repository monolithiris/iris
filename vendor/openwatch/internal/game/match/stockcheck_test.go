// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
)

// Catches: a create the stock client's create reader refuses, which makes the client leave the game (package
// stockcheck; Moira's Fade voice pet 0x1ED3 with a movement block, 2026-10-28). On the practice range and on King's Row six
// heroes press each fire and ability bit in turn; every create the match queues goes through the bench's stock check
// (testBox.stock), which fails the test on a refusal.
func TestNoCreateTheStockReaderRefusesOnPracticeAndKingsRow(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	heroes := []string{"Moira", "Tracer", "Winston", "Reinhardt", "Mei", "Symmetra"}
	for _, m := range []struct {
		name          string
		mapGUID, mode uint64
	}{{"practice", 0, 0}, {"King's Row", guidname.MapKingsRow, guidname.ModeEscort}} {
		game := practice([2]int{1, 0})
		if m.mapGUID != 0 {
			game.MapGUID, game.ModeGUID = m.mapGUID, m.mode
			game.Placeables = nil // the range's entered placeables (0x88...) are no King's Row entities: the placeable check refuses them
		}
		library := floorLibrary(t, game)
		for _, name := range heroes {
			var guid uint64
			for _, h := range deps.Spawnable.All() {
				if h.Name == name {
					guid = h.GUID
				}
			}
			if guid == 0 {
				t.Fatalf("no hero %s", name)
			}
			s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
			p := s.a.join(1, "A", 0)
			s.order = append(s.order, p)
			s.a.spawn(p)
			s.a.pick(p, guid)
			drive := ackedDrive(s, p)
			drive(3, nil)
			creates := len(s.a.boxes[p].entities)
			for _, b := range []int{0x08, 0x10, 0x01, 0x02, 0x20, 0x40} {
				for i := 0; i < 60; i++ {
					in := input{pitch: -2000}
					if i < 3 {
						in.buttons = b
					}
					drive(0.016, &in)
				}
			}
			t.Logf("%s on %s: %d entity updates checked", name, m.name, len(s.a.boxes[p].entities)-creates)
		}
	}
}
