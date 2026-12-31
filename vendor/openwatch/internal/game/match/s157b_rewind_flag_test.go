// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: a player's TrackTargets search run on his client's view whatever its m_rewindTargetsIfPlayerControlled (m_rewindTargetsIfPlayerControlled,
// +0x21F). CODE, the scan (rewindsTargets): a 0 hands the time context the present, so the client
// searches where the others stand now; 1 rewinds. A Shockwave reads its own flag the same way, and a TrackRay its +0x15A (slot 58, asked by
// the cast for its query slot 59). An
// absent field and any other state keep the rewind.
func TestS157bATrackTargetsWithoutItsRewindFlagSearchesThePresent(t *testing.T) {
	t.Parallel()
	const body = 0x40
	command := commands.Command{Frame: 500, Subframe: commands.NoSubframe}
	p := &Player{body: body, hasBody: true, inCommand: true, lastCommand: &command}
	m := &Match{players: []*Player{p}}
	state := func(class string, flag any) *runtime.State {
		fields := data.Object{}
		if flag != nil {
			fields[rewindTargetsField] = flag
		}
		return &runtime.State{Inst: &runtime.Instance{Comp: &runtime.Component{Entity: body}}, Node: &graph.Node{Class: class, Fields: fields}}
	}
	for _, c := range []struct {
		what  string
		class string
		flag  any
		view  bool
	}{
		{"TrackTargets, flag 1", "STUStatescriptStateTrackTargets", json.Number("1"), true},
		{"TrackTargets, flag 0", "STUStatescriptStateTrackTargets", json.Number("0"), false},
		{"TrackTargets, flag false", "STUStatescriptStateTrackTargets", false, false},
		{"TrackTargets, no flag", "STUStatescriptStateTrackTargets", nil, true},
		{"Shockwave, flag 0", "STUStatescriptStateShockwave", json.Number("0"), false},
		{"Shockwave, flag 1", "STUStatescriptStateShockwave", json.Number("1"), true},
		{"TrackRay, flag 0", "STUStatescriptStateTrackRay", json.Number("0"), false},
		{"TrackRay, flag 1", "STUStatescriptStateTrackRay", json.Number("1"), true},
		{"TrackRay, no flag", "STUStatescriptStateTrackRay", nil, true},
		{"Raycast, flag 0", "STUStatescriptStateRaycast", json.Number("0"), true},
	} {
		if _, _, ok := m.searchView(state(c.class, c.flag)); ok != c.view {
			t.Errorf("%s: on the client's view %v, want %v", c.what, ok, c.view)
		}
	}
}
