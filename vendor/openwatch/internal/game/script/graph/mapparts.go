// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"encoding/json"
	"fmt"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/jsonx"
	"openwatch/internal/settle"
)

// mapPart is one map's placeables, tagged points and the clients' points, with the volumes they name.
type mapPart struct {
	placed       []Placed
	points       []Point
	clientPoints []Point
	areas        map[int][]Box // by place in the entity chunk
}

// mapParts are the maps' parts as their JSON, each packed (packRecords) until its map is first asked for (part).
type mapParts struct {
	texts   map[int][]byte                 // the members' JSON, by the member's number
	members map[uint64][3][]int            // by map: the numbers of its members of the placeables, the points and the clients' points, in the file's order
	areasOf func(mapGUID uint64) []MapArea // the map's area chunk (Store.MapAreas), whose areas an override may name (areaRefs)

	mu   sync.Mutex
	made map[uint64]*mapPart
}

// newMapParts keeps the placeables, points and clients' points members for their maps; a member that is no JSON fails it, as
// decoding them all did.
func newMapParts(placed, points, clients jsonx.Object) (*mapParts, error) {
	p := &mapParts{texts: map[int][]byte{}, members: map[uint64][3][]int{}, made: map[uint64]*mapPart{}}
	for section, members := range [3]jsonx.Object{placed, points, clients} {
		for _, member := range members {
			if !json.Valid(member.Value) {
				var list data.List
				return nil, data.Decode(member.Value, &list)
			}
			guid := data.GUID(member.Key)
			n := len(p.texts)
			p.texts[n] = member.Value
			m := p.members[guid]
			m[section] = append(m[section], n)
			p.members[guid] = m
		}
	}
	if err := packRecords(p.texts); err != nil {
		return nil, err
	}
	return p, nil
}

// maps are the maps the parts name, in no order.
func (p *mapParts) maps() []uint64 {
	out := make([]uint64, 0, len(p.members))
	for g := range p.members {
		out = append(out, g)
	}
	return out
}

// part is a map's part, decoded the first time it is asked for: the placeables first, then the points, then the clients'
// points, each list in the file's order, and a volume named by more than one is the last one's (as Parse read them).
func (p *mapParts) part(mapGUID uint64) *mapPart {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m, ok := p.made[mapGUID]; ok {
		return m
	}
	m := &mapPart{}
	keep := func(index int, area []Box) {
		if len(area) == 0 {
			return
		}
		if m.areas == nil {
			m.areas = map[int][]Box{}
		}
		m.areas[index] = area
	}
	refs := areaRefs{of: func() []MapArea { return p.areasOf(mapGUID) }, keep: keep}
	numbers := p.members[mapGUID]
	for section, list := range numbers {
		for _, n := range list {
			text, err := unpackRecord(p.texts[n])
			var items data.List
			if err == nil {
				err = data.Decode(text, &items)
			}
			if err != nil {
				panic(fmt.Sprintf("graph: the parts of map %016X do not decode after Parse read them: %v", mapGUID, err))
			}
			for _, item := range items {
				record := data.Obj(item)
				if section > 0 {
					pt := pointOf(record)
					keep(pt.Index, pt.Area)
					if section == 1 {
						m.points = append(m.points, pt)
					} else {
						m.clientPoints = append(m.clientPoints, pt)
					}
					continue
				}
				pl := Placed{Index: data.Int(record["index"]), Definition: data.GUID(record["definition"]), Identifier: data.GUID(record["identifier"])}
				pl.EntitySchema = data.Lst(record["entity_schema"])
				pl.Position, pl.Rotation, pl.Scale = frameOf(record)
				pl.Area = boxesOf(record["area"])
				keep(pl.Index, pl.Area)
				for _, graph := range data.Lst(record["graphs"]) {
					o := data.Obj(graph)
					overrides := data.Lst(o["m_overrides"])
					refs.resolve(overrides)
					pl.Graphs = append(pl.Graphs, BodyGraph{Graph: data.Int(o["graph"]), Overrides: overrides})
				}
				pl.Schema = data.Lst(record["schema"])
				m.placed = append(m.placed, pl)
			}
			delete(p.texts, n) // not needed again
		}
	}
	m = settle.Data(m)
	p.made[mapGUID] = m
	return m
}

// firstAreaIndex is the place in the entity chunk an area named by an entity reference is given: the area chunk's place after it,
// past every placeable of a map (the largest has some thousands).
const firstAreaIndex = 1 << 20

// areaRefs gives the entity references of a map's overrides that name an area of its area chunk, and no entity, a place too
// ("m_placeable", as graphmap's resolveReferences gives one that names an entity) and the area as its volume. Busan's setup guards
// 0xC5A name their teams' three spawn rooms so (#8043 to #8045), where the other Control maps' name an entity 0x1806 whose target
// tag names the area: with no place the rooms were none, every body stood outside them, and the guard ordered everyone back every
// 1.5 s of the setup. INFERRED that the client's lookup by uuid finds an area as it finds an entity: an area is a placeable too
// (kind 8, MapCounts), and the rooms so found are where the teams' spawn points are.
type areaRefs struct {
	of      func() []MapArea
	keep    func(index int, area []Box)
	indexes map[string]int // by uuid, made at the first reference with no place
}

func (r *areaRefs) resolve(overrides data.List) {
	for _, entry := range overrides {
		value := data.Obj(data.Obj(entry)["m_value"])
		if value["$"] != "STUConfigVarEntityReference" {
			continue
		}
		if _, known := value["m_placeable"]; known {
			continue
		}
		areas := r.of()
		if r.indexes == nil {
			r.indexes = map[string]int{}
			for i, a := range areas {
				r.indexes[a.UUID] = firstAreaIndex + i
			}
		}
		if index, ok := r.indexes[data.Str(value["m_entityRef"])]; ok {
			value["m_placeable"] = index
			r.keep(index, areas[index-firstAreaIndex].Shapes)
		}
	}
}
