// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// How a filler decides (docs/BOT-AI-NOTES.md): the server's own design, hand tuned, in three layers over what it senses.
//
// - teamSense is what its team knows, worked out a few times a second: who lives, whether there is a fight and who is ahead in it, who
// the team shoots, who has come for its backline, when it last spent an ultimate.
// - planRules choose what it is doing: each rule scores the bot's situation, the highest wins and the plan it is on counts for more,
// so a health on a line does not turn it round each tick. A new plan is a new rule and a case in Match.drive.
// - heroTactics say what it presses: for each hero a list of an ability's button and when it is worth pressing, the first that holds
// going. A new play is a line of the table. The AI graphs of the install press only primary and secondary fire, so everything else
// a filler does with its kit comes from here. A press goes through its own command, so its body's script takes it as a player's,
// which refuses it on cooldown as it would theirs.
//
// A filler sees positions and health as an overlay would: only its sight rays ask the map. Pressing what is not ready costs nothing, but
// each tactic waits for its every between presses, so that a bot does not hold a button down.

const (
	senseEvery     = 15  // ticks between looks at the team
	decideEvery    = 8   // ticks between a bot's decisions
	fightNear      = 25  // metres from the middle of the team's engaged bots that count as in the fight
	ultSpacing     = 6.0 // seconds between the ultimates of a team, unless it is losing the fight it is in
	ultLosing      = -2  // the advantage under which a fight is not worth an ultimate
	regroupBehind  = 2   // foes more than the team's living bots at which those out of the fight fall back
	regroupRing    = 22.0
	regroupMost    = 12.0 // seconds a fall back lasts at most
	regroupPause   = 15.0
	diveNear       = 8.0 // metres from a backline bot within which a foe has come for it
	focusBonus     = 0.15
	diverBonus     = 0.25
	flankerBonus   = 0.25
	planStick      = 0.15
	healNear       = 24.0 // metres to an ally a support heals
	allyNear       = 12.0
	healBelow      = 0.8
	healHold       = 24 // ticks a heal's aim holds
	aimWait        = 45 // ticks a press at someone waits for the aim to come round
	ultimateButton = 0x20
	abilityOne     = 0x08
	abilityTwo     = 0x10
	useButton      = 0x04
	meleeButton    = 0x800
)

// teamSense is what a team knows.
type teamSense struct {
	next               int
	alive, foes        int
	fight              bool
	fightAt            [3]float64
	strength, foePower float64 // the health shares of those in the fight
	advantage          float64
	focus              uint32
	divers             []uint32
	ultAt              int
	ultSpent           bool
	// botpost.go: the ground round the objective, and the team's wait and push
	plan                *teamPlan
	planning            bool
	planFound           chan *teamPlan
	planGoal            [3]float64
	hasPlanGoal         bool
	side                int
	pushing             bool
	stagedAt, pushedAt  int
	threat              bool
	onGoal, frontAlive  int
	teamSize            int
	gates               []botGate // botmove.go: the gates its fillers may take
	waves, waveGathered int
}

// senseOf is the team's sense, looked at again when it is due.
func (m *Match) senseOf(team int) *teamSense {
	if team < 0 || team > 1 {
		team = 0
	}
	s := &m.senses[team]
	// An FFA seat's lobby team is not an alliance in the match (Player.hostileTo).
	if m.maps.FreeForAll || m.tick < s.next {
		return s
	}
	s.next = m.tick + senseEvery
	s.alive, s.foes, s.strength, s.foePower, s.focus, s.fight = 0, 0, 0, 0, 0, false
	s.divers = s.divers[:0]
	var sum [3]float64
	engaged := 0
	var held [][2]uint32 // target, count
	for _, p := range m.players {
		if p.team != team || !p.hasBody || p.mover == nil || m.combat.IsDead(p) {
			continue
		}
		s.alive++
		if p.bot != nil && p.bot.brain != nil && p.bot.brain.target != 0 {
			engaged++
			at := p.mover.Position
			sum[0], sum[1], sum[2] = sum[0]+at[0], sum[1]+at[1], sum[2]+at[2]
			t := p.bot.brain.target
			found := false
			for i := range held {
				if held[i][0] == t {
					held[i][1]++
					found = true
				}
			}
			if !found {
				held = append(held, [2]uint32{t, 1})
			}
		}
	}
	most := uint32(0)
	for _, h := range held {
		if h[1] > most {
			s.focus, most = h[0], h[1]
		}
	}
	if engaged > 0 {
		s.fightAt = [3]float64{sum[0] / float64(engaged), sum[1] / float64(engaged), sum[2] / float64(engaged)}
		s.fight = true
	}
	for _, p := range m.players {
		if !p.hasBody || p.mover == nil || m.combat.IsDead(p) {
			continue
		}
		near := s.fight && flat(p.mover.Position, s.fightAt) <= fightNear
		if p.team == team {
			if near {
				s.strength += m.healthOf(p)
			}
			continue
		}
		s.foes++
		if near {
			s.foePower += m.healthOf(p)
		}
		for _, a := range m.players {
			if a.team == team && a.hasBody && a.mover != nil && !m.combat.IsDead(a) && classOf(a.hero.Name, a.hero.Role) == classBack && flat(a.mover.Position, p.mover.Position) <= diveNear {
				s.divers = append(s.divers, p.body)
				break
			}
		}
	}
	s.advantage = s.strength - s.foePower
	s.teamSize = 0
	for _, p := range m.players {
		if p.team == team && !p.gone {
			s.teamSize++
		}
	}
	if botTactics {
		m.stepTeamPlan(team, s)
		m.stepWave(team, s)
	}
	return s
}

// healthOf is the share of its full pools the player's own body has.
func (m *Match) healthOf(p *Player) float64 { return m.bodyHealth(p.body) }

// bodyHealth is the share of its full pools a body has, 1 for one without pools.
func (m *Match) bodyHealth(body uint32) float64 {
	if v := m.combat.Vitals(body); v != nil && v.MostTotal() > 0 {
		return v.Total() / v.MostTotal()
	}
	return 1
}

// botCtx is what a decision looks at.
type botCtx struct {
	m              *Match
	p              *Player
	skill          *botSkill
	team           *teamSense
	class          botClass
	was            botPlan
	health         float64
	hasPack        bool
	mayRegroup     bool
	mayCover       bool
	hasTarget      bool
	visible        bool
	targetDist     float64
	targetHealth   float64
	foesNearTarget int // foes within 8 m of the target, it too
	foesNear       int // foes within 12 m of the bot
	alliesLow      int // allies within allyNear (it too) under half their health
	lowest         *Player
	fallen         *Player // the nearest dead teammate within reviveNear, for Resurrect
	revive         *Player // the dead teammate to walk to (reviveGoal)
	lowestHealth   float64
	ultReady       bool
	foeUlt         bool // an enemy ultimate it has reacted to was spent near it (botevents.go)
}

// senseBot is the bot's situation now.
func (m *Match) senseBot(p *Player) *botCtx {
	mi := m.mindOf(p)
	c := &botCtx{m: m, p: p, skill: p.bot.skill(), team: m.senseOf(p.team), class: classOf(p.hero.Name, p.hero.Role), was: mi.plan, health: m.healthOf(p), lowestHealth: 1, targetDist: math.Inf(1), targetHealth: 1}
	at := p.mover.Position
	var target [3]float64
	if br := p.bot.brain; br != nil && !br.failed && br.target != 0 {
		c.hasTarget, c.visible = true, mi.visible
		if facts, ok := (searchWorld{m}).Facts(br.target); ok {
			target = facts.Position
			c.targetDist = flat(at, target)
			if v := m.combat.Vitals(br.target); v != nil && v.MostTotal() > 0 {
				c.targetHealth = v.Total() / v.MostTotal()
			}
		}
	}
	if c.health < 0.5 {
		c.alliesLow++
	}
	fallenDist := reviveNear
	for _, e := range m.players {
		if e == p || !e.hasBody || e.mover == nil {
			continue
		}
		d := flat(at, e.mover.Position)
		if m.combat.IsDead(e) {
			if !p.hostileTo(e) && d <= fallenDist {
				c.fallen, fallenDist = e, d
			}
			continue
		}
		if p.hostileTo(e) {
			if d <= allyNear {
				c.foesNear++
			}
			if c.hasTarget && flat(target, e.mover.Position) <= 8 {
				c.foesNearTarget++
			}
			continue
		}
		h := m.healthOf(e)
		if d <= allyNear && h < 0.5 {
			c.alliesLow++
		}
		if d <= healNear && h < c.lowestHealth {
			c.lowest, c.lowestHealth = e, h
		}
	}
	if o := m.hurtCharge(p); o != nil && flat(at, o.mover.Position) <= healNear {
		c.lowest, c.lowestHealth = o, m.healthOf(o)
	}
	if script := p.bodyScript; script != nil && script.UltCost() > 0 {
		c.ultReady = ultCharge(script) >= script.UltCost()
	}
	c.foeUlt = m.foeUltNear(c)
	return c
}

// planRule scores a plan for a situation; 0 or less: it is not on offer.
type planRule struct {
	plan  botPlan
	score func(c *botCtx) float64
}

// planRules are the plans a filler chooses among.
var planRules = []planRule{
	{planRetreat, func(c *botCtx) float64 {
		limit := c.skill.retreat
		if c.was == planRetreat {
			limit = c.skill.recovered
		}
		if c.skill.retreat > 0 && c.hasPack && c.health < limit {
			return 1
		}
		return 0
	}},
	{planRevive, func(c *botCtx) float64 {
		if c.revive != nil {
			return 0.96 // over a fight or a cover it is in (planStick); hurt, it goes back first
		}
		return 0
	}},
	{planCover, func(c *botCtx) float64 {
		limit := coverBelow
		if c.was == planCover {
			limit = coverBack
		}
		if c.mayCover && c.health < limit && c.hasTarget {
			return 0.8
		}
		return 0
	}},
	{planFight, func(c *botCtx) float64 {
		if c.hasTarget {
			return 0.7
		}
		return 0
	}},
	{planRegroup, func(c *botCtx) float64 {
		if c.mayRegroup && c.team != nil && c.skill.strafe > 0 && c.team.foes-c.team.alive >= regroupBehind {
			return 0.4
		}
		return 0
	}},
	{planObjective, func(*botCtx) float64 { return 0.1 }},
}

// choosePlan is the plan the rules give.
func choosePlan(c *botCtx) botPlan {
	best, bestScore := planObjective, math.Inf(-1)
	for _, r := range planRules {
		score := r.score(c)
		if score <= 0 {
			continue
		}
		if r.plan == c.was {
			score += planStick
		}
		if score > bestScore {
			best, bestScore = r.plan, score
		}
	}
	return best
}

// decidePlan is choosePlan of a situation told in full.
func decidePlan(s *botSkill, was botPlan, health float64, hasPack, hasTarget bool) botPlan {
	return choosePlan(&botCtx{skill: s, was: was, health: health, hasPack: hasPack, hasTarget: hasTarget})
}

// fallback is where a bot falls back to from an objective: the far side of it from the enemy, regroupRing off. false for no such place.
func (m *Match) fallback(p *Player, goal [3]float64) ([3]float64, bool) {
	mi := m.mindOf(p)
	if mi.hasFallback && flat(mi.fallbackBase, goal) <= postMoved {
		return mi.fallbackAt, mi.fallbackOK
	}
	mi.hasFallback, mi.fallbackBase, mi.fallbackOK = true, goal, false
	front, ok := m.teamFront(p)
	grid := m.navigation()
	if !ok || grid == nil || flat(front, goal) < 1 {
		return mi.fallbackAt, false
	}
	away := math.Atan2(goal[0]-front[0], goal[2]-front[2])
	want := [3]float64{goal[0] + math.Sin(away)*regroupRing, goal[1], goal[2] + math.Cos(away)*regroupRing}
	voxel, found := grid.Nearest(f32x3(want))
	if !found {
		return mi.fallbackAt, false
	}
	point := voxel.Point()
	mi.fallbackAt = [3]float64{float64(point[0]), float64(point[1]), float64(point[2])}
	mi.fallbackOK = !m.inHostileRoom(p.team, mi.fallbackAt)
	return mi.fallbackAt, mi.fallbackOK
}

// targetBonus is what taking the foe is worth over its plain score, by what the team is doing and the bot's part.
func (m *Match) targetBonus(p *Player, foe uint32) float64 {
	s, bonus := m.senseOf(p.team), 0.0
	if foe == s.focus {
		bonus += focusBonus // the team's fire goes where the team's fire goes
	}
	class := classOf(p.hero.Name, p.hero.Role)
	for _, d := range s.divers {
		if d == foe && class != classFlank {
			bonus += diverBonus // peel for the backline
			break
		}
	}
	if class == classFlank {
		for _, e := range m.players {
			if e.body == foe {
				if classOf(e.hero.Name, e.hero.Role) == classBack {
					bonus += flankerBonus // what a flanker goes round for
				}
				break
			}
		}
	}
	return bonus
}

// tactic is one play of a hero's kit.
type tactic struct {
	name   string
	button int
	every  float64                 // seconds it waits after a press
	hold   int                     // ticks the button is held (0: a tap)
	level  int                     // the lowest level that plays it (0: every level)
	ult    bool                    // the team's ultimate economy has a say
	when   func(c *botCtx) bool    // whether it is worth pressing now
	aim    func(c *botCtx) *Player // whom to face while it is held; nil: its aim stays
	// answer says an ultimate that answers one (foeUlt): the team's economy does not hold it back, as an answer that waits is no answer
	answer bool
	// then is the combo the press starts (botCombos): the steps that follow it on the same target, from thenLevel up
	then      []comboStep
	thenLevel int
	revives   bool      // it is at a dead team mate: the bot walks to one while it is ready (planRevive)
	steer     *steering // botsteer.go: what it does with the body or pet the press gives it; nil: nothing
}

// comboStep is one press of a combo: after so many ticks from the step before, while the target the combo began on is still held and within
// reach, else the combo ends. Between steps the bot aims and fires as it would.
type comboStep struct {
	name   string
	button int
	after  int     // ticks after the step before was pressed
	hold   int     // ticks it is held (0: a tap)
	within float64 // metres the target must be within (0: any)
}

// botCombos is the combos' switch: the simulator turns them off to compare (OW_SIM_OFF=combos).
var botCombos = true

func answersUlt(c *botCtx) bool { return c.foeUlt }

func foeUltOr(when func(*botCtx) bool) func(*botCtx) bool {
	return func(c *botCtx) bool { return c.foeUlt && (c.hasTarget || c.foesNear > 0) || when(c) }
}

func selfBelow(share float64) func(*botCtx) bool {
	return func(c *botCtx) bool { return c.health < share && (c.hasTarget || c.foesNear > 0) }
}

func targetBetween(near, far float64) func(*botCtx) bool {
	return func(c *botCtx) bool { return c.visible && c.targetDist >= near && c.targetDist <= far }
}

func foesAtTarget(n int, within float64) func(*botCtx) bool {
	return func(c *botCtx) bool { return c.visible && c.foesNearTarget >= n && c.targetDist <= within }
}

func alliesLowNear(n int) func(*botCtx) bool { return func(c *botCtx) bool { return c.alliesLow >= n } }

func inFight(c *botCtx) bool {
	return c.hasTarget && (c.m.maps.FreeForAll || c.team.fight)
}

func allyBelow(share float64) func(*botCtx) bool {
	return func(c *botCtx) bool { return c.lowest != nil && c.lowestHealth < share && c.m.sees(c.p, c.lowest) }
}

func lowestAlly(c *botCtx) *Player { return c.lowest }

func fallenAlly(c *botCtx) *Player { return c.fallen }

// lowestBetween: the ally worst off is in sight and this far away.
func lowestBetween(least, most float64) func(*botCtx) bool {
	return func(c *botCtx) bool {
		if c.lowest == nil {
			return false
		}
		d := flat(c.p.mover.Position, c.lowest.mover.Position)
		return d >= least && d <= most && c.m.sees(c.p, c.lowest)
	}
}

// sees reports whether the bot's eye sees the ally's middle.
func (m *Match) sees(p, ally *Player) bool {
	at, to := p.mover.Position, ally.mover.Position
	return m.botSight(p, ally.body, [3]float64{at[0], at[1] + eyeHeight(p), at[2]}, [3]float64{to[0], to[1] + zoneHeight, to[2]}, true)
}

// needsHeal: an ally is hurt enough to heal, a bodyguard's own charge as soon as it is hurt, and so any for one that roams.
func needsHeal(c *botCtx) bool {
	if c.lowest != nil && (c.p.bot.roams || c.lowest == c.m.chargeOf(c.p)) {
		return allyBelow(chargeHealBelow)(c)
	}
	return allyBelow(healBelow)(c)
}

func heal(button int) tactic {
	return tactic{name: "heal", button: button, every: 0, hold: healHold, when: needsHeal, aim: lowestAlly}
}

// heroTactics (botheroes.go, from data/bot_heroes.json) are the heroes' plays, first that holds first. Which button is which ability is
// the hero's own (0x08 its first, 0x10 its second, 0x20 its ultimate, 0x02 its secondary fire).

// ultAllowed is the team's ultimate economy: only in a fight worth one, and not one on another's heels unless the fight is going against
// it and the team has nothing to lose by it. The lowest level does not think about it.
func (c *botCtx) ultAllowed() bool {
	if !c.ultReady {
		return false
	}
	if c.skill.strafe == 0 || c.m.maps.FreeForAll {
		return c.hasTarget
	}
	if !c.team.fight || c.team.advantage < ultLosing {
		return false
	}
	return !c.team.ultSpent || float64(c.m.tick-c.team.ultAt)*world.TickSeconds >= ultSpacing
}

// runTactics presses what the bot's hero is worth pressing now, through its command of the tick.
func (m *Match) runTactics(p *Player, c *commands.Command, tick int) {
	s := p.bot.skill()
	if s == nil || !p.hasBody || p.mover == nil || !m.fillerMayFight(p) || m.combat.IsDead(p) {
		return
	}
	mi := m.mindOf(p)
	if tick < mi.pressUntil {
		m.holdPress(p, mi, c, s)
		return
	}
	mi.pressAim = nil
	if mi.tried.name != "" && (tick >= mi.tried.at || mi.combo != nil && tick >= mi.comboAt) {
		m.checkPress(p, mi, tick)
	}
	if mi.steer != nil {
		return
	}
	if mi.combo != nil {
		m.stepCombo(p, mi, c, s, tick)
		return // a combo's steps go before the table's, which it does not look at while it runs
	}
	list := heroTactics[p.hero.Name]
	if len(list) == 0 || tick < mi.nextTactic {
		return
	}
	mi.nextTactic = tick + decideEvery
	ctx := m.senseBot(p)
	graphButtons := m.heroGraphActionMask(p)
	away := m.leavesCharge(p)
	for i := range list {
		t := &list[i]
		if away && (t.aim == nil || t.aim(ctx) != m.chargeOf(p)) {
			continue // a bodyguard on its way back starts nothing but its charge's heals
		}
		if t.button&graphButtons != 0 || t.level > p.bot.level || tick < mi.tacticAt[t.name] || (t.ult && !(t.answer && ctx.ultReady) && !ctx.ultAllowed()) || !t.when(ctx) {
			continue
		}
		if mi.tacticAt == nil {
			mi.tacticAt = map[string]int{}
		}
		mi.tacticAt[t.name] = tick + int(t.every/world.TickSeconds)
		if t.ult && !m.maps.FreeForAll {
			ctx.team.ultSpent, ctx.team.ultAt = true, tick
		}
		if t.answer {
			m.events.Answered++
		}
		mi.note(t.name)
		mi.tried = triedPress{name: t.name, button: t.button, at: tick + missedAfter, runs: m.abilityRuns(p, t.button), ult: t.ult}
		if botCombos && len(t.then) > 0 && p.bot.level >= t.thenLevel && p.bot.brain != nil && p.bot.brain.target != 0 {
			mi.combo, mi.comboStep, mi.comboAt, mi.comboTarget = t.then, 0, tick+t.then[0].after, p.bot.brain.target
		}
		var at *Player
		if t.aim != nil {
			at = t.aim(ctx)
		}
		m.pressAt(p, mi, c, s, t.button, at, t.hold, tick)
		mi.pressYields = t.every == 0
		if t.ult && at == nil && mi.tried.runs >= 0 {
			mi.pressAgain, mi.pressUntil = tick, tick+aimWait
		}
		m.startSteer(p, mi, t.steer, tick)
		return
	}
}

// triedPress is a tactic's press whose ability has still to show that it began.
type triedPress struct {
	name             string
	button, at, runs int // runs: abilityRuns before the press
	ult              bool
}

const (
	missedAfter = aimWait + 20 // ticks after a press by when its ability has begun
	missedRetry = 31           // ticks until a tactic whose press began nothing may press again
	reviveNear  = 5.0          // metres Resurrect reaches
)

const (
	reviveWalk  = 15.0 // metres to a dead team mate a bot walks to revive it
	reviveFoes  = 1    // living enemies near the body at most
	reviveSafe  = 0.5  // its own health at least
	reviveMost  = 8.0  // seconds it tries
	reviveCast  = 3.0  // seconds from the press until the revive is done
	revivePause = 10.0 // seconds before it tries again
)

// reviveGoal is the nearest dead team mate a bot with a ready revive (tactic.revives) walks to: near, on its floor, with safe ground
// under it (a body that falls into a pit leads her over the edge), and with few enemies by it.
func (m *Match) reviveGoal(p *Player, health float64) *Player {
	mi := m.mindOf(p)
	ready := slices.ContainsFunc(heroTactics[p.hero.Name], func(t tactic) bool {
		waits := float64(mi.tacticAt[t.name]-m.tick) * world.TickSeconds
		return t.revives && (waits <= 0 || waits > t.every-reviveCast) // it stays while the revive runs
	})
	if !ready || !botTactics || m.tick < mi.noRevive || health < reviveSafe {
		return nil
	}
	var best *Player
	near := reviveWalk
	for _, e := range m.players {
		if e == p || p.hostileTo(e) || !e.hasBody || e.mover == nil || !m.combat.IsDead(e) || !sameFloor(p.mover.Position, e.mover.Position) {
			continue
		}
		d := flat(p.mover.Position, e.mover.Position)
		if d > near || m.inHostileRoom(p.team, e.mover.Position) || !m.reviveGround(e.mover) {
			continue
		}
		foes := 0
		for _, f := range m.players {
			if p.hostileTo(f) && f.hasBody && f.mover != nil && !m.combat.IsDead(f) && flat(f.mover.Position, e.mover.Position) <= allyNear {
				foes++
			}
		}
		if foes <= reviveFoes {
			best, near = e, d
		}
	}
	return best
}

// reviveGround reports whether a bot can stand by a dead body: the floor it lies on does not kill, and one still in the air falls to safe
// ground (bodySafeGround, whose depth refuses floors a kill volume lies close under).
func (m *Match) reviveGround(body *mover.Mover) bool {
	if body.Airborne() {
		return m.bodySafeGround(body.Position)
	}
	return m.inKillMarker(body.Position) == "" && m.clipOverMarker(body.Position) == ""
}

// goesToRevive reports whether a bot whose AI graph has the walk leaves it to go to a team mate it can revive: the graph names no such place.
func (m *Match) goesToRevive(p *Player) bool {
	if p.bot.skill() == nil || p.mover == nil || !m.fillerMayFight(p) || m.reviveGoal(p, m.healthOf(p)) == nil {
		if mi := p.bot.mind; mi != nil && mi.plan == planRevive {
			mi.plan, mi.nextPlan = planObjective, 0 // over: the next one begins its own time (reviveMost)
		}
		return false
	}
	return m.planFor(p) == planRevive
}

// checkPress gives a tactic back its turn when its press began no ability (another one was still running, as Doomfist's slam is under
// his uppercut), and drops the combo that press was to open.
func (m *Match) checkPress(p *Player, mi *botMind, tick int) {
	t := mi.tried
	mi.tried = triedPress{}
	if t.runs < 0 || m.tookPress(p, t) {
		return
	}
	mi.tacticAt[t.name] = tick + missedRetry
	mi.combo = nil
	if t.ult {
		m.senseOf(p.team).ultSpent = false // the next one need not wait for it
	}
}

// tookPress reports whether an ability on the press's button took it: one began since, or one runs, which counts no new start. Sigma's
// barrier runs from its first press on, and a press again calls it back.
func (m *Match) tookPress(p *Player, t triedPress) bool {
	_, script := p.steered()
	runs, running := abilitiesOn(script, t.button)
	return running || runs != t.runs
}

// abilityRuns counts how often the abilities on a button of the bot's body began; -1 when none is on it.
func (m *Match) abilityRuns(p *Player, button int) int {
	_, script := p.steered()
	runs, _ := abilitiesOn(script, button)
	return runs
}

// abilitiesOn counts how often the abilities on a button of a body began, -1 when none is on it, and tells whether one runs.
func abilitiesOn(script *driver.BodyScript, button int) (runs int, running bool) {
	if script == nil {
		return -1, false
	}
	runs = -1
	for _, inst := range script.Comp.Instances() {
		for _, st := range inst.States() {
			a, ok := st.H.(*nodes.Ability)
			if !ok || !st.Active {
				continue
			}
			if bit, known := driver.ButtonBit(a.MatrixButton()); known && bit == button {
				runs, running = max(runs, 0)+a.MatrixStarts(), running || a.Flags&nodes.AbilityRunning != 0
			}
		}
	}
	return runs, running
}

// abilitiesCool reports whether every ability on a button of a body is on cooldown, so that a press starts none (nodes.Ability canStart).
func abilitiesCool(script *driver.BodyScript, button int) bool {
	if script == nil {
		return false
	}
	cools := false
	for _, inst := range script.Comp.Instances() {
		for _, st := range inst.States() {
			a, ok := st.H.(*nodes.Ability)
			if !ok || !st.Active {
				continue
			}
			if bit, known := driver.ButtonBit(a.MatrixButton()); known && bit == button {
				if a.CooldownLeft() <= 0 {
					return false
				}
				cools = true
			}
		}
	}
	return cools
}

// stepCombo presses the combo's next step when it is due, or ends the combo when its target is lost, dead or out of the step's reach.
func (m *Match) stepCombo(p *Player, mi *botMind, c *commands.Command, s *botSkill, tick int) {
	if tick < mi.comboAt {
		return
	}
	step := &mi.combo[mi.comboStep]
	br := p.bot.brain
	end := br == nil || br.target != mi.comboTarget || !mi.visible
	if !end && step.within > 0 {
		facts, ok := searchWorld{m}.Facts(mi.comboTarget)
		end = !ok || flat(p.mover.Position, facts.Position) > step.within
	}
	if end {
		mi.combo = nil
		mi.nextTactic = tick // the table looks again at once
		return
	}
	mi.pressButtons, mi.pressUntil = step.button, tick+max(step.hold, tacticTap)
	mi.note(step.name)
	if mi.comboStep++; mi.comboStep >= len(mi.combo) {
		mi.combo = nil
		mi.nextTactic = mi.pressUntil
	} else {
		mi.comboAt = tick + mi.combo[mi.comboStep].after
	}
	m.holdPress(p, mi, c, s)
}

// tacticTap is the ticks a tap of a button lasts.
const tacticTap = 3

// pressAt presses a button for hold ticks (a tap for 0), at someone when at names them: then it first turns to them, for up to aimWait.
func (m *Match) pressAt(p *Player, mi *botMind, c *commands.Command, s *botSkill, button int, at *Player, hold, tick int) {
	mi.pressButtons, mi.pressAim, mi.pressBy, mi.pressAgain = button, at, 0, 0
	mi.pressDead = at != nil && m.combat.IsDead(at)
	mi.pressYields = false
	mi.pressHold = max(hold, tacticTap)
	mi.pressUntil = tick + mi.pressHold
	if at != nil && hold == 0 { // a held one (a heal's beam) works while it turns
		mi.pressBy = tick + aimWait
		mi.pressUntil = mi.pressBy
	}
	m.holdPress(p, mi, c, s)
}

// pressAimStands reports whether who the press is at is still there to face, dead as at the press's start for Resurrect, alive else.
func (m *Match) pressAimStands(mi *botMind) bool {
	at := mi.pressAim
	return at != nil && at.hasBody && at.mover != nil && m.combat.IsDead(at) == mi.pressDead
}

// holdPress puts the press on the command, its aim too when it has one.
func (m *Match) holdPress(p *Player, mi *botMind, c *commands.Command, s *botSkill) {
	if ally := mi.pressAim; m.pressAimStands(mi) {
		at := p.mover.Position
		eye := [3]float64{at[0], at[1] + eyeHeight(p), at[2]}
		to := ally.mover.Position
		wantYaw, wantPitch := wayAngles(eye, [3]float64{to[0], to[1] + zoneHeight, to[2]})
		dt := mi.turnTime(m.tick)
		yaw, pitch := skilledTurn(s, float64(p.mover.Yaw)*2*math.Pi/65536, -float64(p.mover.Pitch)*2*math.Pi/65536, wantYaw, wantPitch, 0, 0, dt)
		c.Yaw, c.Pitch = commandAngles(yaw, pitch)
		c.Buttons = 0 // what it aimed to shoot at is not who it faces now
		if mi.pressBy != 0 {
			dist := math.Sqrt((to[0]-eye[0])*(to[0]-eye[0]) + (to[1]+zoneHeight-eye[1])*(to[1]+zoneHeight-eye[1]) + (to[2]-eye[2])*(to[2]-eye[2]))
			if m.tick < mi.pressBy && !onTarget(s, math.Remainder(wantYaw-yaw, 2*math.Pi), wantPitch-pitch, pitch, dist) {
				return
			}
			mi.pressBy, mi.pressUntil = 0, m.tick+mi.pressHold
		}
		c.Buttons = mi.pressButtons
		return
	}
	if mi.pressBy != 0 { // who it turned to died (or, for Resurrect, lives again) before it faced them
		mi.pressAim, mi.pressBy, mi.pressUntil = nil, 0, m.tick
		return
	}
	if mi.pressAgain != 0 && !m.pressesAgain(p, mi, c) {
		return
	}
	c.Buttons |= mi.pressButtons
}

// note counts a tactic's presses for the simulator and the trace.
func (mi *botMind) note(name string) {
	if mi.pressed == nil {
		mi.pressed = map[string]int{}
	}
	mi.pressed[name]++
}

// attackButtons is what the hero presses to hurt a target this far away. The AI definition's engage state names one input for nearly every
// hero, which its fire control maps to secondary fire (0x1853: 0x250 -> 29): MEASURED, an Ashe held her sights up for 2576 ticks and fired
// none, a Winston and a D.Va held the wrong button, a Reinhardt his shield. So a skilled filler's attack is this table's, not that input's.
func attackButtons(hero string, distance float64, tick int) int {
	switch heroAttacks[hero] {
	case attackMeleeShield: // the hammer's reach, the shield until then
		if distance <= meleeReach {
			return commands.Fire
		}
		return commands.Secondary
	case attackMelee:
		if distance <= meleeReach {
			return commands.Fire
		}
		return 0
	case attackScoped: // through the scope: held up, with a shot when it has steadied
		if tick%scopedEvery < tacticTap {
			return commands.Secondary | commands.Fire
		}
		return commands.Secondary
	case attackBow: // drawn, then let go
		if tick%drawEvery < drawEvery-drawRelease {
			return commands.Fire
		}
		return 0
	case attackTouch:
		if distance <= pinReach {
			return commands.Fire
		}
		return 0
	case attackSecondary: // a primary that heals, a secondary that hurts
		return commands.Secondary
	}
	return commands.Fire
}

const (
	meleeReach  = 5.0 // metres of a hammer's or a flail's swing
	scopedEvery = 45  // ticks between a scoped hero's shots
	drawEvery   = 56  // ticks of a bow's draw and release
	drawRelease = 6
)
