// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/graph"
)

// teamHost knows a master's team bit and the team bit of a team index.
type teamHost struct{ Host }

func (teamHost) Filter(uint32) (uint64, bool) { return 0x800000, true }
func (teamHost) TeamWord(team int) (uint64, bool) {
	if team < 0 {
		return 0, true
	}
	return 0x800000 << uint(team), true
}

// Catches: a team index a made entity's graph gives it (STUStatescriptActionSetTeamIndex) not answered: its filter word is its master's team bit
// until its graph gives it a team, the other team's bit after, and an entity that is none of the set's is not taken.
func TestAMadeEntityAnswersTheTeamItsGraphGaveIt(t *testing.T) {
	t.Parallel()
	e := &Entity{ID: 7, Record: graph.Entity{Components: []string{petClass}}}
	set := &Set{cfg: Config{Host: teamHost{}}, byID: map[uint32]*Entity{7: e}}
	w := &entityWorld{set: set, entity: e}
	before, _ := set.Word(7)
	if !w.SetTeamIndex(7, 1) || w.SetTeamIndex(8, 0) {
		t.Fatal("the set did not take its entity's team index, or took another's")
	}
	after, _ := set.Word(7)
	if team, given := e.TeamIndex(); before != 0x800000 || after != 0x1000000 || !given || team != 1 {
		t.Errorf("word %#x before and %#x after, team %d given %v", before, after, team, given)
	}
}
