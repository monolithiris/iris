// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

// p110_word: the searches whose candidates' words settle the kinds but whose relation the words do not (an asker of no team,
// the free-for-all team) test the kinds on the candidate's word, as the client's mask test does whatever the
// relation; before, they fell to the legacy reading of the fields, which tests no kinds but heroes alone.

const (
	team0Bit  = 0x800000
	team1Bit  = 0x1000000
	ffaBit    = 0x800000 << 4
	bodyKinds = 0x14041 // match.BodyKind: a body's kind bits

	shot    = 0x200 // a made entity of no team the searcher made (its word 0)
	foeShot = 0x201 // one the foe made
	foePet  = 0x202 // a pet of the foe's, of the foe's team bit and no kinds
)

// wordWorld is the searcher (team 0) with its shot, and the foe (team 1) 4 m ahead with its shot and pet beside it.
func wordWorld(freeForAll bool) *tableWorld {
	searcherBit, foeBit := uint64(team0Bit), uint64(team1Bit)
	if freeForAll {
		searcherBit, foeBit = ffaBit, ffaBit
	}
	return &tableWorld{
		facts: map[uint32]Facts{
			searcher: {Entity: searcher, Eye: 1.5, Height: 2, Radius: 0.5, Team: 0, Hero: true, Word: searcherBit | bodyKinds},
			shot:     {Entity: shot, Position: [3]float64{0, 1, 0}, Height: 0.2, Radius: 0.1, Team: 0, WordKnown: true},
			foe:      {Entity: foe, Position: [3]float64{0, 0, 4}, Eye: 1.5, Height: 2, Radius: 0.5, Team: 1, Hero: true, Word: foeBit | bodyKinds},
			foeShot:  {Entity: foeShot, Position: [3]float64{0.5, 1, 4}, Height: 0.2, Radius: 0.1, Team: 1, WordKnown: true},
			foePet:   {Entity: foePet, Position: [3]float64{-0.5, 0, 4}, Height: 1, Radius: 0.5, Team: 1, Word: foeBit},
		},
		masters:    map[uint32]uint32{shot: searcher, foeShot: foe, foePet: foe},
		freeForAll: freeForAll,
		candidates: []uint32{searcher, shot, foe, foeShot, foePet},
	}
}

// enemyBodies is a 10 m search for the enemies with kind bit 64 (Biotic Grasp's filter: kinds 64, enemies).
const enemyBodies = `{"m_posEntity": {"$": "STUConfigVarGetOwner"}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
	`"m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 64, "m_requiresRelativeBitmask": 2}}`

// Catches: a made entity of no team (word 0, known) asking a relation mask took its search to the legacy reading, which tests
// no kinds but heroes alone: its search for enemy bodies found the foe's shot and pet, which have no kind bit 64.
func TestASearchByAnEntityOfNoTeamTestsTheCandidatesKinds(t *testing.T) {
	t.Parallel()
	w := wordWorld(false)
	a := &tableAsker{w: w, entity: shot, vars: map[int]expr.Value{}}
	got := Search(w, searchObj(t, enemyBodies), a)
	slices.Sort(got)
	if !slices.Equal(got, []uint32{foe}) {
		t.Errorf("a teamless shot's search for enemies of kind 64: %#x, want the foe's body alone", got)
	}
}

// Catches: in a free-for-all the words (team 4) do not settle the relation, and the legacy reading took every enemy whatever
// its kinds: a player's search for enemy bodies found the foe's pet (team bit, no kinds).
func TestAFreeForAllSearchTestsTheCandidatesKinds(t *testing.T) {
	t.Parallel()
	w := wordWorld(true)
	a := &tableAsker{w: w, entity: searcher, vars: map[int]expr.Value{}}
	got := Search(w, searchObj(t, enemyBodies), a)
	slices.Sort(got)
	if !slices.Equal(got, []uint32{foe}) {
		t.Errorf("a free-for-all search for enemies of kind 64: %#x, want the foe's body alone", got)
	}
}

// Catches: an asker the world does not know (the mode's entity) asking a relation mask fell to the legacy reading, so its
// filter for enemies of kind 64 passed the made entities too. It is of no team: every body is its enemy (RelationOf).
func TestAFilterOfAnUnknownAskerTestsTheCandidatesKinds(t *testing.T) {
	t.Parallel()
	w := wordWorld(false)
	a := &tableAsker{w: w, entity: 0x300, vars: map[int]expr.Value{}}
	filter := searchObj(t, `{"$": "STUConfigVarFilter", "m_acceptBitmask": 64, "m_requiresRelativeBitmask": 2}`)
	var got []uint32
	for _, c := range w.Candidates() {
		if Passes(w, filter, c, a) {
			got = append(got, c.Entity)
		}
	}
	if !slices.Equal(got, []uint32{searcher, foe}) {
		t.Errorf("an unknown asker's filter for enemies of kind 64 passes %#x, want the two bodies", got)
	}
}

// Keeps: the relation of a teamless asker is still RelationOf's (its owner's team): its search for allies of kind 64 finds
// the searcher's body that made it, not the foe's.
func TestASearchByAnEntityOfNoTeamKeepsItsOwnersAllies(t *testing.T) {
	t.Parallel()
	w := wordWorld(false)
	a := &tableAsker{w: w, entity: shot, vars: map[int]expr.Value{}}
	allies := `{"m_posEntity": {"$": "STUConfigVarGetOwner"}, "m_radius": {"$": "STUConfigVarFloat", "m_value": 10}, ` +
		`"m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 64, "m_requiresRelativeBitmask": 1}}`
	if got := Search(w, searchObj(t, allies), a); !slices.Equal(got, []uint32{searcher}) {
		t.Errorf("a teamless shot's search for allies of kind 64: %#x, want the searcher's body", got)
	}
}
