// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"testing"

	"openwatch/internal/game/script/scripttest"
)

// Catches (20E022FD): the graph data without the map headers' m_musicTease, which the client's STUConfigVarGetMapTease answers
// for a map: the header of each map of the install that has one names it (an asset), keyed by the header's GUID (type 0x790).
func TestTheGraphDataHoldsTheMapHeadersMusic(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	found := 0
	for _, header := range store.MapHeadersWithMusic() {
		music, ok := store.MapHeaderMusic(header)
		if header>>48 != 0x790 || !ok || music>>48 == 0 {
			t.Errorf("header %016X: music %016X, %v; want a map header naming an asset", header, music, ok)
			continue
		}
		found++
	}
	if found < 10 {
		t.Fatalf("%d maps have a header music; want the install's (dozens)", found)
	}
	t.Logf("%d maps have a header music", found)
}
