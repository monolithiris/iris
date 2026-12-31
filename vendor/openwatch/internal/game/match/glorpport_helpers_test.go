// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// Test-only shim for the Doomfist tests ported from glorp-doom (doomfist_test.go, doomfist_knock_test.go,
// doomfist_replay_test.go, carried_test.go, from glorp-doom's tree at the same paths): glorp-doom's match-test helpers
// that main does not have, written onto main's harness (mainport_helpers_test.go, library_shared_test.go). No server code
// bends to these.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/logx"
)

// stateOn is the state of the first instance of a graph on a component, nil for none (glorp-doom's spawnframe_test.go).
func stateOn(c *runtime.Component, graph, index int) *runtime.State {
	for _, inst := range c.Instances() {
		if inst.Graph.Index == graph {
			return inst.State(index)
		}
	}
	return nil
}

// installedGamePathFile is a file that names the game's, for the tests that read the game's models
// (glorp-doom's install_test.go, on main's gamedatatest.Game, which skips where the game is not).
func installedGamePathFile(t testing.TB) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(file, []byte(gamedatatest.Game(t)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// near3 reports whether two points are within slack on every axis (glorp-doom's solids_carrier_test.go).
func near3(a, b [3]float64, slack float64) bool {
	return math.Abs(a[0]-b[0]) <= slack && math.Abs(a[1]-b[1]) <= slack && math.Abs(a[2]-b[2]) <= slack
}

// stageLibraryNotGround is stageLibraryWith with blocks whose surfaces no body stands on (collision.NotGround) as well.
func stageLibraryNotGround(t testing.TB, game catalog.GameMap, triangles []collision.Triangle9, notGround []block,
	blocks ...block) *collision.Library {
	t.Helper()
	for _, b := range append([]block{stageFloor}, blocks...) {
		triangles = append(triangles, blockTriangles(b)...)
	}
	surfaces := make([]uint16, len(triangles))
	for _, b := range notGround {
		tris := blockTriangles(b)
		triangles = append(triangles, tris...)
		for range tris {
			surfaces = append(surfaces, collision.NotGround)
		}
	}
	masks := make([]uint16, len(triangles))
	for i := range masks {
		masks[i] = collision.Kept
	}
	return stageLibraryOf(t, game, triangles, masks, surfaces)
}

// stageLibraryOf is a stage of these triangles, each with its category mask and surface.
func stageLibraryOf(t testing.TB, game catalog.GameMap, triangles []collision.Triangle9, masks, surfaces []uint16) *collision.Library {
	t.Helper()
	soup := collision.SoupMesh(triangles, masks, surfaces)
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

// pickBody is pick, then the frames until the hero's body is made: on a map whose mode runs its controller graph (main's
// s199) the controller makes the body some frames after the pick, where glorp-doom's match made it at the pick.
func (a *bench) pickBody(p *Player, hero uint64) {
	a.t.Helper()
	a.pick(p, hero)
	for i := 0; i < 2000 && p.bodyScript == nil; i++ {
		a.run(0.016)
	}
	if p.bodyScript == nil {
		a.t.Fatalf("%s has no body 32 s after the pick", p.name)
	}
}

// replayCollision is the Practice Range's real collision (glorp-doom's replay_test.go helper), on main's simLibrary: the
// repository's built maps, built from the install when missing. The test is skipped when there is none.
func replayCollision(t *testing.T) *collision.Library {
	t.Helper()
	library := simLibrary(t, testDeps(t))
	game := practice([2]int{1, 1})
	mode := game.ModeGUID
	if library.WorldFor(game.MapGUID, game.Name, true, &mode) == nil {
		t.Skip("no Practice Range collision")
	}
	return library
}

// moveToOf is the body's StateMoveTo that is on (glorp-doom's BodyScript.MoveTo), nil for none.
func moveToOf(p *Player) *runtime.State {
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, state := range inst.States() {
			if state.Active && state.Node.Class == "STUStatescriptStateMoveTo" {
				return state
			}
		}
	}
	return nil
}

// commandBatch is one line of glorp-doom's command log (its match.CommandBatch): the commands one TakeCommands kept for a
// player with a body, the match's tick they came in, and where the player's mover stood and moved before them.
type commandBatch struct {
	Wall     string             `json:"wall"` // the wall clock, 15:04:05.000
	Tick     int                `json:"tick"`
	Player   string             `json:"player"`
	Hero     uint64             `json:"hero"`
	Position [3]float64         `json:"pos"`
	Velocity [3]float64         `json:"vel"`
	Commands []commands.Command `json:"cmds"`
}

// readCommandLog reads the batches of one player in the window ("" for the first player, the whole log), up to a change
// of hero (glorp-doom's replay_test.go).
func readCommandLog(t *testing.T, path, player, from, to string) []commandBatch {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var out []commandBatch
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		var b commandBatch
		if err := json.Unmarshal(scanner.Bytes(), &b); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if player == "" {
			player = b.Player
		}
		if b.Player != player || from != "" && b.Wall[:8] < from || to != "" && b.Wall[:8] > to || len(b.Commands) == 0 {
			continue
		}
		if len(out) > 0 && b.Hero != out[0].Hero {
			break // the hero changed: replay one hero's stretch
		}
		out = append(out, b)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatalf("%s: no batches of %q between %q and %q", path, player, from, to)
	}
	return out
}

// replay gives a bench match on the Practice Range the batches' player and plays them (glorp-doom's replay_test.go): their
// hero, put where the first batch found it, takes the same commands at the same ticks; after, when not nil, runs after
// each batch.
func replay(t *testing.T, batches []commandBatch, log logx.Logger, after func(int, *Player)) *Player {
	library := replayCollision(t)
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Collision = library
		d.Log = log
	})
	p := a.join(1, batches[0].Player, 0)
	a.spawn(p)
	a.pickBody(p, batches[0].Hero)
	a.run(1)
	p.mover.Relocate(batches[0].Position)
	p.mover.Velocity = batches[0].Velocity
	ticks := 0
	for i, b := range batches {
		target := b.Tick - batches[0].Tick
		for limit := min(target, ticks+300); ticks < limit; ticks++ { // a long gap (a pause, a stall) plays at most 5 s
			a.run(0.016)
		}
		ticks = max(ticks, target)
		p.TakeCommands(b.Commands)
		if after != nil {
			after(i, p)
		}
	}
	a.run(0.5)
	return p
}

// shotRead and readShot: glorp-doom symmetra_test.go.
// shotRead is a shot record as a client reads it: the volley it names (instance, state, activation and volley counter,
// the record's key) and whether it lists projectile entities.
type shotRead struct {
	instance, state, activation, volleys int
	ids                                  bool
}

// readShot reads the first shot record of a shooter's ch2 (projectiles.ShotEvents, WriteShot); false for none, or for one
// of another form.
func readShot(raw []byte) (shotRead, bool) {
	s, _, ok := readShotLaid(raw)
	return s, ok
}

// shotLaid is what a shot record gives the client to lay the shot's projectiles by: its spread in radians, its aim and how many it names.
type shotLaid struct {
	cone  float64
	aim   [3]float64
	count int
}

func readShotLaid(raw []byte) (s shotRead, laid shotLaid, ok bool) {
	r := bits.NewReader(raw)
	if events, record := r.Bit(), r.Bit(); !events || !record {
		return s, laid, false
	}
	r.VarB()      // its frame
	if !r.Bit() { // the shot counter
		r.Bits(4)
	} else if r.Bits(8) == 0xFF {
		r.Bits(32)
	}
	if r.Bit() { // the spread
		laid.cone = float64(math.Float32frombits(uint32(r.Bits(32))))
	}
	if r.Bit() { // another form
		return s, laid, false
	}
	s.instance = int(r.WU16())
	s.state = int(r.WU16())
	s.activation = int(r.Bits(6))
	if s.volleys = 1; !r.Bit() { // a bit for one
		s.volleys = int(r.WU16())
	}
	r.WU16() // rec+0x20
	for range 3 {
		r.F32() // the origin
	}
	yaw := (float64(r.Bits(16)) - 0x8000) * math.Pi / 0x8000
	pitch := (float64(r.Bits(16)) - 0x8000) * math.Pi / 0x10000
	laid.aim = [3]float64{math.Sin(yaw) * math.Cos(pitch), math.Sin(pitch), math.Cos(yaw) * math.Cos(pitch)}
	if s.ids = r.Bit(); s.ids {
		laid.count = int(r.WU16())
	}
	return s, laid, r.Err() == nil
}
