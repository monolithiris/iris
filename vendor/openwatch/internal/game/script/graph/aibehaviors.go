// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import "openwatch/internal/game/script/data"

// AIBehaviorGraphs reads a controller's authored mode slot and its entity schema entries.
func (s *Store) AIBehaviorGraphs(controller uint64, field string) ([]BodyGraph, data.List) {
	definition, ok := s.Definition(controller)
	if !ok {
		return nil, nil
	}
	slot := data.Obj(definition.ComponentField("STUAIBehaviorComponent", field))
	var graphs []BodyGraph
	for _, item := range data.Lst(slot["m_behaviorScripts"]) {
		entry := data.Obj(item)
		guid := data.GUID(entry["m_graph"])
		if uint16(guid>>48) == GraphType {
			graphs = append(graphs, BodyGraph{Graph: int(uint32(guid)), Overrides: data.Lst(entry["m_overrides"])})
		}
	}
	return graphs, data.Lst(data.Obj(slot["m_globalValuesToSet"])["m_entries"])
}
