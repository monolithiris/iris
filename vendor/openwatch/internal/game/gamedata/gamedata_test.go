// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/paths"
)

// The graph data is made from the install and kept: the file is named by the build, the decoder's version and the inputs, and the
// store read from it has the graphs the game needs. The gate runs this test before the others, on the cache they share, so that they
// find the file and none of them has to build it.
func TestTheGraphsAreMadeFromTheInstallAndKept(t *testing.T) {
	game := gamedatatest.Game(t)
	data, err := paths.FindData()
	if err != nil {
		t.Fatal(err)
	}
	cache := gamedatatest.Cache(t)
	store, err := gamedata.Load(game, cache, data)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(store.Indexes()); n < 1000 {
		t.Errorf("the store has %d graphs, want at least 1000", n)
	}
	for card, want := range map[uint64]uint64{
		guidname.TypeCard | 0x3C:  guidname.IdentifierDifficultyNormal,
		guidname.TypeCard | 0x4A:  guidname.IdentifierDifficultyExpert,
		guidname.TypeCard | 0x45:  guidname.IdentifierDifficultyLegendary,
		guidname.TypeCard | 0x170: guidname.IdentifierDifficultyExpert,
	} {
		if got, present := store.Premade().CardDifficulty(card); !present || got != want {
			t.Errorf("card %X difficulty = %X, want %X", card, got, want)
		}
	}
	if got := store.LoadoutButton(0x0B90000000000001); got < 0 {
		t.Error("the packed loadout is missing its logical button")
	}
	files, _ := filepath.Glob(filepath.Join(cache, "graphs-*-d"+strconv.Itoa(gamedata.DecoderVersion)+"-*.json.gz"))
	if len(files) == 0 {
		t.Errorf("no graph file of decoder version %d in %s", gamedata.DecoderVersion, cache)
	}
}

func TestFindKeepsOlderPacksReadable(t *testing.T) {
	t.Parallel()
	cache, data := t.TempDir(), t.TempDir()
	input := []byte("{}")
	if err := os.WriteFile(filepath.Join(data, graphmap.ExtraBodiesFile), input, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(input)
	inputs := hex.EncodeToString(digest[:4])
	legacy := filepath.Join(cache, fmt.Sprintf("graphs-104319-d119-%s.json.gz", inputs))
	if err := os.WriteFile(legacy, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := gamedata.Find(cache, data); err != nil || got.File != legacy {
		t.Fatalf("with only d119: got %q, err %v, want %q", got.File, err, legacy)
	}
	withDifficulty := filepath.Join(cache, fmt.Sprintf("graphs-104319-d120-%s.json.gz", inputs))
	if err := os.WriteFile(withDifficulty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := gamedata.Find(cache, data); err != nil || got.File != withDifficulty {
		t.Fatalf("with d119 and d120: got %q, err %v, want %q", got.File, err, withDifficulty)
	}
	current := gamedata.CacheFile(cache, 104319, inputs)
	if err := os.WriteFile(current, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := gamedata.Find(cache, data); err != nil || got.File != current {
		t.Fatalf("with both versions: got %q, err %v, want %q", got.File, err, current)
	}
}

// The graph data holds the graphs only a placeable's own component data names, beside its statescript component's: the AI
// spawners' bot graphs (the patrol 0xB8E and the shooter 0xB92), which no definition names (MEASURED: 29 such graphs).
func TestTheGraphDataHoldsTheSpawnersBotGraphs(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	for _, index := range []int{0xB8E, 0xB92} {
		if store.Graph(index) == nil {
			t.Errorf("no graph %#x", index)
		}
	}
}

// Catches: the AI definitions only a hero body names (m_aiController, graph.Body.AI) missing from the graph data (ce1): Collect kept
// the body's "ai" but never read the definition, so 14 of the 31 gameplay bodies' AIs (Zenyatta 0x1468, Torbjörn 0x1667, Mercy
// 0x195B, ...) had no record and their hero bots' AI controller ran nothing; only 0x1853 and 0x118E were there, because graphs
// name them. Every body's AI is held with its graphs: Zenyatta's runs 0xBBB (the AI's orb messages 0x5EA/0x5EB), Torbjörn's
// 0xC7C, Mercy's 0xDE8.
func TestEveryBodysAIDefinitionIsHeldWithItsGraphs(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	entities := store.Entities()
	n := 0
	for guid, body := range store.Bodies() {
		if body.NPC || body.AI == 0 {
			continue
		}
		n++
		if e, ok := entities[body.AI]; !ok || len(e.Graphs) == 0 {
			t.Errorf("body %016X (%s): no graphs for its AI definition %016X", guid, body.Name, body.AI)
		}
	}
	if n < 30 {
		t.Errorf("%d bodies name an AI, want 30 or more", n)
	}
	for ai, want := range map[uint64]int{0x1468: 0xBBB, 0x1667: 0xC7C, 0x195B: 0xDE8} {
		var got []int
		for guid, e := range entities {
			if guid&0xFFFFFFFF == ai && guid>>48 == 0x400 {
				for _, g := range e.Graphs {
					got = append(got, g.Graph)
				}
			}
		}
		if !slices.Contains(got, want) {
			t.Errorf("AI definition %#x runs graphs %X, want %#x among them", ai, got, want)
		}
	}
}

// Catches: the AI configuration records missing from the graph data. Storm Rising's map loader (Havana 0xAFE, placeable 1750's
// graph 0x1908) names the mission record 0x0308000000000001 (STUAIMission) in its schema, and the mode graph 0x19A3 plays the
// three scripts that record names (0x197B, 0x194D, 0x1954); no graph names them, so they were not read. The mission's graphs
// name its ecology (0x194D's STUStatescriptStateAISetActiveEcology: 0x0AB0000000000008), the ecology its makeups (0x0EF...51, 53)
// and the unit kinds (STUAIHeroBundle 0x06B...31: the Trooper 0x1AC, cost 100).
func TestTheGraphDataHoldsTheAIConfigurationRecords(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	mission, ok := store.Record(0x0308000000000001)
	if !ok || mission.Class != "STUAIMission" {
		t.Fatalf("mission record: %v %v", ok, mission.Class)
	}
	for _, index := range []int{0x197B, 0x194D, 0x1954, 0x1B31} {
		if store.Graph(index) == nil {
			t.Errorf("no graph %#x", index)
		}
	}
	for guid, class := range map[uint64]string{
		0x0AB0000000000008: "STUAIEcology", 0x0EF0000000000051: "STUSpawnMakeup", 0x0EF0000000000053: "STUSpawnMakeup",
		0x06B0000000000031: "STUAIHeroBundle",
	} {
		if r, ok := store.Record(guid); !ok || r.Class != class {
			t.Errorf("record %#x: %v %q, want %s", guid, ok, r.Class, class)
		}
	}
}

// Catches: the tagged placeables a map's clients make missing from the graph data. The server makes no entity of them, but its
// graphs find them by tag: Storm Rising's first spawn request (0x1B31 n1) names the reference points tagged 0x6F1 and its
// vehicle request (n5) the gunship spawner tagged 0x6FF, all client-made (Havana 0xAFE: placeables 1045, 1082, 1349; 1651).
func TestTheGraphDataHoldsTheClientsTaggedPlaceables(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	found := map[uint64][]int{}
	for _, p := range store.ClientPoints(0x0800000000000AFE) {
		for _, tag := range p.Tags {
			found[tag] = append(found[tag], p.Index)
		}
	}
	if got := found[0x0D600000000006F1]; len(got) != 3 {
		t.Errorf("points tagged 0x6F1: %v, want three", got)
	}
	if got := found[0x0D600000000006FF]; !slices.Contains(got, 1651) {
		t.Errorf("points tagged 0x6FF: %v, want 1651", got)
	}
	for _, p := range store.Points(0x0800000000000AFE) {
		if p.Index == 1651 {
			t.Error("the client-made spawner 1651 is among the points the server makes")
		}
	}
}

// Catches: the stock AI behaviour graphs absent from the graph data: the generic setting 054:123
// (STUGenericSettings_GenericAIBehaviors) names 0xC09 (m_useTeleporterBehavior), 0xC15 (m_warmupIdleBehavior) and 0xC21
// (m_hideFromThreatBehavior), and nothing the collection started from named it.
func TestTheGraphDataHoldsTheStockAIBehaviours(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	if r, ok := store.Record(graphmap.GenericAIBehaviors); !ok || r.Class != "STUGenericSettings_GenericAIBehaviors" {
		t.Errorf("record 054:123 held %v, class %q", ok, r.Class)
	}
	for _, index := range []int{0xC09, 0xC15, 0xC21} {
		if store.Graph(index) == nil {
			t.Errorf("no graph %#x", index)
		}
	}
}

// Catches: the nameplates' settings absent from the graph data, so the server holds a bot's plate by numbers of its own: the
// generic setting 054:004 (STUGenericSettings_Nameplates) gives the range 15 m (m_nameplateRange) and the health bar's
// timeout 5 s (m_healthTimeout).
func TestTheGraphDataHoldsTheNameplatesSettings(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	r, held := store.Record(guidname.DataNameplates)
	reach, timeout, ok := r.Nameplates()
	if !held || !ok || reach != 15 || timeout != 5 {
		t.Errorf("record 054:004 held %v, class %q: range %v, timeout %v, want 15 and 5", held, r.Class, reach, timeout)
	}
}
