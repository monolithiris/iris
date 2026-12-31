// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// RespawnSeconds gives combat the duration when the host schedules a respawn.
func (a arena) RespawnSeconds() float64 {
	m := a.m
	r := m.modePlay.mode
	if r == nil || m.IsCustom() || m.waves != nil {
		return m.respawn
	}
	message, param, _ := m.deps.Names.RespawnTime()
	source, ok := r.BestHeld(message)
	if !ok || source.From.Entity != GameModeEntity || source.From.Instance != r.Inst.ID {
		return m.respawn
	}
	value, _ := source.Params.ByIDOK(param)
	switch value.(type) {
	case int, float64:
		seconds := expr.ToFloat(value, -1)
		if seconds >= 0 && !math.IsInf(seconds, 1) {
			return seconds
		}
	}
	return m.respawn
}

// respawnSecondsOf reads the mode's first constant duration for the host's fallback timer.
func respawnSecondsOf(store *graph.Store, names *expr.Names, modeGUID uint64) float64 {
	message, param, fallback := names.RespawnTime()
	mode, ok := store.Mode(modeGUID)
	if !ok {
		return fallback
	}
	g := store.Graph(mode.Graph)
	if g == nil {
		return fallback
	}
	for _, n := range g.Nodes {
		if data.GUID(data.Obj(n.Fields["m_gameMessage"])["m_gameMessage"]) != message {
			continue
		}
		for _, item := range data.Lst(n.Fields["m_params"]) {
			p := data.Obj(item)
			if int(data.GUID(p[stuname.M_def])&0xFFFF) != param {
				continue
			}
			value := data.Obj(p["m_value"])
			if value["$"] != "STUConfigVarInt" && value["$"] != "STUConfigVarFloat" {
				continue
			}
			if v, ok := value["m_value"]; ok && v != nil {
				return data.Float(v)
			}
		}
	}
	return fallback
}
