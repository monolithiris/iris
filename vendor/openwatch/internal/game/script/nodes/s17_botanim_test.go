// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// STUStatescriptActionFindAnimation "Play a bot animation" (s17), as 0xE54 n41 has it: an STUStatescriptActionFindAnimation_SearchMode_AnimAlias spec whose m_animAlias is #10161 (the
// message's alias) and m_out_AnimAlias #9687, the alias the graph's next StateAnim plays once n42 finds #9687 != AnimAlias().
// : the alias comes back when one of the entity's four blend-tree sets lists it, the
// empty alias otherwise (and for the specs whose candidate query the server does not read).
// Catches: the alias written whatever the sets hold, nothing written (the StateAnim then plays a stale alias), or the action
// not following its out plug.
func TestABotAnimationIsTheAliasTheEntitysSetsAnswer(t *testing.T) {
	t.Parallel()
	const (
		set      = 0x0040000000000E54
		alias    = 0x0C80000000000311
		other    = 0x0C80000000000312
		category = guidname.AnimCategoryFullBody
		clip     = 0x0060000000004DF8
	)
	raw, err := json.Marshal(animset.Set{Aliases: []uint64{alias}, Items: []*animset.Tree{{Clips: []uint64{clip}}},
		Seconds: map[uint64]float32{clip: 1}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(spec string, slot int, held uint64) (expr.Value, bool) {
		t.Helper()
		action := node(1, -1, "STUStatescriptActionFindAnimation", `, "m_searchMode": `+spec+`, "m_out_AnimAlias": `+dynamicVar(9687)+
			`, "m_overrideForEntityDef": null, "m_outPlug": `+outPlugTo(2))
		text := fmt.Sprintf(`{"graphs": [%s], "bodies": {}, "blendSets": {"0x%016X": %s}}`,
			graphJSON(1, nil, []int{0}, node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+outPlugTo(1)), action,
				setVarThen(2, 77, 1, -1)), set, raw)
		store, err := graph.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		c, inst := componentOf(t, victim, nil, store, nil)
		c.AnimSets[slot] = set
		writeVar(inst, 10161, expr.Asset{GUID: held})
		writeVar(inst, 9687, expr.Asset{GUID: other}) // a stale alias the action must overwrite
		c.RunFrame(0, nil)
		c.RunFrame(1, nil)
		return varOf(inst, 9687), varIs(inst, 77, 1)
	}
	eaa := `{"$": "STUStatescriptActionFindAnimation_SearchMode_AnimAlias", "m_animAlias": ` + dynamicVar(10161) + `}`
	for _, tc := range []struct {
		name, spec string
		slot       int
		held, want uint64
	}{
		{"own set", eaa, 0, alias, alias},
		{"applied set", eaa, 2, alias, alias},
		{"alias no set lists", eaa, 0, other, 0},
		{"not an alias", eaa, 0, category, 0},
		{"direction query (unread)", `{"$": "STUStatescriptActionFindAnimation_SearchMode_HitReaction", "m_reactID": ` + dynamicVar(10161) + `}`, 0, alias, 0},
	} {
		got, followed := run(tc.spec, tc.slot, tc.held)
		if a, ok := got.(expr.Asset); !ok || a.GUID != tc.want {
			t.Errorf("%s: #9687 = %#v, want the asset 0x%016X", tc.name, got, tc.want)
		}
		if !followed {
			t.Errorf("%s: the out plug was not followed", tc.name)
		}
	}
}

// STUStatescriptActionFindAnimation with an STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance spec (s17), as 0xF65 n8 has it: the request identifier #10633, the category #10162 and two
// places whose height difference picks the clip.: the set's tagged entries that carry the
// request and the category tag 10644 (counting as the category) and whose 10645 range holds the height; the best scored stay
// (the very category over a parent, the middle of the range over its edge), and m_out_AnimCategory gets the chosen entry's category.
// Catches: the height read in metres against 1/64 units, a parent-category entry winning over the very category, another
// request's entry answering, or the category output left empty.
func TestABotAnimationByHeightIsTheBestTaggedEntry(t *testing.T) {
	t.Parallel()
	const (
		set     = 0x0040000000000E65
		request = 0x01C00000000033EE // low 32 bits 13294
		low     = 0x0C80000000000401
		high    = 0x0C80000000000402
		generic = 0x0C80000000000403
		other   = 0x0C80000000000404
		child   = guidname.AnimCategoryHitRight
		parent  = guidname.AnimCategoryStill
	)
	rng := func(lo, hi int16) uint32 { return uint32(uint16(lo)) | uint32(uint16(hi))<<16 }
	tag := func(alias uint64, req uint32, word uint32, lo, hi int16) animset.Tagged {
		return animset.Tagged{Alias: alias, ExactIDs: []uint32{req, 10644}, Words: []uint32{0, word}, RangeIDs: []uint32{10645},
			Ranges: []uint32{rng(lo, hi)}}
	}
	raw, err := json.Marshal(animset.Set{Aliases: []uint64{low, high, generic, other}, Seconds: map[uint64]float32{},
		Parents: map[uint64][]uint64{child: {parent}}, Tagged: []animset.Tagged{
			tag(low, 13294, 0x205, -64, 64),    // -1..1 m
			tag(high, 13294, 0x205, 64, 192),   // 1..3 m
			tag(generic, 13294, 0x09, 64, 192), // the parent category: scores lower
			tag(other, 13385, 0x205, 64, 192),  // another request
		}})
	if err != nil {
		t.Fatal(err)
	}
	vec := func(y float64) string {
		return fmt.Sprintf(`{"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": 0, "Y": %v, "Z": 0}}`, y)
	}
	run := func(height float64) (expr.Value, expr.Value) {
		t.Helper()
		spec := `{"$": "STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance", "m_performanceID": ` + dynamicVar(10633) + `, "m_spawnAnimCategory": ` + dynamicVar(10162) +
			`, "m_spawnPosWS": ` + vec(10) + `, "m_targetPosWS": ` + vec(10+height) + `}`
		action := node(1, -1, "STUStatescriptActionFindAnimation", `, "m_searchMode": `+spec+`, "m_out_AnimAlias": `+dynamicVar(9687)+
			`, "m_out_AnimCategory": `+dynamicVar(9688)+`, "m_overrideForEntityDef": null`)
		text := fmt.Sprintf(`{"graphs": [%s], "bodies": {}, "blendSets": {"0x%016X": %s}}`,
			graphJSON(1, nil, []int{0}, node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+outPlugTo(1)), action), set, raw)
		store, err := graph.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		c, inst := componentOf(t, victim, nil, store, nil)
		c.AnimSets[0] = set
		writeVar(inst, 10633, expr.Asset{GUID: request})
		writeVar(inst, 10162, expr.Asset{GUID: child})
		c.RunFrame(0, nil)
		c.RunFrame(1, nil)
		return varOf(inst, 9687), varOf(inst, 9688)
	}
	for _, tc := range []struct {
		height float64
		want   uint64
	}{{0.25, low}, {2, high}, {5, 0}} {
		alias, category := run(tc.height)
		if a, ok := alias.(expr.Asset); !ok || a.GUID != tc.want {
			t.Errorf("height %v m: #9687 = %#v, want 0x%016X", tc.height, alias, uint64(tc.want))
		}
		wantCategory := uint64(child)
		if tc.want == 0 {
			wantCategory = 0
		}
		if a, ok := category.(expr.Asset); !ok || a.GUID != wantCategory {
			t.Errorf("height %v m: #9688 = %#v, want 0x%016X", tc.height, category, wantCategory)
		}
	}
}
