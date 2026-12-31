// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// Test-only shim (pe2): main's match-test helper names mapped onto this branch's harness, so main's hero test files
// (*_main_test.go, copied from origin/main) compile with as few edits as possible. No server code bends to these.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
)

// Hero GUIDs as main's heroids_test.go / bench_test.go name them.
const (
	turnAround = 32768 // yaw units for half a turn
)

// block is an axis-aligned box of the test stage: x0, x1, y0, y1, z0, z1 (main's stage_test.go).
type block [6]float64

// stageFloor is the floor the stage always has: its top at y = 1, where the bench's flat floor is.
var stageFloor = block{-400, 400, 0, 1, -400, 400}

func blockTriangles(b block) []collision.Triangle9 {
	var corners [8][3]float64
	k := 0
	for _, x := range []float64{b[0], b[1]} {
		for _, y := range []float64{b[2], b[3]} {
			for _, z := range []float64{b[4], b[5]} {
				corners[k] = [3]float64{x, y, z}
				k++
			}
		}
	}
	var out []collision.Triangle9
	for _, f := range [][4]int{{0, 1, 3, 2}, {4, 6, 7, 5}, {0, 4, 5, 1}, {2, 3, 7, 6}, {0, 2, 6, 4}, {1, 5, 7, 3}} {
		a, b, c, d := corners[f[0]], corners[f[1]], corners[f[2]], corners[f[3]]
		out = append(out, collision.Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2]},
			collision.Triangle9{a[0], a[1], a[2], c[0], c[1], c[2], d[0], d[1], d[2]})
	}
	return out
}

// stageLibrary is a collision library whose world for the game's map is the floor and the blocks.
func stageLibrary(t testing.TB, game catalog.GameMap, blocks ...block) *collision.Library {
	t.Helper()
	var triangles []collision.Triangle9
	for _, b := range append([]block{stageFloor}, blocks...) {
		triangles = append(triangles, blockTriangles(b)...)
	}
	masks := make([]uint16, len(triangles))
	for i := range masks {
		masks[i] = collision.Kept
	}
	soup := collision.SoupMesh(triangles, masks, make([]uint16, len(triangles)))
	mesh := props.Shape{Kind: props.Mesh}
	for _, v := range soup.Vertices {
		mesh.Vertices = append(mesh.Vertices, props.Vec(v))
	}
	for _, r := range soup.Records() {
		mesh.Records = append(mesh.Records, props.Record{A: r.A, B: r.B, C: r.C, W0: r.W0, W1: r.W1, W2: r.W2, Mask: r.Mask, Surface: r.Surface})
	}
	blob, err := collision.Pack("stage", []props.Shape{mesh}, nil, map[string]any{"map": "0x0"}, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04X.col", game.MapGUID&0xFFFFFFFF)), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	// pe5: the stock world reads the made entities' models (a turret's, a barrier's) from the install, as modelFloorLibrary
	// does; without them a made entity has no shapes (madeBody false) and no shot meets it.
	withGame, graphs := false, (*graph.Store)(nil)
	if gamedatatest.GameIfAny(t) != "" {
		withGame, graphs = true, gamedatatest.Graphs(t)
	}
	library := libraryBeside(t, dir, withGame, graphs)
	mode := game.ModeGUID
	if library.WorldFor(game.MapGUID, game.Name, false, &mode) == nil {
		t.Fatal("the stage's collision did not load")
	}
	return library
}

// newBench is a bench over the shared deps as they are.
func newBench(t testing.TB, game catalog.GameMap) *bench { return newBenchWith(t, game, nil) }

// newSceneOn is main's scene on a stage of blocks (nil: the flat floor); the title (main's transcript name) is unused.
func newSceneOn(t *testing.T, title string, sizes [2]int, stage []block, who ...sceneHero) *scene {
	t.Helper()
	_ = title
	var extra func(*Deps)
	if stage != nil {
		library := stageLibrary(t, practice(sizes), stage...)
		extra = func(d *Deps) { d.Collision = library }
	}
	s := newSceneTuned(t, sizes, extra, who...)
	s.liveLoop()
	return s
}

// liveLoop stands in for what the live frame loop does each tick and main's scene did: each client acknowledges every
// create and frame it was sent (the transport's Arrived: another body's statescript goes to a client only after its
// create arrived, observers.Created/Has), and gets the frame's movement records (RemoteMovements, which mark another
// player's body seen: projectiles.go sends a shot to a non-owner only for a seen shooter). pe6: without either, neither
// client of a two-client scene had the other's body (its create was sent, never acked nor moved), so nothing reached it.
func (s *scene) liveLoop() {
	s.acked = map[*Player]int{}
	prev := s.a.onTick
	s.a.onTick = func() {
		if prev != nil {
			prev()
		}
		for _, p := range s.order {
			s.a.m.RemoteMovements(p)
			s.ack(p)
		}
	}
	s.a.onTick()
}

// benchHealthOf is main's healthOf(a *bench, p) (ours names healthOf for the scene).
func benchHealthOf(a *bench, p *Player) float64 { return a.m.combat.VitalsOf(p).Total() }

// play sends the player's commands (aimed along +z) for seconds, with the buttons held on the first one only.
func (a *bench) play(p *Player, buttons int, seconds float64) {
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < int(seconds/0.016); i++ {
		b := 0
		if i == 0 {
			b = buttons
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: b, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

// hold sends the commands with the buttons held on each, for seconds, and returns the player's health after each.
func (a *bench) hold(p *Player, buttons int, seconds float64) []float64 {
	frame := uint32(300000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	var health []float64
	for i := 0; i < int(seconds/0.016); i++ {
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Subframe: commands.NoSubframe}})
		a.run(0.016)
		health = append(health, benchHealthOf(a, p))
	}
	return health
}

// commandsOf is the last command frame a player sent, from 400000 for one who sent none.
func commandsOf(p *Player) uint32 {
	if p.lastCommand == nil {
		return 400000
	}
	return p.lastCommand.Frame
}

// ultOf is the player's ultimate charge.
func ultOf(p *Player) float64 { return ultCharge(p.bodyScript) }

// ack tells the streams of what the client was sent that it arrived (the bench has no transport).
func ack(box *testBox, done *int) {
	for ; *done < len(box.entities); *done++ {
		u := box.entities[*done]
		if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
			a.Arrived(u.ChunkLast)
		}
	}
}

// outOfSpawnRoom moves a player 30 m along +z, out of the practice range's spawn room of the team (the room 0D62 holds
// 0x723 on the bodies inside; the mode body graph 0C8E n35's ModifyHealth heals an ally there and kills an enemy). Main's
// scenes stood at the spawn, so an enemy beside the hero died on his first own command frame and every damage test
// measured a dead target.
func outOfSpawnRoom(p *Player) {
	q := p.mover.Position
	p.mover.Relocate([3]float64{q[0], q[1], q[2] + 30})
}
