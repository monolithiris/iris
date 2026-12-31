// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// The end of the match's Play of the Game step 0x282, launched on the mode entity, pulses n18 (STUStatescriptStateClientOnlyPulser) at its own
// start; the client follows n18's plug into its client-only chain to the replay request (n2 STUStatescriptStateSpoolReel) only on a fresh
// pulse in the first frame it reads the state, so the pulse is fresh (nodes/presentation.go pulser.began).
func TestThePlayOfTheGameStepPulsesTheClientIntoItsReplayRequest(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	if _, err := a.m.SetRemainingTime(ps[0], 1); err != nil {
		t.Fatal(err)
	}
	r := a.m.modePlay.mode
	for i := 0; i < 10*62; i++ {
		a.step()
		for _, inst := range r.Comp.Instances() {
			if inst.Graph == nil || inst.Graph.Index != 0x282 {
				continue
			}
			for _, s := range inst.States() {
				if s.Node.Class != stuname.STUStatescriptStateClientOnlyPulser || !s.Active {
					continue
				}
				if fresh, _ := s.H.Payload()["fresh"].(bool); !fresh {
					t.Fatalf("0x282's pulser is stale in its first frame: %v", s.H.Payload())
				}
				return
			}
		}
	}
	t.Fatal("0x282's pulser never ran")
}
