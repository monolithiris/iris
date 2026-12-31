// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"openwatch/internal/casc"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// aiDefinitionField is STUEntityDefinition.m_aiController: a hero body's AI definition asset.
// Its graphs are built from AI bot behaviour/delay nodes: they run only on an AI-driven hero (dummy bot, Play
// vs AI), never on a player's hero, so the human sweep cannot begin them.
const aiDefinitionField = stuname.M_aiControllerHash

// aiDefinitions are the AI definitions an asset names (the field on any of its instances).
func aiDefinitions(d *stu.Doc) []uint64 {
	var out []uint64
	for _, inst := range d.Instances {
		if inst == nil {
			continue
		}
		if r, ok := inst.Fields[aiDefinitionField].(stu.AssetRef); ok && r.GUID != 0 {
			out = append(out, r.GUID)
		}
	}
	return out
}

// walkHero lists the 01B graph indexes reachable from root over refs whose asset type is in walkTypes; walls (other heroes'
// roots) are not entered. With skipAI an entity definition's AI definition is a wall too (bot-only logic); the AI
// definitions met are returned so the caller can report them. parents (if not nil) collects, per 01B graph met, the
// walked assets that name it (the client-only rule's launchers).
func walkHero(root uint64, walls map[uint64]bool, decode func(uint64) *stu.Doc, refs func(*stu.Doc) []uint64,
	skipAI bool, parents map[uint64][]uint64) (graphs map[int]bool, ai []uint64) {
	graphs = map[int]bool{}
	seen := map[uint64]bool{}
	for g := range walls {
		if g != root {
			seen[g] = true
		}
	}
	queue := []uint64{root}
	for len(queue) > 0 {
		g := queue[0]
		queue = queue[1:]
		if seen[g] {
			continue
		}
		seen[g] = true
		if casc.AssetType(g) == 0x01B {
			graphs[int(g&0xFFFFFFFF)] = true
		}
		d := decode(g)
		if d == nil {
			continue
		}
		if skipAI {
			for _, a := range aiDefinitions(d) {
				if !seen[a] {
					seen[a] = true
					ai = append(ai, a)
				}
			}
		}
		for _, ref := range refs(d) {
			if !walkTypes[uint64(casc.AssetType(ref))] || walls[ref] && ref != root {
				continue
			}
			if parents != nil && casc.AssetType(ref) == 0x01B && ref != g {
				parents[ref] = append(parents[ref], g)
			}
			if !seen[ref] {
				queue = append(queue, ref)
			}
		}
	}
	return graphs, ai
}
