// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"testing"

	"openwatch/internal/game/script/data"
)

// Catches: a reference that names an area of the map and no entity left with no place (Busan's setup guards 0xC5A, whose spawn rooms were
// none, so that they ordered every body back every 1.5 s of the setup).
func TestAReferenceToAnAreaIsGivenItsVolume(t *testing.T) {
	reference := func(uuid string) data.Object {
		return data.Object{"$": "STUConfigVarEntityReference", "m_entityRef": uuid}
	}
	room, entity, unknown := reference("b"), reference("a"), reference("c")
	entity["m_placeable"] = 7 // one that names an entity keeps its place
	areas := []MapArea{{UUID: "a", Shapes: []Box{{Radius: 1}}}, {UUID: "b", Shapes: []Box{{Radius: 2}}}}
	volumes := map[int][]Box{}
	refs := areaRefs{of: func() []MapArea { return areas }, keep: func(index int, area []Box) { volumes[index] = area }}
	refs.resolve(data.List{data.Object{"m_value": room}, data.Object{"m_value": entity}, data.Object{"m_value": unknown}})
	index, _ := room["m_placeable"].(int)
	if got := volumes[index]; len(volumes) != 1 || len(got) != 1 || got[0].Radius != 2 {
		t.Errorf("the room is placeable %d, the volumes %v, want its area alone", index, volumes)
	}
	if entity["m_placeable"] != 7 {
		t.Errorf("the entity's place became %v", entity["m_placeable"])
	}
	if _, placed := unknown["m_placeable"]; placed {
		t.Error("a reference that names nothing was given a place")
	}
}
