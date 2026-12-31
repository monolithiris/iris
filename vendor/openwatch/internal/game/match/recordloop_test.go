// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Graph 0x11A6's record loop (Wait n3 -> n13 -> Switch n5 -> STUStatescriptActionRoundChangeEvent -> n6 -> n3, timeout STUConfigVarGetGameInfoSnapshotInterval read as 0) runs ~1000
// times in one tick when message 0x8D7 comes up (live w103 Numbani 4245). The record (STUStatescriptActionRoundChangeEvent) goes to the host only
// (modeEnder.MatchRecord logs it): it is not a wire record. The client's frames are built once per tick from the snapshot
// (sendModeFrames), so the loop tick must not carry more to the client than any other tick, and the client must still read the
// stage after it (lp1).
func TestTheRecordLoopTickSendsNoMoreThanOtherTicks(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		mapGUID, mode uint64
	}{
		{"Numbani (hybrid)", guidname.MapNumbani, guidname.ModeHybrid},
		{"King's Row (hybrid)", guidname.MapKingsRow, guidname.ModeHybrid},
	}
	for _, c := range cases {
		var (
			mu    sync.Mutex
			lines []string
		)
		game, ok := testDeps(t).Maps.Find(c.mapGUID, c.mode, "Hybrid", false, []int{1, 1})
		if !ok {
			t.Fatalf("%s: not in the map list", c.name)
		}
		a := newBenchWith(t, game, func(d *Deps) { d.Log = recLog{parentRuleLog{t}, &mu, &lines} })
		blue := a.join(1, "blue", 0)
		view := viewOf(t, a, blue)
		red := a.join(2, "red", 1)
		for _, p := range []*Player{blue, red} {
			a.spawn(p)
		}
		if a.m.modePlay.mode == nil {
			t.Fatalf("%s: no mode runner", c.name)
		}
		modeGraph := a.m.modePlay.mode.Graph
		seen := map[*Player]int{}
		loopTick, after := -1, 0
		maxBits, maxModeBits, loopBits, loopModeBits, maxRel, loopRel := 0, 0, 0, 0, 0, 0
		for i := 0; i < 240*62 && (loopTick < 0 || after < 3*62); i++ {
			from, rfrom := len(a.boxes[blue].entities), len(a.boxes[blue].reliable)
			mu.Lock()
			n0 := len(lines)
			mu.Unlock()
			a.step()
			ackMode(a, seen, blue, red)
			if i%125 == 0 && modeStage(a) < 3 {
				_, _ = a.m.SetRemainingTime(blue, 1)
			}
			bitsAll, bitsMode, rel := 0, 0, len(a.boxes[blue].reliable)-rfrom
			for _, u := range a.boxes[blue].entities[from:] {
				n := 0
				if u.Chunk != nil {
					n += u.Chunk.Len()
				}
				if u.Ch2 != nil {
					n += u.Ch2.Len()
				}
				bitsAll += n
				if u.Entity == GameModeEntity {
					bitsMode += n
				}
			}
			mu.Lock()
			records, stopped := 0, false
			for _, l := range lines[n0:] {
				if strings.Contains(l, "match's record") {
					records++
				}
				stopped = stopped || strings.Contains(l, "too many events")
			}
			mu.Unlock()
			if (records > 100 || stopped) && loopTick < 0 {
				loopTick, loopBits, loopModeBits, loopRel = i, bitsAll, bitsMode, rel
				t.Logf("%s: record loop at tick %d: %d records, stage %d; blue got %d chunk bits (mode entity %d), %d reliable messages",
					c.name, i, records, modeStage(a), bitsAll, bitsMode, rel)
				continue
			}
			if loopTick >= 0 {
				after++
			}
			if a.m.modePlay.mode != nil && a.boxes[blue] != nil && blue.modeRemote != nil && blue.modeRemote.stream.Base() != nil {
				maxBits, maxModeBits, maxRel = max(maxBits, bitsAll), max(maxModeBits, bitsMode), max(maxRel, rel)
			}
		}
		if loopTick < 0 {
			mu.Lock()
			all := 0
			for _, l := range lines {
				if strings.Contains(l, "match's record") || strings.Contains(l, "too many") {
					all++
				}
			}
			mu.Unlock()
			t.Logf("%s: no record loop within the run (stage %d, %d record/limit lines in all)", c.name, modeStage(a), all)
			continue
		}
		stage := view.Var(GameModeEntity, modeGraph, 0x3B)
		t.Logf("%s: other ticks after the full frame: max %d chunk bits (mode entity %d), %d reliable messages; client 0x3B %v, server stage %d, gaveUp %v",
			c.name, maxBits, maxModeBits, maxRel, stage, modeStage(a), blue.modeRemote != nil && blue.modeRemote.gaveUp)
		if loopModeBits > maxModeBits && loopModeBits > 2048 {
			t.Errorf("%s: the loop tick sent %d bits of the mode entity, more than any other tick (%d)", c.name, loopModeBits, maxModeBits)
		}
		if loopRel > maxRel && loopRel > 8 {
			t.Errorf("%s: the loop tick sent %d reliable messages, more than any other tick (%d)", c.name, loopRel, maxRel)
		}
		if loopBits >= 16383*4 {
			t.Errorf("%s: the loop tick sent %d chunk bits", c.name, loopBits)
		}
		if blue.modeRemote == nil || blue.modeRemote.gaveUp {
			t.Errorf("%s: the mode entity's full frame was dropped", c.name)
		}
		if s := expr.ToFloat(stage, -1); s <= 0 {
			t.Errorf("%s: after the record loop the client reads stage %v (server %d)", c.name, stage, modeStage(a))
		}
	}
}
