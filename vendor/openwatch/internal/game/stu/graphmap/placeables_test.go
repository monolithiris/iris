// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// Catches: the override classes of Rialto's line-up actors and staged camera left out of the graph data (live, November 2026: no actors,
// the camera at the rig's origin). The GUID is at +40, as a gated literal's.
func TestAnOverrideOfAHeroThemeDefinitionOrClipIsRead(t *testing.T) {
	const guid = guidname.HeroCassidy
	for class, want := range map[uint32][2]string{
		stuname.STUConfigVarHeroHash:                             {"STUConfigVarHero", "m_hero"},
		stuname.STUConfigVarSkinThemeHash:                        {"STUConfigVarSkinTheme", "m_skinTheme"},
		stuname.STUConfigVarEntityDefinitionNoDependencyHackHash: {stuname.STUConfigVarEntityDefinitionNoDependencyHack, "m_entityDef"},
		stuname.STUConfigVarAnimationHash:                        {"STUConfigVarAnimation", "m_animation"},
	} {
		data := make([]byte, 48)
		binary.LittleEndian.PutUint32(data, class)
		binary.LittleEndian.PutUint64(data[40:], guid)
		o, ok := configVar(data, 0, 0)
		if !ok || o["$"] != want[0] || o[want[1]] != guidText(guid) {
			t.Errorf("class %08X reads %v, %v", class, o, ok)
		}
	}
}

// Catches: Storm Rising's loader (Havana 0xAFE, placeable 1750) losing the mission record it sets on its graph's schema (#17995,
// STUConfigVarAIMission), which 0x19A3 takes with the loader's message 0xC50: with it left out the mode played no mission.
func TestAnAIMissionOverrideIsRead(t *testing.T) {
	const mission = 0x0308000000000001
	data := make([]byte, 48)
	binary.LittleEndian.PutUint32(data, configVarAIMissionHash)
	binary.LittleEndian.PutUint64(data[40:], mission)
	o, ok := configVar(data, 0, 0)
	if !ok || o["$"] != "STUConfigVarAIMission" || o["m_mission"] != guidText(mission) {
		t.Errorf("the mission literal reads %v, %v", o, ok)
	}
}

func TestAPlacedArrayOverrideResolvesReferencesInsideItsSources(t *testing.T) {
	blob := make([]byte, 200)
	put32 := func(at int, v uint32) { binary.LittleEndian.PutUint32(blob[at:], v) }
	put64 := func(at int, v uint64) { binary.LittleEndian.PutUint64(blob[at:], v) }
	// The array field at +0x10 points to a count/offset pair. Each list element is an offset to an embedded config var.
	put32(16, stuname.STUConfigVarArrayHash)
	put64(32, 48)
	put64(48, 2)
	put64(56, 64)
	put64(64, 80)
	put64(72, 112)
	put32(80, varInt)
	put32(96, 12)
	put32(112, stuname.STUConfigVarArrayHash)
	put64(128, 144)
	put64(144, 1)
	put64(152, 160)
	put64(160, 168)
	put32(168, varEntity)
	blob[184] = 0xAB

	value, ok := configVar(blob, 0, 16)
	if !ok {
		t.Fatal("the array config var was not decoded")
	}
	placedObjects := []placed{
		{graphs: []placedGraph{{overrides: []Object{{"m_value": value}}}}},
		{index: 77, uuid: [16]byte{0xAB}},
	}
	if issues := resolveReferences(placedObjects, nil); len(issues) != 0 {
		t.Fatal(issues)
	}
	items := data.Lst(value["m_configVars"])
	if len(items) != 2 || data.Obj(items[0])["m_value"] != 12 {
		t.Fatalf("decoded sources = %#v, want int 12 then a nested list", items)
	}
	nested := data.Lst(data.Obj(items[1])["m_configVars"])
	if len(nested) != 1 || data.Obj(nested[0])["m_placeable"] != 77 {
		t.Fatalf("decoded nested list = %#v, want a reference to placeable 77", nested)
	}
}
