// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Catches: a whole graph (section 0) that takes an entry numbered by a per-target section (the client's Machine::takes_entry
// takes only the entries numbered like the instance), and a section child that takes the graph's unnumbered entries.
func TestASectionInstanceTakesOnlyTheEntriesOfItsNumber(t *testing.T) {
	t.Parallel()
	plain := &graph.Node{Fields: data.Object{SectionField: json.Number("0")}}
	numbered := &graph.Node{Fields: data.Object{SectionField: json.Number("12")}}
	whole, child := &Instance{}, &Instance{Section: 12}
	if !whole.takesEntry(plain) || whole.takesEntry(numbered) {
		t.Fatalf("whole graph: plain %v numbered %v, want true false", whole.takesEntry(plain), whole.takesEntry(numbered))
	}
	if child.takesEntry(plain) || !child.takesEntry(numbered) {
		t.Fatalf("section 12: plain %v numbered %v, want false true", child.takesEntry(plain), child.takesEntry(numbered))
	}
}

// Catches: a section child made on another entity's component for a player's entity (the server runs his entity's statescript
// on his body when no controller graph runs) that reads its component's entity as GetOwner: the Practice Range computer's
// gallery then relayed its pick to STUConfigVarGetPrimaryAndCurrentPossessedEntities of the body, which lists nothing, and the re-pick stopped.
func TestASectionChildMadeForAnotherEntityHasItAsOwner(t *testing.T) {
	t.Parallel()
	comp := &Component{Entity: 0x101}
	own, made := &Instance{Comp: comp, Section: 12}, &Instance{Comp: comp, Section: 126, For: 0x100}
	if v := own.Context(nil).Owner(); v != (expr.Entity{ID: 0x101}) {
		t.Fatalf("a child of the component's own entity has owner %v, want 101", v)
	}
	if v := made.Context(nil).Owner(); v != (expr.Entity{ID: 0x100}) {
		t.Fatalf("a child made for entity 100 on 101's component has owner %v, want 100", v)
	}
}
