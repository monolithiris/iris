// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// PortraitFrame is the chosen frame, or the highest real border the level has reached. Levels above the top
// border keep it, because a made-up GUID shows no border at all.
func (c *Collection) PortraitFrame(p *accounts.Profile) uint64 {
	if p.FrameGUID != 0 {
		return uint64(p.FrameGUID)
	}
	return c.Border(p.Level)
}

// Border is the highest real border a level has reached.
func (c *Collection) Border(level int) uint64 {
	var best uint64
	for _, b := range c.borderLevels {
		if b.Level <= level {
			best = b.GUID
		}
	}
	if best != 0 {
		return best
	}
	return computedBorder(level)
}

// Loadout is the hero's equipped items as hero-record fields: the defaults with the profile's changes.
func (c *Collection) Loadout(p *accounts.Profile, hero uint64) Message {
	slots, _ := jamcodec.Clone(c.defaultLoadouts[hero]).(Message)
	if slots == nil {
		slots = Message{}
	}
	for slot, value := range p.Loadouts[guidText(hero)] {
		if _, known := slots[slot]; !known {
			continue
		}
		if parsed, ok := parseGUIDs(value); ok {
			slots[slot] = parsed
		}
	}
	return slots
}

// Skin is the equipped skin theme and weapon variant for one game body.
func (c *Collection) Skin(p *accounts.Profile, hero uint64) gamehost.Skin {
	defaults := c.defaultLoadouts[hero]
	saved := p.Loadouts[guidText(hero)]
	skin := c.Items.Get(equippedGUID(defaults, saved, "+0x38"))
	weapon := c.Items.Get(equippedGUID(defaults, saved, "+0x50"))
	var equipped gamehost.Skin
	if skin != nil {
		equipped.Theme = int(skin.SkinTheme)
	}
	if weapon != nil {
		equipped.Golden = weapon.Golden
	}
	return equipped
}

// Intros is every hero's highlight intro for the game server (gamehost.PlayerSpec.Intros): the loadout's +0x40, the
// hero's default when the profile chose none.
func (c *Collection) Intros(p *accounts.Profile) map[uint64]uint64 {
	out := map[uint64]uint64{}
	for _, hero := range c.Heroes {
		if intro := equippedGUID(c.defaultLoadouts[hero], p.Loadouts[guidText(hero)], "+0x40"); intro != 0 {
			out[hero] = intro
		}
	}
	return out
}

func equippedGUID(defaults Message, saved map[string]any, slot string) uint64 {
	value, known := defaults[slot]
	if known {
		if override, ok := saved[slot]; ok {
			if parsed, ok := parseGUIDs(override); ok {
				value = parsed
			}
		}
	}
	guid, _ := jamcodec.Uint(value)
	return guid
}

// parseGUIDs reads a saved slot: one GUID or a list of them.
func parseGUIDs(value any) (any, bool) {
	if items, ok := value.([]any); ok {
		out := make([]any, len(items))
		for i, item := range items {
			guid, err := parseGUID(item)
			if err != nil {
				return nil, false
			}
			out[i] = guid
		}
		return out, true
	}
	guid, err := parseGUID(value)
	if err != nil {
		return nil, false
	}
	return guid, true
}

// Equip stores an equipped item in the profile. It returns false when the item has no slot there.
//
// A player icon is account-wide: it is sent with hero 0 from the account picker, or with the hero whose
// gallery lists it.
func (c *Collection) Equip(p *accounts.Profile, hero, guid uint64, slot int) bool {
	itemType := c.ItemType(guid)
	if itemType == "Icon" {
		p.IconGUID = accounts.GUID(guid)
		return true
	}
	if hero == 0 {
		return false
	}
	if p.Loadouts == nil {
		p.Loadouts = map[string]map[string]any{}
	}
	key := guidText(hero)
	loadout := p.Loadouts[key]
	if loadout == nil {
		loadout = map[string]any{}
		p.Loadouts[key] = loadout
	}
	if s, ok := slotByType[itemType]; ok {
		loadout[s] = guidText(guid)
		return true
	}
	if s, ok := listSlotByType[itemType]; ok {
		if slot >= RingSlots {
			return false // past the ring's last position: the list would grow to whatever a peer names
		}
		items, _ := loadout[s].([]any)
		if len(items) == 0 {
			items = c.equippedList(p, hero, s)
		}
		loadout[s] = putAt(items, max(0, slot), guidText(guid))
		return true
	}
	return false
}

func (c *Collection) equippedList(p *accounts.Profile, hero uint64, slot string) []any {
	var out []any
	for _, equipped := range list(c.Loadout(p, hero)[slot], "loadout slot") {
		out = append(out, guidText(u64(equipped, "equipped guid")))
	}
	return out
}

// Cosmetics is every hero's equipped sprays, emotes and voice lines (component 65): the hero's lists (+0x58, +0x88,
// +0x70), its defaults with the profile's changes, each cut to the ring's four positions. A hero wearing none is left out.
func (c *Collection) Cosmetics(p *accounts.Profile) map[uint64]gamehost.Cosmetics {
	out := map[uint64]gamehost.Cosmetics{}
	for _, hero := range c.Heroes {
		loadout := c.Loadout(p, hero)
		worn := gamehost.Cosmetics{Sprays: guidList(loadout["+0x58"]), Emotes: guidList(loadout["+0x88"]),
			VoiceLines: guidList(loadout["+0x70"])}
		if len(worn.Sprays)+len(worn.Emotes)+len(worn.VoiceLines) > 0 {
			out[hero] = worn
		}
	}
	return out
}

// guidList is a loadout list's GUIDs by position, at most the ring's four (0 where a position holds no GUID), nothing
// for a value that is no list.
func guidList(v any) []uint64 {
	items, _ := v.([]any)
	var out []uint64
	for _, item := range items[:min(len(items), RingSlots)] {
		guid, _ := jamcodec.Uint(item)
		out = append(out, guid)
	}
	return out
}

// RingSlots is how many sprays, emotes and voice lines a hero wears: the communication wheel's ring of each.
const RingSlots = 4

// putAt puts an item at a list position, filling any gap before it with copies of the last item.
func putAt(items []any, position int, item string) []any {
	var filler any = item
	if len(items) > 0 {
		filler = items[len(items)-1]
	}
	for len(items) <= position {
		items = append(items, filler)
	}
	items[position] = item
	return items
}
