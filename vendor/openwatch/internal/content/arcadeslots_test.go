// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// profileWith is a default profile with a server date and the events switched on.
func profileWith(date string, events ...string) *accounts.Profile {
	p := accounts.Default()
	p.ServerDate, p.Events = date, events
	return p
}

// messageOf is the first message with this group and id.
func messageOf(t *testing.T, messages []Msg, crc, id uint32) Msg {
	t.Helper()
	for _, m := range messages {
		if m.CRC == crc && m.ID == id {
			return m
		}
	}
	t.Fatalf("no message %08X/%d among %d", crc, id, len(messages))
	return Msg{}
}

func leads(slots []Slot) []int {
	var out []int
	for _, s := range slots {
		out = append(out, s.Lead)
	}
	return out
}

// slotOf is what the operator's list shows of a slot without its cards.
func slotOf(s Slot) Slot {
	s.Cards = nil
	return s
}

func eventsOf(name string) []string {
	if name == "" {
		return nil
	}
	return []string{name}
}

func TestWinterBringsItsBrawlsAndNoLunarOnes(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	cards := arcade.Cards(profileWith("", "winter"), 0, true)
	if len(cards) < len(winterBrawls) || !slices.Equal(cards[:len(winterBrawls)], []int(winterBrawls)) {
		t.Fatalf("the cards %X do not start with the winter brawls %X", cards, []int(winterBrawls))
	}
	for _, card := range lunarBrawls {
		if slices.Contains(cards, card) {
			t.Errorf("the lunar brawl %X is among the winter cards", card)
		}
	}
}

// Retail sent this list on a day of Lunar New Year 2022.
func TestLunarNewYearIsTheRetailArcade(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	want := []int{0x1A3, 0x25, 0x10C, 0x1C3, 0x15C, 0x34, 0x1C, 0xEF, 0x2}
	if got := arcade.Cards(profileWith("", "lunar"), 0, false); !slices.Equal(got, want) {
		t.Errorf("the cards %X, want %X", got, want)
	}
}

// Seven slots: two fixed daily cards, three that change with the date, then Quick Play Classic and Mystery Heroes.
func TestWithoutAnEventTheEverydayCardsFillTheSlots(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	p := profileWith("", "goodbye")
	if got, want := arcade.Cards(p, 0, true), []int{0x15C, 0x34, 0x1C, 0x64, 0xAD, 0xEF, 0x2}; !slices.Equal(got, want) {
		t.Errorf("today's cards %X, want %X", got, want)
	}
	tomorrow := arcade.Cards(p, Day, true)
	if len(tomorrow) != 7 || !slices.Equal(tomorrow[2:5], []int{0x64, 0xAD, 0x1}) {
		t.Errorf("tomorrow's cards %X, want the rotating three to move on by one", tomorrow)
	}
	early := profileWith("1969-01-05")
	if got := arcade.Slots(early, ServerTime(early, fixedClock), true); len(got) != 7 {
		t.Errorf("a server date before 1970 gives %d slots", len(got))
	}
}

func TestTheGamesOwnSlots(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	const e, f, r, p = WhyEvent, WhyFixed, WhyRotating, WhyPermanent
	for _, c := range []struct {
		event string
		now   float64
		leads []int
		why   []string
	}{
		{"", 0, []int{0x15C, 0x34, 0x1C, 0x64, 0xAD, 0xEF, 0x2}, []string{f, f, r, r, r, p, p}},
		{"", now, []int{0x15C, 0x34, 0x64, 0xAD, 0x1, 0xEF, 0x2}, []string{f, f, r, r, r, p, p}},
		{"lunar", 0, []int{0x1A3, 0x1C3, 0x15C, 0x34, 0x1C, 0xEF, 0x2}, []string{e, e, f, f, r, p, p}},
		{"lunar", now, []int{0x1A3, 0x1C3, 0x15C, 0x34, 0x64, 0xEF, 0x2}, []string{e, e, f, f, r, p, p}},
		{"winter", 0, []int{0x98, 0x15C, 0x34, 0x1C, 0x64, 0xEF, 0x2}, []string{e, f, f, r, r, p, p}},
		{"winter", now, []int{0x98, 0x15C, 0x34, 0x64, 0xAD, 0xEF, 0x2}, []string{e, f, f, r, r, p, p}},
		{"archives", 0, []int{0x29, 0x119, 0x15C, 0x34, 0x1C, 0xEF, 0x2}, []string{e, e, f, f, r, p, p}},
		{"archives", now, []int{0x29, 0x119, 0x15C, 0x34, 0x64, 0xEF, 0x2}, []string{e, e, f, f, r, p, p}},
		{"anniversary", 0, []int{0x98, 0x3C, 0x132, 0x29, 0x1A3, 0x15C, 0x34}, []string{e, e, e, e, e, f, f}},
		{"anniversary", now, []int{0x98, 0x3C, 0x132, 0x29, 0x1A3, 0x15C, 0x34}, []string{e, e, e, e, e, f, f}},
		{"malevento", 0, []int{0x1AE, 0x1B0, 0x15C, 0x34, 0x1C, 0xEF, 0x2}, []string{e, e, f, f, r, p, p}},
		{"malevento", now, []int{0x1AE, 0x1B0, 0x15C, 0x34, 0x64, 0xEF, 0x2}, []string{e, e, f, f, r, p, p}},
	} {
		slots := arcade.Slots(profileWith("", eventsOf(c.event)...), c.now, true)
		for i, s := range slots {
			want := Slot{Number: i + 1, Lead: c.leads[i], Why: c.why[i], Own: c.leads[i]}
			if want.Why == WhyEvent {
				want.Event = c.event
			}
			if !reflect.DeepEqual(slotOf(s), want) || s.Cards[0] != s.Lead {
				t.Errorf("%q at %.0f: slot %d is %+v, want %+v", c.event, c.now, i+1, s, want)
			}
		}
		if len(slots) != len(c.leads) {
			t.Errorf("%q at %.0f: %d slots", c.event, c.now, len(slots))
		}
	}
}

// The group finder offers an event's competitive card as a game type.
func TestTheEventsCompetitiveCardsAreGameTypesOfTheGroupFinder(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	for _, c := range []struct {
		event string
		want  []uint64
	}{{"summer", []uint64{guidname.CardCopaLucioball2021}}, {"lunar", []uint64{guidname.CardCompetitiveCTFSeason5}}, {"goodbye", nil}} {
		if got := arcade.CompetitiveCards(profileWith("", c.event), 0, true); !slices.Equal(got, c.want) {
			t.Errorf("%s: the competitive cards %X, want %X", c.event, got, c.want)
		}
	}
}

// arcadeLists are the cards that the three Arcade messages name.
func arcadeLists(t *testing.T, messages []Msg) (cards, windows, busy []uint64) {
	t.Helper()
	keys := func(entries []any) (out []uint64) {
		for _, e := range entries {
			out = append(out, jamcodec.UintAt(msg(e, "entry"), "+0x0"))
		}
		return out
	}
	lists := msg(messageOf(t, messages, jamgroups.Arcade, 39802).Value["+0x78"], "card lists")
	return keys(list(lists["+0x0"], "cards")),
		keys(list(messageOf(t, messages, jamgroups.Arcade, 39810).Value["+0x78"], "windows")),
		keys(list(messageOf(t, messages, jamgroups.Arcade, 39804).Value["+0x78"], "busy cards"))
}

// Each card the Arcade lists has a date window and says how busy it is, and nothing else does.
func TestEveryCardHasADateWindow(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	built, err := arcade.Messages(profileWith("", "anniversary"), 1000*Day, true)
	if err != nil {
		t.Fatal(err)
	}
	cards, windows, busy := arcadeLists(t, built)
	if len(cards) == 0 || !slices.Equal(windows, cards) || !slices.Equal(busy, cards) {
		t.Errorf("the cards %X, their windows %X and how busy they are %X differ", cards, windows, busy)
	}
	once := map[uint64]bool{}
	for _, card := range cards {
		if card&guidname.TypeCard != guidname.TypeCard {
			t.Errorf("%X is no 0C7 card", card)
		}
		if _, ok := arcade.cards[cardKey(card&0xFFFFFFFF)]; !ok || once[card] {
			t.Errorf("%X is there twice (%v) or has no record", card, once[card])
		}
		once[card] = true
	}
}

func TestAnOperatorsChoiceTakesItsSlotAlone(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	for _, c := range []struct {
		event  string
		choice map[int]int
		want   []int
	}{
		{"", map[int]int{7: 0x3C}, []int{0x15C, 0x34, 0x64, 0xAD, 0x1, 0xEF, 0x3C}},
		{"", map[int]int{7: 0x64}, []int{0x15C, 0x34, 0x33, 0xAD, 0x1, 0xEF, 0x64}}, // its own slot takes the next daily card
		{"", map[int]int{1: 0}, []int{0, 0x34, 0x64, 0xAD, 0x1, 0xEF, 0x2}},
		{"", map[int]int{3: 0x34, 2: 0x15C}, []int{0x33, 0x15C, 0x34, 0xAD, 0x1, 0xEF, 0x2}},
		{"lunar", map[int]int{7: 0x1A3}, []int{0xAD, 0x1C3, 0x15C, 0x34, 0x64, 0xEF, 0x1A3}},
		{"anniversary", map[int]int{1: 0x15C, 2: 0xEF}, []int{0x15C, 0xEF, 0x132, 0x29, 0x1A3, 0x2, 0x34}},
		{"winter", map[int]int{5: 0x1A3}, []int{0x98, 0x15C, 0x34, 0x64, 0x1A3, 0xEF, 0x2}},
	} {
		p := profileWith("", eventsOf(c.event)...)
		if _, err := arcade.Reset(0); err != nil {
			t.Fatal(err)
		}
		own := leads(arcade.Slots(p, now, true))
		for slot, card := range c.choice {
			if _, _, err := arcade.Choose(slot, card); err != nil {
				t.Fatal(err)
			}
		}
		slots := arcade.Slots(p, now, true)
		if got := leads(slots); !slices.Equal(got, c.want) {
			t.Errorf("%q with %X: the slots show %X, want %X", c.event, c.choice, got, c.want)
		}
		for i, s := range slots {
			card, chosen := c.choice[i+1]
			if chosen && card != 0 && s.Why != WhyOperator || !chosen && s.Why == WhyOperator || chosen && card == 0 && (s.Why != "" || s.Cards != nil) {
				t.Errorf("%q with %X: slot %d is %+v", c.event, c.choice, i+1, s)
			}
			if s.Number != i+1 || s.Own != own[i] {
				t.Errorf("%q with %X: slot %d says its number is %d and its own group %X, want %X", c.event, c.choice, i+1, s.Number, s.Own, own[i])
			}
		}
	}
}

func TestChoosingAndResettingASlot(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	p := profileWith("")
	choose := func(slot, card, wantLead, wantMoved int) Group {
		t.Helper()
		g, moved, err := arcade.Choose(slot, card)
		if err != nil || g.Lead != wantLead || moved != wantMoved {
			t.Fatalf("choosing %X for slot %d gives the group %X, moved from %d (%v)", card, slot, g.Lead, moved, err)
		}
		return g
	}
	// Any card of a group stands for the group.
	if g := choose(7, 0x107, 0x98, 0); !slices.Equal(g.Cards, []int(winterBrawls)) {
		t.Errorf("the chosen group has the cards %X", g.Cards)
	}
	if got := arcade.Slots(p, now, true)[6].Cards; !slices.Equal(got, []int(winterBrawls)) {
		t.Errorf("slot 7 shows the cards %X", got)
	}
	// A group that is chosen again moves.
	choose(7, 0x64, 0x64, 0)
	choose(2, 0x64, 0x64, 7)
	if got, want := leads(arcade.Slots(p, now, true)), []int{0x15C, 0x64, 0x33, 0xAD, 0x1, 0xEF, 0x2}; !slices.Equal(got, want) {
		t.Errorf("the slots show %X, want %X", got, want)
	}

	before := arcade.Choices()
	for slot, card := range map[int]int{0: 0x64, 8: 0x64, 3: quickPlayCard, 4: 0xFFFF} {
		if g, moved, err := arcade.Choose(slot, card); err == nil || g.Lead != 0 || moved != 0 {
			t.Errorf("choosing %X for slot %d gives %+v, moved from %d", card, slot, g, moved)
		}
	}
	for _, slot := range []int{8, -1} {
		if n, err := arcade.Reset(slot); err == nil || n != 0 {
			t.Errorf("resetting slot %d takes out %d choices", slot, n)
		}
	}
	if after := arcade.Choices(); !maps.Equal(before, after) {
		t.Errorf("the refusals changed the choices from %X to %X", before, after)
	}

	choose(1, 0, 0, 0)
	for _, c := range []struct{ slot, want int }{{1, 1}, {1, 0}, {0, 1}, {0, 0}} {
		if n, err := arcade.Reset(c.slot); err != nil || n != c.want {
			t.Errorf("resetting slot %d takes out %d choices (%v), want %d", c.slot, n, err, c.want)
		}
	}
}

// The saved form is the one of local/operator.json, which an older server wrote too.
func TestTheChoicesAreKept(t *testing.T) {
	content := newFixture(t).content
	arcade := content.Arcade
	if kept := arcade.KeptChoices(); kept != nil {
		t.Errorf("without a choice %v is saved", kept)
	}
	for slot, card := range map[int]int{7: 0x64, 1: 0, 4: 0x4B} {
		if _, _, err := arcade.Choose(slot, card); err != nil {
			t.Fatal(err)
		}
	}
	kept := arcade.KeptChoices()
	if want := map[string]string{"7": "0x0630000000000064", "1": "none", "4": "0x0630000000000098"}; !maps.Equal(kept, want) {
		t.Errorf("saved is %v, want %v", kept, want)
	}
	again := &Arcade{ranked: content.Ranked, cards: arcade.cards}
	if errs := again.RestoreChoices(kept); len(errs) > 0 {
		t.Error(errs)
	}
	p := profileWith("", "lunar")
	if got, want := again.Slots(p, now, false), arcade.Slots(p, now, false); !reflect.DeepEqual(got, want) {
		t.Errorf("restored, the slots are %+v, want %+v", got, want)
	}
}

func TestASavedChoiceThatIsNoneIsLeftOut(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	errs := arcade.RestoreChoices(map[string]string{"x": "none", "9": "none", "03": "none", "1": "abcz", "2": "0x063000000000FFFF",
		"4": "0x0250000000000064", "5": "0x0630000000000000", "6": "0x06300000000000ED", "3": "0x0630000000000064"})
	if len(errs) != 8 {
		t.Errorf("%d errors, want 8: %v", len(errs), errs)
	}
	for _, key := range []string{`"x"`, `"9"`, `"03"`, `"1"`, `"2"`, `"4"`, `"5"`, `"6"`} {
		if !slices.ContainsFunc(errs, func(err error) bool { return strings.Contains(err.Error(), "slot "+key) }) {
			t.Errorf("no error names slot %s: %v", key, errs)
		}
	}
	if got, want := arcade.Choices(), map[int]int{3: 0x64}; !maps.Equal(got, want) {
		t.Errorf("the choices are %X, want %X", got, want)
	}
	// A group is in one slot, and which one does not change from start to start.
	for range 50 {
		if _, err := arcade.Reset(0); err != nil {
			t.Fatal(err)
		}
		arcade.RestoreChoices(map[string]string{"2": "0x0630000000000064", "5": "0x0630000000000064"})
		if got, want := arcade.Choices(), map[int]int{5: 0x64}; !maps.Equal(got, want) {
			t.Fatalf("a group saved for two slots gives the choices %X, want %X", got, want)
		}
	}
}

func TestTheGroupsAreAllCardsOnce(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	groups := arcade.Groups()
	var first []int
	cards := map[int]int{}
	for _, g := range groups {
		first = append(first, g.Lead)
		for _, card := range g.Cards {
			cards[card]++
		}
	}
	if len(groups) != 138 {
		t.Errorf("%d groups, want 138", len(groups))
	}
	want := slices.Concat([]int{0x1A3, 0x1C3, 0x3C, 0x98, 0x132, 0x29, 0x119, 0x1AE, 0x1B0}, fixedDaily, rotatingDaily, permanent)
	if !slices.Equal(first[:len(want)], want) {
		t.Errorf("the first groups are %X, want %X", first[:len(want)], want)
	}
	if rest := first[25:]; !slices.IsSorted(rest) {
		t.Errorf("the other cards are not in order: %X", rest)
	}
	for card, n := range cards {
		if n > 1 || card == quickPlayCard {
			t.Errorf("card %X is in %d groups", card, n)
		}
	}
	if len(cards) != len(arcade.cards)-1 {
		t.Errorf("the groups have %d cards, the data %d with Quick Play", len(cards), len(arcade.cards))
	}
	for i, why := range map[int]string{0: WhyEvent, 9: WhyFixed, 11: WhyRotating, 23: WhyPermanent, 25: ""} {
		if groups[i].Why != why {
			t.Errorf("group %X is there for %q, want %q", groups[i].Lead, groups[i].Why, why)
		}
	}
}

func TestWhenACardIsShown(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	shown := arcade.ShownFunc()
	for card, want := range map[int]string{0x15C: "always", 0xEF: "always", quickPlayCard: "always", 0x1C3: "event:lunar",
		0x98: "event:winter,anniversary,anniversary_remix_1,anniversary_remix_2", 0x64: "daily", 0x37: "never"} {
		if got := shown(card); got != want {
			t.Errorf("card %X is shown %q, want %q", card, got, want)
		}
	}
	for event, want := range map[string][][]int{"archives": {missionArchives, challengeMissions}, "malevento": {{0x1AE}, {0x1B0}},
		"goodbye": nil, "nothing": nil} {
		got := arcade.EventCards(event)
		if len(got) != len(want) || !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s brings the cards %X, want %X", event, got, want)
		}
	}
}

// The running season's own card has an entry in the competitive state already, so an operator who puts it in a slot adds none.
func TestTheSeasonsCardInASlotIsListedOnce(t *testing.T) {
	content := newFixture(t).content
	season := content.Ranked.Current()
	p := profileWith("")
	want := []int{0x15C, 0x34, 0x64, 0xAD, 0x1, 0xEF, 0x2, quickPlayCard, int(season.Card & 0xFFFFFFFF)}
	if season.OpenCard != 0 {
		want = append(want, int(season.OpenCard&0xFFFFFFFF))
	}
	if got := content.ShownCards(p, true); !slices.Equal(got, want) {
		t.Errorf("the Play menu shows %X, want %X", got, want)
	}
	if _, _, err := content.Arcade.Choose(7, int(season.Card&0xFFFFFFFF)); err != nil {
		t.Fatal(err)
	}
	built, err := content.Arcade.Messages(p, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if cards, _, _ := arcadeLists(t, built); len(cards) != 7 || cards[6] != season.Card {
		t.Errorf("the Arcade lists %X, want the season's card %X last", cards, season.Card)
	}
	if got := content.Arcade.CompetitiveCards(p, now, true); len(got) != 0 {
		t.Errorf("the Arcade's own competitive cards are %X, want none", got)
	}
}

func TestTheSlotsHoldWhileTheyChange(t *testing.T) {
	arcade := newFixture(t).content.Arcade
	p := profileWith("", "winter")
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for n := range 100 {
				slot := (i+n)%arcadeSlots + 1
				if _, _, err := arcade.Choose(slot, []int{0x64, 0x98, 0xEF, 0}[(i*n)%4]); err != nil {
					t.Error(err)
				}
				if _, err := arcade.Reset((slot + 3) % (arcadeSlots + 1)); err != nil {
					t.Error(err)
				}
				arcade.KeptChoices()
				once := map[int]bool{}
				for _, s := range arcade.Slots(p, now, true) {
					if once[s.Lead] && s.Lead != 0 {
						t.Errorf("group %X is in two slots", s.Lead)
					}
					once[s.Lead] = true
				}
			}
		})
	}
	wg.Wait()
}
