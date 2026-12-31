// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

func TestPlainOwnerAckOnlyProbesWhenLandingCanForceData(t *testing.T) {
	const lastData, lead = 100, 12
	for _, tt := range []struct {
		name       string
		cmfd       int
		ack        bool
		wantProbes int
	}{
		{"within undo window", 114, true, 0},
		{"refresh needed", 115, false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snap := &Snapshot{}
			stream := NewStream(1)
			stream.base, stream.dataCMFD, stream.lags[0] = snap, lastData, lead
			probes := 0
			world := &BodyWorld{FallLeft: func(most, _, _ int, _ func() bool) (int, bool) {
				probes++
				if most != lead+1 {
					t.Fatalf("look-ahead = %d, want %d", most, lead+1)
				}
				return most, true
			}}
			body := &BodyScript{Stream: stream, World: world, Comp: runtime.NewComponent(runtime.Config{Names: scripttest.Names()})}
			delta := deltaBuild{b: body, snap: snap}
			if got := delta.windowAck(tt.cmfd); got != tt.ack || probes != tt.wantProbes {
				t.Fatalf("ack = %v, probes = %d, want %v and %d", got, probes, tt.ack, tt.wantProbes)
			}
		})
	}
}

func TestOwnerTimerRefreshTakesPrecedenceOverHold(t *testing.T) {
	const lastData, cmfd, lead, frameMS = 100, 115, 12, 16
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names()})
	for _, id := range []int{1, 2} {
		if _, err := comp.Create(&graph.Graph{}, id, nil, -1, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	stream := NewStream(1)
	stream.dataCMFD = lastData
	delta := deltaBuild{
		b: &BodyScript{Stream: stream, Comp: comp, Frame: cmfd, FrameMS: frameMS},
		snap: &Snapshot{Events: map[int][]statescript.EventWire{
			1: {{Time: (cmfd + 20) * frameMS}, {Time: (cmfd + lead) * frameMS}},
			2: {{Time: (cmfd + lead + 1) * frameMS}},
		}},
	}
	first := func(i *runtime.Instance) bool { return i.ID == 1 }
	if hold, refresh := delta.begin(cmfd, lead, first); !hold || refresh {
		t.Fatalf("first instance: hold = %v, refresh = %v", hold, refresh)
	}
	if hold, refresh := delta.begin(cmfd, lead, nil); hold || !refresh {
		t.Fatalf("both instances: hold = %v, refresh = %v", hold, refresh)
	}
}
