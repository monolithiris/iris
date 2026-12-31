// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// The turn of the boxes is read the way the game's own data bears out: a team's spawn points stand in its spawn room, so every
// spawn point near a turned box of a spawn room (graph 0xD62) lies inside one, and a good number of them would lie outside
// every one with the turn read the other way.
// Catches: a turn read the wrong way, with which a spawn room heals and shields players beside the place where it stands.
// Oracle: two pieces of game data that must agree: the spawn points of one team (the install's points whose STUECSpawnInstanceData lists
// one team, graph.Store.Points) and the 0xD62 room boxes, on the maps of the client's list (game_maplist_174.json).
func TestTheSpawnPointsLieInsideTheTurnedBoxesOfTheSpawnRooms(t *testing.T) {
	dir := testutil.DataDir(t)
	graphs := scripttest.Graphs(t)
	table, err := LoadTable(dir, graphs, scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "game_maplist_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	var maps map[string]json.RawMessage
	if err := json.Unmarshal(raw, &maps); err != nil {
		t.Fatal(err)
	}
	const slack, eyes = 0.3, 1.0 // the boxes are tested a little wide, a metre over the feet
	near, inside, otherWay := 0, 0, 0
	for key := range maps {
		mapGUID, err := strconv.ParseUint(strings.TrimPrefix(key, "0x"), 16, 64)
		if err != nil {
			continue
		}
		var turned, reversed []Box
		for _, o := range table.Objects(mapGUID, 0) { // no mode has the GUID 0: the objects that stand in all of them
			if _, room := o.Runs(0xD62); !room {
				continue
			}
			for _, b := range o.Area {
				if math.Abs(math.Abs(b.Rotation[3])-1) <= 1e-4 {
					continue // not turned
				}
				wide := Box{Rotation: b.Rotation, Centre: b.Centre, Half: [3]float64{b.Half[0] + slack, b.Half[1] + slack, b.Half[2] + slack}}
				turned = append(turned, wide)
				wide.Rotation = [4]float64{-b.Rotation[0], -b.Rotation[1], -b.Rotation[2], b.Rotation[3]}
				reversed = append(reversed, wide)
			}
		}
		for _, s := range graphs.Points(mapGUID) {
			if len(s.Teams) != 1 || s.Teams[0] != 0 && s.Teams[0] != 1 {
				continue
			}
			p := [3]float64{s.Position[0], s.Position[1] + eyes, s.Position[2]}
			nearby, in, out := false, false, false
			for k, b := range turned {
				reach := 1.8 * max(b.Half[0]-slack, b.Half[1]-slack, b.Half[2]-slack)
				if math.Sqrt(sq(p[0]-b.Centre[0])+sq(p[1]-b.Centre[1])+sq(p[2]-b.Centre[2])) < reach {
					nearby = true
				}
				in = in || b.Contains(p)
				out = out || reversed[k].Contains(p)
			}
			if !nearby {
				continue
			}
			near++
			if in {
				inside++
			} else {
				t.Errorf("map %s: the spawn point %v of team %d is near a turned spawn-room box and inside none", key, s.Position, s.Teams[0])
			}
			if out {
				otherWay++
			}
		}
	}
	t.Logf("%d spawn points near a turned spawn-room box: %d inside one as the turn is read, %d with it read the other way", near, inside, otherWay)
	if near < 500 {
		t.Errorf("only %d spawn points stand near a turned spawn-room box: the data no longer says much", near)
	}
	if near-otherWay < 20 {
		t.Errorf("only %d of %d spawn points tell the two readings of the turn apart", near-otherWay, near)
	}
}

func sq(x float64) float64 { return x * x }
