// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"math"
	"sync"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// Match XP multiplier bounds for server-configured Happy Hour bonus XP.
const (
	DefaultXPMultiplier = 1.0
	MinXPMultiplier     = 0.5
	MaxXPMultiplier     = 10.0
)

var (
	xpMultMu sync.RWMutex
	xpMults  = map[*Content]float64{}
)

// ClampXPMultiplier clamps mult to [MinXPMultiplier, MaxXPMultiplier].
// Zero or NaN defaults to DefaultXPMultiplier (1.0).
func ClampXPMultiplier(mult float64) float64 {
	if mult == 0 || math.IsNaN(mult) {
		return DefaultXPMultiplier
	}
	if math.IsInf(mult, -1) || mult < MinXPMultiplier {
		return MinXPMultiplier
	}
	if math.IsInf(mult, 1) || mult > MaxXPMultiplier {
		return MaxXPMultiplier
	}
	return mult
}

// SetXPMultiplier sets the match XP multiplier for c (clamped to [0.5, 10.0],
// with 0 resetting to 1.0). Values above 1.0 activate the native Happy Hour XP
// bonus notice (+0x70 in 24304). Returns the effective clamped multiplier.
func (c *Content) SetXPMultiplier(mult float64) float64 {
	clamped := ClampXPMultiplier(mult)
	if c == nil {
		return clamped
	}
	xpMultMu.Lock()
	defer xpMultMu.Unlock()
	if clamped == DefaultXPMultiplier {
		delete(xpMults, c)
	} else {
		xpMults[c] = clamped
	}
	return clamped
}

// XPMultiplier returns the active match XP multiplier for c (default 1.0).
func (c *Content) XPMultiplier() float64 {
	if c == nil {
		return DefaultXPMultiplier
	}
	xpMultMu.RLock()
	defer xpMultMu.RUnlock()
	if mult, ok := xpMults[c]; ok {
		return mult
	}
	return DefaultXPMultiplier
}

// ApplyXPMultiplier scales earned match XP by mult (clamped to [0.5, 10.0]) and
// sets XPNotices.HappyHour (+0x70 in 24304) whenever mult > 1.0.
func ApplyXPMultiplier(gain int, n accounts.XPNotices, mult float64) (int, accounts.XPNotices) {
	clamped := ClampXPMultiplier(mult)
	if clamped != DefaultXPMultiplier && gain > 0 {
		gain = int(math.Round(float64(gain) * clamped))
	}
	if clamped > DefaultXPMultiplier {
		n.HappyHour = true
	}
	return gain, n
}

// ApplyXPMultiplier scales earned match XP by c's active multiplier and sets
// XPNotices.HappyHour (+0x70 in 24304) when the multiplier is above 1.0.
func (c *Content) ApplyXPMultiplier(gain int, n accounts.XPNotices) (int, accounts.XPNotices) {
	return ApplyXPMultiplier(gain, n, c.XPMultiplier())
}

// MatchProgression builds 24304 using c's active XP multiplier, ensuring the
// native Happy Hour flag (+0x70) is set whenever c.XPMultiplier() > 1.0.
func (c *Content) MatchProgression(p *accounts.Profile, rows []accounts.LevelRow, boxes []catalog.Box, n accounts.XPNotices, gains ...Gain) Msg {
	if c.XPMultiplier() > DefaultXPMultiplier {
		n.HappyHour = true
	}
	return MatchProgression(p, rows, boxes, n, gains...)
}

func ownedList(guids []uint64) []any {
	out := make([]any, len(guids))
	for i, g := range guids {
		out[i] = Message{"+0x0": g, "+0x8": true}
	}
	return out
}

// Progression is 24300: the account record with currencies, boxes, level, icon, frame and owned items, and the
// account-wide list.
func (c *Collection) Progression(p *accounts.Profile) Message {
	entries := make([]any, 0, len(c.accountEntries.keys))
	for _, guid := range c.accountEntries.keys {
		entries = append(entries, jamcodec.Clone(c.accountEntries.m[guid]))
	}
	return Message{"+0x78": c.progressionRecord(p, true), "+0xF8": Message{"+0x0": entries}, "+0x110": 0, "+0x114": 0, "+0x118": []any{}}
}

func (c *Collection) progressionRecord(p *accounts.Profile, visible bool) Message {
	record := Message{
		"+0x50": accounts.LevelCost(p.Level),
		"+0x58": c.PortraitFrame(p),
		"+0x60": uint64(p.IconGUID),
		"+0x68": p.Level,
	}
	if !visible {
		return record
	}
	boxes := make([]any, len(p.LootBoxes))
	for i, b := range p.LootBoxes {
		boxes[i] = lootBox(b)
	}
	record["+0x0"] = boxes
	record["+0x18"] = []any{}
	record["+0x30"] = ownedList(c.OwnedAccount(p))
	record["+0x48"] = p.Experience // 24304 updates the same slot.
	record["+0x6C"] = p.Credits
	record["+0x70"] = p.CompPoints
	record["+0x74"] = p.LeagueTokens
	record["+0x78"] = p.TutorialOffered
	record["+0x79"] = p.TutorialDone
	return record
}

// HeroCatalog is 24900: every hero with the items it owns and its loadout, and every hero's list.
func (c *Collection) HeroCatalog(p *accounts.Profile) Message {
	records := make([]any, len(c.Heroes))
	stores := make([]any, len(c.Heroes))
	for i, hero := range c.Heroes {
		record := Message{"+0x0": ownedList(c.OwnedForHero(p, hero)), "+0x18": []any{}, "+0x30": hero}
		for slot, v := range c.Loadout(p, hero) {
			record[slot] = v
		}
		records[i] = record
		entries := make([]any, len(c.heroStores[hero]))
		for j, guid := range c.heroStores[hero] {
			entry, _ := c.storeEntries.get(guid)
			entries[j] = jamcodec.Clone(entry)
		}
		stores[i] = Message{"+0x0": entries, "+0x18": hero}
	}
	return Message{"+0x78": 1, "+0x80": records, "+0x98": stores, "+0xB0": []any{}}
}

// UnlockGranted adds a given unlock to the owned list and shows it as new: 24901 {hero, unlock, new} for a
// hero's item, 24301 {unlock, seen} for the account's (an icon; 24901 needs a hero). Both open the challenge
// reward window when the unlock is a challenge reward.
func (c *Collection) UnlockGranted(guid uint64) Msg {
	if hero, ok := c.heroOf.get(guid); ok && hero != 0 {
		return Msg{jamgroups.HeroCatalog, 24901, Message{"+0x78": hero, "+0x80": guid, "+0x88": true}}
	}
	return Msg{jamgroups.ProgressionIn, 24301, Message{"+0x78": guid, "+0x80": false}}
}

// BoxesUpdate is 24302: the boxes, merged into the client's list (a box it has is skipped).
func BoxesUpdate(boxes []catalog.Box) Msg {
	out := make([]any, len(boxes))
	for i, b := range boxes {
		out[i] = lootBox(b)
	}
	return Msg{jamgroups.ProgressionIn, 24302, Message{"+0x78": out, "+0x90": boxSyncReason, "+0x94": true}}
}

// UnlockBought is 24306 {unlock, hero}: adds a bought unlock to the owned list, as retail answered a
// purchase. The unlock goes first: with the hero first the client charged the player and left the item
// locked.
func (c *Collection) UnlockBought(guid uint64) Msg {
	hero, _ := c.heroOf.get(guid)
	return Msg{jamgroups.ProgressionIn, 24306, Message{"+0x78": guid, "+0x80": hero}}
}

// BorderLevels are the portrait frames and the level that unlocks each, lowest level first.
func (c *Collection) BorderLevels() []BorderLevel {
	return append([]BorderLevel(nil), c.borderLevels...)
}

// Gain is one labelled row of the post-match experience breakdown (24304 +0x30: {+0x0 label string GUID, +0x8 amount}).
// Rows sharing a label string GUID are summed by the client summary screen.
type Gain struct {
	Label  uint64
	Amount int
}

// MatchProgression builds 24304, the post-match progression update carrying level bar rows (+0x00), awarded boxes
// (+0x18), updated experience (+0x48), and level (+0x68).
func MatchProgression(p *accounts.Profile, rows []accounts.LevelRow, boxes []catalog.Box, n accounts.XPNotices, gains ...Gain) Msg {
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = Message{"+0x0": uint64(r.Cost), "+0x8": uint64(r.Earned), "+0x10": uint64(r.Held), "+0x18": int32(r.Level)}
	}
	given := make([]any, len(boxes))
	for i, b := range boxes {
		given[i] = lootBox(b)
	}
	labelled := make([]any, len(gains))
	for i, g := range gains {
		labelled[i] = Message{"+0x0": g.Label, "+0x8": uint64(g.Amount)}
	}
	// +0x70..+0x72 are the summary screen's XP notices (05A/AD; see accounts.XPNotices for the evaluators that read them):
	// +0x70 Happy Hour bonus, +0x71 group bonus, +0x72 the custom-game daily limit reached. The level-up ("PROMOTION!",
	// LevelUpRewards) comes from the rows and the boxes, not from these flags.
	block := Message{
		"+0x0": out, "+0x18": given, "+0x30": labelled, "+0x48": uint64(p.Experience), "+0x50": []any{},
		"+0x68": int32(p.Level), "+0x6C": int32(0), "+0x70": n.HappyHour, "+0x71": n.Group, "+0x72": n.CustomLimit,
	}
	return Msg{jamgroups.ProgressionIn, 24304, Message{"+0x78": block}}
}
