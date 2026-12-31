// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestTheWorkshopBrowserFilterFollowsEditsAndImports(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	settingsOnly, _, found := strings.Cut(retailExport, "rule(")
	if !found {
		t.Fatal("retail fixture has no rules")
	}
	settingsOnly += "// rule(\"A comment is not a Workshop rule\")\n"
	for key, text := range map[string]string{"REAL1": retailExport, "PLAIN": settingsOnly} {
		if err := os.WriteFile(codes.Path(key), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a, b, viewer := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	createRoom(a, "Editor")
	a.Expect(jamgroups.MatchLobby, 53002)
	createRoom(b, "Other")
	b.Expect(jamgroups.MatchLobby, 53002)

	rooms := func(filter uint64, want ...string) {
		t.Helper()
		viewer.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{"+0x78": jamcodec.Message{"+0x6C": filter}})
		var names []string
		for _, raw := range jamcodec.ListAt(viewer.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88") {
			names = append(names, jamcodec.StringAt(jamcodec.MessageAt(raw.(jamcodec.Message), "+0x0"), "+0x100"))
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Fatalf("Workshop filter %d got rooms %v, want %v", filter, names, want)
		}
	}
	importCode := func(p *player, code string) {
		p.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
		p.Expect(jamgroups.CustomPresets, 40901)
		p.Flush()
	}

	rooms(0, "Editor", "Other")
	rooms(1, "Editor", "Other")
	rooms(2)
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x168": pasteTestPart, "+0x190": uint64(1)})
	a.Flush()
	rooms(0, "Editor", "Other")
	rooms(1, "Other")
	rooms(2, "Editor")

	importCode(b, shareRoom(f, a))
	rooms(2, "Editor", "Other")
	importCode(b, "PLAIN")
	rooms(1, "Other")
	rooms(2, "Editor")

	importCode(a, "REAL1")
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": roomSettingsOf(f, a)})
	a.Flush()
	rooms(2, "Editor")
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x190": uint64(1), "+0x168": ""})
	a.Flush()
	rooms(1, "Editor", "Other")
	rooms(2)

	uploadStart := func(more bool) {
		a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{
			"+0x78": uint64(1), "+0x7C": int64(-1), "+0xB0": roomSettingsOf(f, a), "+0x408": more,
		})
	}
	uploadStart(true)
	a.Send(jamgroups.CustomLaunch, 40807, jamcodec.Message{"+0x190": uint64(1), "+0x168": pasteTestPart})
	a.Flush()
	rooms(2, "Editor")
	uploadStart(false)
	a.Flush()
	rooms(2, "Editor")
	uploadStart(true)
	a.Send(jamgroups.CustomLaunch, 40807, jamcodec.Message{"+0x190": uint64(1), "+0x168": ""})
	a.Flush()
	rooms(1, "Editor", "Other")
	rooms(2)
	if spec := startedSpec(f, a); spec.Workshop != "" || len(spec.WorkshopNative) != 0 {
		t.Fatal("Start restored a cleared import")
	}
}

func TestTheBrowserLocalizesOnlyASingleModeRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, viewer := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Modes")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := roomSettingsOf(f, a)
	var escorts []any
	var control jamcodec.Message
	for _, raw := range jamcodec.ListAt(settings, "+0x0") {
		entry := raw.(jamcodec.Message)
		switch jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x0"), "+0xB0") {
		case guidname.ModeEscort:
			escorts = append(escorts, entry)
		case guidname.ModeControl:
			control = entry
		}
	}
	if len(escorts) < 2 || control == nil {
		t.Fatal("default room lacks Escort and Control")
	}
	check := func(wantName, wantCount uint64, maps ...any) {
		t.Helper()
		settings["+0x0"] = maps
		a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
		a.Flush()
		viewer.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
		entries := jamcodec.ListAt(viewer.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
		if len(entries) != 1 {
			t.Fatalf("got %d browser rows, want 1", len(entries))
		}
		row := jamcodec.MessageAt(entries[0].(jamcodec.Message), "+0x0")
		if name, count := jamcodec.UintAt(row, "+0xC0"), jamcodec.UintAt(row, "+0xCE"); name != wantName || count != wantCount {
			t.Fatalf("got label %016X for %d modes, want %016X for %d", name, count, wantName, wantCount)
		}
	}
	check(0x0DE0000000005838, 1, escorts[:2]...)
	check(0, 2, escorts[0], control)
}
