// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// A training bot's AI is its spawner's graphs (the patrol 0xB8E, the shooter 0xB92), run on the server for the bot's
// controller entity (bots.Bot.NoticeEntity), as the game ran its AI on a controller that plays the bot's body: GetOwner of the
// graphs is the controller, its pawn the bot's body (after commit c6a7e5c6
// internal/game/match/botai.go). The clients never get the controller's script (the AI states' client classes are a stub or
// only file a request, docs, training-bots section 10.1). Its AI states reach the engine (driver.AIEngine): the
// behaviour it selects, the move's point and arrival distance, the aim and the trigger; the walk to the point is the bot's
// body's (bots.Bot.Goal), whose end raises the move's events, and the trigger presses the fire its fire request names on the
// bot's body script (botGun.step). The controller lives as long as the spawner's bot: a respawned bot's new body is its pawn,
// and it is told the engine's "spawned" again (the shooter's 0xB92 n17 waits 2.75 s on it before it fires again).
//
// The controller also runs its definition's own graphs: every bot body (1403, 143E, 146E, 14ED) names its AI controller
// definition ...1404 in m_defaultController (graph.Body.Controller), whose roots are the idle 0xBC1 (a behaviour of utility 0.1, under
// the spawner's 1.0 ones) and 0xC10; a bot whose spawner gives no graph stands by them.

// botBrain is a training bot's AI controller.
type botBrain struct {
	began  int // the tick it was made
	script *driver.BodyScript
	engine *driver.AIEngine
	intent driver.AIIntent
	failed bool
	pawn   *bots.Bot // the bot whose body the controller plays now
	target uint32    // the engaged target in the fire control's attack slot
	// slotTargets are the targets of the fire control's other slots, for a filler (slotted): its AI's graphs keep one for each ability.
	slotTargets    map[int]uint32
	slotsDue       int // the tick that looks for them again
	volume         int // the tactical volume its graphs were last answered (heldVolumeKept), until volumeDue
	volumeDue      int
	hurt           recentDamage
	packsDue       int // the tick that answers its graphs' searches for packs again (trackPacks)
	slotted        bool
	seenBy         map[driver.SeenByQuery]seenCount // botworld.go
	harmonySupport bool
	graphFaces     bool // its graphs turn its body themselves (bot_heroes.json, "graphFaces")
	// buttons is the command bit of each input its fire control maps (fireButtons; nil: bots.fire_input alone, primary fire).
	buttons      map[uint64]int
	modeGraphs   heroModeGraphs
	graphPressed map[[3]int]bool
}

// fireButtons is the command button bit of each input the AI definition's fire control maps: STUAITargetingComponent m_initialFireControls, a list
// of STUAIWeaponFireControlInfo whose m_weaponID (the weapon an ai.face_aim request or an ai.engage state names) presses logical
// button m_logicalFireButton (driver.ButtonBit). DATA: the hero AI 0x1853 maps bots.fire_input 0x23A -> 20 (primary) and 0x250 -> 29
// (secondary), the one its engage state names; 0x118E maps 0x23A -> 20 alone. nil for a definition with no such list.
func fireButtons(def graph.Entity) map[uint64]int {
	var out map[uint64]int
	for weapon, button := range entities.FireButtons(def) {
		bit, ok := driver.ButtonBit(button)
		if !ok {
			continue
		}
		if out == nil {
			out = map[uint64]int{}
		}
		out[weapon] = bit
	}
	return out
}

// buttonOf is the command bit the controller's fire control maps to an input.
func (br *botBrain) buttonOf(m *Match, input uint64) int {
	if br.buttons != nil {
		return br.buttons[input]
	}
	if input == m.deps.Names.AI().FireInput {
		return commands.Fire
	}
	return 0
}

// brainEngine is the AI engine of a bot's controller, given its definition's inertia bonus (entities.InertiaBonus: 0.1 on
// every controller of the data, the training bots' 0x1404 and the hero AI 0x1853 among them), as a made controller's is
// (entities.Set newAI).
func brainEngine(names expr.AINames, definition graph.Entity) *driver.AIEngine {
	engine := driver.NewAIEngine(names)
	engine.SetInertiaBonus(entities.InertiaBonus(definition))
	return engine
}

// dropBrain forgets the AI controller of a bot that is gone, its script retired.
func (m *Match) dropBrain(controller uint32) {
	if br, ok := m.brains[controller]; ok {
		if br.script != nil {
			br.script.Retire()
		}
		delete(m.brains, controller)
	}
}

// brainOf is the bot's AI controller, made the first time it is asked for; nil for a bot whose spawner gives it no graph and
// when its script failed.
func (m *Match) brainOf(b *bots.Bot) *botBrain {
	graphs := m.brainGraphs(b)
	if b.NoticeEntity == 0 || len(graphs) == 0 {
		return nil
	}
	ai := m.deps.Names.AI()
	if br, ok := m.brains[b.NoticeEntity]; ok {
		if br.failed {
			return nil
		}
		if br.pawn != b { // a respawned bot: the controller plays its new body, which spawned
			br.pawn = b
			br.script.Comp.SendMessage(ai.Spawned, nil, b.NoticeEntity)
		}
		return br
	}
	if m.brains == nil {
		m.brains = map[uint32]*botBrain{}
	}
	var definition graph.Entity
	if m.deps.Graphs != nil {
		definition, _ = m.deps.Graphs.EntityDef(m.deps.Graphs.Bodies()[b.Body].Controller)
	}
	br := &botBrain{engine: brainEngine(ai, definition), pawn: b}
	if m.controller.IsPractice() {
		br.buttons = fireButtons(definition)
	}
	m.brains[b.NoticeEntity] = br
	overrides := map[int][]runtime.VarValue{}
	vars := brainVars(b)
	for _, index := range b.Graphs() {
		overrides[index] = vars
	}
	hints := map[uint64]uint32{}
	places := map[uint32]expr.Vec3{}
	for _, h := range m.deps.Bots.Hints(m.maps.MapGUID) {
		hints[h.Identifier] = h.Entity
		places[h.Entity] = expr.Vec3{X: h.Place[0], Y: h.Place[1], Z: h.Place[2]}
	}
	controller := b.NoticeEntity
	script, err := driver.New(driver.Config{
		Entity: controller, StartFrame: m.tick, Quanta: retailQuanta, Mode: m.maps.ModeGUID, Initial: graphs,
		Graphs: m.deps.Graphs, RayFilters: m.deps.RayFilters, Names: m.deps.Names, Encoder: m.deps.Encoder, Rand: m.random,
		Log: m.deps.Log.Infof, Registry: m.deps.nodes(), Rules: m.rulesTable, Overrides: overrides, NoOwner: true, CatchUp: driver.ServerCatchUp,
		Wire: func(s *driver.BodyScript) {
			s.World.Chat = m.sayChat // STUStatescriptActionAISayChat (aichat.go)
			s.World.AI = driver.AIHooks{
				Request:    br.engine.Request,
				FireTarget: br.fireTarget(controller),
				Record:     br.aiRecord(controller),
				Engine:     br.engine, Controller: controller,
				Navigation: madeHost{m},
				Hint: func(id uint64) (uint32, bool) {
					e, ok := hints[id]
					return e, ok
				},
				Place: func(entity uint32) (expr.Vec3, bool) {
					if p, ok := places[entity]; ok {
						return p, true
					}
					if entity == br.pawn.Entity {
						at := br.pawn.Position
						return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, true
					}
					return expr.Vec3{}, false
				},
				Pools: func(entity uint32) (driver.Pools, bool) {
					if entity != br.pawn.Entity {
						return driver.Pools{}, false
					}
					if v := m.combat.Vitals(entity); v != nil {
						return v.Pools(), true
					}
					health := br.pawn.Health
					if br.pawn.Dead {
						health = 0
					}
					return driver.WholePools([3]float64{health}, [3]float64{br.pawn.Health}), true
				},
			}
			m.wireFilters(s, nil)
			// its sends reach the match: the spawner's graph tells its pawn (0xBE6 n12 sends 0x5A1 to STUConfigVarGetPrimaryPossessedEntity(self), the
			// tutorial's first bot's 0xB4E n23 holds it alive on it). Main runs the spawner's graphs on the bot itself
			// (botfire.go summon), where the message is the bot's own; here the controller plays it and delivers it.
			s.World.Deliver, s.World.Hold = m.deliver, m.hold
			s.World.Refresh = m.refreshHold
			facts := s.World.FilterFacts
			s.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
				if entity == controller { // the controller plays the bot's body: its pawn (STUConfigVarGetPrimaryPossessedEntity)
					return driver.EntityFacts{Player: true, Pawn: br.pawn.Entity, Controlled: br.pawn.Entity, Controller: controller, Bot: true, AIUnflagged: m.brainUnflagged(br.pawn.Body)}, true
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
		m.warnf("no AI for the bot %08X (%s): %v", b.Entity, b.Name, err)
		br.failed = true
		return nil
	}
	br.script = script
	script.Comp.SendMessage(ai.Spawned, nil, controller)
	return br
}

// scriptRand is the random source of every script of the match (bodies, controllers, AI, made entities, the mode): the
// deps' when they give one, else ONE stream (expr.NewSharedRand) seeded from the match's seed (seedOf), as the voice lines are. The client's scripts all draw from the game thread's one generator (expr.sharedRand), so two
// instances of a graph draw different values in turn (the three shooters' 0xB92 n2/n3 Wait 1.75-2.5 s drift apart),
// where a stream per component seeded alike drew the same values everywhere.
func (m *Match) scriptRand() expr.Rand {
	if m.deps.Rand != nil {
		return m.deps.Rand
	}
	return expr.NewSharedRand(m.seed)
}

// brainUnflagged is STUConfigVarIsEntityFullAITeamMember of a training bot's AI controller: of the definition its body names (m_defaultController).
func (m *Match) brainUnflagged(bodyGUID uint64) bool {
	if m.deps.Graphs == nil {
		return false
	}
	body, ok := m.deps.Graphs.Bodies()[bodyGUID]
	return ok && m.deps.Graphs.EntityOf(body.Controller).AIUnflagged()
}

// brainGraphs are the graphs a bot's AI controller runs: its controller definition's (the body's m_defaultController), then the
// spawner's.
func (m *Match) brainGraphs(b *bots.Bot) []int {
	var graphs []int
	if m.deps.Graphs != nil {
		if body, ok := m.deps.Graphs.Bodies()[b.Body]; ok && body.Controller != 0 {
			for _, g := range m.deps.Graphs.EntityOf(body.Controller).Graphs {
				if g.Graph != graph.NoGraph && !slices.Contains(graphs, g.Graph) {
					graphs = append(graphs, g.Graph)
				}
			}
		}
	}
	for _, g := range b.Graphs() {
		if !slices.Contains(graphs, g) {
			graphs = append(graphs, g)
		}
	}
	return graphs
}

// brainVars are the variables the spawner sets on its graphs: a list of identifiers or an int, by the identifier's variable.
func brainVars(b *bots.Bot) []runtime.VarValue {
	var out []runtime.VarValue
	for id, raw := range b.GraphVars() {
		var list []string
		var number int
		var value expr.Value
		switch {
		case json.Unmarshal(raw, &list) == nil:
			items := expr.Array{}
			for _, s := range list {
				guid, _ := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
				items = append(items, expr.Asset{GUID: guid})
			}
			value = items
		case json.Unmarshal(raw, &number) == nil:
			value = number
		default:
			continue
		}
		out = append(out, runtime.VarValue{Scope: expr.InstanceScope, ID: int(id & 0xFFFF), Value: value})
	}
	return out
}

// think runs the controller's frame of the tick and reads what it asks of its pawn now; a panic ends the controller (the bot
// then stands and holds no button), as a panic ends a body's script.
func (br *botBrain) think(m *Match, tick int) {
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			m.warnf("a training bot's AI failed: %v; its bot stands", failure)
			m.noteCrash("bot", nil, compOf(br.script), failure, "the training bot's AI stops; its bot stands")
			br.failed = true
			br.intent = driver.AIIntent{}
		}
	}()
	if tick <= br.script.Frame {
		return
	}
	c := driver.Command{Frame: tick}
	if br.slotted {
		c.Collision = m.scriptCollision() // a filler's graphs cast rays: 0x0D30 n25 looks whether a wall hides the health pack
	}
	br.script.Run(c)
	br.engine.Choose()
	br.intent = br.engine.Intent()
}

// steer gives the bot its AI's move and aim for the walk of this tick.
func (br *botBrain) steer(b *bots.Bot) {
	in := br.intent
	if b.Dead || !in.Move || !in.HasTarget {
		b.Goal(nil, 0)
	} else {
		to := [3]float64{in.Target.X, in.Target.Y, in.Target.Z}
		b.Goal(&to, in.Arrive) // no arrival distance named: the client's 0.5 m (driver.AIIntent.Arrive)
	}
	if in.HasAim && (in.Aim.X != 0 || in.Aim.Z != 0) {
		yaw := int(math.RoundToEven(math.Atan2(in.Aim.X, in.Aim.Z) * 65536 / (2 * math.Pi)))
		b.Face(&yaw)
	} else {
		b.Face(nil)
	}
}

// heard tells the controller how the bot's walk ended (the move's arrived or failed event).
func (br *botBrain) heard(o bots.Outcome) {
	switch o {
	case bots.Reached:
		br.engine.Arrived()
	case bots.Blocked:
		br.engine.Failed()
	}
}

// fires reports whether the AI presses its pawn's primary fire now: a trigger is on while its fire request names the input
// the AI controllers' fire control maps to logical button 20 (ids bots.fire_input).
func (br *botBrain) fires(m *Match) int {
	if br == nil || br.failed || !br.intent.Fire {
		return 0
	}
	return br.buttonOf(m, br.intent.Input)
}

// aimPitch is the pitch (s16 units, positive down) of the AI's aim; 0 with none.
func (br *botBrain) aimPitch() int {
	if br == nil || !br.intent.HasAim {
		return 0
	}
	a := br.intent.Aim
	n := math.Sqrt(a.X*a.X + a.Y*a.Y + a.Z*a.Z)
	if n < 1e-9 {
		return 0
	}
	return int(math.RoundToEven(-math.Asin(a.Y/n) * 65536 / (2 * math.Pi)))
}
