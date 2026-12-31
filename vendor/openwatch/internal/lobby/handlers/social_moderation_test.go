// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/telemetry"
)

func TestIgnoredPlayerIsRestoredAtLoginUntilRemoved(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	a.Send(jamgroups.FriendsOut, 27000, jamcodec.Message{"+0x78": 1, "+0x80": 1, "+0x88": b.account.BattleTag()})
	b.Expect(jamgroups.Friends, 27107)
	b.Send(jamgroups.FriendsOut, 27001, jamcodec.Message{"+0x78": 2, "+0x80": id16(a.account)})
	a.Expect(jamgroups.Friends, 27105)

	for _, id := range []jamcodec.Message{id16(a.account), jamcodec.ID16(1), jamcodec.ID16Hi(b.account.ID, 0), id16(b.account), id16(b.account)} {
		a.Send(jamgroups.FriendsOut, 27007, jamcodec.Message{"+0x78": id})
	}
	a.Flush()
	if got := readSocialProfile(t, a).Ignored; !slices.Equal(got, []uint64{b.account.ID}) {
		t.Fatalf("saved ignore list = %v, want Bravo once", got)
	}
	a.Close()
	a = f.login("Alpha")
	state := a.Expect(jamgroups.Friends, 27100).Value
	if got := friendIDs(state, "+0xC0"); !slices.Equal(got, [][2]uint64{{b.account.ID, jamcodec.DefaultHigh}}) {
		t.Fatalf("login ignore list = %v, want Bravo", got)
	}
	if got := friendIDs(state, "+0x78"); !slices.Equal(got, [][2]uint64{{b.account.ID, jamcodec.DefaultHigh}}) {
		t.Fatalf("login friend list = %v, want only Bravo", got)
	}

	a.Send(jamgroups.FriendsOut, 27008, jamcodec.Message{"+0x78": id16(b.account)})
	a.Flush()
	if got := readSocialProfile(t, a).Ignored; len(got) != 0 {
		t.Fatalf("saved ignore list after remove = %v", got)
	}
	a.Close()
	if got := friendIDs(f.login("Alpha").Expect(jamgroups.Friends, 27100).Value, "+0xC0"); len(got) != 0 {
		t.Fatalf("login ignore list after remove = %v", got)
	}
}

func TestIgnoreFiltersIncomingChatAndWhispers(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	a.Send(jamgroups.FriendsOut, 27007, jamcodec.Message{"+0x78": id16(b.account)})
	a.Flush()
	f.h.Server.LockState()
	b.account.Profile.BotChat = true
	f.h.Server.UnlockState()
	channel := f.h.Server.Social.General
	b.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": channel, "+0x90": "general from Bravo"})
	if got := jamcodec.StringAt(c.Expect(jamgroups.ChatIn, 20400).Value, "+0x100"); got != "general from Bravo" {
		t.Fatalf("Charlie's line = %q", got)
	}
	if got := serverChatText(t, c.Expect(jamgroups.ChatIn, 20400).Value); got != "Bravo, I hear you: general from Bravo" {
		t.Fatalf("server reply to Charlie = %q", got)
	}
	b.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": 3, "+0x80": id16(a.account), "+0xA0": "whisper from Bravo"})
	b.Expect(jamgroups.Friends, 27116)
	b.Flush()
	for _, m := range a.Flush() {
		public := m.CRC == jamgroups.ChatIn && m.ID == 20400 && strings.Contains(jamcodec.StringAt(m.Value, "+0x100"), "general from Bravo")
		whisper := m.CRC == jamgroups.Friends && m.ID == 27117
		if public || whisper {
			t.Fatalf("Alpha received an ignored line: %v", m.Value)
		}
	}

	a.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": 4, "+0x80": id16(b.account), "+0xA0": "whisper from Alpha"})
	if got := jamcodec.StringAt(b.Expect(jamgroups.Friends, 27117).Value, "+0x88"); got != "whisper from Alpha" {
		t.Fatalf("Bravo's whisper = %q", got)
	}
	a.Send(jamgroups.FriendsOut, 27008, jamcodec.Message{"+0x78": id16(b.account)})
	a.Flush()
	b.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": 5, "+0x80": id16(a.account), "+0xA0": "whisper after remove"})
	if got := jamcodec.StringAt(a.Expect(jamgroups.Friends, 27117).Value, "+0x88"); got != "whisper after remove" {
		t.Fatalf("Alpha's whisper after remove = %q", got)
	}
}

func TestIgnoreUsesTheSavedAccountCacheForOfflineTargets(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	profiles := filepath.Join(f.h.Dir, "profiles")
	put := func(name string) {
		t.Helper()
		if err := accounts.Default().Save(filepath.Join(profiles, name+".json")); err != nil {
			t.Fatal(err)
		}
	}
	put("Offline")
	a := f.login("Alpha")
	ignore := func(name string) {
		a.Send(jamgroups.FriendsOut, 27007, jamcodec.Message{"+0x78": jamcodec.ID16(accounts.ID(name))})
		a.Flush()
	}
	ignore("External")
	put("External")
	ignore("External")
	ignore("Offline")
	if got := readSocialProfile(t, a).Ignored; !slices.Equal(got, []uint64{accounts.ID("Offline")}) {
		t.Fatalf("saved ignore list = %v, want only the cached offline account", got)
	}
}

func TestReportPlayerKeepsBoundedPrivateReportsForTheAuthenticatedAccount(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	dir := filepath.Join(f.h.Dir, "moderation")
	log, err := telemetry.OpenKept(dir, "player-reports", telemetry.Kept{MaxBytes: 1 << 20}, f.h.Server.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close)
	f.h.Server.PlayerReports = log
	a, b := f.login("Alpha"), f.login("Bravo")
	send := func(sender *player, id jamcodec.Message, category int, reason, context string) {
		sender.Send(jamgroups.FriendsOut, 27009, jamcodec.Message{"+0x78": jamcodec.Message{
			"+0x0": id, "+0x10": id16(b.account), "+0x4C": category, "+0x58": "claimed name", "+0x80": reason, "+0xA8": context,
		}})
	}
	send(a, id16(a.account), 0, "self", "")
	send(a, jamcodec.ID16(1), 0, "unknown", "")
	send(a, jamcodec.ID16Hi(b.account.ID, 1), 0, "wrong namespace", "")
	send(a, id16(b.account), 3, "unused category", "")
	send(a, id16(b.account), -1, "invalid category", "")
	for i := range 31 {
		send(a, id16(b.account), 0, fmt.Sprintf("private report %d", i), "")
	}
	send(a, id16(b.account), 6, strings.Repeat("界", 300), strings.Repeat("A", 512))
	send(a, id16(b.account), 0, "over the daily limit", "")
	a.Flush()
	send(b, id16(a.account), 2, "private report from Bravo", "")
	b.Flush()
	log.Close()

	path := filepath.Join(dir, "player-reports-"+f.h.Server.Now().UTC().Format(time.DateOnly)+".jsonl")
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("report log mode = %o, want 600", info.Mode().Perm())
	}
	type savedReport struct {
		Account string
		ID      uint32
		Time    time.Time
		Value   lobby.PlayerReport
	}
	var reports []savedReport
	scan := bufio.NewScanner(file)
	for scan.Scan() {
		var report savedReport
		if err := json.Unmarshal(scan.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		reports = append(reports, report)
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	if len(reports) != 33 || reports[0].Value.Reason != "private report 0" {
		t.Fatalf("saved %d reports, want 32 from Alpha and one from Bravo", len(reports))
	}
	for _, report := range reports[:32] {
		if report.Account != "Alpha" || report.ID != 27009 || report.Time.Unix() != lobbytest.Now || report.Value.Target != b.account.ID {
			t.Fatalf("Alpha's report = %+v", report)
		}
	}
	lastAlpha := reports[31].Value
	if lastAlpha.Category != 6 || lastAlpha.Reason != strings.Repeat("界", 170) || lastAlpha.Context != strings.Repeat("A", 511) {
		t.Fatalf("last report from Alpha = %+v", lastAlpha)
	}
	if last := reports[32]; last.Account != "Bravo" || last.Value.Target != a.account.ID || last.Value.Category != 2 {
		t.Fatalf("Bravo's report = %+v", last)
	}
	for _, player := range []*player{a, b} {
		raw, err := os.ReadFile(player.account.Path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "private report") || strings.Contains(f.h.Log.Text(), "private report") {
			t.Fatal("report reason leaked into a profile or the general server log")
		}
	}
}

func friendIDs(state jamcodec.Message, key string) [][2]uint64 {
	var ids [][2]uint64
	for _, value := range jamcodec.ListAt(state, key) {
		id := jamcodec.MessageAt(value.(jamcodec.Message), "+0x0")
		ids = append(ids, [2]uint64{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(id, "+0x8")})
	}
	return ids
}

func readSocialProfile(t *testing.T, p *player) accounts.Profile {
	t.Helper()
	raw, err := os.ReadFile(p.account.Path)
	if err != nil {
		t.Fatal(err)
	}
	var profile accounts.Profile
	if err := json.Unmarshal(raw, &profile); err != nil {
		t.Fatal(err)
	}
	return profile
}
