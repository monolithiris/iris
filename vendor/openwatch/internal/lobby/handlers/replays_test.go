// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/replays"
	"openwatch/internal/testutil"
)

const replayRoot = "http://127.0.0.1:13728/"

// newReplayFixture is a lobby with a replay store in a temporary folder.
func newReplayFixture(t *testing.T) (*fixture, *replays.Store) {
	t.Helper()
	store, err := replays.Open(filepath.Join(t.TempDir(), "replays"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return replayFixture(t, store), store
}

func replayFixture(t *testing.T, store *replays.Store) *fixture {
	t.Helper()
	return replayFixtureWith(t, store, nil)
}

// replayFixtureWith is replayFixture whose matchmaker has the queue cards' rules and the test install's maps (nil: none).
func replayFixtureWith(t *testing.T, store *replays.Store, rules map[uint64]matchmaker.QueueRules) *fixture {
	t.Helper()
	var maps *catalog.GameMaps
	if rules != nil {
		var err error
		if maps, err = catalog.LoadGameMaps(lobbytest.FindData(t), listInstall{}); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{t: t}
	f.h = lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		s.Replays = lobby.Replays{Store: store, Root: replayRoot, Lookups: replays.NewLookups()}
		f.mm = matchmaker.New(s.MatchEnv(), maps, rules, matchmaker.Settings{})
		s.Matchmaker = f.mm
		handlers.Register(s, f.mm)
	}, lobby.Settings{})
	return f
}

var replayMatch = gamehost.MatchID{0x16ac2d93056c83bd, 0x2c51dd562d3823fd}

// saveReplay hands the lobby a finished recording of a match Alpha (team 1) won against Bravo and a bot (team 2), as the game
// server does at the match's end.
func saveReplay(f *fixture, a, b *player) gamehost.ReplaySaved {
	f.t.Helper()
	file := filepath.Join(f.t.TempDir(), "match.reel")
	if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
		f.t.Fatal(err)
	}
	ev := gamehost.ReplaySaved{Match: replayMatch, Map: 0x080000000000066D, Mode: 0x0230000000000017, File: file, Bytes: 19,
		Start: time.Unix(1_790_000_000, 0), Seconds: 232, Winner: 1, Players: []gamehost.ReplayPlayer{
			{Account: a.account.ID, Name: "Alpha", Team: 1, Hero: 0x02E0000000000002},
			{Account: b.account.ID, Name: "Bravo", Team: 2},
			{Name: "Bot", Team: 2, Bot: true},
		}}
	f.h.Server.LockState()
	handlers.GameReplaySaved(f.h.Server, f.mm, ev)
	f.h.Server.UnlockState()
	return ev
}

// checkKey verifies K128 fields: +0x0 client build, +0xC format 1, +0xE nonzero, 32-byte zero version, and +0x30 base path.
func checkKey(t *testing.T, key jamcodec.Message, code string) {
	t.Helper()
	if jamcodec.UintAt(key, "+0x0") != 104319 || jamcodec.IntAt(key, "+0x8") != 0 || jamcodec.UintAt(key, "+0xC") != 1 ||
		jamcodec.UintAt(key, "+0xE") != 1 || jamcodec.StringAt(key, "+0x30") != "r/16ac2d93056c83bd-2c51dd562d3823fd/" ||
		jamcodec.StringAt(key, "+0x58") != code {
		t.Fatalf("key %v", key)
	}
	for _, b := range jamcodec.ListAt(key, "+0x10") {
		if n, _ := jamcodec.Uint(b); n != 0 {
			t.Fatalf("content version %v", jamcodec.ListAt(key, "+0x10"))
		}
	}
}

func uuidOf(m jamcodec.Message) gamehost.MatchID {
	return gamehost.MatchID{int64(jamcodec.UintAt(m, "+0x0")), int64(jamcodec.UintAt(m, "+0x8"))}
}

func setReplayComment(p *player, match gamehost.MatchID, text string) jamcodec.Message {
	p.Send(jamgroups.ReplaysOut, 51907, jamcodec.Message{"+0x78": jamcodec.Message{
		"+0x0": jamcodec.ID16Hi(uint64(match[0]), uint64(match[1])), "+0x10": text,
	}})
	return p.Expect(jamgroups.Replays, 51811).Value
}

func TestReplayCommentIsPrivateAndSurvivesAStoreReopen(t *testing.T) {
	f, store := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51802)
	const comment = "Review the second fight"
	answer := setReplayComment(a, replayMatch, comment)
	record := jamcodec.MessageAt(answer, "+0x78")
	if jamcodec.IntAt(answer, "+0xB0") != 0 || uuidOf(jamcodec.MessageAt(record, "+0x0")) != replayMatch ||
		jamcodec.StringAt(record, "+0x10") != comment {
		t.Fatalf("51811 %v", answer)
	}
	if invalid := setReplayComment(a, replayMatch, strings.Repeat("x", 512)); jamcodec.IntAt(invalid, "+0xB0") != 1 {
		t.Fatalf("51811 for an oversized comment = %v", invalid)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := replays.Open(store.Dir(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	f = replayFixture(t, reopened)
	a, b = f.login("Alpha"), f.login("Bravo")
	mine := jamcodec.ListAt(a.Expect(jamgroups.Replays, 51810).Value, "+0x78")
	if len(mine) != 1 {
		t.Fatalf("own notes = %v", mine)
	}
	record = mine[0].(jamcodec.Message)
	if uuidOf(jamcodec.MessageAt(record, "+0x0")) != replayMatch || jamcodec.StringAt(record, "+0x10") != comment {
		t.Fatalf("own note = %v", record)
	}
	if others := jamcodec.ListAt(b.Expect(jamgroups.Replays, 51810).Value, "+0x78"); len(others) != 0 {
		t.Fatalf("another player's notes = %v", others)
	}
	if answer := setReplayComment(a, replayMatch, ""); jamcodec.IntAt(answer, "+0xB0") != 0 ||
		jamcodec.StringAt(jamcodec.MessageAt(answer, "+0x78"), "+0x10") != "" {
		t.Fatalf("51811 clearing a note = %v", answer)
	}
	a.Close()
	testutil.WaitFor(t, "Alpha gone", func() bool { return f.h.Server.SessionOf(a.account.ID) == nil })
	if notes := jamcodec.ListAt(f.login("Alpha").Expect(jamgroups.Replays, 51810).Value, "+0x78"); len(notes) != 0 {
		t.Fatalf("notes after removal = %v", notes)
	}
}

func TestReplayCommentRequiresAccessToTheReplay(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51802)
	for _, match := range []gamehost.MatchID{replayMatch, {1, 2}} {
		answer := setReplayComment(c, match, "an outsider's note")
		record := jamcodec.MessageAt(answer, "+0x78")
		if jamcodec.IntAt(answer, "+0xB0") != 2 || uuidOf(jamcodec.MessageAt(record, "+0x0")) != match ||
			jamcodec.StringAt(record, "+0x10") != "" {
			t.Fatalf("51811 for an inaccessible replay = %v", answer)
		}
	}
}

func TestReplayLinkReportAcknowledgesAndPersistsTheReport(t *testing.T) {
	f, store := newReplayFixture(t)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51802)
	shared, err := store.Share([2]uint64{uint64(replayMatch[0]), uint64(replayMatch[1])}, a.account.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	const reason = "Inappropriate replay link"
	typed := strings.ToLower(shared.Code)
	for _, text := range []string{reason, "Duplicate report"} {
		c.Send(jamgroups.ReplaysOut, 51908, jamcodec.Message{"+0x78": typed, "+0xA0": text})
		answer := c.Expect(jamgroups.Replays, 51819).Value
		if jamcodec.StringAt(answer, "+0x78") != typed || jamcodec.UintAt(answer, "+0xA0") != 0 {
			t.Fatalf("51819 = %v", answer)
		}
	}
	c.Send(jamgroups.ReplaysOut, 51908, jamcodec.Message{"+0x78": strings.Repeat(" ", 2048) + typed, "+0xA0": reason})
	if answer := c.Expect(jamgroups.Replays, 51819).Value; jamcodec.StringAt(answer, "+0x78") != typed {
		t.Fatalf("51819 echoed a %d-byte code, want %d", len(jamcodec.StringAt(answer, "+0x78")), len(typed))
	}
	c.Send(jamgroups.ReplaysOut, 51908, jamcodec.Message{"+0x78": "?", "+0xA0": "Invalid link"})
	unknown := "ZZZZZZ"
	if unknown == shared.Code {
		unknown = "YYYYYY"
	}
	c.Send(jamgroups.ReplaysOut, 51908, jamcodec.Message{"+0x78": unknown, "+0xA0": "Unknown link"})
	c.Send(jamgroups.ReplaysOut, 51908, jamcodec.Message{"+0x78": typed, "+0xA0": strings.Repeat("x", 512)})
	if replies := messagesOf(c.Collect(150*time.Millisecond), jamgroups.Replays, 51819); len(replies) != 0 {
		t.Fatalf("acknowledged an invalid replay report: %v", replies)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := replays.Open(store.Dir(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.ReportLink(typed, c.account.ID, "Duplicate after restart", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Flush(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(reopened.Dir(), "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Reports []struct {
			Match    gamehost.MatchID
			Code     string
			Reporter uint64
			Reason   string
		} `json:"link_reports"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Reports) != 1 || saved.Reports[0].Match != replayMatch || saved.Reports[0].Code != shared.Code ||
		saved.Reports[0].Reporter != c.account.ID || saved.Reports[0].Reason != reason {
		t.Fatalf("saved replay reports = %+v", saved.Reports)
	}
}

func TestAMatchsReplayGivesEachPlayerARowTheClientShows(t *testing.T) {
	f, store := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	ev := saveReplay(f, a, b)

	row := a.Expect(jamgroups.Replays, 51800).Value
	summary := jamcodec.MessageAt(row, "+0x78")
	if uuidOf(jamcodec.MessageAt(summary, "+0x0")) != replayMatch || jamcodec.UintAt(summary, "+0x38") != 232 ||
		jamcodec.UintAt(summary, "+0x10") != ev.Map || len(jamcodec.ListAt(row, "+0xD8")) != 3 {
		t.Fatalf("51800 %v", row)
	}
	record := jamcodec.MessageAt(a.Expect(jamgroups.Replays, 51802).Value, "+0x78")
	checkKey(t, jamcodec.MessageAt(record, "+0x0"), "")
	if uuidOf(jamcodec.MessageAt(record, "+0x98")) != replayMatch {
		t.Fatal("R312 +0x98, which joins the record to its row, is not the match")
	}
	// the row finds the viewer by its account at player +0x0 and its team at +0x24, and its result in the rounds of that team
	players := jamcodec.ListAt(record, "+0x80")
	first := players[0].(jamcodec.Message)
	if jamcodec.UintAt(jamcodec.MessageAt(first, "+0x0"), "+0x0") != a.account.ID || jamcodec.IntAt(first, "+0x24") != 1 {
		t.Fatalf("player %v", first)
	}
	kinds := map[int64]int64{}
	for _, r := range jamcodec.ListAt(record, "+0xE8") {
		kinds[jamcodec.IntAt(r.(jamcodec.Message), "+0x0")] = jamcodec.IntAt(r.(jamcodec.Message), "+0x4")
	}
	if kinds[1] != 3 || kinds[2] != 1 || len(kinds) != 2 {
		t.Fatalf("rounds %v: want team 1 Win (3), team 2 Loss (1)", kinds)
	}
	// no card: InstanceType 2 (Custom Game); the length at +0xC8 and the end at +0xD0 + +0xD8
	if jamcodec.IntAt(record, "+0x100") != 2 || jamcodec.UintAt(record, "+0xC8") != 232 ||
		jamcodec.UintAt(record, "+0xD0")+jamcodec.UintAt(record, "+0xD8") != 1_790_000_000+232 {
		t.Fatalf("R312 %v", record)
	}
	// 51807 is the saved list: nothing pinned yet
	if saved := a.Expect(jamgroups.Replays, 51807).Value; len(jamcodec.ListAt(saved, "+0x78")) != 0 {
		t.Fatalf("51807 %v", saved)
	}
	b.Expect(jamgroups.Replays, 51800)
	if _, ok := store.Get([2]uint64{uint64(replayMatch[0]), uint64(replayMatch[1])}); !ok {
		t.Fatal("the store did not keep the replay")
	}
	if _, err := os.Stat(ev.File); !os.IsNotExist(err) {
		t.Fatalf("the recording was not moved into the store: %v", err)
	}
}

func TestTrainingReplayIsDiscardedWithoutARecentMatch(t *testing.T) {
	for _, tt := range []struct {
		name          string
		mode, mapGUID uint64
	}{
		{"Practice Range", guidname.ModePracticeRange, guidname.MapPracticeRange},
		{"Tutorial", guidname.ModeTutorial, guidname.MapTutorial},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, store := newReplayFixture(t)
			a := f.login("Alpha")
			a.Expect(jamgroups.Replays, 51812)
			file := filepath.Join(t.TempDir(), "training.reel")
			if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
				t.Fatal(err)
			}
			start := f.h.Server.Now().Add(-4 * time.Minute)
			f.h.Server.LockState()
			handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
				Match: replayMatch, Mode: tt.mode, Map: tt.mapGUID, File: file,
				Start: start, Seconds: 240, Winner: -1,
				Players: []gamehost.ReplayPlayer{
					{Account: a.account.ID, Name: a.account.Name, Team: 1},
					{Name: "Bot", Team: 2, Bot: true},
				},
			})
			f.h.Server.UnlockState()
			key := [2]uint64{uint64(replayMatch[0]), uint64(replayMatch[1])}
			testutil.WaitFor(t, "the temporary training recording is gone", func() bool {
				_, err := os.Stat(file)
				return os.IsNotExist(err)
			})
			for _, m := range a.Collect(300 * time.Millisecond) {
				if m.CRC == jamgroups.Replays && m.ID == 51800 {
					t.Fatal("training became a recent match")
				}
			}
			if _, ok := store.Get(key); ok {
				t.Fatal("training was filed in the replay store")
			}
		})
	}
}

func TestLoginKeepsAnEarlierMatchAndServesPinnedTrainingWithoutARecentRow(t *testing.T) {
	f, store := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	ev := saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51802)
	a.Close()
	testutil.WaitFor(t, "Alpha gone", func() bool { return f.h.Server.SessionOf(a.account.ID) == nil })

	practice, tutorial := gamehost.MatchID{1, 2}, gamehost.MatchID{3, 4}
	var practiceCode string
	for _, tt := range []struct {
		id            gamehost.MatchID
		mode, mapGUID uint64
	}{
		{practice, guidname.ModePracticeRange, guidname.MapPracticeRange},
		{tutorial, guidname.ModeTutorial, guidname.MapTutorial},
	} {
		file := filepath.Join(t.TempDir(), "training.reel")
		if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
			t.Fatal(err)
		}
		start := ev.Start.Add(time.Hour)
		entry, _, err := store.File(replays.Entry{
			Match: [2]uint64{uint64(tt.id[0]), uint64(tt.id[1])}, Mode: tt.mode, Map: tt.mapGUID,
			Start: start, End: start.Add(time.Minute), Seconds: 60, Winner: -1,
			Players: []replays.Player{{Account: a.account.ID, Name: a.account.Name, Team: 1}},
		}, file, f.h.Server.Now())
		if err != nil {
			t.Fatal(err)
		}
		if tt.id == practice {
			if _, err := store.Pin(entry.Match, a.account.ID, f.h.Server.Now()); err != nil {
				t.Fatal(err)
			}
			shared, err := store.Share(entry.Match, a.account.ID, f.h.Server.Now())
			if err != nil {
				t.Fatal(err)
			}
			practiceCode = shared.Code
		}
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}

	again := f.login("Alpha")
	var rows, records []gamehost.MatchID
	var savedPractice bool
	for {
		m, ok := again.Next(time.Second)
		if !ok || m.Err != nil {
			t.Fatalf("waiting for the login replays: %v", m.Err)
		}
		if m.CRC != jamgroups.Replays {
			continue
		}
		if m.ID == 51812 {
			break
		}
		item := jamcodec.MessageAt(m.Value, "+0x78")
		switch m.ID {
		case 51800:
			id := uuidOf(jamcodec.MessageAt(item, "+0x0"))
			rows = append(rows, id)
			if id == replayMatch {
				peer := jamcodec.ListAt(m.Value, "+0xD8")[1].(jamcodec.Message)
				card := jamcodec.MessageAt(peer, "+0x0")
				if got := jamcodec.UintAt(jamcodec.MessageAt(card, "+0x0"), "+0x0"); got != b.account.ID {
					t.Errorf("the earlier match's peer is %d, want %d", got, b.account.ID)
				}
			}
		case 51802:
			id := uuidOf(jamcodec.MessageAt(item, "+0x98"))
			records = append(records, id)
			if id == practice && !savedPractice {
				t.Error("pinned training record arrived before the saved list could create its slot")
			}
		case 51807:
			for _, pin := range jamcodec.ListAt(m.Value, "+0x78") {
				if uuidOf(jamcodec.MessageAt(pin.(jamcodec.Message), "+0x0")) == practice {
					savedPractice = true
				}
			}
		}
	}
	if want := []gamehost.MatchID{replayMatch}; !slices.Equal(rows, want) {
		t.Errorf("recent matches = %v, want %v", rows, want)
	}
	if want := []gamehost.MatchID{replayMatch, practice}; !slices.Equal(records, want) || !savedPractice {
		t.Errorf("replay records = %v, want %v, saved practice listed = %v", records, want, savedPractice)
	}

	b.Send(jamgroups.ReplaysOut, 51904, jamcodec.Message{"+0x78": practiceCode})
	found := b.Expect(jamgroups.Replays, 51806).Value
	summary := jamcodec.MessageAt(found, "+0xA8")
	if jamcodec.IntAt(found, "+0xA0") != 0 || uuidOf(jamcodec.MessageAt(summary, "+0x80")) != practice {
		t.Errorf("the Practice Range replay could not be imported by code: %v", found)
	}
}

func TestTheEndorsementCardShowsTheHeroEachPlayerEndedOn(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	saveReplay(f, a, b)
	for _, viewer := range []*player{a, b} {
		alpha := jamcodec.ListAt(viewer.Expect(jamgroups.Replays, 51800).Value, "+0xD8")[0].(jamcodec.Message)
		if got := jamcodec.UintAt(alpha, "+0xB8"); got != 0x02E0000000000002 {
			t.Errorf("%s's row: Alpha's card hero +0xB8 = %#x, want the hero Alpha ended on", viewer.account.Name, got)
		}
	}
}

func TestEndorsementCardRebuildsWithAChangedHeroOrPlayer(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	const hero = 0x02E0000000000002
	const icon = 0x0250000000000865
	f.h.Server.LockState()
	for _, peer := range []*player{b, c} {
		peer.account.Profile.Level = 42
		peer.account.Profile.IconGUID = icon
		peer.account.Profile.EndorsementScore = 110
	}
	f.h.Server.UnlockState()

	var shownAccount, shownKey gamehost.MatchID
	var shownHero uint64
	for i, tc := range []struct {
		peer *player
		hero uint64
	}{{b, 0}, {b, hero}, {c, hero}} {
		match := gamehost.MatchID{replayMatch[0], replayMatch[1] + int64(i)}
		end := f.h.Server.Now().Add(time.Duration(i-2) * time.Second)
		playedAt(f, match, 180, end, a, tc.peer)
		file := filepath.Join(t.TempDir(), "match.reel")
		if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
			t.Fatal(err)
		}
		f.h.Server.LockState()
		handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
			Match: match, Card: guidname.CardQuickPlay, Map: guidname.MapHanamura, Mode: guidname.ModeAssault,
			Start: end.Add(-180 * time.Second), Seconds: 180, Winner: 1, File: file, Players: []gamehost.ReplayPlayer{
				{Account: a.account.ID, Name: a.account.Name, Team: 1},
				{Account: tc.peer.account.ID, Name: tc.peer.account.Name, Team: 1, Hero: tc.hero},
			},
		})
		f.h.Server.UnlockState()
		row := a.Expect(jamgroups.Replays, 51800).Value
		summary := jamcodec.MessageAt(row, "+0x78")
		if uuidOf(jamcodec.MessageAt(summary, "+0x0")) != match || !jamcodec.BoolAt(summary, "+0x58") || !jamcodec.BoolAt(row, "+0xF0") {
			t.Fatalf("match %d: row does not open and fill the endorsement menu: %v", i, row)
		}
		p := jamcodec.ListAt(row, "+0xD8")[1].(jamcodec.Message)
		card := jamcodec.MessageAt(p, "+0x0")
		account := uuidOf(jamcodec.MessageAt(card, "+0x0"))
		key := uuidOf(jamcodec.MessageAt(p, "+0x88"))
		// The client updates the hero portrait only when the account or card key changes.
		if account != shownAccount || key != shownKey {
			shownHero = jamcodec.UintAt(p, "+0xB8")
		}
		if shownHero != tc.hero {
			t.Errorf("match %d: rebuilt portrait %#x, want %#x", i, shownHero, tc.hero)
		}
		if i == 2 && key == shownKey {
			t.Errorf("match %d: %s reused the previous player's card key %v", i, tc.peer.account.Name, key)
		}
		shownAccount, shownKey = account, key
		badge := jamcodec.MessageAt(p, "+0x68")
		if uint64(account[0]) != tc.peer.account.ID || jamcodec.UintAt(card, "+0x20") != icon || jamcodec.UintAt(card, "+0x28") == 0 ||
			jamcodec.UintAt(card, "+0x38") != 42 || jamcodec.UintAt(badge, "+0x18") != 3 {
			t.Errorf("match %d: profile card or badge missing: %v, %v", i, card, badge)
		}
	}
}

func TestEndorsementRowFillsThePortraitOfAnUncachedPeer(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	const icon = 0x0250000000000865
	const hero = 0x02E0000000000002
	f.h.Server.LockState()
	b.account.Profile.Level = 42
	b.account.Profile.IconGUID = icon
	b.account.Profile.EndorsementScore = 110
	f.h.Server.UnlockState()
	now := f.h.Server.Now()
	playedAt(f, replayMatch, 180, now, a, b)
	file := filepath.Join(t.TempDir(), "match.reel")
	if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.h.Server.LockState()
	handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
		Match: replayMatch, Card: guidname.CardQuickPlay, Map: guidname.MapHanamura, Mode: guidname.ModeAssault,
		Start: now.Add(-180 * time.Second), Seconds: 180, Winner: 1, File: file, Players: []gamehost.ReplayPlayer{
			{Account: a.account.ID, Name: a.account.Name, Team: 1},
			{Account: b.account.ID, Name: b.account.Name, Team: 1, Hero: hero},
		},
	})
	f.h.Server.UnlockState()
	for {
		msg, ok := a.Next(time.Second)
		if !ok || msg.Err != nil {
			t.Fatalf("waiting for the live endorsement row: %v", msg.Err)
		}
		if msg.CRC == jamgroups.Lobby && (msg.ID == 20816 || msg.ID == 20817) {
			t.Fatalf("live match changed Nearby Players with %d", msg.ID)
		}
		if msg.CRC == jamgroups.Replays && msg.ID == 51800 {
			break
		}
	}
	a.Close()
	b.Close()
	testutil.WaitFor(t, "both match connections closed", func() bool {
		return f.h.Server.SessionOf(a.account.ID) == nil && f.h.Server.SessionOf(b.account.ID) == nil
	})
	viewer := f.login("Alpha")

	var cached jamcodec.Message
	nearby := false
	for {
		msg, ok := viewer.Next(time.Second)
		if !ok || msg.Err != nil {
			t.Fatalf("waiting for the relogin endorsement row: %v", msg.Err)
		}
		if msg.CRC == jamgroups.Lobby && msg.ID == 20816 {
			card := jamcodec.MessageAt(msg.Value, "+0x78")
			if jamcodec.UintAt(jamcodec.MessageAt(card, "+0x0"), "+0x0") == b.account.ID {
				cached = card
				nearby = true
			}
		}
		if msg.CRC == jamgroups.Lobby && msg.ID == 20817 && jamcodec.UintAt(jamcodec.MessageAt(msg.Value, "+0x78"), "+0x0") == b.account.ID {
			nearby = false
		}
		if msg.CRC != jamgroups.Replays || msg.ID != 51800 {
			continue
		}
		// Profile cards read from the player cache, and 51800 copies the endorsement badge into the existing cache entry.
		if cached == nil {
			t.Fatal("N received Bravo's 51800 row before his player card was in the cache")
		}
		if nearby {
			t.Fatal("loading the endorsement card added the offline peer to Nearby Players")
		}
		summary := jamcodec.MessageAt(msg.Value, "+0x78")
		if !jamcodec.BoolAt(summary, "+0x58") || jamcodec.UintAt(summary, "+0x30") != uint64(now.Unix()) {
			t.Fatalf("the relogin row would not open N: %v", summary)
		}
		peer := jamcodec.ListAt(msg.Value, "+0xD8")[1].(jamcodec.Message)
		card, badge := jamcodec.MessageAt(peer, "+0x0"), jamcodec.MessageAt(peer, "+0x68")
		if !strings.HasPrefix(jamcodec.StringAt(cached, "+0x40"), "Bravo#") || jamcodec.UintAt(cached, "+0x20") != icon ||
			jamcodec.UintAt(cached, "+0x38") != 42 || jamcodec.UintAt(cached, "+0x28") == 0 ||
			jamcodec.UintAt(cached, "+0x28") != jamcodec.UintAt(card, "+0x28") ||
			!jamcodec.BoolAt(msg.Value, "+0xF0") || jamcodec.UintAt(badge, "+0x18") != 3 || jamcodec.UintAt(peer, "+0xB8") != hero {
			t.Fatalf("portrait or badge after relogin: cached %v, row card %v, badge %v", cached, card, badge)
		}
		return
	}
}

func TestRecentPlayersShowsAnOfflineOpponentFromAnOldMatch(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	const icon = 0x0250000000000865
	const level = 42
	f.h.Server.LockState()
	b.account.Profile.IconGUID = icon
	b.account.Profile.Level = level
	f.h.Server.UnlockState()
	a.Expect(jamgroups.Replays, 51812)

	file := filepath.Join(t.TempDir(), "match.reel")
	if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
		t.Fatal(err)
	}
	start := f.h.Server.Now().Add(-24 * time.Hour)
	f.h.Server.LockState()
	handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
		Match: replayMatch, Mode: guidname.ModeDeathmatch, Start: start, Seconds: 240, Winner: 1, File: file,
		Players: []gamehost.ReplayPlayer{
			{Account: a.account.ID, Name: a.account.Name, Hero: guidname.HeroMei, Team: 1},
			{Account: b.account.ID, Name: b.account.Name, Hero: guidname.HeroMei, Team: 2},
		},
	})
	f.h.Server.UnlockState()
	a.Expect(jamgroups.Replays, 51802)
	a.Close()
	b.Close()
	testutil.WaitFor(t, "both match connections closed", func() bool {
		return f.h.Server.SessionOf(a.account.ID) == nil && f.h.Server.SessionOf(b.account.ID) == nil
	})

	viewer := f.login("Alpha")
	var cached jamcodec.Message
	added, removed := 0, 0
	for {
		msg, ok := viewer.Next(time.Second)
		if !ok || msg.Err != nil {
			t.Fatalf("waiting for the Last Match row: %v", msg.Err)
		}
		value := jamcodec.MessageAt(msg.Value, "+0x78")
		if msg.CRC == jamgroups.Lobby && msg.ID == 20816 && jamcodec.UintAt(jamcodec.MessageAt(value, "+0x0"), "+0x0") == b.account.ID {
			cached = value
			added++
		}
		if msg.CRC == jamgroups.Lobby && msg.ID == 20817 && jamcodec.UintAt(value, "+0x0") == b.account.ID {
			if added == 0 {
				t.Error("Nearby removal must follow the cache write")
			}
			removed++
		}
		if msg.CRC != jamgroups.Replays || msg.ID != 51800 {
			continue
		}
		if added != 1 || removed != 1 || jamcodec.StringAt(cached, "+0x40") != b.account.BattleTag() ||
			jamcodec.UintAt(cached, "+0x20") != icon || jamcodec.IntAt(cached, "+0x38") != level {
			t.Errorf("Last Match needs Bravo's profile in the cache and off Nearby: %v, added %d, removed %d", cached, added, removed)
		}
		if uuidOf(jamcodec.MessageAt(value, "+0x0")) != replayMatch || jamcodec.BoolAt(value, "+0x58") || jamcodec.BoolAt(msg.Value, "+0xF0") {
			t.Fatalf("the old match must not offer endorsements: %v", msg.Value)
		}
		players := jamcodec.ListAt(msg.Value, "+0xD8")
		if len(players) != 2 {
			t.Fatalf("the Last Match roster changed: %v", players)
		}
		peer := players[1].(jamcodec.Message)
		card := jamcodec.MessageAt(peer, "+0x0")
		if jamcodec.UintAt(jamcodec.MessageAt(card, "+0x0"), "+0x0") != b.account.ID || jamcodec.UintAt(peer, "+0xB8") != guidname.HeroMei {
			t.Fatalf("the Last Match opponent or final hero changed: %v", peer)
		}
		return
	}
}

// The endorse card's level badge reads the client's player cache, which 51800 only fills from each player's +0x68 when
// its +0xF0 is true; a row with no results filed leaves the cache alone.
func TestARecentMatchRowFillsTheEndorsementLevelBadges(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	b.account.Profile.EndorsementScore = 110
	f.h.Server.UnlockState()
	now := f.h.Server.Now()
	playedAt(f, replayMatch, 180, now, a)
	saveReplay(f, a, b)
	row := a.Expect(jamgroups.Replays, 51800).Value
	if !jamcodec.BoolAt(row, "+0xF0") {
		t.Fatal("51800 +0xF0 false: the client never copies the endorsement levels to the badges")
	}
	bravo := jamcodec.ListAt(row, "+0xD8")[1].(jamcodec.Message)
	if got := jamcodec.IntAt(jamcodec.MessageAt(bravo, "+0x68"), "+0x18"); got != 3 {
		t.Errorf("Bravo's endorsement level = %d, want his stored level 3 though he has no played time", got)
	}

	g, _ := newReplayFixture(t)
	c, d := g.login("Alpha"), g.login("Bravo")
	saveReplay(g, c, d)
	if jamcodec.BoolAt(c.Expect(jamgroups.Replays, 51800).Value, "+0xF0") {
		t.Error("a row with no results filed sets +0xF0 and would overwrite the cached levels")
	}
}

func TestACompletedReplayRowEnablesEndorsementsForItsPlayers(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.h.Server.LockState()
	b.account.Profile.Level = 42
	b.account.Profile.IconGUID = 0x0250000000000865
	b.account.Profile.EndorsementScore = 50
	f.h.Server.UnlockState()
	now := f.h.Server.Now()
	playedAt(f, replayMatch, 180, now, a)
	playedAt(f, replayMatch, 93.5, now, b)
	playedAt(f, replayMatch, 59.5, now, c)
	file := filepath.Join(t.TempDir(), "match.reel")
	if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := gamehost.ReplaySaved{Match: replayMatch, Start: now.Add(-232 * time.Second), Seconds: 232, Winner: 1,
		File: file, Bytes: 19, Players: []gamehost.ReplayPlayer{
			{Account: a.account.ID, Name: a.account.Name, Team: 1}, {Account: b.account.ID, Name: b.account.Name, Team: 1},
			{Account: c.account.ID, Name: c.account.Name, Team: 2},
		}}
	f.h.Server.LockState()
	handlers.GameReplaySaved(f.h.Server, f.mm, ev)
	f.h.Server.UnlockState()

	row := a.Expect(jamgroups.Replays, 51800).Value
	s := jamcodec.MessageAt(row, "+0x78")
	match := uuidOf(jamcodec.MessageAt(s, "+0x0"))
	if match != replayMatch || !jamcodec.BoolAt(s, "+0x58") || jamcodec.UintAt(s, "+0x40") != 4 ||
		jamcodec.UintAt(s, "+0x28") != 232000 || jamcodec.UintAt(s, "+0x30") != uint64(now.Unix()) {
		t.Fatalf("51800 match eligibility metadata: %v", s)
	}
	if got := jamcodec.UintAt(s, "+0x3C"); got != 1 {
		t.Errorf("endorsement viewer's team = %d, want 1", got)
	}
	wants := []uint64{180000, 93500, 59500}
	for i, p := range jamcodec.ListAt(row, "+0xD8") {
		if got := jamcodec.UintAt(p.(jamcodec.Message), "+0xB0"); got != wants[i] {
			t.Errorf("participant %d played %d ms, want %d", i, got, wants[i])
		}
		if got, want := jamcodec.UintAt(p.(jamcodec.Message), "+0xC0"), [...]uint64{1, 1, 2}[i]; got != want {
			t.Errorf("participant %d endorsement team = %d, want %d", i, got, want)
		}
		if i == 1 {
			player := p.(jamcodec.Message)
			card, endorsement := jamcodec.MessageAt(player, "+0x0"), jamcodec.MessageAt(player, "+0x68")
			if jamcodec.UintAt(card, "+0x20") != 0x0250000000000865 || jamcodec.UintAt(card, "+0x28") == 0 ||
				jamcodec.UintAt(card, "+0x38") != 42 || jamcodec.UintAt(endorsement, "+0x18") < 2 {
				t.Errorf("peer's portrait and endorsement missing: card %v, endorsement %v", card, endorsement)
			}
		}
	}
	if s := jamcodec.MessageAt(c.Expect(jamgroups.Replays, 51800).Value, "+0x78"); jamcodec.BoolAt(s, "+0x58") {
		t.Error("the client row permits endorsing with less than a minute played")
	}
	if endorseOf(a, c, match, guidname.IdentifierEndorsementSportsmanship) {
		t.Error("accepted a recipient under the minimum time")
	}
	if !endorseOf(a, b, match, guidname.IdentifierEndorsementGoodTeammate) {
		t.Fatal("refused endorsement under the match ID from the client row")
	}
}

func TestPostMatchEndorsementSummary(t *testing.T) {
	rules, err := matchmaker.LoadRules(filepath.Join(lobbytest.FindData(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name                  string
		card, rulesCard, mode uint64
		want                  bool
	}{
		{"Play vs AI", guidname.CardPlayVsAIAILevel1, 0, guidname.ModeAssault, false},
		{"While You Wait Skirmish", 0, waitingSkirmish, guidname.ModeSkirmish, false},
		{"Quick Play", guidname.CardQuickPlay, 0, guidname.ModeAssault, true},
		{"Competitive", guidname.CardCompetitiveSeason32, 0, guidname.ModeAssault, true},
		{"Deathmatch", 0x063000000000003B, 0, guidname.ModeDeathmatch, true},
	} {
		t.Run(c.name, func(t *testing.T) { endorsementRowOf(t, rules, c.card, c.rulesCard, c.mode, c.want) })
	}
}

// endorsementRowOf plays a won match of four minutes on the card (or with no card and the rules card's rules) and checks whether
// its replay row offers the endorsements.
func endorsementRowOf(t *testing.T, rules map[uint64]matchmaker.QueueRules, card, rulesCard, mode uint64, want bool) {
	t.Helper()
	store, err := replays.Open(filepath.Join(t.TempDir(), "replays"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := replayFixtureWith(t, store, rules)
	a, b := f.login("Alpha"), f.login("Bravo")
	now := f.h.Server.Now()
	f.h.Server.LockState()
	for _, p := range []*player{a, b} {
		handlers.GameResult(f.h.Server, gamehost.Result{Account: p.account.ID, Match: replayMatch, Team: 1, Outcome: 1, Played: 240,
			Card: card, RulesCard: rulesCard, Map: guidname.MapHanamura}, now)
	}
	f.h.Server.UnlockState()
	file := filepath.Join(t.TempDir(), "match.reel")
	if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.h.Server.LockState()
	handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{Match: replayMatch, Start: now.Add(-240 * time.Second),
		Seconds: 240, Winner: 1, Card: card, Mode: mode, File: file, Bytes: 19,
		Players: []gamehost.ReplayPlayer{{Account: a.account.ID, Name: a.account.Name, Team: 1},
			{Account: b.account.ID, Name: b.account.Name, Team: 1}}})
	f.h.Server.UnlockState()
	row := a.Expect(jamgroups.Replays, 51800).Value
	s := jamcodec.MessageAt(row, "+0x78")
	if got := jamcodec.UintAt(s, "+0x20"); got != mode {
		t.Errorf("N uses +0x20 to group players by game mode: got %#x, want %#x", got, mode)
	}
	if got := jamcodec.UintAt(s, "+0x18"); got != card {
		t.Errorf("recent players uses +0x18 for the queue: got %#x, want %#x", got, card)
	}
	peer := jamcodec.ListAt(row, "+0xD8")[1].(jamcodec.Message)
	// Free-for-all modes offer only opponent endorsement categories even when players share a team number.
	teammate := jamcodec.UintAt(s, "+0x20") != guidname.ModeDeathmatch && jamcodec.IntAt(s, "+0x3C") == jamcodec.IntAt(peer, "+0xC0")
	if teammate != (mode != guidname.ModeDeathmatch) {
		t.Errorf("card %#x: N offers teammate categories %t", card, teammate)
	}
	if got := jamcodec.BoolAt(s, "+0x58"); got != want {
		t.Errorf("card %#x/%#x: the row allows endorsements %v, want %v", card, rulesCard, got, want)
	}
	outcome := uint64(1) // a win
	if want {
		outcome = 4 // the type that opens the endorse screen
	}
	if got := jamcodec.UintAt(s, "+0x40"); got != outcome {
		t.Errorf("card %#x/%#x: the row's type %d, want %d", card, rulesCard, got, outcome)
	}
}

func TestABrokenRecordingIsDroppedAndListsNothing(t *testing.T) {
	f, store := newReplayFixture(t)
	a := f.login("Alpha")
	a.Expect(jamgroups.Replays, 51812) // the login's last Replays list
	f.h.Server.LockState()
	handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{Match: replayMatch, Broken: true,
		Players: []gamehost.ReplayPlayer{{Account: a.account.ID, Team: 1}}})
	f.h.Server.UnlockState()
	for _, m := range a.Collect(300 * time.Millisecond) {
		if m.CRC == jamgroups.Replays {
			t.Fatalf("a broken recording sent %d", m.ID)
		}
	}
	if n, _ := store.Usage(); n != 0 {
		t.Fatalf("%d replays kept", n)
	}
}

func TestShareGivesACodeAnotherAccountImportsAndPinsWhileUnknownCodesFail(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51802) // the match end's row: the store holds the replay
	uuid := jamcodec.ID16Hi(uint64(replayMatch[0]), uint64(replayMatch[1]))

	// SHARE: 51903 {uuid} > 51805 {uuid, 0, code}, then the row's record with the code at +0x110
	a.Send(jamgroups.ReplaysOut, 51903, jamcodec.Message{"+0x78": uuid})
	made := a.Expect(jamgroups.Replays, 51805).Value
	code := jamcodec.StringAt(made, "+0x90")
	if uuidOf(jamcodec.MessageAt(made, "+0x78")) != replayMatch || jamcodec.IntAt(made, "+0x88") != 0 ||
		len(code) != replays.CodeLength {
		t.Fatalf("51805 %v", made)
	}
	if rec := jamcodec.MessageAt(a.Expect(jamgroups.Replays, 51802).Value, "+0x78"); jamcodec.StringAt(rec, "+0x110") != code {
		t.Fatalf("the row's code %q, want %q", jamcodec.StringAt(rec, "+0x110"), code)
	}
	// a player who did not play it may not share it
	c.Send(jamgroups.ReplaysOut, 51903, jamcodec.Message{"+0x78": uuid})
	if refused := c.Expect(jamgroups.Replays, 51805).Value; jamcodec.IntAt(refused, "+0x88") == 0 {
		t.Fatalf("a share by an outsider: %v", refused)
	}

	// Import by another account, typed in lower case: 51806 status 0 whose R248 +0xD0 is the code as typed, then 51815
	typed := strings.ToLower(code)
	c.Send(jamgroups.ReplaysOut, 51904, jamcodec.Message{"+0x78": typed})
	found := c.Expect(jamgroups.Replays, 51806).Value
	summary := jamcodec.MessageAt(found, "+0xA8")
	if jamcodec.StringAt(found, "+0x78") != typed || jamcodec.IntAt(found, "+0xA0") != 0 ||
		jamcodec.StringAt(summary, "+0xD0") != typed || uuidOf(jamcodec.MessageAt(summary, "+0x80")) != replayMatch {
		t.Fatalf("51806 %v", found)
	}
	checkKey(t, jamcodec.MessageAt(summary, "+0x0"), typed)
	added := c.Expect(jamgroups.Replays, 51815).Value
	if jamcodec.StringAt(jamcodec.MessageAt(added, "+0x78"), "+0x20") != typed {
		t.Fatalf("51815 %v", added)
	}

	// PIN by the importer: 51808 {uuid, 0, {uuid, expiry a year after pinning}, R312}; UNPIN: 51809 {uuid, 0}
	c.Send(jamgroups.ReplaysOut, 51905, jamcodec.Message{"+0x78": uuid})
	pinned := c.Expect(jamgroups.Replays, 51808).Value
	if jamcodec.IntAt(pinned, "+0x88") != 0 ||
		jamcodec.IntAt(jamcodec.MessageAt(pinned, "+0x90"), "+0x10") != f.h.Server.Now().Add(replays.PinLifetime).Unix() {
		t.Fatalf("51808 %v", pinned)
	}
	c.Send(jamgroups.ReplaysOut, 51906, jamcodec.Message{"+0x78": uuid})
	if unpinned := c.Expect(jamgroups.Replays, 51809).Value; uuidOf(jamcodec.MessageAt(unpinned, "+0x78")) != replayMatch ||
		jamcodec.IntAt(unpinned, "+0x88") != 0 {
		t.Fatalf("51809 %v", unpinned)
	}

	// an unknown code: 51806 and 51814 with an error; past the minute's bound even a known code is refused
	c.Send(jamgroups.ReplaysOut, 51904, jamcodec.Message{"+0x78": "ZZZZZ2"})
	if miss := c.Expect(jamgroups.Replays, 51806).Value; jamcodec.IntAt(miss, "+0xA0") != 2 || len(jamcodec.MessageAt(miss, "+0xA8")) > 0 &&
		jamcodec.StringAt(jamcodec.MessageAt(miss, "+0xA8"), "+0xD0") != "" {
		t.Fatalf("51806 of an unknown code %v", miss)
	}
	c.Expect(jamgroups.Replays, 51814)
	for range replays.LookupsPerMinute {
		c.Send(jamgroups.ReplaysOut, 51904, jamcodec.Message{"+0x78": code})
	}
	var last jamcodec.Message
	for range replays.LookupsPerMinute {
		last = c.Expect(jamgroups.Replays, 51806).Value
	}
	if jamcodec.IntAt(last, "+0xA0") != 2 {
		t.Fatalf("lookup %d past the bound: %v", replays.LookupsPerMinute+2, last)
	}
}

func TestALoginListsTheRootsTheRowsBeforeTheSavedListAndTheCodes(t *testing.T) {
	f, store := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51802) // the match end's row: the store holds the replay
	shared, err := store.Share([2]uint64{uint64(replayMatch[0]), uint64(replayMatch[1])}, a.account.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	testutil.WaitFor(t, "Alpha gone", func() bool { return f.h.Server.SessionOf(a.account.ID) == nil })
	again := f.h.Login("Alpha")
	var order []uint32
	var roots, mine jamcodec.Message
	for _, m := range again.Collect(time.Second) {
		if m.CRC != jamgroups.Replays {
			continue
		}
		order = append(order, m.ID)
		switch m.ID {
		case 51804:
			roots = m.Value
		case 51817:
			mine = m.Value
		}
	}
	want := []uint32{51804, 51800, 51802, 51807, 51810, 51817, 51812}
	if !slices.Equal(order, want) {
		t.Fatalf("the login's Replays messages %v, want %v", order, want)
	}
	regions := jamcodec.ListAt(roots, "+0x78")
	if len(regions) != 9 {
		t.Fatalf("%d regions", len(regions))
	}
	for _, r := range regions {
		list := jamcodec.ListAt(r.(jamcodec.Message), "+0x8")
		if len(list) != 9 || jamcodec.StringAt(list[8].(jamcodec.Message), "+0x8") != replayRoot ||
			jamcodec.IntAt(list[8].(jamcodec.Message), "+0x0") != 8 {
			t.Fatalf("region %v", r)
		}
	}
	codes := jamcodec.ListAt(mine, "+0x78")
	if len(codes) != 1 || jamcodec.StringAt(codes[0].(jamcodec.Message), "+0x18") != shared.Code {
		t.Fatalf("51817 %v", mine)
	}

	// 51902 is answered first with a 51802 for the row the connection holds
	again.Send(jamgroups.ReplaysOut, 51902, jamcodec.Message{})
	if rec := jamcodec.MessageAt(again.Expect(jamgroups.Replays, 51802).Value, "+0x78"); uuidOf(jamcodec.MessageAt(rec, "+0x98")) != replayMatch {
		t.Fatalf("51902's record %v", rec)
	}
}

func TestStaleTabRequestResendsAMatchEndRowTheClientMissed(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	saveReplay(f, a, b)
	// the client was still in the match and did not keep the match-end row
	row := jamcodec.MessageAt(a.Expect(jamgroups.Replays, 51800).Value, "+0x78")
	if uuidOf(jamcodec.MessageAt(row, "+0x0")) != replayMatch {
		t.Fatalf("match end row %v", row)
	}
	a.Expect(jamgroups.Replays, 51802)
	a.Expect(jamgroups.Replays, 51807)

	a.Send(jamgroups.ReplaysOut, 51902, jamcodec.Message{})
	got := a.Collect(300 * time.Millisecond)
	rows, records := messagesOf(got, jamgroups.Replays, 51800), messagesOf(got, jamgroups.Replays, 51802)
	if len(rows) != 1 || uuidOf(jamcodec.MessageAt(jamcodec.MessageAt(rows[0], "+0x78"), "+0x0")) != replayMatch {
		t.Fatalf("51902 did not resend the 51800 row: %d rows in %v", len(rows), got)
	}
	if len(records) != 1 || uuidOf(jamcodec.MessageAt(jamcodec.MessageAt(records[0], "+0x78"), "+0x98")) != replayMatch {
		t.Fatalf("51902 did not resend the 51802 record: %d records in %v", len(records), got)
	}

	// once confirmed, another 51902 only refills the held row's record
	a.Send(jamgroups.ReplaysOut, 51902, jamcodec.Message{})
	got = a.Collect(300 * time.Millisecond)
	if rows := messagesOf(got, jamgroups.Replays, 51800); len(rows) != 0 {
		t.Fatalf("51902 repeated the 51800 row of a confirmed entry: %v", rows)
	}
	if records := messagesOf(got, jamgroups.Replays, 51802); len(records) != 1 {
		t.Fatalf("51902 sent %d records for a held row, want 1", len(records))
	}
}

func TestRefreshRequestResendsAMatchEndRowTheClientMissed(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b := f.login("Alpha"), f.login("Bravo")
	saveReplay(f, a, b)
	a.Expect(jamgroups.Replays, 51800)
	a.Expect(jamgroups.Replays, 51802)
	a.Expect(jamgroups.Replays, 51807)

	a.Send(jamgroups.ReplaysOut, 51900, jamcodec.Message{})
	got := a.Collect(300 * time.Millisecond)
	if rows, records := messagesOf(got, jamgroups.Replays, 51800), messagesOf(got, jamgroups.Replays, 51802); len(rows) != 1 || len(records) != 1 {
		t.Fatalf("51900 sent %d rows and %d records for the missed match-end row, want 1 and 1", len(rows), len(records))
	}
}

func TestReplayRootUsesTheConnectionsSignIn(t *testing.T) {
	f, _ := newReplayFixture(t)
	referral, err := f.h.SignIn("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	const joinedRoot = "http://replays.example.test:13728/"
	f.h.Server.Replays.RootFor = func(id uint64) string {
		if id == referral.CID {
			return joinedRoot
		}
		return ""
	}
	joined := f.h.DialSignIn(referral)
	joined.Send(jamgroups.OutConnect, lobby.LoginMessage, joined.LoginMessage())
	direct := f.h.Login("Bravo")
	for _, tc := range []struct {
		client *lobbytest.Client
		want   string
	}{{joined, joinedRoot}, {direct, replayRoot}} {
		roots := tc.client.Expect(jamgroups.Replays, 51804).Value
		regions := jamcodec.ListAt(roots, "+0x78")
		if len(regions) == 0 {
			t.Fatal("no replay regions")
		}
		for _, region := range regions {
			list := jamcodec.ListAt(region.(jamcodec.Message), "+0x8")
			if len(list) == 0 {
				t.Fatal("no roots for replay region")
			}
			for _, root := range list {
				if got := jamcodec.StringAt(root.(jamcodec.Message), "+0x8"); got != tc.want {
					t.Fatalf("51804 root = %q, want %q", got, tc.want)
				}
			}
		}
	}
}
