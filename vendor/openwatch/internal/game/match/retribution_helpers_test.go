// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/nav"
)

var (
	gameModelsOnce sync.Once
	gameModelsLib  *collision.Library
	gameModelsPath string
)

// gameModels is the collision library of the installed game, for the tests that need the maps' own collision and the objects'
// models. A test is skipped without the install. The cache stays in local/collision, as the server's.
func gameModels(t testing.TB) *collision.Library {
	t.Helper()
	exe := gamedatatest.Game(t)
	root := gamedatatest.RepoRoot(t)
	graphs := testDeps(t).Graphs
	gameModelsOnce.Do(func() {
		dir, err := os.MkdirTemp("", "openwatch-match-models-*")
		if err != nil {
			t.Fatal(err)
		}
		gameModelsPath = dir
		pick := filepath.Join(dir, "game_path.txt")
		if err := os.WriteFile(pick, []byte(exe), 0o600); err != nil {
			t.Fatal(err)
		}
		lib, err := collision.NewLibrary(filepath.Join(root, "data"), filepath.Join(root, "local", "collision"), pick, graphs, quiet{})
		if err != nil {
			t.Fatal(err)
		}
		gameModelsLib = lib
	})
	return gameModelsLib
}

func (a *bench) combatHeal(p *Player) {
	if v := a.m.combat.VitalsOf(p); v != nil {
		v.Now = v.Most
	}
}

// routeStop is a director of the route as a test walks it, run by its own graphs (encounter.go, directorGraph): the box where it
// starts (its trigger area's first box) and whether it is over.
func routeStop(t *testing.T, m *Match, index int) (start archives.Box, done func() bool) {
	t.Helper()
	for _, d := range m.waves.directors {
		if d.index == index && len(d.trigger) > 0 {
			b := d.trigger[0]
			return archives.Box{Rotation: b.Rotation, Centre: b.Centre, Half: b.Half}, func() bool { return d.done }
		}
	}
	t.Fatalf("the encounter runtime does not run director %d", index)
	return archives.Box{}, nil
}

// clearLine reports whether nothing of the map's collision stands between two points d metres apart; true while the collision
// loads (the tests' line of sight).
func (m *Match) clearLine(from, to [3]float64, d float64) bool {
	w := m.raysWorld()
	if w == nil || d == 0 {
		return true
	}
	direction := [3]float64{(to[0] - from[0]) / d, (to[1] - from[1]) / d, (to[2] - from[2]) / d}
	hit, _, blocked := w.RayHit(from, direction, d, collision.Shots, nil)
	return !blocked || hit >= d-0.3
}

// lethalAt reports whether the point is inside a kill volume.
func (m *Match) lethalAt(point [3]float64) bool {
	for _, v := range m.volumes {
		if v.Lethal() && v.Inside(point) {
			return true
		}
	}
	return false
}

// throttle sets the throttles of a command whose body at feet faces yaw (s16 units) toward next.
func throttle(yaw float64, c *commands.Command, feet, next [3]float64) {
	dx, dz := next[0]-feet[0], next[2]-feet[2]
	d := math.Hypot(dx, dz)
	if d == 0 {
		return
	}
	angle := yaw * 2 * math.Pi / 65536
	c.Forward = int(math.Round((dx*math.Sin(angle) + dz*math.Cos(angle)) / d * 127))
	c.Right = int(math.Round((-dx*math.Cos(angle) + dz*math.Sin(angle)) / d * 127))
}

// madeFoes are the living made bodies of another team than team: the mission's units.
func madeFoes(a *bench, team int) []*entities.Entity {
	if a.m.made == nil {
		return nil
	}
	var out []*entities.Entity
	for e := range a.m.made.Each() {
		if e.Body && !e.Died() && !e.Gone() && a.m.madeTeam(e) != team {
			out = append(out, e)
		}
	}
	return out
}

// madeChest is the middle of a made body, where a player aims at it.
func madeChest(a *bench, e *entities.Entity) [3]float64 {
	return [3]float64{e.Position.X, e.Position.Y + a.m.bodyMiddle(e.ID), e.Position.Z}
}

// islandNodes is the size in nodes of the navigation's island under the point; 0 off the walkable set.
func islandNodes(grid *nav.Grid, p [3]float64) int {
	island, ok := grid.IslandOf(f32x3(p))
	if !ok {
		return 0
	}
	return island.Nodes
}

// botPlayer is the bot whose player entity is entity (Match.SpawnBot's answer); nil for none.
func (a *bench) botPlayer(entity uint32) *Player {
	for _, o := range a.m.players {
		if o.bot != nil && o.entity == entity {
			return o
		}
	}
	return nil
}
