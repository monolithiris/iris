// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/world"
)

// respawn is a player or a bot waiting to be made again.
type respawn struct {
	when   float64
	player Combatant
	bot    *bots.Bot
}

func (c *Combat) respawn(r respawn) {
	if r.bot != nil {
		c.RespawnBot(r.bot, nil, nil)
		return
	}
	p := r.player
	if p.Gone() || !p.HasBody() || !c.IsDead(p) {
		return
	}
	old := p.Body()
	c.cfg.Arena.SwitchHero(p) // a new body at the spawn point, the old one goes
	c.ForgetVitals(old)
	c.cfg.Log.Infof("[game] %s: %s respawned", c.cfg.Arena.Label(), p.Name())
}

// Revive brings a dead player's body back to life where it lies, the same body (a resurrection: a Respawn with m_isResurrection):
// its pools full, no death, no killer, no respawn waiting. The client ends its own death of the body from what the server sends:
// the health above 0 (component 51), the movement record without the dead bit 0x2000 (match movementOf), the dead variable
// 0x1DE false (the match writes it). It reports whether the body was dead.
func (c *Combat) Revive(p Combatant) bool {
	v := c.vitals[p.Body()]
	if v == nil || !v.HasDied {
		return false
	}
	v.HasDied, v.DiedAt, v.Killer, v.Slain, v.ByOther, v.Replay = false, 0, 0, false, false, 0
	v.camKiller, v.camVictim, v.attacks, v.heals = nil, nil, nil, nil
	if v.KilledBy != 0 {
		v.KilledBy, v.killedBySent, v.killedByCleared = 0, false, true
	}
	for kind := range v.Now {
		v.Now[kind] = v.Most[kind]
		v.changed[kind] = true
	}
	// the body's script reads the health it is told (#253): left at the death's 0, 0x1CF n24 (#253 <= 0) kept its death branch
	// on, and the revived player could not shoot or use an ability until a hit told it again
	c.tellPools(p, v)
	c.CancelRespawn(p)
	return true
}

// RespawnBot replaces a dead bot with a fresh body and retains its controller.
// A nil position or yaw keeps the spawner's value. Yaw is in s16 angle units.
func (c *Combat) RespawnBot(b *bots.Bot, position *[3]float64, yaw *float64) {
	arena := c.cfg.Arena
	if !b.Dead || !slices.Contains(arena.Bots(), b) {
		return
	}
	entity := c.NewBotEntity()
	fresh := bots.Respawned(b, entity, arena.Tick()+arena.BotRecordDelay())
	at, facing := fresh.Position, fresh.Yaw
	if position != nil {
		at = *position
	}
	if yaw != nil {
		facing = *yaw
	}
	fresh.PlaceAtSpawn(at, facing)
	arena.ReplaceBot(b, fresh)
	c.ForgetVitals(b.Entity)
	for _, viewer := range arena.Combatants() {
		if !viewer.Connected() {
			continue
		}
		if _, shown := arena.BotsShown(viewer.Slot()); !shown {
			continue
		}
		destroy := world.NewEntityUpdate(b.Entity)
		destroy.Op = world.OpDestroy
		create := world.NewEntityUpdate(fresh.Entity)
		create.Op, create.Build = world.OpCreate, arena.BotCreate(viewer, fresh)
		arena.BotShown(viewer, fresh, create)
		viewer.Queue(destroy, create)
		if u := arena.BotControllerUpdate(fresh); u != nil {
			viewer.Queue(u) // after the body's create: the possessor names an entity the client has
		}
		c.botShown[[2]uint32{uint32(viewer.Slot()), fresh.Entity}] = arena.Tick()
	}
	c.cfg.Log.Infof("[game] %s: %s respawned as %08X", arena.Label(), fresh.Name, fresh.Entity)
}

// NewBotEntity is the entity of a bot made while the match runs (a respawn, a bot a mode's graph has a spawner make): one no bot
// of the match ever had. The client ignores a destroyed id for 30 s, and the match keeps per-entity state (held tags, holds,
// graph variables naming the entity) after a bot went, so an id is never given twice (tu3: the Tutorial's weapon step reused
// a gone bot's id and its controller's tag 0x2D2). From main (combat.NewBotEntity).
func (c *Combat) NewBotEntity() uint32 {
	for _, b := range c.cfg.Arena.Bots() {
		c.nextBot = max(c.nextBot, b.Entity+1)
	}
	entity := c.nextBot
	c.nextBot++
	return entity
}
