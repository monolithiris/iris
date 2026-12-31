// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/testutil"
)

// Catches: a quick melee sending a spawn-room ball back at the player (the blast pushed it away from the swing's centre, not
// along the swing), and a projectile flying through a ball without pushing it.
func TestASpawnRoomBallFliesWhereItIsHit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, hero    string
		buttons       int
		ahead, height float64 // the ball's place from the player's feet: ahead on +z, the player's view, and up
		// blast is the strength of the projectile's PropBlast in the data when it explodes on the ball: the ball takes that push
		// alone, not its impact's as well (0: not checked)
		blast float64
	}{
		{"QuickMeleeClose", "Soldier: 76", hk4Melee, 1, 1.5, 0},
		{"QuickMeleeFar", "Soldier: 76", hk4Melee, 2, 1.5, 0},
		{"Rifle", "Soldier: 76", btnPrimary, 5, 1.5, 0},
		{"Shuriken", "Genji", btnPrimary, 5, 1.2, 0},
		{"Rocket", "Pharah", btnPrimary, 5, 1.5, 30},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// the floor and the ball's model (0x2F83, one sphere of radius 0.18) from the install, as the match makes the body
			library := solidLibraryWith(t, practice([2]int{1, 1}), nil, installedGamePathFile(t), testDeps(t).Graphs)
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", heroGUID(t, testDeps(t), c.hero), 0}, sceneHero{"Bravo", tankHero, 1})
			a, e := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(e, a, [3]float64{40, 0, 0})
			s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
			b := makeBall(t, s.a.m, [3]float64{0, c.height, c.ahead}, a.mover.Position)
			var hit [3]float64
			s.drive(1, actor{a, func(int) input {
				if b.awake && hit == ([3]float64{}) {
					hit = b.velocity
				}
				return input{buttons: c.buttons}
			}}, actor{e, steady(input{})})
			if hit[2] <= 0.5 || hit[1] <= 0 {
				t.Fatalf("%s: the ball's velocity after the hit is %v, want it away from the player (+z) and up", c.name, hit)
			}
			if speed := norm(hit); speed > 20 {
				t.Errorf("%s: the ball left at %.1f m/s, want a ball's push (its mass and impulse factors), not a rocket's", c.name, speed)
			}
			if c.blast > 0 {
				// the blast at the ball's surface: its whole strength over the ball's projected area (blast), once; the impact's push
				// on top would add about 6.6 m/s
				want := c.blast * physBlastScale * b.explosion * math.Pi * b.radius * b.radius / b.mass
				if speed := norm(hit); math.Abs(speed-want) > 0.6 {
					t.Errorf("%s: the ball left at %.2f m/s, want the blast's push alone, %.2f m/s", c.name, speed, want)
				}
			}
		})
	}
}

// makeBall makes a spawn-room ball (0x140D) as a made entity with its body at offset from at, its sphere's centre there.
func makeBall(t *testing.T, m *Match, offset, at [3]float64) *rigidBody {
	t.Helper()
	id, ok := m.madeSet().MakeEntity(nodes.Making{Definition: guidname.EntityBasketball,
		Position: expr.Vec3{X: at[0] + offset[0], Y: at[1] + offset[1], Z: at[2] + offset[2]}})
	if !ok {
		t.Fatal("no ball made")
	}
	m.startRigidBody(id)
	b := m.rigidBodies[id]
	if b == nil {
		t.Fatal("the made ball has no body")
	}
	return b
}

// lijiangControl is a match of Control on Lijiang Tower with the map's collision and one Soldier in it, its objects running.
func lijiangControl(t *testing.T) (*bench, *Player) { return controlMatch(t, guidname.MapLijiangTower) }

// controlMatch is a match of Control on the map with its collision (OW_COLLISION_CACHE, else <repo>/local/collision) and one
// Soldier in it who has a body, its objects running.
func controlMatch(t *testing.T, mapGUID uint64) (*bench, *Player) {
	t.Helper()
	return modeMatch(t, mapGUID, guidname.ModeControl, "Control", nil)
}

// modeMatch is controlMatch in the mode, with setup's changes to the deps.
func modeMatch(t *testing.T, mapGUID, modeGUID uint64, modeName string, setup func(*Deps)) (*bench, *Player) {
	t.Helper()
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("%04X.col", mapGUID&0xFFFF))); err != nil {
		t.Skipf("no collision of map %X in %s", mapGUID, dir)
	}
	game, ok := testDeps(t).Maps.Find(mapGUID, modeGUID, modeName, false, []int{1, 1})
	if !ok {
		t.Skipf("no %s on map %X in the map list", modeName, mapGUID)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, installedGamePathFile(t), testDeps(t).Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := game.ModeGUID
	library.WorldWhenReady(mapGUID, game.Name, &mode)
	library.Wait()
	a := newBenchWith(t, game, func(d *Deps) {
		d.Collision, d.Settings.NoViewerFrames = library, true
		if setup != nil {
			setup(d)
		}
	})
	p := a.join(1, "Solo", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	for until := a.now + 60; a.now < until && !p.hasBody; {
		a.run(0.5)
	}
	if !p.hasBody {
		t.Fatal("the player has no body a minute after the pick")
	}
	return a, p
}

// nearestRunner is the running map object of the definition nearest to at.
func nearestRunner(a *bench, definition uint64, at [3]float64) *mapobjs.Runner {
	var best *mapobjs.Runner
	bestD := math.Inf(1)
	for _, r := range a.m.objects.Runners {
		if r.Definition != definition || r.Gone {
			continue
		}
		pos, _, _ := r.Pose()
		if d := math.Hypot(math.Hypot(pos[0]-at[0], pos[1]-at[1]), pos[2]-at[2]); d < bestD {
			best, bestD = r, d
		}
	}
	return best
}

// nearestBall is the ball nearest to at and its distance.
func nearestBall(m *Match, at [3]float64) (uint32, float64) {
	var best uint32
	bestD := math.Inf(1)
	for id, b := range m.rigidBodies {
		if e := m.made.Get(id); e == nil || e.Gone() || e.Definition != guidname.EntityBasketball {
			continue
		}
		if d := math.Hypot(math.Hypot(b.position[0]-at[0], b.position[1]-at[1]), b.position[2]-at[2]); d < bestD {
			best, bestD = id, d
		}
	}
	return best, bestD
}

const (
	spawnRoomButton = 0x0400000000003A1D // the table button, graph 0x23B0
	spawnRoomHoop   = 0x040000000000159F // the hoop, graph 0xC24
)

// Catches: the spawn-room balls standing as statics no graph can reach, so the table button's graph (0x23B0) stopped at its
// start and its press never brought a fresh ball: a press after the ball left the table must take that ball away and make a new
// one on the table. A press while its ball stands on the table does nothing, and a press never touches the room's other
// button's ball.
func TestASpawnRoomButtonReplacesItsBall(t *testing.T) {
	a, p := lijiangControl(t)
	if n := len(a.m.rigidBodies); n != 24 {
		t.Fatalf("Lijiang has %d ball bodies, want its 24 spawn-room balls", n)
	}
	button := nearestRunner(a, spawnRoomButton, [3]float64{-77.17, 5.51, -36.73})
	if button == nil || button.Comp.Running(0x23B0) == nil {
		t.Fatal("the table button's graph 0x23B0 does not run")
	}
	at, _, _ := button.Pose()
	old, d := nearestBall(a.m, at)
	if d > 1 {
		t.Fatalf("no ball on the button's table: nearest %.2f m", d)
	}
	table := a.m.rigidBodies[old].position
	// the room's other button keeps its own table ball: a press here never touches it
	other := nearestRunner(a, spawnRoomButton, [3]float64{-81.06, 5.31, -25.34})
	otherAt, _, _ := other.Pose()
	otherBall, d := nearestBall(a.m, otherAt)
	if d > 1 {
		t.Fatalf("no ball on the other button's table: nearest %.2f m", d)
	}
	// a press while its ball stands on the table does nothing: the button arms only once its ball is away (0x23B0 n12)
	p.mover.Relocate([3]float64{at[0], at[1] - 1, at[2] + 0.3})
	a.run(0.5)
	a.stormPress(p, btnInteract)
	a.run(0.5)
	if e := a.m.made.Get(old); e == nil || e.Gone() {
		t.Fatal("a press with the ball on its table took the ball away")
	}
	// knock the ball off the table, let it roll, and let the button arm (2.5 s after its ball left)
	a.m.rigidBodies[old].pushAt(1, [3]float64{0, 2, -6}, a.m.rigidBodies[old].sphere())
	a.run(5)
	if moved := a.m.rigidBodies[old]; moved == nil || math.Hypot(moved.position[0]-table[0], moved.position[2]-table[2]) < 1 {
		t.Fatal("the knocked ball did not leave the table")
	}
	p.mover.Relocate([3]float64{at[0], at[1] - 1, at[2] + 0.3})
	a.run(0.5)
	a.stormPress(p, btnInteract)
	a.run(0.5)
	if e := a.m.made.Get(old); e != nil && !e.Gone() {
		t.Error("the old ball is still there after the press")
	}
	fresh, d := nearestBall(a.m, table)
	if fresh == 0 || fresh == old || d > 0.05 {
		t.Fatalf("after the press the ball nearest the table spot is %08X at %.2f m (old %08X), want a new one on it", fresh, d, old)
	}
	if n := len(a.m.rigidBodies); n != 24 {
		t.Errorf("%d ball bodies after the press, want 24", n)
	}
	if e := a.m.made.Get(otherBall); e == nil || e.Gone() {
		t.Error("the press took the other button's ball away")
	} else if b := a.m.rigidBodies[otherBall]; b == nil || math.Hypot(b.position[0]-otherAt[0], b.position[2]-otherAt[2]) > 1 {
		t.Error("the press moved the other button's ball")
	}
	// a second press with the fresh ball on its table does nothing again
	a.stormPress(p, btnInteract)
	a.run(0.5)
	if e := a.m.made.Get(fresh); e == nil || e.Gone() {
		t.Error("a press with the fresh ball on its table took it away")
	}
}

// Catches: the hoop's graph (0xC24) never seeing a ball: a ball dropped through the ring must pass its upper sensor and then its
// lower one, and the hoop then sets its cooldown #61 and plays its celebration.
func TestASpawnRoomHoopCelebratesABallThroughIt(t *testing.T) {
	a, _ := lijiangControl(t)
	hoop := nearestRunner(a, spawnRoomHoop, [3]float64{-70.16, 9.29, -23.12})
	if hoop == nil || hoop.Comp.Running(0xC24) == nil {
		t.Fatal("the hoop's graph 0xC24 does not run")
	}
	at, _, _ := hoop.Pose()
	b := makeBall(t, a.m, [3]float64{0, 1, 0}, at)
	b.pushAt(1, [3]float64{0, -2 * b.mass, 0}, b.sphere())
	scored := false
	for i := 0; i < 2*ticksPerSecond && !scored; i++ {
		a.step()
		inst := hoop.Comp.Running(0xC24)
		if v := inst.FindVar(expr.InstanceScope, 61, false); v != nil && expr.Float(v.Value()) > 0 {
			scored = true
		}
	}
	if !scored {
		t.Fatalf("a ball dropped through the hoop was not counted: it is at %v (the hoop at %v)", b.position, at)
	}
}

// Catches: a Control map whose spawn rooms lose their balls, buttons or hoops, or show each ball twice (the made ball and a
// static of it that the client draws standing still) (the four maps place the same room prefab six times:
// Lijiang Tower, its Lunar New Year variant, Ilios and Nepal): every ball has its body, every button's graph found its table ball
// and runs on, every hoop's graph runs.
func TestEveryControlSpawnRoomHasItsBallsButtonsAndHoops(t *testing.T) {
	for _, c := range []struct {
		name string
		map_ uint64
	}{{"LijiangTower", guidname.MapLijiangTower}, {"LijiangTowerLunar", 0x08000000000006B7}, {"Ilios", guidname.MapIlios}, {"Nepal", guidname.MapNepal}} {
		t.Run(c.name, func(t *testing.T) {
			a, _ := controlMatch(t, c.map_)
			balls := 0
			for id := range a.m.rigidBodies {
				if e := a.m.made.Get(id); e != nil && e.Definition == guidname.EntityBasketball {
					balls++
				}
			}
			if balls != 24 {
				t.Errorf("%d spawn-room balls with a body, want 24", balls)
			}
			// a ball is the made entity alone: a static of it as well is a second, frozen ball on the client
			for _, o := range a.m.statics.list {
				if o.Definition == guidname.EntityBasketball {
					t.Errorf("ball placeable %d is also a static", o.Placeable)
				}
			}
			buttons, hoops := 0, 0
			for _, r := range a.m.objects.Runners {
				switch {
				case r.Gone:
				case r.Definition == spawnRoomButton:
					inst := r.Comp.Running(0x23B0)
					if inst == nil {
						t.Errorf("button %08X: its graph 0x23B0 stopped (it found no ball)", r.Entity())
						continue
					}
					ball := expr.ToEntity(inst.FindVar(expr.InstanceScope, 8153, false).Value())
					at, _, _ := r.Pose()
					if b := a.m.rigidBodies[ball]; b == nil || math.Hypot(b.position[0]-at[0], b.position[2]-at[2]) > 1 {
						t.Errorf("button %08X at %v keeps ball %08X, not a ball on its table", r.Entity(), at, ball)
						continue
					}
					buttons++
				case r.Definition == spawnRoomHoop:
					if r.Comp.Running(0xC24) != nil {
						hoops++
					}
				}
			}
			if buttons != 12 || hoops != 6 {
				t.Errorf("%d working buttons and %d hoops, want 12 and 6", buttons, hoops)
			}
		})
	}
}

// Catches: a map's physics props made made entities although no graph addresses them (they lost their scale, their tilt and, with no
// sphere in their model, their body), or the spawn-room balls standing as statics no graph can reach. Only the balls 0x140D, whose
// tag 0x2F2 the table buttons and hoops search, are made entities, at scale 1 and in their whole placed rotation; every other rigid
// body is a static as on main: the table's object at its scale and rotation, with its body.
func TestOnlyTheRigidBodiesAGraphAddressesAreMadeEntities(t *testing.T) {
	for _, c := range []struct {
		name           string
		map_, mode     uint64
		modeName       string
		balls          int
		scaled, tilted bool // a static rigid body that is scaled, one that is turned off the upright, is among them
	}{
		{"Hanamura", guidname.MapHanamura, guidname.ModeAssault, "Assault", 0, true, false},
		{"BlizzardWorldWinter", 0x0800000000000A5B, guidname.ModeHybrid, "Hybrid", 6, false, true},
		{"LijiangTower", guidname.MapLijiangTower, guidname.ModeControl, "Control", 24, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, _ := modeMatch(t, c.map_, c.mode, c.modeName, nil)
			m := a.m
			balls := 0
			for id := range m.rigidBodies {
				e := m.made.Get(id)
				if e == nil || e.Gone() {
					continue
				}
				if e.Definition != guidname.EntityBasketball {
					t.Errorf("made rigid body %08X of definition %X: no graph addresses it", id, e.Definition)
					continue
				}
				balls++
				if e.FilterWord()&shotCandidate == 0 {
					t.Errorf("ball %08X has filter word %X without the shot-candidate bit its static create carried", id, e.FilterWord())
				}
			}
			if balls != c.balls {
				t.Errorf("%d made balls with a body, want %d", balls, c.balls)
			}
			// each made ball stands for a placed one at scale 1, its record in the placed rotation
			for _, o := range m.statics.bodies {
				if o.Scale != [3]float64{1, 1, 1} {
					t.Errorf("made ball placeable %d has scale %v: a made entity has none", o.Placeable, o.Scale)
				}
			}
			for id := range m.rigidBodies {
				e := m.made.Get(id)
				if e == nil || len(m.statics.bodies) == 0 {
					break
				}
				var placed *mapobjs.Object
				for i, o := range m.statics.bodies {
					if math.Hypot(math.Hypot(o.Position[0]-e.Position.X, o.Position[1]-e.Position.Y), o.Position[2]-e.Position.Z) < 1e-4 {
						placed = &m.statics.bodies[i]
					}
				}
				if placed == nil {
					continue // a ball that rolled, or one a button made
				}
				rec := m.shownMade(e).record
				want := placedRecord(*placed)
				if d := math.Abs(float64(rec.Yaw-want.Yaw)) + math.Abs(float64(rec.Tilt-want.Tilt)) + math.Abs(float64(rec.Roll-want.Roll)); d > 2 {
					t.Errorf("ball %08X turned %d %d %d, placed %d %d %d", id, rec.Yaw, rec.Tilt, rec.Roll, want.Yaw, want.Tilt, want.Roll)
				}
			}
			// every other rigid body is the table's static with its body, at the table's scale and rotation
			statics := map[int]mapobjs.Object{}
			for _, o := range m.statics.list {
				statics[o.Placeable] = o
			}
			scaled, tilted, others := false, false, 0
			for _, o := range m.deps.Objects.Statics(m.maps.MapGUID, m.maps.ModeGUID) {
				if !m.deps.Objects.Has(o.Definition, 'R') || o.Definition == guidname.EntityBasketball {
					continue
				}
				others++
				s, ok := statics[o.Placeable]
				if !ok {
					t.Errorf("rigid body %X placeable %d is no static", o.Definition, o.Placeable)
					continue
				}
				if s.Scale != o.Scale || s.Rotation != o.Rotation {
					t.Errorf("static %d: scale %v rotation %v, the table's %v %v", o.Placeable, s.Scale, s.Rotation, o.Scale, o.Rotation)
				}
				if m.physProps[o.Entity()] == nil {
					t.Errorf("static rigid body %X placeable %d has no body", o.Definition, o.Placeable)
				}
				if *m.objectMovement(s) != placedRecord(o) {
					t.Errorf("static %d is created at %+v, want its placed record %+v", o.Placeable, *m.objectMovement(s), placedRecord(o))
				}
				scaled = scaled || o.Scale[0] != 1
				tilted = tilted || math.Abs(o.Rotation[0]) > 1e-3 || math.Abs(o.Rotation[2]) > 1e-3
			}
			if scaled != c.scaled || tilted != c.tilted {
				t.Errorf("%d other rigid bodies: a scaled one %v, a tilted one %v, want %v %v", others, scaled, tilted, c.scaled, c.tilted)
			}
		})
	}
}

// Catches: the spawn-room balls vanishing where the match makes no made entities (neither a static nor a made entity): they are
// statics with their bodies, as on main.
func TestWithoutMadeEntitiesTheSpawnRoomBallsAreStatics(t *testing.T) {
	a, _ := modeMatch(t, guidname.MapLijiangTower, guidname.ModeControl, "Control", func(d *Deps) { d.Settings.NoMadeEntities = true })
	balls := 0
	for _, o := range a.m.statics.list {
		if o.Definition == guidname.EntityBasketball {
			balls++
			if a.m.physProps[o.Entity()] == nil {
				t.Errorf("static ball %d has no body", o.Placeable)
			}
		}
	}
	if balls != 24 || len(a.m.statics.bodies) != 0 || len(a.m.rigidBodies) != 0 {
		t.Errorf("%d static balls, %d made, %d made bodies; want 24 statics and nothing made", balls, len(a.m.statics.bodies), len(a.m.rigidBodies))
	}
}

// Catches: a projectile landing on a static physics prop (main lets it fly through: only a made rigid body stops one), or a made ball
// that stops a hitscan but not a projectile.
func TestAProjectileLandsOnlyOnAMadeRigidBody(t *testing.T) {
	t.Parallel()
	m, o, _ := physPropMatch(t) // a static ball 5 m ahead of the ray's start
	var lander combat.PropLander = arena{m}
	var stopper combat.PropStopper = arena{m}
	from, along := combat.Vec{10, 1.18, 15}, combat.Vec{0, 0, 1}
	if _, hit := stopper.PropAlong(from, along, 50); !hit {
		t.Fatal("a hitscan passes the static ball")
	}
	if _, _, hit := lander.LandAlong(from, along, 50); hit {
		t.Error("a projectile lands on a static physics prop")
	}
	delete(m.physProps, o.Entity())
	b := &rigidBody{physProp: physProp{position: [3]float64{10, 1.18, 20}, radius: 0.18}}
	b.setMaterial(basketballMaterial)
	m.rigidBodies = map[uint32]*rigidBody{1: b}
	d, n, hit := lander.LandAlong(from, along, 50)
	if !hit || math.Abs(d-(5-0.18)) > 1e-9 || n != (combat.Vec{0, 0, -1}) {
		t.Errorf("a projectile at the made ball lands at %v with normal %v (%v), want 4.82 m facing it", d, n, hit)
	}
	b.contacts = map[uint32]int{} // a Lucioball: no shot or projectile meets it, as on main
	if _, _, hit := lander.LandAlong(from, along, 50); hit {
		t.Error("a projectile lands on a Lucioball")
	}
}

// Catches: the made spawn-room balls ending with the made set's life (LifeSeconds, 120 s): no ball, placed or made by a
// button, may go on its own; 150 s in, all 24 are still there and a button still replaces its ball.
func TestTheSpawnRoomBallsOutliveTheMadeLife(t *testing.T) {
	a, p := lijiangControl(t)
	button := nearestRunner(a, spawnRoomButton, [3]float64{-77.17, 5.51, -36.73})
	at, _, _ := button.Pose()
	old, _ := nearestBall(a.m, at)
	table := a.m.rigidBodies[old].position
	a.m.rigidBodies[old].pushAt(1, [3]float64{0, 2, -6}, a.m.rigidBodies[old].sphere())
	a.run(5)
	p.mover.Relocate([3]float64{at[0], at[1] - 1, at[2] + 0.3})
	a.run(0.5)
	a.stormPress(p, btnInteract)
	a.run(0.5)
	fresh, d := nearestBall(a.m, table)
	if fresh == 0 || fresh == old || d > 0.05 {
		t.Fatalf("the button made no new ball on its table (nearest %08X at %.2f m)", fresh, d)
	}
	a.run(150)
	if n := len(a.m.rigidBodies); n != 24 {
		t.Errorf("%d ball bodies after 156 s, want 24", n)
	}
	for id := range a.m.rigidBodies {
		if e := a.m.made.Get(id); e == nil || e.Gone() {
			t.Errorf("ball %08X has a body but its made entity is gone", id)
		}
	}
	if e := a.m.made.Get(fresh); e == nil || e.Gone() {
		t.Error("the ball the button made went on its own")
	}
}
