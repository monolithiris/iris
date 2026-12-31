// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/world"
)

// The target tags the graphs give an entity while the server runs them (an ApplyTargetTags state, STUStatescriptStateApplyTargetTags, and the tag
// actions STUStatescriptActionAddTargetTags / STUStatescriptActionRemoveTargetTags) are the server's alone: the client has no class for any of the three (stock catalog:
// no node record), and its tag test reads only the entity's
// STUTargetTagComponent, component 76: the definition's tags (+0x60) and the tags its replicated field 0 (+0x100) adds. A
// filter that names a tag a graph gives therefore finds the entity on the client only once that field carries it. The
// Tutorial's Visor scan (0x259 n36: one of tag 0x249) looks for the bots its graph 0xA5B n21 tags 0x249: without the field the
// client's own scan found none of them while the server's found every one, so the client's GunTargets #2337 was empty, its
// n63 took the other branch, and each scan rolled it back (the Visor's icon blinking, desync 2026-11-03 13:19).
const (
	targetTagComponent = 76
	targetTagClass     = "STUTargetTagComponent"
)

// tagDefinition is the definition an entity was made from, for the tags it carries without any graph (its component 76's
// +0x60): a player's body, a training bot's body, a made entity (a driven pet among them). False for any other entity.
func (m *Match) tagDefinition(entity uint32) (uint64, bool) {
	for _, p := range m.players {
		if p.hasBody && !p.gone && entity == p.body {
			return p.ownBodyGUID(), true
		}
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			return b.Body, true
		}
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil {
			return e.Definition, true
		}
	}
	return 0, false
}

// carriesTagComponent reports whether a definition has a STUTargetTagComponent: only then does the client's entity hold
// component 76 (a component its definition lacks fails the client's whole frame).
func (m *Match) carriesTagComponent(definition uint64) bool {
	if m.deps.Graphs == nil {
		return false
	}
	def, ok := m.deps.Graphs.Definition(definition)
	if !ok {
		return false
	}
	if def.Has(targetTagClass) {
		return true
	}
	_, has := def.Body.ComponentFields[targetTagClass]
	return has
}

// addedTags are the tags the graphs hold on the entity now that its definition does not give it, as component 76's field 0
// carries them (each tag's low 32 bits), in order; nil for none.
func (m *Match) addedTags(entity uint32, definition uint64) []uint32 {
	own := m.tagsOf(definition)
	var out []uint32
	for tag, n := range m.held[entity] {
		if n > 0 && !slices.Contains(own, tag) {
			out = append(out, uint32(tag))
		}
	}
	slices.Sort(out)
	return out
}

// queueTargetTags sends component 76 changes for entities the client has. A movement frame can omit a record or lose it,
// so the queue keeps these changes until delivery. A retry sends the newest tags.
func (m *Match) queueTargetTags(viewer *Player) {
	if viewer.out == nil || len(viewer.tagsTold) == 0 && len(m.held) == 0 {
		return
	}
	for entity := range viewer.tagsTold {
		if !m.clientHasEntity(viewer, entity) {
			delete(viewer.tagsTold, entity)
		}
	}
	held := m.shownHeld()
	entities := held
	for entity := range viewer.tagsTold {
		if _, ok := m.held[entity]; !ok {
			if len(entities) == len(held) {
				entities = slices.Clone(held) // the round's list is every viewer's
			}
			entities = append(entities, entity)
		}
	}
	if len(entities) > len(held) {
		slices.Sort(entities)
	}
	for _, entity := range entities {
		s := m.shownTags(entity)
		if !s.carried || !m.clientHasEntity(viewer, entity) {
			continue
		}
		told, wasTold := viewer.tagsTold[entity]
		if slices.Equal(s.added, told) && (wasTold || len(s.added) == 0) {
			continue
		}
		if viewer.tagsTold == nil {
			viewer.tagsTold = map[uint32][]uint32{}
		}
		if s.list == nil {
			s.list = append([]uint32{}, s.added...)
			m.heldShown[entity] = s
		}
		list := s.list
		viewer.tagsTold[entity] = list
		component := func(tags []uint32) world.Component {
			return world.Component{Index: targetTagComponent, Values: []any{tags}}
		}
		viewer.queueHUDUpdate(entity, func() world.Component {
			return component(viewer.tagsTold[entity])
		}, func() world.Component {
			return component(list)
		})
	}
}

// tagsShown is what the clients are told of an entity's tags in a round (shownTags): carried, its definition has component 76
// (tagDefinition, carriesTagComponent); added, addedTags; list, the copy of added the updates carry, made when the first goes.
type tagsShown struct {
	carried     bool
	added, list []uint32
}

// shownHeld is the living entities held, sorted, once a round for every viewer: the graphs that hold the tags ran before the frames,
// and a leave between two clients' frames begins another round (Match.frameRound). It begins heldShown's round too. Only an entity
// tagDefinition knows gets an update (a player's body, a bot, a made entity: ranges of ids that never meet), so a gone one is not
// walked; its tags stay held, as a body id made again (a player's 256th body) has them still.
func (m *Match) shownHeld() []uint32 {
	if m.heldRound != m.frameRound {
		m.heldRound = m.frameRound
		clear(m.heldShown)
		m.heldOrder = m.heldOrder[:0]
		add := func(entity uint32) {
			if _, ok := m.held[entity]; ok {
				m.heldOrder = append(m.heldOrder, entity)
			}
		}
		for _, p := range m.players {
			if p.hasBody && !p.gone {
				add(p.body)
			}
		}
		for _, b := range m.bots {
			add(b.Entity)
		}
		if m.made != nil {
			for e := range m.made.Each() {
				add(e.ID)
			}
		}
		slices.Sort(m.heldOrder)
	}
	return m.heldOrder
}

// shownTags is the entity's tagsShown of the round shownHeld began.
func (m *Match) shownTags(entity uint32) tagsShown {
	if s, ok := m.heldShown[entity]; ok {
		return s
	}
	var s tagsShown
	if definition, ok := m.tagDefinition(entity); ok && m.carriesTagComponent(definition) {
		s = tagsShown{carried: true, added: m.addedTags(entity, definition)}
	}
	if m.heldShown == nil {
		m.heldShown = map[uint32]tagsShown{}
	}
	m.heldShown[entity] = s
	return s
}

// clientHasEntity reports whether the viewer's client has the entity: its own body once its create arrived, any other once
// the viewer's seen record says its create arrived.
func (m *Match) clientHasEntity(viewer *Player, entity uint32) bool {
	if viewer.hasBody && entity == viewer.body {
		return m.clientHasBody(viewer, viewer)
	}
	return viewer.seen.has(entity) && viewer.seen.seen[entity]
}
