// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"sort"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

// The collection: the heroes' and the account's unlock lists, built from the client's own records
// (data/lobby_collection_174.json) and the item table. What a player owns is in ownership.go, what is equipped
// in loadout.go, and the messages that describe both to the client in progression.go.
//
// A list entry (24900 +0x98 and 24300 +0xF8) is {+0x0 unlock, +0x8 a link (sent 0), +0x10 unlock level, +0x14
// price, +0x16 the loot box event it drops in (-1 none), +0x17 hidden}. An account starts owning the entries its
// records mark; those go out hidden at level 0 and unpriced.

var (
	slotByType     = map[string]string{"Skin": "+0x38", "HighlightIntro": "+0x40", "VictoryPose": "+0x48", "WeaponSkin": "+0x50"}
	listSlotByType = map[string]string{"Spray": "+0x58", "VoiceLine": "+0x70", "Emote": "+0x88"}
	// Icons, sprays and frames belong to the account. Many carry a hero tag in the catalog, but the account owns
	// the ones it holds only under the account list, so they must reach the account list.
	accountLevelTypes = map[string]bool{"Icon": true, "Spray": true, "PortraitFrame": true}

	// slotByClass is the hero record field the worn unlock of a class goes in.
	slotByClass = map[string]string{
		catalog.ClassSkin: "+0x38", catalog.ClassIntro: "+0x40", catalog.ClassPose: "+0x48", catalog.ClassWeapon: "+0x50",
	}
	listSlotByClass = map[string]string{
		catalog.ClassSpray: "+0x58", catalog.ClassVoiceLine: "+0x70", catalog.ClassEmote: "+0x88",
	}

	// lootEvents are the loot box events of the item table's box types: an item drops in the boxes of its event.
	lootEvents = map[string]int{
		"Base": 0, "SummerGames": 1, "Halloween": 2, "Winter": 3, "LunarNewYear": 4, "Archives": 5,
		"Anniversary": 6, "Internal": 8,
	}
	// rarityPrices are the credits an item costs by its rarity.
	rarityPrices = map[string]int{"Common": 25, "Rare": 75, "Epic": 250, "Legendary": 1000}
)

const (
	// NoUnlockLevel marks entries that are not level rewards.
	NoUnlockLevel = 65535
	// noEvent: an item that drops in no loot box.
	noEvent = -1
	// boxSyncReason: 24302 {boxes, reason, flag} merges boxes into the client's list, skipping ids it has; a
	// login sends reason 12 with the flag on. Reason 4 with the flag would store the first box as a shop purchase.
	boxSyncReason = 12
	// leaguePrice and goldenPrice are what a league item costs in league tokens and a golden weapon in
	// competitive points.
	leaguePrice = 100
	goldenPrice = 3000
)

// FrameParts says how a portrait frame looks at an unlock level: its tier (0-4), stars (0-5) and border step
// (0-9). Levels past the last tier keep it.
func FrameParts(level int) (tier, stars, step int) {
	done := max(1, level) - 1
	return min(4, done/600), done % 600 / 100, done % 100 / 10
}

// computedBorder is the border GUID for a level, used only when the catalog has no border for it.
func computedBorder(level int) uint64 {
	tier, stars, step := FrameParts(level)
	return guidname.UnlockBorderFirst + uint64(tier*60+stars*10+step)
}

func lootBox(box catalog.Box) Message {
	return Message{"+0x0": Message{"+0x0": []any{box.ID, 0}}, "+0x10": box.Type, "+0x14": 1}
}

// BorderLevel is a portrait border and the level that unlocks it.
type BorderLevel struct {
	Level int
	GUID  uint64
}

// Collection is what the player owns and has equipped.
type Collection struct {
	Items *catalog.ItemDB

	Heroes           []uint64
	defaultHeroOwned map[uint64][]uint64
	defaultLoadouts  map[uint64]Message
	heroOf           *ordered[uint64, uint64]  // item GUID to hero GUID, for hero-tagged items
	storeEntries     *ordered[uint64, Message] // item GUID to list entry (price at +0x14)
	heroStores       map[uint64][]uint64       // each hero's list, in order
	startOwned       map[uint64]bool           // the account list's starting set
	accountEntries   *ordered[uint64, Message]
	borderLevels     []BorderLevel // lowest first; the GUIDs are not in level order
}

// NewCollection builds the lists from the client's records and the item table.
func NewCollection(data *catalog.CollectionData, items *catalog.ItemDB) (c *Collection, err error) {
	defer guard(&err)
	if len(data.Heroes) == 0 {
		bad("the collection has no hero lists")
	}
	c = &Collection{
		Items: items, defaultHeroOwned: map[uint64][]uint64{}, defaultLoadouts: map[uint64]Message{},
		heroOf: newOrdered[uint64, uint64](), storeEntries: newOrdered[uint64, Message](),
		heroStores: map[uint64][]uint64{}, startOwned: map[uint64]bool{}, accountEntries: newOrdered[uint64, Message](),
	}
	c.readHeroLists(data.Heroes, startSpray(data.Account))
	c.readAccountList(data.Account)
	c.borderLevels = c.portraitBorders()
	return c, nil
}

// startSpray is the spray every account wears from the start: the first spray of the account list it owns.
func startSpray(account []catalog.CollectionEntry) []any {
	for _, e := range account {
		if e.Class == catalog.ClassSpray && e.StartOwned() {
			return []any{e.GUID}
		}
	}
	return []any{}
}

// readHeroLists takes each hero's list, its starting set and what it wears from the start, leaving out the
// development team's records. Every hero wears the account's starting spray in its first spray slot.
func (c *Collection) readHeroLists(lists []catalog.HeroList, spray []any) {
	for _, list := range lists {
		hero := list.Hero
		if _, seen := c.defaultLoadouts[hero]; seen {
			bad("hero %#x has two lists", hero)
		}
		c.Heroes = append(c.Heroes, hero)
		slots := Message{"+0x38": uint64(0), "+0x40": uint64(0), "+0x48": uint64(0), "+0x50": uint64(0),
			"+0x58": append([]any(nil), spray...), "+0x70": []any{}, "+0x88": []any{}}
		var owned []uint64
		for _, e := range list.Unlocks {
			if e.Flags&catalog.FlagDev != 0 {
				continue
			}
			if e.StartOwned() {
				owned = append(owned, e.GUID)
			}
			if e.Flags&catalog.FlagWorn != 0 {
				if slot, ok := slotByClass[e.Class]; ok {
					slots[slot] = e.GUID
				} else if slot, ok := listSlotByClass[e.Class]; ok {
					slots[slot] = append(slots[slot].([]any), e.GUID)
				}
			}
			c.heroOf.set(e.GUID, hero)
			c.storeEntries.set(e.GUID, c.entry(e))
			c.heroStores[hero] = append(c.heroStores[hero], e.GUID)
		}
		c.defaultHeroOwned[hero] = owned
		c.defaultLoadouts[hero] = slots
	}
}

// readAccountList takes the account-wide list, the level of each portrait frame and the starting set. The frame of
// level 0, every account's first, goes out hidden.
func (c *Collection) readAccountList(entries []catalog.CollectionEntry) {
	for _, e := range entries {
		entry := c.entry(e)
		if e.Class == catalog.ClassFrame {
			entry["+0x10"] = e.Level
			if e.Level == 0 {
				entry["+0x17"] = true
			}
		}
		c.accountEntries.set(e.GUID, entry)
		if e.StartOwned() {
			c.startOwned[e.GUID] = true
		}
	}
	for _, guid := range c.accountEntries.keys {
		if !c.storeEntries.has(guid) {
			c.storeEntries.set(guid, c.accountEntries.m[guid])
		}
	}
}

// entry is the list entry of an unlock: a starting item is hidden at level 0, unpriced and in no box; any other
// has the price and the loot box event of its item.
func (c *Collection) entry(e catalog.CollectionEntry) Message {
	if e.StartOwned() {
		return Message{"+0x0": e.GUID, "+0x8": 0, "+0x10": 0, "+0x14": 0, "+0x16": noEvent, "+0x17": true}
	}
	return Message{
		"+0x0": e.GUID, "+0x8": 0, "+0x10": NoUnlockLevel, "+0x14": c.price(e.GUID), "+0x16": c.lootEvent(e.GUID),
		"+0x17": false,
	}
}

// lootEvent is the loot box event an item drops in: its box type's, for an item of the loot box lists.
func (c *Collection) lootEvent(guid uint64) int {
	u := c.Items.Get(guid)
	if u == nil || u.Source != "LootBoxesUnlocks" {
		return noEvent
	}
	if event, ok := lootEvents[u.BoxType]; ok {
		return event
	}
	return noEvent
}

// price is what an item costs, or 0 when the shop does not sell it: a league skin or emote 100 league
// tokens (200 a legendary one), a golden weapon 3000 competitive points, an item that drops in loot boxes by its
// rarity in credits (an icon is never sold).
func (c *Collection) price(guid uint64) int {
	u := c.Items.Get(guid)
	switch {
	case u == nil:
		return 0
	case hasCategory(u, "OWL") && (u.Type == "Skin" || u.Type == "Emote"):
		if u.Rarity == "Legendary" {
			return 2 * leaguePrice
		}
		return leaguePrice
	case u.Golden:
		return goldenPrice
	case c.lootEvent(guid) != noEvent && u.Type != "Icon":
		return rarityPrices[u.Rarity]
	}
	return 0
}

func hasCategory(u *catalog.Unlock, category string) bool {
	for _, c := range u.Categories {
		if c == category {
			return true
		}
	}
	return false
}

// portraitBorders lists the portrait borders and their levels, lowest level first.
func (c *Collection) portraitBorders() []BorderLevel {
	var borders []BorderLevel
	for _, guid := range c.accountEntries.keys {
		level := i64(c.accountEntries.m[guid]["+0x10"], "unlock level")
		if level >= 0 && level < NoUnlockLevel && c.ItemType(guid) == "PortraitFrame" {
			borders = append(borders, BorderLevel{int(level), guid})
		}
	}
	sort.Slice(borders, func(i, j int) bool {
		if borders[i].Level != borders[j].Level {
			return borders[i].Level < borders[j].Level
		}
		return borders[i].GUID < borders[j].GUID
	})
	return borders
}

// ItemType is the catalog type of an item ("Skin", "Icon", ...), or "" for one the catalog does not know.
func (c *Collection) ItemType(guid uint64) string {
	if u := c.Items.Get(guid); u != nil {
		return u.Type
	}
	return ""
}

// HeroOf is the hero an item is tagged with, if any.
func (c *Collection) HeroOf(guid uint64) (uint64, bool) { return c.heroOf.get(guid) }

// HasHero reports whether a hero is in the catalog.
func (c *Collection) HasHero(hero uint64) bool { _, ok := c.defaultLoadouts[hero]; return ok }

// StoreEntry is the list entry of an item (price at +0x14).
func (c *Collection) StoreEntry(guid uint64) (Message, bool) { return c.storeEntries.get(guid) }

// StoreGUIDs lists the items that have a list entry, in the lists' order.
func (c *Collection) StoreGUIDs() []uint64 { return append([]uint64(nil), c.storeEntries.keys...) }
