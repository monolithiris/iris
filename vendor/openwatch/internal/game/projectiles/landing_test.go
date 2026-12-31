// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
)

// A volley's landing spec names the entity it leaves (m_entityDefinition) and the graph that entity runs (m_playScriptOnSpawnedEntity's graph
// literal, as the venom mine's 0x56 n1: definition 0xAE and script 0x57); a spec with no graph runs none and a volley with no
// spec leaves nothing.
func TestALandingSpecNamesItsEntityAndItsScript(t *testing.T) {
	t.Parallel()
	spec := func(script string) string {
		return `, "m_projectileSpawn": {"$": "STUStatescriptWeaponProjectileSpawn", "m_entityDefinition": {"$": "STUConfigVarEntityDefinition", "m_jitPtr": 0, ` +
			`"m_entityDef": "0x04000000000000AE"}, "m_playScriptOnSpawnedEntity": {"$": "STUConfigVarStatescriptGraph", "m_jitPtr": 0, "m_graph": ` + script + `}}`
	}
	l, ok := LandingOf(volleyState(t, spec(`"0x0580000000000057"`)))
	if !ok || l.Definition != guidname.EntityVenomMine || l.Script != 0x57 {
		t.Fatalf("the landing reads %+v %v, want 04000000000000AE running 0057", l, ok)
	}
	if l, ok = LandingOf(volleyState(t, spec("null"))); !ok || l.Script != graph.NoGraph {
		t.Fatalf("a landing with no graph reads %+v %v, want none run", l, ok)
	}
	if _, ok = LandingOf(volleyState(t, "")); ok {
		t.Fatal("a volley with no landing spec leaves an entity")
	}
}

// A landing spec's m_clobberOldestPet is the maker's keep rule for the entity it leaves: false keeps the oldest at the keep
// limit; true and absent let it go. Catches: the spec's field unread.
func TestALandingSpecSaysWhetherTheOldestPetGoes(t *testing.T) {
	t.Parallel()
	spec := func(clobber string) string {
		return `, "m_projectileSpawn": {"$": "STUStatescriptWeaponProjectileSpawn", "m_entityDefinition": {"$": "STUConfigVarEntityDefinition", "m_jitPtr": 0, ` +
			`"m_entityDef": "0x04000000000000AE"}` + clobber + `}`
	}
	for clobber, want := range map[string]bool{"0": true, "1": false} {
		if l, _ := LandingOf(volleyState(t, spec(`, "m_clobberOldestPet": {"$": "STUConfigVarBool", "m_jitPtr": 0, "m_value": `+clobber+`}`))); l.NoClobber != want {
			t.Errorf("a spec with m_clobberOldestPet %s: NoClobber %v", clobber, l.NoClobber)
		}
	}
	if l, _ := LandingOf(volleyState(t, spec(""))); l.NoClobber {
		t.Error("a spec without m_clobberOldestPet keeps the oldest")
	}
}
