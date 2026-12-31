// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// requestHeroAI keeps each property filter in its authored targeting slot.
func (br *botBrain) requestHeroAI(s nodes.AIState, on bool) {
	if on && s.Class == "STUStatescriptStateTargetSelectorProperty" && s.Read != nil {
		s.Fields["targetingID"] = s.Read("m_targetingID", 0, nil)
	}
	if on && s.Class == "STUStatescriptStateTrackHealthpacks" && s.Out != nil {
		// shortcut: 0x0C04, which asks for the pack's cooldown, is told that one is ready but not which: hurt, it takes over (n2) and walks
		// nowhere, and the server's own retreat (nearestPack) goes for the packs. MEASURED over 48 simulated matches: told of none, the bots heal
		// about 8 % less; told the pack itself, about 19 % less. A search with no cooldown gets its pack (trackPacks).
		s.Out("outClosestHealthPackCooldown", 0.0)
	}
	br.engine.Request(s, on)
}

const (
	packsEvery = 16   // ticks between two answers of a search for packs
	packsAsked = 35.0 // metres, for a search that names none
	packTop    = 0.5  // metres over its pad a pack is looked for
)

var packSearches = map[string]bool{"STUStatescriptStateTrackHealthpacks": true}

// trackPacks answers the AI graphs' searches for the nearest health pack (STUStatescriptStateTrackHealthpacks): Sombra's 0x0D30 n17 hacks what
// it names. A pack her team has hacked is none (INFERRED: the state names a team, and its code is not in the client), nor is one a wall hides:
// the graph's own wait for a clear line (n24) outlives its check of the pack, and then held the hack at the wall for 5 s.
// shortcut: the distance (m_outClosestHealthPackFlow, a flow) is straight, not along the way; take the way's when a graph walks by it.
func (m *Match) trackPacks(p *Player, br *botBrain) {
	if m.tick < br.packsDue || m.objects == nil || p.mover == nil {
		return
	}
	br.packsDue = m.tick + packsEvery
	for _, s := range br.engine.StatesOf(packSearches) {
		if s.Out == nil || s.Out("outClosestHealthPackCooldown", 0.0) {
			continue
		}
		near := packsAsked
		if s.Read != nil {
			if most := s.Read("m_optMaxFlow", 0, nil); most != nil {
				near = expr.Float(most)
			}
		}
		var pack expr.Value
		eye, sight := p.mover.Position, m.deps.castCategory(m.deps.Names.SightFilter())
		eye[1] += eyeHeight(p)
		for _, r := range m.objects.Runners {
			if r.Gone || !packs.IsPad(r.Object) {
				continue
			}
			if by := m.bodyOwner(expr.ToEntity(r.Var(packs.Hacker))); by != nil && by.team == p.team {
				continue
			}
			top := r.Position
			top[1] += packTop
			if d := unitDist(p.mover.Position, r.Position); d < near && m.lineClear(eye, top, sight) {
				pack, near = expr.Entity{ID: r.Object.Entity()}, d
			}
		}
		s.Out("outClosestHealthPackID", pack)
		s.Out("outClosestHealthPackFlow", near)
	}
}

// engage publishes the controller's authored targets from the pawn's perception records.
func (m *Match) engage(p *Player, br *botBrain) {
	var want uint32
	var others map[int]uint32
	slot, authored := br.engine.EngageSlot()
	npc := p.npc()
	hero := !npc && m.waves == nil
	skill := p.bot.skill()
	if v := m.combat.Vitals(p.body); m.fillerMayFight(p) && p.hasBody && p.mover != nil && (v == nil || !v.Dead()) {
		within := math.Inf(1)
		if npc {
			// An authored melee range is not a perception radius: an NPC
			// must acquire a visible target before its approach can run.
			// Keep the existing server perception bound until its original
			// producer is available; firing uses the graph's range below.
			within = aiSight
		} else if _, d, ok := br.engine.Engage(); ok && d > 0 {
			within = d
		}
		pick := &targetPick{states: entities.TargetStates(br.engine)}
		switch {
		case npc, hero && authored:
			want = m.authoredTarget(p, br, pick, within)
			if want == 0 && npc && (skill != nil || br.keepsPeace(p)) && m.tick-br.began >= ownPick {
				want = m.visibleFoe(p, within) // a unit whose AI picks no hero (the Slicer's payload) or names no selector (B.O.B.)
			}
		default:
			if hero {
				// The controller can ask for a target before its attack state begins (0x456 n85).
				m.perceive(p, br, pick, within)
			}
			if skill != nil {
				want = m.skilledTarget(p, br, skill, within)
			} else if br.engine.KeepsTarget(br.target) && m.seesFoe(p, br.target, within) {
				want = br.target
			} else {
				want = m.visibleFoe(p, within)
			}
		}
		if hero && br.slotted {
			if others = br.slotTargets; m.tick >= br.slotsDue {
				others, br.slotsDue = m.slotTargetsOf(p, br, pick, slot), m.tick+slotEvery
			}
		}
	} else if hero && br.engine.Perceives() {
		br.engine.Perceive(float64(br.script.Comp.Now)/1000, expr.Vec3{}, nil)
	}
	changed := want != br.target
	if skill != nil {
		if npc || hero && authored {
			m.trackTarget(p, want, changed, br.engine.Sees(want) || npc && want != 0 && m.seesFoe(p, want, aiSight))
		} else if changed {
			m.trackTarget(p, want, true, want != 0)
		}
	}
	if changed {
		br.target = want
		br.engine.PublishTargetSlot(br.script.Comp, p.entity, want, slot)
	}
	if br.slotted {
		m.trackPacks(p, br)
		was := br.slotTargets
		br.slotTargets = others
		for other := range maxTargetSlots {
			if others[other] != was[other] {
				br.engine.NotifyTargetSlot(br.script.Comp, p.entity, others[other], other)
			}
		}
	}
}

// targetPick is what one engage gathers once for every slot it rates: the selector states that are on (entities.TargetStates) and,
// after the pawn perceived, the candidates. Nothing in between turns a state on or off, and the candidates follow the allow list,
// which every slot's selection holds.
type targetPick struct {
	states     []nodes.AIState
	candidates []entities.Candidate
	built      bool
}

// candidatesOf is a copy of the pick's candidates, for the caller to filter in place.
func (m *Match) candidatesOf(p *Player, br *botBrain, pick *targetPick) []entities.Candidate {
	if !pick.built {
		pick.candidates, pick.built = m.targetCandidates(p, br, entities.SelectionOf(pick.states, 0)), true
	}
	return slices.Clone(pick.candidates)
}

// authoredTarget applies the filters and selectors of the current attack slot to the candidates the pawn perceives.
func (m *Match) authoredTarget(p *Player, br *botBrain, pick *targetPick, within float64) uint32 {
	m.perceive(p, br, pick, within)
	if p.bot.pocket && len(pick.states) == 0 {
		return 0 // its AI's selectors are not on yet: the graphs that watch for its first target (0x1251 n35) would miss it
	}
	slot, _ := br.engine.EngageSlot()
	selection := entities.SelectionOf(pick.states, slot)
	candidates := m.candidatesOf(p, br, pick)
	if !p.npc() {
		candidates = slices.DeleteFunc(candidates, func(c entities.Candidate) bool {
			return c.Ally || !c.Recorded || (!c.Visible && (c.Entity != br.target || !br.engine.MayAimAt(c.Entity)))
		})
	}
	if _, reach, ok := br.engine.Engage(); ok && reach > 0 && p.bot.pocket {
		// a bodyguard turns to a foe out of its reach only with none in it: it stays by its charge
		near := slices.DeleteFunc(slices.Clone(candidates), func(c entities.Candidate) bool {
			facts, known := (searchWorld{m}).Facts(c.Entity)
			return !known || unitDist(p.feet(), facts.Position) > reach
		})
		if want := selection.Pick(p.body, near, madeHost{m}); want != 0 {
			return want
		}
	}
	return selection.Pick(p.body, candidates, madeHost{m})
}

// maxTargetSlots is one more than the highest fire-control slot a hero's AI names (0x0C5B n56: 4).
const maxTargetSlots = 5

const ownPick = 62 // ticks a unit's own AI has to take its first target before the server gives it one

const slotEvery = 4 // ticks between two looks for the other slots' targets

// slotTargetsOf are the targets of the slots a hero's AI names in its target filters and selectors that are on, but for the one it
// fights with: an ally for a slot whose filter asks for allies, a foe it sees for one that rejects them, either for one that names neither.
func (m *Match) slotTargetsOf(p *Player, br *botBrain, pick *targetPick, main int) map[int]uint32 {
	var out map[int]uint32
	hurt := m.hurtCharge(p) // a bodyguard's ally is its charge while they are hurt
	for slot := range maxTargetSlots {
		selection := entities.SelectionOf(pick.states, slot)
		if slot == main || !selection.Named() {
			continue
		}
		allies := selection.RequestsAllies()
		candidates := slices.DeleteFunc(m.candidatesOf(p, br, pick), func(c entities.Candidate) bool {
			return hurt != nil && c.Ally && c.Entity != hurt.body || !c.Recorded || allies && !c.Ally || !c.Ally && !c.Visible
		})
		if target := selection.Pick(p.body, candidates, madeHost{m}); target != 0 {
			if out == nil {
				out = map[int]uint32{}
			}
			out[slot] = target
		}
	}
	return out
}

func (m *Match) targetCandidates(p *Player, br *botBrain, selection entities.TargetSelection) []entities.Candidate {
	records, _ := br.engine.Records()
	allow, listed := selection.AllowList()
	yaw := float64(p.mover.Yaw) * 2 * math.Pi / 65536
	forward := expr.Vec3{X: math.Sin(yaw), Z: math.Cos(yaw)}
	place := func(entity uint32) (expr.Vec3, bool) {
		facts, ok := (searchWorld{m}).Facts(entity)
		return vec3Of(facts.Position), ok
	}
	return entities.Candidates(records, allow, listed, vec3Of(p.feet()), forward, place)
}

// perceive tells a unit's engine what its pawn perceives this tick (driver.AIEngine.Perceive): its foes, its allies unless a
// DoNotPerceiveAllies state is on, and the entries of its perception allow list, each seen when it stands within the
// perception radius and the ray from the pawn's eye to its middle is clear (botSight). The radius is the controller's
// (driver.AIEngine.PerceptionRange: none while a SuspendAIPerception state is on, an OverridePerceptionRange state's) over the
// stand-in default the caller passes (aiSight: the data names no perception radius of a unit; INFERRED, not the data's).
func (m *Match) perceive(p *Player, br *botBrain, pick *targetPick, within float64) {
	radius, allowed := br.engine.PerceptionRange(p.entity, within)
	host := madeHost{m}
	hero := !p.npc()
	at, eye := p.feet(), eyeOf(p)
	var list []driver.Perceived
	add := func(target uint32, ally bool) {
		facts, ok := (searchWorld{m}).Facts(target)
		if !ok || target == p.body {
			return
		}
		to := facts.Position
		inRange := allowed && unitDist(at, to) <= radius
		if hero && !inRange {
			return
		}
		seen := inRange && m.botSight(p, target, eye, [3]float64{to[0], to[1] + zoneHeight, to[2]}, target == br.target)
		if hero && !seen {
			if hidden, _ := m.hiddenFrom(target, p.body); hidden {
				return
			}
		}
		list = append(list, entities.Perceived(target, vec3Of(to), ally, seen, host))
	}
	for _, f := range host.Foes(p.entity) {
		add(f, false)
	}
	if br.engine.PerceivesAllies() {
		for _, a := range host.Allies(p.entity) {
			add(a, true)
		}
	}
	if allow, listed := entities.SelectionOf(pick.states, 0).AllowList(); listed {
		for _, entity := range allow {
			add(entity, false)
		}
	}
	br.engine.Perceive(float64(br.script.Comp.Now)/1000, vec3Of(at), list)
}

// vec3Of is a point as the scripts hold it.
func vec3Of(at [3]float64) expr.Vec3 { return expr.Vec3{X: at[0], Y: at[1], Z: at[2]} }

// fillerMayFight reports whether the bot may take targets and press buttons: a filler waits for the mode to hand the players control
// (controlReleased), as they do, and walks to its place meanwhile. Its graphs would have it fight from its first frame. Another bot is
// not held.
func (m *Match) fillerMayFight(p *Player) bool {
	return !p.bot.fill || m.controlReleased()
}

// seesFoe reports whether the bot can still hold a target: a living foe its eye sees within the distance (visibleFoe's tests).
func (m *Match) seesFoe(p *Player, target uint32, within float64) bool {
	if !slices.Contains((madeHost{m}).Foes(p.entity), target) {
		return false
	}
	w := searchWorld{m}
	facts, ok := w.Facts(target)
	if !ok {
		return false
	}
	at, to := p.mover.Position, facts.Position
	if math.Sqrt((to[0]-at[0])*(to[0]-at[0])+(to[1]-at[1])*(to[1]-at[1])+(to[2]-at[2])*(to[2]-at[2])) > within {
		return false
	}
	return m.botSight(p, target, [3]float64{at[0], at[1] + eyeHeight(p), at[2]}, [3]float64{to[0], to[1] + zoneHeight, to[2]}, true)
}

// visibleFoe is the nearest living foe of the bot's team within a distance of its feet that its eye sees (searchWorld.Clear);
// 0 for none.
func (m *Match) visibleFoe(p *Player, within float64) uint32 {
	w := searchWorld{m}
	at := p.mover.Position
	eye := [3]float64{at[0], at[1] + eyeHeight(p), at[2]}
	best, bestD := uint32(0), within
	for _, f := range (madeHost{m}).Foes(p.entity) {
		facts, ok := w.Facts(f)
		if !ok {
			continue
		}
		to := facts.Position
		d := math.Sqrt((to[0]-at[0])*(to[0]-at[0]) + (to[1]-at[1])*(to[1]-at[1]) + (to[2]-at[2])*(to[2]-at[2]))
		if d > bestD {
			continue
		}
		mid := [3]float64{to[0], to[1] + zoneHeight, to[2]}
		if !m.botSight(p, f, eye, mid, false) {
			continue
		}
		best, bestD = f, d
	}
	return best
}

// turnAim is the yaw and pitch (radians) the bot's aim takes this frame toward the wanted ones: at the rates its AI's states name, as
// a made pawn's (madeHead), and a filler's no faster than its skill turns; all the way when neither names a rate.
func (m *Match) turnAim(p *Player, br *botBrain, yaw, pitch float64) (float64, float64) {
	yawRate, pitchRate, named := br.engine.AimRates(true)
	if s := p.bot.skill(); s != nil {
		if !named {
			yawRate, pitchRate = s.turnRate, s.turnRate
		}
		yawRate, pitchRate, named = min(yawRate, s.turnRate), min(pitchRate, s.turnRate), true
		m.mindOf(p).aimed = m.tick // its next own turn (aimSkilled) has this tick's turning behind it
	}
	if !named {
		return yaw, pitch
	}
	// the mover holds where it points between frames
	h := madeHead{yaw: float64(p.mover.Yaw) * 2 * math.Pi / 65536, pitch: -float64(p.mover.Pitch) * 2 * math.Pi / 65536, yawRate: yawRate, pitchRate: pitchRate}
	h.turn(yaw, pitch)
	return h.yaw, h.pitch
}

// aimEngaged turns a bot whose AI gives no aim of its own to its engaged target's middle, and presses the button its fire
// control maps the engage state's input to (botBrain.buttonOf) while no order holds it (as entities.Set.pawnEdges presses a made pawn's).
func (m *Match) aimEngaged(p *Player, br *botBrain, c *commands.Command) {
	if br.target == 0 {
		return
	}
	if s := p.bot.skill(); s != nil {
		m.aimSkilled(p, br, c, s)
		return
	}
	facts, ok := searchWorld{m}.Facts(br.target)
	if !ok {
		return
	}
	in := br.intent
	if !in.HasAim || (in.Aim.X == 0 && in.Aim.Z == 0) {
		from, to := p.mover.Position, facts.Position
		dx, dz := to[0]-from[0], to[2]-from[2]
		dy := (to[1] + zoneHeight) - (from[1] + eyeHeight(p))
		yaw, pitch := math.Atan2(dx, dz), math.Atan2(dy, math.Hypot(dx, dz))
		c.Yaw, c.Pitch = commandAngles(m.turnAim(p, br, yaw, pitch))
	}
	if p.npc() {
		// a target of the unit's table it has not seen for longer than its aim state allows is not fired at (MayAimAt)
		if input, ok := br.engine.EngageFire(unitDist(p.feet(), facts.Position)); ok && !in.Held &&
			(!br.engine.Perceives() || br.engine.MayAimAt(br.target)) && (!p.mover.Airborne() || !br.engine.HoldsFireWhileAirborne()) {
			c.Buttons |= br.buttonOf(m, input)
		} else if br.keepsPeace(p) {
			c.Buttons |= commands.Fire
		}
		return
	}
	if input, _, ok := br.engine.Engage(); ok && !in.Held && !br.engine.Blocked(input) {
		if p.bot.fights() {
			// a test command's bot attacks by the fillers' table (attackButtons): the engage state's input maps to secondary fire
			// (0x1853: 0x250 -> 29), so a Soldier: 76 held his Helix Rocket down, hit once for 120 and never fired again (s102)
			c.Buttons |= attackButtons(p.hero.Name, flat(p.mover.Position, facts.Position), m.tick)
		} else {
			c.Buttons |= br.buttonOf(m, input)
		}
	}
}

// objectivePoint is the control point a filler walks to when the map routes no payload: of the running objects that play the
// control point's graph (ids map.control_point 0x0E8E) and are not switched off, the nearest to the bot of those the mode has
// named, over the middle of its zone's first box at the height it stands at (its place when it has no area). The mode names a point with its state message
// 0x79E, whose parameters the point's entry state n1 keeps in its sync vars, the lock control.lock 0x27AC among them (Control's
// round point, 0xEC2 n295 (with the lock 10156), n225, n226; Assault's phase end, 0xF4A n129): a point the mode has not named holds no lock (Assault's B before A
// falls, Control's other rounds' points). An unlocked named point comes first; a locked one (the round's first 30 s) is still
// the place to wait at. Above both stands the point the mode's current phase end names (mode.phase_end 0x2937, 0xF4A's Stack
// n119 0x3058[0x2934]): Assault's A in phase 0, B after A falls (n152), Hybrid's first point; MEASURED on Hanamura the point's
// lock is held only in stage 2 and unset in stage 3. With no point named (a mode graph that does not run) the nearest live
// point is the goal. Control's round point stands there too: the point the mode's round index names in its points by round
// (control.round_points 0x27B4 [control.round 0x27A2], the point 0xEC2's 0x79E senders n225, n226, n295 target: #10164[#10146]). A past round's point keeps the
// unlocked lock its round's 0x79E left (0x27AC false; no later 0x79E reaches it), so by the lock alone it ties with the new
// round's point and the nearer won: fillers stayed on round 1's point (ai8 cm9 Control run 1).
func (m *Match) objectivePoint(p *Player) ([3]float64, bool) {
	if m.objects == nil {
		return [3]float64{}, false
	}
	graph, lockVar := m.deps.Names.ControlPoint(), m.deps.Names.ControlLock()
	const unnamed, locked, open, phaseEnd = 0, 1, 2, 3
	current, hasCurrent := m.modePhaseEnd()
	if !hasCurrent {
		current, hasCurrent = m.modeRoundPoint()
	}
	var goal [3]float64
	best, rank, found := math.Inf(1), -1, false
	for _, r := range m.objects.Runners {
		if r.Gone || !hasGraph(r.Object, graph) || r.SwitchedOff() {
			continue
		}
		at := r.Position
		if len(r.Area) > 0 {
			// at the height it stands at itself, near the floor: the area's own middle is up to 5 m over it (King's Row, Lijiang), and a bot
			// that walked to that never took itself for arrived
			at[0], at[2] = r.Area[0].Centre[0], r.Area[0].Centre[2]
		}
		k := unnamed
		if lock := r.Var(lockVar); lock != nil {
			k = locked
			if !expr.Truthy(lock) {
				k = open
			}
		}
		if hasCurrent && r.Entity() == current {
			k = phaseEnd
		}
		if d := flat(p.mover.Position, at); k > rank || k == rank && d < best {
			goal, best, rank, found = at, d, k, true
		}
	}
	return goal, found
}

// modeRoundPoint is the point the mode's round index names in its points by round (control.round_points[control.round]),
// when the mode graph runs and holds both (Control's 0xEC2).
func (m *Match) modeRoundPoint() (uint32, bool) {
	pointsVar, indexVar := m.deps.Names.ControlRound()
	points, _ := m.modeVar(pointsVar).(expr.Array)
	index := expr.ToInt(m.modeVar(indexVar), -1)
	if index < 0 || index >= len(points) {
		return 0, false
	}
	e, ok := points[index].(expr.Entity)
	return e.ID, ok && e.ID != 0
}

// modeVar is the running mode graph's variable: its entity variable, else the first of its instances' that holds it; nil with
// no mode graph or no such variable.
func (m *Match) modeVar(id int) expr.Value {
	r := m.modePlay.mode
	if r == nil || r.Comp == nil {
		return nil
	}
	if ev := r.Comp.EntityVar(id, false); ev != nil {
		return ev.Value()
	}
	for _, in := range r.Comp.Instances() {
		if iv := in.FindVar(expr.InstanceScope, id, false); iv != nil {
			return iv.Value()
		}
	}
	return nil
}

// modePhaseEnd is the entity the mode's current phase end variable names (mode.phase_end), when the mode graph runs and holds one.
func (m *Match) modePhaseEnd() (uint32, bool) {
	e, ok := m.modeVar(m.deps.Names.Spawn().PhaseEndVar).(expr.Entity)
	return e.ID, ok && e.ID != 0
}
