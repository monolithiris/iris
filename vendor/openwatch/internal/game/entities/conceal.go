// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// ConcealBit and ConcealAllBit are bits 8 and 9 of an entity's filter word (component 26): the client's hidden-from test
// counts the entity's Invisible states for the viewers that are no allies (8) or for every viewer (9). The client
// never runs the state that conceals (nodes.concealClass), so it learns it only from this word.
const (
	ConcealBit    uint64 = 0x100
	ConcealAllBit uint64 = 0x200
)

var (
	_ nodes.ConcealWorld = (*entityWorld)(nil)
	_ nodes.ConcealWorld = (*Set)(nil)
)

// ConcealBits is the word's concealment bits now.
func (e *Entity) ConcealBits() uint64 {
	var bits uint64
	if len(e.concealers) > 0 {
		bits |= ConcealBit
	}
	if len(e.concealersAll) > 0 {
		bits |= ConcealAllBit
	}
	return bits
}

// WordChanged has the clients that have the entity get its word again (sendWords): a part of it its host decides changed (a
// body pet's player kind, which follows the controls: match.Player.takeControl).
func (e *Entity) WordChanged() { e.wordChanged = true }

// Conceal implements nodes.ConcealWorld for a made entity's own script.
func (w *entityWorld) Conceal(entity uint32, team int, key *runtime.State, on bool) bool {
	return w.set.Conceal(entity, team, key, on)
}

// Conceal says a state hides the made entity it names, while it is on (0x623 n13, Cryo-Freeze's block, no team: from every
// viewer). It answers false for an entity that is none of the set's, and for a team that is not the entity's own, which the
// word cannot say.
func (s *Set) Conceal(entity uint32, team int, key *runtime.State, on bool) bool {
	e := s.byID[entity]
	if e == nil {
		return false
	}
	return e.conceal(team, key, on)
}

func (e *Entity) conceal(team int, key *runtime.State, on bool) bool {
	if on && team != nodes.ConcealFromAll {
		word, known := e.set.teamWord(e)
		teams, can := e.set.cfg.Host.(TeamWorder)
		if !known || !can {
			return false
		}
		if own, ok := teams.TeamWord(team); !ok || own != word {
			return false
		}
	}
	was := e.ConcealBits()
	switch {
	case !on:
		delete(e.concealers, key)
		delete(e.concealersAll, key)
	case team == nodes.ConcealFromAll:
		if e.concealersAll == nil {
			e.concealersAll = map[*runtime.State]struct{}{}
		}
		e.concealersAll[key] = struct{}{}
	default:
		if e.concealers == nil {
			e.concealers = map[*runtime.State]struct{}{}
		}
		e.concealers[key] = struct{}{}
	}
	if e.ConcealBits() != was {
		e.wordChanged = true
	}
	return true
}

// sendWords sends the clients that have an entity whose concealment changed its word again. A client whose create is on its way
// gets it in a later pass, once the create counts as seen: an update does not go in the create's own frame (Promote).
func (s *Set) sendWords(viewers []Viewer) {
	host, hosted := s.cfg.Host.(BodyHost)
	for _, e := range s.list {
		if !e.wordChanged {
			continue
		}
		e.wordChanged = false
		word := e.FilterWord()
		if hosted && e.Body {
			word = host.BodyWord(e)
		}
		update := world.NewEntityUpdate(e.ID)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: 26, Values: []any{word}}})
		}
		for _, viewer := range viewers {
			seen, shown := s.views[viewer.Slot()][e.ID]
			switch {
			case shown && !seen:
				e.wordChanged = true
			case shown && viewer.Ready():
				viewer.Queue(update)
			}
		}
	}
}
