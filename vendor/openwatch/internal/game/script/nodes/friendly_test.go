// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// friendlyWorld keeps the bodies whose friendly collisions are off.
type friendlyWorld struct {
	runtime.BaseWorld
	off map[uint32]bool
}

func (w *friendlyWorld) ResolveFriendly(body uint32, on bool) { w.off[body] = !on }

// The arrival 0x0F68 n34 (DATA: m_targetBody GetOwner): its begin turns its body's friendly collision resolution off (
// writes 0 to the mover's +0x14DF) and its end back on.
func TestTheFriendlyCollisionStateTurnsItsBodysResolutionOffWhileOn(t *testing.T) {
	t.Parallel()
	w := &friendlyWorld{off: map[uint32]bool{}}
	c, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateDisableFriendlyCollisionResolution",
		`, "m_targetBody": {"$": "STUConfigVarGetOwner"}`))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !w.off[victim] {
		t.Fatalf("while on, the body's resolution is not off: %v", w.off)
	}
	inst.State(0).End(true)
	if w.off[victim] {
		t.Fatalf("after the end, the body's resolution is still off: %v", w.off)
	}
}
