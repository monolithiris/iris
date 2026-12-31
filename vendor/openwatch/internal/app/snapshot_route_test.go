// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/json"
	"strings"
	"testing"

	"openwatch/internal/gamehost"
)

// A routed object's snapshot entry carries its route distance and tangent (test tools place and aim relative to the cart with
// them); a body that is not routed has neither.
func TestTheSnapshotListsARoutedObjectsRouteDistance(t *testing.T) {
	s := gamehost.MatchSnapshot{Bodies: []gamehost.SnapshotBody{
		{Entity: 0x8000028F, Kind: gamehost.BodyObject, Team: -1, Position: [3]float64{1, 2, 3}, Alive: true,
			Routed: true, Route: 114.69812, Ahead: [3]float64{0.6, 0, 0.8}},
		{Entity: 0x80000001, Kind: gamehost.BodyObject, Team: -1, Alive: true},
	}}
	out, err := json.Marshal(snapshotOf(s, nil))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, `"id":"0x8000028F","kind":"object","position":[1,2,3],"yaw":0,"alive":true,"route":114.698,"ahead":[0.6,0,0.8]`) {
		t.Fatalf("the routed cart's entry has no route: %s", text)
	}
	if strings.Count(text, `"route"`) != 1 {
		t.Fatalf("a body that is not routed lists a route: %s", text)
	}
}
