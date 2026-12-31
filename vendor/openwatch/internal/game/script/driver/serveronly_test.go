// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// A graph's server-only list (m_serverOnlyVars) names variables of its own instance: over the whole install every entry is a
// variable its graph reads or writes at the instance scope and none at the entity's, and no node the client runs (one not
// marked server-only) reads a variable its own graph lists. So a body's entity variables are kept by no graph's list
// (Config.OwnServerOnly): the elimination scorer 0x1D8 lists its own instance variables #417 and #2413, which kept the
// body's in-the-air bit and the slam's floor ray from the owner. After commit caea729b
// (driver/serveronly_internal_test.go).
func TestTheServerOnlyListsNameInstanceVariables(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	entries := 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		listed := driver.ServerOnlyOf(g)
		if len(listed) == 0 {
			continue
		}
		scopes := map[int]map[int]bool{}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			r, w := variablesOf(n.Fields)
			for _, key := range append(r, w...) {
				id := key & (1<<20 - 1)
				if scopes[id] == nil {
					scopes[id] = map[int]bool{}
				}
				scopes[id][key>>20] = true
			}
			if n.ServerOnly {
				continue
			}
			for _, key := range r {
				if key>>20 == graph.InstanceScope && listed[key&(1<<20-1)] {
					t.Errorf("graph %#x: n%d (%s), which the client runs, reads its graph's server-only #%d", index, n.Pos, n.Class, key&(1<<20-1))
				}
			}
		}
		for id := range listed {
			entries++
			if scopes[id][graph.EntityScope] {
				t.Errorf("graph %#x lists #%d, which it uses at the entity's scope", index, id)
			}
		}
	}
	if entries < 500 {
		t.Errorf("%d entries in the server-only lists, want the install's 531", entries)
	}
}

// variablesOf lists the variables a node's fields read and write, as scope<<20 | id; the m_out_ fields are the writes.
func variablesOf(fields data.Object) (reads, writes []int) {
	for name, value := range fields {
		out := &reads
		if strings.HasPrefix(name, "m_out_") {
			out = &writes
		}
		collectDynamic(value, out)
	}
	return reads, writes
}

func collectDynamic(v any, out *[]int) {
	switch x := v.(type) {
	case data.Object:
		if x["$"] == "STUConfigVarDynamic" {
			if id := data.Int(x["m_identifier"]); id != 0 {
				*out = append(*out, data.Int(x[stuname.M_global])<<20|id)
			}
			return
		}
		for k, item := range x {
			if k != "links" {
				collectDynamic(item, out)
			}
		}
	case data.List:
		for _, item := range x {
			collectDynamic(item, out)
		}
	}
}
