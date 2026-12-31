// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// An entity filter (STUConfigVarGetEntityPassesFilter) is answered by the client's mask test from the filter words: the body's
// own word when it is asked about the body, the word the match gives when it is asked about another entity, and for a relation the
// body's beside the other's. A mask that needs a word the match does not give, and a part of a filter the server does not read, answer
// false, as they did before.
//
// Catches: an ability that touches the wrong team, or misses the one it is for.
// Oracle: TeamWord_MaskTest, found.
func TestEntityFiltersAreTheClientsMaskTest(t *testing.T) {
	f := loadFixture(t)
	const ally, enemy, freeForAll, spectator, stranger, teamless = 0xA0000201, 0xA0000202, 0xA0000203, 0xA0000204, 0xA0000205, 0xA0000206
	const team0, team1, kinds, anyKind = 0x800000, 0x1000000, 0x14041, 0x3FFFFFFF
	words := map[uint32]uint64{ally: team0 | kinds, enemy: team1 | kinds, freeForAll: team0<<4 | kinds,
		spectator: team0 | 1<<28 | kinds, teamless: 1 << 29}
	known := func(e uint32) (uint64, bool) { w, ok := words[e]; return w, ok }
	tags := map[uint32][]uint64{ally: {guidname.TagPilotedPet, guidname.TagHealer}}
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(cfg *driver.Config) {
		cfg.Filter = team0 | kinds
		cfg.Wire = func(b *driver.BodyScript) {
			b.World.FilterFacts = func(e uint32) (driver.EntityFacts, bool) {
				w, ok := known(e)
				return driver.EntityFacts{Word: w, Tags: tags[e]}, ok
			}
		}
	})
	inst := b.Comp.Instances()[0]
	names := []string{stuname.M_acceptBitmask, stuname.M_requiresBitmask, stuname.M_rejectBitmask, stuname.M_acceptRelativeBitmask, stuname.M_requiresRelativeBitmask, stuname.M_rejectRelativeBitmask}
	filter := func(masks ...int) data.Object {
		o := data.Object{"$": "STUConfigVarFilter", stuname.M_jitPtr: 0, "m_condition": nil,
			stuname.M_acceptTargetTags: data.Object{"$": stuname.STUConfigVarTargetTag, stuname.M_targetTag: nil}}
		for i, m := range masks {
			if m != 0 {
				o[names[i]] = m
			}
		}
		return o
	}
	ask := func(entity uint32, o data.Object) expr.Value {
		return b.World.Native(expr.Config{"$": stuname.STUConfigVarGetEntityPassesFilter, "m_entity": expr.Entity{ID: entity}, "m_filter": o}, inst)
	}
	// dq10: always answers; passes without a filter record before the entity lookup, the null entity fails one
	if got := ask(expr.InvalidEntity, nil); got != true {
		t.Errorf("the null entity without a filter record: %v, want true", got)
	}
	if got := ask(expr.InvalidEntity, filter(anyKind)); got != false {
		t.Errorf("the null entity against a filter: %v, want false", got)
	}
	tagged := filter(anyKind)
	tagged[stuname.M_acceptTargetTags] = data.Object{"$": stuname.STUConfigVarTargetTag, stuname.M_targetTag: "0x0D60000000000069"}
	cases := []struct {
		name   string
		entity uint32
		filter data.Object
		want   bool
	}{
		{"itself, any kind and not flag 2", entityID, filter(anyKind, 0, 2), true},
		{"itself, not flag 1", entityID, filter(anyKind, 0, 1), false},
		{"itself, kind bit 0", entityID, filter(1), true},
		{"itself, kind bit 1", entityID, filter(2), false},
		{"itself, no kind mask: no kind passes", entityID, filter(0, 0x40), false},
		{"itself, all of 0x4040", entityID, filter(anyKind, 0x4040), true},
		{"itself, all of 0x4042", entityID, filter(anyKind, 0x4042), false},
		{"itself, itself required", entityID, filter(anyKind, 0, 0, 0, 4), true},
		{"itself, an ally required", entityID, filter(anyKind, 0, 0, 0, 1), true},
		{"itself, itself excluded", entityID, filter(anyKind, 0, 0, 0, 0, 4), false},
		{"an ally, an ally required", ally, filter(anyKind, 0, 0, 0, 1), true},
		{"an ally, an enemy required", ally, filter(anyKind, 0, 0, 0, 2), false},
		{"an ally, itself required", ally, filter(anyKind, 0, 0, 0, 4), false},
		{"an enemy, an ally required", enemy, filter(anyKind, 0, 0, 0, 1), false},
		{"an enemy, an enemy required", enemy, filter(anyKind, 0, 0, 0, 2), true},
		{"an enemy, enemies excluded", enemy, filter(anyKind, 0, 0, 0, 0, 2), false},
		{"an enemy of no kind wanted, enemies admitted", enemy, filter(2, 0, 0, 2), true},
		{"an ally of no kind wanted, enemies admitted", ally, filter(2, 0, 0, 2), false},
		{"free-for-all (team 4): hostile, an enemy", freeForAll, filter(anyKind, 0, 0, 0, 2), true},
		{"free-for-all (team 4): no ally", freeForAll, filter(anyKind, 0, 0, 0, 1), false},
		{"the spectator bit: not settled", spectator, filter(anyKind, 0, 0, 0, 1), false},
		{"no team: hostile, an enemy", teamless, filter(1<<29|1<<6, 0, 0, 0, 2), true},
		{"no word known, every kind: none is needed", stranger, filter(anyKind), true},
		{"no word known, kind bit 0", stranger, filter(1), false},
		{"a tag it carries asked", ally, tagged, true},
		{"a tag it lacks asked", enemy, tagged, false},
		{"a tag asked, kinds refused first", ally, func() data.Object {
			o := filter(2)
			o[stuname.M_acceptTargetTags] = tagged[stuname.M_acceptTargetTags]
			return o
		}(), false},
		{"a tag it carries refused", ally, func() data.Object {
			o := filter(anyKind)
			o[stuname.M_rejectTargetTags] = data.Object{"$": stuname.STUConfigVarTargetTag, stuname.M_targetTag: "0x0D600000000002AD"}
			return o
		}(), false},
		// vq29: the tag collector walks a list config var with the container iterator, every item; slot 4
		// (the list's first item) would refuse only the first tag and let the ally through
		{"a tag it carries refused, second of a config list", ally, func() data.Object {
			o := filter(anyKind)
			o[stuname.M_rejectTargetTags] = data.Object{"$": stuname.STUConfigVarArray, "m_configVars": data.List{
				data.Object{"$": stuname.STUConfigVarTargetTag, "m_resourceKey": nil, stuname.M_targetTag: "0x0D60000000000001"},
				data.Object{"$": stuname.STUConfigVarTargetTag, "m_resourceKey": nil, stuname.M_targetTag: "0x0D600000000002AD"}}}
			return o
		}(), false},
		{"another entity, no relation", ally, filter(1), true},
	}
	for _, c := range cases {
		if got := ask(c.entity, c.filter); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	known = func(uint32) (uint64, bool) { return 0, false }
	if got := ask(enemy, filter(anyKind, 0, 0, 0, 2)); got != false {
		t.Errorf("an enemy with no word given: %v, want the old answer false", got)
	}
}

// A filter evaluated as a value is the same filter test asked about the instance's
// host: its answer is the entity-filter evaluator's for m_entity = the host.
//
// Catches: a bare filter in a condition answering nothing (warned, false) instead of the host's own test.
// Oracle: world vt+0x150 =, found.
func TestFilterAsValueTestsTheHost(t *testing.T) {
	f := loadFixture(t)
	const team0, kinds, anyKind = 0x800000, 0x14041, 0x3FFFFFFF
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(cfg *driver.Config) { cfg.Filter = team0 | kinds })
	inst := b.Comp.Instances()[0]
	names := []string{stuname.M_acceptBitmask, stuname.M_requiresBitmask, stuname.M_rejectBitmask, stuname.M_acceptRelativeBitmask, stuname.M_requiresRelativeBitmask, stuname.M_rejectRelativeBitmask}
	filter := func(masks ...int) data.Object {
		o := data.Object{"$": "STUConfigVarFilter", stuname.M_jitPtr: 0, "m_condition": nil,
			stuname.M_acceptTargetTags: data.Object{"$": stuname.STUConfigVarTargetTag, stuname.M_targetTag: nil}}
		for i, m := range masks {
			if m != 0 {
				o[names[i]] = m
			}
		}
		return o
	}
	for _, c := range []struct {
		name   string
		filter data.Object
		want   bool
	}{
		{"any kind", filter(anyKind), true},
		{"kind bit 1", filter(2), false},
		{"itself required", filter(anyKind, 0, 0, 0, 4), true},
		{"itself excluded", filter(anyKind, 0, 0, 0, 0, 4), false},
		{"an enemy required", filter(anyKind, 0, 0, 0, 2), false},
	} {
		got := b.World.Native(expr.Config(c.filter), inst)
		via := b.World.Native(expr.Config{"$": stuname.STUConfigVarGetEntityPassesFilter, "m_entity": expr.Entity{ID: entityID}, "m_filter": c.filter}, inst)
		if got != c.want || got != via {
			t.Errorf("%s: filter as value = %v, entity filter on the host = %v, want %v", c.name, got, via, c.want)
		}
	}
}

// Catches: a filter whose condition gave no value refusing the candidate (0x1158 n57: the Assassin's controller tests her
// victim with the condition #14653, which n69 writes only after n9's true subgraph ran n57, so she never pinned). The client's
// condition test passes the default 1 to ss_value_truthy and keeps it when the evaluation
// fails: no value passes, a false one refuses.
func TestAFilterConditionOfNoValuePasses(t *testing.T) {
	filter := data.Object{"m_condition": expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 14653}}
	for _, tc := range []struct {
		value expr.Value
		pass  bool
	}{{nil, true}, {false, false}, {true, true}} {
		test := driver.FilterTest{Condition: func(any, uint32) expr.Value { return tc.value }}
		if pass, settled := test.Rest(filter, 0x60); pass != tc.pass || !settled {
			t.Errorf("a condition of %v: pass %v settled %v, want pass %v settled", tc.value, pass, settled, tc.pass)
		}
	}
}

// Catches: a filter whose m_condition is an expression passing a candidate when the expression reads a variable nobody wrote
// (Shield Bash's barrier test 0x0EE3 n118 reads the candidate's #596 and #9161, Ice Wall's pieces their candidate's #1859 and
// #961). The expression reads an absent variable as the empty value (op 15, ss_expr_op_load_entity_var, and op 8
// both write type 255) and succeeds; ss_value_truthy maps type 255 through its byte table to its
// case, false whatever the default. Only a bare dynamic variable that the store does not hold fails to evaluate
// and keeps 's default 1.
func TestAFilterExpressionOfAnEmptyVariableRefuses(t *testing.T) {
	filter := data.Object{"m_condition": expr.Config{"$": "STUConfigVarExpressionTyped"}}
	for _, tc := range []struct {
		value expr.Value
		pass  bool
	}{{nil, false}, {false, false}, {true, true}} {
		test := driver.FilterTest{Condition: func(any, uint32) expr.Value { return tc.value }}
		if pass, settled := test.Rest(filter, 0x60); pass != tc.pass || !settled {
			t.Errorf("an expression of %v: pass %v settled %v, want pass %v settled", tc.value, pass, settled, tc.pass)
		}
	}
}

// Catches: a body's filter test answering "not settled" for a party that is no entity, where the client's answers 0
// for a candidate it finds in no entity map whenever a filter is set, and 1 with no filter record; combat's
// modifier answer (11b2de571) already refuses such a party.
func TestABodysFilterTestRefusesAPartyThatIsNoEntity(t *testing.T) {
	w := &driver.BodyWorld{}
	filter := data.Object{"m_acceptBitmask": 1}
	if pass, known := w.PassesFilter(filter, 0, nil); pass || !known {
		t.Errorf("a filter on the invalid id: pass %v known %v, want refused and settled", pass, known)
	}
	if pass, known := w.PassesFilter(nil, 0, nil); !pass || !known {
		t.Errorf("no filter on the invalid id: pass %v known %v, want passed and settled", pass, known)
	}
}
