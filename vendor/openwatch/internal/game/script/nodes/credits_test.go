// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// creditWorld keeps the push credits and the effect links it is told.
type creditWorld struct {
	runtime.BaseWorld
	pushes []nodes.PushRecord
	links  []nodes.EffectLink
	ons    []bool
}

func (w *creditWorld) PushCredit(p nodes.PushRecord) { w.pushes = append(w.pushes, p) }

func (w *creditWorld) EffectLink(l nodes.EffectLink, on bool) {
	w.links, w.ons = append(w.links, l), append(w.ons, on)
}

// Catches: the push credit STUStatescriptActionAddCGLogicCombatEvent (no client code) telling the world nothing, or not following its out plug.
func TestThePushCreditTellsTheWorldWhoPushedWhom(t *testing.T) {
	t.Parallel()
	w := &creditWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionAddCGLogicCombatEvent, `, "m_victimBodyID": `+dynamicVar(20)+`, "m_attackerBodyID": `+dynamicVar(21)+`, "m_outPlug": `+outPlugTo(2)),
		setVarThen(2, 50, 1, -1))
	writeVar(inst, 20, expr.Entity{ID: bystander})
	writeVar(inst, 21, expr.Entity{ID: attacker})
	inst.State(0).Begin(0)
	if len(w.pushes) != 1 || w.pushes[0].Victim != bystander || w.pushes[0].Instigator != attacker || !varIs(inst, 50, 1) {
		t.Fatalf("the world was told %+v; the plug followed %v", w.pushes, varIs(inst, 50, 1))
	}
}

// Catches: the effect link STUStatescriptStateAssist (a plain state in the client) linking nobody, or its link not closed at its end.
func TestTheEffectLinkLinksItsCreditToItsTargetsWhileOn(t *testing.T) {
	t.Parallel()
	w := &creditWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateAssist, `, "m_assister": `+dynamicVar(20)+`, "m_targets": `+dynamicVar(21)+
		`, "m_lingerDelay": `+floatVar(3)+`, "m_assistType": 1`))
	writeVar(inst, 20, expr.Entity{ID: attacker})
	writeVar(inst, 21, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	inst.State(0).End(true)
	if len(w.links) != 2 || !w.ons[0] || w.ons[1] || w.links[0].Credit != attacker || w.links[0].Target != bystander ||
		w.links[0].Kind != 1 || w.links[0].Seconds != 3 {
		t.Fatalf("the world was told %+v, %v", w.links, w.ons)
	}
}
