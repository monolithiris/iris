// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"strings"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// TestKingsRowModeFrameKeepsLists pins what the King's Row Hybrid mode entity's first full frame says to a client in its list
// variables, as it said before dq10 (b12166d5) narrowed Evaluate to a list's first element: the stack entries of graph 0C8F
// (variables 0x8001, 0x8002) and the entity variable 0x8006 hold lists of entities (a StateStack's m_value is the entry's
// reference: the variable reads the whole value), and graph 0F4A's game message entry parameters 0x3124 / 0x3126, joined over
// no sources (m_paramBehavior = 1), hold an empty list, not [0] (a sender's parameters are references: join 1 flattens a list
// parameter into its elements). With the narrowed values two stock clients crashed (0xC0000005) right after their controllers
// were sent on King's Row (live 2026-10-28 06:51, matches 0C6A, 6C66).
func TestKingsRowModeFrameKeepsLists(t *testing.T) {
	s := load(t)
	var h *hosted
	for _, x := range hostedRuns(t, s) {
		if strings.HasSuffix(x.name, " on King's Row") {
			h = &x
			break
		}
	}
	if h == nil {
		t.Fatal("no hosted mode runs on King's Row")
	}
	r := &run{hosted: *h, s: s}
	if err := r.begin(2); err != nil {
		t.Fatal(err)
	}
	for _, g := range r.games {
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			t.Fatal(err)
		}
		g.sending = true
	}
	if err := r.until(3); err != nil {
		t.Fatal(err)
	}
	d := &decode.Decoder{Codecs: s.deps.Encoder.Codecs, Graphs: s.deps.Graphs}
	g := r.games[0]
	var q *chunkQueue
	var body *decode.ClientBody
	for _, f := range g.frames {
		for _, e := range f.frame.Entities {
			if e.Entity != 0xD0000010 {
				continue
			}
			if e.Op == world.OpCreate && e.Create != nil && q == nil {
				q = &chunkQueue{}
				q.reset(d.NewClientBody(nil))
			}
			if q == nil || e.Chunk == nil || body != nil {
				continue
			}
			done, err := q.take(e.Chunk)
			if err != nil {
				t.Fatalf("the mode entity's chunk: %v", err)
			}
			if done && len(q.body.Instances) > 0 {
				body = q.body
			}
		}
	}
	if body == nil {
		t.Fatal("the mode entity's full frame never came")
	}
	instanceOf := func(graph int) int {
		for id, gi := range body.Instances {
			if gi == graph {
				return id
			}
		}
		t.Fatalf("the mode entity runs no graph %04X", graph)
		return 0
	}
	stacks, entry := instanceOf(0x0C8F), instanceOf(0x0F4A)
	for _, c := range []struct {
		name     string
		key      [2]int
		nonEmpty bool
	}{
		{"entity variable 0x8006", [2]int{0, 0x8006}, true},
		{"graph 0C8F's stack variable 0x8001", [2]int{stacks, 0x8001}, true},
		{"graph 0C8F's stack variable 0x8002", [2]int{stacks, 0x8002}, true},
		{"graph 0F4A's entry parameter 0x3124", [2]int{entry, 0x3124}, false},
		{"graph 0F4A's entry parameter 0x3126", [2]int{entry, 0x3126}, false},
	} {
		v, ok := body.Vars[c.key]
		list, isList := v.(expr.Array)
		switch {
		case !ok:
			t.Errorf("%s is not in the frame", c.name)
		case !isList:
			t.Errorf("%s is %#v, want a list", c.name, v)
		case c.nonEmpty && len(list) == 0:
			t.Errorf("%s is an empty list, want the stack's entities", c.name)
		case !c.nonEmpty && len(list) != 0:
			t.Errorf("%s is %v, want an empty list (no source joined)", c.name, list)
		}
	}
}
