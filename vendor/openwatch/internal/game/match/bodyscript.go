// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroes"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// sumPools are the pools added up: the body statescript's health.
func sumPools(p heroes.Pools) float64 { return p[0] + p[1] + p[2] }

// startBodyScript gives the player's new body its statescript; the old body's stops. It runs from the newest command
// frame on, its world wired and the player's before its first frame, and its full frame goes in the queue behind the create
// (driver.BodyScript.Created). It returns the create the script is hooked to, which the caller queues before the next frames.
func (m *Match) startBodyScript(p *Player, create *world.EntityUpdate) *world.EntityUpdate {
	if p.bot == nil && p.bodyScript != nil && p.bodyScript.CreateArrived() {
		p.acksCreates = true
	}
	m.stopBodyScript(p)
	health := sumPools(p.pools())
	if m.deps.Settings.Health != nil {
		health = *m.deps.Settings.Health
	}
	kept := p.takeUltimate()
	cfg := driver.Config{
		Hero: p.hero.GUID, Entity: p.body, StartFrame: m.newestFrame(p), Quanta: p.quanta, Mode: m.maps.ModeGUID,
		Health: health, Charge: kept.charge, Body: p.keyedBodyGUID(), Withheld: m.deps.Settings.Withheld, Graphs: m.deps.Graphs,
		RayFilters: m.deps.RayFilters, Names: m.deps.Names, Encoder: m.deps.Encoder, Rand: m.random, Log: m.deps.Log.Infof, Registry: m.deps.nodes(), StateTrace: m.deps.Settings.StateTrace,
		Rules: m.rulesFor(p), Swaps: &m.graphSwaps, Filter: m.bodyFilter(p), NoAsked: m.deps.Settings.NoAskedClasses, Controller: controllerOf(p), OwnServerOnly: true, Settings: p.settings,
		Movement: bodyMovement(p.mover), Position: &p.mover.Position, Facing: m.facing(p.mover),
		Wire: func(script *driver.BodyScript) {
			p.bodyScript = script
			script.World.Team = p.teamBit()      // the aim finder casts as his team (driver.BodyWorld.FindAim)
			script.Comp.Predicted = p.bot == nil // from main: a player's own client predicts the body; a bot has none
			if p.bot == nil {
				script.World.Has = func(entity uint32) bool { return m.combat.ViewerHas(p, entity) } // runtime.poolNatives
			}
			m.wireScript(script, scriptBody{p: p})
			m.applyHeroOptions(p, script) // before the graphs' Entries run, as the hero's options are set when they read them
			if p.bot != nil && p.bot.dummy {
				script.Comp.Set(dummyBotVar, true)
			}
		},
	}
	if body, ok := m.modeBodyGraph(p); ok {
		cfg.Extra = []int{body}
	}
	m.npcGraphs(p, &cfg)
	if p.bot != nil {
		cfg.CatchUp = driver.ServerCatchUp // no client sends a bot's frames: a late tick runs only the last few
	}
	script, err := driver.New(cfg)
	if err != nil {
		p.bodyScript = nil
		m.warnf("no body statescript for %s: %v", p.Describe(), err)
		return create
	}
	p.modeBody = len(cfg.Extra) > 0
	m.gate(script)
	m.startDowned(p, script)
	m.startMissionCamera(p, script)
	m.giveHeld(script, kept.held)
	if p.hero.NPC {
		// The engine's "spawned" (the lifecycle event the training bots' scripts are told too, botfire.go): the graphs of an NPC's
		// definition begin their spawn from it (after upstream's pull request #79, Xref's `npcSpawn`).
		script.Comp.SendMessage(m.deps.Names.AI().Spawned, nil, p.body)
		setUnitStance(script.Comp)
		m.outlineUnit(script.Comp, p.body)
	}
	if p.acksCreates {
		script.WaitForCreate()
	}
	return script.Created(create)
}

// wireWorld is the share of wireScript that needs no player: the match's world as any made body sees it. A body pet whose
// maker is no player's (the tutorial's guide 0x350B, made by the mode entity's 0xB55 n5) gets it alone (madeHost.WireBody):
// without it her TrackTargets 0956 n14 ran no search (driver.BodyWorld.Search nil), so its list #375 stayed nil and 0B56 n57
// never saw her 0x181F (tu6).
func (m *Match) wireWorld(script *driver.BodyScript) {
	script.World.Belongs = searchWorld{m}.OwnerEntity
	// STUStatescriptStateDisableFriendlyCollisionResolution (friendly.go)
	script.World.Friendly = m.resolveFriendly
	// STUConfigVarIsHeroPlayable on a body's graphs (Echo's Duplicate 0x19EB n127 of the copied hero); the controller's own world
	// answers the hero select's classes (controllergraph.go)
	script.World.Select = heroselect.Playable{CanUse: controllerFacts{m}.CanPlayCopy}
	script.World.Roster = objectHost{m} // STUConfigVarGetHeroGameplayEntityDef / STUConfigVarGetAllPlaytestReadyHeroes on a hero body's, a bot's or a body pet's graphs
	script.World.Deliver, script.World.Hold = m.deliver, m.hold
	script.World.Refresh = m.refreshHold
	script.World.Settings = m.modeSettings()
	script.World.Listeners = m.listeners
	script.World.HiddenFrom = m.hiddenFrom
	script.World.Possessions = matchPossessions{m}
	script.World.DummyBots = matchDummyBots{m}
	script.World.Controllers = m.controlOf
	script.World.Definitions = m.definitionOf
	script.World.HeroNames = m.heroName      // the names the client's builder gives an AI's controller (driver.EntityName)
	script.World.Components = m.componentsOf // STUConfigVarDoesEntityHaveCharacterMoverComponent's component 31
	script.World.Owned = m.ownedOfDefinition
	script.World.Pets = m.petsOf // STUStatescriptActionGetAllPets: 0x1CB's 0x5D1 ends them at a round's change
	script.World.TeamSlots = modeFacts{m}.TeamSlots
	script.World.ParticipantAt = modeFacts{m}.ParticipantAt        // STUConfigVarGetPlayerAtSlot
	script.World.KilledBy = m.combat.KilledBy                      // STUConfigVarGetKiller: component 51 field 50
	script.World.PlayerBodies = modeFacts{m}.PlayerBodies          // STUConfigVarGameParticipantsBodyList in a body's graphs
	script.World.MoveParent = func(entity uint32) (uint32, bool) { // STUConfigVarGetSurfaceEntity: a body's mover parent
		if mv := m.bodyMover(entity); mv != nil {
			return mv.Parent(), true
		}
		return 0, false
	}
	script.World.TagIndex = objectHost{m} // a tag spec read in a body's graphs (STUConfigVarFindEntities, 0C7A): the mode's or the objects' tags
	script.World.Frames, script.World.CarrierFrames = m.scriptFrame, m.carrierFrame
	script.World.RotationOf = objectHost{m}.FacingOf // a map entity's yaw (STUConfigVarGetEntityYaw)
	script.World.Volume = searchWorld{m}.Volume      // a placed entity's area (STUConfigVarIsPointInArea)
	script.World.ObjectTags = objectHost{m}.TagsOf   // the grapple's attach test (driver.BodyWorld.PassesAttachFilter)
	script.World.Objects = m.objectStands            // the standing map objects are valid entities (driver.BodyWorld.EntityValid)
	script.World.Buttons = m.buttonHeld
	script.World.Respawn = m.bodyRespawn // a body graph's Respawn on another's pawn (Mercy's Resurrect 0xCA n20)
	script.World.HeroOf = func(entity uint32) (uint64, bool) {
		if (controllerFacts{m}).playerOf(entity) == nil {
			if hero, ok := m.drivenCopyHero(entity); ok {
				return hero, true
			}
			return m.botControllerHero(entity)
		}
		return controllerFacts{m}.HeroOf(entity), true
	}
	m.holdModeSignals(script)
	m.wireModels(script)
	m.wireObjects(script)
	m.wireMade(script)
	m.wireStatuses(script)
	m.wireDamage(script)
}

// bodyMover is the mover of the body entity: a player's own body's, or a body pet's (which the mover parent asks of
// the entity named, whichever runs the graph); nil for any other entity.
func (m *Match) bodyMover(entity uint32) *mover.Mover {
	if p := m.bodyOwner(entity); p != nil && p.mover != nil {
		return p.mover
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Body && !e.Gone() {
			return e.Mover()
		}
	}
	return nil
}

// wireScript gives a statescript the match's reach: the player's On Fire, whose body an entity is, its game messages to
// every entity with a script (deliver), the health packs, the made entities and the statuses. The reach is the player's (the
// master's, for a body pet: their client runs it); what the kit moves or hides is the body the script runs on (wireKitMoves).
func (m *Match) wireScript(script *driver.BodyScript, b scriptBody) {
	p := b.p
	script.World.Fire = p.fire
	script.World.Respawn = m.queueBodyRespawn
	script.World.Destroy = m.destroyLater // an AI player's body and controller its graphs destroy (destroys.go)
	m.wireWorld(script)
	m.tune(p, script)
	if p.bot != nil {
		script.World.AI.FireTarget = p.botFireTarget
		if p.hero.NPC {
			script.World.Others = m.unitOthers(p)
		}
	}
	script.World.Viewed = func() (uint32, bool) { return p.held.view, p.held.view != 0 }
	m.wirePresses(script)
	m.wireComms(script, p)
	m.wireFilters(script, p)
	m.wireKitMoves(b, script)
	// The engine's message to a hero that eliminated someone (guidname.MessageEliminated): the game modes whose controllers count the kills
	// (Team Deathmatch's 0x0EEA and 0x0EF0, n16) listen for it on the controller, so the engine's copy of it goes to the
	// controller too. HYPOTHESIS: no other
	// controller graph has an entry for it, and the heroes' own graphs have 70 of them; refuted by a recorded controller that
	// counts a kill it was not sent.
	script.Comp.Mirror = func(message uint64) *runtime.Component {
		if message == guidname.MessageEliminated && p.controller != nil {
			return p.controller.Comp
		}
		return nil
	}
}

// pressButtonClass is the press-button state: a request of the entity's AI (role ai.button) to hold a logical button on
// m_onEntity, for one command when m_singlePress is set.
const pressButtonClass = "STUStatescriptStateAIPressButton"

// aiPress is one press-button state that is on: its logical button, and for a single press whether a command carried it.
type aiPress struct {
	button       int
	single, used bool
}

// wirePresses lets a body with no AI of its own take the press-button states, and no other AI class. The Workshop's Press
// Button (0x1380) plays 0x1381 on the player's possessable, which holds the state on its owner for one server frame
// (WaitForServerFrames 1). No engine read it on a player's body, so the action did nothing. The pressed buttons join the
// body's next commands (pressedBits). Only in a match that runs a Workshop script: the one other body graph with the state
// (0x13C3 n146, the Archives' Assassin) stays as it was.
func (m *Match) wirePresses(script *driver.BodyScript) {
	if script.World.AI.Request != nil || m.workshop == nil {
		return
	}
	names := m.deps.Names.AI()
	delete(m.presses, script.Comp.Entity) // a body made again with the same entity starts with no press
	script.World.AI.Classes = func(class string) bool { return class == pressButtonClass }
	script.World.AI.Request = func(s nodes.AIState, on bool) {
		if s.Kind != names.Button {
			return
		}
		entity := s.Entity
		if e, ok := s.Fields[names.ButtonEntity].(expr.Entity); ok && e.ID != 0 {
			entity = e.ID
		}
		if !on {
			delete(m.presses[entity], s.Key)
			return
		}
		if m.presses == nil {
			m.presses = map[uint32]map[[3]int]aiPress{}
		}
		if m.presses[entity] == nil {
			m.presses[entity] = map[[3]int]aiPress{}
		}
		// a request again (a variable its config reads changed) keeps a single press that a command carried spent
		m.presses[entity][s.Key] = aiPress{button: expr.Int(s.Fields[names.ButtonInput]), single: expr.Truthy(s.Fields[names.ButtonSingle]),
			used: m.presses[entity][s.Key].used}
	}
}

// pressedBits are the command button bits of the press-button states on the body, for its next command. A single press
// goes in one command only.
func (m *Match) pressedBits(entity uint32) int {
	bits := 0
	for key, p := range m.presses[entity] {
		if p.single && p.used {
			continue
		}
		// shortcut: a logical button no command bit makes (the move keys, an action byte's) is not pressed; the Workshop's
		// ten buttons all have a bit. Upgrade when a graph presses another one on a player's body.
		if bit, ok := driver.ButtonBit(p.button); ok {
			bits |= bit
		}
		if p.single {
			p.used = true
			m.presses[entity][key] = p
		}
	}
	return bits
}

func (m *Match) stopBodyScript(p *Player) {
	p.modeBody = false
	// Emptied ahead of the script's end: the states that end with it would otherwise send the clients a word for a body that is
	// gone, or one that is about to get a new word.
	p.concealers, p.concealersAll = nil, nil
	if p.bodyScript != nil {
		p.bodyScript.Retire()
		p.bodyScript = nil
	}
	p.burst = nil // OW174_FRAME_BURST's held frames are the old stream's
}

// driverCollision shows the map's collision to the body's statescript, and the match's objects to its sweeps.
type driverCollision struct {
	w *collision.World
	m *Match
}

// RayHit implements driver.Collision on the map's triangles of the category, the shots' for 0 (the casts aim through what a
// body cannot pass).
func (c driverCollision) RayHit(origin, direction [3]float64, length float64, category int, ignore func(normal [3]float64) bool) (driver.Hit, bool) {
	var skip func(collision.TriInfo) bool
	if ignore != nil {
		skip = func(t collision.TriInfo) bool { return ignore(collision.TriangleNormal(t, direction)) }
	}
	if category == 0 {
		category = collision.Shots
	}
	distance, tri, ok := c.w.RayHit(origin, direction, length, category, skip)
	if !ok {
		return driver.Hit{}, false
	}
	return driver.Hit{Distance: distance, A: tri.A, B: tri.B, C: tri.C, Object: tri.Object}, true
}

// DamageAreaEntry implements driver.DamageAreaCollision: the highest point at which the segment enters a damage area the client's
// query counts. Its loop asks each area (an entity with one) for its entry, the area's: the
// least t over the area's shapes (FLT_MAX: none); an area entered gives the point from + (to - from) t, kept when it is higher than
// what the query holds. So within one area the first entry along the segment counts, not the highest shape's.
func (c driverCollision) DamageAreaEntry(from, to [3]float64) ([3]float64, bool) {
	var best [3]float64
	found := false
	for _, v := range c.m.barring {
		t, in := v.Entry(from, to)
		if !in {
			continue
		}
		p := [3]float64{from[0] + (to[0]-from[0])*t, from[1] + (to[1]-from[1])*t, from[2] + (to[2]-from[2])*t}
		if !found || p[1] > best[1] {
			best, found = p, true
		}
	}
	return best, found
}

// BarredHeight implements driver.DamageAreaCollision: the map record's height of the client's query (the float at +0x204
// of the map's 002 asset, graph.Store.BarredHeight); barred.Height when the data gives none.
func (c driverCollision) BarredHeight() float64 { return c.m.barredHeight }

// Sweep implements driver.SweepingCollision: the engine's sweep (contacts.SceneSweepWith, the client's scene sweep that its world
// query runs) against the map's triangles of every category (collision.World.CastEngine, the ones the rays meet) and the shapes of
// the standing map objects where the client has them now, after commit c6a7e5c6 (match/physics.go
// sweep). A query of category 0 (a filter asset without m_category, or none: driver.BodyWorld.castCategory) takes the shots'
// category, the rays' (HYPOTHESIS, gap-probe-filter). The object met is the map object whose shape it was.
func (c driverCollision) Sweep(start, end [3]float64, points [][3]float64, radius float64, category int, touching bool) (driver.SweepHit, bool) {
	if category == 0 {
		category = collision.Shots
	}
	v3 := func(v [3]float64) contacts.V3 { return contacts.V3{float32(v[0]), float32(v[1]), float32(v[2])} }
	shape := make([]contacts.V3, len(points))
	for i, p := range points {
		shape[i] = v3(p)
	}
	from, to := v3(start), v3(end)
	shapes, objects := c.m.sweepObjects(from, to, shape, radius, false)
	hit, ok := contacts.SceneSweepWith(c.w.CastEngine(), shapes, from, to, shape, float32(radius), category,
		contacts.CastOptions{HitTouching: touching})
	if !ok {
		return driver.SweepHit{}, false
	}
	return driver.SweepHit{
		Fraction: float64(hit.Fraction), Object: objects[hit.Shape],
		Point:  [3]float64{float64(hit.Point[0]), float64(hit.Point[1]), float64(hit.Point[2])},
		Normal: [3]float64{float64(hit.Normal[0]), float64(hit.Normal[1]), float64(hit.Normal[2])},
	}, true
}

// CapsuleFree implements driver.CapsuleCollision: the capsule probe's overlap on the map's triangles of the category (the rays'
// engine, CastEngine; 0 = the shots', as Sweep). The standing map objects' shapes are not asked (HYPOTHESIS: the overlap's
// filter decides whether they count; no instance near one was read).
func (c driverCollision) CapsuleFree(a, b [3]float64, radius float64, category int) bool {
	if category == 0 {
		category = collision.Shots
	}
	v3 := func(v [3]float64) contacts.V3 { return contacts.V3{float32(v[0]), float32(v[1]), float32(v[2])} }
	return contacts.CapsuleFree(c.w.CastEngine(), v3(a), v3(b), float32(radius), category)
}

// PushOut implements driver.CapsuleCollision with the engine's push-out on the
// shapes CapsuleFree asks.
func (c driverCollision) PushOut(at, a, b [3]float64, radius float64, category int) ([3]float64, bool) {
	if category == 0 {
		category = collision.Shots
	}
	v3 := func(v [3]float64) contacts.V3 { return contacts.V3{float32(v[0]), float32(v[1]), float32(v[2])} }
	p, ok := contacts.PushOut(c.w.CastEngine(), v3(at), v3(a), v3(b), float32(radius), category)
	return [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}, ok
}

// PlacementScene implements driver.SweptCollision: the placement state's sweeps run on the map's whole collision and the
// standing map objects' shapes (placement.OnWorldWith), after commit 58b6b68a.
func (c driverCollision) PlacementScene() placement.Scene { return c.PlacementSceneAs(0) }

// PlacementSceneAs implements driver.TeamSweptCollision: PlacementScene casting as the category (the aim finder's team).
func (c driverCollision) PlacementSceneAs(category int) placement.Scene {
	objects := func(stepped bool) placement.Objects {
		return func(start, end contacts.V3, points []contacts.V3, radius float64) []*contacts.StaticShape {
			shapes, _ := c.m.sweepObjects(start, end, points, radius, stepped)
			return shapes
		}
	}
	// the finder meets the objects where the client's step poses them (solid.stepShapes), its view hit's depth where the map has them
	scene := placement.OnWorldAs(c.w, objects(false), objects(true), category)
	if c.m == nil { // a body outside a match (HarnessCollision): no map objects to pass
		return scene
	}
	return placement.PassingProps(scene, c.w.WithOverlay(objectLayer{m: c.m, skipProps: true}), c.w.WithOverlay(objectLayer{m: c.m, skipUnscened: true}))
}

// scriptCollision is the collision the body statescript gets: a nil interface while the map loads.
func (m *Match) scriptCollision() driver.Collision {
	if w := m.raysWorld(); w != nil {
		return driverCollision{w, m}
	}
	return nil
}

// bodySlide lets the body's statescript move the player's body through the map as the mover does (a dash); nil while the
// map loads, then the script's rays stop the move.
func (m *Match) bodySlide(mv *mover.Mover) func([3]float64) ([3]float64, bool) {
	if m.collisionWorld() == nil {
		return nil
	}
	var told float64
	return func(d [3]float64) ([3]float64, bool) {
		from := mv.Position
		to, stopped := mv.Slide(d)
		// a statescript move the map held (the parkour froze its player in a Guardian Angel the client flew, live
		// 2026-11-09): what held it, at most every 2 s per body
		if stopped && m.now-told >= 2 {
			told = m.now
			var planes []string
			for _, p := range mv.SlidePlanes {
				kind := "map"
				switch {
				case p.Character:
					kind = "character"
				case p.Dynamic:
					kind = "map object"
				}
				planes = append(planes, fmt.Sprintf("%s normal (%.2f, %.2f, %.2f)", kind, p.Normal[0], p.Normal[1], p.Normal[2]))
			}
			want := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
			got := math.Sqrt((to[0]-from[0])*(to[0]-from[0]) + (to[1]-from[1])*(to[1]-from[1]) + (to[2]-from[2])*(to[2]-from[2]))
			m.logf("a statescript move held: %.3f m of %.3f m from (%.2f, %.2f, %.2f) toward (%.2f, %.2f, %.2f); met %v",
				got, want, from[0], from[1], from[2], d[0], d[1], d[2], planes)
		}
		return to, stopped
	}
}

// bodyCommand runs a new command frame on the script of a body, with the mover that belongs to it: the player's own or the
// driven pet's. A failure turns off that script alone, with a line in the log, and the tick goes on.
//
// The graphs' TrackMovement (0x1C7 n7) reads the body's whole movement after this command's step (Movement; no Tracked).
// LIVE 2026-11-13: every word change
// (walk start 1817, stop 1936/1940, jump 2667, landing 2709, strafes 2716/2756/2760) came on the frame of the step that
// caused it, two frames before the server's word under the older "movement before the previous command's step" read; at
// 2668 and 2710 the client's word stood at the server's 0x801 and 0x1A for 2667 and 2709 (that step's flags, two-step-old
// velocity and keys) before its own update put its after-step word back.
func (m *Match) bodyCommand(p *Player, script *driver.BodyScript, mv *mover.Mover, command commands.Command, datagram int) {
	defer m.scriptFailed(p, script)
	position, velocity, speed, knock := mv.Position, mv.Velocity, mv.SpeedScale(), mv.KnockScale()
	if eventlog.On && (!p.viewLogged || p.viewLast != [2]int{command.Yaw, command.Pitch}) {
		p.viewLogged, p.viewLast = true, [2]int{command.Yaw, command.Pitch}
		eventlog.View(int(command.Frame), command.Yaw, command.Pitch, position)
	}
	if eventlog.On && p.bot == nil {
		p.moveWatch.step(int(command.Frame), mv.Airborne(), mv.ClimbAttached(), velocity)
		if k := mv.KnockedUntil(); k != p.moveWatch.knocked {
			p.moveWatch.knocked = k
			eventlog.OwnKnock(int(command.Frame)) // a push began in this step: the client computes none (mover/knock.go)
		}
	}
	var drawn *[3]float64
	if p.bot == nil && script == p.bodyScript && mv == p.mover {
		at := p.drawnPosition()
		drawn = &at
	}
	m.keepBoosts(p, script)
	pressed := m.pressedBits(script.Comp.Entity) | m.npcAttack(p, script, command)
	if pressed&^command.Buttons != 0 {
		mv.ServerPressed(int(command.Frame)) // the owner's client steps the frame without it
	}
	m.fogHeard(p, command.Buttons|pressed)
	m.noteSkipped(p, script.Run(driver.Command{
		Drawn: drawn, Frame: int(command.Frame), Datagram: datagram, Follows: int(command.Follows), Buttons: command.Buttons | pressed, Action: command.Action, Forward: command.Forward,
		Right: command.Right, View: &driver.View{Yaw: command.Yaw, Pitch: command.Pitch}, Position: &position,
		Velocity: &velocity, SpeedScale: &speed, KnockScale: &knock, Facing: m.facing(mv), Eye: eyeHeightOf(mv), Collision: m.scriptCollision(), Navigation: m.navigation(),
		Slide: m.bodySlide(mv), Movement: bodyMovement(mv), Capsule: mv.CapsuleOffset, CastCapsule: m.bodyCast(mv),
		HeldStatus: mv.PullStatus, HeldLeft: mv.PullFramesLeft, RopeStatus: mv.RopeStatus, FallLeft: m.fallLeft(mv), WallAhead: m.bodyWall(mv),
		EyeOffset: mv.SetEyeOffset, InputPush: mv.SetInputPush, MoverMoves: true,
	}))
	heavyAssaultGun(p, script, command.Buttons)
	if p.scriptCarry != nil && script == p.bodyScript {
		m.applyCarry(p) // a body rebuilt for a fault takes back what the failed one held
	}
	if bodyCommandRan != nil {
		bodyCommandRan(p, script, command)
	}
}

// drawnLag is how many command frames behind its prediction the owner's client draws its own body: its finder's begin (the
// slam's aim) searches from the drawn body (comp59 +0x770, the state at its render clock), not the predicted one. On one PC
// with no network delay its last search before a slam's dive ran from the body 3.2 and 2.9 commands before the press
// (glorp-doom, 2026-10-29 14:08 and 14:25, SLAMPOS: the drawn feet against the server's places of those frames; the server's
// search from there gave the client's points, 23.68..23.58 for its 23.66). After glorp-doom's drawnLag.
// shortcut: over a network the client draws further behind (unmeasured); upgrade with a SLAMPOS run at a ping.
const drawnLag = 3.0

// drawnTrail is the body's places at its last commands, the newest at n-1.
type drawnTrail struct {
	body   uint32
	places [8][3]float64
	n      int
}

// drawnPosition keeps the body's place at this command and returns where its client draws it: drawnLag commands back,
// between the places either side (the oldest kept while the trail is short). A new body starts its trail over.
func (p *Player) drawnPosition() [3]float64 {
	t := &p.drawn
	if t.body != p.body {
		*t = drawnTrail{body: p.body}
	}
	t.places[t.n%len(t.places)] = p.mover.Position
	t.n++
	at := func(back int) [3]float64 { return t.places[(t.n-1-min(back, t.n-1))%len(t.places)] }
	whole, f := math.Modf(drawnLag)
	a, b := at(int(whole)), at(int(whole)+1)
	return [3]float64{a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f, a[2] + (b[2]-a[2])*f}
}

// bodyCommandRan, when set (the replay probe's REPLAY_GRAPH), is told of every command frame a body's statescript ran.
var bodyCommandRan func(p *Player, script *driver.BodyScript, command commands.Command)

// bodyCast is the mover's destination cast of a held MoveTo (mover.CastCapsule); nil while the map loads, then the point is the
// destination.
func (m *Match) bodyCast(mv *mover.Mover) func(from, to [3]float64) ([3]float64, bool) {
	if m.collisionWorld() == nil {
		return nil
	}
	return mv.CastCapsule
}

// bodyWall is the mover's wall test trial (mover.WallProgress); nil while the map loads, then the test writes nothing.
func (m *Match) bodyWall(mv *mover.Mover) func(mover.WallTrial) (float64, bool) {
	if m.collisionWorld() == nil {
		return nil
	}
	return mv.WallProgress
}

// bodyMovement is what the graphs' TrackMovement reads of a body after a command; nil for a body without a mover.
func bodyMovement(mv *mover.Mover) *nodes.Movement {
	if mv == nil {
		return nil
	}
	throttles := mv.Throttles() // right, forward
	m := &nodes.Movement{
		Flags: mv.GraphFlags(), AirTicks: mv.AirTicks, Velocity: mv.Velocity, Forward: throttles[1], Right: throttles[0],
		Ledge: mv.LedgeGrabbing(), Lift: mv.BodyLift(), HasLift: true,
	}
	if block := mv.LedgeBlock(); block != nil {
		m.LedgeStatus = int(block.Status)
	}
	if block := mv.LedgeBlock(); block != nil && mv.LedgeGrabbing() {
		m.LedgeEdge, m.LedgeYaw = block.Edge, block.Yaw
		if len(block.Path) > 0 {
			m.LedgeHeight = max(block.Edge[1]-block.Path[0][1], 0)
		}
	}
	if block := mv.ClimbBlock(); block != nil {
		m.Climb, m.ClimbHung = int(block.Status), true
		m.ClimbNormal, m.ClimbSide = block.Normal, int(block.Side)
		m.ClimbEntry = block.Entry
	}
	if block, hung := mv.Roll(); hung {
		frame, ran := mv.LastFrame()
		m.RollHit, m.RollHitOther = ran && int(block.Frame) == frame, block.Other // compares the frame alone
	}
	return m
}

// scriptFailed turns a body's statescript off after a panic in it; the body is rebuilt at the player's next update
// (restartBodyScript), with what it held (keepBody). A panic in the script of the pet the controls drive ends that pet
// (petFailed). Each is a record of the crash log (noteCrash).
func (m *Match) scriptFailed(p *Player, script *driver.BodyScript) {
	if r := recover(); r != nil {
		failure := recovered(r)
		m.warnf("%s's body statescript failed: %v\n%s", p.name, failure, failure.Stack)
		switch {
		case p.bodyScript == script:
			m.bodyFailed(p, "body", failure)
		case script != nil:
			m.petFailed(p, script, failure)
		}
	}
}

// bodyFailed stops a player's failed body script and has the body made again at the next update.
func (m *Match) bodyFailed(p *Player, kind string, failure any) {
	comp := compOf(p.bodyScript)
	m.keepBody(p)
	m.stopBodyScript(p)
	p.scriptDown = true
	m.noteCrash(kind, p, comp, failure, "body script stopped; the body is made again with what it held")
}

// restartBodyScript rebuilds the body of a player whose statescript stopped on a failure: the same hero, a new body of it where
// the old one stands (switchHero in place), after commit c6a7e5c6 (match/bodyscript.go), and the new
// body takes back what the old one held (bodyCarry: the cooldowns, the charges, the ammunition, the pools; the ultimate's charge
// is kept by switchHero). The client is sent the old body's destroy, which ends its copy of the old script, and the new body's
// create. Without it the player is a pawn with no script and the graphs that read the pawn go wrong.
//
// A body whose script fails again at once is rebuilt in place at most restartsPerWindow times in restartWindow ticks; past
// that what it held is taken for the cause: the player is respawned as a respawn makes him (his spawn point, a fresh body,
// nothing carried), after a back-off that starts at restartWindow ticks and doubles with each fresh respawn that fails again
// within the window (at most maxBackoff). No body is left without its script. A dead body is left to its respawn.
func (m *Match) restartBodyScript(p *Player) {
	if !p.scriptDown || p.gone {
		return
	}
	if !p.hasBody || p.bodyScript != nil || m.combat.IsDead(p) {
		p.scriptDown, p.scriptCarry, p.scriptWait = false, nil, 0
		return
	}
	if !p.spawned && p.bot == nil {
		return // the client has no world yet: its first body comes with the spawn
	}
	if m.tick < p.scriptWait {
		return // the back-off of a body that kept failing
	}
	if p.scriptWait != 0 { // the back-off is over
		p.scriptDown, p.scriptCarry, p.scriptRetry, p.scriptWait = false, nil, nil, 0
		p.scriptFresh++
		p.scriptFreshAt = m.tick
		m.warnf("%s's body statescript kept failing: %s respawns at the spawn point, nothing carried", p.name, p.hero.Name)
		spawn := p.spawn
		m.switchHeroAt(p, p.hero, &spawn)
		return
	}
	recent := p.scriptRetry[:0]
	for _, tick := range p.scriptRetry {
		if m.tick-tick < restartWindow {
			recent = append(recent, tick)
		}
	}
	p.scriptRetry = recent
	if len(recent) >= restartsPerWindow {
		if p.scriptFresh > 0 && m.tick-p.scriptFreshAt >= 4*restartWindow {
			p.scriptFresh = 0 // the last fresh body held a while: the back-off starts over
		}
		backoff := min(restartWindow<<min(p.scriptFresh, 3), maxBackoff)
		p.scriptWait = m.tick + backoff
		m.warnf("%s's body statescript keeps failing: %s respawns fresh in %d ticks", p.name, p.hero.Name, backoff)
		return
	}
	p.scriptDown = false
	p.scriptRetry = append(p.scriptRetry, m.tick)
	m.warnf("%s's body statescript is off: %s again in a new body", p.name, p.hero.Name)
	m.switchHero(p, p.hero)
	if p.scriptCarry != nil {
		p.scriptCarry.until = m.tick + carryTicks
	}
}

// restartsPerWindow and restartWindow bound the rebuilds of a failing body script in place: the server's guard against a script
// that fails at every start, not a rule of the game (3 in 625 ticks, about 10 s); maxBackoff bounds the wait before a fresh
// respawn (about 80 s).
const restartsPerWindow, restartWindow, maxBackoff = 3, 625, 8 * 625

// bodyFrames are this tick's frames of the body's statescript: the full frame, then owner frames.
func (m *Match) bodyFrames(p *Player) {
	if p.bodyScript.Stream != nil {
		p.bodyScript.Stream.NoLandingHold = m.deps.Settings.Body.Get(bodyscript.EnvLandingHold, "") == "0" // a test switch
	}
	frames, err := p.bodyScript.Frames()
	if err != nil {
		m.warnf("%s's body statescript failed: %v", p.name, err)
		m.bodyFailed(p, "frames", err)
		return
	}
	p.out.QueueEntities(m.burst(p, frames))
	if ownerFramesBuilt != nil {
		ownerFramesBuilt(p, p.bodyScript)
	}
}

// burst holds the owner frames back until OW174_FRAME_BURST of them wait, then lets them go together, so that the client takes
// them from one datagram, as it does two commands' frames that came between two ticks (flushBodyFrame): a test of what the frames
// leave it with then. A full frame takes the held ones with it. After glorp-doom's Match.burst.
func (m *Match) burst(p *Player, frames []*world.EntityUpdate) []*world.EntityUpdate {
	n := 0
	if v := m.deps.Settings.Body.Get(bodyscript.EnvFrameBurst, ""); v != "" { // Atoi of "" makes an error, here at every frame
		n, _ = strconv.Atoi(v)
	}
	if n < 2 && len(p.burst) == 0 {
		return frames
	}
	p.burst = append(p.burst, frames...)
	if len(p.burst) < n && !slices.ContainsFunc(frames, func(u *world.EntityUpdate) bool { return u.Resend }) {
		return nil
	}
	out := p.burst
	p.burst = nil
	return out
}

// flushBodyFrame queues the owner frame of the command frame the body's statescript last ran when no tick has sent it yet,
// before the next command runs: the commands run as their datagrams come, the frames go out once a tick, so two commands
// between two ticks sent only the second's state, and a state that lived for the first alone never reached the client. The
// slam's finder (graph 0B27 state 6) begins at the uppercut's end and ends a frame later on a press made then: the client,
// whose own finder places the ring (its #432/#983/#1627 are the owner's), never had it on and showed no ring (glorp-doom,
// 2026-10-29 02:05:21; 02:05:28 and 02:08:35, where a tick fell between the two, showed it). Frames gives nothing for a
// frame already sent (Stream.CMFD). A frame it queues waits for the tick's datagram with the next one (driver.Stream.Join);
// joining when it queued none chained every tick's delta on the last one, already sent, and one loss stalled them all.
func (m *Match) flushBodyFrame(p *Player) {
	if p.out == nil || p.bodyScript == nil || p.bodyScript.Stream == nil || !p.spawned || p.bodyScript.Stream.CMFD() == 0 ||
		p.flushed >= flushesPerTick {
		return
	}
	s := p.bodyScript.Stream
	last := s.Last()
	m.bodyFrames(p)
	if p.bodyScript != nil && p.bodyScript.Stream == s && s.Last() != last {
		s.Join()
		p.flushed++
	}
}

// flushesPerTick bounds the owner frames flushBodyFrame builds for a player between two ticks' frames. A late server drains
// many commands a tick, and a frame built for each of them (BodyScript.Frames: its snapshot, delta and landing window) made
// the tick later still: match 51FA (live 2026-12-03, 12 players) ran 280 of 625 ticks in 10 s, its datagrams took 13 to 21
// ms a tick against 3.5 in a match that kept up, flushBodyFrame 9% of the CPU against 2.3%, and every client's round trip
// jumped by 100 to 200 ms at once. Two commands between ticks, the usual gap, still flush the first; a state that lived only
// for a later one is lost while the server is behind.
const flushesPerTick = 1

// ownerFramesBuilt, when set (the replay probe's REPLAY_GRAPH, s144), is told after every tick's frames of the body a player's
// client owns (its own body, a pet it drives) were built.
var ownerFramesBuilt func(p *Player, script *driver.BodyScript)

// botControllerHero is HeroOf of a training bot's AI controller: the hero its component 75 names (botCharacter).
// drivenCopyHero is the hero of a body pet a player's controls drive, the hero whose body it is a copy of (entities.Entity.Hero,
// madeBodyHero): what STUConfigVarGetEntityHero answers of Echo's Duplicate copy. Her copy's 0x1544 n59 sends 0x11B4 with
// GetEntityHero(owner()) once the copied ultimate is spent (n37 charge full, n38 back to 0), and her 0x19EB n120 adds it to #29050
// only if unique, n118 count(#29050) >= 2 -> n114 the Adaptability criterion 0x7156: two copies of different heroes must answer
// two heroes. Answered asset 0 (a held entity of no player), every copy read the same none and the criterion could never be met
// (live 2026-11-21 round 18b). false: the entity is no such pet.
func (m *Match) drivenCopyHero(entity uint32) (uint64, bool) {
	for _, p := range m.players {
		if e := p.driving; e != nil && e.ID == entity && !e.Gone() && e.Body && e.Hero != 0 {
			return e.Hero, true
		}
	}
	return 0, false
}

// botControllerHero is HeroOf of a training bot's AI controller: the hero its component 75 names (aiCharacter).
func (m *Match) botControllerHero(entity uint32) (uint64, bool) {
	for _, b := range m.bots {
		if b.NoticeEntity != 0 && b.NoticeEntity == entity {
			if _, ok := m.botControllerDefinition(b); ok {
				return b.Hero, true
			}
			return 0, false
		}
	}
	return 0, false
}
