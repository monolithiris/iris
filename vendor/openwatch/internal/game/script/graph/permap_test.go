// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/props"
)

func TestSectionsSplitByMapAndByElement(t *testing.T) {
	var file struct {
		Maps   rawMaps      `json:"maps"`
		Graphs graphRecords `json:"graphs"`
		None   rawMaps      `json:"none"`
	}
	text := "{\"maps\": { \"0x1\" : [1, {\"a\": \"],}\\\\\\\"\"}] ,\n\"0x2\":{}}, \"graphs\": [ {\"index\": 1, \"s\": \"[,\"} , 5,null], \"none\": null}"
	if err := json.Unmarshal([]byte(text), &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Maps) != 2 || len(file.None) != 0 || !json.Valid(file.Maps[1]) || string(file.Maps[2]) != "{}" {
		t.Errorf("map 1 is %s, map 2 is %s, none %v", file.Maps[1], file.Maps[2], file.None)
	}
	if g := file.Graphs; len(g) != 3 || !json.Valid(g[0]) || !json.Valid(g[1]) || string(g[2]) != "null" {
		t.Errorf("graphs %q", file.Graphs)
	}
	p := newPerMap("test", file.Maps, jsonOf[any])
	if v, _ := p.get(1).([]any); len(v) != 2 || p.get(3) != nil || len(p.maps()) != 2 {
		t.Errorf("map 1 is %v, maps %v", v, p.maps())
	}
}

func TestAClipHoldsItsEndsAndTakesTheShortWay(t *testing.T) {
	c := &Clip{Seconds: 2, moves: map[uint32][]props.Vec{3: {{0, 0, 0}, {1, 0, 0}, {3, 0, 0}}},
		turns: map[uint32][]props.Quat{3: {{0, 0, 0, 1}, {0, 0, 0, -1}, {0, 0, 0, 1}}}}
	for elapsed, x := range map[float64]float32{-1: 0, 0: 0, 0.5: 0.5, 1: 1, 1.5: 2, 2: 3, 9: 3} {
		p, ok := c.PoseAt(3, elapsed)
		if !ok || p.Position[0] != x || !p.HasRotation || p.Rotation[3]*p.Rotation[3] != 1 {
			t.Errorf("at %g: %+v, want x %g", elapsed, p, x)
		}
	}
	if _, ok := c.PoseAt(4, 0); ok {
		t.Error("a bone the clip does not move has a pose")
	}
}
