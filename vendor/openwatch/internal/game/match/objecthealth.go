// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// scriptPools is the common pool lookup used by body, object and mode scripts.
// Hosted objectives keep their authored HealthPool states in their own runner;
// combatants and made entities retain their existing owners.
func (m *Match) scriptPools(entity uint32) (driver.Pools, bool) {
	if m.combat != nil {
		if vitals := m.combat.VitalsAt(entity); vitals != nil {
			return vitals.Pools(), true
		}
	}
	if m.objects != nil {
		if object := m.objects.Runner(entity); object != nil {
			return object.Pools()
		}
	}
	if m.made != nil {
		if now, most, known := m.made.Pools(entity); known {
			return driver.WholePools(now, most), true
		}
	}
	return driver.Pools{}, false
}

func (m *Match) scriptHealth(entity uint32, amount float64) bool {
	if m.objects != nil {
		if object := m.objects.Runner(entity); object != nil {
			return object.ScriptHealth(amount)
		}
	}
	return m.combat != nil && m.combat.ScriptHealth(entity, amount)
}

// scriptHealthFrom is scriptHealth of a mode graph's ModifyHealth that names who heals or hurts (combat.ScriptHealthFrom: the
// Workshop's Heal and Damage): a map object takes it as scriptHealth gives it, any other entity is told it with that player.
func (m *Match) scriptHealthFrom(entity, instigator uint32, amount float64, lethal bool) bool {
	if m.objects != nil {
		if object := m.objects.Runner(entity); object != nil {
			return object.ScriptHealth(amount)
		}
	}
	return m.combat != nil && m.combat.ScriptHealthFrom(entity, instigator, amount, lethal)
}

// scriptSetHealth is the mode world's SetHealth (Set Player Health, combat.SetHealthTo).
func (m *Match) scriptSetHealth(entity uint32, amount float64) bool {
	return m.combat != nil && m.combat.SetHealthTo(entity, amount)
}

// PoolsChanged publishes the shared component-51 snapshot to clients that have
// the object. A later viewer receives the current snapshot in its create.
func (h objectHost) PoolsChanged(object *mapobjs.Runner) {
	component, known := object.HealthUpdate()
	if !known {
		return
	}
	for _, viewer := range h.m.players {
		if !viewer.Ready() || !viewer.seen.has(object.Entity()) {
			continue
		}
		update := world.NewEntityUpdate(object.Entity())
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{component})
		}
		viewer.Queue(update)
	}
}
