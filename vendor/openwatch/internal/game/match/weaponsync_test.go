// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// The weapon variables the owner's HUD and first-person gun read (the client's docs/WEAPON_HUD_INVENTORY.md): the clip
// AmmoInClip 0x35 and its size AmmoClipMax 0xC6 of the weapon graph's instance, the weapon's slot 0x1C of the same instance
// and the owner's current weapon 0x1F of the entity.
const (
	ammoInClip   = 0x35
	ammoClipMax  = 0xC6
	weaponSlotID = 0x1C
	weaponNow    = 0x1F
)

// Catches: a weapon graph's synced variable the owner's client never gets, which is what left a HUD or a gun reading its own
// unset copy (the client had a fallback for the clip). The frames carry every instance variable the graph's m_syncVars
// names at the instance scope (graph.PresenceVars) that holds a value and is not on its m_serverOnlyVars list, whichever the
// variable is; so the test goes through every playable hero's weapon graphs and compares each such variable with what the
// owner's client was sent, then checks the four the HUD reads for each weapon that has a clip.
func TestEveryWeaponVariableTheGraphSyncsReachesTheOwnersClient(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	heroes, clips := 0, 0
	for _, h := range deps.Spawnable.All() {
		if h.NPC {
			continue
		}
		s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Bots = &bots.Table{} }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "Alpha", 0)
		s.order = append(s.order, p)
		view := viewOf(t, s.a, p)
		s.a.spawn(p)
		s.a.pick(p, h.GUID)
		ackedDrive(s, p)(1.5, nil)
		heroes++
		body := deps.Graphs.Bodies()[p.bodyGUID()]
		for _, inst := range p.bodyScript.Comp.Instances() {
			isWeapon := false
			for _, w := range body.Weapons {
				isWeapon = isWeapon || (w != graph.NoGraph && w == inst.Graph.Index)
			}
			if !isWeapon || view.Instance(p.body, inst.Graph.Index) == 0 {
				continue
			}
			sent := 0
			for _, sv := range inst.Graph.PresenceVars() {
				v := inst.FindVar(expr.InstanceScope, sv.Var, false)
				if v == nil || v.Value() == nil || len(v.Links) > 0 || driver.OwnerBound(inst, v) || p.bodyScript.ServerOnlyIn(inst.Graph, sv.Var) {
					continue
				}
				got := view.Var(p.body, inst.Graph.Index, sv.Var)
				if fmt.Sprint(got) != fmt.Sprint(v.Value()) {
					t.Errorf("%s: weapon graph %X variable %#x is %v on the server and %v on the owner's client", h.Name, inst.Graph.Index, sv.Var, v.Value(), got)
				}
				sent++
			}
			if sent == 0 {
				t.Errorf("%s: weapon graph %X sends the owner no variable", h.Name, inst.Graph.Index)
			}
			if _, has := inst.Graph.PresenceBit(ammoInClip); !has {
				continue // a weapon with no clip (a hammer, a staff)
			}
			clips++
			for _, id := range []int{ammoInClip, ammoClipMax, weaponSlotID} {
				if view.Var(p.body, inst.Graph.Index, id) == nil {
					t.Errorf("%s: the owner's client has no #%#x of weapon graph %X", h.Name, id, inst.Graph.Index)
				}
			}
			if view.Var(p.body, 0, weaponNow) == nil {
				t.Errorf("%s: the owner's client has no current weapon #%#x", h.Name, weaponNow)
			}
		}
	}
	if heroes < 20 || clips < 20 {
		t.Fatalf("only %d heroes and %d weapons with a clip were checked", heroes, clips)
	}
}
