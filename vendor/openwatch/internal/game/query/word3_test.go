// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches (p110_word3): a made entity whose word has no team bit took its owner's team (Facts.Team) for Entity_IsHostile, so a
// teammate's teamless shot was the searcher's ally. The client's team reads component 26, which every entity the server
// creates has (clientcomp.Created: the create reader adds 22, so 26), and asks the owner only without one: the shot is of no
// team, of another root than the searcher, so hostile, and a search for enemies of any kind takes it.
func TestATeammatesTeamlessShotIsNoAlly(t *testing.T) {
	t.Parallel()
	const ally, allyShot = 0x300, 0x301
	w := &tableWorld{
		facts: map[uint32]Facts{
			searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true, Word: team0Bit | bodyKinds},
			ally:     {Entity: ally, Position: [3]float64{1, 0, 3}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true, Word: team0Bit | bodyKinds},
			allyShot: {Entity: allyShot, Position: [3]float64{0, 1, 3}, Height: 0.2, Radius: 0.1, Team: 0, WordKnown: true},
		},
		masters:    map[uint32]uint32{allyShot: ally},
		candidates: []uint32{searcher, ally, allyShot},
	}
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	enemies := `{"m_posEntity": {"$": "STUConfigVarGetOwner"}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 1073741823, "m_requiresRelativeBitmask": 2}}`
	got := Search(w, searchObj(t, enemies), a)
	if !slices.Equal(got, []uint32{allyShot}) {
		t.Errorf("a search for enemies of any kind: %#x, want the teammate's teamless shot (no team on the client)", got)
	}
}
