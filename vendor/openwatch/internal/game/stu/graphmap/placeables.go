// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"

	"openwatch/internal/game/stu/stuname"
)

// A map's entity chunk says of each entity it places, beside the definition, which graphs run on it and which variables they start with.
//
// A placeable is a header of 24 bytes and a body: the definition at +0, at +8 the identifier the game mode has to list (0: every
// mode), the number of instance-data entries at +64, the client id at +104, and the entries from +112. An entry is two u32, of which
// the second, added to the entry's own position, leads to a blob. A blob is a standalone instance: it begins with DUTS and has
// at +8 the offset of the instance, which begins with its class hash.
//
// The statescript component's (STUStatescriptComponentInstanceData, 0x75526BC2) has at +8 and at +24 the blob offset of a pair {count,
// offset}, each for a list of STUStatescriptGraphWithOverrides: 40 bytes, with the graph's GUID at +8 and at +16 where the pair of
// its overrides is. An override is an STUStatescriptSchemaEntry (0x5866C45E): the variable's identifier at +16, and at +24 the
// blob offset of its value, an STUConfigVar; 0xFFFFFFFF there is no value and sets nothing.
//
// MEASURED: read so, the 1.74 chunks give the graphs and variables of the C++ server's export, all of them (recipe map_placeables; 76
// maps, 6,384 placeables). A placeable whose data does not fit has no graphs, and Result.Issues names it.
const (
	statescriptInstance = stuname.STUStatescriptComponentInstanceDataHash
	targetTagsInstance  = stuname.STUTargetTagInstanceDataHash
	spawnTeamsInstance  = stuname.STUECSpawnInstanceDataHash
	schemaEntry         = stuname.STUStatescriptSchemaEntryHash
	statescriptSchema   = stuname.STUStatescriptSchemaHash // STUStatescriptSchema, the instance data's m_initialGlobalValues

	instanceEntries  = 112 // the first instance-data entry, from the body
	instanceCount    = 64  // how many there are, from the body
	targetAreaOffset = 24  // m_area, a teUUID, in an STUTargetTagInstanceData
)

// The classes of config var an override can hold that are read into the generic form a definition's overrides have. An override of a
// class not known here is reported and left out.
//
// A team is a number literal of the graphs, its m_teamIdx at +16. An entity reference (evaluator 0xccdff0) has a placeable's uuid in the
// 16 bytes at +16; the client's entity manager (vtable slot 0x268) finds the entity made from that placeable. A string (evaluator
// 0x930a00 makes it) has at +16 a u64, 0 or -1 for no text, else the blob offset of an info record: size (i32), checksum (u32)
// and the blob offset of the bytes (i64). The control points set two: variable 0x6D9, the letter ("A"), and 0x1DDB, the name ("Point A").
const (
	varBool       = stuname.STUConfigVarBoolHash
	varInt        = stuname.STUConfigVarIntHash
	varFloat      = stuname.STUConfigVarFloatHash
	varIdentifier = stuname.STUConfigVarIdentifierHash
	varTeam       = stuname.STUConfigVarTeamHash
	varEntity     = stuname.STUConfigVarEntityReferenceHash
	varText       = stuname.STUConfigVarStringHash
)

// gatedLiterals are the config vars that name an asset. One client evaluator answers them all, 0x1b85c30 (SsOperandGatedLiteral_Value
// in Gibraltar): the GUID at +0x28, or 0 when +0x18 has a content key the client does not hold. They are read as the class and field
// a definition's overrides have, so one evaluator of ours answers both. Tags are an example: 0x2935 and 0x2936 are the spawn tags of
// the end of a phase.
var gatedLiterals = map[uint32]struct{ class, field string }{
	stuname.STUConfigVarTargetTagHash:        {"STUConfigVarTargetTag", "m_targetTag"},
	stuname.STUConfigVarEntityDefinitionHash: {"STUConfigVarEntityDefinition", "m_entityDef"},
	stuname.STUConfigVarEffectHash:           {"STUConfigVarEffect", "m_effect"},
	stuname.STUConfigVarGameMessageHash:      {"STUConfigVarGameMessage", "m_gameMessage"},
	// a hero, a skin theme, a definition and a clip: what Rialto's line-up actors 0x1465 and staged camera 0x14A0 set (each draws
	// nothing without them; docs/RETRIBUTION.md round 7)
	stuname.STUConfigVarHeroHash:                             {"STUConfigVarHero", "m_hero"},
	stuname.STUConfigVarSkinThemeHash:                        {"STUConfigVarSkinTheme", "m_skinTheme"},
	stuname.STUConfigVarEntityDefinitionNoDependencyHackHash: {"STUConfigVarEntityDefinitionNoDependencyHack", "m_entityDef"},
	stuname.STUConfigVarAnimationHash:                        {"STUConfigVarAnimation", "m_animation"},
	// an AI mission record (STUAIMission, 10D): Storm Rising's loader (Havana 0xAFE, placeable 1750) sets #17995 to its
	// 0x0308000000000001, which the mode graph 0x19A3 takes with the loader's message 0xC50. Its layout is the other literals' (types_174:
	// STUConfigVarResourceInstanceless, size 48, m_mission at +32, so its GUID at +40).
	configVarAIMissionHash: {"STUConfigVarAIMission", "m_mission"},
}

// configVarAIMissionHash is STUConfigVarAIMission's class hash.
const configVarAIMissionHash = 0x9C236837

// placed is one placeable of an entity chunk.
type placed struct {
	index                  int      // its place in the chunk
	uuid                   [16]byte // its own id, the first 16 bytes of its header
	definition, identifier uint64
	client                 int // the id the client makes it by; 0 for one the server makes
	position               [3]float32
	scale                  [3]float32
	rotation               [4]float32 // x y z w
	tags                   []uint64   // STUTargetTagInstanceData m_targetTags
	teams                  []int      // STUECSpawnInstanceData m_validTeams: 0 and 1 the teams, 4 all
	areaID                 [16]byte   // the uuid of the area its target tag data names (m_area), zero for none
	area                   []box      // that area's boxes, set by Collect once the area chunk is read
	graphs                 []placedGraph

	schema       []Object // its statescript instance data's schema entries (m_initialGlobalValues): the entity variables it sets
	instances    [][]byte // its component instance data's blobs ("DUTS", stu.DecodeInPlace), each from its start to the chunk's end
	entitySchema []Object
}

// placedGraph is a graph the chunk puts on a placeable, with the variables it sets: each an STUStatescriptSchemaEntry as a definition's
// overrides have it.
type placedGraph struct {
	guid      uint64
	overrides []Object
}

// placeables are the entities of an entity chunk (kind 0x0B), in its order. The issues name the placeables whose instance data does not
// read; a chunk that ends early or has a wrong size gives what was read before that and an error.
func placeables(data []byte) (out []placed, issues []string, err error) {
	if len(data) < 12 {
		return nil, nil, fmt.Errorf("entity chunk is shorter than its header")
	}
	count := int(binary.LittleEndian.Uint32(data))
	position := int(binary.LittleEndian.Uint32(data[8:]))
	for n := range count {
		if position+24+instanceEntries > len(data) {
			return out, issues, fmt.Errorf("placeable %d runs past the chunk", n)
		}
		size := int(binary.LittleEndian.Uint32(data[position+20:]))
		if size < 24 {
			return out, issues, fmt.Errorf("placeable %d has size %d", n, size)
		}
		body := position + 24
		definition := binary.LittleEndian.Uint64(data[body:])
		if data[position+19] != placeableEntity || definition>>56 != entityDefinitionType {
			position += size
			continue
		}
		p := placed{
			index: n, definition: definition, identifier: binary.LittleEndian.Uint64(data[body+8:]),
			client: int(binary.LittleEndian.Uint16(data[body+104:])),
		}
		for i := range 3 {
			p.position[i], p.scale[i] = f32(data, body+24+4*i), f32(data, body+36+4*i)
		}
		for i := range 4 {
			p.rotation[i] = f32(data, body+48+4*i)
		}
		var problem string
		p.graphs, p.schema, problem = statescriptOf(data, body)
		var schemaProblem string
		p.entitySchema, schemaProblem = componentSchemaOf(data, body)
		if schemaProblem != "" {
			issues = append(issues, fmt.Sprintf("placeable %d (definition %016X): %s", n, p.definition, schemaProblem))
		}
		p.instances = instanceBlobs(data, body)
		p.tags, p.teams, p.areaID = targetsOf(data, body)
		if problem != "" {
			issues = append(issues, fmt.Sprintf("placeable %d (definition %016X): %s", n, p.definition, problem))
		}
		copy(p.uuid[:], data[position:])
		out = append(out, p)
		position += size
	}
	return out, resolveReferences(out, issues), nil
}

// What tells an entity in the chunk: the kind in its header's byte +19, and a definition of file type 0x003, whose GUIDs begin with
// the byte 0x04. The C++ server's export checks the same two.
const (
	placeableEntity      = 9
	entityDefinitionType = 0x04
	noOffset             = 0xFFFFFFFF // an offset that leads nowhere
)

// resolveReferences gives each entity reference an override or a schema entry holds the place in the chunk of the placeable whose uuid it carries
// ("m_placeable"). A reference to anything that is no entity of this chunk gets none, and an issue.
func resolveReferences(all []placed, issues []string) []string {
	byUUID := make(map[string]int, len(all))
	for _, p := range all {
		byUUID[hex.EncodeToString(p.uuid[:])] = p.index
	}
	var resolve func(p placed, value Object, owner string)
	resolve = func(p placed, value Object, owner string) {
		switch value["$"] {
		case "STUConfigVarArray":
			items, _ := value["m_configVars"].([]any)
			for _, item := range items {
				child, _ := item.(Object)
				resolve(p, child, owner)
			}
		case "STUConfigVarEntityReference":
			id, _ := value["m_entityRef"].(string)
			if index, ok := byUUID[id]; ok {
				value["m_placeable"] = index
			} else {
				issues = append(issues, fmt.Sprintf("placeable %d (definition %016X): a reference of %s names a placeable that is no entity of the chunk", p.index, p.definition, owner))
			}
		}
	}
	resolveEntries := func(p placed, entries []Object, owner string) {
		for _, entry := range entries {
			value, _ := entry["m_value"].(Object)
			resolve(p, value, owner)
		}
	}
	for _, p := range all {
		resolveEntries(p, p.entitySchema, "its component schema")
		for _, g := range p.graphs {
			resolveEntries(p, g.overrides, fmt.Sprintf("graph %016X", g.guid))
		}
		resolveEntries(p, p.schema, "its schema")
	}
	return issues
}

// instanceBlobs are the blobs of the component instance data of the placeable whose body starts at body.
func instanceBlobs(data []byte, body int) [][]byte {
	var out [][]byte
	for k, n := 0, int(binary.LittleEndian.Uint32(data[body+instanceCount:])); k < n; k++ {
		entry := body + instanceEntries + 8*k
		if entry+8 > len(data) {
			break
		}
		blob := entry + int(binary.LittleEndian.Uint32(data[entry+4:]))
		if blob >= 0 && blob+12 <= len(data) && string(data[blob:blob+4]) == "DUTS" {
			out = append(out, data[blob:])
		}
	}
	return out
}

// statescriptOf is the graphs of the statescript component instance data of the placeable whose body starts at body, and the
// entries of its schema (m_initialGlobalValues, the embedded STUStatescriptSchema at +40: its m_entries at +8), the entity variables the
// placeable sets (the client's 0xBEA2D0 writes them after the instance data's graphs' values). A layout that does not read as
// expected gives what was read before and the reason; a read past the data does the same.
func statescriptOf(data []byte, body int) (graphs []placedGraph, schema []Object, problem string) {
	defer func() {
		if recover() != nil {
			problem = "its statescript instance data runs past the chunk"
		}
	}()
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(data[at:]) }
	u64 := func(at int) uint64 { return binary.LittleEndian.Uint64(data[at:]) }
	// entries are the schema entries of a list (the blob offset of its {count, offset} pair): each element the blob offset of an
	// STUStatescriptSchemaEntry, its identifier at +16 and its config var's blob offset at +24
	entries := func(blob int, listed uint64, owner string) (out []Object) {
		list := blob + int(listed)
		count, firstItem := int(u64(list)), int(u64(list+8))
		for i := 0; i < count; i++ {
			entry := blob + int(u64(blob+firstItem+8*i))
			if u32(entry) != schemaEntry {
				problem = fmt.Sprintf("an entry of %s is class %08X, not a schema entry", owner, u32(entry))
				continue
			}
			if at := u64(entry + 24); at == 0 || at == noOffset {
				continue // an entry with no value sets nothing: the variable stays as the definition has it
			}
			value, ok := configVar(data, blob, blob+int(u64(entry+24)))
			if !ok {
				problem = fmt.Sprintf("an entry of %s holds a config var of class %08X", owner, u32(blob+int(u64(entry+24))))
				continue
			}
			out = append(out, Object{"$": "STUStatescriptSchemaEntry", "m_decl": guidText(u64(entry + 16)), "m_value": value})
		}
		return out
	}
	for k, n := 0, int(u32(body+instanceCount)); k < n; k++ {
		entry := body + instanceEntries + 8*k
		blob := entry + int(u32(entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(blob+8))
		if u32(inst) != statescriptInstance {
			continue
		}
		for _, field := range []int{8, 24} {
			pair := u64(inst + field)
			if pair == 0 {
				continue
			}
			list := blob + int(pair)
			count, first := int(u64(list)), blob+int(u64(list+8))
			for i := 0; i < count; i++ {
				item := first + 40*i
				graph := placedGraph{guid: u64(item + 8)}
				if listed := u64(item + 16); listed != 0 {
					graph.overrides = entries(blob, listed, fmt.Sprintf("graph %016X", graph.guid))
				}
				graphs = append(graphs, graph)
			}
		}
		if at := u64(inst + 40); at != 0 && at != noOffset {
			s := blob + int(at)
			if u32(s) != statescriptSchema {
				problem = fmt.Sprintf("its schema is class %08X, not STUStatescriptSchema", u32(s))
			} else if listed := u64(s + 8); listed != 0 {
				schema = append(schema, entries(blob, listed, "its schema")...)
			}
		}
	}
	return graphs, schema, problem
}

// targetsOf are the target tags, the spawn teams and the area's uuid that the instance data of the placeable whose body starts at body
// gives it. The area (zero for none; areas.go) is read also when the list of tags is empty. A list's pair at offset 0 is an empty
// list: read all the same, it would be the blob's own header. A read past the data gives no tags and no teams.
//
// MEASURED: the 1.74 chunks give the tags and teams of the C++ server's export for the spawn points of Numbani and King's Row.
func targetsOf(data []byte, body int) (tags []uint64, teams []int, area [16]byte) {
	defer func() {
		if recover() != nil {
			tags, teams = nil, nil
		}
	}()
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(data[at:]) }
	u64 := func(at int) uint64 { return binary.LittleEndian.Uint64(data[at:]) }
	for k, n := 0, int(u32(body+instanceCount)); k < n; k++ {
		entry := body + instanceEntries + 8*k
		blob := entry + int(u32(entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(blob+8))
		class := u32(inst)
		if class != targetTagsInstance && class != spawnTeamsInstance {
			continue
		}
		if class == targetTagsInstance {
			copy(area[:], data[inst+targetAreaOffset:])
		}
		pair := u64(inst + 8)
		if pair == 0 {
			continue
		}
		list := blob + int(pair)
		count, first := int(u64(list)), blob+int(u64(list+8))
		for i := 0; i < count; i++ {
			if class == targetTagsInstance {
				tags = append(tags, u64(first+16*i+8)) // behind a content key or -1
			} else {
				teams = append(teams, int(u32(first+4*i)))
			}
		}
	}
	return tags, teams, area
}

// configVar reads the STUConfigVar at a position of the data into the generic form; blob is where the blob it is in starts. False for a
// class that is not known.
func configVar(data []byte, blob, at int) (Object, bool) {
	return readConfigVar(data, blob, at, nil)
}

func readConfigVar(data []byte, blob, at int, arrays map[int]bool) (Object, bool) {
	if at < blob || at > len(data)-4 {
		return nil, false
	}
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(data[at:]) }
	u64 := func(at int) uint64 { return binary.LittleEndian.Uint64(data[at:]) }
	switch u32(at) {
	case varBool:
		return Object{"$": "STUConfigVarBool", "m_value": data[at+16] != 0}, true
	case varInt:
		return Object{"$": "STUConfigVarInt", "m_value": int(int32(u32(at + 16)))}, true
	case varFloat:
		return Object{"$": "STUConfigVarFloat", "m_value": float64(math.Float32frombits(u32(at + 16)))}, true
	case varIdentifier:
		return Object{"$": "STUConfigVarIdentifier", "m_identifier": guidText(u64(at + 40))}, true
	case varTeam:
		return Object{"$": "STUConfigVarTeam", "m_teamIdx": int(int32(u32(at + 16)))}, true
	case varEntity:
		return Object{"$": "STUConfigVarEntityReference", "m_entityRef": hex.EncodeToString(data[at+16 : at+32])}, true
	case stuname.STUConfigVarArrayHash:
		if arrays[at] || at > len(data)-24 {
			return nil, false
		}
		if arrays == nil {
			arrays = map[int]bool{}
		}
		arrays[at] = true
		defer delete(arrays, at)
		items, ok := configArray(data, blob, at, arrays)
		if !ok {
			return nil, false
		}
		return Object{"$": "STUConfigVarArray", "m_configVars": items}, true
	case varText:
		text := Object{"$": "STUConfigVarString", "m_value": nil}
		if offset := u64(at + 16); offset != 0 && offset != noOffset {
			info := blob + int(offset)
			size, first := int(u32(info)), blob+int(u64(info+8))
			text["m_value"] = string(data[first : first+size])
		}
		return text, true
	}
	if literal, ok := gatedLiterals[u32(at)]; ok {
		return Object{"$": literal.class, literal.field: guidText(u64(at + 40)), "m_resourceKey": guidText(u64(at + 24))}, true
	}
	return nil, false
}

// configArray reads m_configVars at +0x10 (STUConfigVarArray's registered field). Its DUTS list contains offsets to
// embedded config vars, in order. Storm Rising's graph 0x1AD8 receives two placeable references in this field.
func configArray(data []byte, blob, at int, arrays map[int]bool) ([]any, bool) {
	u64 := func(at int) uint64 { return binary.LittleEndian.Uint64(data[at:]) }
	pair := u64(at + 16)
	if pair == 0 {
		return nil, true
	}
	size := uint64(len(data) - blob)
	if pair > size || size-pair < 16 {
		return nil, false
	}
	count, first := u64(blob+int(pair)), u64(blob+int(pair)+8)
	if first > size || count > (size-first)/8 {
		return nil, false
	}
	items := make([]any, int(count))
	for i := range items {
		offset := u64(blob + int(first) + 8*i)
		if offset == 0 || offset == noOffset {
			continue
		}
		if offset > size-4 {
			return nil, false
		}
		item, ok := readConfigVar(data, blob, blob+int(offset), arrays)
		if !ok {
			return nil, false
		}
		items[i] = item
	}
	return items, true
}

// frame is what the maps, points and statics sections all say of a placeable: its place in the chunk, definition, identifier and frame,
// and the boxes of its area when it has any.
func (p placed) frame() Object {
	o := Object{
		"index": p.index, "definition": guidText(p.definition), "identifier": guidText(p.identifier),
		"position": floatList(p.position[:]), "rotation": floatList(p.rotation[:]), "scale": floatList(p.scale[:]),
	}
	if len(p.area) > 0 {
		o["area"] = areaRecord(p.area)
	}
	return o
}

// floatList is a vector as the data writes it.
func floatList(values []float32) []any {
	out := make([]any, len(values))
	for i, f := range values {
		out[i] = float32Value(f)
	}
	return out
}

// point is the points section's form of a placeable: its frame, its tags and its spawn teams.
func (p placed) point() Object {
	teams := make([]any, len(p.teams))
	for i, team := range p.teams {
		teams[i] = team
	}
	o := p.frame()
	o["tags"], o["teams"] = identifiers(p.tags), teams
	return o
}

// still is the placeable as the statics section holds it: its frame and the entity variables it sets (left out for none). A marker's
// name another placeable: the post 0x0DF5 sends its Bastion to (0x24B4).
func (p placed) still() Object {
	o := p.frame()
	if len(p.entitySchema) > 0 {
		o["entity_schema"] = p.entitySchema
	}
	return o
}

// record is the maps section's form of a placeable: its frame and "graphs", a list of {graph, m_overrides}
// in the form of an entity definition's, with the overrides the map sets, and "schema", the entries of its instance data's
// schema (the entity variables it sets; left out for none).
func (p placed) record() Object {
	graphs := []any{}
	for _, g := range p.graphs {
		overrides := make([]any, len(g.overrides))
		for i, entry := range g.overrides {
			overrides[i] = entry
		}
		graphs = append(graphs, Object{"graph": int(g.guid & guidIndexMask), "m_overrides": overrides})
	}
	o := p.frame()
	o["graphs"] = graphs
	if len(p.schema) > 0 {
		schema := []any{}
		for _, e := range p.schema {
			schema = append(schema, e)
		}
		o["schema"] = schema
	}
	if len(p.entitySchema) > 0 {
		o["entity_schema"] = p.entitySchema
	}
	return o
}
