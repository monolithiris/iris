// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The competitive state, 36300 in group 0x2372A2E8, and the card ratings, 36302:
//
//	+0x78 the server's season card: the tile Competitive Play takes the season number from it, and the competitive
//	      screen the names of its entry (+0x40 and +0x48)
//	+0x80 {+0x0 the rated cards}, as Cards gives them
//	+0x98 the season list, an entry for each competitive card, from data/lobby_seasons_174.json and, for the newer
//	      seasons, from the install (Ranked.FillRecords); an entry has at +0x0 its reward tiers
//	      {+0x0 unlocks, +0x18 lowest rating, +0x1C highest}, +0x18 card, +0x20 start, +0x28, +0x30 end, +0x38
//	      (each a packed date {+0x0}), +0x40 name and +0x48 description (07C text ids), +0xD8 maps, +0xF0 parent
//	      card, +0xF8 child cards, +0x118 season number, the other fields as the data file gives them
//	+0xB0 the running seasons: +0x0 card, +0x8 seconds until its end, +0xC true
//	+0xC8 the listed cards
//
// Without 36300 the Competitive Play tile shows season 0 and Competitive Play opens on "WELCOME TO
// 0X0000000000000000": the client finds no entry for the season card, so no name and no number. The retail
// service sent one 36302 per rated card ({+0x78 the card's ratings}) right before 36300.
//
// The running seasons are the season's own card, its open queue card and the event cards in the Arcade. Each gets dates
// that began a week before the server's time. Seasons newer than the running one are not sent.
//
// 36300 can come at any time, not only at the login: its handler (RVA 0x819BC0) replaces the listed cards, the running
// seasons, the current card and the season list (the last two in 0x628150, which sorts the list its own way) and then
// tells the script globals. So one 36300 is enough to change the season of a connected client.

package content

import (
	"fmt"
	"maps"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
)

// daysIntoSeason is how far into a running season the server's time falls; a server choice.
const daysIntoSeason = 7

// seasonDateFields are the season entry's date fields, in the order of catalog.SeasonCard.Dates.
var seasonDateFields = [4]string{"+0x20", "+0x28", "+0x30", "+0x38"}

// seasonListFields are the season entry's id lists the data file can fill; the rest go out empty.
var seasonListFields = []uint32{0x50, 0x68, 0x80, 0x98, 0xC0}

// State is 36300: the profile's competitive state.
func (r *Ranked) State(p *accounts.Profile, patched bool) Message {
	eventCards := r.EventCards(p, patched)
	return r.state(p, eventCards, r.cards(p, eventCards))
}

func (r *Ranked) state(p *accounts.Profile, eventCards []uint64, cards []any) Message {
	now := int64(ServerTime(p, r.clock))
	season := r.Current()
	later := r.laterCards(season)
	running := map[uint64]bool{}
	for _, c := range append([]uint64{season.Card, season.OpenCard}, eventCards...) {
		if c != 0 {
			running[c] = true
		}
	}
	entries, listed, started := []any{}, []any{}, []any{}
	for _, sc := range r.list {
		if later[sc.Card] {
			continue
		}
		entry := sc.entry
		if running[sc.Card] {
			dates := sc.Dates
			shift := now - daysIntoSeason*Day - dates[catalog.SeasonStart]
			for i := range dates {
				dates[i] += shift
			}
			left := float64(dates[catalog.SeasonEnd] - now)
			started = append(started, Message{"+0x0": sc.Card, "+0x8": left, "+0xC": true})
			entry = maps.Clone(entry)
			setSeasonDates(entry, dates)
		}
		entries = append(entries, entry)
		if !sc.Unlisted {
			listed = append(listed, sc.Card)
		}
	}
	return Message{
		"+0x78": season.Card,
		"+0x80": Message{"+0x0": cards},
		"+0x98": entries,
		"+0xB0": started,
		"+0xC8": listed,
	}
}

// laterCards are the cards of the seasons after this one, with their open queue cards.
func (r *Ranked) laterCards(season Season) map[uint64]bool {
	later := map[uint64]bool{}
	for number, other := range r.Seasons {
		if number <= season.Number {
			continue
		}
		later[other.Card] = true
		if other.OpenCard != 0 {
			later[other.OpenCard] = true
		}
	}
	return later
}

// prepareSeasonCard builds the entry used by each competitive update.
func (r *Ranked) prepareSeasonCard(sc catalog.SeasonCard) rankedSeasonCard {
	tiers := make([]any, len(sc.Tiers))
	for i, t := range sc.Tiers {
		tiers[i] = Message{"+0x0": guids(t.Unlocks), "+0x18": t.Low, "+0x1C": t.High}
	}
	parent, children, number := r.queueLinks(sc.Card)
	e := Message{
		"+0x0": tiers, "+0x18": sc.Card, "+0x40": sc.Name, "+0x48": sc.Description,
		"+0xB0": uint64(0), "+0xB8": uint64(0), "+0xD8": guids(sc.Maps),
		"+0xF0": parent, "+0xF8": guids(children), "+0x110": 0, "+0x114": 0, "+0x118": number, "+0x11C": false,
	}
	setSeasonDates(e, sc.Dates)
	for _, off := range seasonListFields {
		e[field(off)] = guids(sc.Lists[off])
	}
	for off, id := range sc.IDs {
		e[field(off)] = id
	}
	for off, n := range sc.Numbers {
		e[field(off)] = n
	}
	for off, on := range sc.Flags {
		e[field(off)] = on
	}
	return rankedSeasonCard{sc, e}
}

func setSeasonDates(entry Message, dates [4]int64) {
	for i, field := range seasonDateFields {
		entry[field] = Message{"+0x0": STUDatetime(float64(dates[i]))}
	}
}

// queueLinks are a card's parent card, child cards and season number, from the queue table: an open queue card's
// parent is its season's card.
func (r *Ranked) queueLinks(card uint64) (uint64, []uint64, int) {
	var parent uint64
	var children []uint64
	number := 0
	for _, s := range r.Seasons {
		switch card {
		case s.Card:
			if s.OpenCard != 0 {
				children = []uint64{s.OpenCard}
			}
			number = s.Number
		case s.OpenCard:
			parent = s.Card
		}
	}
	return parent, children, number
}

func field(off uint32) string { return fmt.Sprintf("+0x%X", off) }
