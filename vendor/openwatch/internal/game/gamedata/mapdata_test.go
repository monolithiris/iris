// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata_test

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"testing"

	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// The three missions' maps (002).
const (
	stormRisingMap = 0x0800000000000AFE
	uprisingMap    = 0x08000000000006FE
)

// tally is the instances of each class a map's placeables hold in the graph data: kept whole (Placeables) and kept as counts
// (MapCounts.Counted).
func tally(store *graph.Store, mapGUID uint64) map[string][2]int {
	out := map[string][2]int{}
	for _, p := range store.Placeables(mapGUID) {
		for _, inst := range p.Instances {
			n := out[data.Str(inst["$"])]
			n[0]++
			out[data.Str(inst["$"])] = n
		}
	}
	counts, _ := store.MapCounts(mapGUID)
	for class, c := range counts.Counted {
		n := out[class]
		n[1] += c
		out[class] = n
	}
	return out
}

// Catches: a map placeable's component instance data left out of the graph data (the decoder kept only five AI classes, and a
// placeable's statescript, tags, teams and look in other sections): each mission map's placeables hold, per class, these many
// instances kept whole and kept as counts (a client's STUModelComponentInstanceData only), MEASURED on the install; the in-place
// reader leaves nothing out of them and every blob decodes.
func TestEachMissionMapKeepsEveryInstanceDataClass(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	want := map[uint64]map[string][2]int{
		retributionMap: {"STUAILevelPlacedMetaDataInstanceData": {4, 0}, "STUAIPvESpawnComponentInstanceData": {39, 0},
			"STUAISmartObjectInstanceData": {66, 0}, "STUAISmartObjectSpawnLocationInstanceData": {91, 0},
			"STUAutomationWaypointInstanceData": {24, 0}, "STUECAIEncounterInstanceData": {11, 0}, "STUECAIHintVolumeInstanceData": {10, 0},
			"STUECDamageAreaInstanceData": {1, 0}, "STUIdlePathdataInvalidateInstanceData": {5, 0},
			"STULocalIdleAnimComponentInstanceData": {23, 0}, "STUMirroredIdleAnimComponentInstanceData": {12, 0},
			"STUModelComponentInstanceData": {72, 1768}, "STUParametricMovementComponentInstanceData": {4, 0},
			"STUStatescriptComponentInstanceData": {145, 0}, "STUTargetTagInstanceData": {298, 0},
			"STUUnsynchronizedMoverComponentInstanceData": {9, 0}, "STUWaypointInstanceData": {168, 0}},
		stormRisingMap: {"STUAILevelPlacedMetaDataInstanceData": {2, 0}, "STUAIPvESpawnComponentInstanceData": {26, 0},
			"STUAISmartObjectInstanceData": {1, 0}, "STUAIVehicleSpawnerSystemInstanceData": {9, 0},
			"STUAutomationWaypointInstanceData": {34, 0}, "STUECSpawnInstanceData": {40, 0}, "STUIdlePathdataInvalidateInstanceData": {20, 0},
			"STULocalIdleAnimComponentInstanceData": {7, 0}, "STUMirroredIdleAnimComponentInstanceData": {13, 0},
			"STUModelComponentInstanceData": {168, 1256}, "STUParametricMovementComponentInstanceData": {1, 0},
			"STUStatescriptComponentInstanceData": {308, 0}, "STUTargetTagInstanceData": {359, 0},
			"STUUnsynchronizedMoverComponentInstanceData": {3, 0}, "STUWaypointInstanceData": {87, 0}},
		uprisingMap: {"STUAILevelPlacedMetaDataInstanceData": {1, 0}, "STUAutomationWaypointInstanceData": {24, 0},
			"STUECAIHintVolumeInstanceData": {13, 0}, "STUECDampeningAreaInstanceData": {1, 0},
			"STUIdlePathdataInvalidateInstanceData": {13, 0}, "STUMirroredIdleAnimComponentInstanceData": {12, 0},
			"STUModelComponentInstanceData": {35, 922}, "STUParametricMovementComponentInstanceData": {1, 0},
			"STUStatescriptComponentInstanceData": {98, 0}, "STUTargetTagInstanceData": {126, 0},
			"STUUnsynchronizedMoverComponentInstanceData": {6, 0}, "STUWaypointInstanceData": {47, 0}},
	}
	for mapGUID, classes := range want {
		got := tally(store, mapGUID)
		for class, n := range classes {
			if got[class] != n {
				t.Errorf("map %016X: %s kept %d, counted %d; want %d, %d", mapGUID, class, got[class][0], got[class][1], n[0], n[1])
			}
		}
		for class := range got {
			if _, ok := classes[class]; !ok {
				t.Errorf("map %016X: %s held, not expected", mapGUID, class)
			}
		}
		counts, ok := store.MapCounts(mapGUID)
		if !ok || counts.Failed != 0 || len(counts.Unread) != 0 {
			t.Errorf("map %016X: counts %v, failed %d, unread %v; want every blob decoded and nothing left out", mapGUID, ok,
				counts.Failed, counts.Unread)
		}
	}
}

// Catches: an instance data class of a map dropped by the decoder, silently. The entity chunk of every map of the install is
// walked here on its own (a placeable: a 24-byte header, its kind at +19 and its size at +20; its body's instance entries
// counted at +64, listed at +112, {u32, u32 distance to its "DUTS" blob}; the blob's root class at the offset its +8 holds): every
// blob's class, by the placeable it is on, must be in the graph data, kept whole or as a count, as many times. What the in-place
// reader left out and the blobs that did not decode are reported, map by map.
func TestNoInstanceDataClassOfAnyMapIsDropped(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	src := gamedatatest.Source(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	maps := 0
	for _, g := range src.OfType(graphmap.TypeMapChunk) {
		if g>>32&0xFFFF != 0x0B {
			continue
		}
		raw, err := src.Open(g)
		if err != nil {
			t.Logf("map chunk %016X: %v (the install lists it and holds it in no manifest; the decoder reports it too)", g, err)
			continue
		}
		mapGUID := 0x0800000000000000 | g&0xFFFFFFFF
		maps++
		want := map[string]int{}
		count, at := int(binary.LittleEndian.Uint32(raw)), int(binary.LittleEndian.Uint32(raw[8:]))
		for range count {
			body := at + 24
			if raw[at+19] == 9 {
				for k := range int(binary.LittleEndian.Uint32(raw[body+64:])) {
					entry := body + 112 + 8*k
					blob := entry + int(binary.LittleEndian.Uint32(raw[entry+4:]))
					if string(raw[blob:blob+4]) != "DUTS" {
						continue
					}
					hash := binary.LittleEndian.Uint32(raw[blob+int(binary.LittleEndian.Uint32(raw[blob+8:])):])
					name := fmt.Sprintf("%08X", hash)
					if c, ok := reg.ByHash(hash); ok {
						name = c.Name
					}
					want[name]++
				}
			}
			at += int(binary.LittleEndian.Uint32(raw[at+20:]))
		}
		got := tally(store, mapGUID)
		counts, _ := store.MapCounts(mapGUID)
		for class, n := range want {
			if kept := got[class][0] + got[class][1]; kept != n && counts.Failed == 0 {
				t.Errorf("map %016X: %d instances of %s in the chunk, %d in the graph data", mapGUID, n, class, kept)
			}
		}
		if counts.Failed > 0 || len(counts.Unread) > 0 {
			var unread []string
			for what, n := range counts.Unread {
				unread = append(unread, fmt.Sprintf("%s x%d", what, n))
			}
			sort.Strings(unread)
			t.Logf("map %016X: %d blobs not decoded; left out: %v", mapGUID, counts.Failed, unread)
		}
		for _, m := range []uint64{retributionMap, stormRisingMap, uprisingMap, 0x08000000000000D4, 0x0800000000000165} {
			if m == mapGUID && (counts.Failed > 0 || len(counts.Unread) > 0) {
				t.Errorf("map %016X: something not read", m)
			}
		}
	}
	if maps < 100 {
		t.Errorf("%d entity chunks walked, want the install's maps", maps)
	}
}

// field is a field of an instance data class as the client lays it out (static analysis `layout CLASS`, the PC offsets of the client's
// class descriptors), and how its value is written there.
type field struct {
	name   string
	offset int
	kind   string // "f32", "i32", "u32", "u8", "uuid", "text" (the offset of a string's info), "ref" (a 16-byte asset reference)
}

// Catches: a newly kept class read at the wrong place or in the wrong form: for each, the first placeable of a map that holds
// it is read here from the chunk at the offsets the client's class descriptor gives (static analysis `layout`), and each field must equal
// the graph data's.
func TestANewlyKeptPlaceableReadsAsTheClientLaysItOut(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	src := gamedatatest.Source(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	classes := []struct {
		mapGUID uint64
		class   string
		fields  []field
	}{
		{retributionMap, "STUECAIHintVolumeInstanceData", []field{{"m_area", 0x8, "uuid"}, {"m_associatedCappointIdx", 0x48, "i32"},
			{"m_primaryAxis", 0x4C, "u32"}, {"m_onlyValidIfOwnCappoint", 0x50, "u8"}}},
		{uprisingMap, "STUECDampeningAreaInstanceData", []field{{"m_area", 0x8, "uuid"}, {"m_localAxis", 0x18, "u32"},
			{"m_depthFullResist", 0x1C, "f32"}, {"m_depthStartResist", 0x20, "f32"}, {"m_fullResistPower", 0x24, "f32"}, {"m_invertAxis", 0x28, "u8"}}},
		{retributionMap, "STUECDamageAreaInstanceData", []field{{"m_area", 0x8, "uuid"}, {"m_fDmgPerSec", 0x18, "f32"}, {"m_bKill", 0x1C, "u8"},
			{"m_bCameraTrackBodyOnDeath", 0x1D, "u8"}}},
		{retributionMap, "STUAutomationWaypointInstanceData", []field{{"m_label", 0x8, "text"}}},
		{stormRisingMap, "STUAIVehicleSpawnerSystemInstanceData", []field{{"m_introSpline", 0x8, "uuid"}, {"m_outroSpline", 0x18, "uuid"},
			{"m_vehicleType", 0x28, "u32"}}},
		{retributionMap, "STUIdlePathdataInvalidateInstanceData", []field{{"m_doNotInvalidateForPayload", 0x8, "u8"}}},
		{retributionMap, "STULocalIdleAnimComponentInstanceData", []field{{"m_playbackRate", 0x8, "f32"}, {"m_startFrame", 0xC, "i32"}}},
		{retributionMap, "STUMirroredIdleAnimComponentInstanceData", []field{{"m_playbackRate", 0x8, "f32"}, {"m_startFrame", 0xC, "i32"}}},
		{retributionMap, "STUParametricMovementComponentInstanceData", []field{{"m_destination", 0x8, "uuid"}, {"m_defaultSpeed", 0x2C, "f32"},
			{"m_defaultRotationRate", 0x30, "f32"}, {"m_defaultDestRadius", 0x34, "f32"}, {"m_startingFraction", 0x38, "f32"},
			{"m_lookAtDestination", 0x3C, "u8"}, {"m_restartUponFinish", 0x3D, "u8"}}},
		{stormRisingMap, "STUECSpawnInstanceData", []field{{"m_spawnPriority", 0x18, "i32"}, {"m_bDisabled", 0x1C, "u8"}}},
		{retributionMap, "STUTargetTagInstanceData", []field{{"m_area", 0x18, "uuid"}}},
		{retributionMap, "STUModelComponentInstanceData", []field{{"m_look", 0x8, "ref"}, {"m_animSingle", 0x18, "ref"},
			{"m_waveVelocityX", 0x50, "f32"}, {"m_waveAmplitude", 0x5C, "f32"}, {"m_overrideWind", 0x64, "u8"}, {"m_breakOnSpawn", 0x65, "u8"}}},
	}
	for _, c := range classes {
		t.Run(c.class, func(t *testing.T) {
			var holder *graph.MapPlaceable
			for _, p := range store.Placeables(c.mapGUID) {
				if p.Instance(c.class) != nil {
					holder = &p
					break
				}
			}
			if holder == nil {
				t.Fatalf("map %016X: no placeable holds %s", c.mapGUID, c.class)
			}
			class, _ := reg.ByName(c.class)
			blob, root := placeableBlob(t, src, c.mapGUID, holder.Index, class.Hash)
			got := holder.Instance(c.class)
			for _, f := range c.fields {
				at := root + f.offset
				var want any
				switch f.kind {
				case "f32":
					want = math.Float32frombits(binary.LittleEndian.Uint32(blob[at:]))
				case "i32":
					want = float64(int32(binary.LittleEndian.Uint32(blob[at:])))
				case "u32":
					want = float64(binary.LittleEndian.Uint32(blob[at:]))
				case "u8":
					want = float64(blob[at])
				case "uuid":
					want = hex.EncodeToString(blob[at : at+16])
				case "ref":
					want = binary.LittleEndian.Uint64(blob[at+8:])
				case "text":
					info := int(binary.LittleEndian.Uint64(blob[at:]))
					size, bytes := int(binary.LittleEndian.Uint32(blob[info:])), int(binary.LittleEndian.Uint64(blob[info+8:]))
					want = string(blob[bytes : bytes+size])
				}
				var have any
				switch f.kind {
				case "uuid":
					have = data.Str(data.Obj(got[f.name])["Value"])
				case "ref":
					have = data.GUID(got[f.name])
				case "text":
					have = data.Str(got[f.name])
				case "f32":
					have = float32(data.Float(got[f.name])) // the data writes a float32 as its shortest decimal
				default:
					have = data.Float(got[f.name])
				}
				if have != want {
					t.Errorf("placeable %d %s.%s: graph data %v, the client's layout %v", holder.Index, c.class, f.name, have, want)
				}
			}
		})
	}
}

// placeableBlob is the "DUTS" blob of a class among the instance data of a placeable of a map's entity chunk, and its root's
// offset in it.
func placeableBlob(t *testing.T, src *gamedata.Source, mapGUID uint64, index int, hash uint32) ([]byte, int) {
	t.Helper()
	raw, err := src.Open(graphmap.ChunkGUID(0x0B, mapGUID))
	if err != nil {
		t.Fatal(err)
	}
	at := int(binary.LittleEndian.Uint32(raw[8:]))
	for range index {
		at += int(binary.LittleEndian.Uint32(raw[at+20:]))
	}
	body := at + 24
	for k := range int(binary.LittleEndian.Uint32(raw[body+64:])) {
		entry := body + 112 + 8*k
		blob := raw[entry+int(binary.LittleEndian.Uint32(raw[entry+4:])):]
		root := int(binary.LittleEndian.Uint32(blob[8:]))
		if binary.LittleEndian.Uint32(blob[root:]) == hash {
			return blob, root
		}
	}
	t.Fatalf("map %016X placeable %d holds no instance of class %08X", mapGUID, index, hash)
	return nil, 0
}

// Catches: the maps' own records and their areas left out of the graph data, and Storm Rising's entity at +0x118 (003:303E, whose
// graph 0x1CF7 switches a lighting override on message 0xDA6) with its graph. DATA: Retribution's record names 003:31A at +0xF0;
// Storm Rising's names nothing there and 003:303E at +0x118; a record is 228 words. The area chunks hold 60, 54 and 37 areas,
// each the same shapes as the volume a placeable names by that uuid.
func TestTheMapsRecordsAndAreasAreKept(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	for mapGUID, want := range map[uint64]struct {
		entity, slot uint64
		areas        int
	}{retributionMap: {0x040000000000031A, 0x0D00000000005A81, 60}, stormRisingMap: {0, 0x040000000000303E, 54},
		uprisingMap: {0, 0x0D00000000004619, 37}} {
		r, ok := store.MapRecord(mapGUID)
		if !ok || r.Entity != want.entity || r.Slot118 != want.slot || len(r.Words) != 228 {
			t.Errorf("map %016X: record %v entity %016X slot %016X words %d; want %016X, %016X, 228", mapGUID, ok, r.Entity, r.Slot118,
				len(r.Words), want.entity, want.slot)
		}
		if n := len(store.MapAreas(mapGUID)); n != want.areas {
			t.Errorf("map %016X: %d areas, want %d", mapGUID, n, want.areas)
		}
	}
	if _, ok := store.Definition(0x040000000000303E); !ok {
		t.Error("no definition 003:303E")
	}
	if store.Graph(0x1CF7) == nil {
		t.Error("no graph 0x1CF7")
	}
	first, _ := store.FirstEntity(retributionMap)
	compared := 0
	byUUID := map[string][]graph.Box{}
	for _, a := range store.MapAreas(retributionMap) {
		byUUID[a.UUID] = a.Shapes
	}
	for _, p := range store.Placeables(retributionMap) {
		tags := p.Instance("STUTargetTagInstanceData")
		id := data.Str(data.Obj(tags["m_area"])["Value"])
		if tags == nil || byUUID[id] == nil {
			continue
		}
		volume := store.Volume(retributionMap, 0x80000000|uint32(first+p.Index))
		if len(volume) == 0 {
			continue
		}
		compared++
		if fmt.Sprint(volume) != fmt.Sprint(byUUID[id]) {
			t.Errorf("placeable %d: its area %s is %v, its volume %v", p.Index, id, byUUID[id], volume)
		}
	}
	if compared == 0 {
		t.Error("no placeable's volume compared with its area")
	}
}
