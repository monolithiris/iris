// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// s178 (from PR #109's gap-timed-finish-batched-frames): Seismic Slam's st37 of 0B27 (STUStatescriptStateWaitForServer, no m_predictFinish) is ended
// by the server alone; its m_onFinishedPlug begins n100, n99 and st60, whose end begins st44 with the slam's effect n102. The
// owner's client finishes it only from a chunk's finish event (code 2 of the events block; a timer of param 1, code
// 0, does nothing without m_predictFinish, and a chunk with st37 off aborts it). The chunk that turns st37
// on must carry that finish, and only that one chunk does: the server's own finish runs at the next tick. Every owner chunk
// lists every instance's events (each applied chunk replaces the pending ones), so the request goes in the chunk it was
// queued for.
func TestS178DoomfistsOwnerGetsTheSlamsFinishInOneChunk(t *testing.T) {
	a, doom, _ := pr109DoomVersus(t, [3]float64{200, 0, 0})
	view := viewOf(t, a, doom)
	a.ackDelay(doom, 2, nil)
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = pr109DoomSlam
		}
		pr109Press(a, doom, b, 1, 1, 0, 0)
	}
	e := view.Entity(doom.body)
	if e == nil || e.Body == nil {
		t.Fatal("Doomfist's client has no body")
	}
	withFinish, on := 0, 0
	for _, ap := range e.Applied {
		f := ap.Frame
		if !f.Owner {
			continue
		}
		for id, inst := range f.Instances {
			if inst.Graph != 0xB27 && e.Body.Instances[id] != 0xB27 {
				continue
			}
			s37 := inst.States[37]
			finish := false
			for _, x := range inst.Events {
				if x.State == 37 {
					if !x.Finish {
						t.Errorf("chunk %d-%d: st37's event is a timer of param %d, which the client's class does not finish on", f.First, f.Last, x.Param)
					}
					finish = finish || x.Finish
					if x.Time <= f.CMFD*16 {
						t.Errorf("chunk %d-%d: st37's finish at %d is not after its CmFD %d", f.First, f.Last, x.Time, f.CMFD)
					}
				}
			}
			if s37.Active {
				on++
				if !finish {
					t.Errorf("chunk %d-%d (CmFD %d) has st37 on without its finish", f.First, f.Last, f.CMFD)
				}
			}
			if finish {
				withFinish++
			}
		}
	}
	if on == 0 {
		t.Fatal("no owner chunk had the slam's st37 on")
	}
	if withFinish != 1 {
		t.Errorf("%d owner chunks carry st37's finish, want exactly 1", withFinish)
	}
}
