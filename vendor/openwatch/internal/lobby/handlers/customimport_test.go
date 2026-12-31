// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
	"openwatch/internal/workshopcodes"
	"openwatch/internal/zstd"
)

// retailExport is a small export in the editor's form, written for the tests (no one's published script).
const retailExport = `settings
{
	main
	{
		Description: "Synthetic test game"
	}

	lobby
	{
		Max Team 1 Players: 3
		Max Team 2 Players: 2
		Map Rotation: Paused
		Return To Lobby: Never
		Match Voice Chat: Enabled
		Spectator Voice Chat: Disabled
	}

	modes
	{
		Elimination 6v6
		{
			Score To Win: 6

			enabled maps
			{
				Ecopoint: Antarctica 972777519512064577
				Moon Base
			}
		}

		General
		{
			Game Mode Start: Manual
			Respawn Time Scalar: 50%
		}
	}

	heroes
	{
		General
		{
			Ultimate Generation: 200%

			disabled heroes
			{
				Tracer
			}
		}
	}

	workshop
	{
		Round Time: 60
	}
}

rule("Count")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Wait(1, Ignore Condition);
	}
}
`

const eliminationMode = 0x0230000000000009

// decodeText is a Workshop part's text (+0xF0, 24013 and 23317 +0x168): base64 of a zstd frame; "" for none.
func decodeText(t *testing.T, field string) string {
	t.Helper()
	if field == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(field)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(zstd.NewReader(bytes.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// pasteTestPart is the text part of a 24013 the client sent (capture of 2026-11-08): a rule the user pasted in the editor,
// "Paste test", in the client's own zstd frame (compressed, not raw).
const pasteTestPart = "KLUv/QBQTQcAsk8wIkCJuAEoBWvZxs0rhCr82wHbZnAmfFTMY+fnR1s4BoCZAQFRY6qSDAIBzA5mGXKLfWYyVUlpC0g0ROu6eUES5u09s457+BAwUxDyYruVwzSKn2ewh8Om9I16/K5ICu8MJZLVvKy7/wexUOGufVvumlSN3QOZqjx+qGYsQqMSC7DMm2Ne8M4Qp0aakIf8yw8VA0m4n6caNWrMTF393MGupxISWiMyFTqUs4u7oZwzdbXXeCyZGqVCXs5JjRQyb/8MAw0ALYaE6+BwJvpvwuBQyKEnCwNmBvTyR7UdzDDv7jI4sw7tzAM="

// The editor's rules (24013: lists, then the text of its export) stay with the room through the next 24008, whose Workshop
// part has no text, come back in the editor's snapshot as two parts, and are what Start's match runs, over an imported
// code's script.
func TestTheEditorsRulesStayWithTheRoomAndRunAtStart(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	text := decodeText(t, pasteTestPart)
	if !strings.Contains(text, `rule("Paste test")`) || !strings.Contains(text, "Set Move Speed(Event Player, 150);") {
		t.Fatalf("the client's frame reads as %q", text)
	}
	codes := withCodes(f, t.TempDir())
	if err := os.WriteFile(codes.Path("ED1T1"), []byte(retailExport), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "ED1T1", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	a.Flush()
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{uint64(0x02E0000000000002)}}, "+0x168": "", "+0x190": uint64(0), "+0x191": true})
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x168": pasteTestPart, "+0x190": uint64(1), "+0x191": false})
	var parts []jamcodec.Message
	for len(parts) < 4 { // the two echoes, then the snapshot's two parts
		parts = append(parts, a.Expect(jamgroups.CustomGames, 23317).Value)
	}
	if last := parts[3]; jamcodec.StringAt(last, "+0x168") != pasteTestPart || jamcodec.UintAt(last, "+0x190") != 1 {
		t.Fatalf("the snapshot's text part %v", last)
	}
	if lists := jamcodec.ListAt(jamcodec.MessageAt(parts[2], "+0x78"), "+0x0"); len(lists) != 1 {
		t.Fatalf("the snapshot's lists part %v", parts[2])
	}
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings, "+0x2B8": jamcodec.Message{"+0xF0": ""}, "+0x3D0": false})
	a.Expect(jamgroups.CustomGames, 23312)
	if got := decodeText(t, jamcodec.StringAt(f.room(a).Workshop(), "+0xF0")); got != text {
		t.Fatalf("after 24008 the room's text is %d bytes, want the editor's %d", len(got), len(text))
	}
	if spec := startedSpec(f, a); spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
		t.Fatalf("Start got raw text %q and prepared payload %s", spec.Workshop, spec.WorkshopNative)
	}
}

// withCodes gives the server a code fetcher over dir (offline: only kept codes), as app.newLobby does.
func withCodes(f *fixture, dir string) *workshopcodes.Fetcher {
	codes := workshopcodes.New(dir)
	codes.Offline = func() bool { return true }
	f.h.Server.LockState()
	f.h.Server.WorkshopCodes = codes
	f.h.Server.UnlockState()
	return codes
}

// Import Code of a retail code (a kept export): the export's settings come back as 40901 of kind 2 and its parts over the
// room's settings, the room keeps the script, and Start's match gets it (gamehost.MapSpec.Workshop). Share Code of that
// room keeps the script, so another room's import of the shared code plays it too.
func TestARetailCodeImportsItsSettingsAndScript(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	if err := os.WriteFile(codes.Path("TEST1"), []byte(retailExport), 0o644); err != nil {
		t.Fatal(err)
	}
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)

	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "test1", "+0xA0": false})
	header := a.Expect(jamgroups.CustomPresets, 40901).Value
	if jamcodec.UintAt(header, "+0x78") != 2 || jamcodec.StringAt(header, "+0x80") != "TEST1" {
		t.Fatalf("got kind %d, code %q; want the link of TEST1", jamcodec.UintAt(header, "+0x78"), jamcodec.StringAt(header, "+0x80"))
	}
	settings := jamcodec.MessageAt(header, "+0xB8")
	if got := jamcodec.StringAt(settings, "+0x218"); got != "Synthetic test game" {
		t.Errorf("description %q", got)
	}
	mapRules := jamcodec.MessageAt(settings, "+0x1E0")
	if jamcodec.UintAt(mapRules, "+0x4") != 3 || jamcodec.UintAt(mapRules, "+0x8") != 3 || settings["+0x1EC"] != true {
		t.Errorf("lobby rules %v, voice chat %v; want map rotation and return to lobby never (3), voice chat on", mapRules, settings["+0x1EC"])
	}
	mapPart := a.Expect(jamgroups.CustomPresets, 40902).Value
	if mode := jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(mapPart, "+0x78"), "+0x0"), "+0xB0"); mode != eliminationMode {
		t.Errorf("the first map plays mode %X, want Elimination", mode)
	}
	mode := jamcodec.MessageAt(a.Expect(jamgroups.CustomPresets, 40903).Value, "+0x78")
	if jamcodec.UintAt(mode, "+0xB0") != eliminationMode || jamcodec.UintAt(mode, "+0x108")&1 == 0 {
		t.Fatalf("mode entry %X flags %d, want Elimination on", jamcodec.UintAt(mode, "+0xB0"), jamcodec.UintAt(mode, "+0x108"))
	}
	rules := map[uint64]uint64{}
	for _, raw := range jamcodec.ListAt(mode, "+0xD8") {
		e := raw.(jamcodec.Message)
		rules[jamcodec.UintAt(e, "+0x4")] = jamcodec.UintAt(e, "+0x0")
	}
	if rules[0x2295] != 6 || rules[0x25C8] != 0x25CB || rules[0x253B] != uint64(math.Float32bits(0.5)) {
		t.Errorf("mode settings %X, want Score To Win 6, Game Mode Start Manual, Respawn Time Scalar 0.5", rules)
	}
	teams := jamcodec.ListAt(mode, "+0xC0")
	if len(teams) != 2 || jamcodec.UintAt(teams[0].(jamcodec.Message), "+0x61") != 3 || jamcodec.UintAt(teams[1].(jamcodec.Message), "+0x61") != 2 {
		t.Errorf("teams %v, want sizes 3 and 2", teams)
	}
	if roster := jamcodec.ListAt(teams[0].(jamcodec.Message), "+0x48"); len(roster) != 1 || teams[0].(jamcodec.Message)["+0x62"] != false {
		t.Errorf("team 1's roster %v (%v), want one disabled hero", roster, teams[0].(jamcodec.Message)["+0x62"])
	}
	for i, want := range []string{"", retailExport} { // the Workshop part, lists then text: the editor shows its rules
		part := a.Expect(jamgroups.CustomPresets, 40906).Value
		if got := decodeText(t, jamcodec.StringAt(part, "+0x168")); got != want || jamcodec.UintAt(part, "+0x190") != uint64(i) {
			t.Fatalf("40906 part %d: kind %d, text of %d bytes; want kind %d with %d", i, jamcodec.UintAt(part, "+0x190"), len(got), i, len(want))
		}
	}
	if got := f.room(a).WorkshopScript(); got != retailExport {
		t.Fatalf("the room's script is %d bytes, want the export's %d", len(got), len(retailExport))
	}
	if spec := startedSpec(f, a); spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
		t.Fatalf("Start got raw text %q and prepared payload %s", spec.Workshop, spec.WorkshopNative)
	}

	code := shareRoom(f, a)
	createRoom(b, "Other")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	testutil.WaitFor(t, "the shared code's script in Bravo's room", func() bool { return f.room(b).WorkshopScript() == retailExport })
}

// A retail code the server does not keep is fetched outside the state lock; a fetch that fails (the site has no such
// code) answers 40912, and offline no request is made.
func TestAFetchThatFailsAnswersImportFailed(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	asked := make(chan string, 4)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		http.NotFound(w, r)
	}))
	t.Cleanup(site.Close)
	codes := withCodes(f, t.TempDir())
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "NONE1", "+0xA0": false})
	if got := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "NONE1" || len(asked) != 0 {
		t.Fatalf("offline: failed code %q after %d requests", got, len(asked))
	}
	f.h.Server.LockState()
	codes.Base, codes.Delay, codes.Offline = site.URL, time.Millisecond, nil
	f.h.Server.UnlockState()
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "NONE2", "+0xA0": false})
	if got := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "NONE2" {
		t.Fatalf("failed code %q, want NONE2", got)
	}
	if path := <-asked; path != "/NONE2.json" {
		t.Fatalf("asked the site for %q", path)
	}
}

// OW174_WORKSHOP_CAPTURE on writes each custom game message a client sends, raw and decoded; off writes none.
func TestTheCaptureSwitchWritesTheRoomsMessages(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	dir := t.TempDir()
	var on atomic.Bool
	f.h.Server.LockState()
	f.h.Server.CaptureDir = dir
	f.h.Server.Switches = func(name string) string {
		if name == "OW174_WORKSHOP_CAPTURE" && on.Load() {
			return "on"
		}
		return ""
	}
	f.h.Server.UnlockState()
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("%d files written with the switch off", len(files))
	}
	on.Store(true)
	a.Send(jamgroups.GameRequest, 24019, jamcodec.Message{"+0x78": uint64(1), "+0x80": "Renamed", "+0xA8": uint64(0)})
	a.Expect(jamgroups.CustomGames, 23310)
	testutil.WaitFor(t, "the captured 24019", func() bool {
		files, _ := os.ReadDir(dir)
		return len(files) == 2
	})
}

// The editor's rule tree comes as parts (24012, each saying more follows) after 24008, then 24013: the room keeps every part of
// the edit, echoes each as 23316, and sends them all in the snapshot before the Workshop part. A pasted script's thousands of
// parts at once neither drop nor close the connection (live 2026-11-08: 121 rules, some 2,500 parts, closed it).
func TestTheEditorsRuleTreeComesBackInTheSnapshot(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	const parts = 3000
	for i := 0; i < parts; i++ {
		a.Send(jamgroups.GameRequest, 24012, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{}}, "+0x1C8": uint64(i), "+0x1D1": true})
	}
	for i := 0; i < parts; i++ {
		if got := a.Expect(jamgroups.CustomGames, 23316).Value; jamcodec.UintAt(got, "+0x1C8") != uint64(i) {
			t.Fatalf("echo %d: %v", i, got)
		}
	}
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x168": pasteTestPart, "+0x190": uint64(1), "+0x191": false})
	for i := 0; i < parts; i++ {
		if got := a.Expect(jamgroups.CustomGames, 23316).Value; jamcodec.UintAt(got, "+0x1C8") != uint64(i) || got["+0x1D1"] != true {
			t.Fatalf("the snapshot's part %d: %v", i, got)
		}
	}
	if n := len(f.room(a).Rules); n != parts {
		t.Fatalf("the room keeps %d parts, want %d", n, parts)
	}
}

// Catches (review of #651): the closing snapshot of a large edit going out without the rules, because the echoes of its parts still
// waited for the client. The editor then comes back empty. The client reads nothing until the snapshot is made.
func TestTheClosingSnapshotHasTheRulesWhileTheirEchoesWait(t *testing.T) {
	f := newFixtureFrom(t, matchmaker.Settings{}, listInstall{}, lobbytest.Options{Admit: smallSendBuffer})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Flush()
	const parts = lobby.MaxRun
	for i := range parts {
		a.Send(jamgroups.GameRequest, 24012, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{}}, "+0x1C8": uint64(i), "+0x1D1": true})
	}
	a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x168": pasteTestPart, "+0x190": uint64(1), "+0x191": false})
	for i := range 2 * parts { // the echoes, then the snapshot's
		m, ok := a.Next(5 * time.Second)
		for ok && (m.CRC != jamgroups.CustomGames || m.ID != 23316) {
			m, ok = a.Next(5 * time.Second)
		}
		if !ok || jamcodec.UintAt(m.Value, "+0x1C8") != uint64(i%parts) {
			t.Fatalf("rule part %d of %d: %v (%d snapshots without the rules)", i, 2*parts, m.Value, f.room(a).RulesWithheld)
		}
	}
}

// Catches: every snapshot sent the room's whole rule tree to every member, and the editor's last Workshop part (24013) asks
// for one 50 times a second, so one owner with 32,768 parts kept made the lobby send each member some 1.6 million rule parts
// a second, past what a member's connection holds. A snapshot's rule parts now come out of the room's own budget.
// Catches too: the budget let 8,192 parts go at once, twice the 4,096 frames that may wait for a client, all queued under the
// state lock faster than any connection carries them, so a client that read a little slower than the lobby wrote was dropped
// (seen on a loaded Windows machine, whose loopback buffers little). Each member now gets a snapshot's parts as one run only
// while its connection has the room for them. The lobby's socket here buffers little and the client reads nothing until the
// asks are in, the worst case, so the result does not hang on the machine's speed.
func TestSnapshotsResendTheRuleTreeWithinTheRoomsBudget(t *testing.T) {
	f := newFixtureFrom(t, matchmaker.Settings{}, listInstall{}, lobbytest.Options{Admit: smallSendBuffer})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	settings := roomSettingsOf(f, a) // one map, so a snapshot is its rule parts and some ten frames more
	settings["+0x0"] = jamcodec.ListAt(settings, "+0x0")[:1]
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	a.Flush()
	const parts, asks = 1000, 40
	start := time.Now()
	for i := 0; i < parts; i++ {
		a.Send(jamgroups.GameRequest, 24012, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{}}, "+0x1C8": uint64(i), "+0x1D1": true})
	}
	testutil.WaitFor(t, "the parts kept", func() bool { return len(f.room(a).Rules) == parts })
	for range asks {
		a.Send(jamgroups.GameRequest, 24013, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x168": pasteTestPart, "+0x190": uint64(1), "+0x191": false})
	}
	// A new edit's start (24008) clears the parts once the asks before it are handled: the client reads nothing till then.
	a.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if room := f.room(a); room == nil || len(room.Rules) == 0 {
			break
		}
	}
	got, last := 0, start
	for {
		m, ok := a.Next(2 * time.Second)
		if !ok {
			break
		}
		if m.CRC == jamgroups.CustomGames && m.ID == 23316 {
			got, last = got+1, time.Now()
		}
	}
	elapsed := last.Sub(start)
	got -= parts // less the echoes
	t.Logf("%d asks for a snapshot sent %d rule parts in %v", asks, got, elapsed)
	a.Flush() // fails when the lobby dropped the client
	if got < parts {
		t.Fatalf("the snapshots sent %d rule parts, want the first one's %d at least", got, parts)
	}
	if limit := lobby.MaxRun + parts + int(lobby.BulkRate*elapsed.Seconds()); got > limit {
		t.Fatalf("%d asks for a snapshot sent %d rule parts, want at most %d (the room's budget)", asks, got, limit)
	}
}

// smallSendBuffer gives the lobby's end of a connection a small kernel send buffer, as a Windows loopback has: what the
// client has not read then waits in the lobby's own queue for it, not in the kernel.
func smallSendBuffer(conn net.Conn) error {
	if tcp, ok := conn.(*net.TCPConn); ok {
		return tcp.SetWriteBuffer(8192)
	}
	return nil
}

// An export whose two modes play one map gives the map to both: the client keeps one map entry per enabled mode.
func TestAnImportGivesAMapToEachModeThatPlaysIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	export := "settings\n{\n\tmodes\n\t{\n\t\tDeathmatch\n\t\t{\n\t\t\tenabled maps\n\t\t\t{\n\t\t\t\tTemple of Anubis\n\t\t\t}\n\t\t}\n\n" +
		"\t\tTeam Deathmatch\n\t\t{\n\t\t\tenabled maps\n\t\t\t{\n\t\t\t\tTemple of Anubis\n\t\t\t}\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(codes.Path("TEST2"), []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "TEST2", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	var maps, modes []uint64
	for _, m := range a.Flush() {
		switch {
		case m.CRC == jamgroups.CustomPresets && m.ID == 40902:
			maps = append(maps, jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x0"), "+0xB0"))
		case m.CRC == jamgroups.CustomPresets && m.ID == 40903:
			modes = append(modes, jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0xB0"))
		}
	}
	if len(modes) != 2 || len(maps) != 2 || maps[0] != modes[0] || maps[1] != modes[1] {
		t.Fatalf("got maps in modes %X and modes %X, want Temple of Anubis in each of the two modes", maps, modes)
	}
}

// A code imported into the room is what Start plays: the editor shows the code's settings from 40901 and sends nothing
// back, so the room has to keep them itself. Before, the room kept its old settings, and a code's Respawn Time Scalar of
// 500% (a General mode setting, here beside a mode the server does not host) never reached the match.
func TestAnImportedCodesSettingsAreWhatStartPlays(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	const export = "settings\n{\n\tmodes\n\t{\n\t\tPractice Range\n\t\t{\n\t\t\tTraining Bot Respawn Time Scalar: 500%\n\t\t}\n\n" +
		"\t\tGeneral\n\t\t{\n\t\t\tRespawn Time Scalar: 500%\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(codes.Path("TEST3"), []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "test3", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	a.Flush()
	want := gamehost.HeroSetting{ID: 0x253B, Kind: gamehost.SettingFloat, Bits: math.Float32bits(5)}
	if got := startedSpec(f, a).ModeRules; !slices.Contains(got, want) {
		t.Fatalf("Start's mode settings %+v, want Respawn Time Scalar 500%% (%+v)", got, want)
	}
}

// A code shared on this server is what Start plays in the room that imports it, and the room's link names the code.
func TestASharedCodesSettingsAreWhatStartPlays(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	const export = "settings\n{\n\tmodes\n\t{\n\t\tGeneral\n\t\t{\n\t\t\tRespawn Time Scalar: 500%\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(codes.Path("TEST4"), []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "test4", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	a.Flush()
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps, modes := jamcodec.ListAt(settings, "+0x0"), jamcodec.ListAt(settings, "+0x18")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(2), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	for _, m := range maps {
		a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": m, "+0x1B8": true})
	}
	for i, m := range modes {
		a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": m, "+0x1B0": i < len(modes)-1})
	}
	code := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40913).Value, "+0x78")
	createRoom(b, "Other")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": strings.ToLower(code), "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	b.Flush()
	if got := jamcodec.StringAt(jamcodec.MessageAt(f.room(b).Settings, "+0x128"), "+0x70"); got != code {
		t.Errorf("got the room's link code %q, want the imported %s", got, code)
	}
	want := gamehost.HeroSetting{ID: 0x253B, Kind: gamehost.SettingFloat, Bits: math.Float32bits(5)}
	if got := startedSpec(f, b).ModeRules; !slices.Contains(got, want) {
		t.Fatalf("Start's mode settings %+v, want Respawn Time Scalar 500%% (%+v)", got, want)
	}
}

// Catches: a shared code with Workshop rules and no Workshop text losing its rules in the room that imports it. The rules
// went to the editor in 40905, but the room's snapshot right after came without rule parts, so the editor showed No Rules,
// and the room's other members never got them.
func TestASharedCodesRulesStayInTheRoomThatImportsIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Flush()
	settings := jamcodec.Clone(f.room(a).Settings).(jamcodec.Message)
	maps, modes := jamcodec.ListAt(settings, "+0x0"), jamcodec.ListAt(settings, "+0x18")
	settings["+0x0"], settings["+0x18"] = []any{}, []any{}
	a.Send(jamgroups.CustomLaunch, 40802, jamcodec.Message{"+0x78": uint64(2), "+0x7C": int64(-1), "+0xB0": settings, "+0x408": true})
	for _, m := range maps {
		a.Send(jamgroups.CustomLaunch, 40803, jamcodec.Message{"+0x78": m, "+0x1B8": true})
	}
	for _, m := range modes {
		a.Send(jamgroups.CustomLaunch, 40804, jamcodec.Message{"+0x78": m, "+0x1B0": true})
	}
	const rules = 3
	for i := 0; i < rules; i++ {
		a.Send(jamgroups.CustomLaunch, 40806, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{}}, "+0x1C8": uint64(i), "+0x1D1": i < rules-1})
	}
	code := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40913).Value, "+0x78")
	createRoom(b, "Other")
	b.Expect(jamgroups.CustomGames, 23310)
	id := f.room(b).ID
	c.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	c.Expect(jamgroups.CustomGames, 23320)
	b.Flush()
	c.Flush()
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": code, "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	for _, p := range []*player{b, c} {
		var got []uint64
		for _, m := range p.Flush() {
			if m.CRC == jamgroups.CustomGames && m.ID == 23316 && m.Value["+0x1D1"] == true {
				got = append(got, jamcodec.UintAt(m.Value, "+0x1C8"))
			}
		}
		if want := []uint64{0, 1, 2}; !slices.Equal(got, want) {
			t.Errorf("the snapshot after the import sent rule parts %v, want %v", got, want)
		}
	}
	if n := len(f.room(b).Rules); n != rules {
		t.Fatalf("the room keeps %d rule parts, want the code's %d", n, rules)
	}
	c.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{"+0x78": jamcodec.Message{"+0x6C": uint64(2)}})
	entries := jamcodec.ListAt(c.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
	if len(entries) != 1 || jamcodec.StringAt(jamcodec.MessageAt(entries[0].(jamcodec.Message), "+0x0"), "+0x100") != "Other" {
		t.Fatalf("Workshop Only returned %v, want the room with the native rule tree", entries)
	}
}

// A code that names a hosted mode and map replaces the room's modes and maps, and Start plays that map with the code's
// mode settings.
func TestAnImportedHostedModeIsWhatStartPlays(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	const export = "settings\n{\n\tmodes\n\t{\n\t\tAssault\n\t\t{\n\t\t\tenabled maps\n\t\t\t{\n\t\t\t\tTemple of Anubis\n\t\t\t}\n\t\t}\n\n" +
		"\t\tGeneral\n\t\t{\n\t\t\tRespawn Time Scalar: 500%\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(codes.Path("TEST5"), []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "test5", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	a.Flush()
	spec := startedSpec(f, a)
	if spec.MapGUID != guidname.MapTempleOfAnubis {
		t.Errorf("Start played map %X, want Temple of Anubis, the code's only map", spec.MapGUID)
	}
	want := gamehost.HeroSetting{ID: 0x253B, Kind: gamehost.SettingFloat, Bits: math.Float32bits(5)}
	if !slices.Contains(spec.ModeRules, want) {
		t.Fatalf("Start's mode settings %+v, want Respawn Time Scalar 500%% (%+v)", spec.ModeRules, want)
	}
}

// slowSite is a workshop.codes stand-in whose answers wait until release is closed; its snippets are retailExport.
func slowSite(t *testing.T, f *fixture, codes *workshopcodes.Fetcher) (asked <-chan string, release chan struct{}) {
	t.Helper()
	got, release := make(chan string, 8), make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".json"); ok {
			got <- code
			<-release
			fmt.Fprintf(w, `{"code":%q,"snippet_url":"/%s.txt"}`, code, code)
			return
		}
		fmt.Fprint(w, retailExport)
	}))
	t.Cleanup(site.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	f.h.Server.LockState()
	codes.Base, codes.Delay, codes.Offline = site.URL, time.Millisecond, nil
	f.h.Server.UnlockState()
	return got, release
}

// importSettled waits until the lobby is done with a fetched import of code, applied or dropped.
func importSettled(t *testing.T, f *fixture, code string) {
	t.Helper()
	testutil.WaitFor(t, "the end of code "+code+"'s import", func() bool {
		text := f.h.Log.Text()
		return strings.Contains(text, "Imported retail code "+code) || strings.Contains(text, "Import of code "+code+" dropped")
	})
}

// Catches: a fetch that answers after its player left the room applying the code to the room the player is in by then.
func TestADelayedImportDoesNotReachAnotherRoom(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	asked, release := slowSite(t, f, codes)
	a := f.login("Alpha")
	createRoom(a, "First")
	a.Expect(jamgroups.CustomGames, 23310)
	first := f.room(a).ID
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "SLOW1", "+0xA0": false})
	if code := <-asked; code != "SLOW1" {
		t.Fatalf("asked the site for %q", code)
	}
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{first[0], first[1]}}, "+0x88": false, "+0x89": false,
	})
	a.Expect(jamgroups.MatchLobby, 53003)
	createRoom(a, "Second")
	a.Expect(jamgroups.CustomGames, 23310)
	settled(a)
	close(release)
	if got := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "SLOW1" {
		t.Fatalf("failed code %q, want SLOW1", got)
	}
	importSettled(t, f, "SLOW1")
	room := f.room(a)
	text := decodeText(t, jamcodec.StringAt(room.Workshop(), "+0xF0"))
	if text != "" || jamcodec.StringAt(jamcodec.MessageAt(room.Settings, "+0x128"), "+0x70") == "SLOW1" {
		t.Fatalf("the second room got code SLOW1, asked for in the first (export %d bytes)", len(text))
	}
}

// Catches: a fetch that answers after a newer import of the same room overwriting it with the older code.
func TestADelayedImportDoesNotOverwriteANewerOne(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	const newer = "settings\n{\n\tmodes\n\t{\n\t\tGeneral\n\t\t{\n\t\t\tRespawn Time Scalar: 500%\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(codes.Path("KEPT1"), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	asked, release := slowSite(t, f, codes)
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "SLOW2", "+0xA0": false})
	if code := <-asked; code != "SLOW2" {
		t.Fatalf("asked the site for %q", code)
	}
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "KEPT1", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	close(release)
	importSettled(t, f, "SLOW2")
	a.Flush()
	room := f.room(a)
	text := decodeText(t, jamcodec.StringAt(room.Workshop(), "+0xF0"))
	if got := jamcodec.StringAt(jamcodec.MessageAt(room.Settings, "+0x128"), "+0x70"); got != "KEPT1" || text != newer {
		t.Fatalf("the room plays code %q (export %d bytes), want the newer import KEPT1", got, len(text))
	}
}

// Catches: a fetch that answers after another member imported into the room while owning it overwriting that import,
// once the room is back with the player who asked.
func TestADelayedImportDoesNotOverwriteAnotherOwnersImport(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	const newer = "settings\n{\n\tmodes\n\t{\n\t\tGeneral\n\t\t{\n\t\t\tRespawn Time Scalar: 500%\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(codes.Path("KEPT2"), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	asked, release := slowSite(t, f, codes)
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Room")
	a.Expect(jamgroups.CustomGames, 23310)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "SLOW3", "+0xA0": false})
	if code := <-asked; code != "SLOW3" {
		t.Fatalf("asked the site for %q", code)
	}
	a.Send(jamgroups.GameRequest, 24014, jamcodec.Message{"+0x78": jamcodec.ID16(b.account.ID)})
	testutil.WaitFor(t, "Bravo owning the room", func() bool { return f.room(a).Owner == b.account })
	b.Send(0x1CA9B786, 40809, jamcodec.Message{"+0x78": "KEPT2", "+0xA0": false})
	b.Expect(jamgroups.CustomPresets, 40901)
	b.Send(jamgroups.GameRequest, 24014, jamcodec.Message{"+0x78": jamcodec.ID16(a.account.ID)})
	testutil.WaitFor(t, "Alpha owning the room again", func() bool { return f.room(a).Owner == a.account })
	close(release)
	importSettled(t, f, "SLOW3")
	room := f.room(a)
	text := decodeText(t, jamcodec.StringAt(room.Workshop(), "+0xF0"))
	if got := jamcodec.StringAt(jamcodec.MessageAt(room.Settings, "+0x128"), "+0x70"); got != "KEPT2" || text != newer {
		t.Fatalf("the room plays code %q (export %d bytes), want Bravo's later import KEPT2", got, len(text))
	}
}

// Catches: Import Code sending the room's settings to every member outside the fan-out bound that an edit of them is under.
func TestImportCodeIsUnderTheFanOutBound(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	if !f.h.Server.Router.FansOut(jamgroups.CustomLaunch, 40809) {
		t.Fatal("Import Code (40809) is not registered as a request that sends to other players")
	}
}

func TestAnImportedPracticeRangeStartsOnItsCustomMode(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	codes := withCodes(f, t.TempDir())
	export := `settings
{
	modes
	{
		Practice Range

		General
		{
			Respawn Time Scalar: 25%
		}
	}
}

rule("Practice")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Wait(1, Ignore Condition);
	}
}
`
	if err := os.WriteFile(codes.Path("TEST3"), []byte(export), 0o644); err != nil {
		t.Fatal(err)
	}
	a := f.login("Alpha")
	a.Expect(jamgroups.ChatIn, 20402)
	createRoom(a, "Practice")
	hosted := false
	for _, raw := range jamcodec.ListAt(a.Expect(jamgroups.CustomGames, 23301).Value, "+0x78") {
		if mapGUID, _ := jamcodec.Uint(raw); mapGUID == guidname.MapPracticeRange {
			hosted = true
		}
	}
	a.Expect(jamgroups.MatchLobby, 53002)
	if f.room(a).MapGUID == guidname.MapPracticeRange {
		t.Fatal("a new custom room must still use a Quick Play map")
	}
	a.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "TEST3", "+0xA0": false})
	a.Expect(jamgroups.CustomPresets, 40901)
	mapEntry := jamcodec.MessageAt(a.Expect(jamgroups.CustomPresets, 40902).Value, "+0x78")
	mode := jamcodec.MessageAt(a.Expect(jamgroups.CustomPresets, 40903).Value, "+0x78")
	if !hosted || jamcodec.UintAt(mapEntry, "+0x138") != guidname.MapPracticeRange || jamcodec.UintAt(mode, "+0xB0") != guidname.ModeRecorded {
		t.Fatalf("Practice Range advertised = %v, imported map %X, mode %X", hosted, jamcodec.UintAt(mapEntry, "+0x138"), jamcodec.UintAt(mode, "+0xB0"))
	}
	room := jamcodec.MessageAt(a.Expect(jamgroups.MatchLobby, 53001).Value, "+0x78")
	if mapGUID := jamcodec.UintAt(jamcodec.MessageAt(room, "+0x288"), "+0x0"); mapGUID != guidname.MapPracticeRange {
		t.Fatalf("Create Game shows map %X, want Practice Range", mapGUID)
	}
	spec := startedSpec(f, a)
	if spec.MapGUID != guidname.MapPracticeRange || spec.ModeGUID != guidname.ModeRecorded || !spec.Custom ||
		spec.Practice || spec.TeamSizes != [2]int{6, 0} || spec.Workshop != "" || len(spec.WorkshopNative) == 0 {
		t.Fatalf("Start sent map %X, mode %X, custom = %v, stock practice = %v, team sizes = %v, script bytes = %d",
			spec.MapGUID, spec.ModeGUID, spec.Custom, spec.Practice, spec.TeamSizes, len(spec.WorkshopNative))
	}
	for _, setting := range spec.ModeRules {
		if setting.ID == 0x253B && setting.Bits == math.Float32bits(0.25) {
			return
		}
	}
	t.Fatalf("Start did not keep the respawn time setting: %v", spec.ModeRules)
}

// Refusing a 2nd concurrent retail import must not bump sess.Imports and silently discard the 1st in-flight import (R2-H2).
func TestSecondConcurrentImportDoesNotCancelFirstInFlightImport(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/CODE1.json":
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"snippet_url": %q}`, site.URL+"/CODE1.txt")
		case "/CODE1.txt":
			_, _ = io.WriteString(w, retailExport)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	codes := withCodes(f, t.TempDir())
	f.h.Server.LockState()
	codes.Base, codes.Delay, codes.Offline = site.URL, time.Millisecond, nil
	f.h.Server.UnlockState()

	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)

	a.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "CODE1", "+0xA0": false})
	<-started
	// Send a second import while CODE1 is still fetching; it must be refused with 40912.
	a.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "CODE2", "+0xA0": false})
	if got := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "CODE2" {
		t.Fatalf("refused code = %q, want CODE2", got)
	}
	// Release CODE1 and verify it still finishes with 40901 instead of being dropped.
	close(release)
	header := a.Expect(jamgroups.CustomPresets, 40901).Value
	if got := jamcodec.StringAt(header, "+0x80"); got != "CODE1" {
		t.Fatalf("completed import header code = %q, want CODE1", got)
	}
}

// Verifies a concurrent host room edit during an async retail import prevents the stale import from overwriting the room,
// and that disconnecting mid-fetch releases RetailImportsInFlight cleanly.
func TestRetailImportStaleSettingsVersionAndDisconnectCleanup(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/STALE.json", "/DROP1.json":
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"snippet_url": %q}`, site.URL+"/STALE.txt")
		case "/STALE.txt":
			_, _ = io.WriteString(w, retailExport)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	codes := withCodes(f, t.TempDir())
	f.h.Server.LockState()
	codes.Base, codes.Delay, codes.Offline = site.URL, time.Millisecond, nil
	f.h.Server.UnlockState()

	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)

	// Start async import STALE, then bump the room's SettingsVersion while STALE is blocked in HTTP fetch.
	a.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "STALE", "+0xA0": false})
	<-started
	f.h.Server.LockState()
	party := f.h.Server.Social.PartyOf(f.h.Server.SessionOf(accounts.ID("Alpha")).Account())
	party.Custom.SettingsVersion++
	f.h.Server.UnlockState()
	close(release)

	// Because SettingsVersion changed mid-import, STALE must be refused with 40912 rather than clobbering the host's edit.
	if got := jamcodec.StringAt(a.Expect(jamgroups.CustomPresets, 40912).Value, "+0x78"); got != "STALE" {
		t.Fatalf("stale version refusal code = %q, want STALE", got)
	}

	// Verify disconnecting mid-fetch cancels the request and decrements RetailImportsInFlight back to 0.
	release = make(chan struct{})
	b := f.login("Bravo")
	createRoom(b, "DropRoom")
	b.Expect(jamgroups.MatchLobby, 53002)
	b.Send(jamgroups.CustomLaunch, 40809, jamcodec.Message{"+0x78": "DROP1", "+0xA0": false})
	<-started
	b.Close()
	testutil.WaitFor(t, "RetailImportsInFlight returns to 0 after disconnect", func() bool {
		f.h.Server.LockState()
		n := f.h.Server.RetailImportsInFlight
		f.h.Server.UnlockState()
		return n == 0
	})
	close(release)
}
