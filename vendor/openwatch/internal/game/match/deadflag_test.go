// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: a player's death that leaves the engine's dead flag (#0x1DE, entity.dead) unset when the mode's graph does not ask
// for the respawn (the Practice Range, any match without a mode body). The flag is the engine's own write at health 0 for every
// entity that dies (statescript_ids_174.json entity.dead); the shared death graph 0x1CB checks it right after the died message
// (n6), and 0x1C7 n14 and the hero script 0x15 n27 read it too, so without it every state behind them stays unreached.
func TestAPlayersDeathSetsTheDeadFlagWithoutTheModesRespawn(t *testing.T) {
	t.Parallel()
	for _, hero := range botHeroes {
		a := newBenchWith(t, practice([2]int{1, 1}), nil)
		p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
		a.spawn(p)
		a.spawn(q)
		a.pick(p, hero)
		a.pick(q, hero)
		for i := 0; i < 30*62 && !(p.hasBody && q.hasBody && p.hero.GUID == hero); i++ {
			a.step()
		}
		if !p.hasBody || p.bodyScript == nil {
			t.Fatalf("%X: no body with a script", hero)
		}
		// since s177c the Range's controller runs from its graph 0x13C1 (its respawn too): the flag is the engine's write either way
		a.run(1)
		if !a.m.combat.Kill(p, q) {
			t.Fatalf("%X: the kill did not kill", hero)
		}
		if v := p.bodyScript.Comp.EntityVar(0x1DE, false); v == nil || v.Value() != true {
			t.Errorf("%X: the dead player's flag: %v", hero, v)
		}
	}
}
