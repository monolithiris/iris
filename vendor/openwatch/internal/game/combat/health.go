// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/world"
)

// sendHealth is an update of component 51 to every client that has the body, for the pools that changed.
func (c *Combat) sendHealth() {
	arena := c.cfg.Arena
	c.order = append(c.order[:0], c.vitalOrder...)
	for _, entity := range c.order {
		v := c.vitals[entity]
		if v == nil {
			continue
		}
		c.holdShown(entity, v)
		changed := v.Changed()
		if len(changed) == 0 {
			continue
		}
		component := v.Component(changed)
		v.ClearChanged()
		if c.noHealthComponent(entity) {
			continue // the client has no component 51 on this body: an update of it fails the whole frame
		}
		build := func(origin int) (*world.Record, error) { // one for every viewer: each built the same from component
			return world.Update(origin, world.Components{component})
		}
		for _, viewer := range arena.Combatants() {
			if eventlog.On && viewer.HasBody() && viewer.Body() != entity {
				eventlog.Logf("health entity=%08X now=%.1f,%.1f,%.1f to=%08X connected=%v spawned=%v has=%v", entity, v.Now[0], v.Now[1], v.Now[2], viewer.Body(), viewer.Connected(), viewer.Spawned(), c.has(viewer, entity))
			}
			if !viewer.Connected() || !viewer.Spawned() || !c.has(viewer, entity) {
				continue
			}
			update := world.NewEntityUpdate(entity)
			update.Op = world.OpUpdate
			update.Build = build
			viewer.Queue(update)
		}
	}
}

// holdShown brings Vitals.heldShown up to date.
func (c *Combat) holdShown(entity uint32, v *Vitals) {
	if held := c.heldAtZero(entity, v); held != v.heldShown {
		v.heldShown = held
		v.changed[world.HealthPool] = true // the floor goes out, or the real zero when the hold lets go
	}
}

// A HealthlessBody is a combatant whose body's definition has no health component, so that no update of it is sent.
type HealthlessBody interface {
	NoHealthComponent() bool
}

// noHealthComponent says whether the body of the entity is one whose definition has no health component.
func (c *Combat) noHealthComponent(entity uint32) bool {
	for _, p := range c.cfg.Arena.Combatants() {
		if h, ok := p.(HealthlessBody); ok && p.HasBody() && p.Body() == entity {
			return h.NoHealthComponent()
		}
	}
	return false
}

// ViewerHas reports whether the viewer's client has the entity's component 51 to update (has).
func (c *Combat) ViewerHas(viewer Combatant, entity uint32) bool { return c.has(viewer, entity) }

// has reports whether the viewer's client has the entity from an earlier frame.
func (c *Combat) has(viewer Combatant, entity uint32) bool {
	arena := c.cfg.Arena
	if viewer.HasBody() && viewer.Body() == entity {
		return true
	}
	if viewer.Seen(entity) {
		return true
	}
	for _, b := range arena.Bots() {
		if b.Entity == entity {
			shown, ok := c.BotShownAt(viewer.Slot(), entity)
			return ok && shown < arena.Tick()
		}
	}
	return false
}

// BotShownAt is the tick a bot's create went to the queue of the player in the slot: a respawned bot's own, else the
// tick the player got the bots; false before.
func (c *Combat) BotShownAt(slot int, entity uint32) (int, bool) {
	if shown, ok := c.botShown[[2]uint32{uint32(slot), entity}]; ok {
		return shown, true
	}
	return c.cfg.Arena.BotsShown(slot)
}
