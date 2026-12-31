// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/gamehost"
)

// announcerGraph is the Practice Range's announcer 0xBD6, which its mode graph 0x13C0 launches (n24) when the training gate
// STUConfigVarAccountCompletedHeroSwitchTraining (n22) is false, before the doors open.
const announcerGraph = 0x0BD6

// rangeDoorOrder is 0x13C0 n13, the state that sends the doors their order (0x702) on the gate's true path (after n12).
const rangeDoorOrder = 13

// The Range guide tracks one body. A group of players uses the normal hero select and door path.
func TestTheRangeOpensItsDoorsForTrainedPlayersAndGroups(t *testing.T) {
	t.Parallel()
	for _, untrained := range []bool{false, true} {
		sizes := [2]int{1, 0}
		if untrained {
			sizes[0] = 2
		}
		a := newBenchWith(t, practice(sizes), nil)
		p := a.joinWithSpec(gamehost.PlayerSpec{Account: 1, Name: "blue", Untrained: untrained})
		if untrained {
			a.spawn(a.join(2, "green", 0))
		}
		a.spawn(p)
		a.pick(p, chargeHero)
		for i := 0; i < 30*62 && !p.hasBody; i++ {
			a.step()
		}
		a.run(2)
		if a.m.modePlay.mode == nil {
			t.Fatal("the Range's mode graph does not run")
		}
		if p.untrained != untrained {
			t.Fatalf("untrained %v: the player's flag is %v", untrained, p.untrained)
		}
		if a.m.modePlay.mode.Comp.Running(announcerGraph) != nil {
			t.Errorf("untrained %v: the announcer 0xBD6 runs", untrained)
		}
		doors := false
		for _, s := range a.m.modePlay.mode.Comp.Running(0x13C0).States() {
			doors = doors || s.Active && s.Node != nil && s.Node.Pos == rangeDoorOrder
		}
		if !doors {
			t.Errorf("untrained %v: the doors' order (0x13C0 n13) is not up: %v", untrained, a.stepStates(0x13C0))
		}
	}
}
