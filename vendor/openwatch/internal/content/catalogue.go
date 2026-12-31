// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"cmp"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

// The item catalogue: every item the client lists and the item table knows. An operator gives an account items of it and takes
// them back. Give and Take change only the profile they are handed; the caller saves it and sends it to the client.

// Kinds are the types of item in the order of the collection screen, each with its name in the admin acts.
var Kinds = []struct{ Type, Name string }{
	{"Skin", "skin"},
	{"WeaponSkin", "weapon-skin"},
	{"HighlightIntro", "highlight-intro"},
	{"VictoryPose", "victory-pose"},
	{"Emote", "emote"},
	{"VoiceLine", "voice-line"},
	{"Spray", "spray"},
	{"Icon", "icon"},
	{"PortraitFrame", "frame"},
}

// loose is a word as KindType compares it: without what separates its parts, in small letters.
func loose(word string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '_' {
			return -1
		}
		return r
	}, word))
}

// typeOf finds the item type by the loose form of its name and of itself, nameOf the name by the type.
var typeOf, nameOf = func() (types, names map[string]string) {
	types, names = map[string]string{}, map[string]string{}
	for _, k := range Kinds {
		types[loose(k.Type)], types[loose(k.Name)] = k.Type, k.Type
		names[k.Type] = k.Name
	}
	return types, names
}()

// KindType is the item type that a name or a type stands for, in any letter case and with any spaces, - or _ in it.
func KindType(text string) (string, bool) {
	itemType, known := typeOf[loose(text)]
	return itemType, known
}

// KindName is the name of an item type; a type that is not among the Kinds is its own.
func KindName(itemType string) string { return cmp.Or(nameOf[itemType], itemType) }

// Listed is the catalogue's record of an item; false for a GUID that is none.
func (c *Collection) Listed(guid uint64) (*catalog.Unlock, bool) {
	item := c.Items.Get(guid)
	return item, item != nil && c.storeEntries.has(guid)
}

// ListHero is the hero whose list has the item, 0 for an item of the account's own list.
func (c *Collection) ListHero(guid uint64) uint64 {
	hero, _ := c.heroOf.get(guid)
	return hero
}

// Filter chooses items of the catalogue; the zero Filter takes them all.
type Filter struct {
	Hero     uint64 // with OnlyHero: only this hero's list, 0 the account's own
	OnlyHero bool
	Kind     string          // only items of this type; "": any
	Items    map[uint64]bool // only items that are true here; nil: any
}

// takes reports whether the filter lets a listed item through.
func (f Filter) takes(c *Collection, guid uint64, item *catalog.Unlock) bool {
	switch {
	case f.Items != nil && !f.Items[guid], f.Kind != "" && f.Kind != item.Type:
		return false
	case f.OnlyHero:
		return f.Hero == c.ListHero(guid)
	}
	return true
}

// Select gives the items that the filter takes, in the order of the client's lists: the heroes', then the account's.
func (c *Collection) Select(f Filter) (items []*catalog.Unlock) {
	for _, guid := range c.storeEntries.keys {
		if item, listed := c.Listed(guid); listed && f.takes(c, guid, item) {
			items = append(items, item)
		}
	}
	return items
}

// Give adds the items that the account does not own to its unlocks, and with an Overwatch League team skin its partner, as the
// shop does. It returns what was added.
func (c *Collection) Give(p *accounts.Profile, guids []uint64) (granted []uint64) {
	owned := c.OwnedSet(p)
	for _, guid := range guids {
		item, ok := c.Listed(guid)
		if !ok {
			continue
		}
		for _, id := range []uint64{guid, item.Pair} {
			if _, ok := c.Listed(id); ok && !owned[id] {
				owned[id] = true
				granted = append(granted, id)
			}
		}
	}
	if len(granted) > 0 {
		p.ChangeUnlocks(granted, false)
	}
	return granted
}

// Take takes the items out of the account's unlocks and off its heroes. kept are the ones it goes on owning, which it has
// from the starting set, from its level or because everything is unlocked for it: nothing changes for those.
//
// The partner of an Overwatch League team skin is not taken. The shop gives a missing one back at the next login
// (services.ShopService.AddMissingPairs), so taking one of the two does not last.
func (c *Collection) Take(p *accounts.Profile, guids []uint64) (taken, kept []uint64) {
	owned := c.OwnedSet(p)
	bare := *p
	bare.UnlockedItems, bare.FrameGUID = nil, 0
	stays := c.OwnedSet(&bare)
	gone := map[uint64]bool{}
	for _, guid := range guids {
		if _, ok := c.Listed(guid); !ok || !owned[guid] {
			continue
		}
		delete(owned, guid) // an item that is asked for twice counts once
		if stays[guid] {
			kept = append(kept, guid)
		} else {
			taken = append(taken, guid)
			gone[guid] = true
		}
	}
	if len(taken) > 0 {
		p.ChangeUnlocks(taken, true)
		takeOff(p, gone)
	}
	return taken, kept
}

// takeOff ends the wearing of items the account no longer owns. An entry that goes leaves the hero its default.
func takeOff(p *accounts.Profile, gone map[uint64]bool) {
	if gone[uint64(p.IconGUID)] {
		p.IconGUID = guidname.UnlockDefaultIcon
	}
	if gone[uint64(p.FrameGUID)] {
		p.FrameGUID = 0 // the frame of the level shows
	}
	isGone := func(worn any) bool {
		guid, err := parseGUID(worn)
		return err == nil && gone[guid]
	}
	for hero, slots := range p.Loadouts {
		for slot, worn := range slots {
			items, ring := worn.([]any)
			if !ring {
				items = []any{worn}
			}
			switch left := slices.DeleteFunc(slices.Clone(items), isGone); {
			case len(left) == len(items): // an empty list stays too: the hero wears nothing there, not its default
			case len(left) > 0:
				slots[slot] = left
			default:
				if delete(slots, slot); len(slots) == 0 {
					delete(p.Loadouts, hero)
				}
			}
		}
	}
}
