// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/script/runtime"
)

// The match's bodies as the graphs' filters see them: the entity of a hero's body carries the player flag and its team's flag
// (0x800000 shifted left by the team) and the hero target tag.

// bodyFlags are the filter flags of a body of a team.
func bodyFlagsOf(team int) uint32 { return runtime.PlayerFlag | speakerFlag | 0x800000<<uint(team) }

// bodyFlags are the filter flags of the player's body: its team's, and the player kind bit of its component-26 word
// (kindBits, PlayerKind), so that a flag-only search for the players' bodies (Lockdown's 0xF4A n457: accept 0x40000) finds the
// bodies the client's own search does. A training bot keeps bodyFlagsOf alone: no player entity possesses it (PlayerKind).
func (p *Player) bodyFlags() uint32 { return bodyFlagsOf(p.team) | uint32(p.kindBits()&PlayerKind) }

// speakerFlag is the filter flag of the entities that speak with a voice set (INFERRED from its two uses in the mission's
// graphs: 0x100B's PA line 0x94F targets the entities that carry it, and only the PA speaker 0x23D8's set 0x1A1 holds that line;
// 0x105C n137 keeps the speaker pool's bodies and the pilot's speaker 0x24BF by it). The bodies carry it, and the map objects that
// run with a voice set (match.voicedOf).
const speakerFlag uint32 = 0x80000

// bodyEntities are the entities of the living bodies of the teams, in entity order, with their flags.
func (m *Match) bodyEntities() (entities []uint32, flags map[uint32]uint32) {
	flags = map[uint32]uint32{}
	for _, p := range m.players {
		if p.gone || !p.hasBody || m.combat.IsDead(p) || (p.team != 0 && p.team != 1) {
			continue
		}
		entities = append(entities, p.body)
		flags[p.body] = p.bodyFlags()
	}
	for _, b := range m.bots {
		if b.Dead || (b.Team != 0 && b.Team != 1) {
			continue
		}
		entities = append(entities, b.Entity)
		flags[b.Entity] = bodyFlagsOf(b.Team)
	}
	if m.deps.Comms != nil {
		for entity, o := range m.byID {
			if _, ok := m.deps.Comms.Bodies[o.Definition]; ok {
				entities = append(entities, entity)
				flags[entity] = speakerFlag
			}
		}
	}
	slices.Sort(entities)
	return entities, flags
}

func (m *Match) withFlags(mask uint32) []uint32 {
	entities, flags := m.bodyEntities()
	var out []uint32
	for _, e := range entities {
		if flags[e]&mask != 0 {
			out = append(out, e)
		}
	}
	return out
}

// flagsOf is bodyEntities' flags of the entity, found without making them: the last body listed with it wins, as in the map.
func (m *Match) flagsOf(entity uint32) uint32 {
	var flags uint32
	for _, p := range m.players {
		if p.body == entity && !p.gone && p.hasBody && !m.combat.IsDead(p) && (p.team == 0 || p.team == 1) {
			flags = p.bodyFlags()
		}
	}
	for _, b := range m.bots {
		if b.Entity == entity && !b.Dead && (b.Team == 0 || b.Team == 1) {
			flags = bodyFlagsOf(b.Team)
		}
	}
	return flags
}

func (f modeFacts) WithFlags(mask uint32) []uint32 { return f.m.withFlags(mask) }
func (f modeFacts) FlagsOf(entity uint32) uint32   { return f.m.flagsOf(entity) }

func (h objectHost) WithFlags(mask uint32) []uint32 { return h.m.withFlags(mask) }
func (h objectHost) FlagsOf(entity uint32) uint32   { return h.m.flagsOf(entity) }
