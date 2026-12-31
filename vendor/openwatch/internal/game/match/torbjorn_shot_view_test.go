// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches: Torbjörn's turret that fires on the server (lv6 madeShots) but whose shots never reach a client (live w59 "does
// not fire at enemies"). Its volley 1689 n3 is ShotsOnly (no projectileLifetime: projectiles.Sync 2), so no projectile entity
// carries it: the only thing that draws it on a client is the shot record in the turret entity's own ch2 (
// form 2), naming the turret's 1689 instance on that client. Torbjörn's client must get such records once the turret fires.
func TestTorbjornsTurretShotsReachHisClientAsShotRecords(t *testing.T) {
	t.Parallel()
	var turret uint32
	var inst, records, onBody, held int
	var server int
	torbBuildView(t, 6, func(at float64, e *entities.Entity, c *clientview.Client, sent []*world.EntityUpdate, ticks []int) {
		if e != nil {
			turret, inst = e.ID, c.Instance(e.ID, 0x1689)
			for _, i := range e.Component().Instances() {
				if i.Graph.Index == 0x1689 {
					server = i.ID
				}
			}
		}
		records, onBody, held = 0, 0, 0
		for i, u := range sent {
			if u.Ch2 != nil && turret != 0 && u.Entity == turret {
				records++
				// the client starts a record's shot only while it holds the volley of its key (entity, instance, state, counter
				// byte; key, replay via). n3 begins and ends in the tick it fires, so without the hold
				// (entities.Entity.HoldVolleys, observers' volleyHeld) it reaches the client only as an off StEC state, and the
				// client's state is off as each record arrives.
				if onAt(c.Edges(turret, 0x1689, 1), ticks[i]) {
					held++
				}
			} else if u.Ch2 != nil {
				onBody++
			}
		}
	})
	if turret == 0 || inst == 0 {
		t.Fatalf("no turret (%d) or no 1689 instance on Torbjörn's client (%d)", turret, inst)
	}
	t.Logf("turret %X inst %d records %d other ch2 %d", turret, inst, records, onBody)
	if server != inst {
		t.Fatalf("the record names the server's 1689 instance %d, Torbjörn's client holds it as %d", server, inst)
	}
	t.Logf("records that reached the client while it held 1689 s1 (n3 volley) on: %d", held)
	if records == 0 {
		t.Fatalf("Torbjörn's client got no shot record on his turret %X in 6 s of fire (%d ch2 updates on other entities)", turret, onBody)
	}
	if held == 0 {
		t.Fatalf("no shot record reached Torbjörn's client while it held the turret's volley 1689 s1 on: the client drops them")
	}
}

// onAt reports whether a state is on at the client after the chunks of tick: its last change at or before the tick turned it on.
func onAt(edges []clientview.Edge, tick int) bool {
	on := false
	for _, e := range edges {
		if e.Tick > tick {
			break
		}
		on = e.On
	}
	return on
}
