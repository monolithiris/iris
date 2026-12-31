// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// The ball form's slam (graph 0x160A) asks two entity variables the owner's client predicts with and the server's frames
// carry: the in-the-air bit #417 (the switch n1, st1, begins the slam's branch only in the air) and the floor ray #2413
// (n95, st38: a ray of the filter asset 0x...2C straight down from the body's STUConfigVarGetEntityBasePosition point lifted 0.25, 3.5 m long,
// synced to the client; the switch n96 disables the slam while it hits). The elimination scorer 01D8 lists its own #417 and
// #2413 server-only, and the server kept both from the owner by that list (an entity variable was kept when any graph of the
// body listed its number), so the client's own in-the-air bit and floor ray were never confirmed and the slam did not go.
// After commit caea729b (the m_serverOnlyVars lists name graphs' own instance variables) and its slam test
// TestTheBallsPiledriverIsEnabledOnlyHighOverTheFloor (3aadf673): 1 m over the floor the ray hits and the press does nothing,
// 4 m over it the ray hits nothing and the press begins the slam, and the client has both variables as the server does.
func TestTheOwnersFramesCarryTheSlamsAirAndFloorRay(t *testing.T) {
	t.Parallel()
	const (
		ballGraph  = 0x160A
		ballHero   = guidname.HeroWreckingBall
		enabled    = 0  // n0, the stack of #9570 AbilityEnabled
		disabled   = 40 // n98, the stack of UXAbilityDisabled while the ray hits
		slamming   = 15 // n38, the stack of Ability4Active the Ability n54 begins when it runs
		inAir      = 417
		floorRay   = 2413
		btnCrouch  = 0x80 // logical button 12, the Ability's m_startButton
		lowHeight  = 1.0
		highHeight = 4.0
	)
	for _, c := range []struct {
		height float64
		slams  bool
	}{{lowHeight, false}, {highHeight, true}} {
		game := practice([2]int{1, 0})
		library := floorLibrary(t, game)
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "Ball", 0)
		s.order = append(s.order, p)
		v := viewOf(t, s.a, p) // before the spawn, so that the view has the body's create
		s.a.spawn(p)
		drive := ackedDrive(s, p)
		s.a.pick(p, ballHero)
		drive(1, nil)
		at := p.mover.Position
		p.mover.Relocate([3]float64{at[0], at[1] + c.height, at[2]})
		drive(0.3, nil) // the owner's chunks reach its client some ticks apart
		if !p.mover.Airborne() {
			t.Fatalf("%.0f m: the ball is not in the air", c.height)
		}
		if got := v.Var(p.body, 0, inAir); got == nil || !expr.Truthy(got) {
			t.Errorf("%.0f m over the floor: the client has the in-the-air #%d %v, want true", c.height, inAir, got)
		}
		// the ray's output is linked by its begin: the client reads its own cast through the binding, over a base the
		// graph sets itself (pos 97)
		if got := p.bodyScript.Comp.EntityVar(floorRay, false); got == nil || expr.Truthy(got.Value()) == c.slams {
			t.Errorf("%.0f m over the floor: the server has the floor ray #%d %v, want %v", c.height, floorRay, got.Value(), !c.slams)
		}
		if sent, ok := p.bodyScript.Snapshot().Vars.Get(driver.VarKey{0, floorRay}); !ok || len(sent.Bindings) == 0 {
			t.Errorf("%.0f m over the floor: the floor ray #%d goes as %+v (%v), want its binding to the ray", c.height, floorRay, sent, ok)
		}
		if on := v.State(p.body, ballGraph, disabled); on == c.slams {
			t.Errorf("%.0f m over the floor: the client has the disabling st%d %v, want %v", c.height, disabled, on, !c.slams)
		}
		if on := v.State(p.body, ballGraph, enabled); on != c.slams {
			t.Errorf("%.0f m over the floor: the client has the enabling st%d %v, want %v", c.height, enabled, on, c.slams)
		}
		p.mover.Relocate([3]float64{at[0], at[1] + c.height, at[2]}) // back up from the fall, for the press
		drive(0.3, &input{buttons: btnCrouch})
		if began := len(v.Edges(p.body, ballGraph, slamming)) > 0; began != c.slams {
			t.Errorf("%.0f m over the floor: the press began the slam (st%d) %v, want %v", c.height, slamming, began, c.slams)
		}
	}
}

// ackedDrive drives a scene's one player tick by tick, its client acknowledging every update at once (so that the owner's
// frames go: the full frame waits for the create's acknowledgement and each delta goes from the last one acknowledged). in
// nil: no input; its buttons are on the first tick only.
func ackedDrive(s *scene, p *Player) func(seconds float64, in *input) {
	acked := 0
	ack := func() {
		box := s.a.boxes[p]
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
					a.Arrived(u.ChunkLast)
				}
			}
		}
	}
	return func(seconds float64, in *input) {
		for i := 0; i < int(seconds/0.016); i++ {
			var now input
			if in != nil && i == 0 {
				now = *in
			}
			s.drive(0.016, actor{p, steady(now)})
			ack()
		}
	}
}

// floorLibrary is a collision library whose world for the game's map is one flat floor, its top at y = 1 (where the bench's
// flat floor is), loaded from a cache file written for the purpose before the match asks for it, after
// stage_test.go: the bench's own deps have no collision, so its body scripts cast no rays.
func floorLibrary(t testing.TB, game catalog.GameMap) *collision.Library {
	return solidLibrary(t, game, nil)
}

// solidLibrary is floorLibrary with more hull triangles over it (a wall: both windings of each quad's two triangles, so that it is
// met from either side whatever the mesh culls).
func solidLibrary(t testing.TB, game catalog.GameMap, extra []collision.Triangle9) *collision.Library {
	t.Helper()
	return solidLibraryWith(t, game, extra, "", nil)
}

// solidLibraryWith is solidLibrary that reads the models of the entities the graphs make from the game install the file names
// (collision.Library.EntityShapes); "" and nil read none.
func solidLibraryWith(t testing.TB, game catalog.GameMap, extra []collision.Triangle9, gamePathFile string, graphs *graph.Store) *collision.Library {
	t.Helper()
	const lo, hi = -400.0, 400.0
	top := [4][3]float64{{lo, 1, lo}, {lo, 1, hi}, {hi, 1, hi}, {hi, 1, lo}}
	triangles := []collision.Triangle9{
		{top[0][0], top[0][1], top[0][2], top[1][0], top[1][1], top[1][2], top[2][0], top[2][1], top[2][2]},
		{top[0][0], top[0][1], top[0][2], top[2][0], top[2][1], top[2][2], top[3][0], top[3][1], top[3][2]},
	}
	triangles = append(triangles, extra...)
	const static = 0x04 // the bit a real map's hull walls carry beside the shots' (the 0x...2C category 0x1FDF has both)
	masks := make([]uint16, len(triangles))
	for i := range masks {
		masks[i] = collision.Kept | static
	}
	soup := collision.SoupMesh(triangles, masks, make([]uint16, len(triangles)))
	mesh := props.Shape{Kind: props.Mesh}
	for _, v := range soup.Vertices {
		mesh.Vertices = append(mesh.Vertices, props.Vec(v))
	}
	for _, r := range soup.Records() {
		mesh.Records = append(mesh.Records, props.Record{A: r.A, B: r.B, C: r.C, W0: r.W0, W1: r.W1, W2: r.W2, Mask: r.Mask, Surface: r.Surface})
	}
	blob, err := collision.Pack("floor", []props.Shape{mesh}, nil, map[string]any{"map": "0x0"}, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04X.col", game.MapGUID&0xFFFFFFFF)), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	library := libraryBeside(t, dir, gamePathFile != "", graphs) // no map is built: the floor's cache is there
	mode := game.ModeGUID
	if library.WorldFor(game.MapGUID, game.Name, false, &mode) == nil {
		t.Fatal("the floor's collision did not load")
	}
	return library
}
