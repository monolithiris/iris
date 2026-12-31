// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: the body's world not answering STUConfigVarGetEntityHeroName / STUConfigVarGetEntityName of a held entity carrying component 29 with the
// BattleTag the match sends there, or answering for an entity without one (gp3).
func TestBodyWorldNamesComponent29Carriers(t *testing.T) {
	tag := "Player#1234"
	w := &BodyWorld{body: 0x10, FilterFacts: func(entity uint32) (EntityFacts, bool) {
		switch entity {
		case 0x20:
			return EntityFacts{Player: true, Name: &tag}, true
		case 0x30:
			return EntityFacts{}, true
		}
		return EntityFacts{}, false
	}}
	// STUConfigVarGetEntityName is the client's name builder, which cuts a component 29 name at its '#'
	want := map[string]string{expr.EntityPlayerNameClass: tag, expr.EntityNameClass: "Player"}
	for _, class := range []string{expr.EntityPlayerNameClass, expr.EntityNameClass} {
		if v, ok := w.Fact(class, 0x20, nil, nil); !ok || v != want[class] {
			t.Fatalf("%s of a player entity: %v %v", class, v, ok)
		}
		// the builder ends in the empty name for an entity no source names; the BattleTag var has no value there
		if v, ok := w.Fact(class, 0x30, nil, nil); ok && (class != expr.EntityNameClass || v != "") {
			t.Fatalf("%s of an entity without component 29: %v", class, v)
		}
		if v, ok := w.Fact(class, 0x40, nil, nil); ok {
			t.Fatalf("%s of an entity the match does not know: %v", class, v)
		}
	}
}
