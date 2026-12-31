// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"encoding/json"
	"fmt"
	"openwatch/internal/game/animset"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
	"testing"
)

func TestHostedObjectAnimationFinishesUsingItsAuthoredModelSet(t *testing.T) {
	const set, alias, clip = uint64(0x0040000000000001), uint64(0x0C80000000000011), uint64(0x0A00000000000001)
	blend, err := json.Marshal(animset.Set{Aliases: []uint64{alias}, Items: []*animset.Tree{{Clips: []uint64{clip}}}, Seconds: map[uint64]float32{clip: 0.1}})
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(`{"modelSets":{"0x0400000000000001":"0x%016X"},"blendSets":{"0x%016X":%s},"graphs":[{"index":1,"states":[0],"entries":[1],"nodes":[{"pos":0,"uid":0,"rid":0,"remote":-1,"state":0,"class":"STUStatescriptStateAnim","fields":{"m_isState":1,"m_anim":{"$":"STUConfigVarAnimAlias","m_animAlias":"0x%016X"}}},{"pos":1,"uid":1,"rid":1,"remote":-1,"state":null,"class":"STUStatescriptEntry","fields":{"m_isState":0,"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[0,"m_beginPlug"]]}}}]}]}`, set, set, blend, alias)
	store, err := graph.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(Object{Placeable: 1, Definition: 0x0400000000000001, Graphs: []Graph{{Index: 1}}}, Config{Graphs: store, Names: scripttest.Names()})
	if err != nil {
		t.Fatal(err)
	}
	r.Step(0)
	if !r.Roots[0].State(0).Active {
		t.Fatal("authored animation did not begin")
	}
	for frame := 1; frame <= 20; frame++ {
		r.Step(frame)
	}
	if r.Roots[0].State(0).Active {
		t.Fatal("animation without explicit duration never ended despite an authored 0.1s clip")
	}
}
