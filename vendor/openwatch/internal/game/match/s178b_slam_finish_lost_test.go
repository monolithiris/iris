// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/world"
)

// s178b: the datagram with the owner chunk that carries Seismic Slam's st37 finish (0B27, STUStatescriptStateWaitForServer without m_predictFinish) is
// lost. The next deltas go from the base before it, so without the carry (driver.deltaBuild.carryFinishes) none had st37 on with
// its finish and the owner's client never finished it. Now, once that chunk is lost, the chunks put st37 on with its finish
// until one is acknowledged; the client's model, which gets every chunk but the lost one, takes the finish in one chunk it
// applies (a later one does not put st37 on again), and st37 goes off after.
func TestS178bDoomfistsOwnerGetsTheSlamsFinishAfterItsChunkIsLost(t *testing.T) {
	const trip = 3
	a, doom, _ := pr109DoomVersus(t, [3]float64{200, 0, 0})
	box := a.boxes[doom]
	lost := map[*world.EntityUpdate]bool{}
	view := clientview.New(&decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs})
	view.Names = a.m.deps.Names
	view.Fail = func(format string, args ...any) { t.Helper(); t.Fatalf("Doomfist's client: "+format, args...) }
	read := 0
	box.keep = true
	if box.records == nil {
		box.records = map[*world.EntityUpdate][]byte{}
	}
	view.Pull = func() []clientview.Sent {
		var out []clientview.Sent
		for ; read < len(box.entities) && box.ticks[read] <= a.tick-trip; read++ { // the model takes what arrived
			if u := box.entities[read]; !lost[u] {
				out = append(out, clientview.Sent{Tick: box.ticks[read], Update: u, Record: box.records[u]})
			}
		}
		return out
	}
	a.ackDelay(doom, trip, func(u *world.EntityUpdate) bool { return lost[u] })
	marked := false
	for i := 0; i < 150; i++ {
		b := 0
		if i >= 2 && i < 6 {
			b = pr109DoomSlam
		}
		pr109Press(a, doom, b, 1, 1, 0, 0)
		if marked {
			continue
		}
		for _, inst := range doom.bodyScript.Comp.Instances() {
			if st := inst.State(37); inst.Graph.Index == 0xB27 && st != nil && st.Active {
				for k := len(box.entities) - 1; k >= 0 && box.ticks[k] == a.tick; k-- {
					if box.entities[k].Entity == doom.body && box.entities[k].Chunk != nil {
						lost[box.entities[k]] = true
						marked = true
					}
				}
			}
		}
	}
	if !marked {
		t.Fatal("no owner chunk went with st37 on")
	}
	e := view.Entity(doom.body)
	if e == nil || e.Body == nil {
		t.Fatal("Doomfist's client has no body")
	}
	withFinish, onAfter := 0, 0
	for _, ap := range e.Applied {
		f := ap.Frame
		if !f.Owner {
			continue
		}
		for id, inst := range f.Instances {
			if inst.Graph != 0xB27 && e.Body.Instances[id] != 0xB27 {
				continue
			}
			finish := false
			for _, x := range inst.Events {
				finish = finish || (x.State == 37 && x.Finish)
			}
			s37, told := inst.States[37]
			if told || finish {
				t.Logf("tick %d chunk %d-%d CmFD %d: st37 told %v on %v, finish %v", ap.Tick, f.First, f.Last, f.CMFD, told, s37.Active, finish)
			}
			if finish {
				withFinish++
				if !told || !s37.Active {
					t.Errorf("chunk %d-%d carries st37's finish without st37 on", f.First, f.Last)
				}
			} else if withFinish > 0 && told && s37.Active {
				onAfter++
			}
		}
	}
	if withFinish != 1 {
		t.Errorf("the client applied %d chunks with st37's finish, want 1", withFinish)
	}
	if onAfter > 0 {
		t.Errorf("%d chunks put st37 on again after its finish", onAfter)
	}
	if e.Body.States[[2]int{view.Instance(doom.body, 0xB27), 37}] {
		t.Error("st37 stays on on the client")
	}
}
