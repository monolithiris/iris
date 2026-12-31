// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
)

var t0 = time.Date(2026, 11, 8, 20, 0, 0, 0, time.UTC)

func TestTheIndexSurvivesARestartWithItsCodesPinsAndImports(t *testing.T) {
	s := openStore(t, 0)
	e := fileMatch(t, s, match(1, t0, 10, 11))
	shared, err := s.Share(e.Match, 10, t0)
	if err != nil {
		t.Fatal(err)
	}
	captureTime := time.Now().UTC()
	if _, err := s.Pin(e.Match, 11, captureTime); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(e.Match, 12); err != nil {
		t.Fatal(err)
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(s.Dir(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := again.Lookup(strings.ToLower(shared.Code))
	if !ok || got.Match != e.Match || got.File != e.File || got.Bytes != e.Bytes || !got.Pinned(11) || !got.Imported(12) {
		t.Fatalf("after the restart: %+v, %v", got, ok)
	}
	if expiry := got.PinExpiry(11); !expiry.Equal(captureTime.Add(PinLifetime)) {
		t.Fatalf("pin expiry after reopening: %v", expiry)
	}
	if len(again.ImportsOf(12)) != 1 || len(again.Shared(10)) != 1 {
		t.Fatal("the imported and shared lists were not kept")
	}
}

func TestReplayFeedbackStopsWithTheIndexWriter(t *testing.T) {
	s := openStore(t, 0)
	e := fileMatch(t, s, match(1, t0, 10))
	shared, err := s.Share(e.Match, 10, t0)
	if err != nil {
		t.Fatal(err)
	}
	const note = "before shutdown"
	if err := s.SetNote(e.Match, 10, note); err != nil {
		t.Fatal(err)
	}
	if err := s.ReportLink(shared.Code, 11, note, t0); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	s.Run(done)
	if err := s.SetNote(e.Match, 10, "late edit"); err == nil {
		t.Error("accepted a comment after the last index write")
	}
	if err := s.ReportLink(shared.Code, 12, "late report", t0); err == nil {
		t.Error("accepted a link report after the last index write")
	}
	again, err := Open(s.Dir(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.NotesOf(10); !slices.Equal(got, []Note{{Match: e.Match, Text: note}}) {
		t.Fatalf("notes after reopen = %v", got)
	}
	if got := again.linkReports; len(got) != 1 || got[0].Reporter != 11 || got[0].Reason != note {
		t.Fatalf("reports after reopen = %v", got)
	}
}

func TestAFileTheIndexDoesNotNameIsRemovedAtOpen(t *testing.T) {
	s := openStore(t, 0)
	fileMatch(t, s, match(1, t0, 10))
	stray := filepath.Join(s.Dir(), strings.Repeat("ab", 16)+".prp")
	if err := os.WriteFile(stray, []byte("half a write"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(s.Dir(), 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatalf("the stray file is still there: %v", err)
	}
}

func TestTheEleventhReplayOfAPlayerDropsItsOldestUnpinnedOne(t *testing.T) {
	s := openStore(t, 0)
	var first Entry
	for k := range PerPlayer {
		e := fileMatch(t, s, match(uint64(k+1), t0.Add(time.Duration(k)*time.Hour), 10))
		if k == 0 {
			first = e
		}
	}
	if recent := s.Recent(10, time.Now()); len(recent) != PerPlayer {
		t.Fatalf("%d replays, want %d", len(recent), PerPlayer)
	}
	_, dropped, err := s.File(match(99, t0.Add(99*time.Hour), 10), writeReel(t, filepath.Dir(s.Dir()), reelFile(t, 10, func(int) int { return 1 })), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 1 || dropped[0].Match != first.Match {
		t.Fatalf("dropped %+v, want the oldest", dropped)
	}
	if _, err := os.Stat(s.Path(first)); !os.IsNotExist(err) {
		t.Fatalf("the dropped file is still there: %v", err)
	}
	if recent := s.Recent(10, time.Now()); len(recent) != PerPlayer {
		t.Fatalf("%d replays after the eleventh", len(recent))
	}
}

func TestTrainingDoesNotDisplaceMatchHistory(t *testing.T) {
	s := openStore(t, 0)
	for k := range PerPlayer {
		e := match(uint64(k+1), t0.Add(time.Duration(k)*time.Hour), 10)
		e.Card, e.Mode = guidname.CardCompetitiveSeason32, guidname.ModeAssault
		fileMatch(t, s, e)
	}
	training := match(91, t0.Add(24*time.Hour), 10)
	training.Map, training.Mode = guidname.MapPracticeRange, guidname.ModePracticeRange
	fileMatch(t, s, training)
	hosted := match(92, t0.Add(25*time.Hour), 10)
	hosted.Map, hosted.Mode = guidname.MapPracticeRange, guidname.ModeRecorded
	fileMatch(t, s, hosted)

	var recent []uint64
	for _, e := range s.Recent(10, time.Now()) {
		recent = append(recent, e.Match[0])
	}
	if want := []uint64{92, 10, 9, 8, 7, 6, 5, 4, 3, 2}; !slices.Equal(recent, want) {
		t.Errorf("recent matches = %v, want %v", recent, want)
	}
	if _, ok := s.Get(training.Match); !ok {
		t.Error("the Practice Range replay was removed from storage")
	}
}

func TestNewerTrainingDoesNotEvictAPlayedMatchAtTheByteCap(t *testing.T) {
	sample := fileMatch(t, openStore(t, 0), match(1, t0, 10))
	s := openStore(t, 2*sample.Bytes)
	old := fileMatch(t, s, match(1, t0, 10))
	training := match(2, t0.Add(time.Hour), 10)
	training.Map, training.Mode = guidname.MapPracticeRange, guidname.ModePracticeRange
	fileMatch(t, s, training)
	latest := fileMatch(t, s, match(3, t0.Add(2*time.Hour), 10))
	recent := s.Recent(10, time.Now())
	if len(recent) != 2 || recent[0].Match != latest.Match || recent[1].Match != old.Match {
		t.Fatalf("kept %v, want both played matches", recent)
	}
	if _, ok := s.Get(training.Match); ok {
		t.Fatal("the old training replay still occupies space")
	}
}

func TestAPinnedReplayOutlivesTheTenNewestAndTheByteCap(t *testing.T) {
	s := openStore(t, 0)
	pinned := fileMatch(t, s, match(1, t0, 10))
	if _, err := s.Pin(pinned.Match, 10, time.Now()); err != nil {
		t.Fatal(err)
	}
	for k := range PerPlayer + 2 {
		fileMatch(t, s, match(uint64(k+2), t0.Add(time.Duration(k+1)*time.Hour), 10))
	}
	if _, ok := s.Get(pinned.Match); !ok {
		t.Fatal("the pinned replay was dropped by the ten newest")
	}
	recent := s.Recent(10, time.Now())
	if len(recent) != PerPlayer+1 || !slices.ContainsFunc(recent, func(e Entry) bool { return e.Match == pinned.Match }) {
		t.Fatalf("the recent list has %d replays and the pinned one: %v", len(recent), recent)
	}

	// pinned replays may fill half the cap at most; past it the unpinned ones go oldest first and the pinned one stays
	capped := openStore(t, 3*pinned.Bytes/2)
	old := fileMatch(t, capped, match(1, t0, 20))
	if _, err := capped.Pin(old.Match, 20, time.Now()); err == nil {
		t.Fatal("a pin over half the cap was taken")
	}
	capped = openStore(t, 4*pinned.Bytes)
	old = fileMatch(t, capped, match(1, t0, 20))
	if _, err := capped.Pin(old.Match, 20, time.Now()); err != nil {
		t.Fatal(err)
	}
	for k := range 5 {
		e := match(uint64(k+2), t0.Add(time.Duration(k+1)*time.Hour), uint64(30+k))
		if k%2 == 0 {
			e.Map, e.Mode = guidname.MapPracticeRange, guidname.ModePracticeRange
		}
		fileMatch(t, capped, e)
	}
	count, bytes := capped.Usage()
	if _, ok := capped.Get(old.Match); !ok || bytes > 4*pinned.Bytes || count != 4 {
		t.Fatalf("kept %d replays, %d bytes, the pinned one kept: %v", count, bytes, ok)
	}
}

func TestUnpinningLetsTheRulesDropTheReplay(t *testing.T) {
	s := openStore(t, 0)
	old := fileMatch(t, s, match(1, t0, 10))
	if _, err := s.Pin(old.Match, 10, time.Now()); err != nil {
		t.Fatal(err)
	}
	for k := range PerPlayer {
		fileMatch(t, s, match(uint64(k+2), t0.Add(time.Duration(k+1)*time.Hour), 10))
	}
	if err := s.Unpin(old.Match, 10); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(old.Match); ok {
		t.Fatal("an unpinned replay past the ten newest was kept")
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path(old)); !os.IsNotExist(err) {
		t.Fatalf("its file is still there: %v", err)
	}
}

func TestReopeningMigratesLegacyPinsAndKeepsTheirDeadlines(t *testing.T) {
	s := openStore(t, 0)
	now := time.Now().UTC().Truncate(time.Second)
	old := fileMatch(t, s, match(1, now.Add(-2*PinLifetime), 10))
	recent := fileMatch(t, s, match(2, now.Add(-24*time.Hour), 10))
	for _, e := range []Entry{old, recent} {
		s.entries[e.Match].PinnedBy = []uint64{10}
	}
	s.changedLocked()
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(s.Dir(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	migrated, ok := again.Get(old.Match)
	if expiry := migrated.PinExpiry(10); !ok || !migrated.Pinned(10) || expiry.Unix() < now.Add(PinLifetime).Unix() {
		t.Fatalf("older pin was not recovered: %+v", migrated)
	}
	current, ok := again.Get(recent.Match)
	if !ok || !current.PinExpiry(10).Equal(recent.End.Add(PinLifetime)) {
		t.Fatalf("existing deadline was not retained: %+v", current)
	}
	reopened, err := Open(s.Dir(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := reopened.Get(old.Match); !e.PinExpiry(10).Equal(migrated.PinExpiry(10)) {
		t.Fatalf("legacy pin deadline changed after another restart: %+v", e)
	}
}

func TestExpiredPinsReleaseRetentionOnlyAfterEveryAccountsPinExpires(t *testing.T) {
	s := openStore(t, 0)
	now := time.Now().UTC().Truncate(time.Second)
	old := fileMatch(t, s, match(1, now, 10, 11))
	if _, err := s.Pin(old.Match, 10, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pin(old.Match, 11, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for k := range PerPlayer {
		fileMatch(t, s, match(uint64(k+2), now.Add(time.Duration(k+1)*time.Hour), 10, 11))
	}
	s.Recent(10, now.Add(PinLifetime+time.Minute))
	if e, ok := s.Get(old.Match); !ok || e.Pinned(10) || !e.Pinned(11) {
		t.Fatalf("expiry affected another account's active pin: %+v", e)
	}
	s.Recent(11, now.Add(PinLifetime+time.Hour+time.Minute))
	if _, ok := s.Get(old.Match); ok {
		t.Fatal("an expired pin still protects a replay past the ten newest")
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path(old)); !os.IsNotExist(err) {
		t.Fatalf("expired replay file remains: %v", err)
	}
}

func TestAShareCodeResolvesForAnotherAccountWhicheverWayItIsTyped(t *testing.T) {
	s := openStore(t, 0)
	e := fileMatch(t, s, match(1, t0, 10))
	if _, err := s.Share(e.Match, 77, t0); err != ErrNotYours {
		t.Fatalf("a share by an account that did not play: %v", err)
	}
	shared, err := s.Share(e.Match, 10, t0)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s.Share(e.Match, 10, t0.Add(time.Hour))
	if len(shared.Code) != CodeLength || again.Code != shared.Code {
		t.Fatalf("codes %q and %q", shared.Code, again.Code)
	}
	for _, c := range shared.Code {
		if !strings.ContainsRune(codeAlphabet, c) {
			t.Fatalf("code %q holds %q", shared.Code, c)
		}
	}
	for _, typed := range []string{shared.Code, " " + strings.ToLower(shared.Code) + " "} {
		if got, ok := s.Lookup(typed); !ok || got.Match != e.Match {
			t.Fatalf("lookup of %q: %v", typed, ok)
		}
	}
	if _, ok := s.Lookup("ZZZZZZ"); ok && shared.Code != "ZZZZZZ" {
		t.Fatal("an unknown code was found")
	}
	if _, err := s.Pin(e.Match, 12, time.Now()); err != ErrNotYours {
		t.Fatalf("a pin before the import: %v", err)
	}
	if _, err := s.Import(e.Match, 12); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pin(e.Match, 12, time.Now()); err != nil {
		t.Fatalf("a pin after the import: %v", err)
	}
}

func TestTheClientsFoldedSpellingFindsTheCode(t *testing.T) {
	// the client folds a typed l to 1 and O to 0; the store keys both the same way
	if codeKey("AB1O0Q") != codeKey("ABLDDG") {
		t.Fatalf("%q and %q", codeKey("AB1O0Q"), codeKey("ABLDDG"))
	}
}

func TestLookupsPastTheBoundAreRefusedAndMissesBlockForAnHour(t *testing.T) {
	l := NewLookups()
	keys := []string{"account:1", "address:192.0.2.1"}
	for k := range LookupsPerMinute {
		if why := l.Refused(keys, t0.Add(time.Duration(k)*time.Second)); why != "" {
			t.Fatalf("lookup %d refused: %s", k+1, why)
		}
	}
	if l.Refused(keys, t0.Add(20*time.Second)) == "" {
		t.Fatal("a lookup past the minute's bound was taken")
	}
	if why := l.Refused(keys, t0.Add(time.Minute+time.Second)); why != "" {
		t.Fatalf("the next minute's lookup refused: %s", why)
	}
	var blocked []string
	for k := range MissesPerHour + 1 {
		blocked = l.Missed(keys, t0.Add(time.Duration(k)*time.Minute))
	}
	if len(blocked) != 2 {
		t.Fatalf("blocked %v", blocked)
	}
	if l.Refused([]string{"address:192.0.2.1"}, t0.Add(30*time.Minute)) == "" {
		t.Fatal("a blocked address looked a code up")
	}
	if why := l.Refused([]string{"address:192.0.2.1"}, t0.Add(3*time.Hour)); why != "" {
		t.Fatalf("still blocked after the hour: %s", why)
	}
}

// TestAFloodOfKeysNeverWipesACountOrABlock: with the tables full of keys whose windows are open, a new key is refused, and the
// key counted before the flood keeps its count and its block.
func TestAFloodOfKeysNeverWipesACountOrABlock(t *testing.T) {
	l := NewLookups()
	me := []string{"address:192.0.2.1"}
	for k := range LookupsPerMinute {
		if why := l.Refused(me, t0.Add(time.Duration(k)*time.Millisecond)); why != "" {
			t.Fatalf("lookup %d refused: %s", k+1, why)
		}
	}
	for k := range MissesPerHour + 1 {
		l.Missed(me, t0.Add(time.Duration(k)*time.Millisecond))
	}
	for k := range lookupKeys + 10 {
		key := []string{fmt.Sprintf("account:%d", k)}
		l.Refused(key, t0.Add(time.Second))
		for range MissesPerHour + 1 {
			l.Missed(key, t0.Add(time.Second))
		}
	}
	if l.Refused([]string{"account:new"}, t0.Add(2*time.Second)) == "" {
		t.Error("a key past a full table looked a code up")
	}
	if l.Refused(me, t0.Add(30*time.Minute)) == "" {
		t.Error("the flood lifted a block in force")
	}
	if len(l.tries) > lookupKeys || len(l.misses) > lookupKeys || len(l.blocked) > lookupKeys {
		t.Errorf("tables of %d, %d and %d keys, bound %d", len(l.tries), len(l.misses), len(l.blocked), lookupKeys)
	}
}
