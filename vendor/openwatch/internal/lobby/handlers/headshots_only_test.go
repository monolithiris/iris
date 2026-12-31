// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestReceiveHeadshotsOnlyEditorSettingReachesTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	p := f.login("Alpha")
	createRoom(p, "Room")
	p.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, p)
	teams := jamcodec.ListAt(mode, "+0xC0")
	teams[1].(jamcodec.Message)["+0x18"] = []any{
		jamcodec.Message{"+0x0": uint64(1), "+0x4": uint64(0x254A), "+0x6": uint64(gamehost.SettingBool)},
	}
	p.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": mode, "+0x1B0": false})
	p.Expect(jamgroups.CustomGames, 23314)
	spec := startedSpec(f, p)
	want := []gamehost.HeroSetting{{ID: 0x254A, Kind: gamehost.SettingBool, Bits: 1}}
	if !slices.Equal(spec.HeroSettings[1].General, want) || len(spec.HeroSettings[0].General) != 0 {
		t.Fatalf("editor passed %+v, want Receive Headshots Only on team 2 alone", spec.HeroSettings)
	}
}

func TestImportReceiveHeadshotsOnlyPassesTheSettingToTheMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	text := strings.Replace(retailExport, "Ultimate Generation: 200%", "Receive Headshots Only: Enabled", 1)
	if err := os.WriteFile(codes.Path("HS254"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	p := f.login("Alpha")
	createRoom(p, "Room")
	p.Expect(jamgroups.MatchLobby, 53002)
	p.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "HS254", "+0xA0": false})
	header := p.Expect(jamgroups.CustomPresets, 40901).Value
	if got := jamcodec.UintAt(header, "+0x78"); got != 2 {
		t.Fatalf("import response kind %d, want settings", got)
	}
	mapEntry := jamcodec.MessageAt(p.Expect(jamgroups.CustomPresets, 40902).Value, "+0x78")
	mode := jamcodec.MessageAt(p.Expect(jamgroups.CustomPresets, 40903).Value, "+0x78")
	settings := jamcodec.Clone(jamcodec.MessageAt(header, "+0xB8")).(jamcodec.Message)
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	p.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0xB0": settings, "+0x408": true})
	p.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": mapEntry, "+0x1B8": true})
	p.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": mode, "+0x1B0": false})
	p.Flush()
	spec := startedSpec(f, p)
	want := gamehost.HeroSetting{ID: 0x254A, Kind: gamehost.SettingBool, Bits: 1}
	for i, settings := range spec.HeroSettings {
		if !slices.Contains(settings.General, want) {
			t.Errorf("team %d imported settings %+v, want %+v", i+1, settings.General, want)
		}
	}
}
