// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"sync/atomic"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/tasks"
)

// The navigation re-cut: the parts of the walkable set that the map's doors, breakables and other objects marked for it take out
// of it while they stand where they stand.
//
// Stated: the developers say the path data system rebuilds the walkable surfaces where a door opens or a breakable breaks, by
// voxelizing, on the server and on the client alike (the architecture talk, 00:48:15 to 00:49:25). DATA: an entity is marked by one
// of four components, STUScriptedPathdataInvalidateComponent (52 of the client's component table is Inferred, 53 Moving, 54 Idle,
// 55 Scripted), or by its STUBreakableComponent's m_invalidatePathdata (+0xA). The doors' graphs say when: 0xF65 re-cuts with the
// door's current pose 2 s after its kick (n30 -> n47 -> n46, a server-only state; n48 is the client's own), 0xD58 pushes the alias
// of its gate's coming pose (0x0C80...11 on 0x715, ...15 on 0x76D and at its entry) as it is told to move, before its clip plays.
// CODE: the client keeps no logic in the components; its Scripted state
// and the force action file the entity on the list its path data system re-bakes the
// grid round. The
// map's data holds walkable voxels where a door's hulls stand shut (Retribution's doors 0x23ED, Uprising's gate 0x17B6 and door
// 0x2092, the 0xD32 doors of all three) and under the marked statics: the grid was built without them, and the cut puts them in.
//
// INFERRED, the server's rule (the client's re-bake is not read): an entity with a mark takes out of the walkable set the box round
// each of its hulls that stop a mover, widened by doorClear about and doorBelow under, as it stands now; a Scripted entity whose
// collision animation holds an alias stands, for the cut, in the last pose of that alias's clip (where the move it is told of
// ends), and cuts only if that pose is where it stands shut (a box round one hull cannot leave a doorway in it: Uprising's gate
// 0x17B6 is one mesh whose box is the same open and shut); an entity broken, gone or switched off takes nothing. The cut follows at once: no time for the re-bake is known. A box
// that holds no walkable voxel is left out, as it takes nothing.

// pathMarkClasses are the components that mark an entity for the navigation re-cut.
var pathMarkClasses = []string{
	"STUScriptedPathdataInvalidateComponent",
	"STUIdlePathdataInvalidateComponent",
	"STUInferredPathdataInvalidateComponent",
	"STUMovingPathdataInvalidateComponent",
}

// pathMark is how a definition marks its entities for the re-cut.
type pathMark uint8

const (
	pathUnmarked pathMark = iota
	pathMarked            // Idle, Inferred, Moving, or a breakable's m_invalidatePathdata: the hulls as they stand
	pathScripted          // Scripted: the pose of its collision animation's alias, else as they stand
)

// pathCut is a solid's last cut: the boxes, and what they were built from (the box round its hulls, or with an alias where it stands).
type pathCut struct {
	built     bool
	low, high [3]float64
	alias     uint64
	boxes     []nav.Box
}

// pathMarkOf is how a definition marks its entities, read once per definition.
func (m *Match) pathMarkOf(definition uint64) pathMark {
	if mark, ok := m.pathMarks[definition]; ok {
		return mark
	}
	mark := pathUnmarked
	if m.deps.Graphs != nil {
		if d, ok := m.deps.Graphs.Definition(definition); ok {
			for _, class := range pathMarkClasses {
				if d.Has(class) {
					mark = pathMarked
				}
			}
			if d.Has(pathMarkClasses[0]) {
				mark = pathScripted
			}
			if mark == pathUnmarked && data.Truthy(d.ComponentField("STUBreakableComponent", "m_invalidatePathdata")) {
				mark = pathMarked
			}
		}
	}
	if m.pathMarks == nil {
		m.pathMarks = map[uint64]pathMark{}
	}
	m.pathMarks[definition] = mark
	return mark
}

// pathCuts are the boxes the walkable set has taken out of it now, for a way search (floor.doors) and the island facts.
//
// Before the players have control every door counts as shut where it stands shut (its rest box): the active spawn's doors take their
// opening clip at the match's first frame and their closing one only 2 s into the assemble (MEASURED, playtest 20261107-1615 Lijiang:
// doors 0x493/0x494/0x689/0x68A open from the create to 2 s into stage 1; the s50 sim the same for 0x8DD/0x8DE), while the fillers
// have bodies from the create on. A way through that open door took an Orisa to the point before the round (it stood there while the
// door was shut) and left fillers in the doorway when the leaf shut, stuck between it and the ramp. In attack-map setup,
// the mode opens the defenders' exits. Follow the door graphs from that stage so defenders can reach the objective.
func (m *Match) pathCuts() []nav.Box { return m.pathCutsOf(false) }

// pathCutsOf are pathCuts, or with doorsOnly the doors' alone: the cut of a walker that ignores static obstacles
// (driver.AIEngine.IgnoresStaticObstacles). INFERRED from the class's name, which has no client code: a payload is one, a shut door is not.
func (m *Match) pathCutsOf(doorsOnly bool) []nav.Box {
	var out []nav.Box
	grid := m.navigation()
	_, setup := m.defendingTeamInSetup()
	early := !m.controlReleased() && !setup
	seen := map[int]bool{}
	for i := range m.solids {
		s := &m.solids[i]
		if s.broken || s.runner != nil && s.runner.SwitchedOff() {
			continue
		}
		_, door := m.doorSolids[s.object.Entity()]
		if door && early && s.slide != nil {
			out = append(out, cutBox(s.slide.restLow, s.slide.restHigh))
			continue
		}
		if doorsOnly && !door {
			continue
		}
		mark := m.pathMarkOf(s.object.Definition)
		if mark == pathUnmarked || seen[s.object.Placeable] {
			continue // a breakable's prop and its object are one entity: its hulls once
		}
		seen[s.object.Placeable] = true
		out = append(out, s.cutBoxes(mark, grid, i)...)
	}
	return out
}

// cutBoxes are the boxes of the solid's cut, built again when its hulls or its collision animation's alias changed.
func (s *solid) cutBoxes(mark pathMark, grid *nav.Grid, number int) []nav.Box {
	var alias uint64
	if mark == pathScripted && s.runner != nil && s.slide != nil {
		if a, _, on := s.runner.CollisionClip(); on {
			if _, linked := s.slide.clips.ClipOf(s.slide.definition, a); linked {
				alias = a
			}
		}
	}
	c := &s.cut
	s.settle(number)
	low, high := s.low, s.high
	if alias != 0 {
		low, high = s.at, s.at // posed by the alias: where the solid stands, not where its hulls have got to in the clip
	}
	if c.built && c.low == low && c.high == high && c.alias == alias {
		return c.boxes
	}
	c.built, c.low, c.high, c.alias, c.boxes = true, low, high, alias, nil
	obstacles := s.obstacles
	if alias != 0 {
		var shut bool
		if obstacles, shut = s.posedAtEnd(alias, number); !shut {
			return nil // the pose stands open: the box round a hull that holds its doorway, as a gate's frame does, would still close it
		}
	}
	for _, o := range obstacles {
		if o.Shape == nil || o.Shape.Mask&collision.Mover == 0 {
			continue
		}
		b := cutBox([3]float64{float64(o.Shape.FatLow[0]), float64(o.Shape.FatLow[1]), float64(o.Shape.FatLow[2])},
			[3]float64{float64(o.Shape.FatHigh[0]), float64(o.Shape.FatHigh[1]), float64(o.Shape.FatHigh[2])})
		if grid == nil || grid.Holds(b) {
			c.boxes = append(c.boxes, b)
		}
	}
	return c.boxes
}

// posedAtEnd are the solid's obstacles with its hulls in the last pose of an alias's clip, built on a copy (the solid itself stays
// as it stands), and whether that pose is where the object stands shut: each hull that stops a mover within closedSlack of where
// the model's own pose has it.
func (s *solid) posedAtEnd(alias uint64, number int) ([]contacts.Obstacle, bool) {
	clip, linked := s.slide.clips.ClipOf(s.slide.definition, alias)
	if !linked {
		return s.obstacles, true
	}
	end := s.posedCopy(clip.Poses(clip.Seconds), number)
	rest := s.posedCopy(nil, number)
	if end == nil || rest == nil {
		return s.obstacles, true
	}
	posed, own := moverHulls(end.obstacles), moverHulls(rest.obstacles)
	if len(posed) != len(own) {
		return end.obstacles, false
	}
	for i := range posed {
		for k := range 3 {
			if math.Abs(float64(posed[i].FatLow[k]-own[i].FatLow[k])) > closedSlack || math.Abs(float64(posed[i].FatHigh[k]-own[i].FatHigh[k])) > closedSlack {
				return end.obstacles, false
			}
		}
	}
	return end.obstacles, true
}

// posedCopy is a copy of the solid with its hulls in a pose (nil: the model's own) where it stands; nil when the model gives no shapes.
func (s *solid) posedCopy(poses map[uint32]props.BonePose, number int) *solid {
	shapes := s.slide.library.ObjectShapesPosed(s.slide.definition, poses)
	if len(shapes) == 0 {
		return nil
	}
	c := *s
	c.shapes, c.geoms = shapes, nil
	c.posed = s.slide.library.ObjectFramesPosed(s.slide.definition, poses)
	c.buildAt(s.at, s.rotation, number)
	return &c
}

// moverHulls are the shapes of the obstacles that stop a mover.
func moverHulls(obstacles []contacts.Obstacle) []*contacts.StaticShape {
	var out []*contacts.StaticShape
	for _, o := range obstacles {
		if o.Shape != nil && o.Shape.Mask&collision.Mover != 0 {
			out = append(out, o.Shape)
		}
	}
	return out
}

// cutBox is the box a hull's bounds take out of the walkable set: a little wider than the hull, as a walker's middle does not get
// nearer, and down under it, as a door's hulls may stop over its sill.
func cutBox(low, high [3]float64) nav.Box {
	return nav.Box{
		Low:  [3]float32{float32(low[0] - doorClear), float32(low[1] - doorBelow), float32(low[2] - doorClear)},
		High: [3]float32{float32(high[0] + doorClear), float32(high[1]), float32(high[2] + doorClear)},
	}
}

// pathPrecut cuts a match's list of path cuts off the tick when it changed (precutPaths), so the first bot question about a new
// door list finds its cut kept (Oasis: a stage's spawn doors shut 4 s before a bot asks, and the cut cost 16 ms of the tick
// that asked). The cut is the one the question would make (nav.Grid.IslandsAround): a question that comes first waits for it.
type pathPrecut struct {
	key     uint64
	want    atomic.Pointer[precutList] // the newest list to cut
	running atomic.Bool
}

type precutList struct {
	grid *nav.Grid
	list []nav.Box
}

// precutEvery is the ticks between two looks at the list of path cuts for precutPaths (0.5 s): the list costs 0.3 ms a tick to
// build on Oasis, whose bobbing slabs move every tick.
const precutEvery = 32

// precutPaths starts the cut of the list of path cuts off the tick when it changed since the last tick it was called.
func (m *Match) precutPaths() {
	grid := m.navigation()
	if grid == nil {
		return
	}
	list := m.pathCuts()
	key := nav.BoxesKey(list)
	if key == m.precut.key {
		return
	}
	m.precut.key = key
	m.precut.start(m.deps.Log, grid, list)
}

// start cuts the list on the grid off the tick, after the lists it is cutting now: the newest list wanted is the next it cuts.
func (p *pathPrecut) start(log tasks.Warner, grid *nav.Grid, list []nav.Box) {
	p.want.Store(&precutList{grid: grid, list: list})
	if p.running.CompareAndSwap(false, true) {
		go p.run(log)
	}
}

// run cuts the newest list wanted until none is left. A cut that panics is left out: the bot that asks for it cuts it.
func (p *pathPrecut) run(log tasks.Warner) {
	for {
		if w := p.want.Swap(nil); w != nil {
			tasks.Contain(log, "a cut of the bots' paths", func() { w.grid.IslandsAround(w.list) })
			continue
		}
		p.running.Store(false)
		if p.want.Load() == nil || !p.running.CompareAndSwap(false, true) {
			return // none wanted, or a newer run took it
		}
	}
}
