// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// InstanceContext is the evaluation context of one instance: variable reads register the watcher (a state) when one
// is set.
type InstanceContext struct {
	inst    *Instance
	watcher *State
	// nulls are the classes Native warned of as having no answer: the warning's key is the same at every read (the class
	// and the instance's graph), so a polled read asks again without building a Warner and a key for a line given once
	nulls []string
}

var _ expr.Context = (*InstanceContext)(nil)

func (c *InstanceContext) read(v *Var) expr.Value {
	if v == nil {
		return nil
	}
	if c.watcher != nil {
		c.watcher.Watch(v)
	}
	c.inst.Comp.noteRead(v)
	if len(v.Links) > 0 {
		v.noteLinkRead()
	}
	return v.Value()
}

func (c *InstanceContext) Var(scope, id int) expr.Value {
	v := c.inst.FindVar(scope, id, c.watcher != nil)
	value := c.read(v)
	c.record(recheckRead{kind: readVar, v: v, scope: scope, id: id, value: value})
	return value
}

func (c *InstanceContext) ProxyVar(levels, scope, id int) expr.Value {
	var v *Var
	inst := c.inst
	for k := 0; k < levels && inst != nil; k++ {
		if inst.Parent != nil {
			inst = inst.Parent
		} else {
			inst = inst.Above
		}
	}
	if inst != nil {
		v = inst.FindVar(scope, id, c.watcher != nil)
	}
	value := c.read(v)
	c.recordMore(recheckRead{kind: readProxyVar, v: v, scope: scope, id: id, value: value}, recheckMore{levels: levels})
	return value
}

// PlacedWorld is the world of a map's placed objects (package mapobjs): the graphs of the map's own objects run there.
type PlacedWorld interface {
	PlacedObjects()
}

// ProxyEntity is parentEntityN. It answers the own entity, except where the instance levels up the chain ProxyVar walks (a
// sub-script's parent, else the instance whose per-target state made this one) runs on a map's placed object (PlacedWorld):
// then it is that object's entity. The spawn-room table button 0x23B0 runs its press check on each player near it (n6 by proxy,
// the child on the player's component) and sends the press to parentEntity1 (n9 -> n10, an entry of the button's own section);
// answered as the own entity, the press went to the player and the button never took it. The only other graphs that read
// parentEntityN are 14 Workshop action graphs (Create Effect 0x1CE8, Create HUD Text 0x1D8A, Start DoT 0x1D46 among them), whose
// hosts are the players' and the mode entity's components, not a placed object's, so they keep the own entity; no hero or mode
// graph reads it. A chain shorter than levels keeps the own entity too.
func (c *InstanceContext) ProxyEntity(levels int) expr.Value {
	c.unrecorded()
	own := expr.Entity{ID: c.inst.Comp.Entity}
	inst := c.inst
	for k := 0; k < levels; k++ {
		up := inst.Parent
		if up == nil {
			up = inst.Above
		}
		if up == nil {
			return own
		}
		inst = up
	}
	if _, placed := inst.Comp.World.(PlacedWorld); !placed {
		return own
	}
	if inst.For != 0 {
		return expr.Entity{ID: inst.For}
	}
	return expr.Entity{ID: inst.Comp.Entity}
}

func (c *InstanceContext) Param(id int) expr.Value {
	value := c.param(id)
	c.record(recheckRead{kind: readParam, id: id, value: value})
	return value
}

func (c *InstanceContext) param(id int) expr.Value {
	for _, provider := range slices.Backward(c.inst.Params) {
		if v, ok := provider.get(id); ok {
			return v
		}
	}
	return nil
}

// Owner is STUConfigVarGetOwner (SsOperandInstanceHostEntity): the entity that hosts the graph's
// instance, whatever it is. A pet's graph gets the pet and not its master: the mech's last ModifyHealth, on GetOwner,
// hurts the mech.
func (c *InstanceContext) Owner() expr.Value {
	value := c.owner()
	c.record(recheckRead{kind: readOwner, value: value})
	return value
}

func (c *InstanceContext) owner() expr.Value {
	if c.inst.For != 0 {
		return expr.Entity{ID: c.inst.For}
	}
	return c.inst.Comp.ownerValue()
}

// ownedContext is an instance's context in which GetOwner is the instance's owner (Instance.Owner, its variable 0x1B), where
// InstanceContext.Owner gives the entity that hosts it: the two differ for an aura, whose owner is its applier (ApplyAura).
type ownedContext struct{ *InstanceContext }

func (c ownedContext) Owner() expr.Value { return expr.Entity{ID: c.inst.Owner} }

// EvaluateOwned is the value of a config var read, for an aura's instance, with GetOwner as its owner (0x1B): its applier;
// any other instance reads it as Evaluate does. Only a field the server alone reads takes it: a combat
// modifier's credit (m_instigatorEntity, combat.ModsOf), which the client never evaluates (guidname.MessageDamageAmplified).
// Orisa's Supercharger aura (0x0D01 n7: PrimaryPossessed(PetMaster(GetOwner))) names her that way only when GetOwner is
// the Supercharger that applied it (0x0D00 n8); read on the boosted ally it names nobody (an ally's body has no pet
// master), and Overclocked (0xCF5 n43, n44 her damage amplified statistic) never hears of the damage it added. INFERRED:
// from the data, no recording of the C++ server's reading.
func (i *Instance) EvaluateOwned(cfg any) expr.Value {
	ctx := i.Context(nil)
	if i.Aura == 0 || i.Owner == 0 || i.Owner == i.Comp.Entity {
		return i.Evaluate(cfg, nil)
	}
	i.auditRead(cfg, false)
	return expr.Evaluate(cfg, ownedContext{ctx})
}

// EntityValid reports whether an entity is valid. Where the world counts its entity set (SetVersioned) the asking state
// is told of its changes. The client polls no more than that: it has a watch on the world's global variable 0. So the
// state is not Polled, which matters because the driver captures polled switches differently (driver/policy.go,
// PolledSwitch).
func (c *InstanceContext) EntityValid(entity uint32) bool {
	valid := c.entityValid(entity)
	c.record(recheckRead{kind: readValid, entity: entity, known: valid})
	return valid
}

func (c *InstanceContext) entityValid(entity uint32) bool {
	comp := c.inst.Comp
	if c.watcher != nil {
		comp.watchSet(c.watcher)
	}
	return entity == comp.Entity || comp.World.EntityValid(entity)
}

func (c *InstanceContext) Member(entity uint32, id int) expr.Value {
	value := c.asked(func() expr.Value { return c.member(entity, id) })
	c.record(recheckRead{kind: readMember, entity: entity, id: id, value: value})
	return value
}

func (c *InstanceContext) member(entity uint32, id int) expr.Value {
	comp := c.inst.Comp
	if entity == comp.Entity {
		return c.read(comp.EntityVar(id, c.watcher != nil))
	}
	// Another entity's live variable has no watch here, so the state re-checks every update: an aura's switch on its
	// source's variable follows it.
	if live, ok := comp.World.(LiveVars); ok && c.watcher != nil && live.EntityVarLive(entity) {
		c.watcher.pollRead()
	}
	if w, ok := comp.World.(interface{ PollsEntityVars() bool }); ok && w.PollsEntityVars() {
		c.poll("member") // another entity's variable is no variable of this component: it is read again every update
	}
	v := comp.World.EntityVar(entity, id)
	if nativeCensus && v == nil {
		// OW174_NATIVECENSUS=on: another entity's variable the world leaves null, once per asker, entity and variable (ov1:
		// the worlds that answer only some kinds of entity)
		c.Warn().Once(fmt.Sprintf("membercensus/%X/%X/%d", comp.Entity, entity, id), "member census: entity %X (graph %s) reads var %d of %X -> null (valid %t, ruleset %v)",
			comp.Entity, c.graphName(), id, entity, comp.World.EntityValid(entity), comp.World.Ruleset(id))
	}
	return v
}

func (c *InstanceContext) graphName() string {
	if c.inst.Graph == nil {
		return "?"
	}
	return fmt.Sprintf("%04X", c.inst.Graph.Index)
}

// Position is an entity's place. An entity's place is no variable, so the state that reads it re-checks every update: the
// client's getter calls with the asking state first, which puts it
// on the instance's poll list. No native is recorded: the place is the world's, as a member read's.
func (c *InstanceContext) Position(entity uint32) expr.Vec3 {
	c.unrecorded()
	if c.watcher != nil && !c.watcher.Polled {
		c.watcher.Polled = true
		c.watcher.Ticks()
	}
	return c.inst.Comp.World.Position(entity)
}

func (c *InstanceContext) Ruleset(key int) expr.Value {
	value := c.asked(func() expr.Value { return c.ruleset(key) })
	c.record(recheckRead{kind: readRuleset, id: key, value: value})
	return value
}

func (c *InstanceContext) ruleset(key int) expr.Value {
	if found := c.Var(expr.EntityScope, key); found != nil {
		return found
	}
	if value := c.inst.Comp.World.Ruleset(key); value != nil {
		return value
	}
	return 0
}

// EntityRuleset is the ruleset of entity for key: the own one for the own entity; another entity's is the ruleset of its
// hero when the world knows it (HeroOf) and answers rulesets by hero (BaseWorld.RulesetFor), else the own one (an entity
// without a hero, as the settings entity, answers the mode's).
func (c *InstanceContext) EntityRuleset(entity uint32, key int) expr.Value {
	value := c.asked(func() expr.Value { return c.entityRuleset(entity, key) })
	c.record(recheckRead{kind: readEntityRuleset, entity: entity, id: key, value: value})
	return value
}

func (c *InstanceContext) entityRuleset(entity uint32, key int) expr.Value {
	comp := c.inst.Comp
	if entity == comp.Entity {
		return c.Ruleset(key)
	}
	heroes, knows := comp.World.(interface{ HeroOf(uint32) uint64 })
	rules, byHero := comp.World.(interface {
		RulesetFor(key int, hero uint64) expr.Value
	})
	if !knows || !byHero {
		return c.Ruleset(key)
	}
	if value := rules.RulesetFor(key, heroes.HeroOf(entity)); value != nil {
		return value
	}
	return 0
}

func (c *InstanceContext) WouldStackToTop(ref *expr.VarRef, p expr.Priority) bool {
	if ref == nil {
		return false
	}
	would := c.wouldStackToTop(*ref, p)
	c.recordMore(recheckRead{kind: readWouldStack, scope: ref.Scope, id: ref.ID, known: would}, recheckMore{priority: p})
	return would
}

func (c *InstanceContext) wouldStackToTop(ref expr.VarRef, p expr.Priority) bool {
	target := c.inst.FindVar(ref.Scope, ref.ID, true)
	if c.watcher != nil {
		c.watcher.Watch(target)
	}
	return WouldStackToTop(target, p, nil)
}

// Native is a config var the world answers: it is no variable, so a state that reads it re-checks every update (the
// client's poll list).
func (c *InstanceContext) Native(cfg expr.Config) expr.Value {
	value := c.asked(func() expr.Value { return c.native(cfg) })
	c.record(recheckRead{kind: readNative, cfg: cfg, value: value})
	return value
}

func (c *InstanceContext) native(cfg expr.Config) expr.Value {
	class, _ := cfg["$"].(string)
	c.poll(c.nativeKey(class, cfg))
	c.inst.answeredNone = false
	c.inst.answeredDefault = false
	v := c.inst.Comp.World.Native(cfg, c.inst)
	if sink := Census; sink != nil {
		c.inst.censusAsked(sink, class, !c.inst.answeredDefault && (v != nil || c.inst.answeredNone))
	}
	if nativeCensus && (c.inst.answeredDefault || v == nil && !c.inst.answeredNone) {
		// OW174_NATIVECENSUS=on: every question a graph asks that the world answers null or by the class default, once per
		// entity, graph and class, so that the unanswered facts of made entities can be listed (tt13)
		// nl3: "of" names the entity m_entity evaluates to (unset = the asker by the client's default, none = a null entity)
		of := "unset"
		if f, set := cfg["m_entity"]; set && f != nil {
			of = "none"
			if e, ok := expr.Evaluate(f, c).(expr.Entity); ok {
				of = fmt.Sprintf("%X", e.ID)
			}
		}
		c.Warn().Once(fmt.Sprintf("census%s/%X/%s", class, c.inst.Comp.Entity, of), "native census: entity %X reads %s of %s -> %v (default %t)", c.inst.Comp.Entity, class, of, v, c.inst.answeredDefault)
	}
	if v == nil && !c.inst.answeredNone && c.inst.Graph != nil && !slices.Contains(c.nulls, class) {
		// the world had no answer: say which graph (and state) asked, once a graph, so that a gate that is shut for want of
		// a world fact can be found from the log
		c.Warn().Once("nullnative"+class, "a graph reads %s: the server has no answer (null)", class)
		c.nulls = append(c.nulls, class)
	}
	return v
}

// AnswerNone is what a world returns for a config var it answers with no value: the stock evaluator succeeds and writes
// none (an unset value), which differs from a class the server has no answer for, so Native does not report it. Nil
// instances (a world asked with no instance) take it as plain nil.
func (i *Instance) AnswerNone() expr.Value {
	if i != nil {
		i.answeredNone = true
	}
	return nil
}

// AnsweredNone reports whether the last config var the instance asked was answered with no value (AnswerNone).
func (i *Instance) AnsweredNone() bool { return i != nil && i.answeredNone }

// PollClass puts the state that reads a class the world answers without Native (whether an entity exists) on the poll list.
// Only a world that asks for it (its entities come and go: a controller's pawn) polls them; the hero bodies' did not and their
// states keep the evaluation they were recorded with.
func (c *InstanceContext) PollClass(class string) {
	c.recordMore(recheckRead{kind: readPoll}, recheckMore{class: class})
	if w, ok := c.inst.Comp.World.(interface{ PollsEntityValidity() bool }); ok && w.PollsEntityValidity() {
		c.poll(class)
	}
}

// HeldSuffix marks a native recorded for a state (State.Natives) whose question was about an entity the owner's client holds
// (OwnerHolds): the client's evaluator answers it from that entity as the server does (heldNatives), so the state may be sent.
const HeldSuffix = "@held"

// heldNatives are the entity-reading natives whose client evaluators answer from the asked entity alone, with the entity field
// each names. CODE: STUConfigVarGetEntityExists is true when the id is not the null id, its low 29 bits are not all set and the world
// lookup (vt+0x168) finds it; STUConfigVarGetProjectileOwner looks the entity up the same way and reads its owner (the
// component 50 owner a shot record names); STUConfigVarGetEntityCombinedHealth sums the entity's health lists, which the
// clients get for every entity with health; STUConfigVarGetEntityController (expr.ControllerClass) looks the entity up
// (vt+0x168, not found: no answer), reads its component 43 and gives that
// component's controller, the entity's own component alone; STUConfigVarGetEntityCombinedMaxHealth writes 0 and
// succeeds for the null id or an id whose low 29 bits are all set, looks the entity up
// (vt+0x168, not found: no answer) and gives its health component's maximum (vt+0x50). Withheld, Tracer's Recall switch
// 0x1A n11 (state 8, !#62e && STUConfigVarGetEntityCombinedMaxHealth > 0) stayed off on the client, which then never began the keeper (state 4) at the
// rewind's end: one rollback per Recall (live probe 2026-11-13). HYPOTHESIS (inferred, not read): an entity the owner's
// client holds carries the same owner, health and controller there as here (the possession hand-over reaches that client).
// expr.HasHardPointClass looks the entity up the same way (not found: false) and reads its model's
// hard points (component 4): Torbjörn's holstered-weapon switch 0x168C n62 (state 32) asks it of his body; withheld, his
// client ended it one frame after each swap (live key key-0006-901, 2026-11-14).
//
// held is the class with HeldSuffix; both are "" for a class of none of them. A switch and constant names, not a map and a
// concatenation: every native and fact a polled state asks goes through it at every update.
func heldNatives(class string) (field, held string) {
	switch class {
	case "STUConfigVarGetEntityExists":
		return "m_entity", "STUConfigVarGetEntityExists" + HeldSuffix
	case "STUConfigVarGetEntityCombinedHealth":
		return "m_entity", "STUConfigVarGetEntityCombinedHealth" + HeldSuffix
	case "STUConfigVarGetProjectileOwner":
		return "m_projectileID", "STUConfigVarGetProjectileOwner" + HeldSuffix
	case "STUConfigVarGetEntityCombinedMaxHealth":
		return "m_entity", "STUConfigVarGetEntityCombinedMaxHealth" + HeldSuffix
	case expr.ControllerClass:
		return "m_controlledEntity", expr.ControllerClass + HeldSuffix
	case "STUConfigVarGetEntityHealth":
		return "m_entity", "STUConfigVarGetEntityHealth" + HeldSuffix
	case "STUConfigVarGetEntityMaxHealth":
		return "m_entity", "STUConfigVarGetEntityMaxHealth" + HeldSuffix
	case "STUConfigVarGetEntityCurrentRestorableHealth":
		return "m_entity", "STUConfigVarGetEntityCurrentRestorableHealth" + HeldSuffix
	case "STUConfigVarGetEntityMaxRestorableHealth":
		return "m_entity", "STUConfigVarGetEntityMaxRestorableHealth" + HeldSuffix
	case "STUConfigVarGetEntityCombinedRestorableHealth":
		return "m_entity", "STUConfigVarGetEntityCombinedRestorableHealth" + HeldSuffix
	case "STUConfigVarGetEntityCombinedMaxRestorableHealth":
		return "m_entity", "STUConfigVarGetEntityCombinedMaxRestorableHealth" + HeldSuffix
	case expr.HasHardPointClass:
		return "m_entity", expr.HasHardPointClass + HeldSuffix
	}
	return "", ""
}

// poolNatives are the health component's getters (driver.poolGetters): each evaluator looks the entity up in the client's
// world and reads its component 51 (: vt+0x168, the type, the slot +0x70;
// +0x40; their siblings), and the server sends every client that has a body its component 51 whenever a pool changes
// (combat.sendHealth). So they answer as the server does of any entity the owner's client has (OwnerHas), not only of one it
// holds; a per-list getter that names an identifier (m_healthPoolFamily) is left out: the client's slot drops it, the
// server's answer reads the named parts (driver.poolIdentifier). A switch, as heldNatives.
func poolNatives(class string) bool {
	switch class {
	case "STUConfigVarGetEntityCombinedHealth", "STUConfigVarGetEntityCombinedMaxHealth", "STUConfigVarGetEntityHealth", "STUConfigVarGetEntityMaxHealth",
		"STUConfigVarGetEntityCurrentRestorableHealth", "STUConfigVarGetEntityMaxRestorableHealth", "STUConfigVarGetEntityCombinedRestorableHealth", "STUConfigVarGetEntityCombinedMaxRestorableHealth":
		return true
	}
	return false
}

// OwnerHaver is a world that knows which entities its body's own client has, with the health component the server sends.
type OwnerHaver interface {
	OwnerHas(entity uint32) bool
}

// OwnerHolder is a world that knows which entities its body's own client holds (the body, its made entities).
type OwnerHolder interface {
	OwnerHolds(entity uint32) bool
}

// nativeKey is the name a native is recorded under for the asking state: HeldSuffix when it asks one of heldNatives about an
// entity the owner's client holds, or about no entity.
func (c *InstanceContext) nativeKey(class string, cfg expr.Config) string {
	field, _ := heldNatives(class)
	if field == "" || c.watcher == nil {
		return class
	}
	entity := c.inst.Comp.Entity
	if f, set := cfg[field]; set && f != nil {
		e, isEntity := expr.Evaluate(f, c).(expr.Entity)
		if !isEntity {
			entity = 0
		} else {
			entity = e.ID
		}
	}
	return c.entityKey(class, entity, cfg)
}

// entityKey is the name a native of heldNatives asked about entity is recorded under (nativeKey, Fact): a pool getter about
// an entity the owner's client has is trusted (poolNatives) unless it names an identifier; the rest as heldKey.
func (c *InstanceContext) entityKey(class string, entity uint32, cfg expr.Config) string {
	if poolNatives(class) && c.watcher != nil {
		if namesIdentifier(cfg) {
			return class // the server reads the named parts, the client the whole list
		}
		if haver, ok := c.inst.Comp.World.(OwnerHaver); ok && !expr.NoEntity(entity) && haver.OwnerHas(entity) {
			_, held := heldNatives(class)
			return held
		}
	}
	return c.heldKey(class, entity)
}

// namesIdentifier reports whether a pool getter names an identifier (a non-null m_healthPoolFamily).
func namesIdentifier(cfg expr.Config) bool {
	o := data.Obj(cfg["m_healthPoolFamily"])
	return o != nil && data.GUID(o["m_identifier"]) != 0
}

// heldKey is the name a native of heldNatives asked about entity is recorded under: HeldSuffix when the owner's client holds
// the entity (OwnerHolds), or when it is no entity: the client's lookup fails and the answer is fixed, the null id for
// STUConfigVarGetProjectileOwner, 0 for STUConfigVarGetEntityCombinedHealth and STUConfigVarGetEntityCombinedMaxHealth
// and false for STUConfigVarGetEntityExists, which the server answers the same (the invalid id, NoPools,
// ValidEntity). HYPOTHESIS: a field the server
// evaluates to no entity is no entity on the client too (an unset variable reads the null id there).
func (c *InstanceContext) heldKey(class string, entity uint32) string {
	_, held := heldNatives(class)
	if held == "" || c.watcher == nil {
		return class
	}
	holder, ok := c.inst.Comp.World.(OwnerHolder)
	if !ok {
		return class
	}
	if !expr.NoEntity(entity) && !holder.OwnerHolds(entity) {
		return class
	}
	return held
}

// poll puts the state that reads a config var the world answers on the poll list.
func (c *InstanceContext) poll(class string) {
	if w := c.watcher; w != nil {
		// Natives only grow, so the classes put last are still there: a polled state asks the same few at nearly every update.
		// "" is lastNatives' zero value, not a class put, so it is looked up each time.
		if class == "" || !slices.Contains(w.lastNatives[:], class) {
			if !w.Natives[class] { // a lookup: it is nearly always there already, and a write costs more
				if w.Natives == nil {
					w.Natives = map[string]bool{}
				}
				w.Natives[class] = true
			}
			w.lastNatives[w.nextNative%uint8(len(w.lastNatives))] = class
			w.nextNative++
		}
		w.pollRead()
	}
}

// AISeer is a world that knows what its AI controllers see.
type AISeer interface {
	AICanSee(perceiver, target uint32) (seen, known bool)
}

// AICanSee implements expr.AISightAsker through the world; the reading state is polled, as sight changes with no variable.
func (c *InstanceContext) AICanSee(perceiver, target uint32) (bool, bool) {
	c.unrecorded()
	world, ok := c.inst.Comp.World.(AISeer)
	if !ok {
		return false, false
	}
	c.poll(expr.AIRecordEngagedClass)
	return world.AICanSee(perceiver, target)
}

var _ expr.Asker = (*InstanceContext)(nil)
var _ expr.ControllerAsker = (*InstanceContext)(nil)
var _ expr.AISightAsker = (*InstanceContext)(nil)

// Asks implements expr.Asker: the world answers the asked classes when it is an Asked one that does.
func (c *InstanceContext) Asks() bool {
	a, ok := c.inst.Comp.World.(Asked)
	return ok && a.Asks()
}

// Setting implements expr.Asker: the entity's own variable of the key, else the world's setting (nil: none).
func (c *InstanceContext) Setting(key int) expr.Value {
	value := c.asked(func() expr.Value { return c.setting(key) })
	c.record(recheckRead{kind: readSetting, id: key, value: value})
	return value
}

func (c *InstanceContext) setting(key int) expr.Value {
	if found := c.Var(expr.EntityScope, key); found != nil {
		return found
	}
	if a, ok := c.inst.Comp.World.(Asked); ok {
		return a.Setting(key)
	}
	return nil
}

// GameMode implements expr.Asker.
func (c *InstanceContext) GameMode() uint64 {
	mode := c.gameMode()
	c.recordMore(recheckRead{kind: readGameMode}, recheckMore{n: mode})
	return mode
}

func (c *InstanceContext) gameMode() uint64 {
	if a, ok := c.inst.Comp.World.(Asked); ok {
		return a.GameMode()
	}
	return 0
}

// Fact implements expr.Asker: a fact of the world is no variable, so the state that reads it re-checks every update, as
// one that reads a Native.
func (c *InstanceContext) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	value, known := c.askedFact(class, entity, cfg)
	c.recordMore(recheckRead{kind: readFact, entity: entity, cfg: cfg, value: value, known: known}, recheckMore{class: class})
	return value, known
}

func (c *InstanceContext) fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	a, ok := c.inst.Comp.World.(Asked)
	if !ok {
		return nil, false
	}
	v, known := a.Fact(class, entity, cfg, c.inst)
	key := c.entityKey(class, entity, cfg)
	if class == expr.FilterClass && known && c.watcher != nil && filterNoCondition(cfg) && c.ownerKnows(entity) {
		key = expr.FilterClass + HeldSuffix
	}
	c.poll(key)
	if sink := Census; sink != nil && known { // one the world leaves unknown goes on to Native, which tells the census
		c.inst.censusAsked(sink, class, true)
	}
	if nativeCensus && !known {
		// OW174_NATIVECENSUS=on: an asked class the world leaves unanswered goes on to Native; log it as a fact, once per
		// entity, class and asked entity (nl1)
		c.Warn().Once(fmt.Sprintf("factcensus%s/%X/%X", class, c.inst.Comp.Entity, entity), "fact census: entity %X asks %s of %X -> unanswered", c.inst.Comp.Entity, class, entity)
	}
	return v, known
}

func filterNoCondition(cfg expr.Config) bool {
	f := data.Obj(cfg["m_filter"])
	return f == nil || f["m_condition"] == nil
}

func (c *InstanceContext) ownerKnows(entity uint32) bool {
	if expr.NoEntity(entity) {
		return true
	}
	if holder, ok := c.inst.Comp.World.(OwnerHolder); ok && holder.OwnerHolds(entity) {
		return true
	}
	if haver, ok := c.inst.Comp.World.(OwnerHaver); ok && haver.OwnerHas(entity) {
		return true
	}
	return false
}

// HasTag reports whether an entity carries a target tag (STUConfigVarDoesEntityHaveTag); false where the world does not know the entity.
func (c *InstanceContext) HasTag(entity uint32, tag uint64) bool {
	c.unrecorded()
	if dir, ok := c.inst.Comp.World.(Directory); ok {
		if tags, known := dir.TagsOf(entity); known {
			return tags[tag]
		}
	}
	if w, ok := c.inst.Comp.World.(interface {
		CarriesTag(entity uint32, tag uint64) (has, known bool)
	}); ok { // a body's world knows the target tags of the entities the match gives it as filter facts
		if has, known := w.CarriesTag(entity, tag); known {
			return has
		}
	}
	return false
}

// FirstTagged answers STUConfigVarFindEntity: of the entities that pass the three tag lists (TaggedBy) the one with the
// lowest id, 0 for none. It is false for a world that knows no entities by their tags.
func (c *InstanceContext) FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool) {
	c.unrecorded()
	dir, ok := c.inst.Comp.World.(Directory)
	if !ok {
		if finder, isFinder := c.inst.Comp.World.(TagFinder); isFinder {
			return finder.FirstTagged(anyOf, allOf, noneOf)
		}
		return 0, false
	}
	if found := TaggedBy(dir, anyOf, allOf, noneOf); len(found) > 0 {
		return found[0], true
	}
	return 0, true
}

// LooksUpTags reports whether the world looks an entity up by its tags without listing them (TagFinder that can look).
func (c *InstanceContext) LooksUpTags() bool {
	finder, ok := c.inst.Comp.World.(TagFinder)
	if !ok {
		return false
	}
	_, can := finder.FirstTagged(nil, nil, nil)
	return can
}

// InstanceNumber is the instance's id, the number its state handles carry (STUConfigVarGetStatescriptInstanceID, expr.InstanceNumberClass).
func (c *InstanceContext) InstanceNumber() (int, bool) { return c.inst.ID, true }

// KnowsEntities reports whether the world knows its entities by tag (runtime.Directory).
func (c *InstanceContext) KnowsEntities() bool {
	_, ok := c.inst.Comp.World.(Directory)
	return ok
}

var _ expr.ButtonAsker = (*InstanceContext)(nil)
var _ expr.InstanceNumbered = (*InstanceContext)(nil)

// abilityClass is the class of the states STUConfigVarGetAbilityValue walks.
const abilityClass = "STUStatescriptStateAbility"

// AbilityValue implements expr.AbilityAsker for the instance's own entity: the active Ability state whose hold button
// (m_holdButton) or start button (m_startButton) is the button, its field evaluated in its own instance as a float (0 for no value,
// ). HYPOTHESIS: the client's list holds the active states only; with more than one match the first of the client's
// list is not known, so the answer is unknown. Another entity's statescript: unknown.
func (c *InstanceContext) AbilityValue(entity uint32, button int, field string) (expr.Value, bool, bool) {
	c.unrecorded()
	comp := c.inst.Comp
	if entity != comp.Entity {
		return nil, false, false
	}
	c.poll(expr.AbilityVarClass)
	var found *State
	for _, s := range comp.StatesOf(abilityClass) {
		if !s.Active {
			continue
		}
		matches := false
		for _, name := range [2]string{"m_holdButton", "m_startButton"} {
			if cfg := s.Field(name); cfg != nil {
				if b := expr.Int(s.Evaluate(cfg, false)); b != 0 && b == button {
					matches = true
				}
			}
		}
		if matches {
			if found != nil {
				return nil, false, false
			}
			found = s
		}
	}
	if found == nil {
		return nil, false, true
	}
	if field == "" {
		return 0.0, true, true
	}
	return expr.F32(expr.ToFloat(found.Evaluate(found.Field(field), false), 0)), true, true
}

var _ expr.AbilityAsker = (*InstanceContext)(nil)

// ButtonHeld implements expr.ButtonAsker: the component's own held list for its entity, as IfButton reads it, and a
// Buttoned world for another one. The list is no variable, so a state that reads it looks again at every update.
func (c *InstanceContext) ButtonHeld(entity uint32, button int) (held, known bool) {
	c.unrecorded()
	comp := c.inst.Comp
	if entity == comp.Entity {
		// Its own held list is its command's buttons, which the owner's client holds too (reads the list IfButton
		// reads): its answer is ours. Withheld, Lúcio's 0x263 n108 never ran there and the wall state below it
		// outlived his jump release by a frame.
		key := expr.ButtonClass
		if h, ok := comp.World.(OwnerHolder); ok && h.OwnerHolds(entity) {
			key = expr.ButtonClass + HeldSuffix // a constant: no string made at every poll
		}
		c.poll(key)
		return slices.Contains(comp.Held, button), true
	}
	c.poll(expr.ButtonClass)
	w, ok := comp.World.(Buttoned)
	if !ok {
		return false, false
	}
	return w.ButtonHeld(entity, button)
}

// ControllerOf implements expr.ControllerAsker through a Controlled world. The reading state looks again at every update,
// after an unknown answer too, because the world can learn it later: 0x26A node 2 asks for the pilot in the mech's first
// frame, before the mech took over the controls, and would stay on its first branch for good.
func (c *InstanceContext) ControllerOf(entity uint32) (expr.Value, bool) {
	value, known := c.controllerOf(entity)
	c.record(recheckRead{kind: readController, entity: entity, value: value, known: known})
	return value, known
}

func (c *InstanceContext) controllerOf(entity uint32) (expr.Value, bool) {
	w, ok := c.inst.Comp.World.(Controlled)
	if !ok {
		return nil, false
	}
	// recorded as held when the owner's client holds the entity: its evaluator reads the same component 43 (heldNatives), so
	// a BooleanSwitch on it (D.Va's pilot weapon 0x2B8 n70, her mech's 0x276 n126) is sent (live 00061a4c, s145)
	c.poll(c.heldKey(expr.ControllerClass, entity))
	controller, known := w.ControllerOf(entity)
	if !known {
		return nil, true // the world knows controllers and has none for the entity: a miss
	}
	return expr.Entity{ID: controller}, true
}

// FireTargeted is a world that knows the AI fire targets of controllers (expr.FireTargetClass).
type FireTargeted interface {
	FireTarget(entity uint32, slot int) (target uint32, known bool)
}

// FireTarget implements expr.FireTargetAsker: the world's answer, if it is a FireTargeted one. The target is no variable,
// so a state that reads it re-checks every update.
func (c *InstanceContext) FireTarget(entity uint32, slot int) (uint32, bool) {
	c.unrecorded()
	w, ok := c.inst.Comp.World.(FireTargeted)
	if !ok {
		return 0, false
	}
	c.poll(expr.FireTargetClass)
	return w.FireTarget(entity, slot)
}

// AIRecorded is a world that knows the targets controllers' AI fire controls hold records of (expr.AIRecordAsker).
type AIRecorded interface {
	AIRecord(controller, target uint32) (held, known bool)
}

// AIRecord implements expr.AIRecordAsker: the world's answer, if it is an AIRecorded one. The record is no variable, so a
// state that reads it re-checks every update.
func (c *InstanceContext) AIRecord(controller, target uint32) (bool, bool) {
	c.unrecorded()
	w, ok := c.inst.Comp.World.(AIRecorded)
	if !ok {
		return false, false
	}
	c.poll(expr.AIRecordFloatClass)
	return w.AIRecord(controller, target)
}

// AITables is a world that keeps its controllers' per-target tables itself (expr.AIRecordsAsker).
type AITables interface {
	AIRecords(controller uint32) (records []expr.AITargetRecord, pawn expr.Vec3, hasPawn, known bool)
}

// AIRecords implements expr.AIRecordsAsker: the world's table, if it is an AITables one; polled like AIRecord.
func (c *InstanceContext) AIRecords(controller uint32) ([]expr.AITargetRecord, expr.Vec3, bool, bool) {
	c.unrecorded()
	w, ok := c.inst.Comp.World.(AITables)
	if !ok {
		return nil, expr.Vec3{}, false, false
	}
	c.poll(expr.AIRecordFloatClass)
	return w.AIRecords(controller)
}

// Defined is a world that knows the definition an entity was made from.
type Defined interface {
	DefinitionOf(entity uint32) (uint64, bool)
}

// DefinitionOf implements expr.DefinitionAsker: the world's answer, if it is a Defined one.
func (c *InstanceContext) DefinitionOf(entity uint32) (uint64, bool) {
	c.unrecorded()
	w, ok := c.inst.Comp.World.(Defined)
	if !ok {
		return 0, false
	}
	return w.DefinitionOf(entity)
}

func (c *InstanceContext) Rand() expr.Rand {
	c.unrecorded()
	return c.inst.Comp.rand
}

// Names are the component's (Config.Names).
func (c *InstanceContext) Names() *expr.Names { return c.inst.Comp.names }

// Warn is the instance's Warner at the state that asks (the graph alone when none does).
func (c *InstanceContext) Warn() *expr.Warner {
	if c.watcher != nil {
		return c.inst.Warn(c.watcher.Node)
	}
	return c.inst.Warn(nil)
}

// EyeWorld is a world that knows where an entity's eye is.
type EyeWorld interface {
	EyePosition(entity uint32) (expr.Vec3, bool)
}

// EyePosition implements expr.EyeContext: the world's eye of the entity, when it knows it.
func (c *InstanceContext) EyePosition(entity uint32) (expr.Vec3, bool) {
	c.unrecorded()
	if w, ok := c.inst.Comp.World.(EyeWorld); ok {
		return w.EyePosition(entity)
	}
	return expr.Vec3{}, false
}

// DefinitionCounted is a world that knows how many entities of a definition an entity has (expr.OwnedOfDefinitionClass).
type DefinitionCounted interface {
	OwnedOfDefinition(entity uint32, definition uint64) (count int, known bool)
}

var _ expr.DefinitionCounter = (*InstanceContext)(nil)

// OwnedOfDefinition implements expr.DefinitionCounter: the world's answer, if it is a DefinitionCounted one. The count is no
// variable, so a state that reads it re-checks every update.
func (c *InstanceContext) OwnedOfDefinition(entity uint32, definition uint64) (int, bool) {
	c.unrecorded()
	w, ok := c.inst.Comp.World.(DefinitionCounted)
	if !ok {
		return 0, false
	}
	c.poll(expr.OwnedOfDefinitionClass)
	return w.OwnedOfDefinition(entity, definition)
}
