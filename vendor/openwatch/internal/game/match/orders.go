// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/bots"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// maxOrders bounds the engine orders the match keeps, after commit c6a7e5c6 (match/engine.go): the
// newest past it are dropped.
const maxOrders = 4096

// engineOrders are the orders of the server-only actions the match's graphs gave (nodes.Order), in order, and the classes it has
// logged once.
type engineOrders struct {
	kept   []nodes.Order
	logged map[string]bool
}

// takeOrder keeps an order of a server-only action (every world of the match hands them here) and logs the first of each class:
// what the engine does with one is not known (nodes/orders.go), so the match keeps it.
func (m *Match) takeOrder(o nodes.Order) {
	m.potgScore(o) // the Play of the Game's scores and send (potg.go)
	m.highlightPick()
	m.characterPriority(o)
	m.sendGoalReplay(o)
	sent := m.potg.sent
	m.potgSend(o)
	if !sent && m.potg.sent {
		m.highlightSendDue() // each player's own best play goes after it (highlight.go)
	}
	// 0xD94's distribution order can arrive without a POTG reel or before a free-for-all reaches game over.
	if o.Source == GameModeEntity && o.Class == stuname.STUStatescriptActionDistributePersonalHighlightReels &&
		len(o.Ledger) == 1 && o.Ledger[0].Kind == nodes.LedgerReplayWindow {
		m.beginHighlightSend(true)
	}
	if len(m.orders.kept) < maxOrders {
		m.orders.kept = append(m.orders.kept, o)
	}
	if m.takePvESpawnOrder(o) {
		return
	}
	if !m.orders.logged[o.Class] {
		if m.orders.logged == nil {
			m.orders.logged = map[string]bool{}
		}
		m.orders.logged[o.Class] = true
		m.logf("engine order %s from %08X (kept; no engine acts on it)", o.Class, o.Source)
	}
}

// characterPriority keeps a Set a priority order (nodes.CharacterPriorityClass) on the movers of its targets: a player's body
// (the hero's own mover), a made entity's mover (a pet, driven or not), or a training bot (kept for it, and on the mover of
// a push's flight). A target with no mover is left as it is, as the client skips an entity without component 0x1F.
func (m *Match) characterPriority(o nodes.Order) {
	if o.Class != nodes.CharacterPriorityClass {
		return
	}
	priority := int16(expr.Int(o.Fields["m_priority"]))
	for _, id := range expr.Entities(o.Fields["m_targets"]) {
		for _, p := range m.players {
			if p.hasBody && p.body == id && p.mover != nil {
				p.mover.SetPriority(priority)
			}
		}
		if e := m.madeSet().Get(id); e != nil && e.Mover() != nil {
			e.Mover().SetPriority(priority) // a pet's, driven or not (Player.steered gives the driven one)
		}
		for _, b := range m.bots {
			if b.Entity != id {
				continue
			}
			if m.botPriority == nil {
				m.botPriority = map[*bots.Bot]int16{}
			}
			m.botPriority[b] = priority
			if f := m.botFlights[b]; f != nil {
				f.mv.SetPriority(priority)
			}
		}
	}
}

// Orders are the engine orders the match's graphs gave, oldest first.
func (m *Match) Orders() []nodes.Order { return m.orders.kept }

var _ mapobjs.OrderHost = objectHost{}

// Order implements mapobjs.OrderHost.
func (h objectHost) Order(o nodes.Order) { h.m.takeOrder(o) }
