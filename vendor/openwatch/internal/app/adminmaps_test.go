// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
)

func TestTheMapActsNameWhatIsWrong(t *testing.T) {
	r := newAdminRig(t)
	unknown := "0x0800000000ABCDEF"
	for _, act := range []string{"map.collision", "map.objects", "map.routes", "map.volumes"} {
		r.refused([]string{"bad map:"}, act)
		r.refused([]string{"bad map:"}, act, "map", "x")
		r.refused([]string{"no data for map " + unknown}, act, "map", strings.ToLower(unknown))
	}
	for _, act := range []string{"map.objects", "map.routes", "map.volumes"} {
		r.refused([]string{"bad mode:"}, act, "map", unknown, "mode", "x")
	}
}

// madeUp is a part of n triangles whose corners count up from the first number.
func madeUp(name string, n int, first float32) collision.Part {
	p := collision.Part{Name: name, Title: "Made up " + name}
	for i := range n * 9 {
		p.Corners = append(p.Corners, first+float32(i))
	}
	return p
}

func corners(t *testing.T, page collisionPage) (out []float32) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(page.Data)
	if err != nil || len(raw) != page.Count*36 {
		t.Fatalf("%d bytes for %d triangles, %v", len(raw), page.Count, err)
	}
	for ; len(raw) > 0; raw = raw[4:] {
		out = append(out, math.Float32frombits(binary.LittleEndian.Uint32(raw)))
	}
	return out
}

func TestMapCollisionGivesAPartInPages(t *testing.T) {
	r := newAdminRig(t)
	mapID := guid.Format(guidname.MapTempleOfAnubis)
	big, small := madeUp("world", trianglesPerPage+7, 1), madeUp("clip", 3, -5)
	r.srv.cut = cutParts{id: guidname.MapTempleOfAnubis, parts: []collision.Part{big, small}}
	var list collisionReply
	r.must(&list, "map.collision", "map", mapID)
	if list.Map != mapID || !slices.Equal(list.Parts, []collisionPart{{"world", "Made up world", trianglesPerPage + 7}, {"clip", "Made up clip", 3}}) {
		t.Errorf("the parts are %+v", list)
	}
	if w := list.Walker; w.Height <= 0 || w.Radius <= 0 || w.Eye <= 0 || w.Run <= 0 || w.Jump <= 0 || w.Gravity <= 0 || w.Step <= 0 || w.Source != "mover.Movers.Default" {
		t.Errorf("the walker is %+v", w)
	}
	page := func(part, from string) (p collisionPage) {
		t.Helper()
		r.must(&p, "map.collision", "map", mapID, "part", part, "from", from)
		return p
	}
	first, second := page("world", ""), page(" world ", " 100000 ")
	if first.From != 0 || first.Count != trianglesPerPage || second.From != trianglesPerPage || second.Count != 7 || second.Triangles != trianglesPerPage+7 {
		t.Errorf("pages of %d from %d and %d from %d", first.Count, first.From, second.Count, second.From)
	}
	if !slices.Equal(append(corners(t, first), corners(t, second)...), big.Corners) {
		t.Error("the two pages are not the part")
	}
	if middle := page("clip", "1"); !slices.Equal(corners(t, middle), small.Corners[9:]) {
		t.Errorf("from the second triangle on: %v", corners(t, middle))
	}
	for _, from := range []string{"3", "-1", "x"} {
		r.refused([]string{"bad from:"}, "map.collision", "map", mapID, "part", "clip", "from", from)
	}
	for _, part := range []string{"roof", "World"} {
		r.refused([]string{"bad part:", "world", "clip"}, "map.collision", "map", mapID, "part", part)
	}
}

// Catches: the parts of the map before answered for another map, and a map cut again for each of its pages.
func TestTheLastMapsPartsAreKept(t *testing.T) {
	var cut cutParts
	loads := 0
	cube := func(size float32) func() (*collision.Cache, error) {
		return func() (*collision.Cache, error) {
			loads++
			c := &collision.Cache{Meshes: []props.Shape{{Vertices: [][3]float32{{0, 0, 0}, {size, 0, 0}, {0, 0, size}},
				Records: []props.Record{{A: 0, B: 1, C: 2, Mask: collision.Shots}}}}}
			return c, nil
		}
	}
	for _, c := range []struct {
		id    uint64
		size  float32
		loads int
	}{{1, 5, 1}, {1, 5, 1}, {2, 8, 2}, {1, 5, 3}} {
		parts, err := cut.of(c.id, cube(c.size))
		if err != nil || len(parts) != 1 || parts[0].Corners[3] != c.size || loads != c.loads {
			t.Errorf("map %d: %+v, %v after %d loads, want size %v and %d loads", c.id, parts, err, loads, c.size, c.loads)
		}
	}
}

func TestMatchSnapshot(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	ids := r.matches(gamehost.MatchSnapshot{MapGUID: guidname.MapTempleOfAnubis, ModeGUID: guidname.ModeAssault, Tick: 77,
		Bodies: []gamehost.SnapshotBody{{Entity: 1, Kind: gamehost.BodyPlayer, Account: r.srv.lobby.Sessions()[0].Account().ID, Name: "Alpha#1", Alive: true}}})
	r.refused(nil, "match.snapshot", "match", "0-0")
	var reply snapshotReply
	r.must(&reply, "match.snapshot", "match", strings.ToLower(matchText(ids[0])))
	if reply.Match != matchText(ids[0]) || reply.Map != guid.Format(guidname.MapTempleOfAnubis) || reply.Tick != 77 || len(reply.Entities) != 1 || reply.Entities[0].Account != "Alpha" {
		t.Errorf("the reply is %+v", reply)
	}
}

func TestSnapshotLeavesOutWhatABodyHasNot(t *testing.T) {
	health := 0.0
	reply := snapshotOf(gamehost.MatchSnapshot{Bodies: []gamehost.SnapshotBody{
		{Entity: 0x80000001, Kind: gamehost.BodyPet, Team: -1, Position: [3]float64{1.23456, -0.0004, 2}, Yaw: 12.345},
		{Entity: 2, Kind: gamehost.BodyPlayer, Account: 9, Name: "Ana#1", Team: 0, Hero: guidname.HeroReinhardt, Pitch: -3.21, Alive: true, Health: &health},
	}}, nil)
	raw, err := json.Marshal(reply.Entities)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"0x80000001","kind":"pet","position":[1.235,0,2],"yaw":12.3,"alive":false},` +
		`{"id":"0x00000002","kind":"player","account":"Ana#1","team":0,"hero":"` + guid.Format(guidname.HeroReinhardt) + `","position":[0,0,0],"yaw":0,"pitch":-3.2,"alive":true,"health":0}]`
	if string(raw) != want {
		t.Errorf("the entities are\n%s\nwant\n%s", raw, want)
	}
}
