// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/world"
)

// The map piece golden: a real map's collision (the shared collision cache, OW_MOVER_MAP=<NNNN.col>) cut to a box around
// a walkable start, so the client's mover port replays the same commands on the same real triangles. OW_MOVER_GOLDEN=<dir>
// writes testdata/mover_map_golden.json there. OW_MOVER_MAP_AT="x,z[,top]" picks the start column (under top) (default: the first column
// out from the map's centre whose ground is level and has level ground 6 m along +x, the golden's walk direction).

type mapScenario struct {
	goldenScenario
	Map      string   `json:"map"`
	Masks    []uint16 `json:"masks"`
	Surfaces []uint16 `json:"surfaces"`
	// Shapes is the engine world the body moves in when set (the map's own: collision.Cache.EngineWorld cut to the piece,
	// its polytopes from hullOf, its meshes cut to the piece's triangles, its props whole); none: the piece's soup mesh.
	Shapes []map[string]any `json:"shapes,omitempty"`
}

// cutMesh is a map mesh with only the records whose box meets the piece's (vertices renumbered, wings kept).
func cutMesh(m *contacts.MeshShape, low, high [3]float64) *contacts.MeshShape {
	index := map[int32]int32{}
	var vertices []contacts.V3
	keep := func(i int32) int32 {
		if i < 0 {
			return i
		}
		if n, ok := index[i]; ok {
			return n
		}
		index[i] = int32(len(vertices))
		vertices = append(vertices, m.Vertices[i])
		return index[i]
	}
	var records []contacts.MeshRecord
	for _, r := range m.Records() {
		a, b, c := m.Vertices[r.A], m.Vertices[r.B], m.Vertices[r.C]
		out := false
		for k := 0; k < 3; k++ {
			lo, hi := float64(min(a[k], b[k], c[k])), float64(max(a[k], b[k], c[k]))
			out = out || hi < low[k] || lo > high[k]
		}
		if out {
			continue
		}
		records = append(records, contacts.MeshRecord{A: keep(r.A), B: keep(r.B), C: keep(r.C), W0: keep(r.W0), W1: keep(r.W1), W2: keep(r.W2),
			Mask: r.Mask, Surface: r.Surface})
	}
	if len(records) == 0 {
		return nil
	}
	return contacts.NewMeshShape(vertices, records, m.Mask, nil, contacts.V3{1, 1, 1})
}

// shapeJSON is one engine shape as the client's map test rebuilds it (mover.rs MapShape).
func shapeJSON(s *contacts.StaticShape) map[string]any {
	out := map[string]any{"kind": s.Kind}
	if s.Frame != nil {
		out["t"], out["q"] = s.Frame.T, s.Frame.Q
	}
	switch g := s.Geometry.(type) {
	case *contacts.Hull:
		edges := make([][4]int, len(g.Edges))
		for i, e := range g.Edges {
			edges[i] = [4]int{e.Twin, e.Origin, e.Face, e.Next}
		}
		out["hull"] = map[string]any{"centroid": g.Centroid, "vertices": g.Vertices, "planes": g.Planes, "faces": g.Faces, "edges": edges, "mask": g.Mask}
	case *contacts.MeshShape:
		records := make([][8]int32, len(g.Records()))
		for i, r := range g.Records() {
			records[i] = [8]int32{r.A, r.B, r.C, r.W0, r.W1, r.W2, int32(r.Mask), int32(r.Surface)}
		}
		out["mesh"] = map[string]any{"vertices": g.Vertices, "raw": g.Raw, "scale": g.Scale, "mask": g.Mask, "records": records}
	case *contacts.Capsule:
		out["capsule"] = map[string]any{"a": g.A, "b": g.B, "radius": g.Radius, "mask": g.Mask}
	case *contacts.Sphere:
		out["sphere"] = map[string]any{"centre": g.Centre, "radius": g.Radius, "mask": g.Mask}
	}
	return out
}

const (
	mapPieceHalf  = 16.0 // metres of the box around the start (x, z); the walk covers about 7 m
	mapPieceLevel = 0.95 // ground normal y the start and the 6 m point need
)

func mapStart(w *collision.World, low, high [3]float64) ([3]float64, bool) {
	level := func(x, z float64) (float64, bool) {
		g, ok := w.Ground(x, z, high[1], low[1], collision.Team0)
		return g.Y, ok && g.Normal[1] >= mapPieceLevel
	}
	if at := os.Getenv("OW_MOVER_MAP_AT"); at != "" {
		var x, z, top float64
		if n, _ := fmt.Sscanf(at, "%g,%g,%g", &x, &z, &top); n == 3 { // x,z,top: the highest ground under top (a lower floor)
			high[1] = top
		}
		if _, err := fmt.Sscanf(at, "%g,%g", &x, &z); err == nil {
			if y, ok := level(x, z); ok {
				return [3]float64{x, y, z}, true
			}
		}
		return [3]float64{}, false
	}
	cx, cz := math.Round((low[0]+high[0])/2), math.Round((low[2]+high[2])/2)
	for r := 0; r < 400; r++ {
		for i := -r; i <= r; i++ {
			for j := -r; j <= r; j++ {
				if max(abs(i), abs(j)) != r {
					continue
				}
				x, z := cx+float64(i), cz+float64(j)
				y, ok := level(x, z)
				if !ok {
					continue
				}
				if y2, ok := level(x+6, z); ok && math.Abs(y2-y) < 0.5 {
					return [3]float64{x, y, z}, true
				}
			}
		}
	}
	return [3]float64{}, false
}

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

func TestDumpMoverMapGolden(t *testing.T) {
	dir, path := os.Getenv("OW_MOVER_GOLDEN"), os.Getenv("OW_MOVER_MAP")
	if dir == "" || path == "" {
		t.Skip("OW_MOVER_GOLDEN or OW_MOVER_MAP not set")
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := collision.Unpack(blob)
	if err != nil {
		t.Fatal(err)
	}
	all, masks, surfaces := cache.ProbeTriangles(nil)
	low, high := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, tr := range all {
		for k := 0; k < 9; k++ {
			low[k%3], high[k%3] = min(low[k%3], tr[k]), max(high[k%3], tr[k])
		}
	}
	whole := collision.NewWorld(all, masks, surfaces, cache.Header.Name, nil)
	start, ok := mapStart(whole, low, high)
	if !ok {
		t.Fatal("no level start column")
	}
	var tris []collision.Triangle9
	var pm, ps []uint16
	for n, tr := range all {
		lo := [3]float64{min(tr[0], tr[3], tr[6]), min(tr[1], tr[4], tr[7]), min(tr[2], tr[5], tr[8])}
		hi := [3]float64{max(tr[0], tr[3], tr[6]), max(tr[1], tr[4], tr[7]), max(tr[2], tr[5], tr[8])}
		if hi[0] < start[0]-mapPieceHalf || lo[0] > start[0]+mapPieceHalf || hi[2] < start[2]-mapPieceHalf || lo[2] > start[2]+mapPieceHalf ||
			hi[1] < start[1]-mapPieceHalf || lo[1] > start[1]+mapPieceHalf {
			continue
		}
		tris, pm, ps = append(tris, tr), append(pm, masks[n]), append(ps, surfaces[n])
	}
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	data := DefaultData()
	w := collision.NewWorld(tris, pm, ps, cache.Header.Name, nil)
	m := ms.New(start, 16384, w, data, collision.Team0)
	sc := mapScenario{goldenScenario: goldenScenario{Name: "map", Triangles: tris, Start: start, Yaw: 16384, Commands: goldenCommands()},
		Map: cache.Header.Name, Masks: pm, Surfaces: ps}
	run := func(m *Mover, sc *mapScenario) {
		prev := uint32(0)
		for _, gc := range sc.Commands {
			c := commands.Command{Frame: uint32(gc.Frame), Follows: prev, Forward: gc.Forward, Right: gc.Right, Yaw: gc.Yaw,
				Buttons: gc.Buttons, Subframe: commands.NoSubframe}
			prev = c.Frame
			m.Step(c, world.TickSeconds, gc.Frame)
			sc.Ticks = append(sc.Ticks, goldenTick{Frame: gc.Frame, Pos: m.Position, Vel: m.Velocity, Flags: m.flags,
				Spring: m.spring, SpringSpeed: m.springSpeed})
		}
	}
	run(m, &sc)
	// The same walk in the map's own engine world cut to the piece: its polytopes (hullOf), meshes and props.
	low2 := [3]float64{start[0] - mapPieceHalf, start[1] - mapPieceHalf, start[2] - mapPieceHalf}
	high2 := [3]float64{start[0] + mapPieceHalf, start[1] + mapPieceHalf, start[2] + mapPieceHalf}
	found := cache.EngineWorld(map[int]bool{0: true}).Query(low2, high2)
	sort.Slice(found, func(i, j int) bool { return found[i].Order < found[j].Order })
	var shapes []*contacts.StaticShape
	hulls := sc
	hulls.Name, hulls.Ticks = "map_hulls", nil
	for _, s := range found {
		g := s.Geometry
		if mesh, ok := g.(*contacts.MeshShape); ok && s.Frame == nil {
			cut := cutMesh(mesh, low2, high2)
			if cut == nil {
				continue
			}
			g = cut
		}
		shape := contacts.NewStaticShape(g, s.Frame, len(shapes))
		shapes = append(shapes, shape)
		hulls.Shapes = append(hulls.Shapes, shapeJSON(shape))
	}
	mh := ms.New(start, 16384, collision.NewWorld(tris, pm, ps, cache.Header.Name, contacts.NewStaticWorld(shapes)), data, collision.Team0)
	run(mh, &hulls)
	t.Logf("map %s: %d of %d triangles, %d engine shapes, start %v", cache.Header.Name, len(tris), len(all), len(shapes), start)
	b, err := json.Marshal(map[string]any{"scenarios": []mapScenario{sc, hulls}})
	if err != nil {
		t.Fatal(err)
	}
	name := "mover_map_golden.json" // OW_MOVER_MAP_OUT names another file (the piece at a polytope: mover_map_hulls_golden.json)
	if out := os.Getenv("OW_MOVER_MAP_OUT"); out != "" {
		name = out
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
