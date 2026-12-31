// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"fmt"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// must unwraps a builder's result inside a function that has `defer guard(&err)`.
func must[T any](v T, err error) T {
	if err != nil {
		bad("%v", err)
	}
	return v
}

// Content is the message builders, wired together, and the message sets the session sends.
type Content struct {
	Collection   *Collection
	MenuHero     *MenuHero
	Celebrations *Celebrations
	Ranked       *Ranked
	Player       *PlayerMessages
	Career       *CareerMessages
	Arcade       *Arcade
	Leaderboard  *Leaderboard
	Achievements *AchievementRules

	schemas *jamcodec.Schemas
	clock   Clock
	preload *catalog.Preload
}

// New wires the builders. dataDir is the folder of the data files; pick chooses a random index below n for the
// menu hero (nil: the system's random numbers).
func New(schemas *jamcodec.Schemas, items *catalog.ItemDB, clock Clock, pick func(int) int, dataDir string) (*Content, error) {
	lists, err := catalog.LoadCollection(dataDir)
	if err != nil {
		return nil, err
	}
	preload, err := catalog.LoadPreload(dataDir)
	if err != nil {
		return nil, err
	}
	if len(preload.Heroes) == 0 || len(preload.MapHeaders) == 0 {
		return nil, fmt.Errorf("content: no preload lists in %s", dataDir)
	}
	seasons, err := catalog.LoadSeasons(dataDir)
	if err != nil {
		return nil, err
	}
	seasonList, err := catalog.LoadSeasonList(dataDir)
	if err != nil {
		return nil, err
	}
	careerStats, err := catalog.LoadCareerStats(dataDir)
	if err != nil {
		return nil, err
	}
	achievements, err := catalog.LoadAchievements(dataDir)
	if err != nil {
		return nil, err
	}
	collection, err := NewCollection(lists, items)
	if err != nil {
		return nil, err
	}
	c := &Content{Collection: collection, schemas: schemas, clock: clock, preload: preload}
	c.MenuHero = NewMenuHero(collection, pick)
	if c.Celebrations, err = NewCelebrations(items, collection.Owns, clock, dataDir); err != nil {
		return nil, err
	}
	if c.Ranked, err = NewRanked(seasons, seasonList, clock); err != nil {
		return nil, err
	}
	c.Player = NewPlayerMessages(schemas, collection, c.MenuHero, c.Ranked, clock)
	c.Career = NewCareerMessages(collection, c.MenuHero, c.Player, c.Ranked, careerStats)
	if c.Arcade, err = NewArcade(c.Ranked, dataDir); err != nil {
		return nil, err
	}
	c.Ranked.EventCards = func(p *accounts.Profile, patched bool) []uint64 {
		return c.Arcade.CompetitiveCards(p, ServerTime(p, clock), patched)
	}
	c.Leaderboard = NewLeaderboard(c.Player, c.Ranked)
	c.Achievements = NewAchievementRules(achievements, collection, clock)
	return c, nil
}

// ArcadeSlots are the slots of the profile's Arcade now (Arcade.Slots).
func (c *Content) ArcadeSlots(p *accounts.Profile, patched bool) []Slot {
	return c.Arcade.Slots(p, ServerTime(p, c.clock), patched)
}

// ShownCards are the indexes of the cards the profile's Play menu shows now: the Arcade's, Quick Play and the running season's.
func (c *Content) ShownCards(p *accounts.Profile, patched bool) []int {
	cards := append(c.Arcade.Cards(p, ServerTime(p, c.clock), patched), quickPlayCard)
	return append(cards, c.Arcade.seasonCards()...)
}

// LoginSet names which messages a login sends.
type LoginSet string

// The login sets.
const (
	// FullLogin is every message of the login.
	FullLogin LoginSet = "full"
	// CoreLogin is only the hello, the player card, the content key list, the preload lists, the leaver meter, the
	// silence flag and the letters.
	CoreLogin LoginSet = "core"
	// CoreLoginNoKeys is CoreLogin without the content key list.
	CoreLoginNoKeys LoginSet = "core-without-keys"
)

// LoginSets lists the login sets.
var LoginSets = []LoginSet{FullLogin, CoreLogin, CoreLoginNoKeys}

// LoginMessages is what the content sends after the client logs in, as the set asks. The full set goes on with
// the session's own messages (the party, the settings, the friends and the General channel).
func (c *Content) LoginMessages(p *accounts.Profile, id Identity, set LoginSet) (out []Msg, err error) {
	defer guard(&err)
	out = append(out,
		Msg{jamgroups.InConnect, 20500, c.Player.Hello(p, id)},
		Msg{jamgroups.InConnect, 20502, Message{"+0x78": c.Player.Record(p, id)}},
	)
	if set != CoreLoginNoKeys {
		out = append(out, Msg{jamgroups.InConnect, 20504, ContentKeys()})
	}
	out = append(out,
		Msg{jamgroups.InConnect, 20505, Preload(c.preload)},
		Msg{jamgroups.Lobby, 20813, LeaverMeter(p)},
		// Before the client's login popups run, which show the silence popup and the letters from them.
		Msg{jamgroups.Lobby, 20811, c.SilenceFlag(p)},
		Msg{jamgroups.Letters, 43000, c.Letters(p)},
	)
	switch set {
	case CoreLogin, CoreLoginNoKeys:
		return out, nil
	case FullLogin:
	default:
		bad("no login set %q", set)
	}

	c.MenuHero.Reroll(p)
	hero := c.MenuHero.Choose(p)
	now := ServerTime(p, c.clock)
	out = append(out,
		Msg{jamgroups.Events, 38900, c.Celebrations.Records(p, id.Patched)},
		Msg{jamgroups.Events, 38902, c.Celebrations.Progress(p)},
		Msg{jamgroups.Party, 20700, c.Player.PartyState(p, id, hero)},
	)
	out = append(out, c.Player.Endorsements(p, id)...)
	out = append(out,
		Msg{jamgroups.ProgressionIn, 24300, c.Collection.Progression(p)},
		Msg{jamgroups.HeroCatalog, 24900, c.Collection.HeroCatalog(p)},
		Msg{jamgroups.ModeRules, 27202, c.Career.ModeRules(p)},
	)
	built := map[[2]uint32]Message{
		{jamgroups.Lobby, 20812}:         c.Player.UXStates(p),
		{jamgroups.Passes, 58501}:        PassCounts(p),
		{jamgroups.Config, 36600}:        MenuConfig(c.MenuHero.MenuGUID(p)),
		{jamgroups.Config, 36602}:        ServerClock(p, c.clock),
		{jamgroups.CustomGames, 23301}:   CustomGameMaps(c.preload),
		{jamgroups.Achievements, 28001}:  c.Achievements.List(p),
		{jamgroups.CustomPresets, 40900}: CustomPresets(p),
	}
	for _, m := range must(c.Arcade.Messages(p, now, id.Patched)) {
		built[[2]uint32{m.CRC, m.ID}] = m.Value
	}
	for _, m := range afterTheCatalogs {
		value, ok := built[[2]uint32{m.crc, m.id}]
		if !ok {
			value = must(c.schemas.Empty(m.crc, m.id))
		}
		out = append(out, Msg{m.crc, m.id, value})
	}
	out = append(out, c.rankedMessages(p, id.Patched)...)
	out = append(out, Msg{jamgroups.Restrictions, 41604, c.Restrictions(p)}, Msg{jamgroups.Ping, 35500, noDataCenters()})
	return out, nil
}

// LiveMessages is the state that can be refreshed while the client is connected.
func (c *Content) LiveMessages(p *accounts.Profile, id Identity) (out []Msg, err error) {
	defer guard(&err)
	hero := c.MenuHero.Choose(p)
	now := ServerTime(p, c.clock)

	out = append(out,
		Msg{jamgroups.Config, 36602, ServerClock(p, c.clock)},
		Msg{jamgroups.Config, 36600, MenuConfig(c.MenuHero.MenuGUID(p))},
		Msg{jamgroups.InConnect, 20502, Message{"+0x78": c.Player.Record(p, id)}},
		Msg{jamgroups.Events, 38900, c.Celebrations.Records(p, id.Patched)},
		Msg{jamgroups.Events, 38902, c.Celebrations.Progress(p)},
	)
	out = append(out, must(c.Arcade.Messages(p, now, id.Patched))...)
	out = append(out, Msg{jamgroups.Party, 20700, c.Player.PartyState(p, id, hero)})
	out = append(out, c.Player.Endorsements(p, id)...)
	out = append(out,
		Msg{jamgroups.Permissions, 55500, c.Player.Features()},
		Msg{jamgroups.ProgressionIn, 24300, c.Collection.Progression(p)},
		// The client merges boxes (24302) and takes each balance and the level from its own message; a 24300
		// sent again is not relied on for them.
		BoxesUpdate(p.LootBoxes),
		Msg{jamgroups.ProgressionIn, 24307, Message{"+0x78": p.Credits}},
		Msg{jamgroups.ProgressionIn, 24308, Message{"+0x78": p.CompPoints}},
		Msg{jamgroups.ProgressionIn, 24309, Message{"+0x78": p.LeagueTokens}},
		Msg{jamgroups.ProgressionIn, 24313, Message{"+0x78": p.Level, "+0x80": p.Experience}}, // level, experience
		Msg{jamgroups.HeroCatalog, 24900, c.Collection.HeroCatalog(p)},
	)
	out = append(out, c.rankedMessages(p, id.Patched)...)
	out = append(out, Msg{jamgroups.Passes, 58501, PassCounts(p)})
	out = append(out, Msg{jamgroups.Lobby, 20811, c.SilenceFlag(p)})
	out = append(out, c.restrictionMessages(p)...)
	return out, nil
}

// rankedMessages are the card ratings (36302), one per rated card, then the competitive state (36300).
func (c *Content) rankedMessages(p *accounts.Profile, patched bool) []Msg {
	r := c.Ranked
	p = r.SeasonView(p)
	eventCards := r.EventCards(p, patched)
	cards := r.cards(p, eventCards)
	out := make([]Msg, 0, len(cards)+1)
	for _, card := range cards {
		out = append(out, Msg{jamgroups.Ranked, 36302, Message{"+0x78": card}})
	}
	return append(out, Msg{jamgroups.Ranked, 36300, r.state(p, eventCards, cards)})
}
