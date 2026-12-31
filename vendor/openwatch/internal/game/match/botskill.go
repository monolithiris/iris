// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"slices"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// A filler's skill (Play vs AI): how well it aims, picks its target and looks after itself, by its level (heroBot.level).
//
// The server's own design, not the stock server's: its AI is not in the client, and no asset reads a Versus AI level for a bot's
// behaviour (fill.go, gap-sv3), so no number here is MEASURED. They are hand tuned, to be changed by playing against them. A filler
// sees no more than a player would: it reacts late to a new target, its picture of the target runs behind, it has no idea where a
// target goes behind a wall, and its aim wanders, so its misses are real ones through the shots' own hit tests.
//
// What it decides is a small tree (decidePlan): go back for health when hurt, else fight what it sees, else the objective. Abilities
// and an aim its graphs give stay its graphs'. A test command's bot has no skill (heroBot.skill) and aims as before (aimEngaged).

// botSkill is a level's numbers. Times are in seconds, angles in radians, health in shares of its full pools.
type botSkill struct {
	reaction   float64 // from taking a new target to the first turn toward it or shot at it
	perception float64 // how far behind the target's place the bot's picture of it runs
	turnRate   float64 // the fastest its aim turns, radians a second (its AI's own rates cap this too)
	track      float64 // how fast its aim closes on the point it wants, per second
	wander     float64 // the spread of its aim's slow drift
	fireCone   float64 // how far off the point it wants its aim may be for it to press fire
	anticipate float64 // the share of its picture's lag it makes up by going on along the target's way: what it cannot make up is a turn
	lead       float64 // the share of a projectile's flight it aims ahead of a moving target
	grace      float64 // how long it keeps a target it lost sight of, aiming at where it last saw it
	hold       float64 // how long it stays on a target before a better one may take it
	margin     float64 // how much better (targetScore) another target must be to take it
	retreat    float64 // the health under which it goes for a pack (0: it never does)
	recovered  float64 // the health at which it stops going for one
	strafe     float64 // the longest it strafes one way while it fights (0: it does not strafe, it walks on)
	angles     float64 // the weight it gives a spot's angle and corner (spotScoreBy): 0 stands where its part stands, at no angle
}

func deg(d float64) float64 { return d * math.Pi / 180 }

// botSkills are the levels 1 to 3.
var botSkills = [3]botSkill{
	{reaction: 0.45, perception: 0.20, turnRate: deg(200), track: 10, wander: deg(3.0), fireCone: deg(6), anticipate: 0.2, lead: 0.5, grace: 0.25, hold: 1.5, margin: 0.30, angles: 0},
	{reaction: 0.28, perception: 0.12, turnRate: deg(360), track: 14, wander: deg(1.5), fireCone: deg(3.5), anticipate: 0.6, lead: 0.85, grace: 0.6, hold: 1.0, margin: 0.20, retreat: 0.35, recovered: 0.65, strafe: 1.4, angles: 1},
	{reaction: 0.16, perception: 0.08, turnRate: deg(600), track: 24, wander: deg(1.0), fireCone: deg(2), anticipate: 0.75, lead: 1, grace: 1.0, hold: 0.6, margin: 0.12, retreat: 0.40, recovered: 0.75, strafe: 0.9, angles: 1},
}

const (
	wanderSeconds = 0.35 // how long the aim's drift takes to change
	targetWidth   = 0.5  // metres from a target's middle that count as on it, whatever the cone says
	maxPitch      = 1.55 // radians up or down its aim goes
	pictureTicks  = 32   // ticks of a target's places a bot keeps: more than the longest perception
	speedTicks    = 6    // ticks its picture's speed is taken over
	fastestTarget = 30.0 // m/s over which two places are a teleport, not a speed
	packReach     = 40.0 // metres to the farthest pack a filler goes back for
	packArrive    = 0.3  // metres from a pack's middle where its walk ends
	retreatMost   = 12.0 // seconds a walk back for health lasts at most: a pack it cannot reach or cannot take must not hold it
	retreatPause  = 10.0 // seconds after that before it goes back for one again
	fightReach    = 15.0 // metres within which it stops to fight when its AI's states name no reach
	fightShare    = 0.7  // the share of its AI's reach within which it stops to fight
	stoodReach    = 1.2  // times its reach a target it stopped for may go before it walks on: at the reach alone it stopped and walked by turns
	strafeRoom    = 1.5  // metres its strafing may take it off its place before it walks back
	strafeLook    = 1.0  // metres to the side it looks before it strafes
	strafeTurn    = 19   // ticks (0.3 s) from a turn at a wall before another wall turns it back
	strafeDrop    = 1.5  // metres under its feet the floor there may be
	strafeChest   = 1.0  // the height at which it looks for a wall there
	scanHolding   = 8    // ticks between looks for a better target while it holds one it sees
	scanIdle      = 4    // ticks between looks for a target while it holds none
	maxAimStep    = 0.1  // seconds of turning one update may make up
)

// botPlan is what a filler is doing.
type botPlan int

const (
	planObjective botPlan = iota
	planFight
	planRetreat
	planRegroup
	planCover
	planRevive // to a dead team mate, for a hero that revives one
)

// heroChanged forgets the old hero's presses and when its abilities are due: a press judged on the new hero looks as if it began nothing, which
// lets the team spend a second ultimate at once (checkPress), and the new hero's abilities would wait in the old one's slots.
func (mi *botMind) heroChanged() {
	if mi == nil {
		return
	}
	mi.tried, mi.cast, mi.steer, mi.pressAgain = triedPress{}, triedPress{}, nil, 0
	mi.tacticAt, mi.castAt = nil, nil
}

// botMind is what a filler keeps from tick to tick.
type botMind struct {
	rng                                                    *rand.Rand // its own, so that its aim takes nothing from the match's random numbers
	plan                                                   botPlan
	retreated                                              int // the tick its walk back for health began
	noPacks                                                int // the tick until which it goes back for none (retreatMost)
	took                                                   int // the tick it took its target
	seen                                                   int // the tick it last saw it
	visible                                                bool
	lastSaw                                                optional[[3]float64]     // where it last saw any foe (holdBurst)
	picture                                                [pictureTicks][3]float64 // the target's feet as it saw them, newest at pictureLen-1 modulo the size
	pictureLen                                             int
	pictureAt                                              [pictureTicks]int // the ticks of its places
	nextScan                                               int               // the tick of its next look for a better target
	nextPlan, nextTactic, pressUntil, pressButtons         int               // botdecide.go: when it decides again, what it presses until when
	pressAim                                               *Player
	combo                                                  []comboStep // botdecide.go: the combo it is in, the step it is at, when it is due, on whom
	comboStep, comboAt                                     int
	comboTarget                                            uint32
	tacticAt, pressed                                      map[string]int
	castAt                                                 map[int]int // botgraphaction.go: when each fire-control slot may press again
	cast                                                   triedPress  // botgraphaction.go: the last cast's press, for castSlot
	castSlot                                               int
	tried                                                  triedPress // botdecide.go: the last tactic's press
	pressAgain                                             int        // botsteer.go: the tick an ultimate's press began, which repeats until it begins; 0: none
	steer                                                  *steering  // botsteer.go: what it steers for, since the press of tried
	steerScript                                            *driver.BodyScript
	steerButton, steerRuns, steerUntil                     int
	steerDrive                                             *botDrive // the way of the pet it steers
	travel                                                 moveState // botmove.go
	pressDead                                              bool      // the press is at a dead teammate (Resurrect)
	pressYields                                            bool      // the press is one its tactic begins again at once (a heal): a cast goes before it
	pressHold, pressBy                                     int       // holdPress: how long a press at someone lasts, and when it stops waiting for the aim
	regrouped, noRegroup                                   int
	hasFallback, fallbackOK                                bool
	fallbackAt, fallbackBase                               [3]float64
	hasPost, postRolled                                    bool // botrole.go: where it stands
	post, postBase                                         [3]float64
	postArrive, postTurn                                   float64
	postTick                                               int
	spotPlan                                               *teamPlan // botpost.go: the plan its spot is from
	spotBad                                                map[int]bool
	quietFrom                                              int // the tick it last walked to its post or took another (quietAtPost)
	hasSpot, spotStaging, spotCorner                       bool
	spotIndex, spotUntil, postBestTick, postWalked, gaveUp int
	spotCover                                              [3]float64
	postBest                                               float64
	joining                                                bool
	walkingTo                                              [3]float64
	walkingArrive                                          float64
	walkingOK                                              bool
	keptBack, strandedAt                                   int
	joinFrom                                               int
	wasDead                                                bool
	covered, noCover                                       int
	reviving, noRevive                                     int        // when it set out to revive, and until when it does not again
	reviveAt                                               *Player    // whom
	aimed                                                  int        // the tick it last aimed
	stepped                                                int        // the tick of its last command
	traceNext                                              int        // botTrace: the tick of its next line
	drift                                                  [2]float64 // the aim's wander, yaw and pitch
	strafeRight                                            int        // +127 or -127
	fightsAt                                               bool       // it fought at the place it walks to (drive)
	stoodAt                                                uint32     // the target it stopped to fight (stopsToFight)
	strafeUntil                                            int        // the tick it turns the other way
	strafeTurned                                           int        // the tick a wall or an edge last turned it
	traceAt                                                [3]float64 // botTrace: where it last was a metre from, and when
	traceMoved                                             int
	traceFired                                             int // botTrace: the tick of its last command with a button
}

// skill is the bot's level's numbers; nil for a bot that is no filler and no bodyguard, which plays at the best. A filler with no level (a match no card gave an AI team) plays at
// the middle one.
func (b *heroBot) skill() *botSkill {
	if !b.skilled() {
		return nil
	}
	if b.level >= 1 && b.level <= len(botSkills) {
		return &botSkills[b.level-1]
	}
	return &botSkills[1]
}

func (m *Match) mindOf(p *Player) *botMind {
	if p.bot.mind == nil {
		p.bot.mind = &botMind{rng: rand.New(rand.NewSource(int64(p.entity))), strafeRight: 127}
	}
	return p.bot.mind
}

// turnTime is how long a turn of the aim at this tick may take, in seconds: the time since the bot's last turn or command, which is over a
// tick when a server under load left some out. The time it had nothing to turn to does not count, or it would turn 60 degrees at once.
func (mi *botMind) turnTime(tick int) float64 {
	last := max(mi.aimed, mi.stepped)
	mi.aimed = tick
	return max(world.TickSeconds, min(float64(tick-last)*world.TickSeconds, maxAimStep))
}

// see adds the target's place to the bot's picture.
func (mi *botMind) see(tick int, at [3]float64) {
	mi.picture[mi.pictureLen%pictureTicks] = at
	mi.pictureAt[mi.pictureLen%pictureTicks] = tick
	mi.pictureLen++
	mi.lastSaw.Set(at)
}

// sample is the newest place in the picture at least back ticks older than its newest, the oldest it holds when none is, and its tick.
// The places are the updates', which a server under load makes less than one a tick.
func (mi *botMind) sample(back int) (at [3]float64, tick int, ok bool) {
	if mi.pictureLen == 0 {
		return at, 0, false
	}
	held := min(mi.pictureLen, pictureTicks)
	newest := mi.pictureAt[(mi.pictureLen-1)%pictureTicks]
	for i := range held {
		k := (mi.pictureLen - 1 - i) % pictureTicks
		at, tick = mi.picture[k], mi.pictureAt[k]
		if newest-tick >= back {
			break
		}
	}
	return at, tick, true
}

// pictured is the target's place back ticks ago in the picture, the oldest it holds when that is further; false with none.
func (mi *botMind) pictured(back int) ([3]float64, bool) {
	at, _, ok := mi.sample(back)
	return at, ok
}

// pictureSpeed is the target's velocity back ticks ago in the picture; none while it is hidden, or over a teleport.
func (mi *botMind) pictureSpeed(back int) [3]float64 {
	newer, newerTick, ok := mi.sample(back)
	older, olderTick, _ := mi.sample(back + speedTicks)
	if !ok || !mi.visible || newerTick <= olderTick {
		return [3]float64{}
	}
	dt := float64(newerTick-olderTick) * world.TickSeconds
	v := [3]float64{(newer[0] - older[0]) / dt, (newer[1] - older[1]) / dt, (newer[2] - older[2]) / dt}
	if math.Sqrt(v[0]*v[0]+v[1]*v[1]+v[2]*v[2]) > fastestTarget {
		return [3]float64{}
	}
	return v
}

// believed is where the bot thinks its target is now: its picture, perception behind, carried on along the way it saw the target go
// by the share the skill makes up; with the velocity it saw. false with no picture.
func (mi *botMind) believed(s *botSkill) (at, velocity [3]float64, ok bool) {
	back := int(s.perception / world.TickSeconds)
	at, ok = mi.pictured(back)
	velocity = mi.pictureSpeed(back)
	t := s.anticipate * float64(back) * world.TickSeconds
	return [3]float64{at[0] + velocity[0]*t, at[1] + velocity[1]*t, at[2] + velocity[2]*t}, velocity, ok
}

// wandered moves the aim's drift by one tick: a random walk that falls back to none, of the skill's spread.
func (mi *botMind) wandered(s *botSkill, dt float64) (yaw, pitch float64) {
	pull := dt / wanderSeconds
	kick := s.wander * math.Sqrt(2*pull)
	for i := range mi.drift {
		mi.drift[i] += -mi.drift[i]*pull + kick*mi.rng.NormFloat64()
	}
	return mi.drift[0], mi.drift[1]
}

// wayAngles is the way from one point to another: yaw atan2(x, z) as a command's, and pitch up positive.
func wayAngles(from, to [3]float64) (yaw, pitch float64) {
	dx, dy, dz := to[0]-from[0], to[1]-from[1], to[2]-from[2]
	return math.Atan2(dx, dz), math.Atan2(dy, math.Hypot(dx, dz))
}

// skilledTurn is the aim after dt seconds of turning toward the way it wants: it closes a share of what it is off by, no faster than
// the skill's rate or the rates its AI's states name (capYaw, capPitch: 0 for none), the short way round.
func skilledTurn(s *botSkill, yaw, pitch, wantYaw, wantPitch, capYaw, capPitch, dt float64) (float64, float64) {
	share := 1 - math.Exp(-s.track*dt)
	limit := func(by, rate float64) float64 {
		most := s.turnRate
		if rate > 0 {
			most = min(most, rate)
		}
		most *= dt
		return math.Max(-most, math.Min(most, by*share))
	}
	yaw = math.Remainder(yaw+limit(math.Remainder(wantYaw-yaw, 2*math.Pi), capYaw), 2*math.Pi)
	pitch += limit(wantPitch-pitch, capPitch)
	return yaw, math.Max(-maxPitch, math.Min(maxPitch, pitch))
}

// commandAngles are an aim's angles as a command's s16 units (a command's pitch is positive looking down).
func commandAngles(yaw, pitch float64) (int, int) {
	return wrapYaw(int(math.RoundToEven(yaw * 65536 / (2 * math.Pi)))), int(math.RoundToEven(-pitch * 65536 / (2 * math.Pi)))
}

// aimSkilled is aimEngaged for a filler: it turns toward where its picture says its target will be when the shot gets there, and
// presses the button its fire control maps the engage state's input to once it has reacted, sees the target and is on it.
func (m *Match) aimSkilled(p *Player, br *botBrain, c *commands.Command, s *botSkill) {
	mi := m.mindOf(p)
	if br.target == 0 {
		return
	}
	in := br.intent
	graphAims := in.HasAim && (in.Aim.X != 0 || in.Aim.Z != 0)
	reacted := float64(m.tick-mi.took)*world.TickSeconds >= s.reaction
	onIt := graphAims
	dt := mi.turnTime(m.tick)
	if !graphAims {
		yaw, pitch := float64(p.mover.Yaw)*2*math.Pi/65536, -float64(p.mover.Pitch)*2*math.Pi/65536
		if reacted {
			at, velocity, ok := mi.believed(s)
			if ok {
				eye := p.mover.Position
				eye[1] += eyeHeight(p)
				to := [3]float64{at[0], at[1] + zoneHeight, at[2]}
				to = m.ledPoint(p, to, eye, velocity, s)
				wantYaw, wantPitch := wayAngles(eye, to)
				driftYaw, driftPitch := mi.wandered(s, dt)
				wantYaw, wantPitch = wantYaw+driftYaw, wantPitch+driftPitch
				capYaw, capPitch, _ := br.engine.AimRates(true)
				yaw, pitch = skilledTurn(s, yaw, pitch, wantYaw, wantPitch, capYaw, capPitch, dt)
				dist := math.Sqrt((to[0]-eye[0])*(to[0]-eye[0]) + (to[1]-eye[1])*(to[1]-eye[1]) + (to[2]-eye[2])*(to[2]-eye[2]))
				onIt = onTarget(s, math.Remainder(wantYaw-yaw, 2*math.Pi), wantPitch-pitch, pitch, dist)
			}
		}
		c.Yaw, c.Pitch = commandAngles(yaw, pitch)
	}
	if _, _, ok := br.engine.Engage(); (ok || p.npc() && p.bot.pocket) && (!in.Held || br.keepsPeace(p)) && reacted && mi.visible && onIt {
		distance := math.Inf(1)
		if facts, known := (searchWorld{m}).Facts(br.target); known {
			distance = flat(p.mover.Position, facts.Position)
		}
		if input, reach, named := br.engine.Engage(); named && reach > 0 && p.npc() && heroAttacks[p.hero.Name] != attackTouch && br.buttonOf(m, input) != 0 {
			// a unit fires as its own engage state allows: its range, its fire condition, and not while its AI holds the fire
			if fire, ok := br.engine.EngageFire(distance); ok && (!p.mover.Airborne() || !br.engine.HoldsFireWhileAirborne()) {
				c.Buttons |= br.buttonOf(m, fire)
			}
			return
		}
		c.Buttons |= attackButtons(p.hero.Name, distance, m.tick)
	}
}

// onTarget reports whether an aim off by these angles is on a target this far away: within the skill's cone, or within the target's
// width of its middle, which close up is the wider.
func onTarget(s *botSkill, offYaw, offPitch, pitch, dist float64) bool {
	cone := s.fireCone
	if dist > 0 {
		cone = max(cone, math.Atan2(targetWidth, dist))
	}
	return math.Hypot(offYaw*math.Cos(pitch), offPitch) <= cone
}

// ledPoint is the point to aim at for a shot of the volley the bot fired last (combat.LastVolley: nothing to lead before its first
// shot, or for a hitscan): ahead along the target's velocity by the share the skill leads of the flight, and up by the drop.
func (m *Match) ledPoint(p *Player, to, eye, velocity [3]float64, s *botSkill) [3]float64 {
	speed, gravity := m.combat.LastVolley(p.entity)
	if speed <= 0 {
		return to
	}
	d := math.Sqrt((to[0]-eye[0])*(to[0]-eye[0]) + (to[1]-eye[1])*(to[1]-eye[1]) + (to[2]-eye[2])*(to[2]-eye[2]))
	t := d / speed * s.lead
	return [3]float64{to[0] + velocity[0]*t, to[1] + velocity[1]*t + gravity*t*t/2, to[2] + velocity[2]*t}
}

// targetScore is how much a bot wants a target; lower is better: near, hurt and not far to turn to.
func targetScore(distance, health, turn float64) float64 {
	return distance/40 + health*0.6 + math.Abs(turn)/math.Pi
}

// skilledTarget picks the best-scoring visible foe in range. It can keep a visible target during the skill's hold or while a
// challenger scores within its margin. During grace it follows the last seen position until a scan finds a visible foe.
// The current target's sight ray runs each tick. The other rays run on the scan deadline or after the target is lost.
func (m *Match) skilledTarget(p *Player, br *botBrain, s *botSkill, within float64) uint32 {
	mi := m.mindOf(p)
	w := searchWorld{m}
	at := p.mover.Position
	eye := [3]float64{at[0], at[1] + eyeHeight(p), at[2]}
	yaw := float64(p.mover.Yaw) * 2 * math.Pi / 65536
	foes := (madeHost{m}).Foes(p.entity)
	alive := br.target != 0 && slices.Contains(foes, br.target)
	// sees is the foe's score and place when the bot sees it within the distance.
	sees := func(f uint32) (float64, [3]float64, bool) {
		facts, ok := w.Facts(f)
		if !ok {
			return 0, [3]float64{}, false
		}
		to := facts.Position
		d := math.Sqrt((to[0]-at[0])*(to[0]-at[0]) + (to[1]-at[1])*(to[1]-at[1]) + (to[2]-at[2])*(to[2]-at[2]))
		if d > within || !m.botSight(p, f, eye, [3]float64{to[0], to[1] + zoneHeight, to[2]}, f == br.target) {
			return 0, to, false
		}
		health := 1.0
		if v := m.combat.Vitals(f); v != nil && v.MostTotal() > 0 {
			health = v.Total() / v.MostTotal()
		}
		turnTo, _ := wayAngles(at, to)
		return targetScore(d, health, math.Remainder(turnTo-yaw, 2*math.Pi)) - m.targetBonus(p, f), to, true
	}
	heldScore, heldAt, held := 0.0, [3]float64{}, false
	if alive {
		heldScore, heldAt, held = sees(br.target)
	}
	mi.visible = held
	if held {
		mi.seen = m.tick
		mi.see(m.tick, heldAt)
	}
	inGrace := alive && !held && float64(m.tick-mi.seen)*world.TickSeconds < s.grace
	every := scanIdle
	if held {
		every = scanHolding
	}
	if m.tick < mi.nextScan && (held || inGrace || br.target == 0) {
		if held || inGrace {
			return br.target
		}
		return 0
	}
	// A deadline, not a tick number modulo: a server under load skips ticks, and at a steady two a tick a modulo never came for half the
	// ticks' parity, which left every filler of the match with no target (OW_SIM_STRIDE=2 OW_SIM_PHASE=1: engaged 0%). The random part
	// spreads the bots' looks over the ticks.
	mi.nextScan = m.tick + every + mi.rng.Intn(2)
	best, bestScore := uint32(0), math.Inf(1)
	for _, f := range foes {
		if f == br.target {
			continue
		}
		if score, _, ok := sees(f); ok && score < bestScore {
			best, bestScore = f, score
		}
	}
	switch {
	case held && (float64(m.tick-mi.took)*world.TickSeconds < s.hold || br.engine.KeepsTarget(br.target) || bestScore > heldScore-s.margin):
		return br.target
	case held && best == 0:
		return br.target
	case inGrace && best == 0:
		return br.target
	}
	return best
}

// trackTarget keeps the aim's history of the target the controller picked.
func (m *Match) trackTarget(p *Player, target uint32, changed, visible bool) {
	mi := m.mindOf(p)
	if changed {
		mi.took, mi.seen, mi.pictureLen = m.tick, m.tick, 0
	}
	mi.visible = visible
	if !visible {
		return
	}
	if facts, ok := (searchWorld{m}).Facts(target); ok {
		mi.seen = m.tick
		mi.see(m.tick, facts.Position)
	}
}

// nearestPack is the nearest health pack that is there within packReach of the bot.
func (m *Match) nearestPack(p *Player) ([3]float64, bool) {
	var goal [3]float64
	if m.objects == nil || p.mover == nil {
		return goal, false
	}
	best, found := packReach, false
	for _, r := range m.objects.Runners {
		if r.Gone || !packs.IsPad(r.Object) || !packs.Here(r) {
			continue
		}
		if d := flat(p.mover.Position, r.Position); d < best {
			goal, best, found = r.Position, d, true
		}
	}
	return goal, found
}

// strafeSide is where a fighting filler throttles sideways this tick: the way it goes, turned back at the end of its time, at a wall,
// at an edge or at a room that hurts it; 0 when neither way is free.
func (m *Match) strafeSide(p *Player, mi *botMind, yaw int, s *botSkill) int {
	if m.tick >= mi.strafeUntil {
		mi.strafeRight = -mi.strafeRight
		mi.strafeUntil = m.tick + int((s.strafe/2+mi.rng.Float64()*s.strafe/2)/world.TickSeconds)
	}
	if m.strafeFree(p, yaw, mi.strafeRight) {
		return mi.strafeRight
	}
	if m.tick < mi.strafeTurned+strafeTurn || !m.strafeFree(p, yaw, -mi.strafeRight) {
		return 0 // between two near walls it would turn at one, step, and turn at the other
	}
	mi.strafeRight, mi.strafeTurned = -mi.strafeRight, m.tick
	return mi.strafeRight
}

// strafeFree reports whether the bot may step strafeLook to the side the throttle names. The right of a yaw is (-cos, sin), as a
// command's (package commands).
func (m *Match) strafeFree(p *Player, yaw, throttle int) bool {
	angle := float64(yaw) * 2 * math.Pi / 65536
	dx, dz := -math.Cos(angle), math.Sin(angle)
	if throttle < 0 {
		dx, dz = -dx, -dz
	}
	return m.sideFree(p, dx, dz)
}

// sideFree reports whether the bot may step strafeLook along (dx, dz): no wall, a floor and no room that hurts it.
func (m *Match) sideFree(p *Player, dx, dz float64) bool {
	at := p.mover.Position
	side := [3]float64{at[0] + dx*strafeLook, at[1], at[2] + dz*strafeLook}
	if m.inHostileRoom(p.team, side) {
		return false
	}
	w := m.baseWorld()
	if w == nil {
		return true
	}
	f := floor{w: w}
	if _, hit := f.Wall(at[0], at[1]+strafeChest, at[2], dx, dz, strafeLook); hit {
		return false
	}
	_, ok := f.Ground(side[0], side[2], at[1]+strafeChest, at[1]-strafeDrop)
	return ok
}

// botTrace turns on a state line for each filler every traceEvery ticks (OW_BOT_TRACE=1 in the server's environment): what a filler that
// stands idle in a live game is waiting for, which the logs do not otherwise say.
var botTrace = os.Getenv("OW_BOT_TRACE") != ""

const traceEvery = 625

// traceBot notes the bot's command of the tick and writes its line when it is due.
func (m *Match) traceBot(p *Player, c *commands.Command, tick int) {
	if !botTrace || !p.bot.fill || p.mover == nil {
		return
	}
	mi := m.mindOf(p)
	if flat(p.mover.Position, mi.traceAt) > 1 {
		mi.traceAt, mi.traceMoved = p.mover.Position, tick
	}
	if c.Buttons != 0 {
		mi.traceFired = tick
	}
	if tick < mi.traceNext {
		return
	}
	mi.traceNext = tick + traceEvery
	ago := func(t int) float64 { return float64(tick-t) * world.TickSeconds }
	dead, health := false, 0.0
	if v := m.combat.Vitals(p.body); v != nil {
		dead = v.Dead()
		if v.MostTotal() > 0 {
			health = v.Total() / v.MostTotal()
		}
	}
	line := fmt.Sprintf("BOT %s t%d at %.1f %.1f %.1f dead %v hp %.2f plan %d stood %.0fs fired %.0fs ago throttle %d %d buttons %#x body %v control %v", p.name, p.team,
		p.mover.Position[0], p.mover.Position[1], p.mover.Position[2], dead, health, mi.plan, ago(mi.traceMoved), ago(mi.traceFired), c.Forward, c.Right, c.Buttons, p.hasBody, m.controlReleased())
	if br := p.bot.brain; br != nil {
		input, within, engaged := br.engine.Engage()
		sees := uint32(0)
		if p.hasBody && !dead {
			sees = m.visibleFoe(p, math.Inf(1))
		}
		line += fmt.Sprintf(" | target %X visible %v sees %X reacted %v engage %v %#x within %.0f held %v move %v aim %v failed %v", br.target, mi.visible, sees,
			float64(m.tick-mi.took)*world.TickSeconds >= p.bot.skill().reaction, engaged, input&0xFFFF, within, br.intent.Held, br.intent.Move, br.intent.HasAim, br.failed)
	} else {
		line += " | no brain"
	}
	if d := p.bot.drive; d != nil {
		goal, arrive, ok := m.driveGoal(p)
		line += fmt.Sprintf(" | goal %.1f %.1f %.1f (%.0f m, arrive %.0f, %v) way %d#%d searching %v waiting %v paused %v", goal[0], goal[1], goal[2], flat(p.mover.Position, goal), arrive, ok, len(d.way), d.next, d.searching, d.waiting, d.paused)
	} else {
		line += " | no drive"
	}
	m.logf("%s", line)
}
