// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

// presets is the account's saved presets, read under the state lock.
func (f *fixture) presets(a *accounts.Account) []accounts.CustomPreset {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	return append([]accounts.CustomPreset(nil), a.Profile.CustomPresets...)
}

func TestRoomStartCarriesTheSelectedPremadeRuleset(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	want := jamcodec.UintAt(mode, "+0xA8")
	if want == 0 {
		t.Fatal("test room has no premade ruleset")
	}
	if got := startedSpec(f, a).PremadeRuleset; got != want {
		t.Fatalf("match ruleset %#x, want the room's %#x", got, want)
	}
}

// Save uploads the room's settings as 40802 of kind 0 and names them with 40808; showing the presets asks for them
// with 40800, and 40901 and its parts send them back. Delete (40801) forgets them.
func TestASavedPresetIsSentBackAndDeleted(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps, modes := jamcodec.ListAt(settings, "+0x0"), jamcodec.ListAt(settings, "+0x18")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	roomMaps := len(jamcodec.ListAt(f.room(a).Settings, "+0x0"))

	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(0), "+0x7C": uint64(7), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": true})
	a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": modes[0], "+0x1B0": false})
	a.Send(jamgroups.CustomLaunch, 40808, jamcodec.Message{"+0x78": uint64(7), "+0x80": "Mine"})
	a.Flush()
	if got := f.presets(a.account); len(got) != 1 || got[0].ID != 7 || got[0].Name != "Mine" || got[0].Data == nil {
		t.Fatalf("got presets %+v, want preset 7 named Mine with its settings", got)
	}
	if got := len(jamcodec.ListAt(f.room(a).Settings, "+0x0")); got != roomMaps {
		t.Fatalf("got %d maps in the room after a preset's save, want its %d: a save is not Start", got, roomMaps)
	}

	a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": uint64(7), "+0x7C": false})
	header := a.Expect(jamgroups.CustomPresets, 40901).Value
	if dc := jamcodec.StringAt(jamcodec.MessageAt(header, "+0xB8"), "+0x1F0"); dc != "" {
		t.Fatalf("got the preset's data center %q, want any (empty): the client warns of one it does not know", dc)
	}
	if jamcodec.UintAt(header, "+0x78") != 0 || jamcodec.UintAt(header, "+0xA8") != 7 {
		t.Fatalf("got kind %d, id %d; want preset 7 (kind 0)", jamcodec.UintAt(header, "+0x78"), jamcodec.UintAt(header, "+0xA8"))
	}
	mapPart := a.Expect(jamgroups.CustomPresets, 40902).Value
	if got, want := jamcodec.UintAt(jamcodec.MessageAt(mapPart, "+0x78"), "+0x138"), jamcodec.UintAt(maps[0].(jamcodec.Message), "+0x138"); got != want {
		t.Fatalf("got map %X, want the saved map %X", got, want)
	}
	a.Expect(jamgroups.CustomPresets, 40903)
	a.Expect(jamgroups.CustomPresets, 40906) // the Workshop part's lists, then its text, which ends the preset
	if last := a.Expect(jamgroups.CustomPresets, 40906).Value; last["+0x191"] != false {
		t.Fatal("the last part does not end the preset")
	}

	a.Send(jamgroups.CustomLaunch, 40801, jamcodec.Message{"+0x78": uint64(7)})
	a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": uint64(7), "+0x7C": false})
	for _, m := range a.Flush() {
		if m.CRC == jamgroups.CustomPresets {
			t.Fatalf("got %d for a deleted preset, want nothing", m.ID)
		}
	}
	if got := f.presets(a.account); len(got) != 0 {
		t.Fatalf("got presets %+v after Delete, want none", got)
	}
}

// Share Code uploads the room's settings as 40802 of kind 2 and gets a code (40913), which the room's identity names;
// another player's Import Code (40809) gets the settings back as 40901 of kind 2, and an unknown code 40912.
func TestASharedCodeImportsTheSettings(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(2), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": false})
	shared := a.Expect(jamgroups.CustomPresets, 40913).Value
	code := jamcodec.StringAt(shared, "+0x78")
	if len(code) != 5 || jamcodec.UintAt(shared, "+0xA1") != 0 || !strings.ContainsRune(code, 'U') {
		t.Fatalf("got the share %v, want a five-character code with a U (never in Blizzard's) and no error", shared)
	}
	if got := jamcodec.StringAt(jamcodec.MessageAt(f.room(a).Settings, "+0x128"), "+0x70"); got != code {
		t.Fatalf("got the room's code %q, want %q", got, code)
	}
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": strings.ToLower(code), "+0xA0": false})
	header := b.Expect(jamgroups.CustomPresets, 40901).Value
	if jamcodec.UintAt(header, "+0x78") != 2 || jamcodec.StringAt(header, "+0x80") != code {
		t.Fatalf("got kind %d and code %q, want the link of code %s", jamcodec.UintAt(header, "+0x78"), jamcodec.StringAt(header, "+0x80"), code)
	}
	b.Expect(jamgroups.CustomPresets, 40902)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "NOPE1", "+0xA0": false})
	if got := jamcodec.StringAt(b.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "NOPE1" {
		t.Fatalf("got the failed code %q, want NOPE1", got)
	}
	// a code with a U is this server's: one no profile has fails at once, with no workshop.codes fetch
	b.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "UNONE", "+0xA0": false})
	if got := jamcodec.StringAt(b.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "UNONE" {
		t.Fatalf("got the failed code %q, want UNONE", got)
	}
}

// Catches: Share Code waiting for ever when the room has Workshop rules (live 2026-11-09). Then the last map or mode says
// more follows and the rules come one a 40806, the last with +0x1D1 false; nothing took them, so the upload never ended.
// The rules are kept with the code, and an import sends them back as 40905 before the Workshop part (40906).
func TestASharedCodeKeepsItsWorkshopRules(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(0x1CA9B786, 40802, jamcodec.Message{"+0x78": uint64(2), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	a.Send(0x1CA9B786, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": true})
	a.Send(0x1CA9B786, 40806, jamcodec.Message{"+0x150": jamcodec.Message{"+0x0": "First"}, "+0x1D0": uint64(0), "+0x1D1": true})
	a.Send(0x1CA9B786, 40806, jamcodec.Message{"+0x150": jamcodec.Message{"+0x0": "Second"}, "+0x1D0": uint64(4), "+0x1D1": false})
	shared := a.Expect(jamgroups.CustomPresets, 40913).Value
	code := jamcodec.StringAt(shared, "+0x78")
	if jamcodec.UintAt(shared, "+0xA1") != 0 {
		t.Fatalf("got the share %v, want no error", shared)
	}
	b.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	var names []string
	for len(names) < 2 {
		names = append(names, jamcodec.StringAt(jamcodec.MessageAt(b.Expect(jamgroups.CustomPresets, 40905).Value, "+0x150"), "+0x0"))
	}
	if names[0] != "First" || names[1] != "Second" {
		t.Fatalf("got the rules %v back, want [First Second]", names)
	}
	b.Expect(jamgroups.CustomPresets, 40906)
}

// Start's upload (kind 1, id -1) is kept as the last settings, which 40800 {-1, true} asks for: 40901 of kind 1.
func TestStartsSettingsComeBackAsTheLastSettings(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": false})
	a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": int64(-1), "+0x7C": true})
	if header := a.Expect(jamgroups.CustomPresets, 40901).Value; jamcodec.UintAt(header, "+0x78") != 1 {
		t.Fatalf("got kind %d, want the last settings (1)", jamcodec.UintAt(header, "+0x78"))
	}
}

// Last settings saved while Allow Players Who Are In Queue was off by default come back with it on: Create sends them for a new
// room. Off in later ones is the player's choice and stays.
func TestOldLastSettingsLetQueuedPlayersIn(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"], settings["+0x1EE"] = []any{}, []any{}, false
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": false})
	queued := func() any {
		a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": int64(-1), "+0x7C": true})
		return jamcodec.MessageAt(a.Expect(jamgroups.CustomPresets, 40901).Value, "+0xB8")["+0x1EE"]
	}
	if got := queued(); got != false {
		t.Fatalf("got %v back, want the player's own off", got)
	}
	f.h.Server.LockState()
	a.account.Profile.LastCustomQueue = false // as a profile saved before
	f.h.Server.UnlockState()
	if got := queued(); got != true {
		t.Fatalf("got %v from old last settings, want on", got)
	}
}

// shareRoom shares the room's settings and returns the code.
func shareRoom(f *fixture, a *player) string {
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(2), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": false})
	return jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40913).Value, "+0x78")
}

// codesIn are the codes of one of the browser's lists.
func codesIn(p *player, request, answer uint32) []string {
	p.Send(jamgroups.BrowserOut, request, jamcodec.Message{})
	var out []string
	for _, raw := range jamcodec.ListAt(p.Expect(jamgroups.GameBrowser, answer).Value, "+0x88") {
		out = append(out, jamcodec.StringAt(jamcodec.MessageAt(raw.(jamcodec.Message), "+0x0"), "+0x70"))
	}
	return out
}

// The browser's lists: All Games has the codes rooms play, Recent the codes the player imported, Favorites the ones
// the player marked (40704, answered by 40604).
func TestTheBrowserListsTheCodes(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	code := shareRoom(f, a)
	if got := codesIn(b, 40700, 40600); !slices.Equal(got, []string{code}) {
		t.Fatalf("got All Games %v, want %s", got, code)
	}
	if got := codesIn(b, 40702, 40602); len(got) != 0 {
		t.Fatalf("got Recent %v before an import, want none", got)
	}
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	if got := codesIn(b, 40702, 40602); !slices.Equal(got, []string{code}) {
		t.Fatalf("got Recent %v, want the imported %s", got, code)
	}
	link := jamcodec.Message{"+0x70": code}
	b.Send(jamgroups.BrowserOut, 40704, jamcodec.Message{"+0x78": link, "+0x110": true, "+0x111": false})
	if got := jamcodec.IntAt(b.Expect(jamgroups.GameBrowser, 40604).Value, "+0x78"); got != 0 {
		t.Fatalf("got favorite result %d, want 0", got)
	}
	if got := codesIn(b, 40701, 40601); !slices.Equal(got, []string{code}) {
		t.Fatalf("got Favorites %v, want %s", got, code)
	}
	b.Send(jamgroups.BrowserOut, 40704, jamcodec.Message{"+0x78": link, "+0x110": false, "+0x111": false})
	b.Expect(jamgroups.GameBrowser, 40604)
	if got := codesIn(b, 40701, 40601); len(got) != 0 {
		t.Fatalf("got Favorites %v after the unmark, want none", got)
	}
}

// An edit's map list holds one entry per map-mode pair, and newly added modes may have ruleset 0 (+0xA8).
// The room keeps every entry the edit sends.
func TestAnEditKeepsAMapInTwoModesAndModesWithoutARuleset(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := roomSettingsOf(f, a)
	first := jamcodec.ListAt(settings, "+0x0")[0].(jamcodec.Message)
	inMode := func(mode uint64) jamcodec.Message {
		entry := jamcodec.Clone(first).(jamcodec.Message)
		jamcodec.MessageAt(entry, "+0x0")["+0xB0"] = mode
		return entry
	}
	clientMode := func(mode uint64) jamcodec.Message {
		return jamcodec.Message{"+0xA8": uint64(0), "+0xB0": mode, "+0x108": uint8(1), "+0xC0": []any{
			jamcodec.Message{"+0x60": uint8(0), "+0x61": uint8(6)}, jamcodec.Message{"+0x60": uint8(1), "+0x61": uint8(6)},
		}}
	}
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": inMode(guidname.ModeDeathmatch), "+0x1B8": true})
	a.Send(jamgroups.GameRequest, 24009, jamcodec.Message{"+0x78": inMode(guidname.ModeTeamDeathmatch), "+0x1B8": true})
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": clientMode(guidname.ModeDeathmatch), "+0x1B0": true})
	a.Send(jamgroups.GameRequest, 24010, jamcodec.Message{"+0x78": clientMode(guidname.ModeTeamDeathmatch), "+0x1B0": false})
	a.Flush()
	room := f.room(a)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	var maps, modes []uint64
	for _, raw := range jamcodec.ListAt(room.Settings, "+0x0") {
		maps = append(maps, jamcodec.UintAt(jamcodec.MessageAt(raw.(jamcodec.Message), "+0x0"), "+0xB0"))
	}
	for _, raw := range jamcodec.ListAt(room.Settings, "+0x18") {
		modes = append(modes, jamcodec.UintAt(raw.(jamcodec.Message), "+0xB0"))
	}
	want := []uint64{guidname.ModeDeathmatch, guidname.ModeTeamDeathmatch}
	if !slices.Equal(maps, want) || !slices.Equal(modes, want) {
		t.Fatalf("the room kept the map in modes %X and the modes %X, want both of %X", maps, modes, want)
	}
}

// An upload that never ended (its last part did not come) leaves nothing to the next one: a share after it keeps its
// own rules alone.
func TestAnUploadThatNeverEndedLeavesNoRulesToTheNext(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	share := func(rule string) {
		a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(2), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
		a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": true})
		a.Send(jamgroups.CustomLaunch, 40806, jamcodec.Message{"+0x150": jamcodec.Message{"+0x0": rule}, "+0x1D1": rule == "Stale"})
	}
	share("Stale") // its last rule never comes
	share("Own")
	code := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40913).Value, "+0x78")
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	var rules []string
	for _, m := range b.Flush() {
		if m.CRC == jamgroups.CustomPresets && m.ID == 40905 {
			rules = append(rules, jamcodec.StringAt(jamcodec.MessageAt(m.Value, "+0x150"), "+0x0"))
		}
	}
	if !slices.Equal(rules, []string{"Own"}) {
		t.Fatalf("got the code's rules %v, want [Own]", rules)
	}
}

// A saved preset loads back as it was saved: its maps, its modes, a hero's own settings on their team, its rules and its
// Workshop part's text.
func TestASavedPresetLoadsBackWhole(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	_, mode := chosenMode(f, a)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	mapEntry := jamcodec.ListAt(settings, "+0x0")[0]
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(0), "+0x7C": uint64(3), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": mapEntry, "+0x1B8": true})
	a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": mode, "+0x1B0": true})
	a.Send(jamgroups.CustomLaunch, 40805, jamcodec.Message{"+0x78": genjiItem(), "+0x98": uint64(0), "+0x9C": uint64(1), "+0xA0": true})
	a.Send(jamgroups.CustomLaunch, 40806, jamcodec.Message{"+0x150": jamcodec.Message{"+0x0": "Rule"}, "+0x1D1": true})
	a.Send(jamgroups.CustomLaunch, 40807, jamcodec.Message{"+0x168": "text", "+0x190": uint64(1), "+0x191": false})
	a.Flush()
	a.Send(jamgroups.CustomLaunch, 40800, jamcodec.Message{"+0x78": uint64(3), "+0x7C": false})
	var maps, modes, rules int
	var hero jamcodec.Message
	text := ""
	for _, m := range a.Flush() {
		switch {
		case m.CRC != jamgroups.CustomPresets:
		case m.ID == 40902:
			maps++
		case m.ID == 40903:
			modes++
		case m.ID == 40904:
			hero = m.Value
		case m.ID == 40905:
			rules++
		case m.ID == 40906 && jamcodec.StringAt(m.Value, "+0x168") != "":
			text = jamcodec.StringAt(m.Value, "+0x168")
		}
	}
	if maps != 1 || modes != 1 || rules != 1 || text != "text" {
		t.Fatalf("got %d maps, %d modes, %d rules and text %q back, want 1, 1, 1 and the saved text", maps, modes, rules, text)
	}
	if jamcodec.UintAt(jamcodec.MessageAt(hero, "+0x78"), "+0x18") != 0x29 || jamcodec.UintAt(hero, "+0x9C") != 1 {
		t.Fatalf("got the hero part %v, want Genji's settings on team 2", hero)
	}
}

// Room privacy ("Open Custom Game To") changes only via 24008 edits, not via 40802 settings uploads
// (autosave, save, or share).
func TestOnlyAnEditChangesWhoMayFindTheRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	inviteOnly := func() jamcodec.Message {
		settings := roomSettingsOf(f, a)
		flags := jamcodec.MessageAt(settings, "+0xD8")
		flags["+0x49"], flags["+0x4A"], flags["+0x4D"] = false, false, false
		return settings
	}
	everyone := func() bool {
		room := f.room(a)
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		return jamcodec.MessageAt(room.Settings, "+0xD8")["+0x4D"] == true
	}
	settings := inviteOnly()
	maps := jamcodec.ListAt(settings, "+0x0")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(1), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": false})
	a.Flush()
	if !everyone() {
		t.Fatal("an upload made the room Invite Only")
	}
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": inviteOnly()})
	a.Flush()
	if everyone() {
		t.Fatal("the owner's Invite Only did not reach the room")
	}
}

// A name (40808) for a preset the server kept no settings of (its save was refused) makes no preset: one would show in
// the list with nothing to fetch.
func TestANameWithoutSettingsMakesNoPreset(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	a.Send(jamgroups.CustomLaunch, 40808, jamcodec.Message{"+0x78": uint64(9), "+0x80": "Empty"})
	a.Flush()
	if got := f.presets(a.account); len(got) != 0 {
		t.Fatalf("got presets %+v, want none for a name without settings", got)
	}
}

// Deleting an account leaves no stale SharedCodes entry that resurrects a ghost profile on import (R2-H1).
func TestDeletedAccountSharedCodeDoesNotResurrectGhostProfile(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	code := shareRoom(f, a)
	// Delete Alpha's profile without manually removing SharedCodes to verify findSharedCode guards via KnownID.
	f.h.Server.LockState()
	if _, err := f.h.Server.Accounts.Remove("Alpha", time.Now()); err != nil {
		f.h.Server.UnlockState()
		t.Fatal(err)
	}
	f.h.Server.UnlockState()
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	if got := jamcodec.StringAt(b.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != code {
		t.Fatalf("got failed code %q, want %q", got, code)
	}
	f.h.Server.LockState()
	resurrected := f.h.Server.Accounts.KnownID(accounts.ID("Alpha"))
	f.h.Server.UnlockState()
	if resurrected {
		t.Fatal("findSharedCode resurrected deleted Alpha profile on disk")
	}
}

// Verifies UXStates map size and preset name length are bounded (R2-H7).
func TestProfileUXStatesAndPresetNameAreBounded(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps, modes := jamcodec.ListAt(settings, "+0x0"), jamcodec.ListAt(settings, "+0x18")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(0), "+0x7C": uint64(1), "+0xB0": settings, "+0x408": true})
	a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": maps[0], "+0x1B8": true})
	a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": modes[0], "+0x1B0": false})
	longName := strings.Repeat("Z", 300)
	a.Send(jamgroups.CustomLaunch, 40808, jamcodec.Message{"+0x78": uint64(1), "+0x80": longName})
	a.Flush()
	if got := f.presets(a.account); len(got) != 1 || len([]rune(got[0].Name)) != 64 {
		t.Fatalf("preset name len = %d, want clamped to 64", len([]rune(got[0].Name)))
	}
	// Pre-fill UXStates to 1024 and verify a 1025th distinct key is rejected.
	f.h.Server.LockState()
	a.account.Profile.UXStates = make(map[string]int, 1024)
	for i := 0; i < 1024; i++ {
		a.account.Profile.UXStates[strings.Repeat("x", 0)+string(rune('0'+i%10))+time.Duration(i).String()] = 1
	}
	f.h.Server.UnlockState()
	a.Send(jamgroups.SocialOut, 22207, jamcodec.Message{"+0x78": uint64(255), "+0x7C": int64(1)})
	a.Flush()
	f.h.Server.LockState()
	uxCount := len(a.account.Profile.UXStates)
	f.h.Server.UnlockState()
	if uxCount > 1024 {
		t.Fatalf("UXStates grew to %d past 1024 cap", uxCount)
	}
}
