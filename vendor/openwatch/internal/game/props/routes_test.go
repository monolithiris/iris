// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/hex"
	"path/filepath"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/game/path"
	"openwatch/internal/testutil"
)

// entityChunkOf reads a map's ENTITY chunk from the player's game; the test is skipped without one.
func entityChunkOf(t *testing.T, mapKey string) []Placeable {
	t.Helper()
	keys, err := LoadData(filepath.Join(testutil.DataDir(t), "collision_props_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := casc.GameRoot(testutil.Game(t))
	if err != nil {
		t.Skip("no game install")
	}
	storage, err := casc.Open(root)
	if err != nil {
		t.Skip("the game's files cannot be opened")
	}
	k := keys.Maps[mapKey]
	ekey, _ := hex.DecodeString(k.EKey)
	ckey, _ := hex.DecodeString(k.CKey)
	chunk, err := storage.Read(ekey, ckey)
	if err != nil {
		t.Skip("the map's chunk is not in the local storage")
	}
	placeables, err := EntityChunk(chunk)
	if err != nil {
		t.Fatal(err)
	}
	return placeables
}

// RouteOf is the route a start waypoint begins, as the client builds it: the chain of next waypoints, stopping at one visited already.
func routeOf(byUUID map[UUID]*Placeable, start UUID) (*path.Route, []*Placeable) {
	var chain []path.Waypoint
	var placed []*Placeable
	seen := map[UUID]bool{}
	for at := byUUID[start]; at != nil && at.Waypoint != nil && !seen[at.UUID]; at = byUUID[at.Waypoint.Next] {
		seen[at.UUID] = true
		w := at.Waypoint
		chain = append(chain, path.Waypoint{A: w.A, B: w.B, C: w.C, D: w.D, Up: upOf(at.Rotation)})
		placed = append(placed, at)
	}
	return path.New(chain), placed
}

// The Practice Range's platforms go round a closed route of nine segments. The client measures it as 143.50314 m, some 3 % less than
// the length of its arc. Oracle: that measure, and the length of its segment that the map editor stored in each waypoint.
func TestThePracticeRangePlatformLoopIsMeasuredAsTheClientDoes(t *testing.T) {
	placeables := entityChunkOf(t, "0x0800000000000688")
	byUUID := map[UUID]*Placeable{}
	var follower *Placeable
	for i := range placeables {
		byUUID[placeables[i].UUID] = &placeables[i]
		if placeables[i].Follower != nil && follower == nil {
			follower = &placeables[i]
		}
	}
	if follower == nil {
		t.Fatal("no platform on the Practice Range")
	}
	route, chain := routeOf(byUUID, follower.Follower.Start)
	if route.Segments() != 9 || len(chain) != 10 {
		t.Fatalf("%d segments over %d waypoints, want 9 over 10", route.Segments(), len(chain))
	}
	if d := route.Length() - 143.50314; d > 0.01 || d < -0.01 {
		t.Errorf("the loop is %v long, want 143.50314", route.Length())
	}
	for k := 0; k < route.Segments(); k++ {
		stored := chain[k].Waypoint.Length
		if d := route.SegmentLength(k) - stored; d > 1e-3 || d < -1e-3 {
			t.Errorf("segment %d: %v, the editor stored %v", k, route.SegmentLength(k), stored)
		}
	}
	// The loop is closed: the end of the last segment is the start.
	pos, _, _ := route.Pose(route.Length())
	start := chain[0].Translation
	for k := range pos {
		if d := pos[k] - start[k]; d > 0.1 || d < -0.1 {
			t.Errorf("the loop ends at %v, it starts at %v", pos, start)
			break
		}
	}
}
