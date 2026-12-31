// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"testing"

	"openwatch/internal/game/guidname"
)

func TestTheReferenceCheckRefusesUnknownAssetsWrongTypesAndEntitiesTheClientLacks(t *testing.T) {
	t.Parallel()
	const hero, otherHero, skin, identifier = guidname.HeroReaper, 0x02E0000000000099, 0x0BB0000000000010, guidname.IdentifierAssaultCase1ED3
	held := map[uint64]bool{hero: true, skin: true}
	r := NewRefs(func(g uint64) bool { return held[g] })
	r.Files = FileTypes([]uint64{hero, skin})
	r.Created(0x80000010)
	r.Created(0x80000011)
	r.Destroyed(0x80000011)

	r.Components("ok", map[int]map[int]any{75: {0: uint64(hero)}, 44: {0: uint64(0x80000010), 1: uint64(0), 2: uint64(0xFFFFFFFF)}, 26: {0: uint64(65536)}})
	r.Asset("var 1", "ok", identifier) // a type with no assets: an identifier the client never resolves
	if len(r.Violations) != 0 {
		t.Fatalf("held references refused: %v", r.Violations)
	}

	r.Components("bad", map[int]map[int]any{75: {0: uint64(otherHero)}}) // not in the install
	r.Components("bad", map[int]map[int]any{75: {0: uint64(skin)}})      // another type than the field carried
	r.Components("bad", map[int]map[int]any{44: {0: uint64(0x80000011), 1: uint64(0x80000099)}})
	want := map[string]bool{"asset": true, "asset_type": true, "entity_gone": true, "entity": true}
	for _, v := range r.Violations {
		delete(want, v.Type)
	}
	if len(r.Violations) != 4 || len(want) != 0 {
		t.Fatalf("violations %v, missing %v", r.Violations, want)
	}
}
