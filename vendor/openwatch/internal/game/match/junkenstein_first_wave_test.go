// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

func TestJunkensteinZomnicsDetonateAtTheGate(t *testing.T) {
	const zomnic = 0x04000000000016BE
	const gateHint = 0x0D800000000020B5
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapJunkensteinsRevenge, guidname.ModeJunkensteinsRevenge, "Junkenstein's Revenge", false, []int{4})
	if !ok {
		t.Fatal("Junkenstein's Revenge is unavailable")
	}
	cache := filepath.Join(filepath.Dir(gamedatatest.Cache(t)), "collision")
	lib, err := collision.NewLibrary(filepath.Join(gamedatatest.RepoRoot(t), "data"), cache, "", deps.Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	grid := lib.NavigationNow(game.MapGUID)
	if grid == nil || !grid.HasTactical() || lib.WorldFor(game.MapGUID, game.Name, false, &game.ModeGUID) == nil {
		t.Skip("the Junkenstein collision cache with tactical volumes is unavailable")
	}
	var gate [3]float64
	for _, p := range deps.Graphs.Placeables(game.MapGUID) {
		if data.GUID(p.Instance("STUECHintPointInstanceData")["m_identifier"]) == gateHint {
			gate = p.Position
			break
		}
	}
	if gate == [3]float64{} {
		t.Fatal("the map has no C88 gate hint")
	}
	a := newBenchCard(t, game, guidname.TypeCard|0x3C, serverOnly(func(d *Deps) {
		d.Collision = lib
		d.Rand = expr.NewRand(5734931952555807955)
	}))
	left, right := a.join(1, "Cassidy", 0), a.join(2, "Tracer", 0)
	a.spawn(left)
	a.spawn(right)
	a.pick(left, guidname.HeroCassidy)
	a.pick(right, guidname.HeroTracer)

	arrivals := map[uint32]bool{}
	offIsland := map[uint32]expr.Vec3{}
	exploded := map[uint32]expr.Vec3{}
	var firstPawn uint32
	pathNodes := map[int]int{}
	var definition, hint expr.Value
	runtime.RanHook = func(inst *runtime.Instance, n *graph.Node) {
		if a.m.made == nil {
			return
		}
		e := a.m.made.Get(inst.Comp.Entity)
		if e == nil {
			return
		}
		if e.Pawn != 0 && (firstPawn == 0 || firstPawn == e.Pawn) {
			if pawn := a.m.made.Get(e.Pawn); pawn != nil && pawn.Definition == zomnic {
				switch {
				case inst.Graph.Index == 0xC95 && n.Pos == 14:
					firstPawn = e.Pawn
					definition = inst.EvalFieldOf(n.Class, n.Fields, "m_switchValue", nil, false)
				case inst.Graph.Index == 0xC88:
					pathNodes[n.Pos]++
					if n.Pos == 5 {
						hint = inst.EvalFieldOf(n.Class, n.Fields, "m_value", nil, false)
					}
				}
			}
		}
		switch {
		case inst.Graph.Index == 0xC88 && n.Pos == 14:
			arrivals[e.Pawn] = true
		case inst.Graph.Index == 0xC87 && n.Pos == 20:
			if pawn := a.m.made.Get(e.Pawn); pawn != nil {
				offIsland[pawn.ID] = pawn.Position
			}
		case inst.Graph.Index == 0xC89 && n.Pos == 45:
			exploded[e.ID] = e.Position
		}
	}
	t.Cleanup(func() { runtime.RanHook = nil })

	mainStarts := map[uint32]struct {
		at   expr.Vec3
		when float64
	}{}
	for elapsed := 0.0; elapsed < 50 && !a.m.over(); elapsed += 0.125 {
		a.keepAlive([]*Player{left, right})
		a.run(0.125)
		if a.m.made == nil {
			continue
		}
		for e := range a.m.made.Each() {
			if e.Definition != zomnic || e.Died() || !onJunkensteinMainIsland(grid, e) {
				continue
			}
			if _, seen := mainStarts[e.ID]; !seen {
				mainStarts[e.ID] = struct {
					at   expr.Vec3
					when float64
				}{e.Position, a.now}
			}
		}
		for id, start := range mainStarts {
			if at, bombed := offIsland[id]; bombed && grid.OnMainIsland([3]float32{float32(at.X), float32(at.Y), float32(at.Z)}) {
				t.Fatalf("Zomnic %X started on the main path at %v and received the off-island detonation at %v, %.1f m from the gate", id, start.at, at, math.Hypot(at.X-gate[0], at.Z-gate[2]))
			}
			if at, bombed := exploded[id]; bombed && arrivals[id] {
				if d := math.Hypot(at.X-gate[0], at.Z-gate[2]); d > 3 {
					t.Fatalf("Zomnic %X followed the arrival path but exploded %.1f m from the gate's authored hint", id, d)
				}
				if !left.hasBody || !right.hasBody {
					t.Fatal("the defenders did not enter the round")
				}
				t.Logf("Zomnic %X reached the gate from %v and exploded at %v, %.2f m from the hint and %.2f s after its spawn", id, start.at, at, math.Hypot(at.X-gate[0], at.Z-gate[2]), a.now-start.when)
				return
			}
		}
	}
	if firstPawn != 0 {
		intent, _ := a.m.made.MovementIntent(firstPawn)
		hintEntity := expr.ToEntity(hint)
		point, _, placed := (madeHost{a.m}).Place(hintEntity)
		t.Logf("first Zomnic %X definition %v hint %X at %v (placed %v), C88 nodes %v, move %v target %v (known %v), arrival radius %.3f", firstPawn, definition, hintEntity, point, placed, pathNodes, intent.Move, intent.Target, intent.HasTarget, intent.Arrive)
	}
	t.Fatalf("no Zomnic followed its arrival detonation path: stage=%d main starts=%d arrivals=%d off island=%d explosions=%d", a.m.stage(), len(mainStarts), len(arrivals), len(offIsland), len(exploded))
}

func onJunkensteinMainIsland(grid interface{ OnMainIsland([3]float32) bool }, e *entities.Entity) bool {
	return grid.OnMainIsland([3]float32{float32(e.Position.X), float32(e.Position.Y), float32(e.Position.Z)})
}
