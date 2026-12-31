// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// relHost knows body 9: its filter word, a bot (component 92), hidden from entity 4 only.
type relHost struct{ Host }

func (relHost) RelationFacts(_, entity uint32) (driver.EntityFacts, bool) {
	if entity == 9 {
		return driver.EntityFacts{Word: 0x800000, Bot: true}, true
	}
	return driver.EntityFacts{}, false
}

func (relHost) HiddenFrom(a, b uint32) (bool, bool) { return a == 9 && b == 4, a == 9 }

func censusWorld() *entityWorld {
	turret := &Entity{ID: 7, Record: graph.Entity{Components: []string{petClass}}}
	set := &Set{cfg: Config{Host: relHost{}}, byID: map[uint32]*Entity{7: turret}}
	return &entityWorld{set: set, entity: turret}
}

// Catches (nl1, tt13 census item 4): a made entity's filter and team evaluators knew only made entities' words, so the
// sentry's 157F n73 (STUConfigVarGetEntityPassesFilter of a body) had no answer. The host's facts give a body's word.
func TestAMadeEntityFiltersABodyByTheHostsWord(t *testing.T) {
	t.Parallel()
	if word, ok := censusWorld().entities().Word(9); !ok || word != 0x800000 {
		t.Errorf("the body's word = %#x %v, want 0x800000 known", word, ok)
	}
}

// Catches (nl1, tt13 census item 2): STUConfigVarIsEntityAIBot of a made entity or a body was unanswered:
// the turret's 1689 n24/n27 range read null. A made entity without the AI component is false, a bot body the host's fact.
func TestAMadeEntityAnswersTheAIComponentQuestion(t *testing.T) {
	t.Parallel()
	w := censusWorld()
	if v, known := w.Fact(aiComponentClass, 7, nil, nil); !known || v != false {
		t.Errorf("the turret's component 92 = %v %v, want false known", v, known)
	}
	if v, known := w.Fact(aiComponentClass, 9, nil, nil); !known || v != true {
		t.Errorf("the bot body's component 92 = %v %v, want true known", v, known)
	}
}

// Catches (nl1, tt13 census item 5): STUConfigVarIsEntityInvisible in a made entity's graph (the sentry's 0191 n34) was unanswered. A made
// entity is hidden from no one; a body is what the host says.
func TestAMadeEntityAnswersHiddenFrom(t *testing.T) {
	t.Parallel()
	w := censusWorld()
	for _, c := range []struct {
		a, b uint32
		want expr.Value
	}{{7, 4, false}, {9, 4, true}, {9, 5, false}, {8, 4, false}, {0, 4, false}} {
		if got := w.hiddenFrom(c.a, c.b); got != c.want {
			t.Errorf("%d hidden from %d = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// Catches: STUConfigVarDoesEntityHaveCharacterMoverComponent of a made entity other than whether the client builds its definition with
// the character mover component (clientcomp.Created).
func TestAMadeEntityAnswersTheCharacterMoverComponent(t *testing.T) {
	t.Parallel()
	w := censusWorld()
	w.set.byID[8] = &Entity{ID: 8, Record: graph.Entity{Components: []string{"STUCharacterMoverComponent"}}}
	for _, c := range []struct {
		entity uint32
		want   bool
	}{{7, false}, {8, true}} {
		if v, known := w.Fact(expr.CharacterMoverClass, c.entity, nil, nil); !known || v != c.want {
			t.Errorf("entity %d: %v %v, want %v known", c.entity, v, known, c.want)
		}
	}
}
