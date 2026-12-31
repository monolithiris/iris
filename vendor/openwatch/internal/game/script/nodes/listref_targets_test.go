// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// dirSentWorld is a sentWorld that knows its entities (runtime.Directory), as a match's world does: SendGameMessage sends to
// every entity of its targets only there.
type dirSentWorld struct {
	sentWorld
	to []uint32
}

func (w *dirSentWorld) Tagged(uint64) []uint32                { return nil }
func (w *dirSentWorld) TagsOf(uint32) (map[uint64]bool, bool) { return nil, false }
func (w *dirSentWorld) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	w.to = append(w.to, target)
}

// Catches: SendGameMessage reading its targets as a value (slot 4: the first item of a list) instead of whole. The client's
// execute walks the targets with the list iterator // (vq33), so a variable that holds two
// other entities gets the message to both.
func TestSendGameMessageWalksEveryTargetOfAList(t *testing.T) {
	t.Parallel()
	w := &dirSentWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, "STUStatescriptActionSendGameMessage", `, "m_gameMessage": `+messageCfg(0x0C4F)+`, "m_targets": `+dynamicVar(20)))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}, expr.Entity{ID: attacker}})
	inst.State(0).Begin(0)
	if len(w.to) != 2 || w.to[0] != bystander || w.to[1] != attacker {
		t.Fatalf("message went to %08X, want %08X and %08X", w.to, bystander, attacker)
	}
}
