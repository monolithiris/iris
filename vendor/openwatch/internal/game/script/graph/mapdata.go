// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"strconv"
	"strings"

	"openwatch/internal/game/script/data"
)

// MapPlaceable is a placeable of a map's entity chunk that carries component instance data (graphmap.Result.Placeables): its
// place in the chunk, its own id (UUID, the hex of its 16 bytes, which the teUUID references of the others' data name: a smart
// object's m_connectedEntityRefs, a waypoint's m_nextWaypoint, a target tag's m_area), its definition and identifier, its client id
// (0: a placeable the server makes), its frame and every instance of its data in the order of its entries, each in the generic
// form of the data with its class in "$" (a class the reader does not know by name: its hash in hex, no fields). A client's
// placeable leaves out its STUModelComponentInstanceData, which MapCounts counts.
type MapPlaceable struct {
	Index      int
	UUID       string
	Definition uint64
	Identifier uint64
	Client     int
	Position   [3]float64
	Rotation   [4]float64
	Scale      [3]float64
	Instances  []data.Object
}

// Instance is the placeable's first instance of a class; nil when it has none.
func (p MapPlaceable) Instance(class string) data.Object {
	for _, inst := range p.Instances {
		if inst["$"] == class {
			return inst
		}
	}
	return nil
}

// MapCounts is what the graph data keeps of a map as numbers (graphmap.Result.PlaceableCounts): each chunk's record count by
// the chunk's kind; the placeables of each kind (the byte of a placeable's header) over the chunks that list placeables (7
// lights, 8 areas, 9 entities, 11 effects, 1 to 3 and 15 models, 10 and 12 to 14 the others the client makes a scene component
// for); the instances of the classes kept as counts by class; what the in-place reader left out, by "class: field (type): why";
// and the instance blobs that did not decode.
type MapCounts struct {
	Chunks  map[int]int
	Kinds   map[int]int
	Counted map[string]int
	Unread  map[string]int
	Failed  int
}

// MapArea is an area of a map's area chunk: its uuid (what a target tag's m_area names) and its shapes in world space.
type MapArea struct {
	UUID   string
	Shapes []Box
}

// MapRecord is a map asset's own record (002, a fixed record that is not STU; graphmap.MapRecords): its u32 words, the
// entity definition it holds at +0xF0 (MapEntity's) and the asset at +0x118 (a model on most maps, an entity definition on
// some), 0 for none.
type MapRecord struct {
	Words   []uint32
	Entity  uint64
	Slot118 uint64
}

// Placeables are the placeables of a map's entity chunk that carry component instance data, in chunk order; nil for a map the
// data has none for.
func (s *Store) Placeables(mapGUID uint64) []MapPlaceable { return s.mapPlaced.get(mapGUID) }

// MapCounts is what the data keeps of a map as numbers; false for a map it has none for.
func (s *Store) MapCounts(mapGUID uint64) (MapCounts, bool) {
	c := s.mapCounts.get(mapGUID)
	return c, c.Chunks != nil
}

// MapAreas are the areas of a map's area chunk, in chunk order; nil for a map the data has none for.
func (s *Store) MapAreas(mapGUID uint64) []MapArea { return s.mapAreas.get(mapGUID) }

// MapRecord is a map asset's own record; false for a map the data has none for.
func (s *Store) MapRecord(mapGUID uint64) (MapRecord, bool) {
	r, ok := s.mapRecords[mapGUID]
	return r, ok
}

// aiInstanceClasses are the component instance data classes of the AI's spawning (AIPlaceables): a director's encounter, a smart
// object, a smart object's spawn location, a waypoint of a path, a PvE spawner.
var aiInstanceClasses = []string{"STUECAIEncounterInstanceData", "STUAISmartObjectInstanceData",
	"STUAISmartObjectSpawnLocationInstanceData", "STUWaypointInstanceData", "STUAIPvESpawnComponentInstanceData"}

// AIPlaceables are the placeables of a map, the server's and the clients' own, that carry the instance data of the AI's spawning
// (aiInstanceClasses), in chunk order, with the first instance of each of those classes; nil for a map the data has none for.
func (s *Store) AIPlaceables(mapGUID uint64) []AIPlaceable {
	var out []AIPlaceable
	for _, p := range s.Placeables(mapGUID) {
		ai := AIPlaceable{Index: p.Index, UUID: p.UUID, Definition: p.Definition, Identifier: p.Identifier, Client: p.Client,
			Position: p.Position, Rotation: p.Rotation, Scale: p.Scale, Instances: map[string]data.Object{}}
		for _, class := range aiInstanceClasses {
			if inst := p.Instance(class); inst != nil {
				ai.Instances[class] = inst
			}
		}
		if len(ai.Instances) > 0 {
			out = append(out, ai)
		}
	}
	return out
}

// mapPlaceablesOf reads a map's part of the "placeables" section.
func mapPlaceablesOf(raw []byte) ([]MapPlaceable, error) {
	var list data.List
	if err := data.Decode(raw, &list); err != nil {
		return nil, err
	}
	out := make([]MapPlaceable, 0, len(list))
	for _, item := range list {
		record := data.Obj(item)
		p := MapPlaceable{Index: data.Int(record["index"]), UUID: data.Str(record["uuid"]), Definition: data.GUID(record["definition"]),
			Identifier: data.GUID(record["identifier"]), Client: data.Int(record["client"])}
		p.Position, p.Rotation, p.Scale = frameOf(record)
		for _, inst := range data.Lst(record["instances"]) {
			p.Instances = append(p.Instances, data.Obj(inst))
		}
		out = append(out, p)
	}
	return out, nil
}

// mapCountsOf reads a map's part of the "placeableCounts" section.
func mapCountsOf(raw []byte) (MapCounts, error) {
	var record data.Object
	if err := data.Decode(raw, &record); err != nil {
		return MapCounts{}, err
	}
	c := MapCounts{Chunks: map[int]int{}, Kinds: map[int]int{}, Counted: map[string]int{}, Unread: map[string]int{},
		Failed: data.Int(record["failed"])}
	for k, n := range data.Obj(record["chunks"]) {
		kind, err := strconv.ParseInt(strings.TrimPrefix(k, "0x"), 16, 32)
		if err != nil {
			return MapCounts{}, err
		}
		c.Chunks[int(kind)] = data.Int(n)
	}
	for k, n := range data.Obj(record["kinds"]) {
		kind, err := strconv.Atoi(k)
		if err != nil {
			return MapCounts{}, err
		}
		c.Kinds[kind] = data.Int(n)
	}
	for k, n := range data.Obj(record["countedClasses"]) {
		c.Counted[k] = data.Int(n)
	}
	for k, n := range data.Obj(record["unread"]) {
		c.Unread[k] = data.Int(n)
	}
	return c, nil
}

// mapAreasOf reads a map's part of the "areas" section.
func mapAreasOf(raw []byte) ([]MapArea, error) {
	var list data.List
	if err := data.Decode(raw, &list); err != nil {
		return nil, err
	}
	out := make([]MapArea, 0, len(list))
	for _, item := range list {
		record := data.Obj(item)
		out = append(out, MapArea{UUID: data.Str(record["uuid"]), Shapes: boxesOf(record["shapes"])})
	}
	return out, nil
}

// mapRecordsOf reads the "mapRecords" section, by map GUID.
func mapRecordsOf(raw map[string]data.Object) map[uint64]MapRecord {
	out := make(map[uint64]MapRecord, len(raw))
	for key, record := range raw {
		r := MapRecord{Entity: data.GUID(record["entity"]), Slot118: data.GUID(record["slot118"])}
		for _, w := range data.Lst(record["words"]) {
			r.Words = append(r.Words, uint32(data.Int(w)))
		}
		out[data.GUID(key)] = r
	}
	return out
}
