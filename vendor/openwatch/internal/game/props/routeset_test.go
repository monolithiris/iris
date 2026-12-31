// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/json"
	"reflect"
	"testing"
)

// waypointAt is a waypoint placeable named n whose next is the one named next (0: none).
func waypointAt(index int, n, next byte) Placeable {
	return Placeable{Index: index, UUID: UUID{n}, Rotation: Quat{0, 0, 0, 1}, Waypoint: &Waypoint{Next: UUID{next}}}
}

func listed(r *RouteSet) []int {
	var out []int
	for _, w := range r.Waypoints {
		out = append(out, w.Placeable)
	}
	return out
}

func TestAMapWithNothingOnARouteHasNoRouteSet(t *testing.T) {
	if r := Routes([]Placeable{waypointAt(0, 1, 0)}, 10); r != nil {
		t.Errorf("a waypoint nobody uses gives %+v, want nil", r)
	}
}

func TestAPayloadThatStartsNowhereIsRecorded(t *testing.T) {
	r := Routes([]Placeable{{Index: 3, Payload: &Payload{Destination: UUID{9}, Orient: true}}}, 10)
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"waypoints":null,"payloads":[{"placeable":13,"start":"09000000000000000000000000000000","orient":true}]}`; string(raw) != want {
		t.Errorf("the set is %s\nwant %s", raw, want)
	}
}

// Catches: a chain listed once for each of its users, and a closed chain walked for ever.
func TestAWaypointIsListedOnce(t *testing.T) {
	shared := []Placeable{waypointAt(0, 1, 2), waypointAt(1, 2, 3), waypointAt(2, 3, 0),
		{Index: 3, Payload: &Payload{Destination: UUID{2}}}, {Index: 4, Payload: &Payload{Destination: UUID{1}}}}
	if got, want := listed(Routes(shared, 10)), []int{11, 12, 10}; !reflect.DeepEqual(got, want) {
		t.Errorf("two payloads on one chain list %v, want %v", got, want)
	}
	closed := Routes([]Placeable{waypointAt(0, 1, 2), waypointAt(1, 2, 1), {Index: 2, Follower: &Follower{Start: UUID{1}, Speed: 3, Mode: 2}}}, 0)
	if got, want := listed(closed), []int{0, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a closed chain lists %v, want %v", got, want)
	}
	if last := closed.Waypoints[1]; last.Next != closed.Waypoints[0].UUID {
		t.Errorf("the last waypoint of the closed chain goes on to %q, want the first's %q", last.Next, closed.Waypoints[0].UUID)
	}
	if want := (RouteFollower{Placeable: 2, Start: UUID{1}.Text(), Speed: 3, Mode: 2}); closed.Followers[0] != want {
		t.Errorf("the follower is %+v, want %+v", closed.Followers[0], want)
	}
}

// The order of the waypoints is part of the saved graph cache.
func TestTheFirstUserInTheChunkOrdersTheWaypoints(t *testing.T) {
	r := Routes([]Placeable{waypointAt(0, 1, 2), waypointAt(1, 2, 0),
		{Index: 2, VehicleSpawner: &VehicleSpawner{Intro: UUID{2}, Outro: UUID{1}}}, {Index: 3, Payload: &Payload{Destination: UUID{1}}}}, 0)
	if got, want := listed(r), []int{1, 0}; !reflect.DeepEqual(got, want) {
		t.Errorf("the waypoints are %v, want %v: the spawner's intro, then its outro", got, want)
	}
}

func TestAWaypointsRecord(t *testing.T) {
	at := waypointAt(5, 1, 0)
	at.Waypoint.A, at.Waypoint.B, at.Waypoint.C, at.Waypoint.D = Vec{1}, Vec{2}, Vec{3}, Vec{4}
	r := Routes([]Placeable{at, {Index: 6, Payload: &Payload{Destination: UUID{1}}}}, 10)
	raw, err := json.Marshal(r.Waypoints)
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"placeable":15,"uuid":"01000000000000000000000000000000","a":[1,0,0],"b":[2,0,0],"c":[3,0,0],"d":[4,0,0],"up":[0,1,0]}]`; string(raw) != want {
		t.Errorf("the waypoint is %s\nwant %s", raw, want)
	}
}
