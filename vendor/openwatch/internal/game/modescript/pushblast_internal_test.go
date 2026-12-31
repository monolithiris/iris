// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Catches: the mode entity's world dropping its server-only push and blast states (Retribution's breach, 0x105C n189 and
// n190): the package's push and the PhysicsExplosion's blast reach the host's Config.Push and Config.Blasts, and a world with
// no host's blasts says it took none (the state then warns that it breaks no prop).
func TestTheModesWorldHandsItsPushesAndBlastsToTheHost(t *testing.T) {
	var pushed []uint32
	var blasts []nodes.Explosion
	w := &World{dir: &directory{
		push:  func(_ *runtime.State, _ data.Object, target uint32) { pushed = append(pushed, target) },
		blast: func(e nodes.Explosion) { blasts = append(blasts, e) },
	}}
	w.PushPackage(nil, data.Object{}, 0xA0000101)
	if !w.Explode(nodes.Explosion{Radius: 20, Strength: 120, Level: 3}) {
		t.Fatal("a world with the host's blasts did not take the blast")
	}
	if len(pushed) != 1 || pushed[0] != 0xA0000101 || len(blasts) != 1 || blasts[0].Radius != 20 {
		t.Fatalf("pushed %v, blasts %v", pushed, blasts)
	}
	if (&World{dir: &directory{}}).Explode(nodes.Explosion{}) {
		t.Fatal("a world without the host's blasts took a blast")
	}
}
