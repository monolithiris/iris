// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
)

// Round 49 (live round 48: the end board's rows all 0; the Tab board without the teammates' numbers). DATA (the dump): the end
// board's cell of column k is the row's player stat slot k with its value
// (field 21+k) and medal (37+k): hands the row's copy at +0x100, +0x178 and +0x1B3 and the column index (+0x20);
// fields 0-4 are not read there. Those fields carry flag 0x10, which the client does not test: an update's field filter
// takes only the next mask bit. So a mission sends every client every player's player-stat
// slots, values and medals.

// endRowsMost is how many stat pairs component 64 holds: its fields 0-4 (world.StatPair).
const endRowsMost = 5

// sharedBoard is the part of the player's board every client of a mission gets: fields 5-12, 21-28 and 37-44 (the player stats
// with their values and medals); nil outside a mission and for a bot. The hero's stats and the fire stay his own.
func (m *Match) sharedBoard(o *Player) []any {
	if m.waves == nil || m.deps.Stats == nil || o.bot != nil || o.stats == nil {
		return nil
	}
	values := m.board(o)
	for k := range values {
		if k >= stats.OtherStat && k < stats.MedalValue || k >= stats.OtherValue && k < stats.Medal {
			values[k] = nil
		}
	}
	return values
}

// sendRows sends the viewer, every statsEvery seconds, the shared board of each other player it has whose numbers changed.
func (m *Match) sendRows(viewer *Player, now float64) {
	if m.waves == nil || viewer.out == nil || now < viewer.nextRows {
		return
	}
	viewer.nextRows = now + statsEvery
	var updates []*world.EntityUpdate
	for _, o := range m.players {
		shown := viewer.shown[o.entity]
		if o == viewer || o.gone || shown == nil {
			continue
		}
		values := m.sharedBoard(o)
		if values == nil || equalBoards(values, shown.rows) {
			continue
		}
		shown.rows = values
		update := world.NewEntityUpdate(o.entity)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: 64, Values: values}})
		}
		updates = append(updates, update)
	}
	viewer.out.QueueEntities(updates)
}
