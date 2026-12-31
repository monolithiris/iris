// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"sort"

	"openwatch/internal/accounts"
)

// An item tagged with a hero, icons and sprays included, is listed only under that hero. Tested in game: the
// client unlocks a hero's icon only from the hero's list, and when the account list has it too, it does not
// send the equip request at all.

// appendNew appends the extra GUIDs that are not in the list yet, keeping their order.
func appendNew(owned, extra []uint64) []uint64 {
	seen := make(map[uint64]bool, len(owned))
	for _, g := range owned {
		seen[g] = true
	}
	for _, g := range extra {
		if !seen[g] {
			seen[g] = true
			owned = append(owned, g)
		}
	}
	return owned
}

// sortedUnlocks is the profile's extra unlocks, lowest first.
func sortedUnlocks(p *accounts.Profile) []uint64 {
	set := p.UnlockedGUIDs()
	out := make([]uint64, 0, len(set))
	for g := range set {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// OwnedForHero lists what the player owns of one hero's items.
func (c *Collection) OwnedForHero(p *accounts.Profile, hero uint64) []uint64 {
	owned := append([]uint64(nil), c.defaultHeroOwned[hero]...)
	var extra []uint64
	if p.UnlockAll {
		for _, guid := range c.heroOf.keys {
			if c.heroOf.m[guid] == hero {
				extra = append(extra, guid)
			}
		}
	} else {
		for _, guid := range sortedUnlocks(p) {
			if h, ok := c.heroOf.get(guid); ok && h == hero {
				extra = append(extra, guid)
			}
		}
	}
	return appendNew(owned, extra)
}

// OwnedAccount lists what the player owns at account level: the starting set and the portrait frame the level
// shows, in the account list's order, then the extra unlocks.
func (c *Collection) OwnedAccount(p *accounts.Profile) []uint64 {
	frame := c.PortraitFrame(p)
	var owned []uint64
	for _, guid := range c.accountEntries.keys {
		if c.startOwned[guid] || guid == frame {
			owned = append(owned, guid)
		}
	}
	var extra []uint64
	if p.UnlockAll {
		extra = append(extra, c.accountEntries.keys...)
		for _, unlock := range c.Items.All() {
			if accountLevelTypes[unlock.Type] && !c.heroOf.has(unlock.GUID) {
				extra = append(extra, unlock.GUID)
			}
		}
	} else {
		for _, guid := range sortedUnlocks(p) {
			if !c.heroOf.has(guid) {
				extra = append(extra, guid)
			}
		}
	}
	return appendNew(owned, extra)
}

// Owns reports whether the player owns an item.
func (c *Collection) Owns(p *accounts.Profile, guid uint64) bool {
	if hero, ok := c.heroOf.get(guid); ok {
		for _, g := range c.OwnedForHero(p, hero) {
			if g == guid {
				return true
			}
		}
	}
	for _, g := range c.OwnedAccount(p) {
		if g == guid {
			return true
		}
	}
	return false
}

// OwnedSet is everything the player owns, for checking many items at once (Owns rebuilds its lists).
func (c *Collection) OwnedSet(p *accounts.Profile) map[uint64]bool {
	owned := map[uint64]bool{}
	for _, g := range c.OwnedAccount(p) {
		owned[g] = true
	}
	heroes := map[uint64]bool{}
	for _, hero := range c.heroOf.m {
		heroes[hero] = true
	}
	for hero := range heroes {
		for _, g := range c.OwnedForHero(p, hero) {
			owned[g] = true
		}
	}
	return owned
}
