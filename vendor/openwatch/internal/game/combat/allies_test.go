// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a shot meeting an ally it has nothing for, an ally its relation bytes do not reach, or an enemy when its impact
// reaches none (a thrown or placed thing, m_modifyHealthEnemies 0).
func TestAShotMeetsTheBodiesItsRelationBytesReach(t *testing.T) {
	t.Parallel()
	dart := &HitDef{Package: Package{Aura: 0x27B}, Reach: Reach{Enemies: true, Allies: true}}
	plain := &HitDef{Reach: Reach{Enemies: true, Allies: true}}
	thrown := &HitDef{Reach: Reach{}}
	for _, c := range []struct {
		name      string
		hit       *HitDef
		ally, met bool
	}{
		{"a dart on an ally", dart, true, true},
		{"a dart on an enemy", dart, false, true},
		{"a shot with no aura on an ally", plain, true, false},
		{"a thrown thing on an enemy", thrown, false, false},
		{"a healing with no aura on an ally", &HitDef{Amount: 3.5, Package: Package{Healing: true}, Reach: Reach{Allies: true}}, true, true},
		{"a hit that reaches no ally", &HitDef{Package: Package{Aura: 1}, Reach: Reach{Enemies: true}}, true, false},
	} {
		got := c.hit.Reach.Enemies
		if c.ally {
			got = shotMeetsAllies(c.hit)
		}
		if got != c.met {
			t.Errorf("%s: met %v, want %v", c.name, got, c.met)
		}
	}
}

// Catches: a projectile meeting allies by whether it has something for them (an aura or a healing on its impact or its
// explosion), where the client's sweep meets them by the impact's contact bytes (Contact.MeetsAllies: m_collideWithAllies or
// m_collideWithSelf). Over every projectile volley of the install those are the Biotic Rifle 0B94 n7 and n88, the Biotic Grenade
// 0B97 n1, 0B9E n4, Moira's spray 0F76 n19, 10E4 n20 and n21 (m_collideWithSelf) and 1932 n58; every other volley passes allies.
func TestTheProjectilesThatMeetAnAllyAreTheOnesThatCollideWithAllies(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	var met []string
	for i := range 0x4000 {
		g := graphs.Graph(i)
		if g == nil {
			continue
		}
		var inst *runtime.Instance
		for _, node := range g.Nodes {
			if node == nil || node.Field("m_projectileEntity") == nil {
				continue
			}
			if inst == nil {
				var err error
				if inst, err = c.Create(g, runtime.NoID, nil, -1, nil, false); err != nil {
					break
				}
			}
			state := inst.NodeState(node)
			if projectileMeetsAllies(NewHitDef(state, node.Field(stuname.M_projectileImpact))) {
				met = append(met, fmt.Sprintf("%04X n%d", i, node.Pos))
			}
		}
	}
	slices.Sort(met)
	if want := []string{"0B94 n7", "0B94 n88", "0B97 n1", "0B9E n4", "0F76 n19", "10E4 n20", "10E4 n21", "1932 n58"}; !slices.Equal(met, want) {
		t.Fatalf("volleys that meet an ally: %v, want %v", met, want)
	}
}
