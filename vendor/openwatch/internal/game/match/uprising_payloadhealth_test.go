// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// The payload (0xD57's map object, definition 0x17B4) begins its HealthPool (0xD57 n27, 10000) from its entry, before any
// client holds it: the create a client is sent carries that pool in component 51 (objectCreate, HealthComponent), so its
// health bar starts full and no later update has to bring it (the owner's finding: the payload had 0 health from the start).
func TestTheUprisingPayloadsCreateCarriesItsFullHealth(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	box := a.boxes[players[0]]
	for waited := 0.0; a.uprisingPayload() == nil || !players[0].seen.has(a.uprisingPayload().Entity()); waited += 0.5 {
		if waited > 60 {
			t.Fatal("the client holds no payload 60 s in")
		}
		a.run(0.5)
	}
	payload := a.uprisingPayload()
	pools, known := payload.Pools()
	if !known || pools.Now[0] != 10000 || pools.Most[0] != 10000 {
		t.Fatalf("the payload's pools %+v (known %v), want 10000 of 10000", pools, known)
	}
	var create *world.EntityUpdate
	for _, update := range box.entities {
		if update.Entity == payload.Entity() && update.Op != world.OpUpdate {
			create = update
			break
		}
	}
	if create == nil {
		t.Fatal("the client was sent no create of the payload")
	}
	record, err := create.Build(0)
	if err != nil || !slices.Contains(record.Declared, 51) {
		t.Fatalf("the payload's create declares %v (%v), want component 51", record.Declared, err)
	}
	component, _ := payload.HealthComponent()
	part, _ := component.Values[world.HealthPool*world.PoolsPerKind].([]byte)
	if !bytes.Equal(part, world.Pool(1, world.HealthPool, 10000, 10000)) {
		t.Fatalf("the payload's health part % x, want 10000 of 10000", part)
	}
}
