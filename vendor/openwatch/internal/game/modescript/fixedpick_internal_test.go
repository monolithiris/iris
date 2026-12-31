// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/fixedrand"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// STUConfigVarGetFixedRNGInt answers from the client's fixed table (fixedrand), so the server's pick is the one every client
// makes of the same index and bounds (Control's 0xEC2 picks its first place so); a pinned word (Settings.ModePicks, a
// replay's) still decides, and the run is told each word it takes. Catches: picks drawn from the run's own random source.
func TestAFixedRandomPickIsTheClientTablesWord(t *testing.T) {
	t.Parallel()
	empty, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg := expr.Config{"$": classPick, "m_index": map[string]any{"$": "STUConfigVarInt", "m_value": 1000},
		"m_startOfRange": map[string]any{"$": "STUConfigVarInt", "m_value": 9}, "m_endOfRange": map[string]any{"$": "STUConfigVarInt", "m_value": 2}}
	for _, tc := range []struct {
		name  string
		picks map[int]uint32
		word  uint32
	}{{"table", nil, fixedrand.Word(1000)}, {"pinned", map[int]uint32{1000: 5}, 5}} {
		var heard []uint32
		w := &World{dir: &directory{noise: map[int]uint32{}, picks: tc.picks, onPick: func(_ int, word uint32) { heard = append(heard, word) }}}
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xD0000010, World: w, Registry: nodes.New(), Graphs: empty})
		inst, err := c.Create(empty.Graph(4660), runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		want := expr.I32(int64(2 + tc.word%8))
		if got := w.pick(cfg, inst); got != want {
			t.Errorf("%s: pick = %v, want %v", tc.name, got, want)
		}
		if len(heard) != 1 || heard[0] != tc.word {
			t.Errorf("%s: heard %v, want [%d]", tc.name, heard, tc.word)
		}
	}
}
