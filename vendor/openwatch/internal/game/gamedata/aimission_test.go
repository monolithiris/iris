// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

func testGameExe(t testing.TB) string {
	t.Helper()
	exe := os.Getenv("OW_CLIENT_EXE")
	if exe == "" {
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				t.Skip("no OW_CLIENT_EXE and no local/game_path.txt")
			}
			dir = parent
		}
		raw, err := os.ReadFile(filepath.Join(dir, "local", "game_path.txt"))
		if err != nil {
			t.Skip("no OW_CLIENT_EXE and no local/game_path.txt")
		}
		exe = strings.TrimSpace(string(raw))
	}
	if _, err := casc.GameRoot(exe); err != nil {
		t.Skip(err)
	}
	return exe
}

// missionRecords exposes the mode and its mission definition without unrelated graph roots.
type missionRecords struct {
	*Source
	mode    uint64
	mission uint64
}

func (s missionRecords) OfType(typ uint64) []uint64 {
	switch typ {
	case graphmap.TypeMode:
		return []uint64{s.mode}
	case graphmap.TypeMissionDefinition:
		return []uint64{s.mission}
	default:
		return nil
	}
}

// Storm Rising's achievement graphs are collected with its mode: 0x194D (the nine criteria, Tempest 4CA0 to Thunderstorm
// 88E9), 0x1951 (the win stats 0x682, 0x684) and 0x197B (the win broadcast 0x7EC) are reached through its mission definition.
func TestStormRisingsMissionScriptsAreCollectedWithTheMode(t *testing.T) {
	root, _, err := installBuild(testGameExe(t))
	if err != nil {
		t.Skip(err)
	}
	src, err := OpenSource(root)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	res, err := graphmap.NewMapper(reg).Collect(missionRecords{src, guidname.ModeStormRising, 0x0308000000000001}, nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[int]bool{}
	for _, g := range res.Graphs {
		have[g["index"].(int)] = true
	}
	if !have[0x19A3] {
		t.Fatalf("the mode's own graph 0x19A3 is not collected (%d graphs): the mode record is not read", len(have))
	}
	for _, index := range []int{0x194D, 0x1950, 0x1951, 0x1952, 0x197B} {
		if !have[index] {
			t.Errorf("graph %#x is not collected with Storm Rising", index)
		}
	}
	t.Logf("%d graphs in Storm Rising's closure", len(have))
}
