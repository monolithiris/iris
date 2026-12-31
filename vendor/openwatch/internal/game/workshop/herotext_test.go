// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"testing"

	"openwatch/internal/game/script/scripttest"
)

// Catches: a hero record's name in the server's text taken from any body that names the record, alphabetically first, so an
// NPC body sharing a playable hero's record and sorting first named the hero. Every record with a playable body is written by
// a playable body's name; a record that only NPC bodies name (outside the playable path) keeps an NPC name.
func TestAHeroRecordIsWrittenByItsPlayableBodysName(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	names := heroTexts(store)
	playable := map[uint64]map[string]bool{}
	npc := map[uint64]map[string]bool{}
	for _, b := range store.Bodies() {
		if b.Name == "" || b.Hero == 0 {
			continue
		}
		into := playable
		if b.NPC {
			into = npc
		}
		if into[b.Hero] == nil {
			into[b.Hero] = map[string]bool{}
		}
		into[b.Hero][b.Name] = true
	}
	shared, npcOnly := 0, 0
	for hero, ns := range npc {
		switch {
		case playable[hero] != nil:
			shared++
			if !playable[hero][names[hero]] {
				t.Errorf("hero %016X is written %q, want one of its playable bodies' names %v (NPC names %v)", hero, names[hero], playable[hero], ns)
			}
		default:
			npcOnly++
			if !ns[names[hero]] {
				t.Errorf("hero %016X (NPC bodies only) is written %q, want one of %v", hero, names[hero], ns)
			}
		}
	}
	for hero, ns := range playable {
		if !ns[names[hero]] {
			t.Errorf("hero %016X is written %q, want one of %v", hero, names[hero], ns)
		}
	}
	t.Logf("%d records with playable bodies, %d also named by NPC bodies, %d by NPC bodies only", len(playable), shared, npcOnly)
	if len(playable) < 30 {
		t.Fatalf("%d hero records with playable bodies, want every hero", len(playable))
	}
}
