// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

// The login lists every achievement (28001 +0x90). An achievement's criterion a match reports earns it: the client gets
// 28002 with it, its spray arrives as Reaper's unlock (24901), the profile keeps both, and the same report earns nothing again.
func TestAReportedCriterionEarnsTheAchievementOnTheClient(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	list := f.h.Server.Content.Achievements.List(a.account.Profile)
	if n := len(list["+0x90"].([]any)); n != 154 {
		t.Fatalf("the catalogue lists %d achievements", n)
	}
	const reaperUlt, criterion, spray = 0x0E60000000000002, 0x0D80000000001B63, 0x0250000000000760
	report := gamehost.Progress{Account: a.account.ID, Criteria: []uint64{criterion}, Card: guidname.CardQuickPlay}
	arcade := report
	arcade.Card = 7 // an arcade card: "in Quick or Competitive Play" is not met there
	f.h.Server.LockState()
	handlers.GameProgress(f.h.Server, arcade)
	f.h.Server.UnlockState()
	for _, m := range a.Flush() {
		if m.CRC == jamgroups.Achievements && m.ID == 28002 {
			t.Fatal("an arcade match earned it")
		}
	}
	f.h.Server.LockState()
	handlers.GameProgress(f.h.Server, report)
	f.h.Server.UnlockState()
	earned := a.Expect(jamgroups.Achievements, 28002)
	if got := jamcodec.UintAt(jamcodec.MessageAt(earned.Value, "+0x78"), "+0x0"); got != reaperUlt {
		t.Fatalf("28002 names %016X", got)
	}
	if got := jamcodec.UintAt(a.Expect(jamgroups.HeroCatalog, 24901).Value, "+0x80"); got != spray {
		t.Fatalf("the unlock sent is %016X", got)
	}
	p := a.account.Profile
	if _, ok := p.Achievements[guid.Format(reaperUlt)]; !ok || !p.UnlockedGUIDs()[spray] {
		t.Fatalf("the profile keeps %v and the spray %v", p.Achievements, p.UnlockedGUIDs()[spray])
	}
	f.h.Server.LockState()
	handlers.GameProgress(f.h.Server, report)
	f.h.Server.UnlockState()
	for _, m := range a.Flush() {
		if m.CRC == jamgroups.Achievements && m.ID == 28002 {
			t.Fatal("earned twice")
		}
	}
}

// A queue match's result earns what its numbers met once its career is filed (a kill streak of 20 in one game): 28002
// after the match's 24304. A custom game's result (no card) earns nothing.
func TestAQueueResultEarnsTheAchievementsOfItsNumbers(t *testing.T) {
	const killstreak = 0x0E6000000000015D
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	result := func(card uint64) gamehost.Result { // each of its own match: a result is taken once
		return gamehost.Result{Account: a.account.ID, Match: gamehost.MatchID{int64(card&0xFFFF) + 1, 1}, Outcome: 1, Played: 300,
			Card: card, Map: guidname.MapHanamura,
			Heroes: []gamehost.HeroResult{{Hero: guidname.HeroSoldier76, Bests: map[uint64]float64{guidname.StatKillstreakBest: 20}}}}
	}
	f.h.Server.LockState()
	handlers.GameResult(f.h.Server, result(0), time.Unix(1e9, 0))
	f.h.Server.UnlockState()
	a.Expect(jamgroups.ProgressionIn, 24304)
	for _, m := range a.Flush() {
		if m.CRC == jamgroups.Achievements {
			t.Fatalf("a custom game's result sent %d", m.ID)
		}
	}
	f.h.Server.LockState()
	handlers.GameResult(f.h.Server, result(guidname.CardQuickPlay), time.Unix(1e9, 0))
	f.h.Server.UnlockState()
	a.Expect(jamgroups.ProgressionIn, 24304)
	earned := a.Expect(jamgroups.Achievements, 28002)
	if got := jamcodec.UintAt(jamcodec.MessageAt(earned.Value, "+0x78"), "+0x0"); got != killstreak {
		t.Fatalf("28002 names %016X", got)
	}
}

// The career ones earn from ordinary queue results through the career they file: 100 won Quick Play matches on Eichenwalde
// with a medal each (Medals 0x...373 on the hero played, as the live result of 2026-11-16 carried it) earn 50 medals at the
// fiftieth and 100 games won (the maps' Map Wins) at the hundredth, each once.
func TestQueueResultsEarnTheCareerAchievements(t *testing.T) {
	const wins100, medals50 = 0x0E60000000000156, 0x0E60000000000160
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	p := a.account.Profile
	earned := func(id uint64) bool { _, ok := p.Achievements[guid.Format(id)]; return ok }
	for i := 1; i <= 100; i++ {
		f.h.Server.LockState()
		handlers.GameResult(f.h.Server, gamehost.Result{Account: a.account.ID, Match: gamehost.MatchID{int64(i), 1}, Outcome: 1,
			Played: 300, Card: guidname.CardQuickPlay,
			Map: guidname.MapEichenwalde, Heroes: []gamehost.HeroResult{{Hero: guidname.HeroReaper,
				Totals: map[uint64]float64{guidname.StatMedals: 1, guidname.StatTimePlayed: 300}}}}, time.Unix(1e9, 0))
		f.h.Server.UnlockState()
		switch i {
		case 49:
			if earned(medals50) {
				t.Fatal("50 medals earned at 49")
			}
		case 50:
			if !earned(medals50) {
				t.Fatal("50 medals not earned at 50")
			}
		case 99:
			if earned(wins100) {
				t.Fatal("100 wins earned at 99")
			}
		}
	}
	if !earned(wins100) {
		t.Fatal("100 wins not earned at 100")
	}
	n := 0
	for _, m := range a.Flush() {
		if m.CRC == jamgroups.Achievements && m.ID == 28002 {
			n++
		}
	}
	if n > 2 {
		t.Errorf("%d notices (28002), want at most the two", n)
	}
}

// A player whose lobby link is gone keeps what the match reported: the result (its career, experience and achievements),
// a criterion met during the match and the leave of a queue match all land in its saved profile, nothing is sent, the same
// result again changes nothing, and the next login lists the achievements earned.
func TestReportsOfAnOfflinePlayerLandInItsSavedProfile(t *testing.T) {
	const reaperUlt, criterion, killstreak = 0x0E60000000000002, 0x0D80000000001B63, 0x0E6000000000015D
	f := newFixture(t, matchmaker.Settings{})
	account, err := f.h.Registry.Get("Beta") // never logged in: no session
	if err != nil {
		t.Fatal(err)
	}
	s := f.h.Server
	saved := func() *accounts.Profile {
		t.Helper()
		p, err := accounts.LoadOrCreate(account.Path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	level, experience := account.Profile.Level, account.Profile.Experience
	won := gamehost.Result{Account: account.ID, Match: gamehost.MatchID{5, 5}, Outcome: 1, Played: 300, Card: guidname.CardQuickPlay,
		Map: guidname.MapHanamura, Heroes: []gamehost.HeroResult{{Hero: guidname.HeroSoldier76,
			Bests: map[uint64]float64{guidname.StatKillstreakBest: 20}}}}
	s.LockState()
	handlers.GameResult(s, won, time.Unix(1e9, 0))
	handlers.GameProgress(s, gamehost.Progress{Account: account.ID, Match: gamehost.MatchID{6, 6}, Criteria: []uint64{criterion},
		Card: guidname.CardQuickPlay})
	handlers.GameLeft(s, gamehost.Left{Account: account.ID, Name: "Beta", Match: gamehost.MatchID{6, 6}, Card: guidname.CardQuickPlay})
	s.UnlockState()
	p := saved()
	if p.Level == level && p.Experience == experience {
		t.Fatalf("no experience saved: level %d, experience %d", p.Level, p.Experience)
	}
	if _, ok := p.Achievements[guid.Format(killstreak)]; !ok || len(p.Career) == 0 {
		t.Fatalf("the result's career %v and achievements %v", p.Career, p.Achievements)
	}
	if _, ok := p.Achievements[guid.Format(reaperUlt)]; !ok {
		t.Fatalf("the criterion's achievement: %v", p.Achievements)
	}
	if p.LeftGames != 0b01 { // the result's match completed, then the leave of the other
		t.Fatalf("the leave history %#x, want 0b01", p.LeftGames)
	}
	raw, _ := os.ReadFile(account.Path)
	s.LockState()
	handlers.GameResult(s, won, time.Unix(1e9, 0))
	handlers.GameLeft(s, gamehost.Left{Account: account.ID, Name: "Beta", Match: gamehost.MatchID{6, 6}, Card: guidname.CardQuickPlay})
	s.UnlockState()
	if again, _ := os.ReadFile(account.Path); string(again) != string(raw) {
		t.Fatal("the same result and leave again changed the saved profile")
	}
	a := f.login("Beta")
	listed := map[uint64]bool{}
	for _, e := range jamcodec.ListAt(a.Expect(jamgroups.Achievements, 28001).Value, "+0x78") {
		listed[jamcodec.UintAt(e.(jamcodec.Message), "+0x0")] = true
	}
	if !listed[killstreak] || !listed[reaperUlt] {
		t.Fatalf("the login's 28001 lists %v", listed)
	}
}

// The client is told a queue result in one go, in the order 24304, 20813, then the notices (28002): a level the result
// gives earns its achievement with it.
func TestAResultsMessagesComeInOrder(t *testing.T) {
	const level10 = 0x0E60000000000157
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	s := f.h.Server
	s.LockState()
	p := a.account.Profile
	p.Level, p.Experience = 9, accounts.LevelCost(9)-10
	delete(p.Achievements, guid.Format(level10))
	s.UnlockState()
	a.Flush()
	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: gamehost.MatchID{3, 3}, Outcome: 1, Played: 300,
		Card: guidname.CardQuickPlay, Map: guidname.MapHanamura}, time.Unix(1e9, 0))
	s.UnlockState()
	a.Expect(jamgroups.ProgressionIn, 24304)
	a.Expect(jamgroups.Lobby, 20813)
	earned := a.Expect(jamgroups.Achievements, 28002)
	if got := jamcodec.UintAt(jamcodec.MessageAt(earned.Value, "+0x78"), "+0x0"); got != level10 {
		t.Fatalf("28002 names %016X", got)
	}
}

// A level set from outside a match (an operator's account.balance; items given, a box opened and a purchase call the same
// ProfileChanged) earns its achievement at once: an online player gets 28002, an offline one finds it saved and listed at
// its next login.
func TestAProfileChangeEarnsTheLevelAchievements(t *testing.T) {
	const level50 = 0x0E60000000000159
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	s := f.h.Server
	s.LockState()
	a.account.Profile.Level = 50
	delete(a.account.Profile.Achievements, guid.Format(level50)) // the test profile's level earned it at login
	s.UnlockState()
	a.Flush()
	s.LockState()
	handlers.ProfileChanged(s, a.account.ID)
	s.UnlockState()
	earned := map[uint64]bool{}
	for _, m := range a.Flush() {
		if m.CRC == jamgroups.Achievements && m.ID == 28002 {
			earned[jamcodec.UintAt(jamcodec.MessageAt(m.Value, "+0x78"), "+0x0")] = true
		}
	}
	if !earned[level50] {
		t.Fatalf("28002 named %v", earned)
	}
	account, err := f.h.Registry.Get("Beta") // never logged in: no session
	if err != nil {
		t.Fatal(err)
	}
	s.LockState()
	account.Profile.Level = 50
	delete(account.Profile.Achievements, guid.Format(level50))
	handlers.ProfileChanged(s, account.ID)
	s.UnlockState()
	saved, err := accounts.LoadOrCreate(account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.Achievements[guid.Format(level50)]; !ok {
		t.Fatalf("the saved profile holds %v", saved.Achievements)
	}
}

// A camera a spectator saved (gamehost.CameraSaved) is kept in its profile on disk, in place of the one of the same map and
// key; another key or map keeps its own.
func TestASavedSpectatorCameraIsKeptInTheProfile(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	s := f.h.Server
	save := func(c gamehost.SavedCamera) {
		s.LockState()
		handlers.GameCameraSaved(s, gamehost.CameraSaved{Account: a.account.ID, Match: gamehost.MatchID{7, 7}, Camera: c})
		s.UnlockState()
	}
	first := gamehost.SavedCamera{Map: guidname.MapHanamura, Index: 2, Position: [3]float64{1, 2, 3}, Yaw: 100, Pitch: -50, FOV: 60}
	other := gamehost.SavedCamera{Map: guidname.MapHanamura, Index: 3, Position: [3]float64{4, 5, 6}, FOV: 70}
	again := first
	again.Position, again.FOV = [3]float64{7, 8, 9}, 50
	save(first)
	save(other)
	save(again)
	p, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.SpectatorCameras; len(got) != 2 || got[0] != other || got[1] != again {
		t.Fatalf("the saved profile's cameras %+v, want %+v then %+v", got, other, again)
	}
}
