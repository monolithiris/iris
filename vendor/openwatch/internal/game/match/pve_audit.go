// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The spawn service's audit lines: what the mission audit (the research tool's mission-audit --log) reads of a run that a
// snapshot tape cannot show (a spawn request's states are not replicated, and a tape sees a unit by its definition, not by
// what made it). Written only with the state trace on (OW174_STATE_TRACE=on), in the form the audit parses:
//
//	[audit] t=<seconds> enter graph=<hex> node=<n> owner=0x<entity>
//	[audit] t=<seconds> spawn graph=<hex> node=<n> made=<definition> entity=0x<id> method=<naked|door|vehicle|payload> [door=<placeable>] [performance=<id>]
//
// node is the node's place in the graph (graph.Node.Pos), the number the audit's items carry. An enter line is also written for a
// wave's launch on the mode entity (auditLaunch).

// auditMethod is how a unit came: at a point (naked), through a black door's performance (door), by a vehicle (vehicle).
type auditMethod string

const (
	auditNaked   auditMethod = "naked"
	auditDoor    auditMethod = "door"
	auditVehicle auditMethod = "vehicle"
)

// auditSource is what made a unit: the state that made it (a spawn request's, a creating state's; nil for a black door, whose
// activation is an order with no node, and for a creating action), the method, and for a door its placeable
// (graph.Point.Index) and performance.
type auditSource struct {
	request     *runtime.State
	method      auditMethod
	placeable   int
	performance uint64
}

func (m *Match) auditing() bool { return m.deps.Settings.StateTrace && m.deps.Log != nil }

// auditScriptMade traces a mode script's creations and the bodies of a legacy payload's CreateEntity actions on either
// the mode or a placeable. The payload passes the job ID (0x113F n9, 0x13CE n4), which identifies the request to report.
func (m *Match) auditScriptMade(body uint32, making nodes.Making, modeScript bool) {
	if !m.auditing() {
		return
	}
	if making.HasSpawnJob && m.waves != nil {
		for _, j := range m.waves.legacy {
			if j.id == making.SpawnJob && j.payload != nil {
				m.auditMade(body, auditSource{request: j.state, method: auditNaked})
				return
			}
		}
	}
	if modeScript {
		m.auditMade(body, auditSource{request: making.Keeper, method: auditNaked})
	}
}

// auditEnter writes that a state began: a spawn request the service takes.
func (m *Match) auditEnter(s *runtime.State) {
	if !m.auditing() || s == nil || s.Inst == nil {
		return
	}
	m.auditEnterNode(s.Inst, s.Node)
}

func (m *Match) auditEnterNode(inst *runtime.Instance, node *graph.Node) {
	m.deps.Log.Infof("[audit] t=%.2f enter graph=%X node=%d owner=0x%08X", m.now, inst.Graph.Index, node.Pos, inst.Comp.Entity)
}

// playScriptClass is the action that launches a graph on its targets (script/nodes playScript).
const playScriptClass = "STUStatescriptActionPlayScript"

// auditLaunch is the mode component's runtime.Component.Ran while auditing: it writes an enter line for a wave's launch, a
// StateSubScript that begins or a PlayScript that runs whose fields name a hero (02E) or an entity definition (040), the
// nodes the audit lists as waves (Uprising's 0xD48 n64 plays 0xE06 with the hero 0x179; 0xE06 n3 names entity 0x196B).
func (m *Match) auditLaunch(inst *runtime.Instance, node *graph.Node) {
	if node.Class != stuname.STUStatescriptStateSubScript && node.Class != playScriptClass {
		return
	}
	if namesUnit(node.Fields) {
		m.auditEnterNode(inst, node)
	}
}

// namesUnit reports whether a node's field value holds, at any depth, the GUID of a hero or an entity definition.
func namesUnit(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			if namesUnit(e) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if namesUnit(e) {
				return true
			}
		}
	case string:
		return len(x) == 18 && (strings.HasPrefix(x, "0x02E") || strings.HasPrefix(x, "0x040"))
	}
	return false
}

// auditMade writes that the service made a unit, with what made it.
func (m *Match) auditMade(body uint32, src auditSource) {
	if !m.auditing() {
		return
	}
	var line strings.Builder
	fmt.Fprintf(&line, "[audit] t=%.2f spawn", m.now)
	if s := src.request; s != nil && s.Inst != nil {
		fmt.Fprintf(&line, " graph=%X node=%d", s.Inst.Graph.Index, s.Node.Pos)
	}
	if e := m.madeSet().Get(body); e != nil {
		fmt.Fprintf(&line, " made=0x%016X", e.Definition)
	}
	fmt.Fprintf(&line, " entity=0x%08X method=%s", body, src.method)
	if src.method == auditDoor {
		fmt.Fprintf(&line, " door=%d performance=0x%016X", src.placeable, src.performance)
	}
	m.deps.Log.Infof("%s", line.String())
}
