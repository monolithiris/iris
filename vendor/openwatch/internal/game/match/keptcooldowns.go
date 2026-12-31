// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// keptCooldown is the cooldown an ability of a body still has when the body is made again: its graph and node, and the seconds left.
type keptCooldown struct {
	graph, node int
	left        float64
}

// keptCooldowns is the cooldown left of each ability of the player's body that its next body keeps: on a resurrection (rez) each
// Ability whose m_cooldownZeroedOnRez is false, on any other respawn each whose m_cooldownZeroedOnNonRezRespawn is false. DATA: all
// 1233 Ability nodes hold m_cooldownZeroedOnRez 0 and m_cooldownZeroedOnDeath 0; m_cooldownZeroedOnNonRezRespawn is 0 in 45 (in
// the server's graphs 0xCA n56, Mercy's Resurrect, 0x23B n3, 0x14E4 n58, 0x1B55 n164, 0x2ECF n48) and 1 in the rest. Neither
// build's client reads the three, so the rule is the
// retail server's, read from the names. A new body began every cooldown at 0, so a resurrected hero had every ability ready.
// A dead body's abilities keep updating (only their start and keep refuse: nodes.Ability canStart, keep), so what is left is
// what fell during the death. HYPOTHESIS that the cooldown falls while the hero is dead; what would refute it: a retail rez
// that gives back the cooldown left at the death. The callers keep them only for a dead pawn made again as the same hero.
func keptCooldowns(p *Player, rez bool) []keptCooldown {
	if p.bodyScript == nil {
		return nil
	}
	field := "m_cooldownZeroedOnNonRezRespawn"
	if rez {
		field = "m_cooldownZeroedOnRez"
	}
	var kept []keptCooldown
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph == nil || inst.Stopped || inst.Scope {
			continue // restoreCooldowns finds the new body's instance by Running, which skips these
		}
		for _, st := range inst.States() {
			a, ok := st.H.(*nodes.Ability)
			if !ok || st.Node == nil {
				continue
			}
			if cfg := st.Field(field); cfg == nil || expr.Truthy(st.Evaluate(cfg, false)) {
				continue // zeroed: the new body's cooldown begins at 0, as before
			}
			if left := a.CooldownLeft(); left > 0 {
				kept = append(kept, keptCooldown{graph: inst.Graph.Index, node: st.Node.Pos, left: left})
			}
		}
	}
	return kept
}

// restoreCooldowns writes each kept cooldown into the cooldown variable of the same ability of the player's new body, as Set
// Ability Cooldown writes it (nodes showAbilityState: a queued write, from which the Ability restarts its cooldown).
func restoreCooldowns(p *Player, kept []keptCooldown) {
	if p.bodyScript == nil {
		return
	}
	for _, k := range kept {
		inst := p.bodyScript.Comp.Running(k.graph)
		if inst == nil {
			continue
		}
		for _, st := range inst.States() {
			if _, ok := st.H.(*nodes.Ability); !ok || st.Node == nil || st.Node.Pos != k.node {
				continue
			}
			if target, ok := expr.Lvalue(st.Field("m_out_CooldownVar")); ok {
				inst.WriteQueued(target, true, expr.F32(k.left))
			}
		}
	}
}
