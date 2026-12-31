// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"path/filepath"

	"math"
	"openwatch/internal/game/gamedata/gamedatatest"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// physPropMatch is a bare match holding one physics prop (flag R) standing on the bench's floor (top y = 1), a ball of radius 0.18
// as Lijiang's 0x140D, and that floor's collision.
func physPropMatch(t *testing.T) (*Match, mapobjs.Object, *collision.World) {
	t.Helper()
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	mode := game.ModeGUID
	floor := library.WorldFor(game.MapGUID, game.Name, false, &mode)
	table, err := mapobjs.LoadTable(testutil.DataDir(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	const ball = guidname.EntityBasketball
	table.PutFlags(ball, "MRT")
	o := mapobjs.Object{Placeable: 2784, Definition: ball, Position: [3]float64{10, 1.18, 20}, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}}
	m := &Match{deps: &Deps{Objects: table}}
	m.statics.list = []mapobjs.Object{o}
	m.startPhysProps()
	b := m.physProps[o.Entity()]
	if b == nil {
		t.Fatal("the physics prop has no body")
	}
	if b.impulse != basketballMaterial.Impulse || b.restitution != basketballMaterial.Restitution {
		t.Fatalf("a prop without a readable model has material %v %v, want the ball's", b.impulse, b.restitution)
	}
	b.radius, b.centre = 0.18, [3]float64{} // the ball model 0x2F83: one sphere of radius 0.18 with no centre field (at the origin)
	return m, o, floor
}

// settle steps the props until every body sleeps (or the limit passes), returning the ticks taken.
func settle(m *Match, floor *collision.World, limit int) int {
	for i := 1; i <= limit; i++ {
		for _, b := range m.physProps {
			if b.awake {
				stepPhysProp(b, floor, 9.81, world.TickSeconds)
			}
		}
		asleep := true
		for _, b := range m.physProps {
			asleep = asleep && !b.awake
		}
		if asleep {
			return i
		}
	}
	return limit + 1
}

// Catches: a physics prop that a shot hits standing still (the server sent its placed pose for ever, so the clients never saw
// the ball move), or one that never comes to rest.
func TestS27ABallHitByAShotRollsAndComesToRestElsewhere(t *testing.T) {
	t.Parallel()
	m, o, floor := physPropMatch(t)
	b := m.physProps[o.Entity()]
	// a rifle shot from 5 m away at the ball's middle, along +z, an impact of strength 3 (offset and keep at their defaults)
	m.PushAlong(combat.Vec{10, 1.18, 15}, combat.Vec{0, 0, 1}, 50, combat.PropImpulse{Strength: 3, Offset: 0.75, Keep: 1, Level: 3})
	if !b.awake || b.velocity[2] <= 0 || b.velocity[1] <= 0 {
		t.Fatalf("the hit ball: awake %v velocity %v, want awake, moving +z and up", b.awake, b.velocity)
	}
	if ticks := settle(m, floor, 60*ticksPerSecond); ticks > 60*ticksPerSecond {
		t.Fatalf("the ball never came to rest: at %v velocity %v", b.position, b.velocity)
	}
	if b.position[2] < 20.5 {
		t.Errorf("the ball rests at z %.2f, want it moved along the shot from 20", b.position[2])
	}
	if math.Abs(b.position[1]-1.18) > 0.05 {
		t.Errorf("the ball rests at y %.3f, want on the floor at 1 (its centre 1.18)", b.position[1])
	}
	// a shot that misses it pushes nothing
	m.PushAlong(combat.Vec{14, 1.18, 15}, combat.Vec{0, 0, 1}, 50, combat.PropImpulse{Strength: 3, Offset: 0.75, Keep: 1})
	if b.awake {
		t.Error("a shot 4 m to the side woke the ball")
	}
}

// Catches: the placed pose still going out once the ball has moved (the client would snap it back to its spawn-room spot).
func TestS27AMovedBallsRecordIsItsBodyNotThePlacedPose(t *testing.T) {
	t.Parallel()
	m, o, floor := physPropMatch(t)
	if _, moved := m.physPropMovement(o); moved {
		t.Fatal("a ball never touched has a record of its own")
	}
	m.PushAround(combat.Vec{10, 1.1, 19}, 3, 4)
	settle(m, floor, 30*ticksPerSecond)
	rec, moved := m.physPropMovement(o)
	if !moved {
		t.Fatal("the pushed ball has no record of its own")
	}
	placed := placedMovement(o)
	if rec.Position == placed.Position {
		t.Fatalf("the moved ball's record is the placed pose %v", placed.Position)
	}
	if rec.Position != m.physProps[o.Entity()].position {
		t.Errorf("record %v, body %v", rec.Position, m.physProps[o.Entity()].position)
	}
}

// Catches: a resting body that keeps stepping (and sending a record every frame) for ever.
func TestS27ABallAtRestSleeps(t *testing.T) {
	t.Parallel()
	m, o, floor := physPropMatch(t)
	b := m.physProps[o.Entity()]
	b.push(1, [3]float64{0.02, 0, 0}) // a nudge
	if ticks := settle(m, floor, 5*ticksPerSecond); ticks > 5*ticksPerSecond {
		t.Fatalf("a nudged ball still awake after 5 s: velocity %v", b.velocity)
	}
	if b.velocity != [3]float64{} {
		t.Errorf("a sleeping ball keeps velocity %v", b.velocity)
	}
}

const ticksPerSecond = 63 // ticks of world.TickSeconds in a second, rounded up

// Catches: a physics shot state (nodes.PropShot: Widowmaker's, Sigma's.) passing a ball by: the client's pushes the
// dynamic body on its ray.
func TestS27APhysicsShotPushesTheBallOnItsRay(t *testing.T) {
	t.Parallel()
	m, o, _ := physPropMatch(t)
	b := m.physProps[o.Entity()]
	m.shootProps(nodes.PropShot{Origin: expr.Vec3{X: 6, Y: 1.18, Z: 20}, End: expr.Vec3{X: 16, Y: 1.18, Z: 20}, Strength: 5, Offset: 0.2})
	if !b.awake || math.Abs(b.velocity[0]-5*basketballMaterial.Impulse) > 1e-9 || math.Abs(b.velocity[1]-basketballMaterial.Impulse) > 1e-9 {
		t.Fatalf("the shot ball: awake %v velocity %v, want (5, 1, 0) times the impulse scale", b.awake, b.velocity)
	}
}

// Catches, on Lijiang's own collision (OW_COLLISION_CACHE, else <repo>/local/collision with 0662.col): a spawn-room ball that a
// shot sends through the floor or a wall (its centre crossing the map in a tick), that never rests, or that does not move. Where it
// rests is left free: with the mass HYPOTHESIS a shot of strength 10 can roll it out of the room's door (along -x: 22 m). Ball placeable 2784 (0x140D) of Lijiang Tower.
func TestS27ALijiangSpawnRoomBallRestsOnTheRoomsFloorAfterAShot(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	if _, err := os.Stat(filepath.Join(dir, "0662.col")); err != nil {
		t.Skip("no Lijiang collision (0662.col) in ", dir)
	}
	game, ok := testDeps(t).Maps.Find(guidname.MapLijiangTower, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Lijiang Tower in the map list")
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, "", nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := game.ModeGUID
	lijiang := library.WorldFor(game.MapGUID, game.Name, false, &mode)
	if lijiang == nil {
		t.Fatal("Lijiang's collision did not load")
	}
	m, o, _ := physPropMatch(t)
	b := m.physProps[o.Entity()]
	b.position = [3]float64{-69.17192, 4.6575365, -24.391857} // placeable 2784 as the map places it
	start := b.position
	if !onGround(b, lijiang) {
		t.Fatalf("the placed ball at %v does not stand on Lijiang's floor", start)
	}
	for _, dir := range [][3]float64{{1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}} {
		b.position, b.velocity, b.awake = start, [3]float64{}, false
		c := b.sphere()
		m.PushAlong(combat.Vec{c[0] - 3*dir[0], c[1], c[2] - 3*dir[2]}, dir, 10, combat.PropImpulse{Strength: 10, Offset: 0.75, Keep: 1})
		for i := 0; i < 60*ticksPerSecond && b.awake; i++ {
			before := b.position
			stepPhysProp(b, lijiang, 9.81, world.TickSeconds)
			step := [3]float64{b.position[0] - before[0], b.position[1] - before[1], b.position[2] - before[2]}
			if size := math.Sqrt(step[0]*step[0] + step[1]*step[1] + step[2]*step[2]); size > 0 {
				if d, _, hit := lijiang.RayHit(before, [3]float64{step[0] / size, step[1] / size, step[2] / size}, size, collision.Kept, nil); hit {
					t.Fatalf("shot along %v: tick %d the ball's centre crossed the map at %.3f m: %v -> %v", dir, i, d, before, b.position)
				}
			}
		}
		if b.awake {
			t.Errorf("shot along %v: the ball never rested (at %v, velocity %v)", dir, b.position, b.velocity)
			continue
		}
		moved := math.Hypot(b.position[0]-start[0], b.position[2]-start[2])
		if moved < 0.3 || !onGround(b, lijiang) {
			t.Errorf("shot along %v: the ball rests at %v (%.2f m from %v, on the ground %v)", dir, b.position, moved, start, onGround(b, lijiang))
		}
	}
}

// Catches: the server's hitscan going through a ball the shooter's client stops at (combat.PropStopper, shots.go): the arena
// answers the ball's near side on the ray, nothing past it or beside it.
func TestS27AShotRayStopsAtABallWhereItStands(t *testing.T) {
	t.Parallel()
	m, o, _ := physPropMatch(t)
	var stopper combat.PropStopper = arena{m}
	if d, hit := stopper.PropAlong(combat.Vec{10, 1.18, 15}, combat.Vec{0, 0, 1}, 50); !hit || math.Abs(d-(5-0.18)) > 1e-9 {
		t.Fatalf("a ray at the ball: %v %v, want stopped at 4.82 m", d, hit)
	}
	if _, hit := stopper.PropAlong(combat.Vec{10, 1.18, 15}, combat.Vec{0, 0, 1}, 4); hit {
		t.Error("a ray that ends before the ball is stopped by it")
	}
	m.physProps[o.Entity()].position = [3]float64{12, 1.18, 20} // the ball rolled 2 m aside
	if _, hit := stopper.PropAlong(combat.Vec{10, 1.18, 15}, combat.Vec{0, 0, 1}, 50); hit {
		t.Error("a ray stopped where the ball stood before it rolled")
	}
}

// Catches: a ball that slides along unturned (its record keeping the placed turn) and a hit off its centre that does not spin it.
func TestS27ARollingBallsRecordTurns(t *testing.T) {
	t.Parallel()
	m, o, floor := physPropMatch(t)
	b := m.physProps[o.Entity()]
	// a shot along +z through the ball's top: the push off the centre spins it about +x
	m.PushAlong(combat.Vec{10, 1.30, 15}, combat.Vec{0, 0, 1}, 50, combat.PropImpulse{Strength: 3, Offset: 0, Keep: 1})
	if b.spin[0] <= 0 {
		t.Fatalf("a hit over the centre along +z spins %v, want about +x", b.spin)
	}
	for i := 0; i < 20; i++ {
		stepPhysProp(b, floor, 9.81, world.TickSeconds)
	}
	rec, _ := m.physPropMovement(o)
	placed := placedMovement(o)
	if rec.Yaw == placed.Yaw && rec.Tilt == placed.Tilt && rec.Roll == placed.Roll {
		t.Errorf("the rolling ball's record keeps the placed turn %d %d %d", placed.Yaw, placed.Tilt, placed.Roll)
	}
}
