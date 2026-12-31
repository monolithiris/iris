// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import "openwatch/internal/game/script/data"

// RosterUnit is a unit of an ecology's roster as its hero bundle gives it: STUAIEcology m_roster {m_rosterEntryID,
// m_rosterEntryBundle} -> STUAIHeroBundle (0D7). The PvE spawning reads both on the server alone (neither class has a client
// : graphmap's AI record types), and a payload script's CreateEntity names its unit by the roster id
// (m_aiEcologyRosterEntryID, nodes.Making.RosterEntry).
type RosterUnit struct {
	Bundle uint64 // the STUAIHeroBundle
	Hero   uint64 // m_hero: its record's m_gameplayEntity is the unit's body
	// Controller is m_specificController, the AI controller the unit plays under in place of its body's own (0: the body's
	// m_defaultController).
	Controller uint64
	Skin       uint64 // m_skin (0: none)
	Cost       int    // m_spawnCost
	// BodyScripts are the graphs the unit's body runs besides its definition's: the ecology's m_ecologyWideBodyScripts, then the
	// bundle's m_bodyScripts with their overrides; ControllerScripts the same of m_ecologyWideControllerScripts and
	// m_controllerScripts for its controller.
	BodyScripts, ControllerScripts []BodyGraph
}

// RosterUnit is the unit of an ecology's roster entry; false when the data has no such ecology, entry or bundle, or the bundle
// names no hero. DATA: Retribution's ecology 0x0AB...02 gives roster 0x2DBF the bundle 0x06B...0C (the Trooper, hero 0x1AC, cost
// 100) and every unit the ecology-wide body script 0x11A0; no bundle of the data names scripts, a specific controller or a skin.
func (s *Store) RosterUnit(ecology, roster uint64) (RosterUnit, bool) {
	eco, ok := s.Record(ecology)
	if !ok || eco.Class != "STUAIEcology" {
		return RosterUnit{}, false
	}
	for _, raw := range data.Lst(eco.Fields["m_roster"]) {
		entry := data.Obj(raw)
		if data.GUID(entry["m_rosterEntryID"]) != roster {
			continue
		}
		bundle, ok := s.Record(data.GUID(entry["m_rosterEntryBundle"]))
		if !ok || bundle.Class != "STUAIHeroBundle" {
			return RosterUnit{}, false
		}
		u := RosterUnit{
			Bundle: bundle.GUID, Hero: data.GUID(bundle.Fields["m_hero"]), Controller: data.GUID(bundle.Fields["m_specificController"]),
			Skin: data.GUID(bundle.Fields["m_skin"]), Cost: data.Int(bundle.Fields["m_spawnCost"]),
			BodyScripts:       append(scriptsOf(eco.Fields["m_ecologyWideBodyScripts"]), scriptsOf(bundle.Fields["m_bodyScripts"])...),
			ControllerScripts: append(scriptsOf(eco.Fields["m_ecologyWideControllerScripts"]), scriptsOf(bundle.Fields["m_controllerScripts"])...),
		}
		return u, u.Hero != 0
	}
	return RosterUnit{}, false
}

// scriptsOf are the graphs of a list that names them, each a graph reference (an ecology's wide scripts) or a graph with its
// overrides (STUStatescriptGraphWithOverrides {m_graph, m_overrides}: a bundle's scripts).
func scriptsOf(v any) []BodyGraph {
	var out []BodyGraph
	for _, raw := range data.Lst(v) {
		if o := data.Obj(raw); o != nil {
			if g := data.GUID(o["m_graph"]); g != 0 {
				out = append(out, BodyGraph{Graph: int(g & 0xFFFF), Overrides: data.Lst(o["m_overrides"])})
			}
		} else if g := data.GUID(raw); g != 0 {
			out = append(out, BodyGraph{Graph: int(g & 0xFFFF)})
		}
	}
	return out
}
