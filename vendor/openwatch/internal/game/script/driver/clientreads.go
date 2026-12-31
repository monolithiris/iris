// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// clientReads is the entity variables the client-only nodes of the body's graphs read, by graph, for the instances the body
// has now.
type clientReads struct {
	instanceSetID uint64
	ids           map[int]bool
	byGraph       map[*graph.Graph]map[int]bool
}

// clientReadsEntityVar reports whether a node that only the client runs (a client-only switch, presenter or effect) reads the
// entity variable in one of the body's graphs: the server does not evaluate it, so the variable has to reach the client's own
// evaluation, or the node reads a variable that holds nothing. A variable the client derives itself is sent for it all the same:
// the server's value is the one the client derives, so the frame cannot disagree with it. The body's graphs, as the instances
// stand now.
func (b *BodyScript) clientReadsEntityVar(id int) bool {
	c := &b.clientRead
	if setID := b.Comp.InstanceSetID(); setID != c.instanceSetID {
		c.ids, c.instanceSetID = map[int]bool{}, setID
		if c.byGraph == nil {
			c.byGraph = map[*graph.Graph]map[int]bool{}
		}
		for _, inst := range b.Comp.Instances() {
			found, ok := c.byGraph[inst.Graph]
			if !ok {
				found = clientNodeEntityReads(inst.Graph)
				c.byGraph[inst.Graph] = found
			}
			for read := range found {
				c.ids[read] = true
			}
		}
	}
	return c.ids[id]
}

var clientEntityReads sync.Map // *graph.Graph -> map[int]bool

// clientNodeEntityReads is the entity variables the client-only nodes of a graph name anywhere in their fields. The map is shared (made
// once per graph).
func clientNodeEntityReads(g *graph.Graph) map[int]bool {
	if g == nil {
		return nil
	}
	if got, ok := clientEntityReads.Load(g); ok {
		return got.(map[int]bool)
	}
	found := map[int]bool{}
	for _, n := range g.Nodes {
		if n.ClientOnly {
			collectScopeVars(map[string]any(n.Fields), expr.EntityScope, found)
		}
	}
	clientEntityReads.Store(g, found)
	return found
}

var clientNamedCache sync.Map // *graph.Graph -> map[int]bool

// clientNamedInstanceVars is the instance variables the nodes of a graph that the client runs (all but the server-only ones) name
// anywhere in their fields: no predicted write of the client's can touch another. The map is shared (made once per graph).
func clientNamedInstanceVars(g *graph.Graph) map[int]bool {
	if cached, ok := clientNamedCache.Load(g); ok {
		return cached.(map[int]bool)
	}
	found := map[int]bool{}
	for _, n := range g.Nodes {
		if !n.ServerOnly {
			collectScopeVars(map[string]any(n.Fields), expr.InstanceScope, found)
		}
	}
	clientNamedCache.Store(g, found)
	return found
}

// collectScopeVars adds to found the variables of a scope a config tree names: its dynamic variables (STUConfigVarDynamic:
// m_global the scope, m_identifier the number).
func collectScopeVars(v any, scope int, found map[int]bool) {
	switch x := v.(type) {
	case map[string]any:
		if at, ok := x[stuname.M_global]; ok {
			if id, named := x["m_identifier"]; named && data.Int(at) == scope {
				found[data.Int(id)] = true
			}
		}
		for _, y := range x {
			collectScopeVars(y, scope, found)
		}
	case []any:
		for _, y := range x {
			collectScopeVars(y, scope, found)
		}
	}
}
