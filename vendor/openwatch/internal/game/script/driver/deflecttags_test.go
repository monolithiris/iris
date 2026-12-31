// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
)

// Catches: a deflection that leaves the Deflect state's tag list m_out_ProjectileTargetTags (#10581) unset. Stock slot 18 fills
// that array var (+0x140) with the deflected projectile's tags; D.Va's matrix 0x2CC n91 tests it for 0x0D60000000000412
// and, holding it, sets #13800 (n90).
func TestADeflectionHandsTheProjectilesTagsToTheGraph(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	for _, c := range []struct {
		tag  uint64
		want bool
	}{{guidname.TagHeavyProjectile, true}, {guidname.TagUndeflectable, false}} {
		b := f.body(t, guidname.HeroSoldier76, entityID, start, func(cfg *driver.Config) { cfg.Initial = []int{0x2CC} })
		var found bool
		for _, inst := range b.Comp.Instances() {
			if inst.Graph.Index != 0x2CC {
				continue
			}
			found = true
			deflect := inst.State(3)
			if deflect == nil {
				t.Fatal("0x2CC has no state 3")
			}
			if _, ok := deflect.H.(*nodes.Deflect); !ok {
				t.Fatalf("0x2CC state 3 is %T, want the Deflect state", deflect.H)
			}
			deflect.Begin(start)
			b.Deflected(10, entityID+1, []uint64{0x0D60000000000001, c.tag})
			set := false // n90 makes #13800 (to #13805, which nothing set: its value stays null)
			for _, v := range inst.Vars() {
				set = set || v.ID == 13800
			}
			if set != c.want {
				t.Errorf("tag %016X: n91 took the tagged branch (n90 set #13800) = %v, want %v", c.tag, set, c.want)
			}
		}
		if !found {
			t.Fatal("no instance of 0x2CC")
		}
	}
}

// Catches: a Deflect state whose boxes do not carry its cone m_maxIncomingAngleInDegrees: Genji's
// Deflect 0x3A3 n18 (state 10) takes from 90 degrees, D.Va's matrix 0x2CC n9 (state 3) from 180; both cast for sight first
// (m_lineOfSightFilter, filter asset 0x0690000000000002).
func TestADeflectStatesBoxesCarryItsCone(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	for _, c := range []struct {
		graph, state int
		want         float64
	}{{0x3A3, 10, 90}, {0x2CC, 3, 180}} {
		b := f.body(t, guidname.HeroSoldier76, entityID, start, func(cfg *driver.Config) { cfg.Initial = []int{c.graph} })
		found := false
		for _, inst := range b.Comp.Instances() {
			if inst.Graph.Index != c.graph {
				continue
			}
			st := inst.State(c.state)
			if st == nil {
				t.Fatalf("%X has no state %d", c.graph, c.state)
			}
			d, ok := st.H.(*nodes.Deflect)
			if !ok {
				t.Fatalf("%X state %d is %T, want the Deflect state", c.graph, c.state, st.H)
			}
			st.Begin(start)
			boxes := d.Boxes()
			found = len(boxes) > 0
			for _, box := range boxes {
				if box.Cone != c.want {
					t.Errorf("%X: box cone %v, want %v", c.graph, box.Cone, c.want)
				}
				if !box.Sight || box.SightFilter != guidname.FilterDefaultShot { // m_lineOfSightFilter, stock commit check
					t.Errorf("%X: box sight %v filter %#x, want the cast with 0x0690000000000002", c.graph, box.Sight, box.SightFilter)
				}
			}
		}
		if !found {
			t.Fatalf("%X: no Deflect boxes", c.graph)
		}
	}
}
