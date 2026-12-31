// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestTheBrowsersCodeCountsOnlyRoomsThePlayerMayFind(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	public, private, viewer := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	createRoom(public, "Public")
	public.Expect(jamgroups.MatchLobby, 53002)
	code := shareRoom(f, public)

	createRoom(private, "Private")
	private.Expect(jamgroups.MatchLobby, 53002)
	for _, p := range []*player{private, viewer} {
		p.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
		p.Expect(jamgroups.CustomPresets, 40901)
		p.Flush()
	}
	settings := roomSettingsOf(f, private)
	flags := jamcodec.MessageAt(settings, "+0xD8")
	flags["+0x49"], flags["+0x4A"], flags["+0x4D"] = false, false, false
	private.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	private.Flush()

	link := jamcodec.Message{"+0x70": code}
	viewer.Send(jamgroups.BrowserOut, 40704, jamcodec.Message{"+0x78": link, "+0x110": true})
	viewer.Expect(jamgroups.GameBrowser, 40604)
	viewer.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{"+0x78": jamcodec.Message{"+0x70": []any{code}}})
	if got := len(jamcodec.ListAt(viewer.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")); got != 1 {
		t.Fatalf("the search gave %d rooms for the code, want one visible room", got)
	}
	for _, pair := range [][2]uint32{{40700, 40600}, {40701, 40601}, {40702, 40602}} {
		viewer.Send(jamgroups.BrowserOut, pair[0], jamcodec.Message{})
		entries := jamcodec.ListAt(viewer.Expect(jamgroups.GameBrowser, pair[1]).Value, "+0x88")
		if len(entries) != 1 {
			t.Fatalf("code list %d returned %d entries, want 1", pair[1], len(entries))
		}
		if got := jamcodec.IntAt(entries[0].(jamcodec.Message), "+0xA0"); got != 1 {
			t.Errorf("code list %d counted %d rooms, want 1", pair[1], got)
		}
	}
	private.Send(jamgroups.BrowserOut, 40700, jamcodec.Message{})
	entries := jamcodec.ListAt(private.Expect(jamgroups.GameBrowser, 40600).Value, "+0x88")
	if len(entries) != 1 || jamcodec.IntAt(entries[0].(jamcodec.Message), "+0xA0") != 2 {
		t.Fatalf("the private room's owner should see both rooms for the code, got %v", entries)
	}
}
