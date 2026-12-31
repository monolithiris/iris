// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// p110_word2: the rest of the client's filter test in the driver's worlds: the component 97 gate and the
// relation of the pairs the two words do not settle.

const (
	w2Team0    = 0x800000
	w2Team1    = 0x1000000
	w2FFA      = 0x800000 << 4
	w2Body     = 0x14041 // match.BodyKind
	w2Asker    = 0x10
	w2Foe      = 0x20
	w2Teammate = 0x30
	w2Shot     = 0x40 // the asker's own made entity, of no team (word 0)
)

// w2Entities is a world of words and owners: the shot is the asker's.
func w2Entities(asker uint32, words map[uint32]uint64, owners map[uint32]uint32, ungated map[uint32]bool) Entities {
	return Entities{
		Asker: asker,
		Word: func(e uint32) (uint64, bool) {
			w, ok := words[e]
			return w, ok
		},
		Facts: func(e uint32) (EntityFacts, bool) {
			w, ok := words[e]
			return EntityFacts{Word: w, Owner: owners[e], Ungated: ungated[e]}, ok
		},
	}
}

func w2Filter(kinds, required, admitted uint64) data.Object {
	return data.Object{"$": "STUConfigVarFilter", stuname.M_acceptBitmask: float64(kinds), stuname.M_requiresRelativeBitmask: float64(required), stuname.M_acceptRelativeBitmask: float64(admitted)}
}

// Catches: a candidate the client builds without component 97 passed a filter with masks on the server; the client's test
// refuses it before it reads the word whatever its word and relation.
func TestAFilterRefusesAnEntityWithoutComponent97(t *testing.T) {
	t.Parallel()
	words := map[uint32]uint64{w2Asker: w2Team0 | w2Body, w2Foe: w2Team1 | w2Body}
	test := w2Entities(w2Asker, words, nil, map[uint32]bool{w2Foe: true}).Test(nil)
	if pass, settled := test.Masks(w2Filter(64, 2, 0), w2Foe); pass || !settled {
		t.Errorf("an enemy body of kind 64 without component 97, enemies of kind 64: %v %v, want refused", pass, settled)
	}
	if pass, settled := test.Masks(w2Filter(0, 0, 2), w2Foe); pass || !settled {
		t.Errorf("an enemy without component 97, enemies admitted whatever the kinds: %v %v, want refused", pass, settled)
	}
}

// Keeps: any kind (0x3FFFFFFF) skips the gate, and an entity with component 97 is tested on its word.
func TestAFilterOfAnyKindTakesAnEntityWithoutComponent97(t *testing.T) {
	t.Parallel()
	words := map[uint32]uint64{w2Asker: w2Team0 | w2Body, w2Foe: w2Team1 | w2Body}
	gated := w2Entities(w2Asker, words, nil, map[uint32]bool{w2Foe: true}).Test(nil)
	if pass, settled := gated.Masks(w2Filter(0x3FFFFFFF, 2, 0), w2Foe); !pass || !settled {
		t.Errorf("an enemy without component 97, enemies of any kind: %v %v, want passed", pass, settled)
	}
	open := w2Entities(w2Asker, words, nil, nil).Test(nil)
	if pass, settled := open.Masks(w2Filter(64, 2, 0), w2Foe); !pass || !settled {
		t.Errorf("an enemy body with component 97, enemies of kind 64: %v %v, want passed", pass, settled)
	}
}

// Catches: a made entity of no team (word 0) asking for enemies of kind 64 left a body's relation unsettled in the driver's
// worlds (runtime.PassesMasks: an asker of no team); Entity_IsHostile settles it: the foe is hostile, its own owner is not.
func TestADriverFilterOfAnAskerOfNoTeamSettlesTheRelation(t *testing.T) {
	t.Parallel()
	words := map[uint32]uint64{w2Asker: w2Team0 | w2Body, w2Foe: w2Team1 | w2Body, w2Shot: 0}
	test := w2Entities(w2Shot, words, map[uint32]uint32{w2Shot: w2Asker, w2Asker: w2Asker}, nil).Test(nil)
	if pass, settled := test.Masks(w2Filter(64, 2, 0), w2Foe); !pass || !settled {
		t.Errorf("a teamless shot's filter for enemies of kind 64 on the foe: %v %v, want passed", pass, settled)
	}
	if pass, settled := test.Masks(w2Filter(64, 2, 0), w2Asker); pass || !settled {
		t.Errorf("a teamless shot's filter for enemies of kind 64 on its owner: %v %v, want refused", pass, settled)
	}
}

// Catches: in a free-for-all (team 4) the words did not settle the relation in the driver's worlds: every other player is an
// enemy, as Entity_IsHostile has it.
func TestADriverFreeForAllFilterSettlesTheRelation(t *testing.T) {
	t.Parallel()
	words := map[uint32]uint64{w2Asker: w2FFA | w2Body, w2Foe: w2FFA | w2Body}
	test := w2Entities(w2Asker, words, nil, nil).Test(nil)
	if pass, settled := test.Masks(w2Filter(64, 2, 0), w2Foe); !pass || !settled {
		t.Errorf("a free-for-all filter for enemies of kind 64: %v %v, want passed", pass, settled)
	}
	if pass, settled := test.Masks(w2Filter(64, 1, 0), w2Foe); pass || !settled {
		t.Errorf("a free-for-all filter for allies of kind 64: %v %v, want refused", pass, settled)
	}
}

// Catches: an asker the world does not know (the mode's entity) asking a relation mask left it unsettled; it is of no team and
// its own root (query.party), so every body is its enemy.
func TestADriverFilterOfAnUnknownAskerSettlesTheRelation(t *testing.T) {
	t.Parallel()
	words := map[uint32]uint64{w2Foe: w2Team1 | w2Body, w2Teammate: w2Team0 | w2Body}
	test := w2Entities(0x99, words, nil, nil).Test(nil)
	for _, e := range []uint32{w2Foe, w2Teammate} {
		if pass, settled := test.Masks(w2Filter(64, 2, 0), e); !pass || !settled {
			t.Errorf("an unknown asker's filter for enemies of kind 64 on %#x: %v %v, want passed", e, pass, settled)
		}
	}
}

// Keeps: the relation classes read the same Entity_IsHostile: one player's entities are never hostile, one team 0 to 3
// neither, the neutral bit neither, else hostile.
func TestIsHostileIsTheRelationClassesReading(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		a, b Party
		want bool
	}{
		{"one root", Party{Entity: 1, Root: 9, Team: 0}, Party{Entity: 2, Root: 9, Team: 1}, false},
		{"one team", Party{Entity: 1, Root: 1, Team: 2}, Party{Entity: 2, Root: 2, Team: 2}, false},
		{"free-for-all", Party{Entity: 1, Root: 1, Team: 4}, Party{Entity: 2, Root: 2, Team: 4}, true},
		{"no team", Party{Entity: 1, Root: 1, Team: -1}, Party{Entity: 2, Root: 2, Team: -1}, true},
		{"neutral", Party{Entity: 1, Root: 1, Team: 0, Neutral: true}, Party{Entity: 2, Root: 2, Team: 1}, false},
		{"two teams", Party{Entity: 1, Root: 1, Team: 0}, Party{Entity: 2, Root: 2, Team: 1}, true},
	} {
		if got := IsHostile(c.a, c.b); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
