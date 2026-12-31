// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// holds are the states that hold each entity in one way (invincible, or unkillable). One holder is enough, and a state that says
// so twice counts once.
type holds map[uint32][]*runtime.State

func (h *holds) set(entity uint32, key *runtime.State, on bool) {
	at := slices.Index((*h)[entity], key)
	switch {
	case on && at < 0:
		if *h == nil {
			*h = holds{}
		}
		(*h)[entity] = append((*h)[entity], key)
	case !on && at >= 0:
		left := slices.Delete((*h)[entity], at, at+1)
		if len(left) == 0 {
			delete(*h, entity)
			return
		}
		(*h)[entity] = left
	}
}

func (h holds) has(entity uint32) bool { return len(h[entity]) != 0 }

// SetInvincible tells combat that a StateInvincible began or ended on an entity (the match hands it to the states' worlds).
func (c *Combat) SetInvincible(entity uint32, key *runtime.State, on bool) {
	c.invincible.set(entity, key, on)
}

// Invincible reports whether a StateInvincible holds the entity.
func (c *Combat) Invincible(entity uint32) bool { return c.invincible.has(entity) }

// SetUnkillable tells combat that a StateUnkillable began or ended on an entity, as SetInvincible does.
func (c *Combat) SetUnkillable(entity uint32, key *runtime.State, on bool) {
	c.unkillable.set(entity, key, on)
}

// Unkillable reports whether an active StateUnkillable holds the entity. Its health runs down to zero like any other's, and then
// it does not die: no killer, no elimination, whatever did the damage (a package, a shot, an explosion, a kill).
// The health stays at zero (on the wire see heldAtZero) and a hit on it does nothing more. Measured on the install: the data
// gives no floor (m_source is told what a floor keeps off, floorCredit; the flags only pick 0 or 1, spends and spentAtOne), the
// C++ server's notes of one mech give zero (the HUD shows 0).
// HYPOTHESIS: zero is the floor of every holder and not of this mech's alone; refuted by a held entity that stays at 1. When the
// last holder lets go of an entity at zero, it lives on at zero until a heal or a hit; the C++ server kills it at that moment
// (HYPOTHESIS, not built, KNOWN-GAPS).
func (c *Combat) Unkillable(entity uint32) bool { return c.unkillable.has(entity) }

// refuses reports whether a package's damage does not reach the target at all: an entity a StateInvincible holds takes
// none but a package that sets m_evenIfInvincible (Package.Lethal), whoever its source is. DATA: 7 ModifyHealth packages
// set it, among them Ice Wall's own end 0x0636 n3 (999999 sourced from the piece) and the 9999999 of 0x026A n135, which
// is what a package that must pass an invincibility says; no field gives a package from the entity itself a way
// through. The world's own kill (Package.World: a kill volume, a fall, a player's own death) is refused only by a
// holder that sets m_immuneToKillVolumes (DATA: 4 StateInvincible nodes set it, 0x0C1A n45, 0x0C51 n140, 0x0EE4 n70,
// 0x1A2A n87; 0x1544 n22 and 0x19EB n63 name 0; the other 31 leave it out). The state has no client class (the server
// decides), so that the field means what its name says is INFERRED. Healing is never refused.
func (c *Combat) refuses(pkg Package, target uint32) bool {
	if !c.Invincible(target) {
		return false
	}
	if pkg.World {
		return c.immuneToKillVolumes(target)
	}
	return !pkg.Lethal
}

// immuneToKillVolumes checks authored flags. Server holds such as revive protection have no graph node.
func (c *Combat) immuneToKillVolumes(entity uint32) bool {
	return slices.ContainsFunc(c.invincible[entity], func(s *runtime.State) bool {
		return s != nil && s.Node != nil && data.Truthy(data.Obj(s.Field(stuname.M_immuneToKillVolumes))["m_value"])
	})
}

// unkillableFloor is the health a hit leaves an entity a StateUnkillable holds at least, and the state that sets it, false when no
// state of that kind holds it with a floor (from main: combat.lowestHealth). INFERRED by main from the uses (the client has no class for the state, the
// server's code is not read): a state takes the entity no lower than m_optLowestRecoverableHealthPercentage of its most (Immortality Field 0x1763: 0.1), or 1
// without it (the tutorial's first Training Bot outlasts the rifle from 0x5A1 to 0x5A2, 0xB4E n139, retail footage). A state that
// sets m_countAsDeadWhenHitThreshold (the mech 0x276, which sets both flags: the C++ server's notes give zero, its HUD shows 0) gives no floor: its
// health runs out to zero and it does not die (Unkillable). One that sets m_immuneToKillVolumes alone (Brigitte's barrier 0x0EE4 n39) keeps
// 1 (spentFloor): the graphs read that 1 as broken (br1).
func (c *Combat) unkillableFloor(entity uint32, most float64) (float64, *runtime.State, bool) {
	for _, s := range c.unkillable[entity] {
		if s == nil {
			continue
		}
		if spentAtOne(s) {
			return spentFloor, s, true
		}
		if spends(s) {
			continue
		}
		if share, set := data.Obj(s.Field(stuname.M_optLowestRecoverableHealthPercentage))["m_value"]; set {
			return max(1, data.Float(share)*most), s, true
		}
		return 1, s, true
	}
	return 0, nil, false
}

// floorCredit is the entity a StateUnkillable credits with the damage its floor keeps off (m_source evaluated in its instance:
// Immortality Field 0x1763 n1 names Baptiste, the master of the field that put it), 0 for none.
func floorCredit(s *runtime.State) uint32 {
	if s == nil || s.Inst == nil || s.Field(stuname.M_source) == nil {
		return 0
	}
	if e := expr.ToEntity(s.Evaluate(s.Field(stuname.M_source), false)); expr.ValidEntity(e) {
		return e
	}
	return 0
}

// spentFloor is the health a StateUnkillable that sets m_immuneToKillVolumes alone leaves its entity: 1, where the entity's graphs see it
// broken. DATA (game files, br1): the barrier 0x0EE4 n0 begins its break (n47 #431, the break effect n13) on
// STUConfigVarGetEntityCombinedHealth == 1.0; Brigitte's 0x0EE3 copies that health into
// #586 (n52) and begins the cooldown on #586 == 1.0 (n49 -> n47 #61 = #472), shows the break on #586 <= 1.0 and draws the
// meter at 0 below 1 (n163). The client runs the same graphs on the health the server sends (component 51; DLL healthsync
// read the barrier at 0.0 before this, so none of them ever fired on the client).
const spentFloor = 1

// lethalThrough reports whether a lethal package (Package.Lethal, m_evenIfInvincible) goes through the StateUnkillable holds on the
// entity: it does unless one of them spends the entity to 1 (spentAtOne). The spent 1 is where those entities' graphs break
// them, read as exactly 1: Brigitte's barrier 0x0EE4 n0 (STUConfigVarGetEntityCombinedHealth() == 1.0 -> n47, the break) and her 0x0EE3 n49 (#586 ==
// 1.0 -> n47 #61 = #472, the cooldown), Sigma's 0x1B55 n29 (#586 <= 1.0 -> n30 #59 = 1 -> n100 #61 = #472); their owners keep
// them for the ability's whole life (0x0EE3 n45 -> n161 -> n8, 0x1B55 n7 -> n27 -> n64 -> n6: StatePet, no graph makes one
// again) and regrow them (0x1A2A n46 -> n45 -> n50, 0x0EE3 n160 -> n159). Killed, the barrier went with its pet state and its
// owner had none for the rest of the life, with no cooldown (p110_dead2). INFERRED from the data: the server's reader of
// m_evenIfInvincible is not in the client (StateModifyHealth 0x826613B7 (STUStatescriptStateModifyHealth) has no client impl); what it still passes is the share floor
// (Immortality Field 0x1763) and the plain and zero holds.
func (c *Combat) lethalThrough(entity uint32) bool {
	for _, s := range c.unkillable[entity] {
		if s != nil && spentAtOne(s) {
			return false
		}
	}
	return true
}

// lethal reports whether the package is lethal on the entity (Package.Lethal and lethalThrough).
func (c *Combat) lethal(pkg Package, entity uint32) bool {
	return pkg.Lethal && c.lethalThrough(entity)
}

// spentAtOne reports whether a StateUnkillable sets m_immuneToKillVolumes and not m_countAsDeadWhenHitThreshold (spentFloor).
func spentAtOne(s *runtime.State) bool {
	return data.Truthy(data.Obj(s.Field(stuname.M_immuneToKillVolumes))["m_value"]) && !data.Truthy(data.Obj(s.Field(stuname.M_countAsDeadWhenHitThreshold))["m_value"])
}

// heldAtZero says a StateUnkillable that sets m_countAsDeadWhenHitThreshold holds the entity with no health left. The client plays
// the death of a body sent zero at once, so D.Va's mech blew up before its breakdown and eject (KNOWN-GAPS).
// INFERRED from the flag's name; Echo's Duplicate copy (0x1544 n28) sets it too, not checked live.
func (c *Combat) heldAtZero(entity uint32, v *Vitals) bool {
	if !v.NoHealthLeft() || v.Slain || v.HasDied {
		return false
	}
	return slices.ContainsFunc(c.unkillable[entity], func(s *runtime.State) bool {
		return s != nil && data.Truthy(data.Obj(s.Field(stuname.M_countAsDeadWhenHitThreshold))["m_value"])
	})
}

// heldHealth is the health component 51 shows for a body heldAtZero and its graphs read (#253). It is above the client's no-health
// epsilon (2^-23) and above the tolerance of the graphs' compares (expr.Epsilon, 1.19e-5: #253 <= 0 is true up to it), exact as a
// float32 and far below the half point a HUD would round up.
const heldHealth float32 = 0x1p-16

// HeldHealth is the health the graphs of a body heldAtZero read (heldHealth, as its clients are sent); false for any other.
func (c *Combat) HeldHealth(entity uint32) (float64, bool) {
	v := c.vitals[entity]
	return float64(heldHealth), v != nil && c.heldAtZero(entity, v)
}

// spends reports whether the StateUnkillable sets m_immuneToKillVolumes or m_countAsDeadWhenHitThreshold (from main).
func spends(s *runtime.State) bool {
	return data.Truthy(data.Obj(s.Field(stuname.M_immuneToKillVolumes))["m_value"]) || data.Truthy(data.Obj(s.Field(stuname.M_countAsDeadWhenHitThreshold))["m_value"])
}
