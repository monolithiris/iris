// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// Catches: in a Deathmatch the confirm of the thrower's own copy of a Concussion Mine naming no owner group, so her client
// took it as another player's. Asserts: the create, then the group on it in a free-for-all; the create alone otherwise.
func TestTheOwnersCopyOfAThrownPetGetsTheOwnersGroupInAFreeForAll(t *testing.T) {
	t.Parallel()
	const master = uint32(0x41)
	copies := []uint32{0xA0000001}
	for _, c := range []struct {
		name       string
		word       uint64
		definition uint64
		want       bool
	}{
		{"Concussion Mine, Deathmatch", uint64(0x800000) << runtime.FreeForAllTeam, guidname.EntityConcussionMine, true},
		{"Concussion Mine, team match", 0x800000, guidname.EntityConcussionMine, false},
		// the Pulse Bomb is no pet: the client builds it without a group, so it gets none
		{"Pulse Bomb, Deathmatch", uint64(0x800000) << runtime.FreeForAllTeam, guidname.EntityPulseBomb, false},
	} {
		p := New(Config{Names: &expr.Names{}, Graphs: scripttest.Graphs(t)})
		p.cfg.PetMaster = func(Player) (uint64, uint32, bool) { return c.word, master, true }
		updates := p.confirmCreates(&Shot{Definition: c.definition}, copies)
		if len(updates) == 0 || updates[0].Entity != copies[0] || updates[0].Op != world.OpCreate {
			t.Fatalf("%s: records %v, want the create of %08X first", c.name, updates, copies[0])
		}
		if !c.want {
			if len(updates) != 1 {
				t.Errorf("%s: %d records, want the create alone", c.name, len(updates))
			}
			continue
		}
		if len(updates) != 2 || updates[1].Entity != copies[0] || updates[1].Op != world.OpUpdate {
			t.Fatalf("%s: records %v, want the create then one update of %08X", c.name, updates, copies[0])
		}
		rec, err := updates[1].Build(0)
		if err != nil {
			t.Fatal(err)
		}
		if got := rec.Declared; len(got) != 1 || got[0] != world.GroupComponent {
			t.Errorf("%s: the update declares %v, want the group alone", c.name, got)
		}
	}
}
