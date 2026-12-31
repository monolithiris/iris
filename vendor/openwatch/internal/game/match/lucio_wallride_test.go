// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// Lúcio's wall ride, ported from main's lucio_test.go (#64) onto our wall controller (mover/wallclimb.go: the client's
// mover modifier class 3, ctor, hung by the wall state STUStatescriptStateWallMove). Main runs the ride
// as a separate controller; ours is the one machine for the climb and the ride, so the ride is its status 4.

const (
	luJump       = 0x40 // logical button 11
	luCrouch     = 0x80 // logical button 12
	luRideStatus = 4    // the controller block's status while it rides (world.ClimbBlock)
	luTick       = 0.016
	luRunYaw     = 8192 // along +x? a quarter turn: along the wall's face
	luRunSpeed   = 5.5
)

// luBlock is an axis-aligned box of the test stage: x0, x1, y0, y1, z0, z1.
type luBlock [6]float64

// luWall is main's wallStage: a wall 20..90 along x, 1..40 high, its face at z = 52.
var luWall = []luBlock{{20, 90, 1, 40, 52, 53}}

func luTriangles(b luBlock) []collision.Triangle9 {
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

// luStage is a collision library whose world for the game's map is a floor (top at y = 1) and the blocks.
func luStage(t testing.TB, game catalog.GameMap, blocks ...luBlock) *collision.Library {
	t.Helper()
	var triangles []collision.Triangle9
	for _, b := range append([]luBlock{{-400, 400, 0, 1, -400, 400}}, blocks...) {
		triangles = append(triangles, luTriangles(b)...)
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
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, "", nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := game.ModeGUID
	if library.WorldFor(game.MapGUID, game.Name, false, &mode) == nil {
		t.Fatal("the stage's collision did not load")
	}
	return library
}

func luScene(t *testing.T) (*scene, *Player) {
	t.Helper()
	library := luStage(t, practice([2]int{1, 0}), luWall...)
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = library }, sceneHero{"Lucio", guidname.HeroLucio, 0})
	return s, s.order[0]
}

func luRiding(p *Player) bool {
	b := p.mover.ClimbBlock()
	return b != nil && b.Status == luRideStatus
}

// Enabling backwards wall ride makes the client send a second 21604. Both the ride (0x263 n14)
// and Hold for Crossfade (0x266 n46) read options from the first message.
func TestLucioBackwardsWallRideKeepsHoldForCrossfade(t *testing.T) {
	t.Parallel()
	bars := heroOptionEntry(0, 0x0D80000000002090, 0x0D80000000002092)
	hold := heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioHoldForCrossfade, 1)
	backwards := heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioBackwardsWallRide, 1)
	jump := heroOptionEntry(guidname.HeroLucio, guidname.IdentifierLucioWallJumpOnRelease, 0)
	boosters := heroOptionEntry(guidname.HeroDVa, guidname.IdentifierDVaHoldBoosters, 1)
	for _, enabled := range []bool{false, true} {
		s, p := luScene(t)
		s.a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{bars, hold, jump, boosters}, "+0x90": true, "+0x91": true})
		drive := func(ticks, buttons int) {
			// Turn around and back into the same wall as luAtTheWall.
			s.drive(float64(ticks)*luTick, actor{p, steady(input{forward: -127, yaw: luRunYaw + 32768, buttons: buttons, held: true})})
		}
		speed := func() float64 { return math.Hypot(p.mover.Velocity[0], p.mover.Velocity[2]) }
		drive(22, 0)
		healing := speed()
		if enabled {
			s.a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{bars, hold, backwards, jump}, "+0x90": true, "+0x91": false})
			s.a.m.HeroOptions(p, jamcodec.Message{"+0x78": []any{boosters}, "+0x90": false, "+0x91": true})
		}
		drive(35, btnShift)
		if got, want := speed(), 1.25*healing; math.Abs(got-want) > 0.05 {
			t.Errorf("backwards %v: held Crossfade gave %v m/s, want %v", enabled, got, want)
		}
		drive(32, 0)
		if got := speed(); math.Abs(got-healing) > 0.05 {
			t.Errorf("backwards %v: released Crossfade gave %v m/s, want %v", enabled, got, healing)
		}
		drive(96, 0)
		drive(90, luJump)
		if got := luRiding(p); got != enabled {
			t.Errorf("backwards %v: riding %v while moving backwards", enabled, got)
		}
	}
}

// luAtTheWall runs Lúcio along the wall, then holds jump for held ticks; riding is the tick the ride started (-1: never).
func luAtTheWall(t *testing.T, held int) (*scene, *Player, int) {
	s, l := luScene(t)
	s.drive(112*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	riding := -1
	for i := 0; i < held; i++ {
		s.drive(luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump})})
		if riding < 0 && luRiding(l) {
			riding = i
		}
	}
	return s, l, riding
}

// Jump held into a wall in the air takes him onto it; he runs along it at his speed with the wall's bonus
// (5.5 x (1 + 0.25 speed song + 0.3 on the wall)), above the ground, attached.
func TestLucioRidesAWallWhileJumpIsHeld(t *testing.T) {
	t.Parallel()
	_, l, riding := luAtTheWall(t, 90)
	if riding < 0 || riding > 40 {
		t.Fatalf("Lúcio reached the ride after %d ticks of jump held into the wall, want within 40", riding)
	}
	if !luRiding(l) || !l.mover.ClimbAttached() {
		t.Fatalf("after 90 ticks Lúcio is not on the wall: block %+v", l.mover.ClimbBlock())
	}
	along := math.Hypot(l.mover.Velocity[0], l.mover.Velocity[2])
	if math.Abs(along-luRunSpeed*1.55) > 0.05 {
		t.Errorf("Lúcio rides at %v m/s, want %v", along, luRunSpeed*1.55)
	}
	if l.mover.Position[1] < 2 {
		t.Errorf("Lúcio rides at %v m, want above 2 m (he jumped from 1 m)", l.mover.Position[1])
	}
}

// With "wall jump on release" (#32856) at its default (on), letting go of jump on the wall jumps him off: 1.15 jump speeds.
// The jump-off comes on the 3rd tick after the release: the wall-ride graph's switches read TrackMovement's IsWallMoving
// (0x10C n79/n112/n122), which sees the command's own step (match.bodyCommand); the speed is checked on that tick (it
// falls 0.28 m/s a tick after).
func TestLucioJumpsOffTheWallOnReleaseByDefault(t *testing.T) {
	t.Parallel()
	s, l, _ := luAtTheWall(t, 90)
	s.drive(3*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	if luRiding(l) {
		t.Fatalf("Lúcio still rides the wall after jump was let go")
	}
	if want := 1.15 * l.mover.Values().JumpSpeed; math.Abs(l.mover.Velocity[1]-want) > 0.3 {
		t.Errorf("the jump-off on release: vertical speed %v, want about %v", l.mover.Velocity[1], want)
	}
}

// Crouch on the wall leaves it (0263 pos 108); with jump held through the 0.2 s wait and let go after, no jump-off.
func TestLucioLeavesTheWallWithCrouchAndNoJump(t *testing.T) {
	t.Parallel()
	s, l, _ := luAtTheWall(t, 90)
	s.drive(4*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump | luCrouch})})
	if luRiding(l) {
		t.Fatalf("Lúcio still rides the wall with crouch held")
	}
	s.drive(16*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump | luCrouch})})
	s.drive(4*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	if jump := 1.15 * l.mover.Values().JumpSpeed; l.mover.Velocity[1] > jump/2 {
		t.Errorf("crouch let go of the wall with the jump-off: vertical speed %v", l.mover.Velocity[1])
	}
}

// Brushing a wall on the ground is no wall contact: no ride, no wall bonus.
func TestLucioOnTheGroundAtAWallHasNoWallContact(t *testing.T) {
	t.Parallel()
	s, l := luScene(t)
	s.drive(3.0, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	if l.mover.Airborne() || l.mover.ClimbAttached() {
		t.Fatalf("Lúcio along the wall on the ground: airborne %v, attached %v", l.mover.Airborne(), l.mover.ClimbAttached())
	}
	if speed := math.Hypot(l.mover.Velocity[0], l.mover.Velocity[2]); speed > luRunSpeed*1.25+0.05 {
		t.Errorf("Lúcio along the wall on the ground moves at %v m/s, more than the speed song's %v", speed, luRunSpeed*1.25)
	}
}

// With "wall jump on release" (#32856, 01C.8058) off, letting go of jump leaves the wall and a press of jump then pushes
// him off at 1.15 jump speeds (the option reaches his body as the client's 21604 sets it, herooptions.go).
func TestLucioJumpsOffTheWall(t *testing.T) {
	t.Parallel()
	s, l, _ := luAtTheWall(t, 90)
	l.heroOptions = heroOptions{guidname.HeroLucio: {32856: 0}}
	s.a.m.applyHeroOptions(l, l.bodyScript)
	s.drive(4*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	if luRiding(l) {
		t.Fatalf("Lúcio still rides the wall after jump was let go")
	}
	if jump := 1.15 * l.mover.Values().JumpSpeed; l.mover.Velocity[1] > jump/2 {
		t.Fatalf("with the option off, letting go jumped him off: vertical speed %v", l.mover.Velocity[1])
	}
	s.drive(2*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump})})
	if want := 1.15 * l.mover.Values().JumpSpeed; math.Abs(l.mover.Velocity[1]-want) > 0.3 {
		t.Errorf("the jump-off: vertical speed %v, want about %v", l.mover.Velocity[1], want)
	}
}

// The wall state's switch 0x263 n108 (state on while jump is held, n4; true: #32856 && crouch held on the body,
// STUConfigVarIsLogicalButtonHeld) was kept from Lúcio's client: the held-button evaluator was no trusted native, so the client never ran
// n108 and the wall state n14 below it (begun there from the server's chunk) did not end with his own jump release. The
// client kept the wall controller's block (movement flag 0x80) a frame past the server's: a move_mismatch row on every
// jump release. The evaluator asked of his own body tests the held list of his own statescript, his command's
// buttons, as the server does.
// Catches: STUConfigVarIsLogicalButtonHeld about the body counting as untrusted.
func TestLucioWallSwitchOnTheJumpIsSent(t *testing.T) {
	t.Parallel()
	s, l := luScene(t)
	s.drive(10*luTick, actor{l, steady(input{held: true, buttons: luJump})})
	script := l.Script()
	snap := script.Snapshot()
	for _, in := range script.Comp.Instances() {
		if in.Graph.Index != 0x263 {
			continue
		}
		for _, st := range in.States() {
			if st.Node.Pos != 108 {
				continue
			}
			if !st.Active {
				t.Fatalf("0x263 n108 is off with jump held (natives %v)", st.Natives)
			}
			if info, ok := snap.States.Get(driver.StateKey{in.ID, st.Index}); !ok || !info.Active {
				t.Fatalf("0x263 n108 (natives %v) is on on the server but not sent", st.Natives)
			}
			return
		}
	}
	t.Fatal("Lúcio has no 0x263 n108")
}
