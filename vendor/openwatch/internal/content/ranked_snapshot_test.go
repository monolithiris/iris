// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"reflect"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/jamcodec"
)

func TestRankedUpdateUsesOneRatingSnapshot(t *testing.T) {
	t.Parallel()
	c := newFixture(t).content
	p := accounts.New()
	p.RatedSeason = c.Ranked.Current().Number
	p.Ratings["tank"] = 3500
	calls := 0
	c.Ranked.Places = func(*accounts.Profile) map[string]int {
		calls++
		return map[string]int{"tank": calls}
	}
	messages := c.rankedMessages(p, false)
	if len(messages) < 3 || messages[len(messages)-1].ID != 36300 {
		t.Fatalf("competitive update has %d messages; want rated cards before competitive state", len(messages))
	}
	cards := jamcodec.ListAt(jamcodec.MessageAt(messages[len(messages)-1].Value, "+0x80"), "+0x0")
	if len(cards) != len(messages)-1 {
		t.Fatalf("got %d competitive state cards for %d individual card records", len(cards), len(messages)-1)
	}
	for i, m := range messages[:len(messages)-1] {
		if m.ID != 36302 || !reflect.DeepEqual(m.Value["+0x78"], cards[i]) {
			t.Errorf("rated card %d differs between its 36302 and the 36300 snapshot", i)
		}
	}
	if calls != 1 {
		t.Errorf("looked up leaderboard places %d times for one update", calls)
	}
}

func BenchmarkRankedUpdate(b *testing.B) {
	career, p, _ := benchCareer(b, 20)
	c := Content{Ranked: career.ranked}
	p.Ratings["tank"] = 3500
	p.RatedSeason = c.Ranked.Current().Number
	b.ReportAllocs()
	for b.Loop() {
		c.rankedMessages(p, false)
	}
}

func TestRankedUpdateReusesTheSeasonList(t *testing.T) {
	c := newFixture(t).content
	p := accounts.New()
	if n := testing.AllocsPerRun(5, func() { c.rankedMessages(p, false) }); n > 1000 {
		t.Errorf("a ranked update rebuilds %.0f entries and objects, want at most 1000 allocations", n)
	}
}

func TestNewSeasonDatesStaySpecificToEachCompetitiveUpdate(t *testing.T) {
	t.Parallel()
	r := newFixture(t).content.Ranked
	number := r.Current().Number + 1
	season := r.Seasons[number]
	read := func(card uint64) (catalog.SeasonCard, bool, error) {
		return catalog.SeasonCard{Card: card, Dates: [4]int64{1000, 1000, 1000 + 30*Day, 1000 + 31*Day}},
			card == season.Card || card == season.OpenCard, nil
	}
	if err := r.Choose(number, read); err != nil {
		t.Fatal(err)
	}
	start := func(state Message, card uint64) uint64 {
		t.Helper()
		for _, raw := range jamcodec.ListAt(state, "+0x98") {
			entry := raw.(Message)
			if jamcodec.UintAt(entry, "+0x18") == card {
				return jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x20"), "+0x0")
			}
		}
		t.Fatalf("no season entry for card %#x", card)
		return 0
	}
	first := r.State(&accounts.Profile{ServerDate: "2026-07-12"}, false)
	second := r.State(&accounts.Profile{ServerDate: "2026-07-18"}, false)
	for _, card := range []uint64{season.Card, season.OpenCard} {
		if got, want := start(first, card), STUDatetime(ServerTime(&accounts.Profile{ServerDate: "2026-07-05"}, fixedClock)); got != want {
			t.Errorf("card %#x first profile start = %#x, want %#x", card, got, want)
		}
		if got, want := start(second, card), STUDatetime(ServerTime(&accounts.Profile{ServerDate: "2026-07-11"}, fixedClock)); got != want {
			t.Errorf("card %#x second profile start = %#x, want %#x", card, got, want)
		}
	}
}
