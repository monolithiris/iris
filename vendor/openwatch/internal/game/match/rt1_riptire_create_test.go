// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// Catches: a body pet's create naming the hero component (123) its definition lacks. Junkrat's RIP-Tire 003:039C has a
// character mover and a first-person component (a body pet since fx12) but no STUCharacterBodyComponent; madeHost.BodyCreate added 123
// to every body pet's create, and the stock create reader passed the create's body to the update body reader
// , which found 123's bit clear in the entity's component mask and refused with 0x40134 (logged by,
// ): the client crashed when the tire was made (w86, 2026-10-29 17:04:28). An NPC body carries none either, whether
// or not its definition holds STUCharacterBodyComponent (twelve of the install's NPC bodies do: 0x020F, 0x1775 and the Archives units):
// the expectation that such a body keeps 123 is refuted live, a Retribution run drew none of its units while their creates
// carried 123 (TestARetributionUnitsBodyCarriesNoHeroComponent), and petBodyComponents leaves it to the playable bodies.
func TestABodyPetsCreateCarriesTheHeroComponentOnlyWhenItsDefinitionHoldsIt(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	m := &Match{deps: deps}
	var tire uint64
	kept, dropped := 0, 0
	for guid, body := range deps.Graphs.Bodies() {
		def, ok := deps.Graphs.Definition(guid)
		if !ok || !body.NPC {
			continue
		}
		if uint32(guid) == 0x039C {
			tire = guid
		}
		has123 := false
		for _, c := range m.petBodyComponents(guid, 0, 1) {
			if c.Index == 123 {
				has123 = true
			}
		}
		if has123 {
			t.Errorf("NPC body %016X: create carries 123, its definition holds %s = %v", guid, heroClass, def.Has(heroClass))
		}
		if has123 {
			kept++
		} else {
			dropped++
		}
	}
	t.Logf("NPC bodies: %d keep the hero component, %d carry none", kept, dropped)
	if tire == 0 {
		t.Fatal("RIP-Tire 039C is no body in the store (fx12)")
	}
	for _, c := range m.petBodyComponents(tire, 0, 1) {
		if c.Index == 123 {
			t.Errorf("the tire's create carries the hero component 123, which the client never builds it with (0x40134)")
		}
	}
}
