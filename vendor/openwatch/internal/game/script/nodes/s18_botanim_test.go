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
	"openwatch/internal/game/script/runtime"
)

// botMoverWorld answers the facing (STUConfigVarGetEntityYaw, degrees) and the velocity of the component's entity, as a body world does.
type botMoverWorld struct {
	runtime.BaseWorld
	yaw      float64
	velocity expr.Vec3
}

func (w *botMoverWorld) Asks() bool             { return true }
func (w *botMoverWorld) Setting(int) expr.Value { return nil }
func (w *botMoverWorld) GameMode() uint64       { return 0 }
func (w *botMoverWorld) Fact(class string, entity uint32, _ expr.Config, _ *runtime.Instance) (expr.Value, bool) {
	if entity != victim {
		return nil, false
	}
	switch class {
	case "STUConfigVarGetEntityYaw":
		return w.yaw, true
	case expr.VelocityClass:
		return w.velocity, true
	}
	return nil, false
}

// botAnimRun runs one STUStatescriptActionFindAnimation (fields after m_searchMode's spec) in a graph whose entity holds the set ownSet in slot 0,
// with the given store extras (sets, model sets) and the variables written before; it gives back the instance.
func botAnimRun(t *testing.T, world runtime.World, spec, fields, extras string, ownSet uint64, vars map[int]expr.Value) *runtime.Instance {
	t.Helper()
	action := node(1, -1, "STUStatescriptActionFindAnimation", `, "m_searchMode": `+spec+`, "m_out_AnimAlias": `+dynamicVar(9687)+
		`, "m_out_AnimCategory": `+dynamicVar(9688)+fields)
	text := fmt.Sprintf(`{"graphs": [%s], "bodies": {}%s}`,
		graphJSON(1, nil, []int{0}, node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+outPlugTo(1)), action), extras)
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	c, inst := componentOf(t, victim, world, store, nil)
	c.AnimSets[0] = ownSet
	for id, v := range vars {
		writeVar(inst, id, v)
	}
	c.RunFrame(0, nil)
	c.RunFrame(1, nil)
	return inst
}

func botAnimSetJSON(t *testing.T, s animset.Set) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func botAnimRange(lo, hi int16) uint32 { return uint32(uint16(lo)) | uint32(uint16(hi))<<16 }

// STUStatescriptActionFindAnimation with an STUStatescriptActionFindAnimation_SearchMode_HitReaction spec (s18), as 0xE20 n35 has it: the request #9565 (an 0D8 identifier), the direction
// #9853, the hit list #9571 and m_startStanceCategory / m_endStanceCategory #9701 / #9702: the hit category is the
// heaviest category of the listed ids, none: 0x205 when the
// negated direction points right in the entity's frame, else 0x206; the move direction (tag 9619) is atan2f(x, z) of the
// velocity in that frame, 0 under a speed of 0.5.
// Catches: the direction taken in the world frame (the yaw ignored), not negated, the list read as its first id, the weights ignored (the first listed id
// winning), a slow body's direction counted, or the spec still left unresolved.
func TestABotAnimationByDirectionIsTheHitCategoryAndTheMove(t *testing.T) {
	t.Parallel()
	const (
		set      = 0x0040000000000E20
		request  = guidname.IdentifierHitReaction // low 32 bits 9567
		right    = guidname.Anim501
		left     = guidname.AnimBob502
		heavy    = 0x0C80000000000503
		forward  = guidname.AnimBioticOrb504
		backward = guidname.AnimBioticOrb505
	)
	tag := func(alias uint64, req, word uint32, move uint32) animset.Tagged {
		e := animset.Tagged{Alias: alias, ExactIDs: []uint32{req, 9692, 9701, 9702}, Words: []uint32{0, word, 0, 0}}
		if move != 0 {
			e.RangeIDs, e.Ranges = []uint32{9619}, []uint32{move}
		}
		return e
	}
	raw := botAnimSetJSON(t, animset.Set{Aliases: []uint64{right, left, heavy, forward, backward}, Seconds: map[uint64]float32{},
		Tagged: []animset.Tagged{
			tag(right, 9567, 0x205, 0), tag(left, 9567, 0x206, 0), tag(heavy, 9567, 0x204, 0),
			tag(forward, 9568, 0, botAnimRange(-45*64, 45*64)),
			tag(backward, 9568, 0, botAnimRange(135*64, -135*64)), // reversed: the outside, behind
		}})
	extras := fmt.Sprintf(`, "blendSets": {"0x%016X": %s}`, uint64(set), raw)
	spec := func(list bool) string {
		s := `{"$": "STUStatescriptActionFindAnimation_SearchMode_HitReaction", "m_reactID": ` + dynamicVar(9565) + `, "m_damageVectorWS": ` + dynamicVar(9853) +
			`, "m_startStanceCategory": ` + dynamicVar(9701) + `, "m_endStanceCategory": ` + dynamicVar(9702) + `, "m_target": null`
		if list {
			s += `, "m_hitPartLabels": ` + dynamicVar(9571)
		}
		return s + `}`
	}
	for _, tc := range []struct {
		name     string
		req      uint64
		yaw      float64
		dir      expr.Vec3
		hits     expr.Value
		velocity expr.Vec3
		want     uint64
	}{
		{"hit from the left, facing +z", request, 0, expr.Vec3{X: -1}, expr.Array{}, expr.Vec3{}, right},
		{"same hit, turned 120 degrees", request, 120, expr.Vec3{X: -1}, expr.Array{}, expr.Vec3{}, left},
		{"heaviest listed category", request, 0, expr.Vec3{X: -1},
			expr.Array{expr.Asset{GUID: guidname.HitPartRightBack}, expr.Asset{GUID: guidname.HitPartHead}}, expr.Vec3{}, heavy},
		{"one listed id, not a list", request, 0, expr.Vec3{X: 1}, expr.Asset{GUID: guidname.HitPartRightBack}, expr.Vec3{}, right},
		{"moving forward", request + 1, 0, expr.Vec3{}, nil, expr.Vec3{Z: 3}, forward},
		{"moving back", request + 1, 0, expr.Vec3{}, nil, expr.Vec3{Z: -3}, backward},
		{"moving back facing -z", request + 1, 180, expr.Vec3{}, nil, expr.Vec3{Z: -3}, forward},
		{"too slow to count", request + 1, 0, expr.Vec3{}, nil, expr.Vec3{Z: -0.4}, forward},
	} {
		w := &botMoverWorld{yaw: tc.yaw, velocity: tc.velocity}
		vars := map[int]expr.Value{9565: expr.Asset{GUID: tc.req}, 9853: tc.dir}
		if tc.hits != nil {
			vars[9571] = tc.hits
		}
		inst := botAnimRun(t, w, spec(tc.hits != nil), `, "m_overrideForEntityDef": null`, extras, set, vars)
		if a, ok := varOf(inst, 9687).(expr.Asset); !ok || a.GUID != tc.want {
			t.Errorf("%s: #9687 = %#v, want 0x%016X", tc.name, varOf(inst, 9687), tc.want)
		}
	}
}

// STUStatescriptActionFindAnimation's outputs from the chosen entry (s18): each m_out_Metadata item gets the entry's category (an exact id) or its range
// in seconds (a range id: a float for an even range, else (low, high, 0)), m_out_AnimDuration the length of the clip the alias plays
// ; m_overrideForEntityDef names a definition whose model component's set is asked alone, and
// a definition with no set drops the spec (an id of 0 keeps the entity's sets). With no alias m_out_StartMainPosMS / m_out_EndMainPosMS are the zero vector.
// Catches: the ranges left in 1/64 units, the low and high ends swapped, the length of another alias's clip, the entity's own
// sets asked beside the definition's, or the clip facts written for a node that asks none.
func TestABotAnimationWritesTheEntrysTimesAndItsClipLength(t *testing.T) {
	t.Parallel()
	const (
		own        = 0x0040000000000F65
		defSet     = 0x0040000000000F8E
		definition = 0x0030000000001206
		request    = 0x01C00000000033EE // 13294
		alias      = 0x0C80000000000601
		mine       = 0x0C80000000000602
		category   = guidname.AnimCategoryHitRight
		clip       = 0x0060000000000601
		mineClip   = 0x0060000000000602
	)
	entry := func(a uint64) animset.Tagged {
		return animset.Tagged{Alias: a, ExactIDs: []uint32{13294, 10644}, Words: []uint32{0, 0x205},
			RangeIDs: []uint32{10645, 10785, 10762}, Ranges: []uint32{botAnimRange(-640, 640), botAnimRange(96, 32), botAnimRange(48, 48)}}
	}
	setOf := func(a, c uint64, seconds float32) string {
		return botAnimSetJSON(t, animset.Set{Aliases: []uint64{a}, Items: []*animset.Tree{{Clips: []uint64{c}}},
			Seconds: map[uint64]float32{c: seconds}, Tagged: []animset.Tagged{entry(a)}})
	}
	extras := fmt.Sprintf(`, "blendSets": {"0x%016X": %s, "0x%016X": %s}, "modelSets": {"0x%016X": "0x%016X"}`,
		uint64(own), setOf(mine, mineClip, 0.5), uint64(defSet), setOf(alias, clip, 1.75), uint64(definition), uint64(defSet))
	spec := `{"$": "STUStatescriptActionFindAnimation_SearchMode_SpawnPerformance", "m_performanceID": ` + dynamicVar(10633) + `, "m_spawnAnimCategory": ` + dynamicVar(10162) + `}`
	item := func(id, v int) string {
		return fmt.Sprintf(`{"$": "STUStatescriptActionFindAnimation_OutputMetaData", "m_id": "0x0D8%013X", "m_out": %s}`, id, dynamicVar(v))
	}
	fields := `, "m_overrideForEntityDef": ` + dynamicVar(1206) + `, "m_out_Metadata": [` + item(10785, 501) + `, ` + item(10762, 502) + `, ` +
		item(10644, 503) + `, ` + item(9999, 504) + `], "m_out_AnimDuration": ` + dynamicVar(566) + `, "m_out_StartMainPosMS": ` + dynamicVar(10099) +
		`, "m_out_EndMainPosMS": ` + dynamicVar(10100)
	vars := func(def uint64) map[int]expr.Value {
		return map[int]expr.Value{10633: expr.Asset{GUID: request}, 10162: expr.Asset{GUID: category}, 1206: expr.Asset{GUID: def},
			504: 7.0}
	}
	inst := botAnimRun(t, nil, spec, fields, extras, own, vars(definition))
	if a, ok := varOf(inst, 9687).(expr.Asset); !ok || a.GUID != alias {
		t.Fatalf("definition's set: #9687 = %#v, want 0x%016X", varOf(inst, 9687), uint64(alias))
	}
	for id, want := range map[int]expr.Value{
		501: expr.Vec3{X: 0.5, Y: 1.5}, 502: 0.75, 503: expr.Asset{GUID: category}, 504: 7.0, 566: 1.75,
		10099: nil, 10100: nil,
	} {
		if got := varOf(inst, id); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("definition's set: #%d = %#v, want %#v", id, got, want)
		}
	}
	inst = botAnimRun(t, nil, spec, fields, extras, own, vars(0x0030000000009999))
	if a, ok := varOf(inst, 9687).(expr.Asset); !ok || a.GUID != 0 {
		t.Errorf("a definition with no set: #9687 = %#v, want the empty asset", varOf(inst, 9687))
	}
	for id, want := range map[int]expr.Value{566: 0.0, 10099: expr.Vec3{}, 10100: expr.Vec3{}, 501: nil} {
		if got := varOf(inst, id); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("a definition with no set: #%d = %#v, want %#v", id, got, want)
		}
	}
	for name, f := range map[string]string{"no definition": `, "m_overrideForEntityDef": null`, "a definition var of 0": fields} {
		inst = botAnimRun(t, nil, spec, f, extras, own, vars(0))
		if a, ok := varOf(inst, 9687).(expr.Asset); !ok || a.GUID != mine {
			t.Errorf("%s: #9687 = %#v, want the own set's 0x%016X", name, varOf(inst, 9687), uint64(mine))
		}
	}
}
