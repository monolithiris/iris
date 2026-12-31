// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/match"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// The agreement harness's world beyond the own body: the client half's (ow-script harness hero_world) enemy, another body of
// the same hero on team 1, 12 m ahead of the own body (+z) and facing it, which the target searches of both halves find (the
// hook's TrackTargets 0x1C8 n17); and the own body's mover, which flies a MoveTo's held flight as the match's does.
const (
	agreeEnemyID   = 0xA0000201
	agreeEnemyAt   = 12.0
	agreeEnemyWord = 0x0001_4041 | 0x80_0000<<1
	// The client half has no hit shapes for the bodies, so its target search takes its default capsule and eye (ow-script
	// adapter.rs BODY_RADIUS, BODY_HEIGHT, DEFAULT_EYE_HEIGHT); the server half takes the same so the halves search alike.
	// These are the harness's sizes, not a game rule.
	agreeRadius, agreeHeight, agreeEye = 0.4, 1.8, 1.55
)

// agreeWorld is the harness's match as the target searches see it (query.World): the own body (where its mover stands) and the
// enemy; no map, so every sight ray is clear (the client half has no collision scene either).
type agreeWorld struct {
	own  uint32
	feet func() [3]float64
}

var _ query.World = agreeWorld{}

func (w agreeWorld) Facts(entity uint32) (query.Facts, bool) {
	switch entity {
	case w.own:
		return query.Facts{Entity: w.own, Position: w.feet(), Eye: agreeEye, Height: agreeHeight, Radius: agreeRadius, Team: 0,
			Hero: true, Word: agreeFilterWord}, true
	case agreeEnemyID:
		return query.Facts{Entity: agreeEnemyID, Position: [3]float64{0, 0, agreeEnemyAt}, Yaw: 32768, Eye: agreeEye,
			Height: agreeHeight, Radius: agreeRadius, Team: 1, Hero: true, Word: agreeEnemyWord}, true
	}
	return query.Facts{}, false
}

func (w agreeWorld) OwnerEntity(entity uint32) uint32 { return entity }
func (w agreeWorld) FreeForAll() bool                 { return false }
func (w agreeWorld) Clear(query.SightRay) bool        { return true }

func (w agreeWorld) Candidates() []query.Facts {
	own, _ := w.Facts(w.own)
	enemy, _ := w.Facts(agreeEnemyID)
	return []query.Facts{own, enemy}
}

// wireAgreeWorld gives the body's world the harness's target search and the enemy's place.
func wireAgreeWorld(b *driver.BodyScript, w agreeWorld) {
	b.World.TeamSlots = agreeTeamSlots
	b.World.Search = func(s *runtime.State) []uint32 { return query.SearchOf(w, s) }
	b.World.Distances = func(s *runtime.State, targets []uint32) []float64 { return query.DistancesOf(w, s, targets) }
	place := b.World.AI.Place
	b.World.AI.Place = func(entity uint32) (expr.Vec3, bool) {
		if entity == agreeEnemyID {
			return expr.Vec3{Z: agreeEnemyAt}, true
		}
		if place != nil {
			return place(entity)
		}
		return expr.Vec3{}, false
	}
}

// agreeMoverOn says whether the own body runs with its mover (OW_AGREE_MOVER=0 turns it off: the body stands at the origin,
// as before vf14).
func agreeMoverOn() bool { return os.Getenv("OW_AGREE_MOVER") != "0" }

// agreeFloor is the harness's map: a flat floor at y=0, 200 m square (the client half has none; a held flight over flat ground
// meets nothing either way).
func agreeFloor() *collision.World {
	const size = 100.0
	return collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size},
	}, nil, nil, "agree-floor", nil)
}

// agreeMover is the own body's mover on the floor, from the hero's mover data (the common body's when the data has none).
func agreeMover(t testing.TB, f *fixture, b *driver.BodyScript, s agreeScript) *mover.Mover {
	ms := mover.NewMovers(f.store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	data, ok := ms.Find(b.Record.GUID, nil)
	if !ok {
		data = mover.DefaultData()
	}
	world := agreeFloor()
	var grid *nav.Grid
	if s.Map != 0 {
		world, grid = agreeMap(t, s.Map)
	}
	mv := ms.New(s.Spawn, 0, world, data, 0x8)
	if grid != nil {
		mv.SetNavigation(grid)
	}
	pushes := &[]mover.VelocityEntry{}
	agreeHarnessMu.Lock()
	if s.Map != 0 { // the script's casts and sweeps meet the map the body walks, as in the match (the floor's harness keeps none)
		agreeCollision[mv] = match.HarnessCollision(world)
	}
	agreePushes[mv] = pushes
	agreeHarnessMu.Unlock()
	match.WireHarnessMoves(mv, b, pushes)
	return mv
}

// agreeMaps are the real maps' collision (the map's static soup and objects as the match loads them for no game mode) and
// navigation, loaded once per test binary from the shared collision cache beside the graph cache (built from the install when
// missing: OW_CLIENT_EXE).
var agreeMaps = map[uint64]struct {
	w *collision.World
	g *nav.Grid
}{}

func agreeMap(t testing.TB, guid uint64) (*collision.World, *nav.Grid) {
	if m, ok := agreeMaps[guid]; ok {
		return m.w, m.g
	}
	gamePath := ""
	if exe := os.Getenv("OW_CLIENT_EXE"); exe != "" {
		gamePath = filepath.Join(t.TempDir(), "game_path.txt")
		if err := os.WriteFile(gamePath, []byte(exe), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	library, err := collision.NewLibrary(scripttest.FindData(t), filepath.Join(filepath.Dir(gamedatatest.Cache(t)), "collision"), gamePath, nil, agreeQuiet{})
	if err != nil {
		t.Fatal(err)
	}
	w := library.WorldFor(guid, fmt.Sprintf("map %X", guid), true, nil)
	if w == nil {
		t.Fatalf("no collision for map %X", guid)
	}
	g := library.NavigationNow(guid)
	agreeMaps[guid] = struct {
		w *collision.World
		g *nav.Grid
	}{w, g}
	return w, g
}

type agreeQuiet struct{}

func (agreeQuiet) Infof(string, ...any) {}
func (agreeQuiet) Warnf(string, ...any) {}

// agreeHarnessMu guards agreeCollision and agreePushes: the harness tests run in parallel (a concurrent map write killed the
// driver package under the full regression, 2026-11-03).
var agreeHarnessMu sync.Mutex

// agreeCollision is each real-map harness body's script collision (match.HarnessCollision of the map's world).
var agreeCollision = map[*mover.Mover]driver.Collision{}

// agreePushes are the velocity entries each harness body's script hung in the frame it last ran (match.WireHarnessMoves).
var agreePushes = map[*mover.Mover]*[]mover.VelocityEntry{}

// agreeHarness is a harness body's script collision (agreeCollision), nil for a floor body.
func agreeHarness(mv *mover.Mover) driver.Collision {
	agreeHarnessMu.Lock()
	defer agreeHarnessMu.Unlock()
	return agreeCollision[mv]
}

// agreeStep is one command frame as the match runs it (match/movement.go): the mover steps, the body's script runs with the
// mover's side of the command (match/bodyscript.go bodyCommand), a state's move relocates the mover, and the held flight the
// script now holds is hung for the next tick (match/mods.go trackControllers; the wall, ledge, roll, rope and thrusts are not).
func agreeStep(b *driver.BodyScript, mv *mover.Mover, frame, buttons, forward, right int) {
	if mv == nil {
		b.Run(driver.Command{Frame: frame, Buttons: buttons, Forward: forward, Right: right, View: &driver.View{}})
		return
	}
	mv.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Buttons: buttons, Forward: forward, Right: right,
		Subframe: commands.NoSubframe}, 0.016, frame)
	position, velocity, speed := mv.Position, mv.Velocity, mv.SpeedScale()
	b.Run(driver.Command{Frame: frame, Buttons: buttons, Forward: forward, Right: right, View: &driver.View{}, Position: &position, Velocity: &velocity,
		SpeedScale: &speed, Movement: match.HarnessMovement(mv), Slide: mv.Slide, Capsule: mv.CapsuleOffset, CastCapsule: mv.CastCapsule, HeldStatus: mv.PullStatus,
		WallAhead: mv.WallProgress, EyeOffset: mv.SetEyeOffset, Collision: agreeHarness(mv)})
	agreeHarnessMu.Lock()
	pushes := agreePushes[mv]
	agreeHarnessMu.Unlock()
	if pushes != nil {
		match.HangHarnessPushes(mv, pushes, frame)
	}
	if moved, ok := b.TakeMove(); ok {
		mv.Relocate(moved)
	}
	if b.TakeJump() {
		mv.Discontinue()
	}
	match.ScriptMovement(mv, b, frame) // controllers, flight, mods, pushes and thrusts for the next tick (match/movement.go)
}

// The harness's enemy is found by the hook's target search as the client half's is: Roadhog's hook (0x1C8) lists it in the frame
// its tip reaches it (n17 TrackTargets, f31, as the client half's trace has it), and Genji's dash (0x1DB s1, a held MoveTo) is
// flown by the mover, ending in f30 (f28 without the mover, as the body stood at the origin).
func TestTheAgreementHarnessHasTheEnemyAndTheMover(t *testing.T) {
	if !agreeMoverOn() {
		t.Skip("OW_AGREE_MOVER=0")
	}
	f := loadFixture(t)
	trace := func(name string) string {
		raw, err := os.ReadFile(filepath.Join("testdata", "agree", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		s, err := parseAgreeScript(raw)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(agreeTrace(t, f, s), "\n")
	}
	if hook := trace("roadhog_hook"); !strings.Contains(hook, `{"f":31,"g":"0x1C8","id":375,"k":"var","o":0,"v":["ent"],"w":"0x1C8 n17 STUStatescriptStateTrackTargets"}`) {
		t.Fatal("the hook's TrackTargets did not find the enemy in f31")
	}
	if dash := trace("genji_dash"); !strings.Contains(dash, `{"c":"STUStatescriptStateMoveTo","f":30,"g":"0x1DB","k":"off","o":0,"s":1}`) {
		t.Fatal("the dash's held MoveTo did not end in f30")
	}
}

// agreeTeamSlots is the team list of the agreement traces' match on both halves (ow-script harness AGREE_TEAM_SLOTS): teams 0
// and 1 of six places each, the own body on team 0.
func agreeTeamSlots(team int) (int, bool) {
	if team == 0 || team == 1 {
		return 6, true
	}
	return 0, false
}
