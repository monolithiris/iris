// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import "testing"

// Catches (p110_word): a mask test whose relation the words do not give (an asker of no team, the free-for-all team) was left
// unsettled even where the candidate's word refuses it whatever the relation (: the relation step admits only by
// m[3] and refuses by m[4] and m[5]), and the server fell back to a reading that tests no kinds.
func TestAMaskTestRefusesByKindsWhateverTheRelation(t *testing.T) {
	t.Parallel()
	enemiesOfKind64 := [6]uint64{64, 0, 0, 0, 2, 0}
	for _, c := range []struct {
		name         string
		masks        [6]uint64
		word, asker  uint64
		pass, settle bool
	}{
		{"a word-0 shot, an asker of no team", enemiesOfKind64, 0, 0, false, true},
		{"a body, an asker of no team", enemiesOfKind64, 0x1000000 | 0x14041, 0, false, false},
		{"a pet of team 4 without kinds, a team-4 asker", enemiesOfKind64, 0x800000 << 4, 0x800000 << 4, false, true},
		{"a word-0 shot that an admitting relation could take", [6]uint64{64, 0, 0, 2, 0, 0}, 0, 0, false, false},
		{"a body without the all-of bit 16", [6]uint64{0, 16, 0, 1, 0, 0}, 0x14041, 0, false, true},
	} {
		pass, settled := PassesMasks(c.masks, c.word, c.asker, false)
		if pass != c.pass || settled != c.settle {
			t.Errorf("%s: %v %v, want %v %v", c.name, pass, settled, c.pass, c.settle)
		}
	}
}

// Keeps: the test with a known relation is 's: an admitting relation takes a candidate of no kind, a required one it
// lacks refuses it.
func TestAMaskTestWithAGivenRelation(t *testing.T) {
	t.Parallel()
	if !PassesMasksAs([6]uint64{64, 0, 0, 2, 0, 0}, 0, Relation(true, false)) {
		t.Errorf("an enemy admitted by m[3] was refused")
	}
	if PassesMasksAs([6]uint64{64, 0, 0, 0, 2, 0}, 0x14041, Relation(false, false)) {
		t.Errorf("an ally passed a filter that requires enemies")
	}
	if !PassesMasksAs([6]uint64{64, 0, 0, 0, 1, 0}, 0x14041, Relation(false, true)) {
		t.Errorf("the asker itself was refused by a filter that requires allies")
	}
}
