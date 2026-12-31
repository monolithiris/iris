// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// writeControls gives the body's entity the hero's controls before any instance exists: a float as a number, a bool
// as a bool. The graphs read these settings as entity (owner) variables named by the setting's identifier, nothing in
// any graph writes them and the client never fills them (it holds them empty for the whole life of the body), so a
// graph that picks its branch by one would take the empty branch there and the other one here. They are ordinary
// entity variables from then on: the owner frames carry them like the weapon slots, and the client takes the
// server's value. A control the player saved (Config.Settings) takes the saved value, any other its default.
func (b *BodyScript) writeControls() {
	saved := controlSettings(b.settings)
	// the hero's own list comes last: a control in both keeps the hero's default
	for _, list := range [][]graph.Control{b.graphs.CommonControls(), b.graphs.HeroControls(b.Hero)} {
		for _, c := range list {
			b.Comp.Set(c.ID, controlValue(c, saved))
		}
	}
	for id, v := range b.options {
		b.Comp.Set(id, v)
	}
}

// TakeHeroOptions sets the hero options the player's client sent (21604: Options > Controls > a hero, each option's variable
// with the value sent) as the body's entity variables, at once and again over the controls when the body spawns
// (writeControls), so that a body wired before its spawn keeps them. It is the
// same for a player's own body and for a body pet the player's controls drive (D.Va's mech runs her Boosters 0x47E, whose
// n58 picks hold or toggle by her option #12259): the graphs read the option on the entity they run on.
func (b *BodyScript) TakeHeroOptions(values map[int]expr.Value) {
	b.options = values
	for id, v := range values {
		b.Comp.Set(id, v)
	}
}

// TakeSettings gives the body the player's saved settings (Config.Settings) when it was made without them: a body pet
// (made by the entities, which know no player) takes its master's. Called before the spawn its controls start from them.
func (b *BodyScript) TakeSettings(settings map[uint32]uint64) {
	b.settings = settings
	if b.World != nil {
		b.World.SavedSettings = settings
	}
}

// controlValue is a control's value: the saved one when the player saved it, else its default.
func controlValue(c graph.Control, saved map[int]uint64) expr.Value {
	bits, chosen := saved[c.ID]
	switch {
	case c.Float && chosen:
		return expr.F32(float64(math.Float32frombits(uint32(bits))))
	case c.Float:
		return expr.F32(c.Default)
	case chosen:
		return uint32(bits) != 0
	default:
		return c.Default != 0
	}
}

// controlSettings are the saved settings by the control variable they name (settingControlID).
func controlSettings(settings map[uint32]uint64) map[int]uint64 {
	if len(settings) == 0 {
		return nil
	}
	out := make(map[int]uint64, len(settings))
	for key, value := range settings {
		out[settingControlID(key)] = value
	}
	return out
}

// settingControlID is the control variable a saved setting's key names. The client makes the key from the setting's
// identifier record and reads it back in:
// it loads asset ((0x113) = type 0x0C88) index key >> 16, walks its 0x30-byte entries and takes the one whose
// GUID at +8 equals (0x1B) = type 0x0D8 | key & 0xFFFF. So the low 16 bits are the 0x0D8 identifier's GUID
// index, which is the control's variable (graph.Control.ID; Mercy's "Guardian Angel Prefers Beam Target" is
// 0x0D80000000001E48). HYPOTHESIS left: that the client saves a changed hero control under this key at all (no
// profile with one seen yet). The value is 32 bits in the low half.
func settingControlID(key uint32) int { return int(key & 0xFFFF) }

// ChangeSetting takes one saved setting changed while the body lives (game message 21623 {value, key}): it is kept
// for the rest of the body's life and, when its key names one of the body's controls, that control's variable takes
// the value at once. It reports whether a control took it.
func (b *BodyScript) ChangeSetting(key uint32, value uint64) bool {
	settings := make(map[uint32]uint64, len(b.settings)+1)
	for k, v := range b.settings {
		settings[k] = v
	}
	settings[key] = value
	b.settings = settings
	if b.World != nil {
		b.World.SavedSettings = settings
	}
	id := settingControlID(key)
	saved := map[int]uint64{id: value}
	for _, list := range [][]graph.Control{b.graphs.CommonControls(), b.graphs.HeroControls(b.Hero)} {
		for _, c := range list {
			if c.ID == id {
				b.Comp.Set(c.ID, controlValue(c, saved))
				return true
			}
		}
	}
	return false
}
