// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

const (
	// EquippedUnlockClass is STUConfigVarGetEquippedUnlock, RVA 0xCE9630: the unlock in a slot of the entity's player's component 65.
	EquippedUnlockClass = stuname.STUConfigVarGetEquippedUnlock
	// UnlockTagClass is STUConfigVarDoesUnlockHaveTag, RVA 0xCEB4D0: whether an unlock's target tags list a tag.
	UnlockTagClass = stuname.STUConfigVarDoesUnlockHaveTag
)

// The lists of component 65 that STUConfigVarGetEquippedUnlock's m_unlockType names (0xCE9630 switches on +0x30): 1 the u64 at +0xF0
// (0xBCC950), 2 the emotes at +0xF8 (0xBCC930), 4 the sprays at +0xD0 (0xBCC960), 5 the voice lines at +0x118 (0xBCC980),
// each of four by slot (0 past slot 3); any other kind gives 0. Component 65's fields are replicated in that memory order
// (Component): the four sprays, the u64, the emotes, the voice lines.
const (
	unlockListSingle = 1
	unlockListEmotes = 2
	unlockListSprays = 4
	unlockListVoices = 5
)

// World is what the evaluators ask of the match.
type World interface {
	// PlayerOf is the player an entity belongs to: a player entity itself, a body the player's, or an entity a player's made
	// (its master's: a pad, a turret, a projectile).
	PlayerOf(entity uint32) (uint32, bool)
	// Loadout is what a player entity carries; false for an entity that is no player's own.
	Loadout(player uint32) (Loadout, bool)
}

// Native answers the config vars that read the wheel's options and the loadout; false for a class that is not one of them. eval
// evaluates a config var in the instance that asks, self is that instance's entity. A slot with nothing to give answers null and
// never an asset of GUID 0, as the graphs compare the answer with the null asset (0x5AD n94).
func (t *Tables) Native(w World, cfg data.Object, eval func(any) expr.Value, self uint32) (expr.Value, bool) {
	switch cfg["$"] {
	case stuname.STUConfigVarIsLogicalButtonInCategory: // client 0xCD4710, 0x44AA50
		// the record holds the category as a plain value, so it is read and not evaluated
		category := data.Obj(data.Obj(cfg[stuname.M_buttonCategory])["m_value"])["m_id"]
		return t.HasCategory(buttonOf(cfg, eval), data.GUID(category)), true
	case stuname.STUConfigVarGetEmoteSlotfromLogicalButton: // client 0xCE1810
		return RingSlot(EmoteRing, buttonOf(cfg, eval)), true
	case stuname.STUConfigVarGetVoiceLinesSlotfromLogicalButton: // client 0xCE6260
		return RingSlot(VoiceRing, buttonOf(cfg, eval)), true
	case stuname.STUConfigVarGetSpraySlotfromLogicalButton: // client 0xCEBCE0
		return RingSlot(SprayRing, buttonOf(cfg, eval)), true
	case stuname.STUConfigVarGetPlayerResponsible:
		if player, ok := w.PlayerOf(expr.ToEntity(eval(cfg["m_entity"]))); ok {
			return expr.Entity{ID: player}, true
		}
		return nil, true
	case stuname.STUConfigVarGetSelectedSpray:
		// HYPOTHESIS: the client goes to the entity's possessor first, which is the player here
		player, ok := w.PlayerOf(expr.ToEntity(eval(cfg["m_entity"])))
		if !ok {
			return nil, true
		}
		return slotValue(w, player, expr.Int(eval(cfg["m_slot"])), func(l Loadout, slot int) uint64 { return l.Sprays[slot] }), true
	case stuname.STUConfigVarGetEquippedEmoteAnimBlendTreeSet: // client 0xCE18E0
		player, ok := w.PlayerOf(entityOf(cfg, eval, self))
		if !ok {
			return nil, true
		}
		return slotValue(w, player, expr.Int(eval(cfg["m_slot"])), func(l Loadout, slot int) uint64 { return t.Blends[l.Emotes[slot]] }), true
	case stuname.STUConfigVarEquippedEmote: // client 0xCD7490
		// m_target names the player entity itself (0x5AD n94), so no player is looked for
		target := expr.ToEntity(eval(cfg["m_target"]))
		return slotValue(w, target, expr.Int(eval(cfg["m_slot"])), func(l Loadout, slot int) uint64 { return t.Emotes[l.Emotes[slot]] }), true
	case EquippedUnlockClass:
		return t.equippedUnlock(w, cfg, eval, self), true
	case UnlockTagClass:
		return t.unlockHasTag(cfg, eval), true
	}
	return nil, false
}

// buttonOf is the option a config var's m_inputLogicalButton gives, 0 for none.
func buttonOf(cfg data.Object, eval func(any) expr.Value) uint64 {
	return optionOf(eval(cfg[stuname.M_inputLogicalButton]))
}

// optionOf is the GUID of an asset value, 0 for a value of any other form.
func optionOf(v expr.Value) uint64 {
	asset, _ := v.(expr.Asset)
	return asset.GUID
}

// entityOf is the entity m_entity gives, the asking one when the config var has no such field.
func entityOf(cfg data.Object, eval func(any) expr.Value, self uint32) uint32 {
	if field := cfg["m_entity"]; field != nil {
		return expr.ToEntity(eval(field))
	}
	return self
}

// slotValue is the asset pick takes from a slot of the entity's loadout; null for a slot there is not, an entity with no loadout
// and a pick of 0.
func slotValue(w World, entity uint32, slot int, pick func(Loadout, int) uint64) expr.Value {
	if slot < 0 || slot > 3 {
		return nil
	}
	loadout, ok := w.Loadout(entity)
	if !ok {
		return nil
	}
	if guid := pick(loadout, slot); guid != 0 {
		return expr.Asset{GUID: guid}
	}
	return nil
}

// equippedUnlock is STUConfigVarGetEquippedUnlock's answer (client 0xCE9630): the entity m_entity names (the asking one when none), its
// player when it is a body (the client follows the entity's component 0x2B, then reads component 0x41 = 65 of the entity it
// reaches), and the unlock in slot m_slot (0 when unset) of the list m_unlockType names. No player, no component, an empty
// slot or a list the server does not send (the u64 at +0xF0: nil in Component) answer null, as the client's 0 resource.
func (t *Tables) equippedUnlock(w World, cfg data.Object, eval func(any) expr.Value, self uint32) expr.Value {
	player, ok := w.PlayerOf(entityOf(cfg, eval, self))
	if !ok {
		return nil
	}
	slot := 0
	if cfg["m_slot"] != nil {
		slot = expr.Int(eval(cfg["m_slot"]))
	}
	kind := data.Int(cfg[stuname.M_unlockType]) // a plain field: 0xCE9630 reads +0x30 without evaluating it
	return slotValue(w, player, slot, func(l Loadout, slot int) uint64 {
		switch kind {
		case unlockListEmotes:
			return l.Emotes[slot]
		case unlockListSprays:
			return l.Sprays[slot]
		case unlockListVoices:
			return l.VoiceLines[slot]
		}
		return 0 // unlockListSingle: the u64 Component leaves out, which the client keeps at 0
	})
}

// unlockHasTag is STUConfigVarDoesUnlockHaveTag's answer (client 0xCEB4D0): false with no m_unlock or when it gives no unlock; else whether
// the unlock's target tags (m_targetTags, +0x98 of the loaded STUUnlock) list m_tagToMatch.
func (t *Tables) unlockHasTag(cfg data.Object, eval func(any) expr.Value) expr.Value {
	if cfg["m_unlock"] == nil {
		return false
	}
	unlock := optionOf(eval(cfg["m_unlock"]))
	if unlock == 0 {
		return false
	}
	return slices.Contains(t.UnlockTags[unlock], data.GUID(cfg[stuname.M_tagToMatch]))
}
