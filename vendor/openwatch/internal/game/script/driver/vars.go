// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Entity variables no graph of the body writes: the server's own code sets them.
const (
	weaponSlots    = 29
	ownerHealth    = 253
	hudHealth      = 1732
	hudMaxHealth   = 1737
	ownerMaxHealth = 1762
	ultimateCost   = 338
	ultimateCharg  = 342
)

// The combat factors of an entity with health (component 0x33): its damage dealt, damage taken, healing dealt and healing
// taken, the kinds of STUStatescriptStateCombatModFilter (m_combatMod 0x0D80000000000317..0x31A, combat.DamageDealt on).
// CODE 0xBE8E10: at the statescript component's first update (latch +0xCC) the client writes each of the four keys as an
// entity variable of 1.0 (0xBE9550, scope 0, value 0x3F800000) when the entity has component 0x33 (0x182C470); no other code
// and no graph writes them. A graph reads one through another entity: the bot AI's 0x0C6F n31 (STUStatescriptStateTargetSelectorProperty, the gate
// "param(92).id(794) == 0.0"), true for an unset variable and false for 1.0. The client holds its own, so none is sent.
const healthFactorFirst, healthFactors = 0x317, 4

// SeedHealthFactors writes the four combat factors of an entity with health as the client's first component update does.
func SeedHealthFactors(c *runtime.Component) {
	for id := healthFactorFirst; id < healthFactorFirst+healthFactors; id++ {
		c.EntityVar(id, true).SetBase(expr.F32(1))
	}
}

// isHealthFactor says whether an entity variable is one of the four combat factors (SeedHealthFactors).
func isHealthFactor(id int) bool {
	return id >= healthFactorFirst && id < healthFactorFirst+healthFactors
}

// Entity variables the client's own mover writes (no graph does), read by the graphs of the climbing heroes (unverified
// readings, from how the graph uses them):
//
//	1204 = touching a wall (the climb's mods and the wall animation hang on it);
//	417  = in the air: it arms the double jump (Switch st2 -> Wait 0.1 s -> the jump button's press -> !#1843 ->
//	       #1843 = True, the effect Effect(300000000001748) at his feet, the directional animation st46), and landing
//	       without wall contact resets #1843;
//	474  = holding a ledge: the ledge animation (state 19) wants 0.3 s of it, and the ledge class while it is on
//	       fires the dust).
//
// TrackMovement writes 417, 545 and 1204 on both sides (nodes/movement.go reads Command.Movement by the client's rule). The owner
// frames carry them all the same: a correction takes the client's own writes away, and it does not make them again while the
// movement word stays the same (recorded match 8953727277566440429: 55 of 114 writes of 545 were cleared in the end, none once
// they were sent). 474 is TrackMovement's too: the mover's ledge block is in a grab. A jump press while 1204, 474 or 417 is set also starts the
// ledge class's state STUStatescriptStateLedgeClimb (state 5 of graph 0x157). It is sent like any state: the client hangs its ledge controller
// only while the state is on, and its finder runs only then (live 2026-11-19, Hanzo and Genji climbs and double jumps).
const (
	WallContact = 1204 // 0x4B4 on_wall: the climb block's status 2 to 5
	InAir       = 417  // 0x1A1 in_air: the flags' 0x80000C
	OnGround    = 545  // 0x221 on_ground: none of them (a climbing hero's graph re-arms the climb on it)
	Ledge       = 474  // 0x1DA on_ledge: the ledge block's status 1
)

// weaponSlotArray is #29 for a definition's weapon list: max(slot)+1 booleans, true at the slots that hold a weapon script;
// nil when none does (the client's engine.rs seed writes nothing then).
func weaponSlotArray(weapons []int) expr.Array {
	highest := -1
	for slot, w := range weapons {
		if w != graph.NoGraph {
			highest = slot
		}
	}
	if highest < 0 {
		return nil
	}
	slots := make(expr.Array, highest+1)
	for slot := range slots {
		slots[slot] = weapons[slot] != graph.NoGraph
	}
	return slots
}
