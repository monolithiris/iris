// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package ids is the version table of the identifiers the server names: the graphs, node positions, states, variables, game
// messages, message parameters and asset GUIDs that the code needs by name rather than by structure (the emote's graph, the
// kill feed's pulser, the health pools' variables, the health events the engine sends, ...).
//
// Identifiers change with every game version. They live in one data file, data/statescript_ids_174.json, read once here,
// and the code asks for an identifier by its name in the table (ids.Default().Graph("emote.graph")), never by its value.
// Each entry says what it is and where it lives (the graph a node, state or variable belongs to, the class a node has) and
// what its evidence is; Verify compares the table with an install's graphs and reports exactly the entries that no longer
// hold, which is how a new game version is brought in. The table holds identifiers only: the classes and
// fields that play a role are package roles'.
package ids

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	shipped "openwatch/data"
)

// File is the data file of the table; a new game version names its own.
const File = "statescript_ids_174.json"

// The kinds of entry.
const (
	// KindGraph is a graph (01B) by its 16-bit index.
	KindGraph = "graph"
	// KindNode is a node of a graph by its position (m_items, the key links and lists use).
	KindNode = "node"
	// KindState is a state of a graph by its m_states index (the key frames and the runtime use).
	KindState = "state"
	// KindVar is a variable (01C) by its 16-bit id.
	KindVar = "var"
	// KindMessage is a game message (025) by its GUID.
	KindMessage = "message"
	// KindParam is a game message's parameter (026) by its 16-bit id.
	KindParam = "param"
	// KindAsset is any other asset the code names, by its GUID (a tag, an identifier, a stat, a filter, a definition, ...).
	KindAsset = "asset"
)

// The scopes of a variable.
const (
	ScopeEntity   = "entity"
	ScopeInstance = "instance"
)

// Entry is one identifier of the table.
type Entry struct {
	Kind string `json:"kind"`
	// Value is the identifier: a number in Go's syntax ("0x023A", "108", "0x0240000000000011").
	Value string `json:"value"`
	// Graph is the name of the graph entry a node, a state or a variable belongs to; empty for a variable the engine sets
	// that the graphs only read, wherever they are.
	Graph string `json:"graph,omitempty"`
	// Class is, for a node or a state, its class; for a graph, a class one of its nodes has (what tells the graph apart).
	Class string `json:"class,omitempty"`
	// Scope is a variable's scope (entity or instance).
	Scope    string `json:"scope,omitempty"`
	Evidence string `json:"evidence"`

	value uint64
}

// Number is the entry's value.
func (e Entry) Number() uint64 { return e.value }

// Table is the parsed file.
type Table struct {
	Game string           `json:"game"`
	Note string           `json:"note"`
	IDs  map[string]Entry `json:"ids"`
}

var kinds = map[string]bool{KindGraph: true, KindNode: true, KindState: true, KindVar: true, KindMessage: true, KindParam: true,
	KindAsset: true}

// Parse reads a table's JSON and checks its own consistency: known kinds, values that are numbers, the graphs nodes and
// states name are graph entries, and scopes that are scopes.
func Parse(raw []byte) (*Table, error) {
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("ids: %w", err)
	}
	if len(t.IDs) == 0 {
		return nil, fmt.Errorf("ids: no ids")
	}
	for name, e := range t.IDs {
		if !kinds[e.Kind] {
			return nil, fmt.Errorf("ids: %s has the kind %q", name, e.Kind)
		}
		v, err := strconv.ParseUint(e.Value, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("ids: %s: the value %q is no number", name, e.Value)
		}
		e.value = v
		switch e.Kind {
		case KindNode, KindState:
			if e.Graph == "" {
				return nil, fmt.Errorf("ids: %s names no graph", name)
			}
		case KindVar:
			if e.Scope != ScopeEntity && e.Scope != ScopeInstance {
				return nil, fmt.Errorf("ids: %s has the scope %q", name, e.Scope)
			}
		}
		if e.Graph != "" {
			if g, ok := t.IDs[e.Graph]; !ok || g.Kind != KindGraph {
				return nil, fmt.Errorf("ids: %s names %s, which is no graph of the table", name, e.Graph)
			}
		}
		if e.Kind != KindVar && e.Scope != "" {
			return nil, fmt.Errorf("ids: %s is no variable and has a scope", name)
		}
		t.IDs[name] = e
	}
	return &t, nil
}

// Load reads the table from a data folder (a tool checking another version's file; the code uses Default or the table
// its configuration hands it).
func Load(dataDir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, File))
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

var (
	once    sync.Once
	builtin *Table
)

// Default is the table the build ships (data/statescript_ids_174.json), read once. A table that does not parse is a broken
// build and stops the program.
func Default() *Table {
	once.Do(func() {
		t, err := Parse(shipped.StatescriptIDs)
		if err != nil {
			panic(err)
		}
		builtin = t
	})
	return builtin
}

// Entry is the entry of a name; false when the table has none.
func (t *Table) Entry(name string) (Entry, bool) {
	e, ok := t.IDs[name]
	return e, ok
}

// of is the value of a name of a kind; a name the table does not have, or one of another kind, is a broken build and
// panics.
func (t *Table) of(name, kind string) uint64 {
	e, ok := t.IDs[name]
	if !ok {
		panic("ids: no id " + name)
	}
	if e.Kind != kind {
		panic("ids: " + name + " is a " + e.Kind + ", not a " + kind)
	}
	return e.value
}

// Graph is a graph's index.
func (t *Table) Graph(name string) int { return int(t.of(name, KindGraph)) }

// Node is a node's position in its graph.
func (t *Table) Node(name string) int { return int(t.of(name, KindNode)) }

// State is a state's m_states index in its graph.
func (t *Table) State(name string) int { return int(t.of(name, KindState)) }

// Var is a variable's id.
func (t *Table) Var(name string) int { return int(t.of(name, KindVar)) }

// Message is a game message's GUID.
func (t *Table) Message(name string) uint64 { return t.of(name, KindMessage) }

// Param is a game message parameter's id.
func (t *Table) Param(name string) int { return int(t.of(name, KindParam)) }

// Asset is an asset's GUID.
func (t *Table) Asset(name string) uint64 { return t.of(name, KindAsset) }

// GraphOf is the index of the graph a node, a state or a variable belongs to; a name that names none panics.
func (t *Table) GraphOf(name string) int {
	e, ok := t.IDs[name]
	if !ok || e.Graph == "" {
		panic("ids: " + name + " belongs to no graph")
	}
	return t.Graph(e.Graph)
}

// Family are the names under prefix + "." (one level), in order: a list the code takes whole (the sitting states, the
// slots of a ring). A member named by a number sorts by that number.
func (t *Table) Family(prefix string) []string {
	var out []string
	for name := range t.IDs {
		if rest, ok := strings.CutPrefix(name, prefix+"."); ok && !strings.Contains(rest, ".") {
			out = append(out, name)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, aErr := strconv.Atoi(out[i][len(prefix)+1:])
		b, bErr := strconv.Atoi(out[j][len(prefix)+1:])
		if aErr == nil && bErr == nil {
			return a < b
		}
		return out[i] < out[j]
	})
	if len(out) == 0 {
		panic("ids: no family " + prefix)
	}
	return out
}

// Names are the entry names in order.
func (t *Table) Names() []string {
	out := make([]string, 0, len(t.IDs))
	for name := range t.IDs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
