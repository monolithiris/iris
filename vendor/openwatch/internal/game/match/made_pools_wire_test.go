// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/binary"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// sentPart is a component 51 part as the client reads it (world.Pool): its id, maximum, amount and kind.
type sentPart struct {
	id        uint32
	most, now float32
	kind      uint32
}

// sentParts are a component's 51 parts by field (kind*world.PoolsPerKind + slot).
func sentParts(fields map[int]any) map[int]sentPart {
	out := map[int]sentPart{}
	for k, v := range fields {
		raw, ok := v.([]byte)
		if !ok || k >= 3*world.PoolsPerKind {
			continue
		}
		out[k] = sentPart{binary.LittleEndian.Uint32(raw[0:]), math.Float32frombits(binary.LittleEndian.Uint32(raw[4:])),
			math.Float32frombits(binary.LittleEndian.Uint32(raw[8:])), binary.LittleEndian.Uint32(raw[12:])}
	}
	return out
}

// Catches (the owner's L5, Storm Rising: units with a name and no health bar, or a wrong one): what the client is sent of a
// made unit's pools. The unit's create carries every pool its HealthPool states give (0x0E62's and 0x143A's, DATA: the
// Trooper's health alone, the Enforcer's health and shields), each kind's base pool in its slot 0 numbered shields, armour,
// health; the client reads a create's components with the update's reader (net_ch4_read_create, CODE, calls
// ), so its bar is whole from the first frame. The first hit's update sets only the part it took, and the
// client keeps the others: its bar reads as the server's after it. A made body with armour: entities, the armour's own test.
func TestAMadeUnitsPoolsReachItsClientAtTheCreateAndAfterAHit(t *testing.T) {
	for _, c := range []struct {
		name            string
		hero            uint64
		health, shields float64
	}{
		{"Trooper", guidname.HeroTrooper, 200, 0},
		{"Enforcer", guidname.HeroEnforcer, 250, 100},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, players := stormBench(t, stormStoryNormal, 1, false)
			p := players[0]
			view := viewOf(t, a, p)
			a.stormToPlay(players)
			at := p.feet()
			u := a.stormMake(c.hero, [3]float64{at[0] + 8, at[1], at[2]}, at)
			if u == nil {
				t.Fatalf("no %s in the active ecology", c.name)
			}
			box := a.boxes[p]
			from := len(box.entities)
			liveAcked(a, 1, p)
			v := a.m.combat.Vitals(u.ID)
			if v == nil || v.Most != [3]float64{c.health, 0, c.shields} {
				t.Fatalf("the server's pools are %+v, want the data's %v health and %v shields", v, c.health, c.shields)
			}
			var create map[int]sentPart
			for _, s := range box.entities[from:] {
				if s.Entity == u.ID && s.Op == world.OpCreate && box.records[s] != nil {
					got, err := servertest.ReadCreate(box.records[s])
					if err != nil {
						t.Fatal(err)
					}
					create = sentParts(got.Components[51])
				}
			}
			want := map[int]sentPart{}
			id := uint32(1)
			if c.shields > 0 {
				want[world.ShieldsPool*world.PoolsPerKind] = sentPart{id, float32(c.shields), float32(c.shields), world.ShieldsPool}
				id++
			}
			want[world.HealthPool*world.PoolsPerKind] = sentPart{id, float32(c.health), float32(c.health), world.HealthPool}
			if len(create) != len(want) {
				t.Fatalf("the create's component 51 holds %+v, want %+v", create, want)
			}
			for k, part := range want {
				if create[k] != part {
					t.Errorf("the create's part %d is %+v, want %+v", k, create[k], part)
				}
			}
			if now, most, known := view.Health(u.ID); !known || now != c.health+c.shields || most != c.health+c.shields {
				t.Errorf("before any hit the client's bar reads %v of %v (known %v), want %v whole", now, most, known, c.health+c.shields)
			}
			from = len(box.entities)
			if !a.m.scriptHealth(u.ID, -10) {
				t.Fatal("the unit was not hurt")
			}
			liveAcked(a, 0.2, p)
			hit := world.HealthPool
			if c.shields > 0 {
				hit = world.ShieldsPool
			}
			var updates int
			for _, s := range box.entities[from:] {
				if s.Entity != u.ID || s.Op != world.OpUpdate || box.records[s] == nil {
					continue
				}
				got, err := servertest.ReadUpdate(box.records[s])
				if err != nil || !got.Has(51) {
					continue
				}
				updates++
				for k := range sentParts(got[51]) {
					if k != hit*world.PoolsPerKind {
						t.Errorf("the hit's update sets part %d, want the kind it took (%d) alone", k, hit*world.PoolsPerKind)
					}
				}
			}
			if updates == 0 {
				t.Fatal("the hit sent no update of component 51")
			}
			if now, most, _ := view.Health(u.ID); now != v.Total() || most != v.MostTotal() {
				t.Errorf("after the hit the client's bar reads %v of %v, the server's %v of %v", now, most, v.Total(), v.MostTotal())
			}
		})
	}
}
