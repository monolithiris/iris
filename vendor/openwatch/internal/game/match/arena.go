// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/breakables"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/notices"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// ultCharge is a body's ultimate charge (#342e).
func ultCharge(script *driver.BodyScript) float64 {
	v := script.Comp.EntityVar(342, false)
	if v == nil {
		return 0
	}
	switch x := v.Value().(type) {
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

// arena shows the match to combat.
type arena struct{ m *Match }

var (
	_ combat.Arena           = arena{}
	_ combat.PropBreaker     = arena{}
	_ combat.PropPusher      = arena{}
	_ combat.PropStopper     = arena{}
	_ combat.UnitControllers = arena{}
)

// PropAlong implements combat.PropStopper: the nearest physics prop on the ray within reach (physprops.go).
func (a arena) PropAlong(origin, direction combat.Vec, reach float64) (float64, bool) {
	return a.m.propAlong(origin, direction, reach)
}

// LandAlong implements combat.PropLander: where a projectile lands on a made rigid body (physprops.go landAlong).
func (a arena) LandAlong(origin, direction combat.Vec, reach float64) (float64, combat.Vec, bool) {
	return a.m.landAlong(origin, direction, reach)
}

// PushAlong and PushAround implement combat.PropPusher: the shots and blasts of the fight push the physics props (physprops.go).
func (a arena) PushAlong(origin, direction combat.Vec, reach float64, impulse combat.PropImpulse) {
	a.m.PushAlong(origin, direction, reach, impulse)
}

func (a arena) PushAround(centre combat.Vec, reach float64, strength float64) {
	a.m.PushAround(centre, reach, strength)
}

// BreakAlong and BreakAround implement combat.PropBreaker: the shots and blasts of the fight damage the props that break.
func (a arena) BreakAlong(origin, direction combat.Vec, reach float64, damageAt func(float64) float64) {
	a.m.BreakAlong(origin, direction, reach, damageAt)
}

func (a arena) BreakAround(centre combat.Vec, reach float64, damageAt func(float64) float64) {
	a.m.BreakAround(centre, reach, damageAt)
}

func (a arena) BreakAlongAt(origin, direction combat.Vec, reach float64, level int, damageAt func(float64) float64) {
	a.m.BreakAlongAt(origin, direction, reach, level, damageAt)
}

func (a arena) BreakAroundAt(centre combat.Vec, reach float64, level int, damageAt func(float64) float64) {
	a.m.breakAround(centre, reach, level, damageAt)
}

func (a arena) BreakScriptedAround(centre combat.Vec, reach float64, damageAt func(float64) float64) {
	a.m.breakAroundOf(centre, reach, breakables.AnyLevel, damageAt, a.m.propRunsGraph)
}

// Combatants are the match's players, in a list that stays the same while they do: combat only walks it, a dozen times a tick. The
// observers' Update asks for it before its helpers run, so none of them finds the players changed and writes it.
func (a arena) Combatants() []combat.Combatant {
	kept := a.m.combatants
	if slices.EqualFunc(kept, a.m.players, func(c combat.Combatant, p *Player) bool { return c == combat.Combatant(p) }) {
		return kept
	}
	out := make([]combat.Combatant, len(a.m.players))
	for i, p := range a.m.players {
		out[i] = p
	}
	a.m.combatants = out
	return out
}

func (a arena) Bots() []*bots.Bot { return a.m.bots }

// BotCombatant is a training bot as the dealer of what its own graphs do to it (combat.BotDealer): its gun (from main, the bot's
// own combatant BotModifyHealth is given).
func (a arena) BotCombatant(b *bots.Bot) (combat.Combatant, bool) {
	if g := a.m.gunOf(b); g != nil {
		return g, true
	}
	return nil, false
}

func (a arena) AuthoredShooter(entity uint32) (combat.Combatant, bool) {
	m := a.m
	if m.made == nil {
		return nil, false
	}
	e := m.made.Get(entity)
	if e == nil || !e.Body || e.Script() == nil {
		return nil, false
	}
	if _, given := e.TeamIndex(); !given {
		return nil, false
	}
	return &madeGun{m: m, e: e}, true
}

// UnitController implements combat.UnitControllers: the made controller made for a made body's definition (entities.Set.ControllerOf),
// which only a unit has.
func (a arena) UnitController(body uint32) (uint32, bool) {
	if a.m.made == nil {
		return 0, false
	}
	if e := a.m.made.Get(body); e == nil || !e.Body {
		return 0, false
	}
	return a.m.made.ControllerOf(body)
}

func (a arena) IsMadeBarrier(entity uint32) bool {
	if a.m.made == nil {
		return false
	}
	e := a.m.made.Get(entity)
	return e != nil && slices.Contains(a.m.tagsOf(e.Definition), guidname.TagBarrier)
}

func (a arena) NamedPetElimination(entity uint32) bool {
	if a.m.made == nil {
		return false
	}
	pet := a.m.made.Get(entity)
	return pet != nil && pet.NamedPetElimination()
}

func (a arena) HostedHealth(entity uint32) (combat.Subject, bool) {
	if a.m.objects != nil {
		if r := a.m.objects.Runner(entity); r != nil {
			return r.CombatSubject()
		}
	}
	return combat.Subject{}, false
}

func (a arena) ReplaceBot(old, fresh *bots.Bot) bool {
	for i, b := range a.m.bots {
		if b == old {
			a.m.bots[i] = fresh
			a.m.dropGun(old)
			if fresh.NoticeEntity != old.NoticeEntity {
				a.m.dropBrain(old.NoticeEntity) // the controller went with the bot; a respawned bot keeps its own (botai.go)
			}
			return true
		}
	}
	return false
}

// PetBodies lists the combat pets without starting the training bots' weapon scripts.
func (a arena) PetBodies() []combat.Pet {
	if a.m.made == nil {
		return nil
	}
	out := make([]combat.Pet, 0, a.m.lastPets)
	for e := range a.m.made.Each() {
		if e.HasPools && !e.ScriptServerOnly() {
			out = append(out, e)
		}
	}
	a.m.lastPets = len(out)
	return out
}

// Ghosts are the bodies with a script that the clients see and no player owns: the training bots, the pads and
// the made entities. The list is good until the next call.
func (a arena) Ghosts() []observers.Body {
	n := len(a.m.bots) + len(a.m.bodies)
	if a.m.made != nil {
		n += a.m.made.Len()
	}
	if n == 0 {
		return nil
	}
	out := a.m.ghostRoom[:0]
	a.m.ghostRoom = nil // gunOf may make a bot's script, and what that asks must not fill this list
	for _, b := range a.m.bots {
		if g := a.m.gunOf(b); g != nil {
			out = append(out, g)
		}
	}
	for _, b := range a.m.bodies {
		out = append(out, b)
	}
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			if !e.ScriptServerOnly() {
				out = append(out, e)
			}
		}
	}
	a.m.ghostRoom = out
	return out
}

func (a arena) FreeForAll() bool { return a.m.maps.FreeForAll }
func (a arena) Tick() int        { return a.m.tick }
func (a arena) Label() string    { return a.m.Label() }

// ObjectFrame implements combat.ObjectFrames: a map object's frame (objectFrame), which a projectile stuck on it keeps its place in.
func (a arena) ObjectFrame(entity uint32) (combat.Vec, [4]float64, bool) {
	f, ok := a.m.objectFrame(entity)
	return combat.Vec{f.Origin.X, f.Origin.Y, f.Origin.Z}, f.Rotation, ok
}

func (a arena) Collision() combat.Collision {
	return a.m.combatCollision()
}
func (a arena) Assembling() bool              { return a.m.assembling() }
func (a arena) RoundPhase() combat.RoundPhase { return a.m.Phase() }
func (a arena) BotsShown(slot int) (int, bool) {
	tick, ok := a.m.botsShown[slot]
	return tick, ok
}
func (a arena) BotCreate(viewer combat.Combatant, b *bots.Bot) func(origin int) (*world.Record, error) {
	p, _ := viewer.(*Player)
	return a.m.botCreate(p, b)
}
func (a arena) BotRecordDelay() int { return botRecordDelay }

// BotControllerUpdate is the update of a bot's AI controller naming its body (component 44), after the controller's create
// and after a respawned body's create (botCreates); nil when the controller is the name-only one.
func (a arena) BotControllerUpdate(b *bots.Bot) *world.EntityUpdate {
	if b.NoticeEntity == 0 {
		return nil
	}
	if _, ok := a.m.botControllerDefinition(b); !ok {
		return nil
	}
	return aiPossessorUpdate(b.NoticeEntity, b.Entity)
}

// BotScript is the bot's own statescript (gunOf); for a status, the one its statuses run in (statusHost).
func (a arena) BotScript(b *bots.Bot, status bool) *driver.BodyScript {
	g := a.m.gunOf(b)
	if status {
		g = a.m.statusHost(b)
	}
	if g == nil {
		return nil
	}
	return g.script
}
func (a arena) SwitchHero(c combat.Combatant) {
	if p, ok := c.(*Player); ok {
		hero := p.hero
		if p.picked.IsSet() {
			if picked, ok := a.m.pickable(p, p.picked.Get()); ok {
				hero = picked
			}
			p.picked.Clear()
		}
		var cooldowns []keptCooldown
		moved := false
		if a.m.combat.IsDead(p) {
			a.m.fillerRespawnPoint(p)
			a.m.shipRespawnPoint(p)
			hero, moved = a.m.fillerHeroAt(p, hero) // chosen before the body, as any pick is (fillerHeroAt)
			if hero.GUID == p.hero.GUID {
				cooldowns = keptCooldowns(p, false) // the respawn timer's: no resurrection
			}
		}
		a.m.switchHero(p, hero)
		if moved {
			renameFiller(p)
		}
		restoreCooldowns(p, cooldowns)
		a.m.tellSpawned(p) // the respawn timer's new body is told "spawned" as a controller's respawn is (spawnflow.go)
	}
}

// noticeMatch shows the match to the notices.
type noticeMatch struct{ m *Match }

func (n noticeMatch) Tick() int { return n.m.tick }
func (n noticeMatch) Players() []notices.Player {
	out := make([]notices.Player, len(n.m.players))
	for i, p := range n.m.players {
		out[i] = noticePlayer{p}
	}
	return out
}
func (n noticeMatch) PvPController() bool { return !n.m.controller.IsPractice() }
func (n noticeMatch) ModeGUID() uint64    { return n.m.maps.ModeGUID }
func (n noticeMatch) FreeForAll() bool    { return n.m.maps.FreeForAll }
func (n noticeMatch) SendController(p notices.Player) {
	n.m.sendController(p.(noticePlayer).Player)
}

// noticePlayer is a player as the notices see them: its entity is the controller entity.
type noticePlayer struct{ *Player }

func (p noticePlayer) Entity() uint32           { return p.Player.entity }
func (p noticePlayer) Card() jamcodec.Message   { return p.Player.card }
func (p noticePlayer) Connected() bool          { return p.Player.out != nil }
func (p noticePlayer) Shown(entity uint32) bool { _, ok := p.Player.shown[entity]; return ok }
func (p noticePlayer) StepsDone() int           { return p.Player.stepsDone }
func (p noticePlayer) Hero() uint64             { return p.Player.hero.GUID }

// ControllerDelivered is the last chunk of the controller's stream that the client has confirmed.
func (p noticePlayer) ControllerDelivered() int {
	own := p.Player.controller
	if own == nil {
		return p.Player.script.Delivered()
	}
	return own.Stream.BaseLast()
}

// ControllerDataLast is the chunk a notice has to wait for. A controller run by its graph sends something every tick, so
// its newest data chunk says nothing about the notice: the chunk that took the notice is kept for it.
func (p noticePlayer) ControllerDataLast() int {
	if p.Player.controller == nil {
		return p.Player.script.DataLast()
	}
	return p.Player.noticeChunk
}

// correctionPlayer is a player as the corrections see them.
type correctionPlayer struct{ *Player }

func (p correctionPlayer) CreateArrived() bool {
	return p.Player.bodyScript != nil && p.Player.bodyScript.CreateArrived()
}

// Mover and Body are those of the body under the controls. The client predicts the body that slot 0 of component 44 names,
// whichever it is, so while a pet is driven its state is the one to correct, on the pet's entity (as in the C++ server).
func (p correctionPlayer) Mover() *mover.Mover {
	mv, _ := p.Player.steered()
	return mv
}
func (p correctionPlayer) Body() uint32 { return p.Player.steeredBody() }

// steeredBody is the body the player's controls drive: the driven pet's (D.Va's mech, whose pools a hit takes), else the own.
func (p *Player) steeredBody() uint32 {
	if d := p.driven(); d != nil {
		return d.pet.ID
	}
	return p.body
}

func (p correctionPlayer) LastCommandFrame() int { return int(p.Player.queue.LastFrame()) }

// ServerMoves and ServerMovedUntil are those of the script of the body the client predicts (steered): the driven pet's
// while the player drives one.
func (p correctionPlayer) ServerMoves() bool {
	_, script := p.Player.steered()
	if script != nil && script.ServerMoves() {
		return true
	}
	// an admin/test teleport (Match.Teleport) is a server-forced move: records until one of a frame after it went (of the body the
	// client predicts: the driven pet's while it drives one)
	if m, _ := p.Player.steered(); p.Player.teleported && m != nil {
		if !m.HasCorrected || m.Corrected <= p.Player.teleportedAt {
			return true
		}
		p.Player.teleported = false
	}
	// a push (a knockback, also the body's own explosion's) is the server's alone: the owner's client takes its velocity only
	// through the body's movement record (mover/knock.go's head: no stock message fills the client's push array), so the owner
	// gets the body's state from the push until its mod ends
	if m := p.Mover(); m != nil && (m.KnockPending() || m.KnockedUntil() > p.LastCommandFrame()) {
		return true
	}
	// so is a move no client runs (mover.ServerPushedUntil: a Workshop Apply Impulse, Start Accelerating or Press Button):
	// records until one of the frame after its last went
	if m := p.Mover(); m != nil && m.ServerPushedUntil() > 0 && (!m.HasCorrected || m.Corrected < m.ServerPushedUntil()) {
		return true
	}
	return false
}
func (p correctionPlayer) ServerMovedUntil() int {
	until := 0
	if _, script := p.Player.steered(); script != nil {
		until = script.ServerMovedUntil()
	}
	if m := p.Mover(); m != nil && m.KnockedUntil() > 0 {
		until = max(until, m.KnockedUntil()+1)
	}
	return until
}

var _ = expr.F32
