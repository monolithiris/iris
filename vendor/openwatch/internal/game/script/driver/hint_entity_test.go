// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches: STUConfigVarGetHintPoints (the role ai.config.hint_entity; the client has only its descriptor, no evaluator, so the server's
// answer is the role's) not giving the entity of the map's hint point its identifier names, or giving anything but the
// invalid entity for an identifier the map has no hint point of; and answered in a world the match gave no hint points.
func TestTheHintEntityIsTheHintPointAnIdentifierNames(t *testing.T) {
	t.Parallel()
	names := scripttest.Names().AI()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	inst := fx4Instance(t, w, 7)
	cfg := func(id string) expr.Config {
		key := map[string]any{"$": "STUConfigVarIdentifier", "m_identifier": id}
		return expr.Config{"$": names.HintEntity, names.HintIdentifier: key}
	}
	if got := w.Native(cfg("0x0D8000000000A1C7"), inst); got == (expr.Entity{ID: 0xC0200001}) {
		t.Fatalf("answered with no hint points: %#v", got)
	}
	w.AI.Hint = func(id uint64) (uint32, bool) {
		if id == guidname.IdentifierAbilityTimerRingOpacity {
			return 0xC0200001, true
		}
		return 0, false
	}
	if got := w.Native(cfg("0x0D8000000000A1C7"), inst); got != (expr.Entity{ID: 0xC0200001}) {
		t.Errorf("a held hint point: %#v, want its entity", got)
	}
	if got := w.Native(cfg("0x0D8000000000A1C8"), inst); got != (expr.Entity{}) {
		t.Errorf("an identifier with no hint point: %#v, want the invalid entity", got)
	}
}
