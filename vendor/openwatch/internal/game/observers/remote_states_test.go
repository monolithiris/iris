// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

const (
	testRemotePlain  = "STUStatescriptStateRemotePlainTest"
	testRemoteSTEC   = "STUStatescriptStateRemoteSTECTest"
	testRemoteVolley = "STUStatescriptStateWeaponVolley"
)

func remoteStateFixture(t testing.TB, classes []string, reverse bool) (*graph.Store, *runtime.Instance) {
	t.Helper()
	var keys, remote, nodes []string
	for i, class := range classes {
		keys = append(keys, fmt.Sprint(i))
		nodes = append(nodes, fmt.Sprintf(`{"pos":%d,"state":%d,"remote":%d,"class":%q,"fields":{"m_isState":1}}`, i, i, i, class))
	}
	remote = slices.Clone(keys)
	if reverse {
		slices.Reverse(remote)
	}
	graphs, err := graph.Parse(fmt.Appendf(nil, `{"graphs":[{"index":1,"states":[%s],"remote":[%s],"nodes":[%s]}]}`, strings.Join(keys, ","), strings.Join(remote, ","), strings.Join(nodes, ",")))
	if err != nil {
		t.Fatal(err)
	}
	comp := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: runtime.NewRegistry(), Graphs: graphs, FrameMS: 16})
	inst, err := comp.Create(graphs.Graph(1), 1, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return graphs, inst
}

func remoteStateEncoder(t testing.TB, stec bool) *statescript.Encoder {
	t.Helper()
	table, err := codecs.Parse(fmt.Appendf(nil, `{"classes":{
		"01":{"name":%q,"codec":"counter2","status":"VERIFIED","layout":[]},
		"02":{"name":%q,"codec":"none","status":"VERIFIED","layout":[],"stec":%t},
		"03":{"name":%q,"codec":"volley","status":"VERIFIED","layout":[]}
	}}`, testRemotePlain, testRemoteSTEC, stec, testRemoteVolley))
	if err != nil {
		t.Fatal(err)
	}
	return &statescript.Encoder{Codecs: table}
}

type remoteStatePayload struct {
	runtime.Base
	reads *[]int
	value int
}

func (h *remoteStatePayload) RemotePayload() (runtime.Payload, bool) {
	*h.reads = append(*h.reads, h.Index)
	return runtime.Payload{"counter": h.value}, true
}

func (h *remoteStatePayload) JoinItems() []runtime.PayloadItem {
	return []runtime.PayloadItem{{Name: "counter", Value: h.value + 1}}
}

func TestRemoteSnapshotRefreshesStateCandidatesAndPayloads(t *testing.T) {
	graphs, inst := remoteStateFixture(t, []string{testRemotePlain, testRemoteSTEC, testRemoteVolley, testRemotePlain}, true)
	comp := inst.Comp
	r := NewReplica(graphs, remoteStateEncoder(t, true))
	other := NewReplica(graphs, remoteStateEncoder(t, false))
	key := func(index int) driver.StateKey { return driver.StateKey{inst.ID, index} }
	var reads []int
	for _, index := range []int{0, 3} {
		state := inst.State(index)
		state.H = &remoteStatePayload{Base: runtime.Base{State: state}, reads: &reads, value: index}
		state.Begin(0)
	}
	volley, stec := inst.State(2), inst.State(1)
	comp.Frame, comp.Now = 3, 48
	stec.Begin(0)
	stec.End(false)
	volley.Begin(0)
	volley.End(false)

	check := func(replica *Replica, hold, wantSTEC, wantVolley bool, wantReads ...int) driver.StateInfo {
		t.Helper()
		reads = reads[:0]
		snap := replica.Snapshot(driver.Source{Comp: comp, Frame: comp.Frame}, hold)
		if !slices.Equal(reads, wantReads) {
			t.Fatalf("payload read order = %v, want %v", reads, wantReads)
		}
		if entry, found := snap.States.Get(key(1)); found != wantSTEC || entry.Active {
			t.Fatalf("inactive STEC present = %v, active = %v, want present = %v", found, entry.Active, wantSTEC)
		}
		if entry, found := snap.States.Get(key(2)); found != wantVolley || entry.Active != wantVolley {
			t.Fatalf("held volley present = %v, active = %v, want both %v", found, entry.Active, wantVolley)
		}
		entry, _ := snap.States.Get(key(0))
		return entry
	}

	first := check(r, false, true, false, 3, 0)
	inst.State(0).H.(*remoteStatePayload).value = 2
	comp.Frame = 4
	next := check(r, true, true, true, 3, 0)
	if !slices.Equal(next.Payload, []runtime.PayloadItem{{Name: "counter", Value: 2}}) ||
		!slices.Equal(next.Join, []runtime.PayloadItem{{Name: "counter", Value: 3}}) ||
		!slices.Equal(first.Payload, []runtime.PayloadItem{{Name: "counter", Value: 0}}) {
		t.Fatalf("remote payload or join payload stale: first = %v, next = %v", first, next)
	}
	comp.Frame = 5
	inst.State(0).H.(*remoteStatePayload).value = 4
	next = check(r, true, true, false, 3, 0)
	if !slices.Equal(next.Payload, []runtime.PayloadItem{{Name: "counter", Value: 4}}) {
		t.Fatalf("remote payload after reusing candidates = %v", next.Payload)
	}
	check(other, true, false, false, 3, 0)
	check(r, true, true, false, 3, 0)
	inst.State(3).End(false)
	check(r, true, true, false, 0)
	inst.State(3).Begin(0)
	check(r, true, true, false, 3, 0)

	other.encoder.FamilyOf = func(string) string { return "none" }
	check(other, false, false, false)
	other.encoder.FamilyOf = func(string) string { return "counter2" }
	check(other, false, false, false, 3, 0)
}

// clipPayload is a playing clip begun at 10: its time now, and its begin for JoinItems.
type clipPayload struct{ remoteStatePayload }

func (h *clipPayload) PayloadItems() []runtime.PayloadItem {
	return []runtime.PayloadItem{{Name: "time", Value: h.Now() - 10}}
}

func (h *clipPayload) JoinItems() []runtime.PayloadItem {
	return []runtime.PayloadItem{{Name: "since", Value: 10}}
}

// A clip is told by its begin only while the frame's end gives its time: a source whose frame is behind its clock, the mode entity's,
// gives the time.
func TestAClipOfASourceBehindItsClockIsToldByItsTime(t *testing.T) {
	const class = "STUStatescriptStateAnim"
	graphs, inst := remoteStateFixture(t, []string{class}, false)
	table, err := codecs.Parse(fmt.Appendf(nil, `{"classes":{"01":{"name":%q,"codec":"anim","status":"VERIFIED","layout":[]}}}`, class))
	if err != nil {
		t.Fatal(err)
	}
	r := NewReplica(graphs, &statescript.Encoder{Codecs: table})
	var reads []int
	state := inst.State(0)
	state.H = &clipPayload{remoteStatePayload{Base: runtime.Base{State: state}, reads: &reads}}
	state.Begin(0)
	inst.Comp.Frame, inst.Comp.Now = 5, 6*16-1
	for frame, want := range map[int]runtime.PayloadItem{5: {Name: "since", Value: 10}, 3: {Name: "time", Value: 85}} {
		snap := r.Snapshot(driver.Source{Comp: inst.Comp, Frame: frame}, false)
		if info, _ := snap.States.Get(driver.StateKey{inst.ID, 0}); !slices.Equal(info.Join, []runtime.PayloadItem{want}) {
			t.Errorf("frame %d of a clock at frame 5: the clip is told as %v, want %v", frame, info.Join, want)
		}
	}
}

func TestRemoteSnapshotChecksCandidateCache(t *testing.T) {
	if !driver.SnapCheck() {
		t.Skip("requires OW_SNAP_CHECK")
	}
	graphs, inst := remoteStateFixture(t, []string{testRemotePlain}, false)
	r := NewReplica(graphs, remoteStateEncoder(t, true))
	src := driver.Source{Comp: inst.Comp}
	state := inst.State(0)
	r.Snapshot(src, false)
	r.Snapshot(src, false)
	state.Active = true // leave StateChanges stale to check the diagnostic
	defer func() {
		got := recover()
		message, _ := got.(string)
		if !strings.HasPrefix(message, "OW_SNAP_CHECK:") {
			t.Fatalf("remote state check panic = %v, want OW_SNAP_CHECK", got)
		}
	}()
	r.Snapshot(src, false)
}
