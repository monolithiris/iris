// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches (p110_word2): a made entity or a map point the client builds without component 97 passed a search with masks on the
// server; the client's filter test refuses it before its word (: kinds not 0x3FFFFFFF, no component 0x61, a mask
// set): the searcher's search for enemies admitted whatever their kinds (m_acceptRelativeBitmask 2) found the foe's ungated shot.
func TestASearchRefusesAnEntityWithoutComponent97(t *testing.T) {
	t.Parallel()
	w := wordWorld(false)
	f := w.facts[foeShot]
	f.Ungated = true
	w.facts[foeShot] = f
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	enemies := `{"m_posEntity": {"$": "STUConfigVarGetOwner"}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_acceptRelativeBitmask": 2}}`
	got := Search(w, searchObj(t, enemies), a)
	slices.Sort(got)
	if !slices.Equal(got, []uint32{foe, foePet}) {
		t.Errorf("a search for enemies whatever their kinds: %#x, want the foe and its pet, not its shot without component 97", got)
	}
}

// Keeps: a filter of any kind (0x3FFFFFFF) skips the gate.
func TestASearchOfAnyKindTakesAnEntityWithoutComponent97(t *testing.T) {
	t.Parallel()
	w := wordWorld(false)
	f := w.facts[foeShot]
	f.Ungated = true
	w.facts[foeShot] = f
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	enemies := `{"m_posEntity": {"$": "STUConfigVarGetOwner"}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 1073741823, "m_requiresRelativeBitmask": 2}}`
	got := Search(w, searchObj(t, enemies), a)
	slices.Sort(got)
	if !slices.Equal(got, []uint32{foe, foeShot, foePet}) {
		t.Errorf("a search for enemies of any kind: %#x, want the foe, its shot and its pet", got)
	}
}

// Catches (p110_word2): the words alone (runtime.PassesMasks) made a candidate of no team an enemy of every asker of a team, so
// the searcher's search for enemies admitted whatever their kinds found its own shot; Entity_IsHostile never takes
// one root's entities for enemies (driver.IsHostile).
func TestASearchDoesNotTakeItsOwnTeamlessShotForAnEnemy(t *testing.T) {
	t.Parallel()
	w := wordWorld(false)
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	enemies := `{"m_posEntity": {"$": "STUConfigVarGetOwner"}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_acceptRelativeBitmask": 2}}`
	if got := Search(w, searchObj(t, enemies), a); slices.Contains(got, shot) {
		t.Errorf("a search for enemies whatever their kinds: %#x, took the searcher's own shot", got)
	}
}
