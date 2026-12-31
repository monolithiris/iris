// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// Catches: the ledger actions (no client code) recording nothing, or not following their plug: a points action records its
// amount for its target by its instigator, and a Play of the Game score one entry for each of its targets with its category.
func TestTheLedgerActionsRecordForTheirTargets(t *testing.T) {
	t.Parallel()
	w := &orderWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionAIFabricateDPSDamageEvent, `, "m_damage": `+intVar(40)+`, "m_target": `+dynamicVar(20)+`, "m_instigator": `+dynamicVar(21)+
			`, "m_outPlug": `+outPlugTo(2)),
		actionNode(2, stuname.STUStatescriptActionScorePOTG, `, "m_potgData": {"$": "PlayOfTheGameData", "m_playOfTheGame": "0x0830000000000003", "m_operation": 0, `+
			`"m_targets": `+dynamicVar(22)+`, "m_value": `+intVar(7)+`}, "m_outPlug": `+outPlugTo(3)),
		setVarThen(3, 50, 1, -1))
	writeVar(inst, 20, expr.Entity{ID: bystander})
	writeVar(inst, 21, expr.Entity{ID: attacker})
	writeVar(inst, 22, expr.Array{expr.Entity{ID: bystander}, expr.Entity{ID: attacker}})
	inst.State(0).Begin(0)
	if len(w.orders) != 2 || !varIs(inst, 50, 1) {
		t.Fatalf("the engine was given %+v; the plug followed %v", w.orders, varIs(inst, 50, 1))
	}
	if p := w.orders[0].Ledger; len(p) != 1 || p[0].Kind != nodes.LedgerPoints || p[0].Target != bystander || p[0].Instigator != attacker ||
		p[0].Amount != 40 {
		t.Errorf("the points action recorded %+v", p)
	}
	if s := w.orders[1].Ledger; len(s) != 2 || s[0].Kind != nodes.LedgerPOTG || s[0].Key != guidname.PotgResurrection || s[0].Amount != 7 ||
		s[0].Target != bystander || s[1].Target != attacker {
		t.Errorf("the Play of the Game score recorded %+v", s)
	}
}
