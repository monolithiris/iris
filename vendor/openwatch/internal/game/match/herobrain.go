// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// A hero bot's AI controller: the AI definition its body names (graph.Body.AI, m_aiController: 0x1853 for every hero's gameplay
// entity, whose roots 0x456, 0xC04, 0xD81 and 0xC83 are the hero AI's), run on the server as a training bot's controller is
// (botai.go: the same driver, AI engine and hooks), with the bot's player entity as the controller, GetOwner of its graphs, and
// the bot's body as its pawn (STUConfigVarGetPrimaryPossessedEntity). The clients never get its script (the AI states' client code only files requests with the
// entity's AI components, nodes/ai.go; what drives the bot is the server's, training-bots.md 3.1). The fillers of Play vs AI
// run it (fill.go), whose drive (botdrive.go) walks them while the AI asks for no move, and a test command's bot that is no
// passive target (heroBot.fights). A Workshop dummy bot (the Practice Range's training partner is one) runs its graphs too, but
// takes none of their requests (heroBrainOf): it acts on Workshop actions only.
// Its intent becomes the bot's command of the tick (heroCommand).

// heroThink runs the bot's AI controller for the tick, making it at the first step that has a body.
func (m *Match) heroThink(p *Player, tick int) {
	if !p.npc() && !p.bot.dummy && !p.bot.fill && !p.bot.fights() { // a filler runs its hero's AI too
		return
	}
	br := m.heroBrainOf(p)
	if br == nil || br.failed {
		return
	}
	if p.npc() {
		// Publish world observations before the graph evaluates its attack
		// preconditions; selecting a behavior with a stale null target can
		// immediately take its abort branch.
		m.engage(p, br)
		if br.engine.Listens() {
			for _, foe := range (madeHost{m}).Foes(p.entity) {
				if at, fired, ok := (madeHost{m}).WeaponSound(foe); ok && fired >= m.tick-2 {
					br.engine.Hear(float64(br.script.Comp.Now)/1000, foe, at)
				}
			}
		}
	}
	if v := m.combat.Vitals(p.body); br.slotted && v != nil {
		br.hurt.take(p.body, v.Total())
	}
	m.syncHeroModeGraphs(p, br)
	br.think(m, tick)
	if !p.npc() && (p.bot.fill || p.bot.fights()) && !br.failed {
		m.engage(p, br)
	}
}

// fights is a test command's bot that is no passive target (admin bot without "passive"): it runs its hero's AI and engages
// the nearest foe it sees as a filler does (engage, aimEngaged), the same AI definition (graph.Body.AI 0x1853) a Play vs AI
// filler plays. Before sh6 only fillers and dummies thought, so an admin bot stood and never fired (sh4: 0 damage in 26 s in
// Workshop Expanse).
func (b *heroBot) fights() bool {
	return b.owner != nil && !b.passive && !b.dummy && !b.fill && b.customAI == 0
}

// heroAIGraphs are the graphs of the AI definition the bot's body names, with the variables the definition sets on each; none
// for a body that names no AI.
func (m *Match) heroAIGraphs(p *Player) ([]int, map[int][]runtime.VarValue) {
	ai := m.heroAIDefinition(p)
	if ai == 0 {
		return nil, nil
	}
	var graphs []int
	overrides := map[int][]runtime.VarValue{}
	for _, g := range m.deps.Graphs.EntityOf(ai).Graphs {
		if g.Graph == graph.NoGraph || slices.Contains(graphs, g.Graph) {
			continue
		}
		graphs = append(graphs, g.Graph)
		if vars := entities.Overrides(g, nil, m.deps.Names); len(vars) > 0 {
			overrides[g.Graph] = vars
		}
	}
	return graphs, overrides
}

func (m *Match) heroAIDefinition(p *Player) uint64 {
	if m.deps.Graphs == nil {
		return 0
	}
	body, ok := m.deps.Graphs.Bodies()[p.ownBodyGUID()]
	if !ok {
		return 0
	}
	ai := body.AutonomousController()
	if ai == 0 && (p.bot.fill || p.bot.fights()) {
		ai = m.heroAI() // a hero made after the stock bots (Brigitte) names none: it plays the AI every other hero does
	}
	return ai
}

// heroAI is the AI definition most hero bodies name (graph.Body.AI: 0x1853, the hero AI whose roots are 0x456, 0xC04, 0xD81 and
// 0xC83), for a filler whose body names none: Brigitte's gameplay entity has no m_aiController, so she had no controller, and with
// none a filler neither takes a target nor presses a button (heroThink returns before engage) and only walks to its post. In the
// all-map run of 2026-11-05 she was the bot left standing most ("no brain" in every one of her IDLE traces). 0 when no body names one.
func (m *Match) heroAI() uint64 {
	if m.heroAIDef != nil {
		return *m.heroAIDef
	}
	counts := map[uint64]int{}
	for _, b := range m.deps.Graphs.Bodies() {
		if b.AI != 0 {
			counts[b.AI]++
		}
	}
	best := uint64(0)
	for ai, n := range counts {
		if n > counts[best] || n == counts[best] && ai < best {
			best = ai
		}
	}
	m.heroAIDef = &best
	return best
}

// heroBrainOf is the bot's AI controller, made the first time it is asked for once the bot has a body; nil before, for a body
// with no AI and when its script failed.
func (m *Match) heroBrainOf(p *Player) *botBrain {
	if br := p.bot.brain; br != nil {
		if br.failed {
			return nil
		}
		return br
	}
	if !p.hasBody || p.bot.passive {
		return nil
	}
	graphs, overrides := m.heroAIGraphs(p)
	if len(graphs) == 0 {
		return nil
	}
	ai := m.deps.Names.AI()
	definition := m.deps.Graphs.EntityOf(m.heroAIDefinition(p))
	stockFiller := !p.npc() && m.waves == nil && p.bot.skilled() && !p.bot.dummy
	harmonySupport := stockFiller && slices.Contains(graphs, harmonyControllerGraph)
	br := &botBrain{
		began:          m.tick,
		engine:         brainEngine(ai, definition),
		slotted:        stockFiller,
		harmonySupport: harmonySupport,
		graphFaces:     stockFiller && heroGraphFaces[p.hero.Name],
	}
	br.buttons = fireButtons(definition)
	br.engine.MainSlot = stockFiller
	p.bot.brain = br
	hints := map[uint64]uint32{}
	places := map[uint32]expr.Vec3{}
	if m.deps.Bots != nil {
		for _, h := range m.deps.Bots.Hints(m.maps.MapGUID) {
			hints[h.Identifier] = h.Entity
			places[h.Entity] = expr.Vec3{X: h.Place[0], Y: h.Place[1], Z: h.Place[2]}
		}
	}
	controller := p.entity
	request := br.engine.Request
	switch {
	case p.bot.dummy:
		// DATA: "This bot will only move, fire, or use abilities if executing Workshop actions." (Create Dummy Bot's text
		// 0x0DE000000000CA6B.) INFERRED: that the controller runs and only its requests are dropped; the text does not say
		// how stock stops the AI (D52). The Workshop's actions run on the bot's body script, never on this controller: their
		// button requests are wirePresses', so the only requests dropped here are those of the AI definition's own graphs.
		request = func(nodes.AIState, bool) {}
	case !p.npc() && m.waves == nil && (p.bot.fill || p.bot.fights()):
		request = br.requestHeroAI
	}
	script, err := driver.New(driver.Config{
		Entity: controller, StartFrame: m.tick, Quanta: retailQuanta, Mode: m.maps.ModeGUID, Initial: graphs,
		InitialSchema: definition.Schema,
		Defer:         p.npc(),
		Graphs:        m.deps.Graphs, RayFilters: m.deps.RayFilters, Names: m.deps.Names, Encoder: m.deps.Encoder, Rand: m.random,
		Log: m.deps.Log.Infof, Registry: m.deps.nodes(), Rules: m.rulesTable, Overrides: overrides, NoOwner: true, CatchUp: driver.ServerCatchUp,
		Wire: func(s *driver.BodyScript) {
			if p.npc() {
				m.wireWorld(s)
				if p.bot.pocket {
					m.keepAlive(s)
				} else {
					m.marksBlast(p, s)
				}
				m.tune(p, s)
			} else if m.waves == nil && p.bot.skilled() {
				s.World.Others = m.othersOf // The controller reads the pawn's ability variables.
			}
			if harmonySupport {
				s.World.Deliver = func(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
					return target == p.body && message == harmonyMessage && m.deliver(target, message, params, sender)
				}
			}
			if stockFiller {
				s.World.BodyPools = m.bodyPools // 0x0C6F n57 reads the ally's restorable health.
				s.World.Safe = m.onMainIsland
			}
			s.World.Chat = m.sayChat // STUStatescriptActionAISayChat (aichat.go)
			s.World.AI = driver.AIHooks{
				Request:    request,
				FireTarget: br.fireTarget(controller),
				Record:     br.aiRecord(controller),
				Engine:     br.engine, Controller: controller,
				Navigation: m.heroAINavigation(p),
				Sight: func(perceiver, target uint32) (bool, bool) {
					if perceiver != controller {
						return false, false
					}
					if p.npc() {
						radius, enabled := br.engine.PerceptionRange(controller, aiSight)
						return enabled && m.seesFoe(p, target, radius), true
					}
					return m.seesFoe(p, target, math.Inf(1)), true
				},
				Movement: func(entity uint32) (nodes.Movement, bool) {
					if entity != p.body || p.mover == nil {
						return nodes.Movement{}, false
					}
					return *bodyMovement(p.mover), true
				},
				Hint: func(id uint64) (uint32, bool) {
					e, ok := hints[id]
					return e, ok
				},
				Place: func(entity uint32) (expr.Vec3, bool) {
					if pl, ok := places[entity]; ok {
						return pl, true
					}
					if entity == p.body {
						at := p.mover.Position
						return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, true
					}
					return expr.Vec3{}, false
				},
				Pools: func(entity uint32) (driver.Pools, bool) {
					if entity != p.body {
						return driver.Pools{}, false
					}
					// the body's health component is there from its create (its hero's pools at full): combat makes its
					// record the first time anything asks, which in a mode where nothing has hurt or healed it yet
					// (Workshop Expanse) is this read: B15 n13 STUConfigVarGetEntityHealth <= 0 took the dead branch on a nil record
					if v := m.combat.VitalsOf(p); v != nil {
						return v.Pools(), true
					}
					return driver.Pools{}, false
				},
			}
			if stockFiller {
				s.World.AI.Difficulty, s.World.AI.SeenBy = botDifficulty(p.bot.level), m.seenByKept(br)
				s.World.Extra = m.graphVarStands(p, br, s.World.Extra)
				s.World.AI.Volume = func(q driver.VolumeQuery) int { return m.heldVolumeKept(p, br, q) }
				if m.objects != nil {
					s.World.PlaceOf = objectHost{m}.PlaceOf // the health pack Sombra's 0x0D30 faces and measures to
				}
			}
			if !p.npc() && m.waves == nil {
				s.World.AI.Stop = func() { m.stopHeroGraphMove(p, br.engine) }
			}
			m.wireFilters(s, nil)
			_, controlAI := s.World.AI.Navigation.(heroControlNavigation)
			if controlAI {
				s.World.Settings = m.modeSettings()
			}
			facts := s.World.FilterFacts
			s.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
				if entity == controller { // the controller plays the bot's body: its pawn (STUConfigVarGetPrimaryPossessedEntity)
					f := driver.EntityFacts{Player: true, Pawn: p.body, Controlled: p.body, Controller: controller, Bot: true, AIUnflagged: m.heroBrainUnflagged(p)}
					if controlAI || br.slotted {
						f.Word = playerFilter | p.teamBit()
					}
					return f, true
				}
				if facts == nil {
					return driver.EntityFacts{}, false
				}
				return facts(entity)
			}
			controllerFilters(s, controller)
		},
	})
	if err != nil {
		m.warnf("no AI for the bot %s: %v", p.Describe(), err)
		br.failed = true
		return nil
	}
	br.script = script
	if p.hero.NPC {
		m.capSpeed(p, script.Comp)
	}
	if p.bot.fill && !p.npc() && m.waves == nil {
		switch m.maps.ModeGUID {
		case guidname.ModeAssault, guidname.ModeEscort, guidname.ModeHybrid:
			// F4A holds the playing signal read by the hero AI's 0x0456.
			m.holdModeSignals(script)
		}
	}
	script.Comp.SendMessage(ai.Spawned, nil, controller)
	m.logf("%s's AI controller runs graphs %X", p.Describe(), graphs)
	return br
}

// aimHeight is how far over its feet a test press aims at a target: the middle of its hit volumes' height under its pose now,
// half its eye height when it has none. Sigma floats over his capsule: aimed at half his eye height, every bot shot passed under
// his volumes and met the barrier behind him (live 2026-11-17, Sigma_secondary rows: 0 hits on him in 6 runs).
func (m *Match) aimHeight(t *Player, tm *mover.Mover) float64 {
	entity, body := t.body, t.ownBodyGUID()
	if d := t.driven(); d != nil {
		entity, body = d.pet.Entity(), d.definition
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range (arena{m}).BodyVolumes(entity, body) {
		if len(v.Vertices) > 0 {
			for _, c := range v.Vertices {
				lo, hi = min(lo, c[1]), max(hi, c[1])
			}
			continue
		}
		lo, hi = min(lo, v.A[1]-v.Radius, v.B[1]-v.Radius), max(hi, v.A[1]+v.Radius, v.B[1]+v.Radius)
	}
	if lo > hi {
		return eyeHeightOf(tm) / 2
	}
	return (lo + hi) / 2
}

const (
	harmonyControllerGraph = 0x0BBB
	harmonyMessage         = 0x02400000000005EA
)

// graphFace is the way the bot's AI graphs turn its body themselves: Harmony's (0x0BBB), and those of a filler whose data says so ("graphFaces"), while
// one holds a button at what it faces (Sombra's 0x0D30 n21 faces a health pack while n22 holds the hack) or with no target to face (0x0D43 n13
// turns to where the translocator goes, and n19 waits for it to face there). Any other filler faces where the server's design has it look.
func (br *botBrain) graphFace(pawn uint32) (expr.Vec3, bool) {
	if br == nil || br.failed || !br.harmonySupport && !br.graphFaces {
		return expr.Vec3{}, false
	}
	face, ok := br.engine.FaceVector(pawn)
	if !ok || br.harmonySupport || br.target == 0 {
		return face, ok
	}
	for _, press := range br.engine.ButtonPresses() {
		if press.Entity == pawn && !press.Single {
			return face, true
		}
	}
	return expr.Vec3{}, false
}

// heroCommand carries the bot's AI requests to its body mover and script.
func (m *Match) heroCommand(p *Player, tick int) commands.Command {
	if mv, _ := p.steered(); p.bot.dummy && p.hasBody && mv != nil && p.bot.sentBody == p.body && wrapYaw(mv.Yaw) != wrapYaw(p.bot.sentYaw) {
		// a dummy bot aims where its body faces when something other than its command turned it: a turn the Workshop's Set
		// Facing gave it (the aim mods 28-31 for one command frame, 0x1DB2 n21) stays, where the yaw it was made with turned it
		// back the next frame. A body that faces where its last command sent it keeps the bot's own yaw (a test command's press
		// yaw, or the facing it had before a press aimed it at a player). A body no command went to yet (a respawn's, made at
		// p.spawn) turns to the bot's own yaw as before: no stock source says where a dummy respawns or which way it faces
		// (Respawn's text 07C BC88 says only "an appropriate spawn location").
		p.bot.yaw = mv.Yaw
	}
	c := commands.Command{Frame: uint32(tick), Yaw: p.bot.yaw, Subframe: commands.NoSubframe}
	if hold := p.bot.press; hold.until > tick && p.hasBody {
		if t := hold.at; t != nil && t.hasBody {
			// the body the target's controls drive (D.Va's mech, not the pilot parked in it): its middle is what is seen and hit
			tm, _ := t.steered()
			from, to := p.mover.Position, tm.Position
			dx, dz := to[0]-from[0], to[2]-from[2]
			dy := (to[1] + m.aimHeight(t, tm)) - (from[1] + eyeHeight(p))
			c.Yaw = wayYaw(dx, dz)
			c.Pitch = int(math.RoundToEven(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))
		}
		c.Buttons |= hold.buttons
		c.Forward, c.Right = hold.forward, hold.right
		return c
	}
	br := p.bot.brain
	if br == nil || br.failed || !p.hasBody {
		return c
	}
	if face, ok := br.graphFace(p.body); ok {
		flat := math.Hypot(face.X, face.Z)
		// the graph waits for the body to face the ally before it sends the orb (0x0BBB n22), so the body turns there
		c.Yaw, c.Pitch = commandAngles(m.turnAim(p, br, math.Atan2(face.X, face.Z), math.Atan2(face.Y, flat)))
		return c
	}
	if mv, _ := p.steered(); mv != nil && p.bot.skill() != nil {
		c.Yaw, c.Pitch = wrapYaw(mv.Yaw), mv.Pitch // a filler nothing turns this tick looks where it looked
	}
	graphMove := !p.npc() && m.waves == nil
	in := br.intent
	at := p.mover.Position
	switch {
	case in.HasAim && (in.Aim.X != 0 || in.Aim.Z != 0):
		c.Yaw, c.Pitch = wayYaw(in.Aim.X, in.Aim.Z), br.aimPitch()
	case !graphMove && in.Move && in.HasTarget && (in.Target.X != at[0] || in.Target.Z != at[2]):
		// INFERRED: walking with no aim it faces where it goes; the point it faced was PathGoal_AtTarget's, which is the move's
		// destination (driver.AIEngine.Intent), the same point in every graph that names both (0xB8E n3/n4)
		c.Yaw = wayYaw(in.Target.X-at[0], in.Target.Z-at[2])
	}
	if !graphMove && in.Move && in.HasTarget {
		dx, dz := in.Target.X-at[0], in.Target.Z-at[2]
		arrive := bots.Arrived
		if in.HasArrive {
			arrive = in.Arrive
		}
		if math.Hypot(dx, dz) <= arrive {
			br.engine.Arrived()
		} else {
			yaw := float64(c.Yaw) * 2 * math.Pi / 65536
			fx, fz := math.Sin(yaw), math.Cos(yaw)
			c.Forward, c.Right = walkAxes(dx, dz, fx, fz, 127)
		}
	}
	c.Buttons |= br.fires(m)
	m.aimEngaged(p, br, &c)
	return c
}

func (m *Match) heroGraphInput(p *Player, c *commands.Command, tick int) {
	if p.npc() || m.waves != nil || p.bot.press.until > tick && p.hasBody {
		return
	}
	br := p.bot.brain
	if br == nil || br.failed || !p.hasBody {
		if p.bot.graphWalk.active {
			m.stopHeroGraphMove(p, nil)
		}
		return
	}
	pawn := p.body
	if d := p.driven(); d != nil {
		pawn = d.pet.ID
		if p.bot.graphWalk.active {
			m.stopHeroGraphMove(p, br.engine)
		}
	} else {
		m.heroGraphMove(p, br, c, tick)
	}
	presses := br.engine.ButtonPresses()
	if mask := m.heroGraphActionMask(p); mask != 0 {
		c.Buttons |= br.graphActionBits(pawn, presses, mask)
		m.graphCast(p, br, c, mask, tick)
	}
	var keys []int
	for _, press := range presses {
		if press.Entity == pawn && !press.Single {
			keys = append(keys, press.Button)
		}
	}
	if forward, right, ok := driver.MoveKeysThrottle(keys); ok {
		c.Forward, c.Right = forward, right
	}
}

// wayYaw is the yaw (s16 units, a command's) of a flat way (x, z): atan2(x, z), as botBrain.steer turns a training bot.
func wayYaw(x, z float64) int {
	return wrapYaw(int(math.RoundToEven(math.Atan2(x, z) * 65536 / (2 * math.Pi))))
}

// fireTarget answers the controller's fire-control slot. The engaged target uses the engage
// state's slot, or slot 0 before it starts (0x456 n85). A filler's other slots hold the targets their own selectors pick (0x0C6F and 0x0BBB
// keep an ally in slot 1).
func (br *botBrain) fireTarget(controller uint32) func(uint32, int) (uint32, bool) {
	return func(entity uint32, slot int) (uint32, bool) {
		if entity != controller {
			return 0, false
		}
		own := 0
		if br.engine != nil { // a brain whose AI graphs never started engages nothing
			if slot, on := br.engine.EngageSlot(); on {
				own = slot
			}
		}
		if slot == own {
			return br.target, true
		}
		return br.slotTargets[slot], true
	}
}

// botFireTarget answers the bot's body, whose graphs ask its controller's target too (the Heavy Assault's gun 0x114F n58 and n63:
// a new target ends the burst and reloads).
func (p *Player) botFireTarget(entity uint32, slot int) (uint32, bool) {
	if br := p.bot.brain; br != nil && !br.failed {
		return br.fireTarget(p.entity)(entity, slot)
	}
	return 0, false
}

// aiRecord is whether the bot controller's AI fire control (component 70) holds a record of a target (expr.AIRecordAsker):
// of the target it engages (fireTarget's), of no other; target 0 asks for any. HYPOTHESIS: the records' writer is not in the client (stock server
// AI); a control that engages a target holds a record of it, and one of no target it does not engage. Another entity is
// unknown.
func (br *botBrain) aiRecord(controller uint32) func(uint32, uint32) (bool, bool) {
	return func(entity, target uint32) (bool, bool) {
		if entity != controller {
			return false, false
		}
		return br.target != 0 && (target == 0 || target == br.target), true
	}
}

// heroBrainUnflagged is STUConfigVarIsEntityFullAITeamMember of a hero bot's AI controller: of the AI definition its body names (m_aiController).
func (m *Match) heroBrainUnflagged(p *Player) bool {
	return m.deps.Graphs.EntityOf(m.heroAIDefinition(p)).AIUnflagged()
}
