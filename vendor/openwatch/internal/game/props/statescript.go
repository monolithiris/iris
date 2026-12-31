// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/game/stu/stuname"
)

// The statescript component's instance data of a placeable (STUStatescriptComponentInstanceData, class 0x75526BC2): graphs
// with the variables the placeable sets for them, over the definition's own. Two lists of STUStatescriptGraphWithOverrides
// (40 bytes each: the graph's GUID at +8, at +16 the blob offset of {count, offset} of the offsets of its overrides); an
// override is an STUStatescriptSchemaEntry (class 0x5866C45E: the variable's identifier GUID at +16, at +24 the blob offset
// of its value, an STUConfigVar). The layout is the one extract_ai_spawners read for the training bots' spawners.
const (
	statescriptInstance = stuname.STUStatescriptComponentInstanceDataHash
	targetTagInstance   = stuname.STUTargetTagInstanceDataHash // STUTargetTagInstanceData: the placeable's target tags
	schemaEntry         = stuname.STUStatescriptSchemaEntryHash

	varBool       = stuname.STUConfigVarBoolHash
	varInt        = stuname.STUConfigVarIntHash
	varFloat      = stuname.STUConfigVarFloatHash
	varIdentifier = stuname.STUConfigVarIdentifierHash
	varVec3       = stuname.STUConfigVarVec3Hash
	varTeam       = stuname.STUConfigVarTeamHash // STUConfigVarTeam, a TeamIndex constant (m_teamIdx at +16): -1 none, 0 blue, 1 red
	varList       = stuname.STUConfigVarArrayHash
	varTagRef     = stuname.STUConfigVarTargetTagHash // a target tag by reference: its GUID where an identifier has it (+40)
	varAssetRef   = stuname.STUConfigVarEffectHash    // an asset (a definition, a model) by reference: the same layout
	// Typed asset references, the GUID at +40 as varAssetRef's (read off Rialto's line-up actors, 0x1465: a hero 075, a skin
	// theme 0A5, an entity definition 003, an animation 006).
	varHero      = stuname.STUConfigVarHeroHash                             // STUConfigVarHero.m_hero
	varSkinTheme = stuname.STUConfigVarSkinThemeHash                        // STUConfigVarSkinTheme.m_skinTheme
	varEntityDef = stuname.STUConfigVarEntityDefinitionNoDependencyHackHash // STUConfigVarEntityDefinitionNoDependencyHack.m_entityDef
	varAnimation = stuname.STUConfigVarAnimationHash                        // STUConfigVarAnimation.m_animation
)

// Override is a variable a placeable sets: its identifier (the GUID of the 01C variable: the low 16 bits are the id the
// graphs use) and its value: a bool, an int32 (a team index too), a float32, an identifier GUID (uint64), a [3]float32, a []any, or a string
// for a class this does not read.
type Override struct {
	Name  uint64
	Value any
}

// GraphOverrides are the variables a placeable sets on one of its graphs.
type GraphOverrides struct {
	Graph uint64
	Vars  []Override
}

func u64at(b []byte, at int) uint64 { return binary.LittleEndian.Uint64(b[at:]) }

// statescriptOf returns the statescript graphs of the placeable whose body starts at body, or nil when it has none. A placeable
// whose instance data does not read as one (a layout this does not know) has none: the rest of the chunk reads on.
func statescriptOf(data []byte, body int) (out []GraphOverrides) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	for k, n := 0, int(u32(data, body+64)); k < n; k++ {
		entry := body + 112 + 8*k
		blob := entry + int(u32(data, entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(data, blob+8))
		if u32(data, inst) != statescriptInstance {
			continue
		}
		for _, field := range []int{8, 24} {
			pair := u64at(data, inst+field)
			if pair == 0 {
				continue
			}
			total, first := int(u64at(data, blob+int(pair))), int(u64at(data, blob+int(pair)+8))
			for n := 0; n < total; n++ {
				at := blob + first + 40*n
				g := GraphOverrides{Graph: u64at(data, at+8)}
				if listed := u64at(data, at+16); listed != 0 {
					for _, item := range offsetList(data, blob, blob+int(listed)) {
						override := blob + item
						if u32(data, override) != schemaEntry {
							continue
						}
						g.Vars = append(g.Vars, Override{Name: u64at(data, override+16), Value: configValue(data, blob, blob+int(u64at(data, override+24)))})
					}
				}
				out = append(out, g)
			}
		}
	}
	return out
}

// offsetList is the blob offsets an inline array's {u64 count, u64 offset} at `at` lists.
func offsetList(data []byte, blob, at int) []int {
	total, first := int(u64at(data, at)), int(u64at(data, at+8))
	out := make([]int, total)
	for n := range out {
		out[n] = int(u64at(data, blob+first+8*n))
	}
	return out
}

func configValue(data []byte, blob, at int) any {
	switch kind := u32(data, at); kind {
	case varBool:
		return data[at+16] != 0
	case varInt, varTeam:
		return int32(u32(data, at+16))
	case varFloat:
		return math.Float32frombits(u32(data, at+16))
	case varIdentifier, varTagRef, varAssetRef, varHero, varSkinTheme, varEntityDef, varAnimation:
		return u64at(data, at+40)
	case varVec3:
		return [3]float32{f32at(data, at+16), f32at(data, at+20), f32at(data, at+24)}
	case varList:
		var out []any
		for _, item := range offsetList(data, blob, blob+int(u64at(data, at+16))) {
			out = append(out, configValue(data, blob, blob+item))
		}
		return out
	default:
		return fmt.Sprintf("class 0x%08X", kind)
	}
}

// tagsOf returns the target tags of the placeable whose body starts at body (STUTargetTagInstanceData: an inline array of
// asset references at +8, 16 bytes each, the tag's GUID in the second half), or nil when it has none. The modes find objects by
// them: a spawn room, the walls and doors of a team's spawn.
func tagsOf(data []byte, body int) (out []uint64) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	for k, n := 0, int(u32(data, body+64)); k < n; k++ {
		entry := body + 112 + 8*k
		blob := entry + int(u32(data, entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(data, blob+8))
		if u32(data, inst) != targetTagInstance {
			continue
		}
		pair := u64at(data, inst+8)
		if pair == 0 {
			continue
		}
		total, first := int(u64at(data, blob+int(pair))), int(u64at(data, blob+int(pair)+8))
		for n := 0; n < total; n++ {
			out = append(out, u64at(data, blob+first+16*n+8))
		}
	}
	return out
}

// DamageArea is the damage area component of a kill volume (STUECDamageAreaInstanceData, class 0x6E7ED1C2): the area it covers (chunk
// 0x0A), the amount and two flag bytes (the meaning is a HYPOTHESIS; docs/MAP-OBJECTS.md, "Kill volumes").
type DamageArea struct {
	Area   UUID
	Amount float32
	Flags  [2]byte
}

const damageAreaInstance = stuname.STUECDamageAreaInstanceDataHash

// damageAreaOf reads the damage area instance of the placeable whose body starts at body; nil when it has none.
func damageAreaOf(data []byte, body int) (out *DamageArea) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	for k, n := 0, int(u32(data, body+64)); k < n; k++ {
		entry := body + 112 + 8*k
		blob := entry + int(u32(data, entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(data, blob+8))
		if u32(data, inst) != damageAreaInstance || inst+48 > len(data) {
			continue
		}
		out = &DamageArea{}
		copy(out.Area[:], data[inst+8:inst+24])
		out.Amount = f32at(data, inst+24)
		out.Flags = [2]byte{data[inst+28], data[inst+29]}
		return out
	}
	return nil
}
