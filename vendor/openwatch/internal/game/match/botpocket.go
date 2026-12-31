// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// A bodyguard bot (gamehost.BotOptions.Pocket): it follows its owner, its charge, and plays as a filler of the best level does near
// them. It keeps to no post and goes back for no health pack. The numbers are the server's own design, as a filler's are.
const (
	chargeLeash     = 8.0  // metres from its charge within which it stands or closes in to fight
	chargeHealBelow = 0.99 // the share of the charge's health under which it heals them, before any other ally
)

// skilled reports whether the bot plays its hero by a level (botSkill): a filler or a bodyguard.
func (b *heroBot) skilled() bool { return b.fill || b.pocket }

// swings reports whether the bot fights within its swing: a melee hero, or a bodyguard with a hammer, which leaves its shield for it.
func swings(p *Player) bool {
	return meleeHeroes[p.hero.Name] || p.bot.pocket && heroAttacks[p.hero.Name] == attackMeleeShield
}

// chargeOf is the living player the bot guards; nil for a bot that guards none.
func (m *Match) chargeOf(p *Player) *Player {
	if p.bot == nil || !p.bot.pocket || p.bot.roams {
		return nil
	}
	o := p.bot.owner
	if o == nil || o.gone || !o.hasBody || o.mover == nil || m.combat.IsDead(o) {
		return nil
	}
	return o
}

// hurtCharge is the player the bot guards while they need healing; nil otherwise.
func (m *Match) hurtCharge(p *Player) *Player {
	if o := m.chargeOf(p); o != nil && m.healthOf(o) < chargeHealBelow {
		return o
	}
	return nil
}

// keepAlive keeps an NPC bodyguard's AI graphs from ending it: they blow it up near a foe (0xC87 n20, 0xD8D n5) or when it has no
// payload to go for (0xD7B n9).
func (m *Match) keepAlive(script *driver.BodyScript) {
	deliver := script.World.Deliver
	script.World.Deliver = func(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
		return message != messageBlowUp && deliver(target, message, params, sender)
	}
	script.World.Modify = func(*runtime.State, data.Object, uint32, float64) {}
}

// holdBurst keeps a bodyguard's aim where it last saw a foe while its gun fires on and it sees none: the Heavy Assault's gun fires
// its 10 s out without the button (0x114F n48), which his AI aims there (0x1251 n26, m_aimAtLastKnownPosAfterTimeLimit). It walks the
// way it went.
func (m *Match) holdBurst(p *Player, c *commands.Command) {
	if !p.bot.pocket || !p.hasBody || p.bodyScript == nil || p.bot.brain == nil || p.bot.brain.failed || !firesNow(p.bodyScript.Comp) {
		return
	}
	mi := m.mindOf(p)
	if mi.visible || !mi.lastSaw.IsSet() {
		return
	}
	at, foe := p.mover.Position, mi.lastSaw.Get()
	yaw, pitch := wayAngles([3]float64{at[0], at[1] + eyeHeight(p), at[2]}, [3]float64{foe[0], foe[1] + zoneHeight, foe[2]})
	yaw, pitch = m.turnAim(p, p.bot.brain, yaw, pitch)
	if f, r := float64(c.Forward), float64(c.Right); f != 0 || r != 0 {
		sin, cos := math.Sincos(float64(c.Yaw) * 2 * math.Pi / 65536)
		dx, dz := f*sin-r*cos, f*cos+r*sin
		sin, cos = math.Sincos(yaw)
		c.Forward, c.Right = walkAxes(dx, dz, sin, cos, math.Max(math.Abs(f), math.Abs(r)))
	}
	c.Yaw, c.Pitch = commandAngles(yaw, pitch)
}

// keepBurst has a Heavy Assault bot a player made fire on at a new foe. His gun ends a burst at each new foe (0x114F n62: a target other
// than #2172). This is its owner's choice, not the unit's play.
func keepBurst(p *Player) {
	br := p.bot.brain
	if p.hero.GUID != guidname.HeroHeavyAssault || p.bot.owner == nil || !p.hasBody || p.bodyScript == nil || br == nil || br.failed {
		return
	}
	gun := p.bodyScript.Comp.Running(heavyGun)
	if gun == nil {
		return
	}
	foe := expr.VarRef{Scope: expr.InstanceScope, ID: 2172}
	if target, ok := br.fireTarget(p.entity)(p.entity, 0); ok && target != 0 {
		if v := gun.FindVar(foe.Scope, foe.ID, false); v == nil || expr.ToEntity(v.Value()) != target {
			gun.WriteRestarting(foe, expr.Entity{ID: target})
		}
	}
}

func firesNow(comp *runtime.Component) bool {
	for _, inst := range comp.Instances() {
		for _, st := range inst.States() {
			if _, volley := st.H.(*nodes.WeaponVolley); volley && st.Active {
				return true
			}
		}
	}
	return false
}

// guards: the bot sees the player it guards.
func guards(c *botCtx) bool {
	o := c.m.chargeOf(c.p)
	return o != nil && c.m.sees(c.p, o)
}

func guardedPlayer(c *botCtx) *Player { return c.m.chargeOf(c.p) }

// leavesCharge reports whether the bodyguard is too far from its charge: it goes back before it does anything else.
func (m *Match) leavesCharge(p *Player) bool {
	o := m.chargeOf(p)
	return o != nil && p.mover != nil && flat(p.mover.Position, o.mover.Position) > chargeLeash
}

// roam is where an ally that roams goes.
type roam struct {
	at     [3]float64
	arrive float64
	first  bool // it stops for no fight on its way
	posted bool // it is the mode's objective, which it plays as a filler does
	// straight: no way of the map leads there, it walks straight on
	straight bool
	ok       bool
}

// roamOf is where an ally that roams goes now (heroBot.roams; the server's own design): to a downed player, to the escape ship, which leaves
// with every player aboard, and a support to the team mate worst off, before anything else. Then to the mode's objective; a mission's foes
// come before that. With none it is by its owner.
func (m *Match) roamOf(p *Player) roam {
	if p.bot.pocket && m.flown(p.mover.Parent()) && !m.shipDown() { // the ship flies with it aboard: it stands where it is
		return roam{at: p.mover.Position, arrive: postArrive, first: true, ok: true}
	}
	if !p.bot.roams {
		if o := m.chargeOf(p); o != nil && flat(o.mover.Position, archives.Cabin) <= cabinNear && m.shipDown() {
			return m.boarding(p)
		}
		return roam{}
	}
	at, support := p.mover.Position, p.hero.Role == "Support"
	var down, hurt *Player
	downDist, worst := math.Inf(1), healBelow
	for _, e := range m.players {
		if e == p || e.gone || !e.hasBody || e.mover == nil || p.hostileTo(e) {
			continue
		}
		d := flat(at, e.mover.Position)
		if m.combat.IsDead(e) {
			if m.downs(e) && d < downDist {
				down, downDist = e, d
			}
		} else if h := m.healthOf(e); support && d <= followReach && h < worst {
			hurt, worst = e, h
		}
	}
	switch {
	case down != nil:
		return roam{at: down.mover.Position, arrive: followArrive, first: true, ok: true}
	case m.waves != nil && m.objectivePhase(m.waves) == archives.PhaseDropship:
		return m.boarding(p)
	case hurt != nil && m.sees(p, hurt):
		return roam{at: hurt.mover.Position, arrive: followBehind, first: true, ok: true}
	case hurt != nil:
		return roam{at: hurt.mover.Position, arrive: followArrive, first: true, ok: true}
	}
	objective, has := m.objectiveGoal(p)
	if has && m.waves == nil {
		return roam{at: objective, arrive: driveArrive, posted: true, ok: true}
	}
	if !support {
		if foe, found := m.nearestFoe(p); found {
			return roam{at: foe, arrive: followArrive, ok: true}
		}
	}
	if has {
		return roam{at: objective, arrive: driveArrive, ok: true}
	}
	if o := p.bot.owner; o != nil && !o.gone && o.hasBody && o.mover != nil {
		return roam{at: o.mover.Position, arrive: followArrive, ok: true}
	}
	return roam{}
}

const cabinNear = 6.0 // metres from the cabin's middle to the terrace's edge

// boarding is the way into the escape ship: to the terrace's edge, and from there straight in once the ship is down. Its floor is no walkable
// ground of the map: a way searched to it ends on the quay below.
func (m *Match) boarding(p *Player) roam {
	at := p.mover.Position
	if m.shipDown() && flat(at, archives.Cabin) <= cabinNear && sameFloor(at, archives.Extraction) {
		return roam{at: archives.Cabin, arrive: postArrive, first: true, straight: true, ok: true}
	}
	return roam{at: archives.Extraction, arrive: postArrive / 2, first: true, ok: true}
}

// shipRespawnPoint has a team's bot that died while the escape ship waits come back beside it: its own place lies behind the doors that shut as
// the hold began, and the ship waits for every living player of the team with no time limit (0x105C n13 gives 0x1457 the time 0).
func (m *Match) shipRespawnPoint(p *Player) {
	if p.bot != nil && p.team == 0 && m.waves != nil && m.objectivePhase(m.waves) == archives.PhaseDropship {
		p.spawn.position = archives.Extraction
	}
}

// shipDown reports whether the escape ship has landed.
func (m *Match) shipDown() bool {
	if m.waves == nil || m.objects == nil || m.objectivePhase(m.waves) != archives.PhaseDropship {
		return false
	}
	for _, r := range m.objects.Runners {
		if r.Definition == guidname.EntityDropship && !r.Gone && r.Flown {
			return unitDist(r.Position, archives.DropshipOrigin) < 0.1
		}
	}
	return false
}

// nearestFoe is the place of the living foe nearest to the bot, seen or not, out of the rooms that hurt it; false with none.
func (m *Match) nearestFoe(p *Player) (at [3]float64, found bool) {
	best := math.Inf(1)
	for _, foe := range (madeHost{m}).Foes(p.entity) {
		facts, ok := (searchWorld{m}).Facts(foe)
		if !ok {
			continue
		}
		if d := unitDist(p.mover.Position, facts.Position); d < best && !m.inHostileRoom(p.team, facts.Position) {
			at, best, found = facts.Position, d, true
		}
	}
	return at, found
}
