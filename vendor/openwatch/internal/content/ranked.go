// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync/atomic"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/skill"
)

// Competitive play: the seasons, the ratings and how they show.
//
// Every competitive season is a card of its own (0C7), from the queue table: season 1 is 0xDD, 18 (the first
// with roles) is 0xC2, and 32 is 0x1B3 with the open queue card 0x1B4. Every profile is in the same season, which is
// the recording's, 32, until the operator sets another.
//
// An event's competitive Arcade card (Competitive CTF, the Summer Games' Lucio Cup 1AD) runs a season of its own
// while the Arcade shows it. The group finder offers such a card only when every member of the group has a
// rating on it.
//
// The client looks a rating up by card, role, platform and matchmaking pool. It asks for the PC platform and,
// when a PC player is in the group (player card +0x3C = 1), the PC pool; a console-only group asks for pool
// 16020070. Ratings of pool 0, which 1.74 never asks for, lock every competitive card with "group members'
// skill ratings differ too much".
//
// A rating record (36300 +0x80, 36302, the career profile's +0x98), as the client's rank icon and rating getters read it:
//
//	+0x18 skill rating (0: none this season; below 500 it shows as "<500"), +0x1A season high,
//	+0x1C Top 500 place (the rank icon becomes the Top 500 one), +0x1E season high place,
//	+0x20 the rating shown while placements run, +0x22 tier of +0x18, +0x23 tier of +0x1A,
//	+0x28 placement results (1, 2 or 3 each; their count is the matches played), +0x40 placements run.
//
// A party member carries the same in 20700 +0x68: +0x10 rating, +0x12 place, +0x14 placement rating, +0x16
// tier, +0x17 placements run, +0x18 placement tier.

// Lowest rating of each tier from silver up: bronze 0, silver 1, gold 2, platinum 3, diamond 4, master 5,
// grandmaster 6.
var tierFloors = []int{1500, 2000, 2500, 3000, 3500, 4000}

// PCPlatform and PCPool key a rating record (36302 +0x10, +0x14), matching the queue key (44100 +0x24, +0x28).
// During a match, the client matches its record using the match lobby's pair (53000 +0x24, +0x28).
const (
	PCPlatform = pcPlatform
	PCPool     = pcPool
)

const (
	pcPlatform = 15959616
	pcPool     = 16025156

	// DefaultSeason is the season of the recording.
	DefaultSeason        = 32
	firstRoleQueueSeason = 18

	// DefaultRating is shown for a placed queue with no rating of its own (an operator gave it matches only).
	DefaultRating = 2333
	MaxRating     = 5000 // the highest rating
	// DefaultMatches is 0: as on retail, every season starts unranked.
	DefaultMatches = 0
	MaxMatches     = 9999 // the most matches a season counts
	// PlacementMatches is the fallback for season card +0x114: 5 on role queue seasons, 10 on seasons 1 to 17 and open.
	PlacementMatches = 5
	// TopMatches is the fallback for season card +0x110: 25 on role queue seasons, 50 on the others.
	TopMatches = 25
)

// Placement results (+0x28): 1 loss (red cross), 2 draw (yellow dash), 3 win (green check).
const (
	PlacementLoss = 1
	PlacementDraw = 2
	PlacementWin  = 3
)

// PlacementCode maps a match outcome (0 loss, 1 win, 2 draw) to a placement result.
func PlacementCode(outcome int) int {
	switch outcome {
	case 1:
		return PlacementWin
	case 2:
		return PlacementDraw
	}
	return PlacementLoss
}

var (
	// eventQueues are the event cards with one rating each and no roles, in the order they are listed.
	eventQueues = []struct {
		Card  uint64
		Queue string
	}{{guidname.CardCompetitiveCTFSeason5, "ctf"}, {guidname.CardCopaLucioball2021, "lucio"}}
	roleQueues = map[uint64]string{guidname.IdentifierTank: "tank", guidname.IdentifierDamage: "damage", guidname.IdentifierSupport: "support"}
	// roleQueueOrder lists the roles in the order Python's dict does.
	roleQueueOrder = []uint64{guidname.IdentifierTank, guidname.IdentifierDamage, guidname.IdentifierSupport}
	// QueueNames: the profile keeps one rating per queue.
	QueueNames = []string{"tank", "damage", "support", "open", "ctf", "lucio"}
)

func eventQueue(card uint64) (string, bool) {
	for _, e := range eventQueues {
		if e.Card == card {
			return e.Queue, true
		}
	}
	return "", false
}

// EventQueueOf is the queue of an event competitive card, or "" for any other card.
func EventQueueOf(card uint64) string {
	q, _ := eventQueue(card)
	return q
}

func eventCardList() []uint64 {
	out := make([]uint64, len(eventQueues))
	for i, e := range eventQueues {
		out[i] = e.Card
	}
	return out
}

// Tier is the competitive tier of a rating (2333 is gold, 2).
func Tier(rating int) int {
	n := 0
	for _, floor := range tierFloors {
		if rating >= floor {
			n++
		}
	}
	return n
}

// Demotion protection, retail from season 6 to the end: the shown tier holds until DemotionGames matches under its floor
// end in a loss. Master and up drop on the first match under the floor. Bronze has no floor (Season 6 post, community
// guides seasons 10 to 17).
const (
	DemotionGames = 5
	masterTier    = 5
)

// ShownTier is the rating's tier, or one tier higher while demotion protection holds it.
func ShownTier(p *accounts.Profile, queue string, rating int) int {
	t := Tier(rating)
	if h, ok := p.TierHold[queue]; ok && h.Tier == t+1 && h.Tier < masterTier {
		return h.Tier
	}
	return t
}

// holdTier updates a queue's demotion protection after a placed match.
func holdTier(p *accounts.Profile, queue string, shown, rating, outcome int) {
	t := Tier(rating)
	h := p.TierHold[queue]
	if h.Tier != shown {
		h = accounts.TierHold{Tier: shown}
	}
	h.Below++
	if shown != t+1 || shown >= masterTier || outcome == 0 && h.Below >= DemotionGames {
		delete(p.TierHold, queue)
		return
	}
	if p.TierHold == nil {
		p.TierHold = map[string]accounts.TierHold{}
	}
	p.TierHold[queue] = h
}

// RatingOf is the profile's rating in a queue ("tank", "damage", "support", "open", "ctf" or "lucio"), else Placed.
func RatingOf(p *accounts.Profile, queue string) int {
	rating, ok := p.Ratings[queue]
	if !ok {
		rating = skill.Placed(MMR(p, queue))
	}
	return max(1, min(rating, MaxRating))
}

// MatchesOf is the competitive matches the profile played this season in a queue.
func MatchesOf(p *accounts.Profile, queue string) int {
	matches, ok := p.Matches[queue]
	if !ok {
		matches = DefaultMatches
	}
	return max(0, min(matches, MaxMatches))
}

// WinsOf is the competitive matches the profile won this season in a queue, never more than it played.
func WinsOf(p *accounts.Profile, queue string) int {
	return max(0, min(p.Wins[queue], MatchesOf(p, queue)))
}

// Lose counts a match left early as a loss, also during placements (retail: leaving counts as a loss).
func (r *Ranked) Lose(p *accounts.Profile, queue string, loss int) {
	r.Roll(p)
	if p.Matches == nil {
		p.Matches = map[string]int{}
	}
	mmr := MMR(p, queue)
	SetMMR(p, queue, mmr.Update(mmr.Mu, mmr.Mu, 0))
	if r.Placing(p, queue) {
		p.Placements = appendCode(p.Placements, queue, PlacementLoss)
		p.Matches[queue] = min(MaxMatches, MatchesOf(p, queue)+1)
		if !r.Placing(p, queue) {
			setRating(p, queue, RatingOf(p, queue))
		}
		return
	}
	before := RatingOf(p, queue)
	shown := ShownTier(p, queue, before)
	setRating(p, queue, max(1, before-loss))
	p.Matches[queue] = min(MaxMatches, MatchesOf(p, queue)+1)
	if Tier(RatingOf(p, queue)) >= shown {
		delete(p.TierHold, queue)
	} else {
		holdTier(p, queue, shown, RatingOf(p, queue), 0)
	}
}

// Placing reports whether the queue has no rating yet and fewer matches than its placements.
func (r *Ranked) Placing(p *accounts.Profile, queue string) bool {
	return isPlacing(p, queue, r.PlacementsOf(queue))
}

func isPlacing(p *accounts.Profile, queue string, required int) bool {
	if _, rated := p.Ratings[queue]; rated {
		return false
	}
	return MatchesOf(p, queue) < required
}

// PlacementsOf reads season record +0x114.
func (r *Ranked) PlacementsOf(queue string) int {
	return r.number(queue, 0x114, PlacementMatches)
}

// TopMatchesOf is the matches a Top 500 place needs (season record +0x110).
func (r *Ranked) TopMatchesOf(queue string) int {
	return r.number(queue, 0x110, TopMatches)
}

// number is a field of the queue card's season record, or def.
func (r *Ranked) number(queue string, off uint32, def int) int {
	if rec, ok := r.Record(r.CardOf(queue)); ok {
		if n := rec.Numbers[off]; n > 0 {
			return n
		}
	}
	return def
}

// CardOf is the competitive card of the server's season a queue counts on.
func (r *Ranked) CardOf(queue string) uint64 {
	season := r.Current()
	switch queue {
	case "tank", "damage", "support":
		return season.Card
	case "open":
		if season.OpenCard != 0 {
			return season.OpenCard
		}
		return season.Card
	}
	for _, e := range eventQueues {
		if e.Queue == queue {
			return e.Card
		}
	}
	return 0
}

// RoleQueues are the queues an operator's SR command sets: the three roles and open queue.
var RoleQueues = []string{"tank", "damage", "support", "open"}

// SetSR is an operator's: the queue's SR becomes sr (1 to MaxRating) for the server's season, its placements end, and its
// hidden rating moves to sr, so the matches that follow do not pull the SR back towards an older one (skill.PullPer).
func (r *Ranked) SetSR(p *accounts.Profile, queue string, sr int) {
	r.Roll(p)
	sr = max(1, min(sr, MaxRating))
	setRating(p, queue, sr)
	delete(p.TierHold, queue)
	mmr := MMR(p, queue)
	mmr.Mu = float64(sr)
	SetMMR(p, queue, mmr)
}

// setRating keeps a queue's rating and the season's high.
func setRating(p *accounts.Profile, queue string, rating int) {
	if p.Ratings == nil {
		p.Ratings = map[string]int{}
	}
	if p.SeasonHigh == nil {
		p.SeasonHigh = map[string]int{}
	}
	p.Ratings[queue] = rating
	p.SeasonHigh[queue] = max(p.SeasonHigh[queue], rating)
}

func appendCode(m map[string][]int, queue string, code int) map[string][]int {
	if m == nil {
		m = map[string][]int{}
	}
	m[queue] = append(m[queue], code)
	return m
}

// Season is one competitive season's cards.
type Season catalog.Season

// HasRoles reports whether the season's queue has roles.
func (s Season) HasRoles() bool { return s.Number >= firstRoleQueueSeason }

// Ranked builds the competitive records.
type Ranked struct {
	Seasons map[int]Season

	list    []rankedSeasonCard // the season list of 36300, in card order
	current atomic.Int64       // the running season; atomic, because the operator's file is written without the state lock
	clock   Clock

	// Places is a profile's Top 500 place in each queue ({"tank": 3}). A place depends on every account, so
	// the lobby sets this.
	Places func(*accounts.Profile) map[string]int
	// EventCards are the event competitive cards in the profile's Arcade, for a client with or without the install
	// add-on's change. The Arcade sets it.
	EventCards func(p *accounts.Profile, patched bool) []uint64
}

type rankedSeasonCard struct {
	catalog.SeasonCard
	entry Message // the immutable 36300 entry at the record's original dates
}

// NewRanked makes the competitive records from the queue table and the season list. Both must have the default season.
func NewRanked(seasons map[int]catalog.Season, list []catalog.SeasonCard, clock Clock) (*Ranked, error) {
	r := &Ranked{
		Seasons:    map[int]Season{},
		list:       make([]rankedSeasonCard, 0, len(list)),
		clock:      clock,
		Places:     func(*accounts.Profile) map[string]int { return nil },
		EventCards: func(*accounts.Profile, bool) []uint64 { return []uint64{guidname.CardCompetitiveCTFSeason5} },
	}
	for n, s := range seasons {
		r.Seasons[n] = Season(s)
	}
	for _, sc := range list {
		r.list = append(r.list, r.prepareSeasonCard(sc))
	}
	r.current.Store(DefaultSeason)
	slices.SortStableFunc(r.list, func(a, b rankedSeasonCard) int { return cmp.Compare(a.Card, b.Card) })
	if err := r.ready(DefaultSeason); err != nil {
		return nil, err
	}
	return r, nil
}

// ready reports why the season cannot run. A current card that the season list lacks makes the client greet with "WELCOME TO
// 0X0000000000000000".
func (r *Ranked) ready(number int) error {
	season, ok := r.Seasons[number]
	if !ok {
		return noSeason(number)
	}
	for _, card := range []uint64{season.Card, season.OpenCard} {
		if card != 0 && !r.HasRecord(card) {
			return fmt.Errorf("competitive season %d cannot run: the season list has no record of its card 0x%016X", number, card)
		}
	}
	return nil
}

func noSeason(number int) error {
	return fmt.Errorf("the queue table has no competitive season %d", number)
}

// Roll starts the server's season on the profile. As on retail, SR, matches, placements and highs reset and the hidden
// ratings get less sure. A profile with RatedSeason 0 keeps what it has. It reports whether the profile changed.
func (r *Ranked) Roll(p *accounts.Profile) bool {
	season := r.Current().Number
	if season == 0 || p.RatedSeason == season {
		return false
	}
	fresh := p.RatedSeason == 0
	p.RatedSeason = season
	if fresh {
		return true
	}
	p.Ratings, p.Matches, p.Wins = map[string]int{}, map[string]int{}, map[string]int{}
	p.Placements, p.SeasonHigh, p.TierHold = nil, nil, nil
	for key, rating := range p.Skill {
		if slices.Contains(QueueNames, key) {
			p.Skill[key] = rating.NewSeason()
		}
	}
	return true
}

// SeasonView is the profile as the server's season shows it, without a change to the profile: a copy that a new season
// has reset, or the profile itself. A rated write (ApplyMatch, Lose) rolls the profile itself.
func (r *Ranked) SeasonView(p *accounts.Profile) *accounts.Profile {
	if season := r.Current().Number; season == 0 || p.RatedSeason == 0 || p.RatedSeason == season {
		return p
	}
	view := *p
	view.Skill = maps.Clone(p.Skill)
	r.Roll(&view)
	return &view
}

// Current is the running season.
func (r *Ranked) Current() Season { return r.Seasons[int(r.current.Load())] }

// SeasonForCard finds the season named by a regular competitive queue card.
func (r *Ranked) SeasonForCard(card uint64) (Season, bool) {
	if card != 0 {
		for _, season := range r.Seasons {
			if card == season.Card || card == season.OpenCard {
				return season, true
			}
		}
	}
	return Season{}, false
}

// SetSeason makes the season the running one.
func (r *Ranked) SetSeason(number int) error {
	if err := r.ready(number); err != nil {
		return err
	}
	r.current.Store(int64(number))
	return nil
}

// HasRecord reports whether the season list has the card.
func (r *Ranked) HasRecord(card uint64) bool {
	_, ok := r.Record(card)
	return ok
}

// Record is the card's record in the season list.
func (r *Ranked) Record(card uint64) (catalog.SeasonCard, bool) {
	i, ok := slices.BinarySearchFunc(r.list, card, func(sc rankedSeasonCard, c uint64) int { return cmp.Compare(sc.Card, c) })
	if !ok {
		return catalog.SeasonCard{}, false
	}
	return r.list[i].SeasonCard, true
}

// RecordReader reads a season card's record from a game install (gamedata.Source.SeasonRecord). ok is false when the install
// has none.
type RecordReader func(card uint64) (rec catalog.SeasonCard, ok bool, err error)

// Choose makes the season the running one and first reads the records that the season list lacks. A failed read alone is no
// error: a season whose records are there can run without it.
func (r *Ranked) Choose(number int, read RecordReader) error {
	if _, ok := r.Seasons[number]; !ok {
		return noSeason(number)
	}
	_, readErr := r.FillRecords(read)
	err := r.SetSeason(number)
	if err != nil && readErr != nil {
		return fmt.Errorf("%w (reading the install: %v)", err, readErr)
	}
	return err
}

// FillRecords adds the records that the season list lacks and the install has, and returns their cards. It stops at the first
// read that fails, and keeps what it has read by then.
func (r *Ranked) FillRecords(read RecordReader) ([]uint64, error) {
	var found []catalog.SeasonCard
	var cards []uint64
	var failed error
	for _, card := range r.missingRecords() {
		rec, ok, err := read(card)
		if err != nil {
			failed = fmt.Errorf("season card 0x%016X: %w", card, err)
			break
		}
		if ok && rec.Card == card {
			found, cards = append(found, rec), append(cards, card)
		}
	}
	r.addRecords(found)
	return cards, failed
}

// missingRecords are the seasons' cards that the season list lacks, in ascending order.
func (r *Ranked) missingRecords() []uint64 {
	var missing []uint64
	for _, s := range r.Seasons {
		for _, card := range []uint64{s.Card, s.OpenCard} {
			if card != 0 && !r.HasRecord(card) {
				missing = append(missing, card)
			}
		}
	}
	slices.Sort(missing)
	return missing
}

// addRecords puts records into the season list; a card that is there keeps its own. A record without maps takes those of the
// newest recorded season's card of its kind, role queue or open queue: so the C++ server made seasons 33 to 36.
func (r *Ranked) addRecords(records []catalog.SeasonCard) {
	newest := r.newestRecorded()
	byCard := func(have rankedSeasonCard, card uint64) int { return cmp.Compare(have.Card, card) }
	for _, added := range records {
		at, there := slices.BinarySearchFunc(r.list, added.Card, byCard)
		if there {
			continue
		}
		if len(added.Maps) == 0 {
			like, _ := r.Record(newest[r.isOpenCard(added.Card)])
			added.Maps = like.Maps
		}
		r.list = slices.Insert(r.list, at, r.prepareSeasonCard(added))
	}
}

// newestRecorded are the cards of the newest season whose own card has a record: false is its card, true its open queue card.
func (r *Ranked) newestRecorded() map[bool]uint64 {
	var newest Season
	for _, s := range r.Seasons {
		if s.Number > newest.Number && r.HasRecord(s.Card) {
			newest = s
		}
	}
	return map[bool]uint64{false: newest.Card, true: newest.OpenCard}
}

// isOpenCard reports whether the card is a season's open queue card.
func (r *Ranked) isOpenCard(card uint64) bool {
	for _, s := range r.Seasons {
		if card != 0 && s.OpenCard == card {
			return true
		}
	}
	return false
}

// HasCard reports whether the card is one the ranked state can show the profile: a card of a season of the queue table, or
// the open queue card that names it, or an event's.
func (r *Ranked) HasCard(p *accounts.Profile, card uint64, patched bool) bool {
	if card == 0 {
		return false
	}
	for _, s := range r.Seasons {
		if card == s.Card || card == s.OpenCard {
			return true
		}
	}
	return EventQueueOf(card) != "" || slices.Contains(r.EventCards(p, patched), card)
}

// Queue is the queue whose rating counts on a card of the running season, for the role; "" when the card has none.
func (r *Ranked) Queue(p *accounts.Profile, card, role uint64) string {
	season := r.Current()
	if q, ok := eventQueue(card); ok && role == 0 {
		return q
	}
	if card == season.OpenCard && role == 0 {
		return "open"
	}
	if card == season.Card {
		if season.HasRoles() {
			return roleQueues[role]
		}
		if role != 0 {
			return ""
		}
		return "open"
	}
	return ""
}

// Cards are the profile's ratings on every competitive card of the season, as 36300 (+0x80) and the career
// profile (+0x98) carry them.
func (r *Ranked) Cards(p *accounts.Profile, patched bool) []any {
	return r.cards(p, r.EventCards(p, patched))
}

func (r *Ranked) cards(p *accounts.Profile, eventCards []uint64) []any {
	cards := r.ratedCards(p, eventCards)
	out := make([]any, len(cards))
	for i, c := range cards {
		out[i] = c
	}
	return out
}

func (r *Ranked) ratedCards(p *accounts.Profile, eventCards []uint64) []Message {
	p = r.SeasonView(p)
	season := r.Current()
	// A role queue card has one rating per role, any other card a single one.
	var roles []uint64
	if season.HasRoles() {
		roles = roleQueueOrder
	} else {
		roles = []uint64{0}
	}
	cards := []Message{ratedCard(season.Card, roles)}
	if season.OpenCard != 0 {
		cards = append(cards, ratedCard(season.OpenCard, []uint64{0}))
	}
	for _, card := range eventCards {
		cards = append(cards, ratedCard(card, []uint64{0}))
	}
	places := r.Places(p)
	suspended := r.suspendedFor(p)
	for _, card := range cards {
		card["+0x20"] = suspended
		cardGUID := u64(card["+0x18"], "card")
		// The client shows a card's season intro until this is on; closing it sends 36200.
		card["+0x2C"] = seasonSeen(p, cardGUID)
		for _, rt := range list(card["+0x0"], "card ratings") {
			rating := msg(rt, "rating")
			if queue := r.Queue(p, cardGUID, u64(rating["+0x0"], "role")); queue != "" {
				for k, v := range r.ratingFields(p, queue, places[queue]) {
					rating[k] = v
				}
			}
		}
	}
	return cards
}

// suspendedFor is the seconds the player's competitive suspension has left, which every competitive card shows as "YOU ARE
// SUSPENDED: 00:59:40", counting down (+0x20; shown in the 1.74 client 2026-11-20). A ban for the season locks the cards
// instead (Content.Restrictions, SlotCompBan). 0: none.
func (r *Ranked) suspendedFor(p *accounts.Profile) float64 {
	return max(0, float64(p.CompSuspended)-r.clock())
}

// ratedCard is a card's rating records, one per role, with no rating yet.
func ratedCard(card uint64, roles []uint64) Message {
	ratings := make([]any, len(roles))
	for i, role := range roles {
		ratings[i] = Message{
			"+0x0": role, "+0x8": 0.0, "+0x10": pcPlatform, "+0x14": pcPool,
			"+0x18": 0, "+0x1A": 0, "+0x1C": 0, "+0x1E": 0, "+0x20": 0, "+0x22": 0, "+0x23": 0,
			"+0x28": []any{}, "+0x40": true,
		}
	}
	return Message{"+0x0": ratings, "+0x18": card, "+0x20": 0.0, "+0x28": 0, "+0x2C": false}
}

// seasonSeen reports whether the player closed the card's season intro.
func seasonSeen(p *accounts.Profile, card uint64) bool {
	for _, item := range p.SeasonsSeen {
		if n, ok := jamcodec.Uint(item); ok && n == card {
			return true
		}
		if s, ok := item.(string); ok {
			if n, err := strconv.ParseUint(s, 0, 64); err == nil && n == card {
				return true
			}
		}
	}
	return false
}

// Rank is the rank a match on this card shows for the player in the hero select team list: skill rating, Top
// 500 place and tier in the queue the player plays, on a role queue card the role's (a role GUID). ok is
// false when the card is not one of the player's competitive cards. The rating is 0, and the client shows no
// rank, during placements or without a role on a role queue card.
func (r *Ranked) Rank(p *accounts.Profile, card, role uint64) (rating, place, tier int, ok bool) {
	season := r.Current()
	if card == 0 {
		return 0, 0, 0, false
	}
	_, isEvent := eventQueue(card)
	if card != season.Card && card != season.OpenCard && !isEvent {
		return 0, 0, 0, false
	}
	queue := r.Queue(p, card, role)
	if queue == "" {
		return 0, 0, 0, true
	}
	p = r.SeasonView(p)
	f := r.ratingFields(p, queue, r.Places(p)[queue])
	return f["+0x18"].(int), f["+0x1C"].(int), f["+0x22"].(int), true
}

// PartyRatings are the ratings a party member carries in 20700 (+0x68), one entry per competitive card.
//
// The client's group check drops every role choice where a member has no rating for the card, then compares
// the highest and lowest rating with 1000 (500 at tier 5, 350 at tier 6); while placements run it takes the
// placement rating and tier. Every event card is here whatever the member's own events: events are per
// profile on this server, and one member without a rating on the card greys it out for the whole group.
func (r *Ranked) PartyRatings(p *accounts.Profile) []any {
	var ratings []any
	for _, card := range r.ratedCards(p, eventCardList()) {
		var roles []any
		for _, rt := range list(card["+0x0"], "card ratings") {
			rating := msg(rt, "rating")
			roles = append(roles, Message{
				"+0x0":  rating["+0x0"],
				"+0x8":  rating["+0x10"],
				"+0xC":  rating["+0x14"],
				"+0x10": rating["+0x18"],
				"+0x12": rating["+0x1C"],
				"+0x14": rating["+0x20"],
				"+0x16": rating["+0x22"],
				"+0x17": rating["+0x40"],
				"+0x18": Tier(int(i64(rating["+0x20"], "placement rating"))),
			})
		}
		if roles == nil {
			roles = []any{}
		}
		ratings = append(ratings, Message{"+0x0": roles, "+0x18": card["+0x18"], "+0x20": 0})
	}
	if ratings == nil {
		ratings = []any{}
	}
	return ratings
}

// ratingFields are the fields of a rating record for one queue of the profile. While placing: +0x18 0 (also hides the
// place), a pin per placement played (+0x28) and +0x40 on. Placed: a place other than 0 shows the Top 500 icon, and the
// career profile lists a season only with placement results.
func (r *Ranked) ratingFields(p *accounts.Profile, queue string, place int) Message {
	if r.Placing(p, queue) {
		return Message{
			"+0x18": 0, "+0x1A": 0, "+0x1C": 0, "+0x1E": 0, "+0x20": 0, "+0x22": 0, "+0x23": 0,
			"+0x28": r.placementResults(p, queue), "+0x40": true,
		}
	}
	rating := RatingOf(p, queue)
	high := max(rating, p.SeasonHigh[queue])
	return Message{
		"+0x18": rating, "+0x1A": high, "+0x1C": place, "+0x1E": place, "+0x20": rating,
		"+0x22": ShownTier(p, queue, rating), "+0x23": max(ShownTier(p, queue, rating), Tier(high)),
		"+0x28": r.placementResults(p, queue), "+0x40": false,
	}
}

// placementResults show a win for each placement with no kept result (an operator's rating, an older profile).
func (r *Ranked) placementResults(p *accounts.Profile, queue string) []any {
	codes := p.Placements[queue]
	n := min(MatchesOf(p, queue), r.PlacementsOf(queue))
	out := make([]any, n)
	for i := range out {
		code := PlacementWin
		if i < len(codes) {
			code = codes[i]
		}
		out[i] = Message{"+0x0": code}
	}
	return out
}
