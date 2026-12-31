// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package aimsheet_test

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/game/aimsheet"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// Catches: a server run from a pack (no install) holding Reinhardt's barrier level whatever his aim, while one with the install
// tilts it with the aim as the client draws it (rbp2): the pack carries no aim sheets. The graph data the pack holds
// (graphmap.BlendSets with the aim items' lists, graphmap.AimSheets) read back through graph.Parse answers every set's aim
// sheets as the install does: for every set with an aim grid, each alias and each clip an aim item lists, the same sheets,
// posing every bone the install's sheet aims the same at every pitch from -90 to +90 degrees (Sheet.At), bit for bit.
// Fails without the packed sheets or lists (no sheets from the data).
func TestPackedAimSheetsPoseAsTheInstall(t *testing.T) {
	t.Parallel()
	game := gamedatatest.Game(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	src := gamedatatest.Source(t)
	sets, _ := graphmap.NewMapper(reg).BlendSets(src)
	aims, issues := graphmap.AimSheets(src, sets)
	if len(issues) > 0 {
		t.Fatalf("aim sheets: %v", issues)
	}
	raw, err := json.Marshal(map[string]any{"blendSets": sets, "aimSheets": aims})
	if err != nil {
		t.Fatal(err)
	}
	store, err := graph.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("graph data: %d aim sheets, %d bytes of sheets and sets", len(aims), len(raw))
	installed := aimsheet.New(func() (string, bool) { r, err := casc.GameRoot(game); return r, err == nil }, nil)
	installed.Block = true
	packed := aimsheet.New(nil, store)
	compared, rein := 0, false
	for text, s := range sets {
		set, err := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		type ask struct{ alias, clip uint64 }
		var asks []ask
		for k, item := range s.Items {
			if item == nil || len(item.Listed) == 0 {
				continue
			}
			if k < len(s.Aliases) {
				asks = append(asks, ask{s.Aliases[k], 0})
			}
			for _, c := range item.Listed {
				asks = append(asks, ask{0, c})
			}
		}
		for _, a := range asks {
			want, got := installed.Sheets(set, a.alias, a.clip), packed.Sheets(set, a.alias, a.clip)
			if len(want) != len(got) {
				t.Fatalf("set %016X alias %X clip %X: %d sheets from the install, %d from the data", set, a.alias, a.clip, len(want), len(got))
			}
			for i := range want {
				samePoses(t, set, want[i], got[i])
				compared++
				if set == guidname.SetReinhardtBlend && got[i].Bones()[0x8C] {
					rein = true
				}
			}
		}
	}
	if compared == 0 || !rein {
		t.Fatalf("compared %d sheets, Reinhardt's barrier bone 0x8C among them: %v", compared, rein)
	}
	t.Logf("compared %d sheets of %d sets", compared, len(sets))
}

func samePoses(t *testing.T, set uint64, want, got *props.Sheet) {
	t.Helper()
	for bone := range want.Bones() {
		for deg := -90; deg <= 90; deg += 5 {
			pitch := float64(deg) * math.Pi / 180
			w, wok := want.At(bone, pitch)
			g, gok := got.At(bone, pitch)
			if wok != gok || w != g {
				t.Fatalf("set %016X bone %X at %d degrees: install %v %+v, data %v %+v", set, bone, deg, wok, w, gok, g)
			}
		}
	}
}

// Catches: a defect while opening the install in the background ending the process and every match on it, or leaving the reader's
// lock held so that the next tick waits for ever.
func TestABackgroundReadThatPanicsEndsOnlyItself(t *testing.T) {
	asked := make(chan struct{})
	r := aimsheet.New(func() (string, bool) { close(asked); panic("a defect") }, nil)
	r.Warm()
	<-asked
	time.Sleep(50 * time.Millisecond)
	if got := r.Sheets(1, 2, 3); got != nil {
		t.Fatalf("sheets %v", got)
	}
}
