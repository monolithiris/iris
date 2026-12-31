// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// scanServerMovesNow is ServerMovesNow as it was, going through every state of every instance: the reference for the skip of the graphs
// that hold no such class.
func scanServerMovesNow(b *driver.BodyScript) bool {
	moves := b.Comp.Names().ServerMoveClasses()
	held := b.Comp.Names().ServerPositionClasses()
	for _, inst := range b.Comp.Instances() {
		for _, st := range inst.States() {
			if st.Active && st.Node != nil && (st.Node.ServerOnly && moves[st.Node.Class] || held[st.Node.Class]) {
				return true
			}
		}
	}
	return false
}

// Whatever single state of the body is on, on the graph with the server-moved and held states and on a whole hero's graphs, the answer is
// the one going through every state gives.
func TestServerMovesNowAnswersAsGoingThroughEveryStateDid(t *testing.T) {
	t.Parallel()
	check := func(name string, b *driver.BodyScript) (yes, no int) {
		for _, inst := range b.Comp.Instances() {
			for index := range inst.Graph.States {
				st := inst.State(index)
				if st == nil || st.Active {
					continue
				}
				st.Active = true
				got, want := b.ServerMovesNow(), scanServerMovesNow(b)
				st.Active = false
				if got != want {
					t.Fatalf("%s: graph %#x state %d (%s) on: %v, going through every state %v", name, inst.Graph.Index, index, st.Node.Class, got, want)
				}
				if got {
					yes++
				} else {
					no++
				}
			}
		}
		return yes, no
	}
	punch, _ := punchStates(t)
	if yes, no := check("punch", punch); yes == 0 || no == 0 {
		t.Fatalf("punch graph proves nothing: %d yes, %d no", yes, no)
	}
	f := loadFixture(t)
	hero := f.body(t, guidname.HeroSoldier76, entityID, start, func(*driver.Config) {})
	if yes, no := check("Soldier", hero); no == 0 {
		t.Fatalf("Soldier proves nothing: %d yes, %d no", yes, no)
	}
}
