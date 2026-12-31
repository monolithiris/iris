// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Where a body that its graph drives by AutoInput (STUStatescriptStateAutoInput) runs. Its keys are none (the string every use hands it is
// empty), so the run's way is not in the state: it is the point of the dash the same launcher's chain sends the body to next.
// The tutorial's steps launch 0x9D1 (AutoInput) on their guide, wait 1.1 to 2.6 s, then launch 0x992 on it, whose dash goes to
// the marker its parameter 0x2BE tags (0xB55 n84 then n2, ...); the guide runs toward that marker and blinks the rest, as on
// retail, never along a turn that faces a wall. INFERRED: what the client's body does under the empty keys is not read.

// TargetTagType is the type bits of an 06C target tag GUID (0x0D60...): a launch names the marker its dash goes to by a tag.
const TargetTagType = 0x0D60

// lookAhead is how many nodes of the launcher's chain are walked to find the next dash.
// HYPOTHESIS (main's value, no stock reading): 12 nodes reach every dash of the tutorial's step chains.
const lookAhead = 12

// runAhead tells a body's world where a launch of a graph with an AutoInput state will run it: toward the next point-dash of the
// launching node's chain on the same body, until the dash's reach from it.
func runAhead(inst *runtime.Instance, node *graph.Node, g *graph.Graph, target uint32, world runtime.World) {
	driver, ok := world.(BodyDriver)
	if !ok || !holds(g, autoInputClass) {
		return
	}
	if to, reach, found := nextDash(inst, node, target); found {
		driver.RunToward(to, reach)
	}
}

// holds reports whether a graph has a node of the class.
func holds(g *graph.Graph, class string) bool {
	for _, n := range g.Nodes {
		if n != nil && n.Class == class {
			return true
		}
	}
	return false
}

// nextDash walks the chain after a launching node (actions by their out plug, states by their finished plug) to the next launch
// on the same entity of a graph whose dash aims at a point, and gives that point (the place of the entity a tag in its parameters
// names, or a point given there) and the dash's reach.
func nextDash(inst *runtime.Instance, from *graph.Node, target uint32) (expr.Vec3, float64, bool) {
	seen := map[*graph.Node]bool{from: true}
	queue := []*graph.Node{from}
	for steps := 0; len(queue) > 0 && steps < lookAhead; steps++ {
		n := queue[0]
		queue = queue[1:]
		plug := "m_outPlug"
		if n.IsState() {
			plug = "m_onFinishedPlug"
		}
		for _, link := range n.Links(plug) {
			next := inst.Graph.Node(link.Pos)
			if next == nil || seen[next] {
				continue
			}
			seen[next] = true
			if next.Class == "STUStatescriptActionPlayScript" && launchesOn(inst, next, target) {
				if to, reach, ok := dashOf(inst, next); ok {
					return to, reach, true
				}
			}
			queue = append(queue, next)
		}
	}
	return expr.Vec3{}, 0, false
}

func launchesOn(inst *runtime.Instance, node *graph.Node, target uint32) bool {
	// read as the launch itself reads them (launch.go, m_targets by reference): a list names every target
	for _, e := range entitiesOf(inst.EvalFieldOf(node.Class, node.Fields, "m_targets", nil, true)) {
		if e == target {
			return true
		}
	}
	return false
}

// dashOf is the point a PlayScript's graph dashes to and the dash's reach: the graph has a dash with m_overrideDstPos, and the launch
// hands it a point or a tag.
func dashOf(inst *runtime.Instance, node *graph.Node) (expr.Vec3, float64, bool) {
	index, _, ok := launchGraph(inst, node)
	if !ok {
		return expr.Vec3{}, 0, false
	}
	g := inst.Comp.Graphs().Graph(index)
	if g == nil {
		return expr.Vec3{}, 0, false
	}
	reach, aims := 0.0, false
	for _, n := range g.Nodes {
		if n != nil && n.Class == dashClass && n.Field(stuname.M_overrideDstPos) != nil {
			reach, aims = data.Float(data.Obj(n.Field(stuname.M_distance))["m_value"]), true
		}
	}
	if !aims {
		return expr.Vec3{}, 0, false
	}
	for _, v := range messageParams(inst, node).ByID {
		switch x := v.(type) {
		case expr.Vec3:
			return x, reach, true
		case expr.Asset:
			if dir, isDir := runtime.DirectoryOf(inst.Comp.World); isDir && x.GUID>>48 == TargetTagType {
				if found := dir.Tagged(x.GUID); len(found) > 0 {
					return inst.Comp.World.Position(found[0]), reach, true
				}
			}
		}
	}
	return expr.Vec3{}, 0, false
}
