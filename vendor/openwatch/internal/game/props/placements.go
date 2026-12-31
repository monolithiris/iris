// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"fmt"
)

// Placeable is one placeable of a map's ENTITY chunk.
type Placeable struct {
	// Index is its place in the chunk. The index the client and the server name it by is this plus the map's first entity
	// (the install has it: graph.Store.FirstEntity).
	Index                  int
	Definition, Identifier uint64
	Translation, Scale     Vec
	Rotation               Quat
	// ClientID is the id the client makes it by; 0 for a placeable the server creates.
	ClientID uint16
	// BitFirst and BitCount are its slot in the map's breakable field (one bit a zone; BitCount 0: none).
	BitFirst uint16
	BitCount uint32
	// Statescript are the variables the placeable sets on its graphs (statescript.go).
	Statescript []GraphOverrides
	// Tags are the target tags it carries.
	Tags []uint64
	// Damage is the placeable's damage area (a kill volume); nil for none.
	Damage *DamageArea
	// Look is the look its model component's instance data puts over the definition's; 0 for none (looks.go).
	Look uint64
	// UUID names the placeable to the others (a waypoint's next and previous, a mover's start).
	UUID UUID
	// Waypoint, Follower and Payload are the movement data of the placeable's instance data (routes.go); nil when it has none.
	Waypoint       *Waypoint
	Follower       *Follower
	Payload        *Payload
	VehicleSpawner *VehicleSpawner
}

// Placement is an entity placeable the client makes itself.
type Placement struct {
	Definition, Identifier uint64
	Translation, Scale     Vec
	Rotation               Quat
}

// EntityChunk is every placeable of a map's ENTITY chunk, in chunk order. A placeable: 24 bytes {uuid, u16 flags, u8, u8
// type, u32 size}, then its body {u64 definition, u64 identifier 1, u64 identifier 2, f32 translation[3], scale[3],
// rotation xyzw, ..., u16 client id at +104}.
func EntityChunk(data []byte) (out []Placeable, err error) {
	defer catch(&err)
	count, offset := int(u32(data, 0)), int(u32(data, 8))
	position := offset
	for n := 0; n < count; n++ {
		if position+24+112 > len(data) {
			break
		}
		size := int(u32(data, position+20))
		body := position + 24
		out = append(out, Placeable{
			Index: n, Definition: binary.LittleEndian.Uint64(data[body:]), Identifier: binary.LittleEndian.Uint64(data[body+8:]),
			Translation: Vec{f32at(data, body+24), f32at(data, body+28), f32at(data, body+32)},
			Scale:       Vec{f32at(data, body+36), f32at(data, body+40), f32at(data, body+44)},
			Rotation:    Quat{f32at(data, body+48), f32at(data, body+52), f32at(data, body+56), f32at(data, body+60)},
			ClientID:    binary.LittleEndian.Uint16(data[body+104:]),
			BitFirst:    binary.LittleEndian.Uint16(data[body+106:]),
			BitCount:    binary.LittleEndian.Uint32(data[body+108:]),
			Statescript: statescriptOf(data, body), Tags: tagsOf(data, body), Look: lookOf(data, body),
			UUID: UUID(data[position : position+16]),
		})
		out[len(out)-1].Damage = damageAreaOf(data, body)
		routesOf(data, body, &out[len(out)-1])
		if size == 0 {
			break
		}
		position += size
	}
	return out, nil
}

// Placements are the ENTITY chunk's placeables that the client makes itself.
func Placements(data []byte) ([]Placement, error) {
	all, err := EntityChunk(data)
	var out []Placement
	for _, p := range all {
		if p.ClientID != 0 {
			out = append(out, Placement{p.Definition, p.Identifier, p.Translation, p.Scale, p.Rotation})
		}
	}
	return out, err
}

// Placed is a placement of a model: the model's index in the map's list, the identifier the game mode must list
// (0: none) and the placeable's frame.
type Placed struct {
	Model              int
	Identifier         uint64
	Translation, Scale Vec
	Rotation           Quat
}

// MapShapes are a map's props: each model's shapes, and the placements in placeable order. read gives a file's
// bytes by its keys. A model is listed once for each visibility mask its placements show (d.Looks, looks.go): a placement
// whose look leaves a set out has no shapes of that set's parts.
func (d *Data) MapShapes(mapGUID uint64, read func(FileKey) ([]byte, error), skip map[int]bool) (models [][]Shape, placed []Placed, err error) {
	entry, ok := d.Maps[fmt.Sprintf("0x%016X", mapGUID)]
	if !ok {
		return nil, nil, nil
	}
	data, err := read(entry)
	if err != nil {
		return nil, nil, err
	}
	all, err := EntityChunk(data)
	if err != nil {
		return nil, nil, err
	}
	type shown struct {
		model string
		mask  uint64
	}
	files := map[string][]byte{}
	index := map[shown]int{}
	for _, p := range all {
		if p.ClientID == 0 || skip[p.Index] {
			continue // the server's own, or one the match stands up itself (a prop that breaks)
		}
		model, ok := d.Defs[fmt.Sprintf("0x%016X", p.Definition)]
		if !ok {
			continue
		}
		file, ok := files[model]
		if !ok {
			key, ok := d.Models[model]
			if !ok {
				return nil, nil, fmt.Errorf("%w: model %s has no keys", ErrProps, model)
			}
			if file, err = read(key); err != nil {
				return nil, nil, err
			}
			files[model] = file
		}
		mask, err := d.visibleMask(p.Definition, p.Look, file)
		if err != nil {
			return nil, nil, err
		}
		at, seen := index[shown{model, mask}]
		if !seen {
			// the shapes that stop the movers and the shots: a static prop's hull stops the weapons' traces, the projectiles and
			// the hook too (the Practice Range's prop at x 48.4, z 33 to 34, hull masks 0x17C1 and 0x640), the movers' queries
			// filtering by category as before; after commit 2eb49aad
			shapes, err := ModelShapesVisible(file, Mover|Shots, mask)
			if err != nil {
				return nil, nil, err
			}
			at = len(models)
			index[shown{model, mask}] = at
			models = append(models, shapes)
		}
		if len(models[at]) > 0 {
			placed = append(placed, Placed{at, p.Identifier, p.Translation, p.Scale, p.Rotation})
		}
	}
	return models, placed, nil
}
