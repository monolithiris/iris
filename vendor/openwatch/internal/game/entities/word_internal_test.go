// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// wordZeroHost knows entity 11, a made entity of the host's with no team and no kinds: its word is 0 (p110_word).
type wordZeroHost struct{ Host }

func (wordZeroHost) RelationFacts(_, entity uint32) (driver.EntityFacts, bool) {
	if entity == 11 {
		return driver.EntityFacts{}, true
	}
	return driver.EntityFacts{}, false
}

// Catches (p110_word, as p110_mm's WordKnown): a made entity's filter test took the host's word of 0 for an unknown one, so
// a filter whose masks need kind bits was left unsettled for a word-0 entity (a training bot's shot) the client refuses.
func TestAMadeEntityKnowsAHostWordOfZero(t *testing.T) {
	t.Parallel()
	turret := &Entity{ID: 7}
	w := &entityWorld{set: &Set{cfg: Config{Host: wordZeroHost{}}, byID: map[uint32]*Entity{7: turret}}, entity: turret}
	if word, ok := w.entities().Word(11); !ok || word != 0 {
		t.Errorf("the host's word-0 entity = %#x %v, want 0 known", word, ok)
	}
	if _, ok := w.entities().Word(12); ok {
		t.Errorf("an entity the host does not know has a word")
	}
}
