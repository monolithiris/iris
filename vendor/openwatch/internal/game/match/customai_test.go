// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"path/filepath"
	"reflect"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func TestCustomFreeForAllBotsUseDistinctSpawnPoints(t *testing.T) {
	t.Parallel()
	a, _ := deathmatchBench(t, 1, nil)
	a.m.custom.On = true
	first := gamehost.AISpec{ID: 1, Hero: guidname.HeroSoldier76, Team: 0, Difficulty: 2}
	second := gamehost.AISpec{ID: 2, Hero: guidname.HeroSoldier76, Team: 1, Difficulty: 2}
	replacement := gamehost.AISpec{ID: 3, Hero: guidname.HeroSoldier76, Team: 0, Difficulty: 2}
	var retained *Player
	for _, tc := range []struct {
		name string
		ai   []gamehost.AISpec
	}{
		{"initial roster", []gamehost.AISpec{first, second}},
		{"replace first bot", []gamehost.AISpec{second, replacement}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.m.SetAI(tc.ai)
			bots := a.m.heroBots()
			if len(bots) != 2 {
				t.Fatalf("room has %d bots, want two", len(bots))
			}
			byID := map[uint64]*Player{bots[0].bot.customAI: bots[0], bots[1].bot.customAI: bots[1]}
			for _, want := range tc.ai {
				if b := byID[want.ID]; b == nil || !b.hasBody {
					t.Fatalf("room AI %d has no body", want.ID)
				}
			}
			if retained != nil && byID[second.ID] != retained {
				t.Fatal("replacing the first bot recreated the second")
			}
			retained = byID[second.ID]
			if at := bots[0].feet(); at == bots[1].feet() {
				t.Fatalf("both FFA bots spawned at %v", at)
			}
		})
	}
}

// Catches: an AI player the room's owner added or removed while the match played missing from its input recording, so the replay
// plays on without it; a hero or an id read back as a rounded number (a real room's ids, from 0x7A00000000000001, all become the
// same one).
func TestARecordingHoldsTheRoomsAIChanges(t *testing.T) {
	game := practice([2]int{1, 1})
	dir := t.TempDir()
	room := Custom{On: true}
	a := recordedBench(t, game, 7, room, func(d *Deps) { d.InputsDir = dir })
	want := []gamehost.AISpec{{ID: 0x7A00000000000001, Hero: guidname.HeroSoldier76, Team: 1, Difficulty: 2}, {ID: 0x7A00000000000002, Hero: guidname.HeroTracer, Team: 0, Difficulty: 3}}
	a.m.SetAI(want)
	a.m.SetAI(want[1:])
	a.m.inputs.close()
	files, err := filepath.Glob(filepath.Join(dir, "*-inputs.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("recordings %v, %v", files, err)
	}
	run := &replayRun{a: recordedBench(t, game, 7, room, func(d *Deps) { d.InputsDir = t.TempDir() })}
	var got [][]gamehost.AISpec
	for _, l := range readReplayLines(t, files[0]) {
		if l["t"] == "ai" {
			run.feed(t, "ai", l)
			got = append(got, run.a.m.custom.AI)
		}
	}
	if !reflect.DeepEqual(got, [][]gamehost.AISpec{want, want[1:]}) {
		t.Errorf("the replay's AI players are %+v, want %+v and then %+v", got, want, want[1:])
	}
}
