// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestABodyRespawnOwnsItsTargetsAndDrainsOnce(t *testing.T) {
	m := &Match{}
	targets := []uint32{7, 9}
	m.queueBodyRespawn(nodes.RespawnRequest{Targets: targets, InPlace: true})
	targets[0] = 99
	if got := m.bodyRespawns[0].Targets[0]; got != 7 {
		t.Fatalf("the queued target changed to %d after its caller reused the list", got)
	}
	m.applyBodyRespawns() // gone targets are ignored, then forgotten
	if len(m.bodyRespawns) != 0 {
		t.Fatal("the old body's respawn request survived the update")
	}
	m.applyBodyRespawns()
}

func TestAnInPlaceRespawnRetainsOnlyDeclaredGraphState(t *testing.T) {
	m := syntheticArchivesMatch(t)
	m.waves.host.RespawnVars = []archives.InstanceVar{{Graph: 101, ID: 688}}
	old := m.mode.Comp
	old.Running(101).Write(expr.VarRef{Scope: expr.InstanceScope, ID: 688}, true, 5.5)
	old.Running(101).Write(expr.VarRef{Scope: expr.InstanceScope, ID: 900}, true, 42)
	p := &Player{bodyScript: &driver.BodyScript{Comp: old}}
	kept := m.retainRevivedState(p)
	fresh := syntheticArchivesMatch(t).mode.Comp
	p.bodyScript = &driver.BodyScript{Comp: fresh}
	restoreBodyState(p, kept)
	got := fresh.Running(101).FindVar(expr.InstanceScope, 688, false)
	if got == nil || expr.ToFloat(got.Value(), 0) != 5.5 {
		t.Fatalf("the replacement body lost declared graph state: %v", got)
	}
	if v := fresh.Running(101).FindVar(expr.InstanceScope, 900, false); v != nil {
		t.Fatal("the replacement body inherited unrelated ability state")
	}
}
