// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"

	"openwatch/internal/game/stu"
)

// What a map holds beyond the placeables the server makes and runs: every component instance data of every entity placeable,
// every area with its shapes, the number of the placeables of every other kind and the map asset's own record. The sections
// "placeables", "placeableCounts", "areas" and "mapRecords" of the graph data keep them (Result), so that nothing a map says is
// hidden from the server or from a study.
//
// A map's chunks (0BC, the kind at bits 32 to 47 of the GUID) each list placeables, {u32 count, u32, u32 offset of the first, u32}
// and each placeable a 24-byte header {16-byte uuid, u16, u8, u8 kind, u32 size} and its body. MEASURED over Retribution's,
// Storm Rising's, Uprising's, King's Row's and Hanamura's maps: the component instance data ("DUTS" blobs) is in the entity
// chunk (0x0B, kind 9) alone; no other chunk holds one. CODE: the client's maker of a map's placeable states switches on
// the kind: 7 (chunk 0x09, lights), 8 (0x0A, areas), 9 (0x0B, entities) map_load_entity_def,
// 10 (0x0C), 11 (0x0D, effects: it adds an STUEffectComponent), 12 (0x0E), 13 (0x0F),
// 14 (0x10), each a scene component and at most one other; the kinds 1 to 6, 15 and 16 (the model chunks 0x01, 0x03,
// 0x04 and 0x14) are not made into placeable states. None of the kinds but 8 and 9 carries data the
// server reads or sends, so they are kept as counts.

// countsOnly are the component instance data classes kept as counts on a placeable the clients make (a client id): what draws a
// prop the server never makes nor sends. STUModelComponentInstanceData puts a look and a model over the definition's: the client
// draws its own props from it, and the server's own reader of the client props' looks is props.EntityChunk (ModelLooks). On a
// placeable the server makes, it is kept like every other class.
var countsOnly = map[string]bool{"STUModelComponentInstanceData": true}

// The kinds of a map's chunks that are not lists of placeables: the collision (0x11, collision.chunkType), the navigation (0x12,
// collision.navigationChunkType) and 0x13, whose records are not placeables (their headers do not read as one); and the entity
// chunk.
const (
	chunkEntities   = 0x0B
	chunkCollision  = 0x11
	chunkNavigation = 0x12
	chunkUnlisted   = 0x13
)

// mapCounts are what a map's sections keep as numbers (placeableCounts): each chunk's record count (its first u32) by kind; the
// placeables of each kind over all its chunks of placeables, by the header's kind byte; the instances of the classes kept as
// counts; the fields and instances the in-place reader left out, by "class: field (type): why"; the blobs that did not decode.
type mapCounts struct {
	chunks  map[uint64]int
	kinds   map[int]int
	counted map[string]int
	unread  map[string]int
	failed  int
}

func newMapCounts() *mapCounts {
	return &mapCounts{chunks: map[uint64]int{}, kinds: map[int]int{}, counted: map[string]int{}, unread: map[string]int{}}
}

func (c *mapCounts) record() Object {
	chunks, kinds, counted, unread := Object{}, Object{}, Object{}, Object{}
	for k, n := range c.chunks {
		chunks[fmt.Sprintf("0x%02X", k)] = n
	}
	for k, n := range c.kinds {
		kinds[strconv.Itoa(k)] = n
	}
	for k, n := range c.counted {
		counted[k] = n
	}
	for k, n := range c.unread {
		unread[k] = n
	}
	return Object{"chunks": chunks, "kinds": kinds, "countedClasses": counted, "unread": unread, "failed": c.failed}
}

// chunk adds a map chunk of a kind to the counts: its record count and, for a list of placeables, its placeables by their
// header's kind byte. A list that runs past its chunk counts what it held before and says so.
func (c *mapCounts) chunk(kind, g uint64, raw []byte) (issue string) {
	if len(raw) < 12 {
		return ""
	}
	c.chunks[kind] = int(binary.LittleEndian.Uint32(raw))
	if kind == chunkCollision || kind == chunkNavigation || kind == chunkUnlisted {
		return ""
	}
	count, at := int(binary.LittleEndian.Uint32(raw)), int(binary.LittleEndian.Uint32(raw[8:]))
	for n := range count {
		if at < 0 || at+24 > len(raw) {
			return fmt.Sprintf("map chunk %016X: placeable %d of %d runs past the chunk", g, n, count)
		}
		c.kinds[int(raw[at+19])]++
		size := int(binary.LittleEndian.Uint32(raw[at+20:]))
		if size <= 0 {
			return fmt.Sprintf("map chunk %016X: placeable %d has size %d", g, n, size)
		}
		at += size
	}
	return ""
}

// instanceRecords are a placeable's component instance data in the generic form of the data, in the order of its entries: each
// {"$": class, fields}, a class the registry does not know as {"$": its hash in hex} with no fields. What the reader left out is
// counted in counts; a class of countsOnly on a client's placeable is counted, not kept. The decoded instances are given too, for
// the references they hold.
func (m *Mapper) instanceRecords(p placed, counts *mapCounts) (records []any, decoded []*stu.Instance) {
	for _, blob := range p.instances {
		inst, diags, err := stu.ReadInPlace(blob, m.reg)
		if err != nil {
			counts.failed++
			continue
		}
		decoded = append(decoded, inst)
		for _, d := range diags {
			counts.unread[d.Class+": "+d.Message]++
		}
		if inst.Class == nil {
			records = append(records, Object{"$": fmt.Sprintf("%08X", inst.Hash)})
			continue
		}
		if p.client != 0 && countsOnly[inst.Class.Name] {
			counts.counted[inst.Class.Name]++
			continue
		}
		fields := Object{"$": inst.Class.Name}
		m.newView(nil).fields(inst, nil, fields)
		records = append(records, fields)
	}
	return records, decoded
}

// placeableRecord is the placeable as the placeables section holds it: its frame, {uuid, instances} and its client id (left out
// for a placeable the server makes).
func (p placed) placeableRecord(instances []any) Object {
	o := p.frame()
	o["uuid"] = hex.EncodeToString(p.uuid[:])
	if p.client != 0 {
		o["client"] = p.client
	}
	o["instances"] = instances
	return o
}

// areaRecords are the areas of a map's area chunk, in chunk order: {uuid, shapes} (areaRecord's form).
func areaRecords(raw []byte) ([]any, error) {
	byID, order, err := areasInOrder(raw)
	out := make([]any, 0, len(order))
	for _, id := range order {
		out = append(out, Object{"uuid": hex.EncodeToString(id[:]), "shapes": areaRecord(byID[id])})
	}
	return out, err
}

// The map asset (002, TypeMap) is a fixed record of 912 bytes, not STU. What is known of it: +0xF0 the map's own entity
// definition (mapentity.go); the client's map load copies the 0x13C bytes from +0xF0 as the map's world record (and
// , which ends at +0x138 of the record) and reads its +0x114 as the barred height (mapnames.go); +0x118 holds an asset
// that is a model (00C) on most maps and an entity definition (003) on Storm Rising's (0x303E, whose graph 0x1CF7 switches a
// lighting override on message 0xDA6). The rest is not named: MEASURED over the five maps above, the u32s at +0x218, +0x220 and
// +0x224 are 1 on each, +0x228 is 0 on the three missions' maps and 1 on King's Row's and Hanamura's, +0x214 is 1 on King's Row's
// alone. So the record is kept whole, as its u32 words, with the two assets it names.
const (
	mapRecordSize = 912
	mapSecondSlot = 0x118
)

// MapRecords are the maps' own records, by map GUID text: {"words": the asset's u32 words, "entity": the definition at +0xF0
// (left out for none), "slot118": the asset at +0x118 (left out for none)}; and the entity definitions at +0x118, sorted, each
// once (the graphs they run are kept with them; no server code makes them).
func MapRecords(src Source) (records Object, definitions []uint64, issues []string) {
	records = Object{}
	seen := map[uint64]bool{}
	for _, g := range src.OfType(TypeMap) {
		raw, err := src.Open(g)
		if err != nil {
			issues = append(issues, fmt.Sprintf("map %016X: %v", g, err))
			continue
		}
		if len(raw) != mapRecordSize {
			issues = append(issues, fmt.Sprintf("map %016X: %d bytes, not %d; its record is not kept", g, len(raw), mapRecordSize))
			continue
		}
		words := make([]any, 0, len(raw)/4)
		for at := 0; at+4 <= len(raw); at += 4 {
			words = append(words, binary.LittleEndian.Uint32(raw[at:]))
		}
		o := Object{"words": words}
		if def := binary.LittleEndian.Uint64(raw[mapEntityOffset:]); def != 0 && def != ^uint64(0) {
			o["entity"] = guidText(def)
		}
		if second := binary.LittleEndian.Uint64(raw[mapSecondSlot:]); second != 0 && second != ^uint64(0) {
			o["slot118"] = guidText(second)
			if second>>48&0xFFF == TypeEntity && !seen[second] {
				seen[second] = true
				definitions = append(definitions, second)
			}
		}
		records[guidText(g)] = o
	}
	return records, sortedUnique(definitions), issues
}
