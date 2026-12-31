// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"strings"
	"testing"

	"openwatch/internal/game/script/graph"
)

// A full frame lists every child with its parent; the parent state may be off (stock makes it on demand), but the parent
// must be listed and the state index must be one of the parent graph's m_states.
func TestFullFrameParents(t *testing.T) {
	t.Parallel()
	parentGraph := &graph.Graph{Index: 1, States: make([]*graph.Node, 120)}
	child := &graph.Graph{Index: 2}
	ok := []*InstanceWire{NewInstanceWire(2, child, &[2]int{1, 119}), NewInstanceWire(1, parentGraph, nil)}
	if _, err := BodyFullFrame(ok, nil, Graphs{1: parentGraph, 2: child}); err != nil {
		t.Fatalf("child before its parent, parent state off: %v", err)
	}
	cases := map[string][]*InstanceWire{
		"not in the full frame": {NewInstanceWire(2, child, &[2]int{1, 0})},
		"outside instance 1":    {NewInstanceWire(1, parentGraph, nil), NewInstanceWire(2, child, &[2]int{1, 120})},
	}
	for want, list := range cases {
		if _, err := BodyFullFrame(list, nil, Graphs{1: parentGraph, 2: child}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	if _, err := OwnerFullFrame(1, []Instance{{Index: 2, Parent: &[2]int{1, 0}}}, nil); err == nil {
		t.Errorf("owner frame with an unlisted parent: no error")
	}
}
