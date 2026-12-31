// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/graph"
)

// createWord is the component 26 an entity's create carries; false when the create names none.
func createWord(t *testing.T, e *Entity) (uint64, bool) {
	t.Helper()
	r, err := e.Create(0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.Declared, 26) {
		return 0, false
	}
	return e.FilterWord(), true // the value Create writes for 26
}

// Catches: a made entity that is no pet created without component 26 whatever its word: every server create has 26 on the
// client, so the client tested its searches on word 0 while the server's
// (Entity.FilterWord) tested a health component's kind bits, a graph's team bit and concealment (p110_word4). A made entity
// of word 0 still names none (the client's default).
func TestAMadeEntityOfAWordCarriesItInItsCreate(t *testing.T) {
	t.Parallel()
	const kind = 0x8040
	barrier := &Entity{ID: 7, Record: graph.Entity{Components: []string{healthClass}}}
	shot := &Entity{ID: 8}
	teamed := &Entity{ID: 9, team: 1, teamGiven: true}
	s := &Set{cfg: Config{Host: teamHost{}, Kind: kind}, byID: map[uint32]*Entity{7: barrier, 8: shot, 9: teamed}}
	for _, e := range []*Entity{barrier, shot, teamed} {
		e.set = s
	}
	if w, ok := createWord(t, barrier); !ok || w != kind {
		t.Errorf("health component, no pet: create's 26 %#x (named %v), want %#x", w, ok, kind)
	}
	if w, ok := createWord(t, teamed); !ok || w != 0x1000000 {
		t.Errorf("team index 1, no pet: create's 26 %#x (named %v), want 0x1000000", w, ok)
	}
	if w, ok := createWord(t, shot); ok {
		t.Errorf("word 0, no pet: create names 26 = %#x", w)
	}
}

// Catches: a team index a graph gives a made entity after its create (STUStatescriptActionSetTeamIndex) never reaching the clients: the server's
// word took the team bit while the client's kept the create's.
func TestATeamIndexAfterTheCreateSendsTheWordAgain(t *testing.T) {
	t.Parallel()
	e := &Entity{ID: 7}
	s := &Set{cfg: Config{Host: teamHost{}}, byID: map[uint32]*Entity{7: e}, list: []*Entity{e}, views: map[int]map[uint32]bool{0: {7: true}}}
	e.set = s
	viewer := &wordViewer{}
	s.SetTeamIndex(7, 0)
	s.sendWords([]Viewer{viewer})
	if len(viewer.queued) != 1 {
		t.Fatalf("%d word updates after the team index, want 1", len(viewer.queued))
	}
	s.SetTeamIndex(7, 0)
	s.sendWords([]Viewer{viewer})
	if len(viewer.queued) != 1 {
		t.Fatalf("%d word updates after the same team index again, want still 1", len(viewer.queued))
	}
}

// Catches: a CreateEntity's m_spawnOnOwnerTeam not read: the client's full create gives the new entity its maker's team bits
// when the node names no team (m_explicitSpawnTeam); the server left the
// entity teamless. Its maker's team: a made maker's word's team bits, else its master's (the player).
func TestAMadeEntityTakesItsMakersTeamWhenTheNodeSaysSo(t *testing.T) {
	t.Parallel()
	maker := &Entity{ID: 5, team: 1, teamGiven: true}
	s := &Set{cfg: Config{Host: teamHost{}}, byID: map[uint32]*Entity{5: maker}}
	maker.set = s
	if w, ok := s.makersTeam(5, 0); !ok || w != 0x1000000 {
		t.Errorf("made maker of team 1: %#x %v, want 0x1000000", w, ok)
	}
	if w, ok := s.makersTeam(99, 99); !ok || w != 0x800000 {
		t.Errorf("a player's body as maker: %#x %v, want its master's 0x800000", w, ok)
	}
	e := &Entity{ID: 7, set: s}
	e.inherited, e.inherits = s.makersTeam(5, 0)
	if got := e.FilterWord(); got != 0x1000000 {
		t.Errorf("made entity word %#x, want its maker's team bit", got)
	}
}
