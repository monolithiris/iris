// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/props"
)

func TestStandingCollisionSnapshotCanExcludeEmptyBoxes(t *testing.T) {
	shape := props.Shape{Kind: props.Sphere, Mask: collision.Team0, Radius: 1}
	l := newStandingLayer([]solid{{
		body: collision.ObjectBody{Shapes: []props.Shape{shape}},
		low:  [3]float64{-1, -1, -1}, high: [3]float64{1, 1, 1},
	}})
	broad, ok := any(l).(collision.BoxOverlay)
	if !ok {
		t.Fatal("standing collision has no broad phase for path searches")
	}
	if !broad.NearBox([3]float64{-0.5, 0, -0.5}, [3]float64{0.5, 0.5, 0.5}, collision.Team0) {
		t.Fatal("an overlapping character shape was omitted")
	}
	if broad.NearBox([3]float64{9, 0, 9}, [3]float64{10, 1, 10}, collision.Team0) {
		t.Fatal("an empty spatial cell was treated as occupied")
	}
	if broad.NearBox([3]float64{-0.5, 3, -0.5}, [3]float64{0.5, 4, 0.5}, collision.Team0) {
		t.Fatal("an object below the query was treated as occupied")
	}
	if broad.NearBox([3]float64{-0.5, 0, -0.5}, [3]float64{0.5, 0.5, 0.5}, collision.Team1) {
		t.Fatal("a shape that does not stop the requested team was included")
	}
}

type countedEmptyPathLayer struct{ rays int }

func (l *countedEmptyPathLayer) Ray([3]float64, [3]float64, float64, int) (float64, collision.TriInfo, bool) {
	l.rays++
	return 0, collision.TriInfo{}, false
}
func (*countedEmptyPathLayer) NearBox([3]float64, [3]float64, int) bool { return false }

func TestPathClearanceDoesNotCastThroughProvenEmptySpace(t *testing.T) {
	l := &countedEmptyPathLayer{}
	f := floor{w: collision.NewWorld(nil, nil, nil, "empty", nil).WithOverlay(l), radius: 0.5, category: collision.Team0}
	if !f.passage([3]float32{}, [3]float32{0.5, 0, 0}) {
		t.Fatal("an empty ordinary step was rejected")
	}
	if l.rays > 1 {
		t.Fatalf("empty swept box needed %d rays; only the existing bridge check may cast", l.rays)
	}
	if f.passage([3]float32{}, [3]float32{3, 0, 0}) {
		t.Fatal("a long unsupported gap passed because its swept box was empty")
	}
}
