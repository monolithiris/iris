// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"fmt"
	"sort"
	"strings"

	"openwatch/internal/game/script/graph"
)

// Which statescript state classes of a hero the server cannot send yet.
//
// For every networked state (neither client-only nor server-only) in the graphs a hero body can make (its initial
// graphs, the weapon manager, its weapon scripts and every graph they name), the classes whose payload the encoder has
// no writer for (Family is "unknown") or whose layout the client table does not have (unverified). Such a state is sent
// only while it is off (and never when it is an StEC class); the client then keeps its own prediction of it.

// Missing is a state class the encoder cannot write.
type Missing struct {
	Class  string
	Codec  string
	Status string
	STEC   bool
	States [][2]int // (graph index, m_states index)
}

// HeroBody is a hero's body record by its hero GUID.
func HeroBody(store *graph.Store, hero uint64) (graph.Body, bool) {
	for _, guid := range store.BodyGUIDs() {
		if body := store.Bodies()[guid]; body.Hero == hero {
			return body, true
		}
	}
	return graph.Body{}, false
}

// HeroBodyNamed is a body whose name starts with the prefix (case does not matter).
func HeroBodyNamed(store *graph.Store, prefix string) (graph.Body, bool) {
	for _, guid := range store.BodyGUIDs() {
		if body := store.Bodies()[guid]; strings.HasPrefix(strings.ToLower(body.Name), strings.ToLower(prefix)) {
			return body, true
		}
	}
	return graph.Body{}, false
}

// HeroGraphs are the graphs the body can make: its roots and every graph they name, the ones the data has.
func HeroGraphs(store *graph.Store, body graph.Body) []int {
	var roots []int
	for _, g := range body.Graphs {
		roots = append(roots, g.Graph)
	}
	roots = append(roots, body.Manager)
	roots = append(roots, body.Weapons...)
	seen := map[int]bool{}
	var todo []int
	for _, index := range roots {
		if index != graph.NoGraph {
			todo = append(todo, index)
		}
	}
	for len(todo) > 0 {
		index := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		found := store.Graph(index)
		if seen[index] || found == nil {
			continue
		}
		seen[index] = true
		for ref := range found.GraphRefs() {
			if !seen[ref] {
				todo = append(todo, ref)
			}
		}
	}
	out := make([]int, 0, len(seen))
	for index := range seen {
		out = append(out, index)
	}
	sort.Ints(out)
	return out
}

// MissingFor are the classes of the hero's networked states the encoder cannot write, most used first.
func (e *Encoder) MissingFor(store *graph.Store, body graph.Body) []Missing {
	found := map[string]*Missing{}
	for _, index := range HeroGraphs(store, body) {
		for _, node := range store.Graph(index).OwnerStates() {
			if e.Family(node.Class) != "unknown" {
				continue
			}
			row, ok := found[node.Class]
			if !ok {
				row = &Missing{Class: node.Class, Status: "absent"}
				if item := e.Codecs.Codec(node.Class); item != nil {
					row.Codec, row.Status, row.STEC = item.Codec, item.Status, item.STEC
				}
				found[node.Class] = row
			}
			row.States = append(row.States, [2]int{index, node.State})
		}
	}
	rows := make([]Missing, 0, len(found))
	for _, row := range found {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(a, b int) bool {
		if len(rows[a].States) != len(rows[b].States) {
			return len(rows[a].States) > len(rows[b].States)
		}
		return rows[a].Class < rows[b].Class
	})
	return rows
}

// Report is the coverage of one hero as text.
func (e *Encoder) Report(store *graph.Store, body graph.Body) string {
	rows := e.MissingFor(store, body)
	lines := []string{fmt.Sprintf("%s: %d graphs, %d state classes the encoder cannot write", body.Name, len(HeroGraphs(store, body)), len(rows))}
	for _, row := range rows {
		var where []string
		for i, s := range row.States {
			if i == 6 {
				break
			}
			where = append(where, fmt.Sprintf("%04X st%d", s[0], s[1]))
		}
		text := strings.Join(where, ", ")
		if len(row.States) > 6 {
			text += " ..."
		}
		kind := ""
		if row.STEC {
			kind = "StEC, "
		}
		lines = append(lines, fmt.Sprintf("  %s: %d states, codec %s (%s%s): %s", row.Class, len(row.States), row.Codec, kind, row.Status, text))
	}
	return strings.Join(lines, "\n")
}
