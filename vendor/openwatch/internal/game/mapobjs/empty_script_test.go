// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"openwatch/internal/game/script/graph"
	"testing"
)

func TestAnEmptyScriptComponentCanReceiveAuthoredGraphLaunches(t *testing.T) {
	const world = uint64(0x0800000000000123)
	store, err := graph.Parse([]byte(`{"graphs":[],"firstEntities":{"0x0800000000000123":1},"definitions":{"0x0400000000000123":{"flags":"MST"}},"statics":{"0x0800000000000123":[{"index":4,"definition":"0x0400000000000123","identifier":"0x0","position":[1,2,3]}]},"points":{"0x0800000000000123":[{"index":4,"definition":"0x0400000000000123","tags":["0x0D60000000000001"]}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	tab := &Table{graphs: store, built: map[uint64]*mapSet{}, flags: map[uint64]string{}, extras: map[uint64][]Object{}}
	objects := tab.Objects(world, 0)
	if len(objects) != 1 || len(objects[0].Graphs) != 0 {
		t.Fatalf("empty script hosts %+v", objects)
	}
	if len(tab.Markers(world, 0)) != 1 {
		t.Fatal("hosting a passive script lost its marker identity")
	}
	if len(tab.Statics(world, 0)) != 0 {
		t.Fatal("the hosted script would be created a second time as a static")
	}
}
