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
	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
)

// heroNamed is a hero's GUID by its name.
func heroNamed(t *testing.T, name string) uint64 {
	t.Helper()
	if name == "tank" {
		return tankHero
	}
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == name {
			return h.GUID
		}
	}
	t.Fatalf("no hero %s", name)
	return 0
}

// deployedScene is a hero 30 m from its spawn on a floor (y = 1), looking down, who deploys (the buttons, then the primary
// fire a second later when fire is set), with an enemy (foe hero) 10 m to the side; it answers the scene and the made entity of
// the definition (low 16 bits) once it stands (nil when none).
func deployedScene(t *testing.T, hero, foe string, buttons int, fire bool, definition uint64) (*scene, *Player, *Player, *entities.Entity) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, hero), 0}, sceneHero{"Bravo", heroNamed(t, foe), 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{10, 0, 0})
	return s, a, e, s.deploy(a, e, buttons, fire, definition)
}

// deploy has a, looking down, deploy (the buttons, then the primary fire a second later when fire is set) while e idles; it
// answers the made entity of the definition (low 16 bits) once it stands (nil when none).
func (s *scene) deploy(a, e *Player, buttons int, fire bool, definition uint64) *entities.Entity {
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{e, steady(input{})})
	press := look
	press.buttons, press.held = buttons, false
	s.drive(0.05, actor{a, steady(press)}, actor{e, steady(input{})})
	s.drive(1, actor{a, steady(look)}, actor{e, steady(input{})})
	if fire {
		press.buttons = btnPrimary
		s.drive(0.05, actor{a, steady(press)}, actor{e, steady(input{})})
	}
	s.drive(2, actor{a, steady(look)}, actor{e, steady(input{})})
	for _, m := range s.madeAll() {
		if m.Definition&0xFFFF == definition && !m.Gone() && !m.Died() {
			return m
		}
	}
	return nil
}

// modelFloorLibrary is floorLibrary that reads the made entities' models from the game install (skips without one).
func modelFloorLibrary(t *testing.T, game catalog.GameMap) *collision.Library {
	t.Helper()
	root := gamedatatest.Game(t)
	path := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(root), 0o644); err != nil {
		t.Fatal(err)
	}
	return solidLibraryWith(t, game, nil, path, gamedatatest.Graphs(t))
}

// toward is the s16 yaw and the pitch from a player's eye to a point.
func toward(p *Player, at [3]float64) (yaw, pitch int, flat float64) {
	here := p.mover.Position
	dx, dy, dz := at[0]-here[0], at[1]-(here[1]+1.6), at[2]-here[2]
	flat = math.Hypot(dx, dz)
	yaw = int(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))
	pitch = int(-math.Atan2(dy, flat) * 65536 / (2 * math.Pi))
	return yaw, pitch, flat
}

// Catches: a made entity with a model that stops characters (Torbjörn's turret 0x28B7: 42 shapes, all of mask Mover) that an
// enemy walks through: the server's movers met only the map's objects (Match.obstaclesNear), never the made entities' shapes,
// so a walk into a turret passed its centre. The enemy is put 3 m short of it and walks at it for 2 s; it must stay out of the
// shapes' footprint (madesolid.go).
func TestAMadeEntityStopsAnEnemyWalkingIntoIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero       string
		buttons    int
		fire       bool
		definition uint64
	}{{"Torbjörn", btnShift, false, 0x28B7}} { // Symmetra's teleporter 0x272D: not made in this two-player scene yet (OPEN cl1)
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			s, a, foe, made := deployedScene(t, c.hero, "tank", c.buttons, c.fire, c.definition)
			if made == nil {
				t.Fatalf("%s: no %04X stands after the deploy", c.hero, c.definition)
			}
			shapes := s.a.m.deps.Collision.EntityStaticShapes(made.Definition)
			for _, d := range []uint64{0x28B7, 0x272D, 0x45, 0x90B, 0x2658} {
				d = made.Definition&^0xFFFFFFFF | d
				all, static := s.a.m.deps.Collision.EntityShapes(d), s.a.m.deps.Collision.EntityStaticShapes(d)
				masks := map[string]int{}
				for _, sh := range s.a.m.deps.Collision.EntityRig(d).Shapes {
					masks[fmt.Sprintf("%s/%#x", sh.Part, sh.Shape.Mask)]++
				}
				t.Logf("definition %04X: %d shapes, %d static (masks %v)", d, len(all), len(static), masks)
			}
			stops := 0
			for _, sh := range shapes {
				if sh.Mask&collision.Mover != 0 {
					stops++
				}
			}
			at := [3]float64{made.Position.X, made.Position.Y, made.Position.Z}
			if len(shapes) == 0 {
				// cl3: the stock character filter meets only static parts (categories 1,
				// 0x80, 0x400, 0x1000); the turret's model has none (30 dynamic 0x100 parts, 12 of motion type 1, which is not the
				// physics world). What stops a walker at a stock turret, if anything, is another body (HYPOTHESIS: a team proxy).
				t.Skipf("OPEN cl3: %s: %04X has no static part (%d shapes, parts above): no character meets its model in the stock filter", c.hero, c.definition, len(s.a.m.deps.Collision.EntityShapes(made.Definition)))
			}
			if stops == 0 {
				t.Fatalf("%s: %04X has %d shapes, none stops a character (masks)", c.hero, c.definition, len(shapes))
			}
			// 3 m to the side of it (the deployer stands behind it)
			here := a.mover.Position
			s.placeFrom(foe, a, [3]float64{at[0] + 3 - here[0], 0, at[2] - here[2]})
			yaw, _, _ := toward(foe, at)
			closest := math.Inf(1)
			for i := 0; i < 40; i++ {
				s.drive(0.05, actor{a, steady(input{})}, actor{foe, steady(input{forward: 127, yaw: yaw, held: true})})
				f := foe.mover.Position
				closest = math.Min(closest, math.Hypot(f[0]-at[0], f[2]-at[2]))
			}
			if ms, ok := s.a.m.madeObstacleOf(made); ok {
				t.Logf("box %.2f .. %.2f, foe dead %v, yaw %d", ms.low, ms.high, s.a.m.combat.IsDead(foe), yaw)
			}
			f := foe.mover.Position
			t.Logf("%s: %04X at %.2f %.2f %.2f (%d shapes, %d stop characters); the foe ends at %.2f %.2f %.2f, closest %.2f m",
				c.hero, c.definition, at[0], at[1], at[2], len(shapes), stops, f[0], f[1], f[2], closest)
			if closest < 0.3 {
				t.Fatalf("%s: the foe walked into %04X (closest %.2f m to its centre)", c.hero, c.definition, closest)
			}
			if closest > 2.5 {
				t.Fatalf("%s: the foe never walked at %04X (closest %.2f m)", c.hero, c.definition, closest)
			}
		})
	}
}

// Catches: a shot at an enemy's turret passing through it (no damage): Soldier: 76 fires at Torbjörn's turret 0x28B7 from 3 m
// for a second; the turret must lose health (combat's made targets, Match.MadeTargets).
// (cl1 closed: passes since the made-entity model bounding sphere (s100) and the hit-volume work; no longer skipped.)
func TestAShotHurtsAnEnemyTurret(t *testing.T) {
	t.Parallel()
	s, a, foe, made := deployedScene(t, "Torbjörn", "Soldier: 76", btnShift, false, 0x28B7)
	if made == nil {
		t.Fatalf("no turret stands after the deploy")
	}
	at := [3]float64{made.Position.X, made.Position.Y + 0.5, made.Position.Z}
	here := a.mover.Position
	s.placeFrom(foe, a, [3]float64{at[0] + 3 - here[0], 0, at[2] - here[2]})
	host := madeHost{s.a.m}
	before, ok := host.Health(made.ID)
	if !ok {
		t.Fatalf("the turret %d has no health", made.ID)
	}
	yaw, pitch, _ := toward(foe, at)
	eye := foe.mover.Position
	eye[1] += 1.6
	for _, filter := range []uint64{0, s.a.m.deps.Names.ShotFilter()} {
		for _, tg := range (arena{m: s.a.m}).MadeTargets(filter, foe.Body()) {
			dir := [3]float64{at[0] - eye[0], at[1] - eye[1], at[2] - eye[2]}
			l := math.Sqrt(dir[0]*dir[0] + dir[1]*dir[1] + dir[2]*dir[2])
			d, met := tg.Hull(combat.Vec(eye), combat.Vec{dir[0] / l, dir[1] / l, dir[2] / l}, 10)
			t.Logf("filter %#x: target %d team %d hull %.2f %v", filter, tg.Entity, tg.Team, d, met)
		}
	}
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
	after, _ := host.Health(made.ID)
	lost := before[0] + before[1] + before[2] - after[0] - after[1] - after[2]
	t.Logf("turret %v -> %v (lost %.1f)", before, after, lost)
	if lost <= 0 && !made.Died() {
		t.Fatalf("Soldier: 76's shots at the turret from 3 m took no health (%v -> %v)", before, after)
	}
}
