// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
)

// The loader keeps every field of every component of a definition (graphmap componentFields), not only the class names:
// every hero body has the fields of its health and mover components, and an entity definition with a component map has
// fields for each class it lists.
func TestEveryDefinitionKeepsItsComponentFields(t *testing.T) {
	t.Parallel()
	s := gamedatatest.Graphs(t)
	bodies, withHealth := 0, 0
	for _, b := range s.Bodies() {
		if b.NPC {
			continue
		}
		bodies++
		if b.ComponentFields["STUHealthComponent"] != nil && b.ComponentFields["STUCharacterMoverComponent"] != nil {
			withHealth++
		}
	}
	if bodies == 0 || withHealth != bodies {
		t.Errorf("%d of %d hero bodies keep their health and mover component fields", withHealth, bodies)
	}
	for guid, e := range s.Entities() {
		for _, class := range e.Components {
			if e.ComponentFields[class] == nil {
				t.Fatalf("entity %016X lists component %s but keeps none of its fields", guid, class)
			}
		}
	}
	if testing.Verbose() {
		for _, guid := range []uint64{guidname.EntityMech, guidname.EntityDragonstrike} {
			raw, _ := json.Marshal(s.Entities()[guid].ComponentFields)
			t.Logf("%016X %s", guid, raw)
		}
		for _, b := range s.Bodies() {
			if b.Name == "D.Va" || b.Name == "Tracer" {
				raw, _ := json.Marshal(map[string]any{"health": b.ComponentFields["STUHealthComponent"], "pet": b.ComponentFields["STUPetComponent"], "def": b.ComponentFields["STUEntityDefinition"]})
				t.Logf("%s %s", b.Name, raw)
			}
		}
	}
}
