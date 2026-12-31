// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package graph has the statescript graphs the server runs. internal/game/gamedata makes their JSON from the player's install
// (stu/graphmap) and keeps it on this PC; Parse reads it.
//
// The JSON's sections (those missing here are described at the Store accessor that names them: the maps' placeables, routes and kill
// volumes, the definitions' models; "rulesets" is read by package rulesets, Store.Rulesets):
//   - "graphs": one record per 01B graph: "index" (the graph's 16-bit index); "header" (its scalar fields:
//     m_nodesBitCount, m_statesBitCount, m_remoteSyncNodesBitCount, m_syncVarsBitCount, ...); "fields" (its other
//     fields); "items" (the length of m_graph.m_items); "containers" (item position -> class of the editor's
//     subgraph boxes); "nodes"; "unknown_nodes"; "states", "entries", "remote" (m_states, m_entries and
//     m_remoteSyncNodes as node positions, null for an entry the extraction could not read); "sync_vars" ([variable id or
//     null, scope, m_highResolution] per m_syncVars entry).
//   - A node: "pos" (its position in m_items, the key links and lists use), "class" (the STU class), "uid", "rid"
//     (its index in m_nodes), "remote" (m_remoteSyncIndex, -1 = none), "state" (m_indexInStatesArray, null for a node that is not a
//     state), "client_only", "server_only" and "fields": every other field.
//   - Values: null, numbers, lists, an asset GUID as "0x" and 16 hex digits, {"node": position}, {"item": position}
//     and objects {"$": class, field: value, ...}. A plug is an object with "links": [node position, the input
//     plug's field path in that node] per link, in the order the client follows them.
//   - "bodies": per hero body (the 003 GUID): its statescript component's initial graphs in definition order and its
//     weapon component's manager and weapon scripts.
//   - "entities": per entity definition that is not a body (the 003 GUID): the same as a body's, with "components" (its
//     component classes, sorted) and "children" (the definitions its child entity data names, in order).
//   - "auras": per status record (the 053 GUID): "graph" (the graph index its aura runs, whichever of m_applicationScript and
//     m_auraScript is set) and every field of the record.
//   - "modes": per game mode record (the 0C5 GUID): "graph" (its own graph's index, -1 for none), "type", "teams" (per team:
//     "team", the graph indexes "controller" and "body", and "heroes" where the record has m_availableHeroes: its "class" and
//     "list"), and "values" and "values2" (the ruleset values the mode sets, written as a ruleset default is). Read with
//     Store.Mode and Store.Modes.
//   - "records": per record that a config var names instead of holding its value (the record's GUID): its root object in
//     the generic form, {"$": class, field: value, ...}, every field. All the records of the three kinds the game has are
//     there, named by a graph or not. A STUConfigVarGamePadVibration names a vibration (0AC, 0x0D5... in the data,
//     STUGamePadVibration) in m_vibration; a STUConfigVarStackPriority names a stack priority (024, 0x0C4..., STUStatescriptStackPriority) in
//     m_priority; a STUConfigVarGetGameValue holds an STUConfigVarGameValue in m_gameValue, which names a value record (130, 0x0F4..., the
//     STUGameValue_Base family) in its own m_gameValue. Store.Vibration, Store.StackPriority and Store.ValueTotal give what a
//     config var of each class stands for; Store.Record gives the record itself. Floats are the client's float32 as the
//     shortest decimal that reads back to it, so the accessors widen them from float32.
//   - "heroControls": the heroes' settings, which their graphs read as owner variables: "common" (every hero's) and "heroes" (by
//     hero GUID, the hero's own). A setting has "id", "float" (true for a float setting) and "default" (a number, a bool as 0 or
//     1). Read with Store.HeroControls and Store.CommonControls.
//
// A graph stays JSON until Store.Graph is first asked for it: a process uses few of the thousand or so, and decoded they take five
// times the room. Parse keeps its input, so the caller must not change it. The sections with a part for each map (statics,
// routes, killVolumes) wait in the same way, map by map (permap.go).
//
// Which states a frame carries (read in the client): an owner (H=1) frame has one entry per
// m_states entry that is neither client-only nor server-only; an H=0 frame has one per m_remoteSyncNodes entry that
// is a state and neither client-only nor server-only. The per-instance variable list has a presence bit per
// m_syncVars entry that has an identifier and the instance scope.
package graph

import (
	"fmt"
	"slices"
	"strconv"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// Variable scopes: sync var m_bagType, STUConfigVarDynamic.m_global.
const (
	InstanceScope = 0
	EntityScope   = 1
)

// GraphType is a 01B GUID's type bits, bits 48..63.
const GraphType = 0x0580

// NoState is the State of a node that is not a state.
const NoState = -1

// Graph is one 01B graph.
type Graph struct {
	statesBits  int // StatesBits, read once
	Index       int
	Header      data.Object
	Fields      data.Object
	Items       int
	Containers  map[int]string
	Nodes       []*Node
	UnknownRIDs []int
	States      []*Node // m_states; nil for an entry the extraction could not read
	Entries     []*Node
	RemoteNodes []*Node
	SyncVars    []SyncVar
	// ButtonStates and ButtonConditions are the fields m_logicalButtonStateIndices and m_logicalButtonConditionIndices, read
	// once: every instance asks for both at every button edge.
	ButtonStates, ButtonConditions []any

	byPos    map[int]*Node
	byRID    map[int]*Node
	owner    []*Node
	remote   []*Node
	presence []SyncVar
}

// TakesClientMessage reports whether the graph's whitelist of client messages (STUStatescriptGraph m_validClientToServerGameMessages, inline
// STUStatescriptClientToServerGameMessageData elements) names the game message: a client's 21616 addressed to an entity is given to the entity's graph only
// for the messages it lists (0x265F, the Practice Range computer, lists exactly 0x1213: the C++ server's docs/ training-partner.md 3).
// An element names the message in m_gameMessageGUID; m_paramCount (2 in 0x265F) is unread here.
func (g *Graph) TakesClientMessage(message uint64) bool {
	list, _ := g.Fields[stuname.M_validClientToServerGameMessages].([]any)
	for _, e := range list {
		// m_gameMessageGUID holds the message as a plain integer (0x265F: 0x0240000000001213), m_paramCount a small number (2)
		switch v := data.Obj(e)[stuname.M_gameMessageGUID].(type) {
		case uint64:
			if v == message {
				return true
			}
		case int64:
			if uint64(v) == message {
				return true
			}
		case int:
			if uint64(v) == message {
				return true
			}
		default: // json.Number and the other integer kinds
			if n, err := strconv.ParseUint(fmt.Sprint(v), 10, 64); (err == nil && n == message) || data.GUID(v) == message {
				return true
			}
		}
	}
	return false
}

func newGraph(record data.Object) *Graph {
	g := &Graph{
		statesBits: data.Int(data.Obj(record["header"])["m_statesBitCount"]),
		Index:      data.Int(record["index"]), Header: data.Obj(record["header"]), Fields: data.Obj(record["fields"]),
		Items: data.Int(record["items"]), Containers: map[int]string{}, byPos: map[int]*Node{}, byRID: map[int]*Node{},
	}
	for key, class := range data.Obj(record["containers"]) {
		pos, _ := strconv.Atoi(key)
		g.Containers[pos] = data.Str(class)
	}
	for _, item := range data.Lst(record["nodes"]) {
		node := newNode(data.Obj(item))
		g.Nodes = append(g.Nodes, node)
		g.byPos[node.Pos] = node
		g.byRID[node.RID] = node
	}
	for _, rid := range data.Lst(record["unknown_nodes"]) {
		g.UnknownRIDs = append(g.UnknownRIDs, data.Int(rid))
	}
	g.ButtonStates, g.ButtonConditions = data.Lst(g.Fields["m_logicalButtonStateIndices"]), data.Lst(g.Fields["m_logicalButtonConditionIndices"])
	g.States = g.list(record["states"])
	g.Entries = g.list(record["entries"])
	g.RemoteNodes = g.list(record["remote"])
	for i, item := range data.Lst(record["sync_vars"]) {
		entry := data.Lst(item)
		sv := SyncVar{Index: i, Var: NoVar}
		if len(entry) > 0 && entry[0] != nil {
			sv.Var = data.Int(entry[0])
		}
		if len(entry) > 1 {
			sv.Scope = data.Int(entry[1])
		}
		if len(entry) > 2 {
			sv.Flag = data.Int(entry[2])
		}
		g.SyncVars = append(g.SyncVars, sv)
	}
	for _, node := range g.States {
		if node != nil && node.IsNetworked() {
			g.owner = append(g.owner, node)
		}
	}
	for _, node := range g.RemoteNodes {
		if node == nil {
			continue
		}
		node.RemoteListed = true
		node.MirrorsController = readsController(node.Fields["m_value"])
		if node.IsState() && node.IsNetworked() {
			g.remote = append(g.remote, node)
		}
	}
	for _, entry := range g.SyncVars {
		if entry.HasPresenceBit() {
			g.presence = append(g.presence, entry)
		}
	}
	return g
}

func readsController(value any) bool {
	for _, item := range data.Lst(data.Obj(value)["m_configVars"]) {
		if data.Str(data.Obj(item)["$"]) == "STUConfigVarGetEntityController" {
			return true
		}
	}
	return false
}

func (g *Graph) list(positions any) []*Node {
	var out []*Node
	for _, p := range data.Lst(positions) {
		if p == nil {
			out = append(out, nil)
		} else {
			out = append(out, g.byPos[data.Int(p)])
		}
	}
	return out
}

// String names the graph for logs.
func (g *Graph) String() string { return fmt.Sprintf("<Graph %04X: %d nodes>", g.Index, len(g.Nodes)) }

// NodesBits is the width of a node index in the frames.
func (g *Graph) NodesBits() int { return data.Int(g.Header["m_nodesBitCount"]) }

// StatesBits is the width of an m_states index.
func (g *Graph) StatesBits() int {
	if g.statesBits != 0 {
		return g.statesBits
	}
	return data.Int(g.Header["m_statesBitCount"])
}

// RemoteBits is the width of an m_remoteSyncNodes index.
func (g *Graph) RemoteBits() int { return data.Int(g.Header["m_remoteSyncNodesBitCount"]) }

// SyncVarsBits is the width of an m_syncVars index.
func (g *Graph) SyncVarsBits() int { return data.Int(g.Header["m_syncVarsBitCount"]) }

// Node is the node at a position in m_items (what links, lists and {"node": ...} values name), nil for none.
func (g *Graph) Node(position int) *Node { return g.byPos[position] }

// ByRID is the node with an m_nodes index (what event lists name in an owner frame).
func (g *Graph) ByRID(rid int) *Node { return g.byRID[rid] }

// State is the node of an m_states index (a descriptor's PSIn, an owner event's state).
func (g *Graph) State(index int) *Node {
	if index >= 0 && index < len(g.States) {
		return g.States[index]
	}
	return nil
}

// RemoteNode is the node of an m_remoteSyncNodes index (what H=0 event lists name).
func (g *Graph) RemoteNode(index int) *Node {
	if index >= 0 && index < len(g.RemoteNodes) {
		return g.RemoteNodes[index]
	}
	return nil
}

// Ref is the node a {"node": position} value names.
func (g *Graph) Ref(value any) *Node {
	if o, ok := value.(data.Object); ok {
		if pos, ok := o["node"]; ok {
			return g.Node(data.Int(pos))
		}
	}
	return nil
}

// OwnerStates are the states of an owner (H=1) frame, in order: m_states minus client-only and server-only. An entry
// the extraction could not read counts as client-only (the only one in the data, 0D24 st75, sits under a client-only UI
// presenter).
func (g *Graph) OwnerStates() []*Node { return g.owner }

// RemoteStates are the states of an H=0 frame, in order: m_remoteSyncNodes entries that are states and neither
// client-only nor server-only.
func (g *Graph) RemoteStates() []*Node { return g.remote }

// PresenceVars are the m_syncVars entries that have a presence bit in a full frame's per-instance list, in order.
func (g *Graph) PresenceVars() []SyncVar { return g.presence }

// OwnerSlot is the bit position of an m_states index in an owner frame; false when it has none.
func (g *Graph) OwnerSlot(state int) (int, bool) {
	node := g.State(state)
	if node == nil {
		return 0, false
	}
	i := slices.Index(g.owner, node)
	return i, i >= 0
}

// PresenceBit is the presence bit of an instance variable; false when the graph does not sync it.
func (g *Graph) PresenceBit(variable int) (int, bool) {
	for bit, entry := range g.presence {
		if entry.Var == variable {
			return bit, true
		}
	}
	return 0, false
}

// GraphRefs are the indexes of the graphs this graph names (sub-scripts, play-script targets, schemas).
func (g *Graph) GraphRefs() map[int]bool {
	found := map[int]bool{}
	collectGraphs(g.Fields, found)
	for _, node := range g.Nodes {
		collectGraphs(node.Fields, found)
	}
	return found
}

func collectGraphs(value any, found map[int]bool) {
	if data.IsGUIDText(value) {
		if n := data.GUID(value); n>>48 == GraphType {
			found[int(n&0xFFFFFFFFFFFF)] = true
		}
		return
	}
	switch x := value.(type) {
	case data.Object:
		for _, item := range x {
			collectGraphs(item, found)
		}
	case data.List:
		for _, item := range x {
			collectGraphs(item, found)
		}
	}
}

// takesMessages reports whether the node is an entry that a game message starts.
func (n *Node) takesMessages() bool {
	return n != nil && (n.Class == "STUStatescriptEntryGameMessage" || n.Class == "STUStatescriptStateGameMessageEntry")
}

// TakesMessages reports whether any game message can start something in the graph. A graph with no such entry gets nothing from
// outside, so it runs alone as it does under a mode that sends orders (match/modehost.go).
func (g *Graph) TakesMessages() bool { return slices.ContainsFunc(g.Nodes, (*Node).takesMessages) }
