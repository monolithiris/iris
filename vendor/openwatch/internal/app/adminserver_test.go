// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/gamehost/fake"
	"openwatch/internal/guid"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/signin"
	"openwatch/internal/testutil"
)

func seat(name, state string) gamehost.SnapshotPlayer {
	return gamehost.SnapshotPlayer{Account: accounts.ID(name), Name: name + "#1", Hero: "Ana", Team: 1, State: state}
}

func TestPlayersListsWhereEachPlayerIs(t *testing.T) {
	r := newAdminRig(t)
	r.matches(gamehost.MatchSnapshot{Label: "M1", Players: []gamehost.SnapshotPlayer{seat("Alpha", "playing")}})
	r.online("Cid")
	searching := r.online("Bravo")
	r.online("Alpha")
	r.DialAs("Early") // connected, and not logged in
	searching.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	searching.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(1)}})
	testutil.WaitFor(t, "Bravo's search", func() bool { return r.srv.mm.Waiting() == 1 })
	var reply struct{ Players []map[string]any }
	text := r.must(&reply, "players")
	if len(reply.Players) != 3 {
		t.Fatalf("the reply is %s", text)
	}
	for i, want := range []struct {
		account, state string
		card, match    bool
	}{{"Alpha", "match", false, true}, {"Bravo", "queue", true, false}, {"Cid", "menu", false, false}} {
		p := reply.Players[i]
		if p["account"] != want.account || p["state"] != want.state || (p["card"] != nil) != want.card || (p["match"] != nil) != want.match || p["name"] == "" {
			t.Errorf("row %d is %v, want %+v", i, p, want)
		}
	}
	keys := func(fields string) int {
		reply.Players = nil
		r.must(&reply, "players", "fields", fields)
		return len(reply.Players[2])
	}
	if plain, all, side := keys(""), keys("all"), keys(" Side "); all != plain+4 || side != plain+1 {
		t.Errorf("%d keys, with all fields %d, with side %d", plain, all, side)
	}
	r.refused([]string{`"x"`, "event", "challenge", "side", "balance", "all"}, "players", "fields", "side,x")
}

func TestMatchesListsTheRunningOnes(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	ids := r.matches(
		gamehost.MatchSnapshot{Label: "M1", Started: 1, Players: []gamehost.SnapshotPlayer{seat("Alpha", "loading"), seat("Bravo", "waiting")}},
		gamehost.MatchSnapshot{Label: "M2", Card: guidname.CardQuickPlay, MapGUID: guidname.MapTempleOfAnubis, ModeGUID: guidname.ModeAssault,
			Players: []gamehost.SnapshotPlayer{seat("Cid", "playing"), seat("Dot", "loading")}},
		gamehost.MatchSnapshot{Label: "M3", Ended: true, Players: []gamehost.SnapshotPlayer{seat("Eve", "playing")}},
		gamehost.MatchSnapshot{Label: "M4"})
	var reply struct{ Matches []matchRow }
	text := r.must(&reply, "matches")
	if len(reply.Matches) != 3 {
		t.Fatalf("the reply is %s", text)
	}
	for i, want := range []string{"loading", "playing", "waiting"} {
		if reply.Matches[i].Phase != want {
			t.Errorf("%s is %s, want %s", reply.Matches[i].Label, reply.Matches[i].Phase, want)
		}
	}
	first, second := reply.Matches[0], reply.Matches[1]
	if first.ID != matchText(ids[0]) || first.Card != "" || first.MapGUID != "" || first.Players[0].Account != "Alpha" || first.Players[1].Account != "Bravo#1" {
		t.Errorf("the first match is %+v", first)
	}
	if second.Card != guid.Format(guidname.CardQuickPlay) || second.CardName == "" || second.MapGUID != guid.Format(guidname.MapTempleOfAnubis) || second.Elapsed <= 0 {
		t.Errorf("the second match is %+v", second)
	}
}

func TestMatchEndSendsThePlayersAway(t *testing.T) {
	r := newAdminRig(t)
	ids := r.matches(gamehost.MatchSnapshot{Label: "M1", Players: []gamehost.SnapshotPlayer{seat("Alpha", "playing"), seat("Bravo", "playing")}})
	r.refused([]string{"0000-0000"}, "match.end", "id", "0000-0000")
	var reply matchEndReply
	r.must(&reply, "match.end", "id", " "+strings.ToLower(matchText(ids[0]))+" ")
	if !reply.Ended || reply.SentHome != 2 || reply.ID != matchText(ids[0]) || reply.Message == "" {
		t.Errorf("the reply is %+v", reply)
	}
	left, err := r.srv.game.Lineup(context.Background(), ids[0])
	if err != nil || len(left) != 0 {
		t.Errorf("still in the match: %v, %v", left, err)
	}
}

// stubborn is a game host that cannot take one account out, and that says of another that it had left.
type stubborn struct {
	*fake.Host
	stays, left uint64
	asked       []uint64
}

func (h *stubborn) TakeOut(ctx context.Context, account uint64, id gamehost.MatchID, reason string) (string, error) {
	h.asked = append(h.asked, account)
	switch account {
	case h.stays:
		return "", errors.New("the tick is stuck")
	case h.left:
		return "had left already", nil
	}
	return h.Host.TakeOut(ctx, account, id, reason)
}

// Catches: a match end that stops at the first player who cannot be taken out and leaves the others in.
func TestAPlayerWhoStaysDoesNotKeepTheOthersInTheMatch(t *testing.T) {
	game := &stubborn{Host: fake.New(gamehost.HostInfo{}), stays: 1, left: 2}
	var players []gamehost.PlayerSpec
	for account := uint64(1); account <= 4; account++ {
		players = append(players, gamehost.PlayerSpec{Account: account})
	}
	handoffs, err := game.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{6, 6}}, players, 0)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := sendAway(context.Background(), game, handoffs[0].Match)
	if sent != 2 || len(game.asked) != 4 || err == nil || !strings.Contains(err.Error(), "2 players were sent away, 1 were not") || !strings.Contains(err.Error(), "stuck") {
		t.Errorf("%d sent away, %v asked, %v", sent, game.asked, err)
	}
}

func TestBotsAreListedByTheirOwner(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	r.matches(gamehost.MatchSnapshot{Players: []gamehost.SnapshotPlayer{seat("Alpha", "playing"), seat("Bravo", "playing")},
		Bots: []gamehost.SnapshotBot{{Owner: accounts.ID("Alpha"), Name: "Bot 1", Hero: "Ana", Entity: 0x6A}, {Owner: accounts.ID("Bravo"), Name: "Bot 2"}}})
	var reply struct{ Bots []botRow }
	r.must(&reply, "bots")
	if len(reply.Bots) != 2 || reply.Bots[0].Account != "Alpha" || reply.Bots[0].Entity != "0000006A" || reply.Bots[1].Account != "Bravo#1" {
		t.Errorf("the bots are %+v", reply.Bots)
	}
	r.must(&reply, "bots", "account", "ALPHA")
	if len(reply.Bots) != 1 || reply.Bots[0].Name != "Bot 1" {
		t.Errorf("Alpha's bots are %+v", reply.Bots)
	}
	if got := r.must(nil, "bots", "account", "Zoe"); got != `{"bots":[]}` {
		t.Errorf("nobody's bots: %s", got)
	}
}

func TestSettingSet(t *testing.T) {
	r := newAdminRig(t)
	setting := server.EnvTickCatchUp // it takes only "on"
	r.refused([]string{"OW174_NOT_ONE"}, "setting.set", "name", "OW174_NOT_ONE", "value", "on")
	r.refused([]string{`"ON"`, "on"}, "setting.set", "name", setting, "value", "ON")
	changed := func() []settingRow {
		var reply struct{ Settings []settingRow }
		r.must(&reply, "changes")
		return reply.Settings
	}
	r.must(nil, "setting.set", "name", " "+setting+" ", "value", " on ")
	if rows := changed(); len(rows) != 1 || rows[0].Name != setting || rows[0].Value != "on" || !rows[0].Changed || rows[0].Kind != "choice" {
		t.Errorf("the changes are %+v", rows)
	}
	r.must(nil, "setting.set", "name", setting, "value", "")
	if rows := changed(); len(rows) != 0 {
		t.Errorf("a setting that was taken off is still in the changes: %+v", rows)
	}
	text := ""
	for _, row := range r.srv.settingRows() {
		if row.Kind == "text" {
			text = row.Name
			break
		}
	}
	r.refused(nil, "setting.set", "name", text, "value", "a\nb")
	r.blockWrites(r.srv.kept.path)
	r.refused([]string{"set, but not kept for the next start"}, "setting.set", "name", setting, "value", "on")
	if got := r.srv.switches.Lookup(setting); got != "on" {
		t.Errorf("the setting is %q after the failed write, want on", got)
	}
}

func TestSigninsClearForgetsOldUnusedOnes(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	now := time.Now()
	r.srv.store = signin.New(signin.Config{Now: func() time.Time { return now }})
	issue := func(name string) {
		if _, err := r.srv.store.Issue(name); err != nil {
			t.Fatal(err)
		}
	}
	issue("Alpha") // of the player who is connected
	issue("Bravo")
	now = now.Add(11 * time.Minute)
	issue("Cid") // just now, so its game may still be on the way
	var reply clearReply
	r.must(&reply, "signins.clear")
	if reply.Cleared != 1 || reply.Left != 2 || reply.Message == "" {
		t.Errorf("the reply is %+v", reply)
	}
}

func TestAuditList(t *testing.T) {
	r := newAdminRig(t)
	for _, name := range []string{"Ana", "Bea", "Cid"} {
		r.refused(nil, "account.kick", "name", name+"/")
		r.refused(nil, "account.unavoid", "name", name)
	}
	list := func(args ...string) (seqs []uint64) {
		var reply struct {
			Entries []auditRow
			Total   uint64
			Head    string
		}
		r.must(&reply, "audit.list", args...)
		for _, e := range reply.Entries {
			seqs = append(seqs, e.Seq)
			if e.Actor != "admin" || e.Act == "" || e.Time == "" || e.Args["name"] == "" {
				t.Errorf("an entry is %+v", e)
			}
		}
		if reply.Total != 6 || reply.Head == "" {
			t.Errorf("total %d, head %q", reply.Total, reply.Head)
		}
		return seqs
	}
	if got := list("limit", "2"); !slices.Equal(got, []uint64{5, 6}) {
		t.Errorf("the last two are %v", got)
	}
	if got := list("limit", " 2 ", "after", "1"); !slices.Equal(got, []uint64{2, 3}) {
		t.Errorf("two after 1 are %v", got)
	}
	for _, limit := range []string{"0", "1001", "x", "-1"} {
		r.refused([]string{"1 to 1000"}, "audit.list", "limit", limit)
		r.refused([]string{"1 to 1000"}, "log.tail", "limit", limit)
	}
	r.refused(nil, "audit.list", "after", "x")
	// A line changed by hand breaks the chain; the server keeps its file open, so a copy is damaged.
	raw, err := os.ReadFile(r.paths.AuditLog)
	if err != nil {
		t.Fatal(err)
	}
	r.srv.security.auditPath += ".damaged"
	if err := os.WriteFile(r.srv.security.auditPath, []byte(strings.Replace(string(raw), "Bea", "Eve", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	r.refused([]string{"audit"}, "audit.list")
}

func TestLogTail(t *testing.T) {
	r := newAdminRig(t)
	tail := func(args ...string) []logLine {
		t.Helper()
		var reply struct{ Lines []logLine }
		text := r.must(&reply, "log.tail", args...)
		if reply.Lines == nil {
			t.Errorf("lines is no list: %s", text)
		}
		return reply.Lines
	}
	write := func(text string) {
		if err := os.WriteFile(r.srv.logFile, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := tail(); len(got) != 0 {
		t.Errorf("no file: %v", got)
	}
	write("")
	if got := tail(); len(got) != 0 {
		t.Errorf("an empty file: %v", got)
	}
	key := strings.Repeat("0aF9", 8)
	write("12:00:01 started\r\n12:00:02.345 ! no disk\r\n\tat a stack\n12:00:03 the key " + key + " and " + key[1:] + "\n12:00:04 " + strings.Repeat("ä", 1001) + "\n")
	want := []logLine{{"12:00:01", "info", "started"}, {"12:00:02.345", "warn", "no disk"}, {"", "info", "\tat a stack"},
		{"12:00:03", "info", "the key [hidden] and " + key[1:]}, {"12:00:04", "info", strings.Repeat("ä", 1000) + "..."}}
	if got := tail("limit", " 5 "); !slices.Equal(got, want) {
		t.Errorf("the lines are %q", got)
	}
	if got := tail("limit", "1"); !slices.Equal(got, want[4:]) {
		t.Errorf("the last line is %q", got)
	}
	if got := tail("level", "Warn", "limit", "1"); !slices.Equal(got, want[1:2]) {
		t.Errorf("the last warning is %q", got)
	}
	r.refused([]string{"info", "warn"}, "log.tail", "level", "error")

	// Of a big file only the end is read, from the first whole line on.
	var b strings.Builder
	b.WriteString("12:00:00 ! the first\n")
	for i := 0; b.Len() <= logTailBytes+4096; i++ {
		fmt.Fprintf(&b, "12:00:01 line %d\n", i)
	}
	write(b.String())
	lines := tail("limit", "1000")
	if len(lines) != 1000 || !strings.HasPrefix(lines[0].Text, "line ") {
		t.Errorf("%d lines of the big file, the first is %+v", len(lines), lines[0])
	}
	if got := tail("level", "warn"); len(got) != 0 {
		t.Errorf("a warning before the part that is read: %v", got)
	}
}

// Catches: a key that is cut in two by the longest line and then no longer looks like one.
func TestAKeyAtTheCutOfALineIsHidden(t *testing.T) {
	key := strings.Repeat("ab", 32)
	lines := logLines([]byte("12:00:00 "+strings.Repeat("x", 980)+" "+key+"\n"), 1, false)
	if strings.Contains(lines[0].Text, "abab") {
		t.Errorf("the line ends with %q", lines[0].Text[970:])
	}
}

func TestInfoHeroesAndBodies(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	r.matches(gamehost.MatchSnapshot{}, gamehost.MatchSnapshot{Ended: true})
	var info serverInfoReply
	r.must(&info, "server.info")
	if info.Players != 1 || info.Matches != 1 || info.Searching != 0 {
		t.Errorf("the info is %+v", info)
	}
	var heroes struct{ Heroes []heroRow }
	r.must(&heroes, "heroes")
	if len(heroes.Heroes) < 30 || heroes.Heroes[0].Role == "" {
		t.Errorf("%d heroes, the first is %+v", len(heroes.Heroes), heroes.Heroes[0])
	}
	var accuracy map[string]json.RawMessage
	r.must(&accuracy, "queue.accuracy")
	if string(accuracy["queue_accuracy"]) != "[]" {
		t.Errorf("the accuracy is %s", accuracy)
	}
}
