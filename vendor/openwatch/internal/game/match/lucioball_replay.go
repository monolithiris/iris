// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

type goalReel struct {
	id   int32
	data []byte
}

func (m *Match) makeModeReplay(o nodes.Order) (int, bool) {
	_, hasStart := o.Fields[stuname.M_desiredStartTime]
	if m.maps.ModeGUID != guidname.ModeLucioball || o.Source != GameModeEntity || hasStart {
		return m.potgMake(o)
	}
	// 0xF9D n157 has a length and no start. Its wait ends four seconds after the goal.
	duration := expr.Float(o.Fields["m_desiredReelLength"])
	if !(duration > 0) || math.IsInf(duration, 0) {
		return 0, false
	}
	from := m.tick - int(math.Round(duration/reel.TickSeconds))
	for _, viewer := range m.players {
		if viewer.gone || !viewer.HasClient() {
			continue
		}
		// Cut with a listener for the recorded messages. The replay camera comes
		// from the transfer metadata and follows the ball.
		data, err := m.cutReel(viewer, viewer.entity, from, m.tick-1, m.deps.Messages)
		if err != nil {
			m.warnf("[reel] goal for %s: %v", viewer.Name(), err)
			continue
		}
		if len(data) != 0 {
			m.killCams++
			m.goalReplay = goalReel{id: m.killCams, data: data}
			return int(m.killCams), true
		}
	}
	return 0, false
}

func (m *Match) sendGoalReplay(o nodes.Order) {
	goal := m.goalReplay
	if goal.id == 0 || o.Class != sendReplayClass || o.Source != GameModeEntity ||
		expr.Int(o.Fields[stuname.M_transferType]) != reel.KindGoal || expr.Int(o.Fields[stuname.M_reelID]) != int(goal.id) {
		return
	}
	m.goalReplay = goalReel{}
	script, _ := o.Fields["m_script"].(expr.Asset)
	message, _ := o.Fields["m_gameMessage"].(expr.Asset)
	bag, err := driver.ReplayBag(message.GUID, o.Source, o.Params)
	if err != nil || script.GUID == 0 || message.GUID == 0 {
		m.warnf("[reel] missing goal camera metadata: %v, script %X, message %X", err, script.GUID, message.GUID)
		return
	}
	// 25010 +0xA0/+0xA8 are consumed together in the replay world.
	for _, viewer := range m.players {
		if viewer.gone || !viewer.HasClient() {
			continue
		}
		if _, err := reel.SendGoal(viewer, m.combat.ReelIDs(), goal.id, script.GUID, bag, goal.data); err != nil {
			m.warnf("[reel] goal %d to %s: %v", goal.id, viewer.Name(), err)
		}
	}
}
