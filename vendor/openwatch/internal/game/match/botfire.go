// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// The training bots' statescripts: every bot runs its own body statescript on the server from its first frame, and the
// clients that have its body get it with the create (observers). The client's copy is what draws the bot as the game
// does: its plate, name and health bar are the bar graph 0D24's (a child of 0C18), whose server side, the message entry
// n67 on 0C3C, holds a Friendly Bot's plate up (n68, #2267: guidname.MessagePlateForced) once it is told that message at its make; the
// bar shows from the client's own hit mark, which 25001 files at each hit (combat), and while a Friendly Bot is wounded
// (#4E31), and the name from the body's 29 (showBotNames). A shooter's (package bots, Shooter) weapon graph
// (0BA3, instance 4 of the bot's body) fires the volley when its fire button is held, and it takes part in combat as a
// shooter no client plays: botGun. Its shots are the weapon's (35 m/s, 19 damage, falloff: DATA, evaluated by the volley),
// flown by combat like any projectile; the clients that have its body get them as a server projectile and a shot record,
// which needs the volley's state on in the bot's remote statescript (observers, VolleyHolder). A bot held by a status or
// a knock-down neither walks nor fires (botHeld).

// plateLeave is the extra range for an already visible fallback plate.
const plateLeave = 1.0

// plateSettings are the nameplates' range and health bar timeout (graph.Record.Nameplates); 0 and 0 without the data, when only
// a forced plate or a teammate's stands.
func (m *Match) plateSettings() (reach, hold float64) {
	if m.deps.Graphs == nil {
		return 0, 0
	}
	r, _ := m.deps.Graphs.Record(guidname.DataNameplates)
	reach, hold, _ = r.Nameplates()
	return reach, hold
}

// plated keeps authored forced plates and supplies a fallback for bots outside the client's visibility pass.
func (m *Match) plated(b *bots.Bot, up bool) bool {
	if g := m.guns[b]; g != nil && g.script != nil && forcesPlate(g.script.Comp) { // from main
		return true
	}
	if b.NoticeEntity != 0 && m.deps.Graphs != nil {
		if _, ok := m.botControllerDefinition(b); ok {
			for class := range m.deps.Graphs.Bodies()[b.Body].ComponentFields {
				if clientcomp.Builds(class, 43) {
					// Linked component 43 is stamped for graph 0D24's local visibility test.
					return false
				}
			}
		}
	}
	for _, p := range m.players {
		if !p.gone && !m.maps.FreeForAll && p.team == b.Team {
			return true
		}
	}
	reach, hold := m.plateSettings()
	if b.PlayerHitAt > 0 && m.now-b.PlayerHitAt < hold {
		return true
	}
	if up {
		reach += plateLeave
	}
	middle := combat.Vec{b.Position[0], b.Position[1] + m.bodyMiddle(b.Entity), b.Position[2]}
	for _, p := range m.players {
		if !p.spawned || !p.hasBody || p.gone {
			continue
		}
		eye := eyeOf(p)
		line := combat.Vec{middle[0] - eye[0], middle[1] - eye[1], middle[2] - eye[2]}
		far := math.Sqrt(line[0]*line[0] + line[1]*line[1] + line[2]*line[2])
		if far > reach {
			continue
		}
		if far < 1e-6 {
			return true
		}
		ray := combat.Vec{line[0] / far, line[1] / far, line[2] / far}
		if _, blocked := combat.RayWorld(m.combatCollision(), combat.Vec(eye), ray, far); !blocked {
			return true
		}
	}
	return false
}

// The engine's "spawned", game message 0013.025 (ids message.spawned, expr.Names.AI().Spawned): a bot's script is told it at
// its make. 0BA8 n8 begins the bot's pose with it (n4: #1BE7, its graph's own default, picks the arms raised with the guns, a
// Friendly Bot's body setting it false), and the shooter's behaviour waits on it before it fires (botai.go).

// plateReceive is a message state's receive subgraph, which it begins at its message (nodes.gameMessageEntry).
const plateReceive = stuname.M_receivingSubgraphPlug

// plateKey is a message state on guidname.MessagePlateForced in one instance.
type plateKey struct {
	inst *runtime.Instance
	node *graph.Node
}

// knockedDown is the knocked-down script that Earthshatter, Sigma's rock and the Charge's end play on what they hit.
const knockedDown = 0x224E

// botSlotBase is the slot of the first bot gun: past every player's.
const botSlotBase = 1000

// The shooter's guns are the hard points its volley's muzzle names (combat.MuzzleHardPoint: the weapon 0BA3 turns its variable
// #1B3D between the model's hard points 5 and 7 before each volley, n59 to n61), placed by the bot's model under its pose
// (botNode). Each shot leaves from its gun toward what the bot's facing meets first, less the share of the gun's side offset
// it keeps there (bots.gun_kept, HYPOTHESIS). After commit 3f81ba07, where the guns were the
// ends of the arm capsules by hand (0.55 m to each side, 1.40 m up, 0.86 m ahead) and fired in turn.

// botGun is a training bot's statescript on the server, and the bot as combat, the projectiles and the observers see it.
type botGun struct {
	m      *Match
	bot    *bots.Bot
	script *driver.BodyScript
	stats  *stats.Record
	failed bool
	plate  map[plateKey]bool // the message states on guidname.MessagePlateForced told since they began
	fired  int               // the shots a shooter has fired
	// muzzleHeight is how far over its feet the gun its last shot left from was.
	muzzleHeight float64
	// pushes are the velocity entries its script's movement actions hung this frame (a Rocket Punch's throw, 0xD07 n58),
	// for the bot's flight mover (hangBotPushes).
	pushes []mover.VelocityEntry
}

var (
	_ combat.Combatant  = (*botGun)(nil)
	_ combat.BotShooter = (*botGun)(nil)
	_ interface {
		HoldVolleys() bool
		ServerShooter() bool
	} = (*botGun)(nil)
)

// gunOf is the bot's gun, made the first time it is asked for (its first frame, or its create to a client); nil for a
// dead bot that has none and when its script failed.
func (m *Match) gunOf(b *bots.Bot) *botGun {
	if g, ok := m.guns[b]; ok {
		if g.failed {
			return nil
		}
		return g
	}
	if b.Dead {
		return nil
	}
	return m.newGun(b)
}

// statusHost is the statescript the statuses put on a training bot run in (a launch, an aura, a strike's aura): its own
// body statescript. nil for a dead bot and when the script failed.
func (m *Match) statusHost(b *bots.Bot) *botGun {
	if b.Dead {
		return nil
	}
	return m.gunOf(b)
}

// botHeld reports whether a status or a knock-down holds the bot: an aura's instance (a sleep, a stun) or a launched
// knocked-down script, with one of its animation states on. Another launched graph's animation (Halt's pull, a hack)
// does not hold it.
func (m *Match) botHeld(b *bots.Bot) bool {
	g := m.guns[b]
	if g == nil || g.failed || g.script == nil {
		return false
	}
	for _, inst := range g.script.Comp.Instances() {
		if inst.Stopped || !(inst.Aura != 0 || (inst.Launched && inst.Graph.Index == knockedDown)) {
			continue
		}
		for _, node := range inst.Graph.States {
			if node == nil || node.Class != "STUStatescriptStateAnim" {
				continue
			}
			if s := inst.NodeState(node); s != nil && s.Active {
				return true
			}
		}
	}
	return false
}

// newGun runs the bot's hero's body statescript for it from this tick.
func (m *Match) newGun(b *bots.Bot) *botGun {
	if m.guns == nil {
		m.guns = map[*bots.Bot]*botGun{}
	}
	g := &botGun{m: m, bot: b, stats: stats.NewRecord()}
	m.guns[b] = g
	graphRespawn := m.maps.MapGUID == guidname.MapPracticeRange && m.maps.ModeGUID == guidname.ModePracticeRange && !b.Summoned()
	config := driver.Config{
		Hero: b.Hero, Entity: b.Entity, StartFrame: m.tick, Quanta: retailQuanta, Mode: m.maps.ModeGUID, Health: b.Health,
		Body: b.Body, Graphs: m.deps.Graphs, RayFilters: m.deps.RayFilters, Names: m.deps.Names, Encoder: m.deps.Encoder, Rand: m.random, Log: m.deps.Log.Infof,
		Registry: m.deps.nodes(), StateTrace: m.deps.Settings.StateTrace, NoAsked: m.deps.Settings.NoAskedClasses,
		Rules: m.rulesTable, Swaps: &m.graphSwaps, Filter: m.botFilter(nil, b), Wire: m.wireBotScript, OwnServerOnly: true, CatchUp: driver.ServerCatchUp,
		Controller: b.NoticeEntity, // its AI controller (filterFacts): DB742151(self) of the gun's damage, 0xBA3 n28
	}
	if graphRespawn {
		config.Position = &b.Position
		config.Facing = &[2]int{int(math.RoundToEven(b.Yaw)), 0}
	}
	script, err := driver.New(config)
	if err != nil {
		m.warnf("no statescript for the bot %08X (%s): %v", b.Entity, b.Name, err)
		g.failed = true
		return nil
	}
	g.script = script
	if graphRespawn && script.Comp.Running(0xBA8) != nil {
		script.World.Respawn = m.queueBodyRespawn
	}
	script.Comp.SendMessage(m.deps.Names.AI().Spawned, nil, b.Entity)
	return g
}

// assertPlate holds the plate up on each of the bot's message states on guidname.MessagePlateForced while the bot is plated, telling
// each that is on the message once, and takes it down while it is not, leaving the state's receive subgraph.
func (g *botGun) assertPlate() {
	up := g.m.plated(g.bot, len(g.plate) > 0)
	for _, inst := range g.script.Comp.Instances() {
		if inst.Stopped {
			continue
		}
		for _, node := range g.m.plateStates(inst.Graph) {
			key := plateKey{inst, node}
			if !runtime.NodeStateIsOn(inst, node) || up == g.plate[key] {
				continue
			}
			if up {
				g.script.Comp.SendMessageTo(inst, runtime.Delivery{Message: guidname.MessagePlateForced, Sender: g.bot.Entity})
				if g.plate == nil {
					g.plate = map[plateKey]bool{}
				}
				g.plate[key] = true
			} else {
				inst.ExitSubgraph(node, plateReceive)
				delete(g.plate, key)
			}
		}
	}
	for key := range g.plate {
		if key.inst.Stopped || !runtime.NodeStateIsOn(key.inst, key.node) {
			delete(g.plate, key)
		}
	}
}

// plateStates are a graph's message states on guidname.MessagePlateForced, read once for each graph.
func (m *Match) plateStates(gr *graph.Graph) []*graph.Node {
	if nodes, ok := m.plates[gr]; ok {
		return nodes
	}
	var nodes []*graph.Node
	for _, node := range gr.Nodes {
		if node.ClientOnly || !node.IsState() {
			continue
		}
		if cfg, ok := node.Field("m_gameMessage").(data.Object); ok && data.GUID(cfg["m_gameMessage"]) == guidname.MessagePlateForced {
			nodes = append(nodes, node)
		}
	}
	if m.plates == nil {
		m.plates = map[*graph.Graph][]*graph.Node{}
	}
	m.plates[gr] = nodes
	return nodes
}

// wireBotScript gives a bot's statescript the filter facts of the entities the match knows, as the bot's own (no viewer's)
// words, its callout options and voice lines, and the reach of the statuses and the game messages to other
// scripts, unless the bots' statuses are off: its first frame runs wired. Its own word is its create's without a viewer's
// ally bit (newGun), which the bar's parent 0C18 asks of it (n2) before it adds the bar graph.
func (m *Match) wireBotScript(script *driver.BodyScript) {
	m.wireModels(script)
	m.wireFilters(script, nil)
	script.World.HiddenFrom = m.hiddenFrom
	// STUStatescriptStateDisableFriendlyCollisionResolution (friendly.go)
	script.World.Friendly = m.resolveFriendly
	script.World.Settings = m.modeSettings() // STUConfigVarGetMasterEntity: the mode entity, for a bot as for a body
	script.World.Listeners = m.listeners     // "everyone" and the notice targets (STUConfigVarSeenByEntitiesList) its ability graphs send to
	// the frames of the bodies and objects its statuses' graphs turn vectors by (STUConfigVarGetVectorRelativeToEntity, a MoveTo's
	// destinationEntity), as a player's body's script has them (wireScript): the hook's pull (0x1C9 n0) runs in the bot's script
	script.World.Frames, script.World.CarrierFrames = m.scriptFrame, m.carrierFrame
	if !m.deps.Settings.NoComms && m.deps.Comms != nil {
		script.World.Comms = commsAnswers{m}
		script.World.Speech = m.speakFor
	}
	script.World.Deliver, script.World.Hold = m.deliver, m.hold
	script.World.Refresh = m.refreshHold
	script.World.Destroy = func(_, entity uint32) { // its own graphs take a summoned bot away (0x0A5B, 0x0B4E; from main)
		if entity != script.Comp.Entity {
			return
		}
		for _, b := range m.bots {
			if b.Entity == entity && b.Summoned() && !slices.Contains(m.botsGone, b) {
				m.botsGone = append(m.botsGone, b)
			}
		}
	}
	m.wireStatuses(script)
	// its statuses' graphs read the made entities that put them on it (a Graviton Surge's pull, 0x261 n18, goes toward where
	// the surge is)
	m.wireMade(script)
	// A bot's statuses change health too, and that is combat's to do.
	m.wireDamage(script)
}

// dropGun forgets the gun of a bot that is gone.
func (m *Match) dropGun(b *bots.Bot) {
	if g, ok := m.guns[b]; ok {
		if g.script != nil {
			g.script.Retire()
		}
		delete(m.guns, b)
	}
	for _, p := range m.players {
		p.seen.remove(b.Entity)
	}
}

// botsFire runs the bots' body scripts with the buttons their controllers request.
func (m *Match) botsFire(tick int) {
	for _, b := range m.bots {
		if g := m.gunOf(b); g != nil {
			g.step(tick)
		}
	}
}

// startLaunched begins what another entity launched on the bot since its script's last frame and its new aura instances
// (runtime.Component.StartLaunched) before anything of this tick moves it, as a player's body begins them before its mover
// step (movement.go): the client creates and starts every instance new in the sync at once (
// ), so what the instance begins (an Attach's hold, a movement action's caps) is on the body before the frame a
// push given with the launch lands on, whether a flight, a MoveTo or an Attach carries it. Its velocity entries hang with
// the frame's own (hangBotPushes, after the script's frame).
func (g *botGun) startLaunched() {
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			g.m.warnf("the bot %08X's statescript failed: %v", g.bot.Entity, failure)
			g.m.noteCrash("bot", nil, compOf(g.script), failure, "the training bot's statescript stops")
			g.failed = true
		}
	}()
	if g.failed || g.script == nil {
		return
	}
	g.script.Comp.StartLaunched()
}

func (g *botGun) step(tick int) {
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			g.m.warnf("the bot %08X's statescript failed: %v", g.bot.Entity, failure)
			g.m.noteCrash("bot", nil, compOf(g.script), failure, "the training bot's statescript stops")
			g.failed = true
		}
	}()
	b := g.bot
	if g.failed || g.script == nil || tick <= g.script.Frame {
		return
	}
	buttons := 0
	br := g.m.brainOf(b)
	if f := br.fires(g.m); f != 0 && !b.Dead && !g.m.botHeld(b) {
		buttons = f // bots.fire_input: logical button 20, the bit 0x01 (driver.ButtonEdges)
	}
	yaw, pitch := g.aim(br)
	pos := b.Position
	view := &driver.View{Yaw: yaw, Pitch: pitch}
	g.assertPlate()
	knock, speed := g.m.botScales(b)
	if g.script.World.Pushes == nil {
		g.script.World.Pushes = func(entries []mover.VelocityEntry) { g.pushes = append(g.pushes, entries...) }
	}
	g.script.Run(driver.Command{
		Frame: tick, Buttons: buttons, View: view, Position: &pos, Collision: g.m.scriptCollision(), KnockScale: &knock,
		SpeedScale: &speed, Movement: g.m.botMovement(b), WallAhead: g.m.botWall(b),
		HeldStatus: g.m.botPullStatus(b), HeldLeft: g.m.botPullLeft(b),
	})
	g.m.hangBotPushes(g)
	g.m.holdBotPull(b, g.script)
	if moved, ok := g.script.TakeMove(); ok {
		g.m.moveBot(b, moved, tick) // a state of its statescript moved the body (a TeleportTo, a MoveTo with no held flight)
	}
	if len(g.script.Comp.Shots) > 0 && (g.m.controller.IsPractice() || b.Shooter()) {
		g.m.combat.Command(g, commands.Command{
			Frame: uint32(tick), Buttons: buttons, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe,
		})
	}
}

// aim is the view (yaw, pitch) of the bot: its facing, which turns to its AI's aim (the shooter 0xB92 aims along its facing
// when its behaviour began, so it fires along its spawn facing at the bots across from it), and the aim's pitch.
func (g *botGun) aim(br *botBrain) (yaw, pitch int) {
	return int(math.RoundToEven(g.bot.Yaw)), br.aimPitch()
}

// ShotLine implements combat.ShotLiner: a shooter's shot leaves from the gun its volley names (the muzzle hard point, placed by
// the bot's model under its pose where the bot stands and faces), toward what its facing meets first from the guns' middle
// (the hard point's height and reach on the bot's middle line) less the share of the gun's side offset kept there
// (expr.Names.BotPoses' GunKept, the table's bots.gun_kept, HYPOTHESIS). False for a volley that names no hard point the model
// has: the shot then leaves from the eye along the aim. After commit 3f81ba07.
func (g *botGun) ShotLine(muzzle uint64, _ int, _ combat.Vec) (combat.Vec, combat.Vec, bool) {
	b := g.bot
	at, ok := g.m.botNode(b, muzzle)
	if muzzle == 0 || !ok || g.m.deps.Names == nil {
		return combat.Vec{}, combat.Vec{}, false
	}
	yaw := b.Yaw * 2 * math.Pi / 65536
	s, c := math.Sin(yaw), math.Cos(yaw)
	side, height, ahead := float64(at[0]), float64(at[1]), float64(at[2])
	mid := combat.Vec{b.Position[0] + ahead*s, b.Position[1] + height, b.Position[2] + ahead*c}
	point := g.m.combat.AimPoint(g, mid, combat.Vec{s, 0, c}, combat.Range)
	gun := combat.Vec{mid[0] + side*c, mid[1], mid[2] - side*s}
	kept := g.m.deps.Names.BotPoses().GunKept
	aim := combat.Vec{point[0] + side*kept*c, point[1], point[2] - side*kept*s}
	d := combat.Vec{aim[0] - gun[0], aim[1] - gun[1], aim[2] - gun[2]}
	n := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if n < 1e-4 {
		return combat.Vec{}, combat.Vec{}, false
	}
	g.muzzleHeight, g.fired = height, g.fired+1
	return gun, combat.Vec{d[0] / n, d[1] / n, d[2] / n}, true
}

// FireControlPoint implements combat.FireControlled: an entry of the fire control of the AI definition the bot's body names.
func (g *botGun) FireControlPoint(i int) uint64 {
	if g.m.deps.Graphs == nil {
		return 0
	}
	graphs := g.m.deps.Graphs
	body := graphs.Bodies()[g.bot.Body]
	def := body.AI // a hero bot's (herobrain.go); a training bot's is its Controller (brainOf)
	if def == 0 {
		def = body.Controller
	}
	return pointAt(entities.FireControlPoints(graphs.EntityOf(def)), i)
}

// The methods below make a botGun a combat.Combatant, an observers.Viewer and an observers.Body: a bot is a shooter
// and a body, never a viewer.

func (g *botGun) Slot() int                              { return botSlotBase + int(g.bot.Entity-bots.Entity) }
func (g *botGun) Name() string                           { return g.bot.Name }
func (g *botGun) Ready() bool                            { return false }
func (g *botGun) Seen(uint32) bool                       { return false }
func (g *botGun) Tracks(uint32) bool                     { return false }
func (g *botGun) SeenBodies() []uint32                   { return nil }
func (g *botGun) Queue(...*world.EntityUpdate)           {}
func (g *botGun) Connected() bool                        { return false }
func (g *botGun) Spawned() bool                          { return true }
func (g *botGun) Body() uint32                           { return g.bot.Entity }
func (g *botGun) HasBody() bool                          { return true }
func (g *botGun) Script() *driver.BodyScript             { return g.script }
func (g *botGun) Feet() [3]float64                       { return g.bot.Position }
func (g *botGun) NewestFrame() int                       { return g.m.tick }
func (g *botGun) Entity() uint32                         { return g.bot.Entity }
func (g *botGun) PlayerSlot() int                        { return -1 }
func (g *botGun) Team() int                              { return g.bot.Team }
func (g *botGun) Gone() bool                             { return g.m.guns[g.bot] != g }
func (g *botGun) Crouched() bool                         { return false }
func (g *botGun) BodyGUID() uint64                       { return g.bot.Body }
func (g *botGun) Quanta() int                            { return retailQuanta }
func (g *botGun) Stats() *stats.Record                   { return g.stats }
func (g *botGun) Fire() *onfire.Tracker                  { return nil }
func (g *botGun) PlayerEntity() uint32                   { return 0 }
func (g *botGun) Pools() [3]float64                      { return [3]float64{g.bot.Health} }
func (g *botGun) QueueReliable(uint32, jamcodec.Message) {}
func (g *botGun) QueueModeFrame(*bits.Writer)            {}
func (g *botGun) ModeCMFD() int                          { return 1 }

// shotContactSet is the contact set of the shooter's projectile (0BA3 n28's 1476: m_contactSet 049 00F7, DATA): the
// material of what its shot strikes chooses the impact its victim's client plays.
const shotContactSet = 0x00F7

// Muzzle implements combat.BotShooter: the bot at the height of the gun its last shot left from (its feet before its first).
func (g *botGun) Muzzle() combat.Vec {
	b := g.bot
	return combat.Vec{b.Position[0], b.Position[1] + g.muzzleHeight, b.Position[2]}
}

// ContactSet implements combat.BotShooter.
func (g *botGun) ContactSet() uint16 { return shotContactSet }

// HoldVolleys implements observers.VolleyHolder.
func (g *botGun) HoldVolleys() bool { return true }

// EagerValues implements observers.EagerBody: a bot's values go to the clients the tick they change, its flinch's
// tenth of a second among them.
func (g *botGun) EagerValues() bool { return true }

// ServerShooter implements projectiles.ServerShooter.
func (g *botGun) ServerShooter() bool { return true }

// String is for logs.
func (g *botGun) String() string { return fmt.Sprintf("bot %08X", g.bot.Entity) }

// BotShown implements combat.Arena: a bot's create goes to the viewer, and its statescript is watched for that client.
func (a arena) BotShown(viewer combat.Combatant, b *bots.Bot, create *world.EntityUpdate) {
	p, ok := viewer.(*Player)
	if !ok {
		return
	}
	if g := a.m.gunOf(b); g != nil {
		p.seen.add(b.Entity, false)
		a.m.combat.Observers().Created(p, g, create)
	}
}
