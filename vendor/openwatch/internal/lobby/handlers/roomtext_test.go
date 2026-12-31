// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"strings"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// Catches: a slur or a curse word that reaches others in a custom room's first name, a team's name, its description by the editor,
// Start or a shared code, or in a group's title, and one of these texts kept without a limit (#750).
func TestRoomAndGroupTextsHaveTheirBadWordsAsAsterisks(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Fag Game")
	a.Expect(jamgroups.CustomGames, 23310)
	a.Send(jamgroups.GameRequest, 24019, jamcodec.Message{"+0x78": uint64(2), "+0x80": "Shit team", "+0xA8": uint64(0)})
	settled(a)
	room := f.room(a)
	if name := jamcodec.StringAt(jamcodec.MessageAt(room.Settings, "+0x128"), "+0x48"); name != "*** Game" {
		t.Errorf("the new room is named %q", name)
	}
	if name := room.Teams[0].Name; name != "**** team" {
		t.Errorf("Team 1 is named %q", name)
	}

	description := func() string { return jamcodec.StringAt(f.room(a).Settings, "+0x218") }
	settings := jamcodec.Clone(room.Settings).(jamcodec.Message)
	settings["+0x218"] = "no fags, " + strings.Repeat("ok ", 5000)
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	settled(a)
	if got := description(); !strings.HasPrefix(got, "no ****, ok") || len(got) > 1024 {
		t.Errorf("the editor's description is kept with %d bytes: %.20q", len(got), got)
	}
	upload := func(kind uint64, text string) {
		sent := jamcodec.Clone(room.Settings).(jamcodec.Message)
		maps, modes := jamcodec.ListAt(sent, "+0x0"), jamcodec.ListAt(sent, "+0x18")
		sent["+0x218"], sent["+0x0"], sent["+0x18"] = text, []any{}, []any{}
		a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": kind, "+0x7C": int64(-1), "+0xB0": sent, "+0x408": true})
		for _, m := range maps {
			a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": m, "+0x1B8": true})
		}
		for i, m := range modes {
			a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": m, "+0x1B0": i < len(modes)-1})
		}
		settled(a)
	}
	upload(1, "shit rules")
	if got := description(); got != "**** rules" {
		t.Errorf("Start's description is %q", got)
	}

	upload(2, "shit code")
	f.h.Server.LockState()
	codes := slices.Clone(a.account.Profile.SettingsCodes)
	f.h.Server.UnlockState()
	if len(codes) != 1 {
		t.Fatalf("%d codes were shared, want 1", len(codes))
	}
	header, err := f.h.Server.Schemas.Decode(jamgroups.CustomPresets, 40901, codes[0].Data, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := jamcodec.StringAt(jamcodec.MessageAt(header, "+0xB8"), "+0x218"); got != "**** code" {
		t.Errorf("the shared code's description is %q", got)
	}

	b := f.login("Bravo")
	b.Send(jamgroups.GroupFinder, 52201, jamcodec.Message{"+0x78": jamcodec.Message{"+0x80": []any{services.AnySlot}, "+0xA0": "no retards"}})
	settled(b)
	f.h.Server.LockState()
	title := jamcodec.StringAt(f.h.Server.Social.PartyOf(b.account).Listing, "+0xA0")
	f.h.Server.UnlockState()
	if title != "no *******" {
		t.Errorf("the group is titled %q", title)
	}
}

// Catches: a code shared before the filter that shows its bad words in the browser, or gives them to the room that imports it (#750).
func TestACodeSharedBeforeTheFilterHasItsBadWordsAsAsterisks(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	for _, p := range []*player{a, b} {
		createRoom(p, "Room")
		p.Expect(jamgroups.MatchLobby, 53002)
	}
	code := shareRoom(f, a)
	f.h.Server.LockState()
	shared := &a.account.Profile.SettingsCodes[0]
	header, err := f.h.Server.Schemas.Decode(jamgroups.CustomPresets, 40901, shared.Data, true)
	if err == nil {
		settings := jamcodec.MessageAt(header, "+0xB8")
		settings["+0x218"], jamcodec.MessageAt(settings, "+0x128")["+0x48"] = "shit rules", "Fag Game"
		shared.Data, err = f.h.Server.Schemas.Encode(jamgroups.CustomPresets, 40901, header)
	}
	f.h.Server.UnlockState()
	if err != nil {
		t.Fatal(err)
	}

	b.Send(jamgroups.BrowserOut, 40700, jamcodec.Message{})
	entries := jamcodec.ListAt(b.Expect(jamgroups.GameBrowser, 40600).Value, "+0x88")
	if len(entries) != 1 {
		t.Fatalf("All Games has %d codes, want 1", len(entries))
	}
	entry := entries[0].(jamcodec.Message)
	if link, name := jamcodec.StringAt(jamcodec.MessageAt(entry, "+0x0"), "+0x48"), jamcodec.StringAt(entry, "+0xA8"); link != "*** Game" || name != "*** Game" {
		t.Errorf("the browser names the code %q and %q", link, name)
	}
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	settled(b)
	if got := jamcodec.StringAt(f.room(b).Settings, "+0x218"); got != "**** rules" {
		t.Errorf("the importing room's description is %q", got)
	}
}
