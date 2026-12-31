// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// A map's spawn points for a team in the first phase are the install's points of the tag the mode graph writes first for the team:
// on Watchpoint: Gibraltar in Escort (graph 0xF4A) the first phase end's defenders' tag 0x310 for team 0 and attackers' tag 0x341
// for team 1 (n94 and n132 by the attacking team 1 of n103), and the spawn manager's all-of tag.spawn (n515); in the Practice Range
// the list 0x13C0 n28 writes, 0x310 and 0x341, which puts team 1 at placeable 0x289 where the spawn table's teams put both points on
// team 0.
func TestAMapsFirstSpawnsAreTheModeGraphsFirstPhaseTags(t *testing.T) {
	t.Parallel()
	store, names := gamedatatest.Graphs(t), scripttest.Names()
	mode, _ := store.Mode(guidname.ModeEscort)
	first, _ := store.FirstEntity(guidname.MapWatchpointGibraltar)
	tags, all, ok := modescript.SpawnTags(store, names, mode, guidname.MapWatchpointGibraltar, first)
	if !ok || tags[0] != guidname.TagSpawnDefenders || tags[1] != guidname.TagSpawnAttackers || !slices.Equal(all, []uint64{guidname.TagSpawn}) {
		t.Fatalf("Gibraltar's first spawn tags are %x, all of %x (%v)", tags, all, ok)
	}
	maps := installMaps{store, names}
	teams := map[int]int{}
	for _, s := range maps.TeamSpawns(guidname.MapWatchpointGibraltar, guidname.ModeEscort) {
		teams[s.Team]++
	}
	if teams[0] != 6 || teams[1] != 6 || len(teams) != 2 {
		t.Errorf("Gibraltar's first spawn points by team: %v, want six a team", teams)
	}
	got := maps.TeamSpawns(catalog.PracticeRange.MapGUID, catalog.PracticeRange.ModeGUID)
	if len(got) != 2 || got[0].Team != 0 || got[1].Team != 1 || got[0].Position != [3]float64{54.56507, 0.99999833, 42.147877} ||
		got[1].Position != [3]float64{34.24001, 1.991726, 22.97223} {
		t.Fatalf("the Practice Range's spawn points are %+v", got)
	}
	if math.Abs(got[0].Yaw+170.3434) > 1e-3 || math.Abs(got[1].Yaw-144.6566) > 1e-3 {
		t.Errorf("the points face %v and %v, want -170.3434 and 144.6566", got[0].Yaw, got[1].Yaw)
	}
}

// The ball mode 0x20 names its teams' points by the searches 0x1005 adds to the spawn manager's candidate lists (n15: tag 0x310 for
// team 0, n20: 0x341 for team 1), so each team of Estadio das Ras starts in its own room's six points, where the points' spawn
// teams put both rooms on team 0.
func TestTheBallModesTeamsStartInTheirOwnRooms(t *testing.T) {
	t.Parallel()
	maps := installMaps{gamedatatest.Graphs(t), scripttest.Names()}
	store := maps.store
	mode, _ := store.Mode(guidname.ModeLucioball)
	first, _ := store.FirstEntity(guidname.MapEstadioDasRas)
	byTeam, ok := modescript.FirstSpawns(store, maps.names, mode, guidname.MapEstadioDasRas, first)
	if !ok || len(byTeam[0]) != 6 || len(byTeam[1]) != 6 {
		t.Fatalf("the ball map's first points by team: %d and %d (%v)", len(byTeam[0]), len(byTeam[1]), ok)
	}
	for team, tag := range map[int]uint64{0: guidname.TagSpawnDefenders, 1: guidname.TagSpawnAttackers} {
		for _, p := range byTeam[team] {
			if !slices.Contains(p.Tags, tag) {
				t.Errorf("team %d starts at %v, which does not carry its room's tag %#x", team, p.Position, tag)
			}
		}
	}
}

// The placeables a map's entry creates are the install's whose definition the client's loading waits for (flag W), less the ones
// whose identifier the mode does not list: the Practice Range's four, and on Temple of Anubis 29 in Assault of the 66 the map has
// (MEASURED: the C++ server's entry lists of 95 maps and their 324 per-mode lists are these).
func TestTheEntryCreatesThePlaceablesTheLoadingWaitsFor(t *testing.T) {
	t.Parallel()
	maps := installMaps{gamedatatest.Graphs(t), scripttest.Names()}
	if got := maps.Entered(catalog.PracticeRange.MapGUID, catalog.PracticeRange.ModeGUID); !slices.Equal(got, []int{0x88, 0x22E, 0x234, 0x289}) {
		t.Errorf("the Practice Range's entry creates %x", got)
	}
	if got := maps.Entered(guidname.MapTempleOfAnubis, guidname.ModeAssault); len(got) != 29 {
		t.Errorf("Temple of Anubis's entry creates %d placeables in Assault, want 29", len(got))
	}
}

// A map is named as the client's list names it, an event version the list names by its base map by its header's own name, and maps
// that still share a name are told apart by the install: the one played in the most modes keeps it, the others take their source
// path's label (King's Row 0x6FE's "London - Kings Row - Archives"), and a label two of them share takes the short id.
func TestMapsAreNamedByTheInstallAndToldApart(t *testing.T) {
	t.Parallel()
	maps, err := catalog.LoadGameMaps(testutil.DataDir(t), installMaps{gamedatatest.Graphs(t), scripttest.Names()})
	if err != nil {
		t.Fatal(err)
	}
	for g, want := range map[uint64]string{
		guidname.MapHanamuraWinter: "Hanamura (Winter)", guidname.MapHanamura: "Hanamura", guidname.MapMenuJunkertown: "Menu/Junkertown",
		guidname.MapKingsRow: "King's Row", guidname.MapKingsRowArchives: "King's Row (Archives)", guidname.MapRialtoArchives: "Rialto (Archives)",
		guidname.MapRialto: "Rialto", guidname.MapRoute66CanyonLobby: "Route 66 (Canyon_Lobby_Final)", guidname.MapKanezakaLobby: "Kanezaka (Lobby)",
		guidname.MapKanezakaDBC: "Kanezaka (Lobby 0xDBC)",
	} {
		if got, _ := maps.Name(g); got != want {
			t.Errorf("map %#x is named %q, want %q", g, got, want)
		}
	}
	seen := map[string]bool{}
	for _, c := range maps.Catalog() {
		if seen[c.Name] {
			t.Errorf("two maps are named %q", c.Name)
		}
		seen[c.Name] = true
	}
}

// enteredOf is the placeables a map's entry creates in a mode (installMaps.Entered), for a test that runs practice() on
// another map: the range's own four (0x88, 0x22E, 0x234, 0x289) are no entities of that map and the stock reader refuses
// their create, as the production GameMaps never sends them there.
func enteredOf(t *testing.T, mapGUID, mode uint64) []int {
	t.Helper()
	return installMaps{gamedatatest.Graphs(t), scripttest.Names()}.Entered(mapGUID, mode)
}
