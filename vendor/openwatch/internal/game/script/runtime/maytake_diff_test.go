// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/runtime"
)

// mayTake's table gives what going through the nodes gave, for every graph of the install: every message any node of the data names,
// the message 0 and one nobody names, and its node list is the one the scan makes, in the same order.
func TestMayTakeAnswersAsGoingThroughTheNodesDid(t *testing.T) {
	store := gamedatatest.Graphs(t)
	indexes := store.Indexes()
	named := map[uint64]bool{0: true, 0xFEEDFACECAFE: true}
	for _, index := range indexes {
		if g := store.Graph(index); g != nil {
			for _, node := range runtime.MessageNodes(g) {
				named[runtime.NamedMessage(node)] = true
			}
		}
	}
	graphs, taking := 0, 0
	for _, index := range indexes {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		graphs++
		if !slices.Equal(runtime.MessageNodes(g), runtime.MessageNodesByScan(g)) {
			t.Fatalf("graph %#x: the node list differs from the scan", index)
		}
		for message := range named {
			got, want := runtime.MayTake(g, message), runtime.MayTakeByNodes(g, message)
			if got != want {
				t.Fatalf("graph %#x message %#x: %v, going through the nodes %v", index, message, got, want)
			}
			if got {
				taking++
			}
		}
	}
	if graphs < 1000 || taking == 0 || len(named) < 10 {
		t.Fatalf("too little data to prove anything: %d graphs, %d messages, %d yes", graphs, len(named), taking)
	}
	t.Logf("%d graphs x %d messages, %d yes", graphs, len(named), taking)
}

// Catches: the joined parameters of a held message's sources in the order they came (Brigitte's 0x1248 n99 #40, message 0x8AA:
// her own source came first, the client's list starts with the ally bot). A source's key is its sender's frame, then its place:
// the ally's state at frame 2070 ranks before the hero's at 2071 that was held first, and with no priority the lower key is first.
func TestSourcesJoinBestFirst(t *testing.T) {
	hero := runtime.Delivery{Sender: 1, Order: runtime.SourceOrderAt(2071)}
	ally := runtime.Delivery{Sender: 2, Order: runtime.SourceOrderAt(2070)}
	got := runtime.SourcesByRank([]runtime.Delivery{hero, ally})
	if got[0].Sender != 2 || got[1].Sender != 1 {
		t.Fatalf("joined senders %d, %d; want the ally (frame 2070) first, then the hero (frame 2071)", got[0].Sender, got[1].Sender)
	}
	if best, _ := runtime.BestSource([]runtime.Delivery{hero, ally}); best.Sender != 2 {
		t.Fatalf("best sender %d, want the ally", best.Sender)
	}
	above := runtime.Delivery{Sender: 3, Order: runtime.SourceOrderAt(2072), Priority: 1}
	if got := runtime.SourcesByRank([]runtime.Delivery{hero, ally, above}); got[0].Sender != 3 {
		t.Fatalf("first sender %d, want the source with the greater priority", got[0].Sender)
	}
}
