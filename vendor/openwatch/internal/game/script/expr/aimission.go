// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// The AI mission's script selectors: STUConfigVarGetMissionCommonScriptFromAIMission, ...SpecificScript... and ...FlowScript...
// {m_mission (+0x10), a config var that gives an STUAIMission record (10D)}. Storm Rising's mode graph 0x19A3 plays one graph with
// each (n3, n4, n5: STUStatescriptActionPlayScript's m_graphWithOverridesHandle), m_mission being the record its map's loader
// handed it (#17995, from placeable 1750's STUConfigVarAIMission 0x0308000000000001).
//
// No client code evaluates them: the client has no or runtime record for the three classes, and the only
// registers them, each with its name and hash (the, 0x01BBCDB5, 0x8677A1AA,
// 0x5D81EF36), so the server evaluated them. INFERRED from those names and from the record's fields, which the same build
// registers as m_missionCommonScript (0xEDD534FC), m_missionSpecificScript (0x1D7F1EB2) and m_missionFlowScript (0xEA19DF52),
// each an STUStatescriptGraphWithOverrides: a selector's value is its field of the record, as the graph with
// its schema values that GraphWithOverridesClass gives (the map PlayScript's handle takes, nodes.launchGraph).
const (
	MissionCommonScriptClass   = "STUConfigVarGetMissionCommonScriptFromAIMission"
	MissionSpecificScriptClass = "STUConfigVarGetMissionSpecificScriptFromAIMission"
	MissionFlowScriptClass     = "STUConfigVarGetMissionFlowScriptFromAIMission"
)

// AIMissionClass is the class of an AI mission record.
const AIMissionClass = "STUAIMission"

// missionScriptFields are the STUAIMission field each selector reads.
var missionScriptFields = map[string]string{
	MissionCommonScriptClass:   "m_missionCommonScript",
	MissionSpecificScriptClass: "m_missionSpecificScript",
	MissionFlowScriptClass:     "m_missionFlowScript",
}

// AIMissions is a context that knows the AI mission records (STUAIMission) of the graph data.
type AIMissions interface {
	// AIMission is the mission record's fields; false when the asset is no mission record the context knows.
	AIMission(mission uint64) (data.Object, bool)
}

// missionScript is a selector's value: the graph its field of the mission names, with that field's schema values; nil when
// m_mission gives no mission record the context knows, or the field names no graph.
func missionScript(o Config, ctx Context, field string) Value {
	mission, ok := Evaluate(o["m_mission"], ctx).(Asset)
	if !ok || mission.GUID == 0 {
		return nil
	}
	host, ok := ctx.(AIMissions)
	if !ok {
		return nil
	}
	record, ok := host.AIMission(mission.GUID)
	if !ok {
		return nil
	}
	return graphWithOverrides(Config{stuname.M_graphWithOverrides: record[field]}, ctx)
}
