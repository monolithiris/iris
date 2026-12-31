// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/runtime"
)

// perTargetRig is a per-target state (node 0) over the instance's own entity whose plug (section 5) begins node 1 of the given
// class in the child, and whose m_allDonePlug aborts itself, as the pet power graph 0x2FBE n106 / n117 does.
func perTargetRig(t *testing.T, childClass string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	section := `{"$": "STUStatescriptOutputPlug", "links": [[1, "m_beginPlug"]], "m_proxyUniqueID": 5}`
	abort := `{"$": "STUStatescriptOutputPlug", "links": [[0, "m_abortPlug"]]}`
	return rigOn(t, &runtime.BaseWorld{}, []int{0, 1},
		node(0, 0, "STUStatescriptStateForEachTarget", fmt.Sprintf(`, "m_targets": {"$": "STUConfigVarGetOwner"}, "m_doByProxyPlug": %s, "m_allDonePlug": %s`, section, abort)),
		node(1, 1, childClass, `, "m_proxyUniqueID": 5`))
}

// Catches: the stage state STUStatescriptStateProxyDone running as a plain state, so its per-target holder never hears that its child reached
// the stage. Stock: the stage's begin calls each holder's with true; once every entry's child is at its stage
// the per-target state posts event 1, which its update follows (m_allDonePlug): in 0x2FBE that aborts n106.
func TestTheStageEndsItsPerTargetHolderOnceEveryChildReachesIt(t *testing.T) {
	t.Parallel()
	c, inst := perTargetRig(t, "STUStatescriptStateProxyDone")
	inst.State(0).Begin(0)
	if !inst.State(0).Active {
		t.Fatal("the per-target state did not begin")
	}
	c.RunFrame(1, nil)
	if inst.State(0).Active {
		t.Error("every child is at its stage, but the per-target state did not follow m_allDonePlug (its abort)")
	}

	c, inst = perTargetRig(t, "STUStatescriptState")
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(0).Active {
		t.Error("a child without a stage ended the per-target state")
	}
}
