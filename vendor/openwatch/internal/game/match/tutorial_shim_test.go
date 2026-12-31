// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// Shims that let main's Tutorial tests (PR #82) read our match through our helpers (from main, tu14). Where our match has no
// such mechanism the shim answers what ours has, so the test fails honestly.

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// shows reports whether the client was last sent a create (and no destroy since) of the entity.
func (o *testBox) shows(entity uint32) bool {
	shown := false
	for _, u := range o.entities {
		if u.Entity == entity {
			shown = u.Op == world.OpCreate || (shown && u.Op != world.OpDestroy)
		}
	}
	return shown
}

// destroys reports whether the client was sent a destroy of the entity.
func (o *testBox) destroys(entity uint32) bool {
	for _, u := range o.entities {
		if u.Entity == entity && u.Op == world.OpDestroy {
			return true
		}
	}
	return false
}

// madeVar is a variable of a made entity's own statescript (main: modeHost.EntityVar).
func madeVar(m *Match, entity uint32, id int) expr.Value {
	if m.made == nil {
		return nil
	}
	e := m.made.Get(entity)
	if e == nil || e.Component() == nil {
		return nil
	}
	if v := e.Component().EntityVar(id, false); v != nil {
		return v.Value()
	}
	return nil
}

// madeTags is a made entity's tags (main: Match.madeTags).
func (m *Match) madeTags(entity uint32) (map[uint64]bool, bool) {
	if m.made == nil || m.made.Get(entity) == nil {
		return nil, false
	}
	return m.bodyTags(entity)
}

// madeIsBody: a made entity that moves as a body (main: Entity.IsBody).
func madeIsBody(e *entities.Entity) bool { return e.Mover() != nil }

// madeTeam is a made entity's team (main: Entity.HasTeam, Entity.Team).
func madeTeam(e *entities.Entity) (int, bool) { return e.TeamIndex() }

// swingDoor is the swinging doors' graph 0x42 (main: mapobjs.SwingDoor).
const swingDoor = 0x42

// movementScale is the scale a movement record carries (world.Movement.Scale; 0 is the reference 1).
func movementScale(m *world.Movement) float64 {
	if m.Scale == 0 {
		return 1
	}
	return m.Scale
}

// assembleCountdown reports an "assemble your team" countdown (main: Match.assembleEnds.IsSet): ours marks a match that plays from
// its start with its assemble end set to the start (playFromStart), which is no countdown.
func assembleCountdown(m *Match) bool {
	return m.assembling() || m.assembleEnds.IsSet() && !m.modePlaysFromStart()
}

const (
	btnReload = 0x400 // from main (golden_fights_test.go)
	btnMelee  = 0x800 // from main (golden_genji_test.go)
)

// modeSnapshot is the mode entity as the clients would have it now (main: Observers.SnapshotOf(modeEntity)).
func modeSnapshot(m *Match) *driver.Snapshot {
	snap := m.modePlay.replica.Snapshot(driver.Source{Comp: m.modePlay.mode.Comp, Frame: m.modePlay.frame}, false)
	modeAdjust(snap)
	return snap
}

// modeHost is the mode's host as main's tests reach it: its AI spawners and its broadcasts.
type modeHost struct{ m *Match }

func (h modeHost) SpawnAI(identifier uint64) { h.m.spawnAI(identifier) }
func (h modeHost) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	h.m.modePlay.mode.BroadcastAll(message, params, sender) // as the mode graph's broadcast does (modescript.World)
}

// objectDead reports whether a map object's breakable prop broke (main: mapobjs.Runner.Dead).
func objectDead(m *Match, entity uint32) bool {
	for _, s := range m.solids {
		if s.prop && s.object.Entity() == entity {
			return s.broken
		}
	}
	return false
}

func (h modeHost) Tagged(tag uint64) []uint32 { return h.m.modePlay.mode.Tagged(tag) }

// heldOf are the keys a made body's graphs hold (main: entities.Entity.Held): our body pet's drive (petDrive).
func heldOf(m *Match, e *entities.Entity) (forward, right float64) {
	if d := m.madeDrives[e.ID]; d != nil {
		return d.held()
	}
	return 0, 0
}

// madeMovement is a made body's movement record as the clients get it (main: Match.madeMovement; ours petMovements).
func (m *Match) madeMovement(e *entities.Entity) *world.Movement {
	return m.petMovement(e)
}

// installedLibrary is the collision library over the installed game (main: installedGamePathFile + NewLibrary).
func installedLibrary(t testing.TB) (*collision.Library, error) {
	gamePath, graphs := "", (*graph.Store)(nil)
	if gamedatatest.GameIfAny(t) != "" {
		gamePath = filepath.Join(t.TempDir(), "game_path.txt")
		if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
			t.Fatal(err)
		}
		graphs = gamedatatest.Graphs(t)
	}
	return libraryBeside(t, t.TempDir(), gamePath != "", graphs), nil
}

// zonePoints are the map's control points (graph 0xE8E) the match runs that have a zone (main: Match.points, startPoints): ours
// tests a body against the zone through the point's aura (Match.inArea) and keeps no list of its own.
func zonePoints(m *Match) int {
	n := 0
	for _, o := range m.deps.Objects.Objects(m.maps.MapGUID, m.maps.ModeGUID) {
		if hasGraph(o, 0xE8E) && len(o.Area) > 0 {
			n++
		}
	}
	return n
}
