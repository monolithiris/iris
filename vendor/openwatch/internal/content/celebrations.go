// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"slices"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamgroups"
)

// Events and hero challenges as the client sees them (messages 38900-38902), and the content key list (20504).

// Every event looks like it started two days ago and runs for another year.
const (
	eventStartedDaysAgo = 2
	eventEndsInDays     = 365
)

// Celebrations builds the event messages.
type Celebrations struct {
	items    *catalog.ItemDB
	owns     func(*accounts.Profile, uint64) bool
	clock    Clock
	mapSwaps map[uint64][]catalog.MapSwap
}

// NewCelebrations reads the map swaps from dataDir. owns says whether a profile owns an item.
func NewCelebrations(items *catalog.ItemDB, owns func(*accounts.Profile, uint64) bool, clock Clock, dataDir string) (*Celebrations, error) {
	swaps, err := catalog.LoadMapSwaps(dataDir)
	if err != nil {
		return nil, err
	}
	return &Celebrations{items: items, owns: owns, clock: clock, mapSwaps: swaps}, nil
}

// MapSwaps are the maps that have a variant while an event of this type runs, in the data file's order; nil for none.
func (c *Celebrations) MapSwaps(kind uint64) []catalog.MapSwap { return slices.Clone(c.mapSwaps[kind]) }

// Records is 38900: the record of the active built-in event, plus one for the selected hero challenge.
// The second parameter is retained for caller compatibility.
func (c *Celebrations) Records(p *accounts.Profile, patched bool) Message {
	now := ServerTime(p, c.clock)
	records := []any{}
	if event, ok := catalog.ActiveEvent(p.Events, patched); ok {
		records = append(records, c.record(event, now))
	}
	if rewards := c.ChallengeRewards(p); len(rewards) > 0 {
		records = append(records, c.challengeRecord(p, rewards, now))
	}
	return Message{"+0x78": records}
}

// Greetings is 38901 for the active event, or nothing when it has neither a loot box nor a splash or the player was greeted
// for it.
//
// 38901 puts the record (the same as in 38900) on the client's list of new celebrations. On the main menu the
// login popups graph (01B/0C75) takes it and plays 01B/0C74, which shows the event's login rewards (+0x58) one
// by one. The client keeps no record of it, so the server greets once per event. Retail did this at the first
// login of Lunar New Year 2022: the box (24302), the icon (24301), then 38901.
func (c *Celebrations) Greetings(p *accounts.Profile, patched bool) []Msg {
	now := ServerTime(p, c.clock)
	var out []Msg
	for _, event := range ungreeted(p, patched) {
		out = append(out, Msg{jamgroups.Events, 38901, Message{"+0x78": c.record(event, now)}})
	}
	return out
}

// Greet gives the login rewards of the events the player was not greeted for: one event box each, plus any
// item among the rewards (Lunar New Year's icon). It returns the 38901 messages, the items given and the
// boxes given.
func (c *Celebrations) Greet(p *accounts.Profile, patched bool) (messages []Msg, given []uint64, boxes []catalog.Box) {
	messages = c.Greetings(p, patched)
	for _, event := range ungreeted(p, patched) {
		if event.Box >= 0 {
			boxes = append(boxes, p.AddBoxes(event.Box, 1)...)
		}
		for _, reward := range event.Rewards {
			guid := guidname.TypeUnlock | reward
			// The box itself is an unlock too (STUUnlock_LootBox), but not an item.
			if c.items.Get(guid) == nil || c.owns(p, guid) || containsGUID(given, guid) {
				continue
			}
			given = append(given, guid)
		}
		p.GreetedEvents = append(p.GreetedEvents, int(event.Celebration))
	}
	for _, guid := range given {
		p.UnlockedItems = append(p.UnlockedItems, guidText(guid))
	}
	return messages, given, boxes
}

func containsGUID(list []uint64, guid uint64) bool {
	for _, g := range list {
		if g == guid {
			return true
		}
	}
	return false
}

func ungreeted(p *accounts.Profile, patched bool) []catalog.EventDef {
	event, ok := catalog.ActiveEvent(p.Events, patched)
	if !ok || event.Box < 0 && !event.Splash || slices.Contains(p.GreetedEvents, int(event.Celebration)) {
		return nil
	}
	return []catalog.EventDef{event}
}

// Progress is 38902: the challenge's win counter.
func (c *Celebrations) Progress(p *accounts.Profile) Message {
	if len(c.ChallengeRewards(p)) == 0 {
		return Message{"+0x78": []any{}}
	}
	celebration := challengeOf(p).Celebration
	counter := Message{"+0x0": guidname.TypeCelebration | celebration, "+0x8": float64(p.ChallengeWins)}
	return Message{"+0x78": []any{counter}}
}

// ChallengeReward is an unlock a challenge gives, and the wins it takes.
type ChallengeReward struct {
	WinsNeeded int
	Unlock     *catalog.Unlock
}

// ChallengeRewards are the rewards of the selected challenge, or none when there is no challenge or a reward
// is unknown.
func (c *Celebrations) ChallengeRewards(p *accounts.Profile) []ChallengeReward {
	guids, _ := catalog.ChallengeRewardIDs(p.Challenge)
	if len(guids) == 0 {
		return nil
	}
	rewards := make([]ChallengeReward, len(guids))
	for i, guid := range guids {
		unlock := c.items.Get(guid)
		if unlock == nil {
			return nil
		}
		rewards[i] = ChallengeReward{(i + 1) * catalog.ChallengeTierWins, unlock}
	}
	return rewards
}

// ClaimRewards grants the unlocks earned by the current win count that the profile does not own yet.
func (c *Celebrations) ClaimRewards(p *accounts.Profile) []uint64 {
	already := p.UnlockedGUIDs()
	var earned []uint64
	for _, r := range c.ChallengeRewards(p) {
		if p.ChallengeWins < r.WinsNeeded {
			continue
		}
		if already[r.Unlock.GUID] || c.owns(p, r.Unlock.GUID) {
			continue
		}
		earned = append(earned, r.Unlock.GUID)
	}
	// Added only after the loop, so ownership is checked against the profile as it was.
	for _, guid := range earned {
		p.UnlockedItems = append(p.UnlockedItems, guidText(guid))
	}
	return earned
}

// ContentKeys is 20504 with no key: the client files the keys its own data holds, and the message's handler
// still seeds the asset preload the loading step waits on, so it is sent.
func ContentKeys() Message { return Message{"+0x78": []any{}, "+0x90": []any{}} }

func (c *Celebrations) challengeRecord(p *accounts.Profile, rewards []ChallengeReward, now float64) Message {
	record := c.record(challengeOf(p), now)
	tiers := make([]any, len(rewards))
	for i, r := range rewards {
		tiers[i] = Message{"+0x0": []any{r.Unlock.GUID}, "+0x18": r.WinsNeeded}
	}
	record["+0x18"] = tiers
	record["+0x78"] = uint64(guidname.StatChallengeWins)
	return record
}

func (c *Celebrations) record(event catalog.EventDef, now float64) Message {
	var resourceKey uint64
	if event.ResourceKey != 0 {
		resourceKey = guidname.TypeResourceKey | event.ResourceKey
	}
	var eventType uint64
	if event.Kind != 0 {
		eventType = guidname.TypeIdentifier | event.Kind
	}
	swaps := []any{}
	for _, s := range c.mapSwaps[event.Kind] {
		swaps = append(swaps, Message{"+0x0": s.Base, "+0x8": s.Variant})
	}
	rewards := []any{}
	for _, reward := range event.Rewards {
		rewards = append(rewards, guidname.TypeUnlock|reward)
	}
	return Message{
		"+0x0":  swaps,
		"+0x18": []any{},
		"+0x30": 0,
		"+0x38": resourceKey,
		"+0x40": guidname.TypeCelebration | event.Celebration,
		"+0x48": Message{"+0x0": STUDatetime(now - eventStartedDaysAgo*Day)},
		"+0x50": Message{"+0x0": STUDatetime(now + eventEndsInDays*Day)},
		"+0x58": rewards,
		"+0x70": eventType,
		"+0x78": 0,
		"+0x80": []any{},
		"+0x98": []any{},
		"+0xB0": event.Box,
	}
}

func challengeOf(p *accounts.Profile) catalog.EventDef {
	event, _ := catalog.ChallengeEvent(p.Challenge)
	return event
}
