// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"sort"
	"testing"

	"openwatch/internal/game/world"
)

// createDeclaredAudit lists each create a viewer was sent that names a component whose class its definition does not hold.
// The stock client builds the entity's component mask from the definition and reads the create's update body with the same
// reader as an update, which refuses a clear bit with 0x40134:
// the RIP-Tire create's hero component 123 (rt1) and the Numbani mode entity's 114 on 003:F4A (nb1, live 2026-10-29 21:03).
// Only indices with a known STU class (stuClassOf) are judged; a create with no definition (a placeable) is skipped.
func createDeclaredAudit(a *bench, p *Player) (out []string) {
	seen := map[string]bool{}
	for _, u := range a.boxes[p].entities {
		if u.Op != world.OpCreate || u.Build == nil {
			continue
		}
		r, err := u.Build(0)
		if err != nil || r == nil || r.Definition == 0 {
			continue
		}
		def, known := a.m.deps.Graphs.Definition(r.Definition)
		for _, k := range r.Declared {
			class, ok := stuClassOf[k]
			if !ok || !known || def.Has(class) {
				continue
			}
			line := fmt.Sprintf("create of %08X names component %d (%s), definition %016X does not hold it", u.Entity, k, class, r.Definition)
			if !seen[line] {
				seen[line] = true
				out = append(out, line)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Catches: the mode entity created from the map's +0xF0 definition (003:F4A on Numbani, 003:12E0 on Lijiang) with component
// 114, which that definition does not hold: the stock client refused the create and left at match load on Numbani
// (live 2026-10-29 21:03:34, dll-game1-20261029-205748.log:188). King's Row (no +0xF0) uses guidname.EntityGameMode and never did.
func TestEveryModeEntityCreateNamesOnlyComponentsItsDefinitionHolds(t *testing.T) {
	t.Parallel()
	for _, c := range modeEntityCases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.run(3)
		if !a.m.modeFromGraph() {
			t.Fatalf("%s: the mode's graph does not run", c.name)
		}
		modeCreates := 0
		for _, u := range a.boxes[p].entities {
			if u.Op == world.OpCreate && u.Entity == GameModeEntity {
				modeCreates++
				r, err := u.Build(0)
				if err != nil {
					t.Fatalf("%s: mode create: %v", c.name, err)
				}
				t.Logf("%s: mode entity create names %#x, components %v (server runs %#x)", c.name, r.Definition, r.Declared, a.m.modeDefinition())
			}
		}
		if modeCreates != 1 {
			t.Errorf("%s: %d creates of the mode entity, want 1", c.name, modeCreates)
		}
		if found := createDeclaredAudit(a, p); len(found) > 0 {
			t.Errorf("%s: %d creates name components their definition does not hold:\n%v", c.name, len(found), found)
		}
	}
}
