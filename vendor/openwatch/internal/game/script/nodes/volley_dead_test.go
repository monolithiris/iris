// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// TestAVolleyThatFiresWhileDeadReportsShotsOfADeadOwner: m_allowShotsWhileDead (copied by the builder to the volley record's
// +0x123; the firing tick skips the owner check when it is set) keeps a dead owner's volley firing; without it the
// dead owner's volley reports nothing. Fails while the field is not read (the dead owner's flagged volley reports no shot).
func TestAVolleyThatFiresWhileDeadReportsShotsOfADeadOwner(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		flag  string
		shots bool
	}{
		{"fires while dead", `, "m_allowShotsWhileDead": ` + boolVar(1), true},
		{"plain", ``, false},
	} {
		volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(3)+
			`, "m_numShotsPerSecond": `+floatVar(10)+c.flag)
		comp, inst := rigOn(t, nil, []int{0}, volley)
		comp.OwnerDead = true
		inst.State(0).Begin(0)
		w, ok := inst.State(0).H.(*nodes.WeaponVolley)
		if !ok {
			t.Fatalf("%s: state 0 is %T, not a volley", c.name, inst.State(0).H)
		}
		w.Report(1000)
		if got := len(comp.Shots) > 0; got != c.shots {
			t.Errorf("%s: dead owner's volley reported %d shots, want shots=%v", c.name, len(comp.Shots), c.shots)
		}
	}
}

// TestTheFireWhileDeadFlagIsOnJunkratsTotalMayhem: the install sets m_allowShotsWhileDead on Total Mayhem's volley (graph 0x22A) and not
// on Tracer's Pulse Pistols (graph 0x16).
func TestTheFireWhileDeadFlagIsOnJunkratsTotalMayhem(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	flagged := func(index int) bool {
		g := store.Graph(index)
		if g == nil {
			t.Fatalf("no graph 0x%X", index)
		}
		for _, n := range g.Nodes {
			if n.Class == "STUStatescriptStateWeaponVolley" && n.Field(stuname.M_allowShotsWhileDead) != nil {
				return true
			}
		}
		return false
	}
	if !flagged(0x22A) {
		t.Errorf("graph 0x22A has no volley with " + stuname.M_allowShotsWhileDead)
	}
	if flagged(0x16) {
		t.Errorf("graph 0x16 has a volley with " + stuname.M_allowShotsWhileDead)
	}
}
