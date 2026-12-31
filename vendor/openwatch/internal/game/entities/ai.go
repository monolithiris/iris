// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"maps"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// fireButton is the logical button the AI controllers' fire control presses on the pawn (ids bots.fire_input -> logical
// button 20, primary fire: match/botai.go fires).
const fireButton = 20

var _ nodes.AIWorld = (*entityWorld)(nil)

// TakesAI implements nodes.AIWorld: a made controller (one that plays a pawn, makeController) runs an AI engine of its own,
// as a training bot's controller does (match/botai.go); no other made entity has one. The AI states' client code only files
// requests with the entity's AI components, so the engine is the server's.
func (w *entityWorld) TakesAI() bool { return w.entity.ai != nil }

// AIState implements nodes.AIWorld.
func (w *entityWorld) AIState(s nodes.AIState, on bool) {
	if w.entity.ai != nil {
		w.entity.ai.Request(s, on)
	}
}

var _ nodes.AspectWorld = (*entityWorld)(nil)

// MovementAspect implements nodes.AspectWorld: a made entity that is no body (a controller) keeps the aspects its graphs hold; a body's
// script keeps its own (driver.BodyWorld).
func (w *entityWorld) MovementAspect(m nodes.MovementAspect, on bool) { w.entity.aspects.File(m, on) }

// aspectsOf are the aspects an entity's graphs hold: its body script's for a body, else its own.
func (e *Entity) aspectsOf() *driver.Aspects {
	if e.script != nil {
		return &e.script.World.Aspects
	}
	return &e.aspects
}

// MovementAspects are the aspect lists a made pawn's walk reads: its controller's, then its own (driver.Leaps).
func (s *Set) MovementAspects(pawn uint32) []*driver.Aspects {
	var out []*driver.Aspects
	if c := s.controllerOf(pawn); c != nil {
		out = append(out, c.aspectsOf())
	}
	if e := s.byID[pawn]; e != nil {
		out = append(out, e.aspectsOf())
	}
	return out
}

// newAI gives a controller entity its AI engine before its graphs start; nil for an entity that plays no pawn.
func (s *Set) newAI(e *Entity) *driver.AIEngine {
	if e.Pawn == 0 || s.cfg.Names == nil {
		return nil
	}
	engine := driver.NewAIEngine(s.cfg.Names.AI())
	engine.MainSlot = true
	engine.SetInertiaBonus(InertiaBonus(e.Record))
	return engine
}

// InertiaBonus is what an AI controller definition's running behaviour adds to its score (STUAIBehaviorComponent
// m_currentScoreInertiaBonus: 0.1 on every one of the data's 51 controllers, the Trooper's 0x1D41 among them); 0 for a
// definition with none.
func InertiaBonus(def graph.Entity) float64 {
	return data.Float(def.ComponentFields[behaviourComponentClass]["m_currentScoreInertiaBonus"])
}

// behaviourComponentClass is the AI controller's behaviour component (index 87): its difficulty profiles and inertia bonus.
const behaviourComponentClass = "STUAIBehaviorComponent"

// FoeHost is a Host that knows the living foes of the querying pawn's team.
type FoeHost interface {
	Foes(entity uint32) []uint32
}

// engage picks the targets of a controller whose engage states are on (driver.AIEngine.Engage, role ai.engage): after telling its
// engine what its pawn perceives (perceive), for each slot they aim in the candidate the slot's selectors and filters rate best
// (selected). It tells the graphs each slot's change with the engine's target message (ids message.ai_target: slot, entity), which
// 0x0191 n45 / 0x0070 n23 write into their target variable. With no selector on every candidate scores alike and the nearest
// is taken. DATA: 0x185D (the Summoner) aims in slots 0 and 1 at once and 0x0CD2 (the Witch) at a foe in 0 and an ally in 1.
func (s *Set) engage(c *Entity) {
	s.perceive(c)
	was, slots := c.targets, c.ai.EngageSlots()
	for slot := range c.targets {
		c.targets[slot] = 0
		if slices.Contains(slots, slot) {
			c.targets[slot] = s.selected(c, TargetSelectors(c.ai, slot))
		}
	}
	main, _ := c.ai.EngageSlot()
	if want := c.targets.in(main); want != c.target {
		c.target = want
		c.comp.Set(driver.AITargetEntity, expr.Entity{ID: want})
	}
	for slot, want := range c.targets {
		if want != was[slot] {
			c.ai.NotifyTargetSlot(c.comp, c.ID, want, slot)
		}
	}
}

// targetSlots are the targets of a controller's fire-control slots, 0 for an empty one. The highest an AI graph names is 4 (0x0C5B n56).
type targetSlots [5]uint32

func (t targetSlots) in(slot int) uint32 {
	if slot < 0 || slot >= len(t) {
		return 0
	}
	return t[slot]
}

// faced is the target a controller's pawn faces: its fire request's aim channel's, else the one it fights with.
func (e *Entity) faced(in driver.AIIntent) uint32 {
	if target := e.targets.in(in.FireChannel); in.Fire && target != 0 {
		return target
	}
	return e.target
}

// suspendPerceptionClass is STUStatescriptStateSuspendAIPerception (m_onEntity is the entity itself in Uprising's 0xD80, 0xD9F, 0xE62, 0xEA4).
const suspendPerceptionClass = "STUStatescriptStateSuspendAIPerception"

// perceptionSuspended reports whether a state on a controller or its pawn suspends its perception. HYPOTHESIS: the state
// (STUStatescriptStateSuspendAIPerception) has no client code (static analysis index: no-impl); the name says the engine takes no new target and sees nothing while it is on.
func (s *Set) perceptionSuspended(c *Entity) bool {
	suspends := func(e *Entity) bool {
		if e == nil || e.comp == nil {
			return false
		}
		for _, in := range e.comp.Instances() {
			for _, state := range in.States() {
				if state.Active && state.Node.Class == suspendPerceptionClass {
					return true
				}
			}
		}
		return false
	}
	return suspends(c) || suspends(s.byID[c.Pawn])
}

// PathStopHost is a Host that drops a made pawn's current walk (STUStatescriptActionStopPathing).
type PathStopHost interface {
	StopPathing(pawn uint32)
}

var _ nodes.AIPathStopper = (*entityWorld)(nil)

// StopPathing implements nodes.AIPathStopper.
func (w *entityWorld) StopPathing() {
	if host, ok := w.set.cfg.Host.(PathStopHost); ok && w.entity.Pawn != 0 {
		host.StopPathing(w.entity.Pawn)
	}
}

// WeaponSoundHost provides the position and tick of a body's last fired volley.
type WeaponSoundHost interface {
	WeaponSound(entity uint32) (expr.Vec3, int, bool)
}

// listen supplies recent weapon reports to the controller's sound listeners.
func (s *Set) listen(c *Entity) {
	foes, known := s.cfg.Host.(FoeHost)
	sounds, tells := s.cfg.Host.(WeaponSoundHost)
	if !known || !tells || !c.ai.Listens() {
		return
	}
	for _, f := range foes.Foes(c.Pawn) {
		// Made volleys resolve after the listeners, using combat's last updated tick.
		if at, tick, ok := sounds.WeaponSound(f); ok && tick >= s.frame-2 {
			c.ai.Hear(float64(c.comp.Now)/1000, f, at)
		}
	}
}

// AICanSee implements runtime.AISeer: whether a controller's pawn sees a target now, its record's +0x90 in the controller's table
// (the client reads the answer from its fire control's per-target records, +0x98, state +0x90 == 1, and holds no code that
// fills them: driver.AIEngine.Perceive). The ambush 0xEB6 n2 waits on it (STUConfigVarAICanSeeTarget): answered false, a
// Nulltrooper stood still in front of a player until it was shot. Before the engine's first perception, the sight ray.
func (w *entityWorld) AICanSee(perceiver, target uint32) (bool, bool) {
	c := w.set.held(perceiver)
	if c == nil || c.Pawn == 0 || c.ai == nil {
		return false, false
	}
	if c.ai.Perceives() {
		return c.ai.Sees(target), true
	}
	p := w.set.byID[c.Pawn]
	if p == nil || expr.NoEntity(target) || w.set.perceptionSuspended(c) {
		return false, true
	}
	if _, ok := w.set.cfg.Host.(MapSightHost); !ok {
		return false, false
	}
	return w.set.seesTarget(p, target), true
}

// pawnMiddle is how far above a pawn's place its sight ray starts: the middle a filler bot's engage aims its sight ray at
// (match zoneHeight), HYPOTHESIS for a made pawn (no eye height of its own).
const pawnMiddle = 1.0

// sightFrom is where a pawn's sight ray starts: pawnMiddle along its up axis (Rotation: +Y, or the normal of the surface it
// stands on). Straight up from a ceiling turret the ray began inside the ceiling and saw no foe.
func sightFrom(p *Entity) expr.Vec3 {
	up := rotationAxis(p.Rotation(), 1)
	return expr.Vec3{X: p.Position.X + up.X*pawnMiddle, Y: p.Position.Y + up.Y*pawnMiddle, Z: p.Position.Z + up.Z*pawnMiddle}
}

// within reports whether a target is within a distance of a pawn.
func (s *Set) within(pawn *Entity, target uint32, d float64) bool {
	at, _, ok := s.cfg.Host.Place(target)
	if !ok {
		return false
	}
	dx, dy, dz := at.X-pawn.Position.X, at.Y-pawn.Position.Y, at.Z-pawn.Position.Z
	return dx*dx+dy*dy+dz*dz <= d*d
}

// nearer reports whether a target is closer to a pawn than a distance (an engage state's m_minRange, as EngageFire tests it).
func (s *Set) nearer(pawn *Entity, target uint32, d float64) bool {
	at, _, ok := s.cfg.Host.Place(target)
	if !ok {
		return false
	}
	dx, dy, dz := at.X-pawn.Position.X, at.Y-pawn.Position.Y, at.Z-pawn.Position.Z
	return dx*dx+dy*dy+dz*dz < d*d
}

// pawnEdges applies the controller's authored fire controls and explicit button presses to its pawn.
func (s *Set) pawnEdges(pawn *Entity) []runtime.Edge {
	var want map[int]bool // made at the first controller: most made entities have none, and nil reads as empty
	var presses map[[3]int]bool
	for _, c := range s.list {
		if c.gone || c.Pawn != pawn.ID || c.ai == nil {
			continue
		}
		if want == nil {
			want, presses = map[int]bool{}, map[[3]int]bool{}
		}
		in := c.ai.Intent()
		if pawn.mover == nil || !pawn.mover.Airborne() || !c.ai.HoldsFireWhileAirborne() {
			if in.Fire && (!in.FireNeedsSight || s.knowsChannelTarget(c, pawn, in.FireChannel)) {
				s.pressWeapon(c, in.Input, want)
			}
			if target := c.faced(in); target != 0 && !in.Held && c.ai.MayAimAt(target) {
				for _, g := range c.ai.Engages() {
					if c.targets.in(g.Slot) == target && !g.Withheld && s.within(pawn, target, g.Within) && !s.nearer(pawn, target, g.MinRange) &&
						s.aimedWithin(pawn, g) {
						s.pressWeapon(c, g.Input, want)
					}
				}
			}
		}
		for _, p := range c.ai.ButtonPresses() {
			if p.Entity != pawn.ID {
				continue
			}
			presses[p.Key] = true
			if !p.Single || !pawn.pressedOnce[p.Key] {
				want[p.Button] = true
			}
		}
	}
	pawn.pressedOnce = presses
	return pawn.buttonEdges(want)
}

// knowsChannelTarget is the face-aim request's test (driver.AIIntent.FireNeedsSight): the controller holds a
// target in the request's aim channel, and its record of that target is seen now.
func (s *Set) knowsChannelTarget(c *Entity, pawn *Entity, channel int) bool {
	target := c.targets.in(channel)
	if target == 0 {
		return false
	}
	if c.ai.Perceives() {
		return c.ai.Sees(target)
	}
	return s.seesTarget(pawn, target)
}

// AimHost is a Host that knows how well a made pawn's aim agrees with the way it wants to aim: the dot product of its aim
// direction with the unit direction toward the point it aims at; false when it cannot tell.
type AimHost interface {
	AimAgreement(pawn uint32) (float64, bool)
}

// aimedWithin reports whether a pawn's aim is within an engage state's angle of the point it aims at: always for a Host that
// cannot tell. INFERRED, the comparison's form: the client keeps the tolerance as a cosine per fire-control record
// , which implies a dot product of the aim with the direction to the aim
// point against it; the code that reads the stored cosine is not found (research A1, A1b: the record family has no reference
// in the).
func (s *Set) aimedWithin(pawn *Entity, g driver.Engagement) bool {
	aims, ok := s.cfg.Host.(AimHost)
	if !ok {
		return true
	}
	dot, known := aims.AimAgreement(pawn.ID)
	return !known || float32(dot) >= g.AimTolerance()
}

func (s *Set) pressWeapon(c *Entity, weapon uint64, want map[int]bool) {
	if button, ok := c.fireButtons[weapon]; ok {
		want[button] = true
	} else if c.fireButtons == nil && weapon == s.cfg.Names.AI().FireInput {
		want[fireButton] = true
	}
}

// buttonEdges are the changes from the buttons held on the entity to those wanted, presses first, each in button order; nil for none.
func (e *Entity) buttonEdges(want map[int]bool) []runtime.Edge {
	var edges []runtime.Edge
	var room [16]int // on the stack: asked for every pawn every tick, of a few buttons (5 KB a tick of a fight, MEASURED 2026-12-28, e2e TestPerfFight at 60 s)
	for _, button := range sortedKeys(room[:0], want) {
		if want[button] && !e.buttons[button] {
			edges = append(edges, runtime.Edge{Button: button, Pressed: true})
		}
	}
	for _, button := range sortedKeys(room[:0], e.buttons) {
		if !want[button] {
			edges = append(edges, runtime.Edge{Button: button})
		}
	}
	maps.DeleteFunc(want, func(_ int, held bool) bool { return !held })
	e.buttons = want
	return edges
}

// sortedKeys appends m's keys to out, an empty list, in order.
func sortedKeys(out []int, m map[int]bool) []int {
	for key := range m {
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

// MapSightHost is a Host that tells whether only the map stands between a point and a target: an enemy's barrier does not hide what is
// behind it from a unit, which fires at the barrier (the 2019 recording: rounds lighting Reinhardt's shield).
type MapSightHost interface {
	SeesPastBarriers(caster uint32, from expr.Vec3, target uint32) bool
}

// seesTarget reports whether a pawn has a clear line of the map to its target (a Host that cannot tell sees it): the selectors take
// only the foes in sight (selected), and a target is not fired at through a wall.
func (s *Set) seesTarget(pawn *Entity, target uint32) bool {
	sight, ok := s.cfg.Host.(MapSightHost)
	return !ok || sight.SeesPastBarriers(pawn.ID, s.eyeOf(pawn), target)
}

// eyeOf is where a pawn's sight ray starts: the eye its controller's definition names (STUAITargetingComponent m_eyeHardPoint,
// set on 9 of the data's 31 AI controllers: 0x0DC0000000000012 on the Trooper's 0x1D41 and seven more, 0x0DC00000000001B3 on
// one) where the host places that hard point on the pawn's model, else sightFrom. INFERRED from the name: the client keeps the
// field (no native read found) and has no perception code of its own.
func (s *Set) eyeOf(pawn *Entity) expr.Vec3 {
	if c := s.controllerOf(pawn.ID); c != nil {
		if eye := data.GUID(c.Record.ComponentFields[fireControlClass][eyeField]); eye != 0 {
			if points, ok := s.cfg.Host.(HardPointHost); ok {
				if at, placed := points.HardPoint(pawn.ID, eye); placed {
					return at
				}
			}
		}
	}
	return sightFrom(pawn)
}

// Eye is where a pawn's sight ray starts (eyeOf); false for an entity the set does not hold.
func (s *Set) Eye(pawn uint32) (expr.Vec3, bool) {
	e := s.Get(pawn)
	if e == nil {
		return expr.Vec3{}, false
	}
	return s.eyeOf(e), true
}

// eyeField is the AI targeting component's eye hard point.
const eyeField = "m_eyeHardPoint"

// ShooterAim is what a made pawn's controller aims it at: the foe its engage state holds (0: none) and the way its latest
// aim-along state points (STUStatescriptStateForceAimDir m_dir, hasAim false: none on, or it gives no vector). false for an entity no
// made controller plays.
func (s *Set) ShooterAim(pawn uint32) (target uint32, aim expr.Vec3, hasAim, controlled bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return 0, expr.Vec3{}, false, false
	}
	in := c.ai.Intent()
	return c.faced(in), in.Aim, in.HasAim, true
}

// MovementIntent is the existing AI engine's request for a made pawn. Its host
// drives the same character mover and navigation as other AI-controlled bodies.
func (s *Set) MovementIntent(pawn uint32) (driver.AIIntent, bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return driver.AIIntent{}, false
	}
	return c.ai.Intent(), true
}

// PathGoals are the path goals of a made pawn's controller (driver.AIEngine.PathGoals); false for a pawn no controller plays.
func (s *Set) PathGoals(pawn uint32) ([]driver.PathEnvelope, float64, bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return nil, 0, false
	}
	envelopes, los := c.ai.PathGoals()
	return envelopes, los, true
}

// SpatialGoals are the spatial registry's path goals of the controller a made pawn plays under.
func (s *Set) SpatialGoals(pawn uint32) []driver.SpatialGoal {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		return c.ai.SpatialGoals()
	}
	return nil
}

// Reservations are the spheres every controller holds in the spatial registry.
func (s *Set) Reservations() []driver.Reservation {
	var out []driver.Reservation
	for _, e := range s.list {
		if e.ai != nil {
			out = append(out, e.ai.Reservations()...)
		}
	}
	return out
}

// MoveMutators are the bends of the controller a made pawn plays under.
func (s *Set) MoveMutators(pawn uint32) driver.MoveMutators {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		return c.ai.MoveMutators()
	}
	return driver.MoveMutators{}
}

// AIOf is the AI engine of a made controller, or of the made controller that plays a pawn, and the pawn it plays; false for
// neither (driver.AINavigation).
func (s *Set) AIOf(entity uint32) (*driver.AIEngine, uint32, bool) {
	if c := s.held(entity); c != nil && c.ai != nil {
		return c.ai, c.Pawn, true
	}
	if c := s.controllerOf(entity); c != nil && c.ai != nil {
		return c.ai, c.Pawn, true
	}
	return nil, 0, false
}

// MovementHeading tells a made pawn's controller the place its walk goes to, placed false for none (driver.AIEngine.Heading).
func (s *Set) MovementHeading(pawn uint32, goal expr.Vec3, placed bool) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		c.ai.Heading(goal, placed)
	}
}

// MovementWayFound tells a made pawn's controller the end of the way found for its walk (driver.AIEngine.WayFound).
func (s *Set) MovementWayFound(pawn uint32, end expr.Vec3) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		c.ai.WayFound(end)
	}
}

// PressedButtons are the logical buttons the press-button states of a made pawn's controllers press on it (driver.ButtonPress).
func (s *Set) PressedButtons(pawn uint32) []int {
	var out []int
	for _, c := range s.list {
		if c.gone || c.Pawn != pawn || c.ai == nil {
			continue
		}
		for _, p := range c.ai.ButtonPresses() {
			if p.Entity == pawn {
				out = append(out, p.Button)
			}
		}
	}
	return out
}

// MovementArrived reports the mover's arrival to the controller. AIEngine keeps
// one event per request and destination, including when the pawn stays there.
func (s *Set) MovementArrived(pawn uint32) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		c.ai.Arrived()
	}
}

// MovementPathFound tells the controller that a way to its pawn's target was found (driver.AIEngine.PathFound).
func (s *Set) MovementPathFound(pawn uint32) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		c.ai.PathFound()
	}
}

// MovementPathFailed tells the controller that no way to its pawn's target was found (driver.AIEngine.Failed).
func (s *Set) MovementPathFailed(pawn uint32) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		c.ai.Failed()
	}
}

// MovementFollowFailed tells the controller that its pawn's walk along a found way gave up (driver.AIEngine.FollowFailed).
func (s *Set) MovementFollowFailed(pawn uint32) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		c.ai.FollowFailed()
	}
}

// ShooterAimRates is how fast a made pawn's controller lets its aim turn (driver.AIEngine.AimRates), radians a second; false
// when no state that is on says, or no made controller plays it.
func (s *Set) ShooterAimRates(pawn uint32) (yaw, pitch float64, ok bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return 0, 0, false
	}
	return c.ai.AimRates(c.target != 0)
}

// AimTurnRates are the rates the latest engage state of a made pawn's controller turns its aim by (driver.AIEngine.AimTurnRates);
// false when none names them, or no made controller plays it.
func (s *Set) AimTurnRates(pawn uint32) (yaw, pitch float32, ok bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return 0, 0, false
	}
	return c.ai.AimTurnRates()
}

// AimLead is a made pawn's lead for a weapon (driver.AIEngine.AimLead).
// Zero weapon selects the latest engage state for the pawn's facing.
func (s *Set) AimLead(pawn uint32, weapon uint64) (driver.AimLead, bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return driver.AimLead{}, false
	}
	return c.ai.AimLead(weapon)
}

// WalkFacingRate is the rate at which a made pawn with nothing else to look at turns toward the way it walks, when its
// controller's default facing record faces the desired velocity (driver.AIEngine.WalkFacingRate); false otherwise.
func (s *Set) WalkFacingRate(pawn uint32) (float32, bool) {
	if e := s.byID[pawn]; e != nil && e.facing.Written() {
		return e.facing.WalkFacingRate() // its own graphs wrote its component's record
	}
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return 0, false
	}
	return c.ai.WalkFacingRate()
}

// FireSlot is the fire-control slot a made controller's engaged target sits in (FireTarget's answer on the server) and the target
// (0: none); false for an entity that is no made controller with a fire control. What the clients must be told: STUConfigVarGetAITarget
// asks them too (Torbjorn's turret's beam, 0x1688 n97).
func (s *Set) FireSlot(controller *Entity) (slot int, target uint32, ok bool) {
	if controller.Pawn == 0 || controller.ai == nil || controller.Record.ComponentFields[fireControlClass] == nil {
		return 0, 0, false
	}
	slot, _ = controller.ai.EngageSlot()
	return slot, controller.target, true
}

// fireControlClass is the AI weapon fire control (component 70) of a controller's definition; its m_initialFireControls lists the
// STUAIWeaponFireControlInfo entries, each with the model hard point its shot leaves from (m_aimHardpoint).
const fireControlClass = stuname.STUAITargetingComponent

// FireButtons maps weapon IDs to logical buttons in the controller definition.
// Eradicator controller 1776 maps weapon 23A to button 29, which D9E reads.
func FireButtons(def graph.Entity) map[uint64]int {
	var buttons map[uint64]int
	for _, item := range data.Lst(def.ComponentFields[fireControlClass][stuname.M_initialFireControls]) {
		info := data.Obj(item)
		weapon := data.GUID(info[stuname.M_weaponID])
		button := info["m_logicalFireButton"]
		if weapon == 0 || button == nil {
			continue
		}
		if buttons == nil {
			buttons = map[uint64]int{}
		}
		buttons[weapon] = data.Int(button)
	}
	return buttons
}

// FireControlPoints are the hard points of the fire-control entries of the made controller that plays a pawn, in the
// definition's order (the client's weapon aim system pairs aim point i with entry i: training-bots.md 15.2 item
// 2); nil for an entity no made controller plays, or whose controller has no fire control. Torbjorn's turret's controller 012B
// lists two: 0x0DC..01 (fire 0x23A, button 20) and 0x0DC..2B (fire 0x250, button 29).
func (s *Set) FireControlPoints(pawn uint32) []uint64 {
	c := s.controllerOf(pawn)
	if c == nil {
		return nil
	}
	return FireControlPoints(c.Record)
}

// FireControlPoints are the hard points of an AI controller definition's fire-control entries, in its order; 0 for an entry
// that names none.
func FireControlPoints(def graph.Entity) []uint64 {
	var points []uint64
	for _, item := range data.Lst(def.ComponentFields[fireControlClass][stuname.M_initialFireControls]) {
		points = append(points, data.GUID(data.Obj(item)[stuname.M_aimHardpoint]))
	}
	return points
}

// FireControlWeapon is the weapon in fire-control entry i on the pawn's
// controller. Zero means no such entry or weapon.
func (s *Set) FireControlWeapon(pawn uint32, i int) uint64 {
	c := s.controllerOf(pawn)
	if c == nil {
		return 0
	}
	entries := data.Lst(c.Record.ComponentFields[fireControlClass][stuname.M_initialFireControls])
	if i < 0 || i >= len(entries) {
		return 0
	}
	return data.GUID(data.Obj(entries[i])["m_weaponID"])
}

// ButtonsHeld are the buttons the pawn's controllers hold pressed on it now, in button order.
func (e *Entity) ButtonsHeld() []int { return slices.Sorted(maps.Keys(e.buttons)) }

// PathScorers are the destination goals beyond a pawn's envelopes that its controller has on (driver.AIEngine.PathScorers).
func (s *Set) PathScorers(pawn uint32) (random []driver.RandomGoal, traveled []driver.TraveledGoal, zones []driver.ZoneGoal) {
	if c := s.controllerOf(pawn); c != nil && c.ai != nil {
		return c.ai.PathScorers()
	}
	return nil, nil, nil
}

// AccuracyCone is the aim cone, in degrees, an accuracy mod gives the fire-control entry whose shot leaves from a hard point; false
// when none does.
func (s *Set) AccuracyCone(pawn uint32, point uint64) (float64, bool) {
	c := s.controllerOf(pawn)
	if c == nil || c.ai == nil {
		return 0, false
	}
	for _, item := range data.Lst(c.Record.ComponentFields[fireControlClass]["m_initialFireControls"]) {
		if entry := data.Obj(item); data.GUID(entry["m_aimHardpoint"]) == point {
			return c.ai.AccuracyCone(data.GUID(entry["m_weaponID"]))
		}
	}
	return 0, false
}

// BodyCollisionHost is a Host whose map collision a made body's graphs cast against: a TrackRay of an AI's body (0xD7E n41), which
// no command gives one. Nil while the map loads.
type BodyCollisionHost interface {
	BodyCollision() driver.Collision
}
