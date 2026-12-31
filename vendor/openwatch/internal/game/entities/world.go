// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"math"
	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/script/graph"
	"reflect"
	"slices"

	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Native config var classes a made entity's world answers.
const (
	positionNative = stuname.STUConfigVarGetEntityPosition  // an entity's position
	masterNative   = stuname.STUConfigVarGetHeroResponsible // the body an entity belongs to: a made entity's master (unverified reading)
)

// entityWorld is what a made entity's graphs ask outside it: the other made entities, and the host's world. It has no
// owner (GetOwner is the entity itself), no player and no input.
type entityWorld struct {
	runtime.BaseWorld
	set    *Set
	entity *Entity
}

// Setting supplies the same original difficulty-profile values to a made AI
// controller that its pawn's BodyWorld reads. Missing keys use graph defaults.
func (w *entityWorld) Setting(key int) expr.Value {
	if w.entity != nil {
		if value, ok := w.entity.aiValues[0x0D80000000000000|uint64(uint32(key))]; ok {
			return value
		}
	}
	return w.BaseWorld.Setting(key)
}

var (
	_ driver.MadePools      = (*Set)(nil)
	_ runtime.World         = (*entityWorld)(nil)
	_ runtime.Holder        = (*entityWorld)(nil)
	_ nodes.EntityMaker     = (*entityWorld)(nil)
	_ nodes.EntityDestroyer = (*entityWorld)(nil)
	_ nodes.Launcher        = (*entityWorld)(nil)
	_ nodes.AuraWorld       = (*entityWorld)(nil)
	_ nodes.TargetSearcher  = (*entityWorld)(nil)
	_ nodes.PoolWorld       = (*entityWorld)(nil)
	_ nodes.FireScorer      = (*entityWorld)(nil)
	_ nodes.StatTracker     = (*entityWorld)(nil)
	_ nodes.TeamIndexWorld  = (*entityWorld)(nil)
	_ nodes.OrderWorld      = (*entityWorld)(nil)
	_ nodes.InvincibleWorld = (*entityWorld)(nil)
	_ nodes.UnkillableWorld = (*entityWorld)(nil)
	_ nodes.PackageModifier = (*entityWorld)(nil)
	_ nodes.Exploder        = (*entityWorld)(nil)
	_ nodes.PropShooter     = (*entityWorld)(nil)
	_ nodes.PropStriker     = (*entityWorld)(nil)
	_ runtime.Controlled    = (*entityWorld)(nil)

	_ nodes.TrackedMovementWorld = (*entityWorld)(nil)
)

// Explode implements nodes.Exploder.
func (w *entityWorld) Explode(e nodes.Explosion) bool {
	if w.set.cfg.Blasts == nil {
		return false
	}
	w.set.cfg.Blasts(e)
	return true
}

// ShootProps implements nodes.PropShooter.
func (w *entityWorld) ShootProps(s nodes.PropShot) bool {
	if w.set.cfg.PropShots == nil {
		return false
	}
	w.set.cfg.PropShots(s)
	return true
}

// StrikeProps implements nodes.PropStriker.
func (w *entityWorld) StrikeProps(s *runtime.State, damage float64, level int, due func(int) bool) bool {
	if w.set.cfg.Strikes == nil {
		return false
	}
	w.set.cfg.Strikes(s, damage, level, due)
	return true
}

// ScoreFire implements nodes.FireScorer.
func (w *entityWorld) ScoreFire(target uint32, event uint64, points float64) {
	if w.set.cfg.Scored != nil {
		w.set.cfg.Scored(target, event, points)
	}
}

// TrackStat implements nodes.StatTracker: a TrackStat of a made entity's graphs goes to the host's stats (Config.Stat).
func (w *entityWorld) TrackStat(entity uint32, stat uint64, amount float64) bool {
	return w.set.cfg.Stat != nil && w.set.cfg.Stat(entity, stat, amount, false)
}

func (w *entityWorld) TrackSecondaryStat(entity uint32, stat uint64, amount float64) bool {
	return w.set.cfg.Stat != nil && w.set.cfg.Stat(entity, stat, amount, true)
}

// ModifyPackage implements nodes.PackageModifier through the host's combat, which credits the entity's master.
func (w *entityWorld) ModifyPackage(s *runtime.State, modify data.Object, target uint32, scale float64) {
	if w.set.cfg.Modify != nil {
		w.set.cfg.Modify(s, modify, target, scale)
	}
}

// ModifiesPackages implements nodes.PackageModifier: whether the host takes packages.
func (w *entityWorld) ModifiesPackages() bool { return w.set.cfg.Modify != nil }

// PushCredit implements nodes.PushWorld.
func (w *entityWorld) PushCredit(p nodes.PushRecord) {
	if w.set.cfg.Pushed != nil {
		w.set.cfg.Pushed(p)
	}
}

// EffectLink implements nodes.EffectLinkWorld.
func (w *entityWorld) EffectLink(link nodes.EffectLink, on bool) {
	if w.set.cfg.Linked != nil {
		w.set.cfg.Linked(link, on)
	}
}

// SetInvincible implements nodes.InvincibleWorld.
func (w *entityWorld) SetInvincible(entity uint32, key *runtime.State, on bool) {
	if w.set.cfg.Invincible != nil {
		w.set.cfg.Invincible(entity, key, on)
	}
}

// SetUnkillable implements nodes.UnkillableWorld.
func (w *entityWorld) SetUnkillable(entity uint32, key *runtime.State, on bool) {
	if w.set.cfg.Unkillable != nil {
		w.set.cfg.Unkillable(entity, key, on)
	}
}

// reach is the component of an entity for a launch or an aura: a made entity's own, else the host's (via); none when the
// set reaches no entity this way (via nil).
func (w *entityWorld) reach(entity uint32, via func(uint32) *runtime.Component) *runtime.Component {
	if via == nil {
		return nil
	}
	if e := w.set.held(entity); e != nil {
		return e.comp
	}
	return via(entity)
}

// LaunchOn implements nodes.Launcher.
func (w *entityWorld) LaunchOn(entity uint32) *runtime.Component {
	return w.reach(entity, w.set.cfg.Launches)
}

// AuraOn implements nodes.AuraWorld.
func (w *entityWorld) AuraOn(entity uint32) *runtime.Component {
	return w.reach(entity, w.set.cfg.Auras)
}

// SearchTargets implements nodes.TargetSearcher.
func (w *entityWorld) SearchTargets(s *runtime.State) ([]uint32, bool) {
	if w.set.cfg.Search == nil {
		return nil, false
	}
	return w.set.cfg.Search(s), true
}

// MeasureTargets implements nodes.TargetMeasurer.
func (w *entityWorld) MeasureTargets(s *runtime.State, targets []uint32) []float64 {
	if w.set.cfg.Distances == nil {
		return nil
	}
	return w.set.cfg.Distances(s, targets)
}

// PassesEntryFilter implements runtime.EntryFilterer: the filter's masks are tested on a sender whose word is known (wordOf), and its
// conditions; its tags are not, as no tags are known here.
func (w *entityWorld) PassesEntryFilter(inst *runtime.Instance, filter data.Object, sender uint32) bool {
	return driver.PassesEntryFilter(inst, filter, sender, w.wordOf, nil)
}

var _ runtime.EntityFilterer = (*entityWorld)(nil)

// PassesFilter implements runtime.EntityFilterer: a combat modifier's filter on the other party of a strike (combat.admits),
// tested as a body's is (driver.BodyWorld.PassesFilter: the component's filter test, vtable +336 0xD0DA20) with the words of
// made entities and the host's relation facts (words and tags) of the others; known is false where the test does not settle.
// Without it a made entity's filtered modifier always applied: Mei's Ice Wall piece 0x932 runs 0x636, whose damage taken
// factor 0 (n12) is filtered to strikes from an entity friendly to var 27 (Mei) other than the piece, so a foe's shots took
// nothing.
func (w *entityWorld) PassesFilter(filter data.Object, entity uint32, instance *runtime.Instance) (pass, known bool) {
	switch {
	case filter == nil: // 0xD0DA20 answers 1 with no filter record (0xD0DA4F)
		return true, true
	case !expr.ValidEntity(entity): // and 0 for a candidate it finds in no entity map (0xD0DBAD), as combat.admits asks it
		return false, true
	case instance == nil:
		return false, false
	}
	return w.entities().Test(instance).Run(filter, entity)
}

var _ runtime.MaskTester = (*entityWorld)(nil)

// PassesMasksOf implements runtime.MaskTester: the made entity's mask test of a candidate (driver.Entities.Masks), which the lists
// its graphs keep ask (p110_word3); not settled for another asker.
func (w *entityWorld) PassesMasksOf(filter data.Object, asker, candidate uint32) (pass, settled bool) {
	if !expr.ValidEntity(candidate) || asker != w.entity.ID {
		return false, false
	}
	return w.entities().Masks(filter, candidate)
}

// entities is what a made entity knows of entities, for the team and filter evaluators: the words of made entities, else
// the host's relation facts (words and tags) of the others, as a body's filter test reads every entity's component 26
// (0xD0DA20). With the made entities' words alone the sentry's 157F n73 (STUConfigVarGetEntityPassesFilter of a body) had no answer (nl1).
func (w *entityWorld) entities() driver.Entities {
	facts := w.relationFacts()
	word := func(e uint32) (uint64, bool) {
		if v, ok := w.wordOf(e); ok {
			return v, true
		}
		if facts == nil {
			return 0, false
		}
		// the host's word is the client's even at 0 (a bot's controller, a made entity without a team): the filter test
		// 0xd0da20 reads component 26 and tests the masks on 0 where there is none (p110_word, as p110_mm's WordKnown)
		f, ok := facts(e)
		return f.Word, ok
	}
	e := driver.Entities{Asker: w.entity.ID, Word: word, Facts: facts}
	if host, ok := w.set.cfg.Host.(TeamHost); ok {
		e.Teams = host.ObjectTeam
	}
	return e
}

// TeamHost is a Host that knows the team of an entity its relation facts leave out (a map object of no known kind), for the
// team evaluator (driver.Entities.Teams).
type TeamHost interface {
	ObjectTeam(entity uint32) (team int, known bool)
}

// wordOf is an entity's filter word as the set knows it (Set.Word): a made entity's. The words of the others are the host's to give.
func (w *entityWorld) wordOf(entity uint32) (uint64, bool) { return w.set.Word(entity) }

// Word is the filter word of a made entity that has a pet component or a team index a graph gave it (Entity.FilterWord: its
// team bit, with the kind bits of a definition with a health component; a body's own word, BodyHost.BodyWord), as its create
// record carries it (Entity.Create); false for any other entity and for one with no team.
func (s *Set) Word(entity uint32) (uint64, bool) {
	e := s.Get(entity)
	if e == nil {
		return 0, false
	}
	if pawn := s.byID[e.Pawn]; pawn != nil { // a controller's graphs ask its own team and allies (0x06FE n17, 0x0CD2 n29): INFERRED, its pawn's
		word, ok := s.teamWord(pawn)
		return word & teamBits, ok
	}
	if _, ok := s.teamWord(e); !ok {
		return 0, false
	}
	if host, ok := s.cfg.Host.(BodyHost); ok && e.Body {
		return host.BodyWord(e), true
	}
	return s.filterWord(e), true
}

// teamWord is the team bit of a made entity: the team index a graph gave it (TeamWorder), else, for a pet, its master's;
// false for one with none.
func (s *Set) teamWord(e *Entity) (uint64, bool) {
	if s.cfg.Host == nil {
		return 0, false
	}
	if team, given := e.TeamIndex(); given {
		if w, ok := s.cfg.Host.(TeamWorder); ok {
			return w.TeamWord(team)
		}
	}
	if e.inherits {
		return e.inherited, true
	}
	if !e.Record.Has(petClass) {
		return 0, false
	}
	return s.cfg.Host.Filter(e.Master)
}

// teamBits are the team bits of a filter word (23 to 27: teams 0 to 4, 0x800000 << team as 0x6C9F40's callers write them).
const teamBits uint64 = 0x0F800000

// makersTeam is the team bits a made entity takes from its maker (nodes.Making.InheritTeam): a made maker's word's, else its
// master's (Host.Filter: the player whose body made it); false for a maker of no team the set or host knows.
func (s *Set) makersTeam(maker, master uint32) (uint64, bool) {
	if s.cfg.Host == nil {
		return 0, false
	}
	if m := s.byID[maker]; m != nil {
		w, ok := s.teamWord(m)
		return w & teamBits, ok
	}
	w, ok := s.cfg.Host.Filter(master)
	return w & teamBits, ok
}

// Order implements nodes.OrderWorld through the host's orders (Config.Orders).
func (w *entityWorld) Order(o nodes.Order) bool {
	if w.set.cfg.Orders == nil {
		return false
	}
	w.set.cfg.Orders(o)
	return true
}

var _ nodes.AFKResetter = (*entityWorld)(nil)

// ResetAFKTimer implements nodes.AFKResetter through Config.AFK.
func (w *entityWorld) ResetAFKTimer(player uint32) {
	if w.set.cfg.AFK != nil {
		w.set.cfg.AFK(player)
	}
}

// TeamWorder is a Host that knows the team bit of a team index (0 and 1); false for an index with none.
type TeamWorder interface {
	TeamWord(team int) (uint64, bool)
}

// TeamIndex is the team's explicit index or the single team inherited from
// the maker. A pet's filter word and cast relations use the same team.
func (e *Entity) TeamIndex() (int, bool) {
	if e.teamGiven {
		return e.team, true
	}
	if e.inherits {
		team := runtime.TeamOf(e.inherited)
		return team, team >= 0
	}
	return 0, false
}

// SetTeamIndex implements nodes.TeamIndexWorld: an entity of the set takes the team index from then on (TeamIndex, Word), any
// other is the host's (Config.TeamIndex).
func (w *entityWorld) SetTeamIndex(entity uint32, team int) bool {
	return w.set.SetTeamIndex(entity, team) || (w.set.cfg.TeamIndex != nil && w.set.cfg.TeamIndex(entity, team))
}

// SetTeamIndex gives an entity of the set a team index, as one of its graphs would (nodes.TeamIndexWorld); false for an entity
// that is none of the set's.
func (s *Set) SetTeamIndex(entity uint32, team int) bool {
	e := s.Get(entity)
	if e == nil {
		return false
	}
	was := e.FilterWord()
	e.team, e.teamGiven = team, true
	if e.FilterWord() != was {
		e.wordChanged = true // the clients that have it get its word again (sendWords), as a concealment's change does
	}
	return true
}

// ComponentsHost is a Host that knows the component classes of the definition an entity other than a made one was made
// from (a body's, a bot's).
type ComponentsHost interface {
	ComponentsOf(entity uint32) (classes []string, known bool)
}

// RelationHost is a Host that knows the team and the owner of the entities of its world (the players' entities and bodies, the bots,
// the made entities) as the viewer's client has them. The two relation classes, STUConfigVarIsHostileTo and STUConfigVarIsAlliedTo,
// are answered from them (driver.Hostile, driver.Friendly); a Host that is not one leaves both unanswered.
type RelationHost interface {
	RelationFacts(viewer, entity uint32) (driver.EntityFacts, bool)
}

// relationFacts are the host's facts as the entity's master sees them, for whom a made entity asks; nil without a RelationHost.
func (w *entityWorld) relationFacts() func(entity uint32) (driver.EntityFacts, bool) {
	host, ok := w.set.cfg.Host.(RelationHost)
	if !ok {
		return nil
	}
	return func(entity uint32) (driver.EntityFacts, bool) { return host.RelationFacts(w.entity.Master, entity) }
}

// ComponentHost is a Host that runs statescript components of its own (players' bodies, bots, map objects): Component is
// an entity's, nil for one it runs none for. A Host that is not one shows a made entity's graphs no variable of its world.
type ComponentHost interface {
	Component(entity uint32) *runtime.Component
}

// VarHost is a Host that answers the variables of the entities its components do not hold: the mode's graph variables, a map
// object's public ones, a player's controller's.
type VarHost interface {
	OtherVar(entity uint32, id int) expr.Value
}

// SettingsHost identifies the game-mode entity for a made entity's graph.
type SettingsHost interface {
	ModeSettings() uint32
}

// other is the component of another entity, a made one's or the host's; nil when none runs.
func (w *entityWorld) other(entity uint32) *runtime.Component {
	if e := w.set.held(entity); e != nil {
		return e.comp
	}
	if host, ok := w.set.cfg.Host.(ComponentHost); ok {
		return host.Component(entity)
	}
	return nil
}

// EntityVar is another entity's variable, as a body's world reads one (driver.BodyWorld.EntityVar): a turret controller's
// graph reads its pawn's (0x0070 n65/n68 watch STUConfigVarGetPrimaryPossessedEntity().id(888)/.id(639), the build progress 1688 n28 chases to 2,
// and n35/n8 gate the fire control on its copy #639). The base world answered null, so Torbjörn's turret controller never
// saw its turret built and never fired.
func (w *entityWorld) EntityVar(entity uint32, id int) expr.Value {
	if comp := w.other(entity); comp != nil {
		if v := comp.EntityVar(id, false); v != nil && v.Value() != nil {
			return v.Value()
		}
	}
	if host, ok := w.set.cfg.Host.(VarHost); ok {
		return host.OtherVar(entity, id)
	}
	return nil
}

// EntityVarLive implements runtime.LiveVars: another entity's variables change as its component runs, so a state that reads
// one re-checks every update (as driver.BodyWorld.EntityVarLive).
func (w *entityWorld) EntityVarLive(entity uint32) bool {
	if w.other(entity) != nil {
		return true
	}
	_, answers := w.set.cfg.Host.(VarHost) // the mode's, an object's or a controller's variables change as theirs run
	return answers
}

// EntityValid is a made entity that is there, its master, or an entity of the host's world.
func (w *entityWorld) EntityValid(entity uint32) bool {
	if w.set.Exists(entity) || entity == w.entity.Master {
		return true
	}
	return w.set.cfg.Host != nil && w.set.cfg.Host.Valid(entity)
}

// EntitySetVersion implements runtime.SetVersioned.
func (w *entityWorld) EntitySetVersion() uint64 { return w.set.Version() }

// Position is where a made entity is, or where the host has an entity.
func (w *entityWorld) Position(entity uint32) expr.Vec3 {
	if entity == w.entity.ID {
		return w.entity.Position
	}
	if place, ok := w.set.Place(entity); ok {
		return place
	}
	if host := w.set.cfg.Host; host != nil {
		if place, _, ok := host.Place(entity); ok {
			return place
		}
	}
	return w.BaseWorld.Position(entity)
}

// DefinitionOf is the definition of a made entity, including a controller's pawn.
func (w *entityWorld) DefinitionOf(entity uint32) (uint64, bool) {
	if made := w.set.held(entity); made != nil {
		return made.Definition, true
	}
	return 0, false
}

// MoveToward moves a made entity step metres toward target (a MoveTo state: Blizzard's drone's 2 m, 0x65E n0): true when it is
// there. One with no movement component stays where it is, as no client could be told it moved.
func (w *entityWorld) MoveToward(target expr.Vec3, step float64) bool {
	if !w.entity.HasMover() {
		return true
	}
	at := w.entity.Position
	d := [3]float64{target.X - at.X, target.Y - at.Y, target.Z - at.Z}
	way := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if way <= step || way < 1e-6 {
		w.entity.Position = target
		return true
	}
	w.entity.Position = expr.Vec3{X: at.X + d[0]/way*step, Y: at.Y + d[1]/way*step, Z: at.Z + d[2]/way*step}
	return false
}

// SendMessage delivers a game message to a made entity's graphs, or through the host.
func (w *entityWorld) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	if e := w.set.held(target); e != nil {
		if e.comp != nil {
			e.comp.SendMessage(message, params, sender)
		}
		return
	}
	if host := w.set.cfg.Host; host != nil && host.Deliver(target, message, params, sender) {
		return
	}
	w.BaseWorld.SendMessage(target, message, params, sender)
}

type broadcastingWorld struct{ *entityWorld }

func (w broadcastingWorld) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	w.set.cfg.Broadcast(message, params, sender)
}

// HoldHost is a Host that keeps a message up on the statescript of one of its entities for as long as a state of a made entity's
// graphs asks (runtime.Holder): on puts it up, off takes it down; false when it has no script for the entity. Under any other host
// the message is sent once.
type HoldHost interface {
	Hold(target uint32, d runtime.Delivery, on bool) bool
}

// HoldOn implements runtime.Holder: on a made entity's component, else through the HoldHost.
func (w *entityWorld) HoldOn(target uint32, d runtime.Delivery) bool {
	if e := w.set.held(target); e != nil {
		if e.comp == nil {
			return false
		}
		e.comp.HoldShared(d)
		return true
	}
	host, ok := w.set.cfg.Host.(HoldHost)
	return ok && host.Hold(target, d, true)
}

// RefreshHost is a HoldHost that gives a message it holds on an entity's statescript new parameters (runtime.Refresher).
type RefreshHost interface {
	Refresh(target uint32, d runtime.Delivery)
}

// RefreshOn implements runtime.Refresher: a made entity's component, or the host's script for the entity.
func (w *entityWorld) RefreshOn(target uint32, d runtime.Delivery) {
	if e := w.set.held(target); e != nil {
		if e.comp != nil {
			e.comp.RefreshHeld(d)
		}
	} else if host, ok := w.set.cfg.Host.(RefreshHost); ok {
		host.Refresh(target, d)
	}
}

// ReleaseOn implements runtime.Holder: it takes down what HoldOn put up.
func (w *entityWorld) ReleaseOn(target uint32, d runtime.Delivery) {
	if e := w.set.held(target); e != nil {
		if e.comp != nil {
			e.comp.DropFrom(d.Message, d.From)
		}
	} else if host, ok := w.set.cfg.Host.(HoldHost); ok {
		host.Hold(target, d, false)
	}
}

// maxHealthNative is STUConfigVarGetEntityCombinedMaxHealth {m_entity}: the entity's maximum health (entityWorld.Native).
const maxHealthNative = stuname.STUConfigVarGetEntityCombinedMaxHealth

// Native answers the classes that ask about an entity: its position, its master, the pools of a made one (driver.PoolAnswer) and the
// two relations (driver.Hostile and driver.Friendly on the RelationHost's facts), among others. Without the relations the RIP-Tire's
// explosion hit no enemy (live 2026-10-16): its search, graph 0x233 pos 49, has STUConfigVarIsHostileTo as its condition.
func (w *entityWorld) Native(cfg expr.Config, instance *runtime.Instance) expr.Value {
	class, _ := cfg["$"].(string)
	switch class {
	case positionNative:
		return w.Position(w.named(cfg, instance))
	case stuname.STUConfigVarGetSurfaceEntity:
		// The client reads a body's movement parent (0xCD5950 -> 0xBBF2A0, +0xB0).
		// 0x144D n4 asks it of the controller's pawn before n5 tests the surface's tags.
		if e := w.set.held(w.named(cfg, instance)); e != nil && e.Mover() != nil {
			return expr.Entity{ID: e.Mover().Parent()}
		}
		return expr.Entity{ID: expr.InvalidEntity}
	case "STUConfigVarIsPositionOnMainPathIsland":
		// Junkenstein's C87 n21 checks the pawn's authored navigation island.
		if nav, ok := w.set.cfg.Host.(driver.AINavigation); ok && instance != nil {
			if grid := nav.Navigation(); grid != nil && grid.HasTactical() {
				p, ok := instance.Evaluate(cfg["m_posWS"], nil).(expr.Vec3)
				return ok && grid.OnMainIsland([3]float32{float32(p.X), float32(p.Y), float32(p.Z)})
			}
		}
	case "STUConfigVarGetHintPoints":
		if host, ok := w.set.cfg.Host.(interface{ AIHintPoint(uint64) (uint32, bool) }); ok && instance != nil {
			if hint, ok := instance.Evaluate(cfg["m_hintID"], nil).(expr.Asset); ok {
				if point, found := host.AIHintPoint(hint.GUID); found {
					return expr.Entity{ID: point}
				}
			}
		}
	case driver.PathFindFailuresClass, driver.PathFollowFailuresClass:
		// the counts of failed ways of a made controller's AI engine (driver.AIEngine.PathFailures); no value for an entity
		// that is no made controller
		if instance != nil {
			if c := w.set.held(expr.ToEntity(instance.Evaluate(cfg["m_controllerEntity"], nil))); c != nil && c.ai != nil {
				v, _ := driver.PathFailureAnswer(class, c.ai)
				return v
			}
		}
	case driver.PathAreaClass, driver.SmallIslandClass, driver.MainIslandWayClass, driver.DestinationClass, driver.HasSquadDestClass,
		driver.SquadDestinationClass, driver.PathDestinationClass:
		// the navigation facts of a made controller's graphs, from the host's navigation and AI engines (driver.NavigationAnswer)
		if n, ok := w.set.cfg.Host.(driver.AINavigation); ok {
			if v, ok := driver.NavigationAnswer(class, cfg, instance, n); ok {
				return v
			}
		}
	case stuname.STUConfigVarGetMasterEntity:
		// The client evaluator CDD340 finds the entity with component 114.
		if host, ok := w.set.cfg.Host.(SettingsHost); ok {
			return expr.Entity{ID: host.ModeSettings()}
		}
	case masterNative:
		entity := w.named(cfg, instance)
		if e := w.set.held(entity); e != nil {
			return expr.Entity{ID: e.Master}
		}
		return expr.Entity{ID: entity}
	case heroOfNative:
		// stock 0xcdf220: an entity the world holds answers the id at +0xd0 of its component 75, else of its component 59,
		// else asset 0. A made entity has neither (75 is the player's possession, 59 the local player's command predictor;
		// HYPOTHESIS for a made body pet, left to the base world): asset 0. Unanswered it read null (me10 sweep, 9 rows).
		named := w.named(cfg, instance)
		if e := w.set.held(named); e != nil && !e.Body {
			return expr.Asset{}
		}
		// a player's entity or body (the made entity's master, Widow's Venom Mine 25B4 n4, sw1): its hero from the host
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(named); known {
				if f.Hero != nil {
					return expr.Asset{GUID: *f.Hero}
				}
				return expr.Asset{} // held, neither component (a bot's body or controller)
			}
		}
	case ownerLinkNative:
		if v, ok := w.ownerLink(cfg, instance); ok {
			return v
		}
	case expr.VelocityClass:
		entity := w.named(cfg, instance)
		if host, ok := w.set.cfg.Host.(interface {
			RigidVelocity(uint32) (expr.Vec3, bool)
		}); ok {
			if v, ok := host.RigidVelocity(entity); ok {
				return v
			}
		}
		v, _ := w.Fact(class, entity, cfg, instance)
		return v
	case tagNative:
		// STUConfigVarDoesEntityHaveTag {m_entity, m_tagToMatch}: whether the entity carries the target tag (stock 0xce5890, as
		// driver.BodyWorld.CarriesTag answers it), from the host's filter facts of the entity; an entity the world does not
		// hold writes false and succeeds (0xce592d -> 0xce5ba0). Unanswered, the turret/sentry controllers (0070 n69, 0191
		// n53), Orisa's 14A1 (0BD8 n0) and the RIP-Tire (01CF) read null (me8)
		if facts := w.relationFacts(); facts != nil && instance != nil {
			named := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
			if f, known := facts(named); known {
				return slices.Contains(f.Tags, data.GUID(cfg[stuname.M_tagToMatch]))
			}
			return false
		}
	case driver.HostileClass:
		if hostile, ok := driver.Hostile(cfg, instance, w.relationFacts()); ok {
			return hostile
		}
	case driver.FriendlyClass:
		if friendly, ok := driver.Friendly(cfg, instance, w.relationFacts()); ok {
			return friendly
		}
	}
	if instance != nil && class == instance.Comp.Names().Everyone() {
		// "everyone" (STUStatescriptGameMessageTargetBroadcast) and the notice targets (STUConfigVarSeenByEntitiesList) built on it: the match's listeners, as a body's
		// graph gets them (driver.Everyone). Unanswered, the turret's 1688 n41 (game message 0x0BE to the notice targets)
		// read null and sent nothing (tt13 census)
		if host, ok := w.set.cfg.Host.(ListenerHost); ok {
			return driver.Everyone(cfg, host.Listeners())
		}
	}
	if class == insideNative && instance != nil {
		return w.inside(cfg, instance)
	}
	if class == hiddenFromNative && instance != nil {
		// STUConfigVarIsEntityInvisible {m_entity, m_viewer}: whether the first is hidden from the second. Eval 0xccbf90 -> 0xc1db00 ->
		// 0xc1db30 walks m_entity's Set Invisible states and tests them against m_viewer (driver.BodyWorld.HiddenFrom):
		// a made entity runs no such state on the host's books, so it is hidden from no one; a body the host knows is
		// answered by it. Unanswered, the sentry's 0191 n34 read null (tt13 census item 5).
		a := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
		if v := w.hiddenFrom(a, expr.ToEntity(instance.Evaluate(cfg[stuname.M_viewer], nil))); v != nil {
			return v
		}
	}
	if class == maxHealthNative {
		// STUConfigVarGetEntityCombinedMaxHealth {m_entity}: the entity's maximum health. The client's evaluator 0xcf12a0 asks 0xd17ae0 of the entity
		// m_entity names (self by default, 0xcf12e4): its health component's maximum (vt+0x50, 0xd17da6 -> 0xd17db0), the
		// sum of the three lists' maxima as the body's answer (driver.BodyWorld.maxHealthOf). A made entity's graphs asked
		// it with no answer (null): Torbjorn's turret 1688 n70 (health / maximum <= 0.5 && !dead -> n72 s31, the damaged
		// look 030..3A3) and the sentry's.
		named := w.named(cfg, instance)
		if e := w.set.held(named); e != nil && e.HasPools && !w.set.cfg.SchemaPools {
			return expr.F32(e.Pools[0] + e.Pools[1] + e.Pools[2])
		}
		if p := w.hostPools(named); p != nil {
			return expr.F32(p.Most[0] + p.Most[1] + p.Most[2])
		}
		// nl7, CODE 0xd17ae0: an invalid id writes 0 and succeeds (0xd17af7/0xd17b0a -> 0xd17de7), an id that names no held
		// entity fails without a write (vt+0x168 null, 0xd17b2b -> 0xd17dd7: null here too), and the remaining zero path
		// (writes 0, succeeds) is the held entity whose health component is absent: the component pointer masked at
		// 0xd17d87 is null and 0xd17d8a branches to 0xd17dc4 / 0xd17dc6 (P3.B179). A made entity asks its own at creation
		// before its HealthPool state (0636 n65 of A004001A..1C read null).
		if named == expr.InvalidEntity || w.set.HasNoPools(named) {
			return expr.F32(0)
		}
	}
	if driver.IsPoolClass(class) {
		named := w.named(cfg, instance)
		e := w.set.held(named)
		switch {
		case e != nil && e.HasPools:
			if v, ok := driver.PoolAnswer(class, cfg, driver.WholePools(e.PoolsNow(), e.Pools)); ok {
				return v
			}
		case e == nil && w.hostPools(named) != nil:
			if v, ok := driver.PoolAnswer(class, cfg, *w.hostPools(named)); ok {
				return v
			}
		case named == expr.InvalidEntity || w.set.HasNoPools(named):
			if v, ok := driver.NoPools(class); ok {
				return v
			}
		}
	}
	return w.BaseWorld.Native(cfg, instance)
}

// hiddenFromNative is STUConfigVarIsEntityInvisible {m_entity, m_viewer}: whether m_entity is hidden from m_viewer.
const hiddenFromNative = stuname.STUConfigVarIsEntityInvisible

// hiddenFrom is whether a is hidden from b: the host's answer for a body it knows, false for any other entity. The client
// writes false when either entity is missing (0xccc0c9/0xccc0d2 -> 0xccc360 -> 0xbdba60 with 0) and 0xc1db30 finds no Set
// Invisible state on an entity that runs none (a made entity, a bot's controller, a map entity): false either way (nl2).
func (w *entityWorld) hiddenFrom(a, b uint32) expr.Value {
	if w.set.held(a) != nil {
		return false
	}
	if h, ok := w.set.cfg.Host.(HiddenHost); ok {
		if hidden, known := h.HiddenFrom(a, b); known {
			return hidden
		}
	}
	return false
}

// insideNative is STUConfigVarIsPointInArea {m_point, m_entity}: whether a position is inside the volume of any entity of a list.
const insideNative = driver.InsideClass

// VolumeHost is a Host that knows the boxes of the map area a placed entity names (query.Volumes); nil for any other.
type VolumeHost interface {
	Volume(entity uint32) []graph.Box
}

// inside is STUConfigVarIsPointInArea of a made entity's graph (driver.Inside) with the host's volumes; false without them.
func (w *entityWorld) inside(cfg expr.Config, instance *runtime.Instance) expr.Value {
	h, ok := w.set.cfg.Host.(VolumeHost)
	if !ok {
		return false
	}
	return driver.Inside(cfg, instance, h.Volume)
}

// TagHost is a Host that finds the entity of a tag (STUConfigVarFindEntity) in the world's tag index as the client does (0xdb41b0,
// asked by 0xcd3910 whatever entity's graph asks): runtime.TagFinder. false when it knows no entities by tag.
type TagHost interface {
	FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool)
}

// FirstTagged implements runtime.TagFinder through the host (TagHost): the client's tag index is the world's, not the
// asking entity's, so a made entity's graph finds the map's markers as a body's does. Unanswered, every made entity of
// 15DE (graph 0C43 n99: var 8149/8150 = the entity of tag 0x2FC/0x2FD) read null (nl4 e2e census, 92 reads).
func (w *entityWorld) FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool) {
	if h, ok := w.set.cfg.Host.(TagHost); ok {
		return h.FirstTagged(anyOf, allOf, noneOf)
	}
	return 0, false
}

// HiddenHost is a Host that answers the hidden-from relation (STUConfigVarIsEntityInvisible) of the entities it knows: known false for
// any other.
type HiddenHost interface {
	HiddenFrom(a, b uint32) (hidden, known bool)
}

// ListenerHost is a Host that knows the match's listeners: the entities that run a script and hear a message sent to
// "everyone" (driver.BodyWorld.Listeners).
type ListenerHost interface {
	Listeners() []uint32
}

// hostPools are the pools of a body the host runs combat for (driver.EntityFacts.Pools), nil for any other entity.
func (w *entityWorld) hostPools(entity uint32) *driver.Pools {
	if facts := w.relationFacts(); facts != nil {
		if f, known := facts(entity); known {
			return f.Pools
		}
	}
	return nil
}

// ownerLinkNative is STUConfigVarGetProjectileOwner {m_projectileID entity, m_ownerType mode}. STOCK evaluator 0xccfcc0 (impl vt 0x2661590, me7):
// m_projectileID (+0x10) is evaluated to an id (null: the invalid id client routine) and looked up in the world (vt+0x60 ->
// vt+0x168); the entity's COMPONENT 50 is taken (0xbd5ef0: word 0, bit 1<<50 of the bitmap +0x88, pointer +0x58[popcount +
// byte +0xa8], xor-decoded); no entity or no component 50 answers the invalid id. With it, the mode m_ownerType (+0x18)
// picks an id of the component: 0 -> 0xd6b..(+0xd0 record), 1 -> 0xd6e070 = +0x240 when valid (not null, low 29 bits not
// all set) else +0x18, 2 -> 0xd6b260 (+0xd0 record), 3 -> 0xd6e000 (+0x244 ..), 4 -> the dword +0x20.
// The mine graph 096B proves stock answers a valid id for a made entity: n61 #58 = STUConfigVarGetProjectileOwner(self, 1), n62
// BooleanSwitch(STUConfigVarGetEntityExists(#58)) false -> n63 Wait 1 -> explode + destroy, and a stock mine stands until triggered.
// Component 50's fields (me12): mode 0 = 0xd6deb0: the last record of the list +0x1d8 (count +0x1e0, 20-byte records,
// dword 0) else mode 1; mode 1 = 0xd6e070: +0x240 when valid else +0x18; mode 2 = 0xd6b260: +0x238 when the list is not
// empty, else mode 3; mode 3 = 0xd6e000: +0x244 when valid else +0x1c; mode 4: +0x20. The component's create (0xd6e8e7)
// fills +0x18 with the owner it is given (its id +0xb0) else the maker's component-50 owner (mode 1 of the maker's: the
// chain up to the root, this package's Master), +0x1c with the entity the create's context (+0x20) names at +0x108 (resolved
// by 0xa04c20, the entity-reference reader the evaluator uses), +0x20 with the maker's own id (its component 50's entity,
// 0x18262e0) else the owner, +0x24 with the maker's +0x24 else the context's entity +0x18. +0x240 and +0x244 are written
// together, later, with one entity's id (0xd6ff96): unset for a made entity here, so modes 0/1 answer +0x18 and 2/3 +0x1c.
// So: modes 0 and 1 answer the Master (else the Maker), modes 2, 3 and 4 the Maker. Mode 0 equals mode 1 while the list is
// empty (me11): Sombra's Translocator 0x0C1A n12 tests STUConfigVarGetEntityExists(STUConfigVarGetProjectileOwner(self, 0)) on message.detonated and removes
// itself (n13) when it is not valid; Gamayun answers null there (its vector floor went 118 -> 112). An owner gone from the
// world answers the invalid id (looked up again, 0xcd007f vt+0x168 -> 0xcd008e). HYPOTHESIS that the list +0x1d8 stays
// empty and +0x240/+0x244 unset for a made entity, and that the create context's +0x108 entity is the maker (the graph
// that made it); refuted by a stock made entity whose mode 2/3 differs from mode 4. An entity of the host's (not made here)
// stays with the base world.
const ownerLinkNative = stuname.STUConfigVarGetProjectileOwner

// OwnerLink is the id STUConfigVarGetProjectileOwner (ownerLinkNative, stock 0xccfcc0) answers for a made entity in a mode: modes 0 and 1 the
// root maker (the entity whose graph began the chain of made entities: a body, a body pet included; else the Master), modes 2, 3
// and 4 the Maker.
// HYPOTHESIS (component 50 +0x18 holds the creating instance's host entity, 0xd6e8e7); refuted by a stock made entity whose
// mode 0 names the player's entity rather than the body. False for an entity the set does not hold (nor went this frame, held), a mode outside 0-4 (the
// evaluator's switch keeps the invalid id it started with) or no valid owner; whether the owner is still in the world is the
// asking world's to check (0xcd007f).
func (s *Set) OwnerLink(entity uint32, mode int) (uint32, bool) {
	// held: an entity that destroyed itself this frame still answers for the rest of it (Moira's orbs 0x10FF n6 / 0x1100 n5
	// destroy themselves, then n13 / n12 send 0x60E to STUConfigVarGetProjectileOwner(GetOwner); answered by none, Moira never heard it)
	e := s.held(entity)
	if e == nil || mode < 0 || mode > 4 {
		return 0, false
	}
	valid := func(id uint32) bool { return id != 0 && id != expr.InvalidEntity }
	owner := e.Maker
	if mode <= 1 {
		// +0x18: the owner the create is given, the creating instance's host entity (+0xb0, which GetOwner 0xceffe0 reads
		// too), else the maker's own +0x18: up the made entities to the first entity no graph made here (the body whose
		// graph made the chain). Orisa's 0x0CCB n63 compares STUConfigVarGetProjectileOwner(orb, 0) with GetOwner (the body), so the
		// player's entity (Master) is not the answer. A body pet ends the walk as a player's body does: it hosts a hero's graphs,
		// whose GetOwner is the pet itself (Echo's copy of Sombra throws the Translocator from its own 0x0C19, and n8 begins the
		// translocate only while STUConfigVarGetProjectileOwner(#5875, 0) == GetOwner: walked on to Echo's parked body it never did).
		for i := 0; i < 64; i++ {
			maker := s.Get(owner)
			if maker == nil || maker.Body {
				break
			}
			owner = maker.Maker
		}
		if !valid(owner) {
			owner = e.Master
		}
	}
	return owner, valid(owner)
}

// heroOfNative is STUConfigVarGetEntityHero {m_entity}, the hero an entity plays (heroselect classHeroOf).
const heroOfNative = stuname.STUConfigVarGetEntityHero

// tagNative is STUConfigVarDoesEntityHaveTag, whether an entity carries a target tag.
const tagNative = stuname.STUConfigVarDoesEntityHaveTag

func (w *entityWorld) ownerLink(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	mode := data.Int(cfg[stuname.M_ownerType])
	id := w.entity.ID
	if instance != nil && cfg[stuname.M_projectileID] != nil {
		id = expr.ToEntity(instance.Evaluate(cfg[stuname.M_projectileID], nil))
	}
	owner, ok := w.set.OwnerLink(id, mode)
	if !ok {
		return nil, false
	}
	if !w.inWorld(owner) {
		// the id is looked up again (0xcd007f, vt+0x168): an entity gone from the world answers the invalid id (0xcd008e)
		return expr.Entity{ID: expr.InvalidEntity}, true
	}
	return expr.Entity{ID: owner}, true
}

// inWorld is whether an entity is still in the world: made here, or one the host runs components for or knows facts of.
func (w *entityWorld) inWorld(entity uint32) bool {
	if w.set.held(entity) != nil {
		return true
	}
	if host, ok := w.set.cfg.Host.(ComponentHost); ok && host.Component(entity) != nil {
		return true
	}
	if facts := w.relationFacts(); facts != nil {
		_, known := facts(entity)
		return known
	}
	return false
}

// Fact implements runtime.Asked: of the entity itself, the owner its pet component names, the body whose graph made it
// (through the made entities between).
func (w *entityWorld) Fact(class string, entity uint32, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	switch class {
	case expr.PossessionListClass:
		// STUConfigVarGetPrimaryAndCurrentPossessedEntities (stock 0xcf2ee0): a made entity's component 44 (possessionComponent: all three slots its pawn) lists its
		// pawn, one without it nothing; another entity as the host's facts say (driver.PossessionList); else not settled
		if e := w.set.held(entity); e != nil {
			if e.possessionComponent() != nil {
				return expr.Array{expr.Entity{ID: e.Pawn}}, true
			}
			return expr.Array{}, true
		}
		if h, ok := w.set.cfg.Host.(driver.PossessionFacts); ok {
			if facts, known := h.EntityFacts(entity); known {
				return driver.PossessionList(facts), true
			}
		}
		return nil, false
	case expr.ViewTargetClass:
		// STUConfigVarGetEntityViewTarget (0xCD47B0): component 44's view target, a made entity's its pawn (all its slots), the
		// invalid id for one without it (INFERRED, expr.ViewTargetClass); another entity as the host's facts say
		if e := w.set.held(entity); e != nil {
			if e.possessionComponent() != nil {
				return expr.Entity{ID: e.Pawn}, true
			}
			return expr.Entity{}, true
		}
		if h, ok := w.set.cfg.Host.(driver.PossessionFacts); ok {
			if facts, known := h.EntityFacts(entity); known {
				if facts.Player {
					return expr.Entity{ID: facts.ViewTarget}, true
				}
				return expr.Entity{}, true
			}
		}
		return nil, false
	case expr.EntityRedirectClass:
		// STUConfigVarGetCGLogicNonPlayerEntity (stock 0xce3a40, c22): a made entity's component 44 gives its pawn (all its slots), one without it itself
		// (expr); another entity with component 44 as the host's facts say
		if e := w.set.held(entity); e != nil {
			if e.possessionComponent() != nil {
				return expr.Entity{ID: e.Pawn}, true
			}
			return nil, false
		}
		if h, ok := w.set.cfg.Host.(driver.PossessionFacts); ok {
			if facts, known := h.EntityFacts(entity); known && facts.Player {
				if facts.Controlled != 0 {
					return expr.Entity{ID: facts.Controlled}, true
				}
				return expr.Entity{ID: facts.Pawn}, true
			}
		}
		return nil, false
	case expr.TeamClass:
		return w.entities().Team(entity)
	case expr.FilterClass:
		return w.entities().Answer(class, cfg, instance)
	case expr.PawnClass:
		return w.pawnOf(entity)
	case VelocityClass:
		return w.set.Velocity(entity) // a made entity's (Set.measure); unanswered for others
	case expr.HasHardPointClass:
		if instance == nil {
			return nil, false
		}
		hp, isAsset := instance.Evaluate(cfg["m_hardPoint"], nil).(expr.Asset)
		if !isAsset {
			return false, true
		}
		_, has := w.ModelNodeInWorld(entity, hp.GUID)
		return has, true
	case hardPointClass, bodyHardPointClass:
		// where a hard point of the entity's model is (CODE 0xCF5440 -> 0xD19970, as driver.BodyWorld answers it): the
		// Torbjörn turret controller's aim (0x0070 n31 m_dir) adds and takes away its pawn's hard point; unanswered it
		// was null, so the aim came back null (lv6). STUConfigVarGetEntityVisualHardPointPosition (CODE 0xCEBE60 -> 0xD21470) poses the same way: Junkrat's
		// Steel Trap 09BB n22/n25/n30 holds #431 = STUConfigVarGetEntityVisualHardPointPosition(#375[0], hard point) + (0, -0.5, 0), the place its jaws
		// (CosmeticEntity n13) and chain (STUStatescriptStateBeamEffect n31) are drawn from; unanswered, null + vector told every client 0,
		// so the caught target's trap and chain were drawn at the world's origin.
		if instance == nil {
			return nil, false
		}
		if hp, ok := instance.Evaluate(cfg["m_hardPoint"], nil).(expr.Asset); ok {
			if at, ok := w.ModelNodeInWorld(entity, hp.GUID); ok {
				return at, true
			}
		}
		return nil, false
	case hardPointForwardClass:
		// the way a hard point of the entity's model points (CODE 0xCD5480 -> 0xD19180 row 2, as driver.BodyWorld answers it)
		h, ok := w.set.cfg.Host.(HardPointForwardHost)
		if instance == nil || !ok {
			return nil, false
		}
		if hp, ok := instance.Evaluate(cfg["m_hardPoint"], nil).(expr.Asset); ok {
			if f, ok := h.HardPointForward(entity, hp.GUID); ok {
				return f, true
			}
		}
		return nil, false
	case hardPointYawClass:
		// the yaw of a hard point of the entity's model (CODE 0xCD00F0: 0xD20CD0's world matrix, row 2's atan2f(x, z) * 57.29578, the sibling of
		// 0xD21470 and the constant of yawClass): Junkrat's Steel Trap 09BB n23/n26/n29 holds #501 = this + 0 / 60 / -10, the jaws' turn on the
		// caught body; unanswered, null + the constant told every client that constant.
		h, ok := w.set.cfg.Host.(HardPointForwardHost)
		if instance == nil || !ok {
			return nil, false
		}
		if hp, ok := instance.Evaluate(cfg["m_hardPoint"], nil).(expr.Asset); ok {
			if f, ok := h.HardPointForward(entity, hp.GUID); ok {
				return expr.YawOfForward(f), true
			}
		}
		return nil, false
	case yawClass:
		// STUConfigVarGetEntityYaw of any entity (CODE 0xcf3510 -> 0xd23300, VERIFIED vq18/cv2): the entity's transform forward as
		// atan2f(x, z) * 57.29578 (0xd23a8b), float32 degrees in (-180, 180]; an entity the world has none of is unanswered.
		// A made entity is upright, turned by its yaw (as forwardAxisClass). Unanswered, the made entities' own graphs (09BB
		// at 15DE/103A, 11F2) read null (cn1 census: 30 reads)
		yaw, ok := w.set.Facing(entity)
		if !ok && w.set.cfg.Host != nil {
			_, yaw, ok = w.set.cfg.Host.Place(entity)
		}
		if !ok {
			return nil, false
		}
		return yawDegrees(yaw), true
	case pitchClass:
		// STUConfigVarGetEntityPitch of an entity with no view component (evaluator body 0xd1c220: view component 0xafb340 absent): the entity's world rotation
		// (parents applied, +0x288) as a matrix (0x13dbfc0, x y z w), row 2's y = 2(yz - wx), through the client's asin
		// polynomial (0x5c7970) times 57.29578 (0xd1c978), float32 degrees. A made entity's rotation is Entity.Rotation
		// (upright by its yaw: 0; tilted on a surface); a map entity's yaw-only place gives 0. Unanswered, the made
		// entities' own graphs (09BB at 15DE/103A, 11F2 n17/n18 SetVar #502) read null (cn3 census: 30 reads).
		if e := w.set.held(entity); e != nil {
			return rotationPitch(e.Rotation()), true
		}
		if w.set.cfg.Host != nil {
			if _, _, ok := w.set.cfg.Host.Place(entity); ok {
				return float64(0), true
			}
		}
		return nil, false
	case upAxisClass:
		// STUConfigVarGetEntityUpVector (CODE 0xcee410): it calls the transform function 0xd1b5e0 on the entity m_entity (the null id when
		// unset: no value) and answers row 1 of the matrix (var_38h = matrix +0x10; the forward axis 0xccdd80 takes +0x20,
		// the left axis 0xce8460 +0x00): the entity's up axis, its rotation applied to (0, 1, 0). A made entity's rotation is
		// Entity.Rotation (its surface normal for a mine stuck to a wall); a map entity's yaw-only place is upright.
		// Unanswered, Junkrat's mine 096B n52 (knock direction -STUConfigVarGetEntityUpVector(owner), origin owner + 0.2 * it) read null.
		if e := w.set.held(entity); e != nil {
			return rotationAxis(e.Rotation(), 1), true
		}
		if w.set.cfg.Host != nil {
			if _, _, ok := w.set.cfg.Host.Place(entity); ok {
				return expr.Vec3{Y: 1}, true
			}
		}
		return nil, false
	case placeOfClass:
		// STUConfigVarGetProjectileLogicalPosition {m_projectileID}: its place, as STUConfigVarGetEntityPosition (expr.entityFacts): Position's, for an entity this world or the host has
		if place, ok := w.set.Place(entity); ok {
			return place, true
		}
		if w.set.cfg.Host != nil {
			if place, _, ok := w.set.cfg.Host.Place(entity); ok {
				return place, true
			}
		}
		return nil, false
	case knockScaleClass:
		// STUConfigVarGetEntityKnockbackScalar (CODE 0xCDAD70): the mover's +0x4DC of ANY entity, 1.0 for a null or unheld one and one with no such component (0xCDB0CA)
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.KnockScale != nil {
				return expr.F32(*f.KnockScale), true
			}
		}
		return expr.F32(1), true
	case speedScaleClass:
		// STUConfigVarGetEntityVisualMovementSpeedScalar (CODE 0xCD3570): the mover's +0x4D8, 1.0 for a held entity with none (0xCD38B5), 0.0 for an id that names none (0xCD38E3): never null
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				if f.SpeedScale != nil {
					return expr.F32(*f.SpeedScale), true
				}
				return expr.F32(1), true
			}
		}
		if w.inWorld(entity) {
			return expr.F32(1), true
		}
		return expr.F32(0), true
	case expr.TeamlessSpectatorClass:
		// CODE 0xCEC6C0 -> 0xC1ECD0: the filter word has bit 28 and no team bit; no filter component: false; no entity: no value
		if word, known := w.entities().Word(entity); known {
			return word&runtime.SpectatorBit != 0 && runtime.TeamOf(word) == -1, true
		}
		if w.inWorld(entity) {
			return false, true
		}
		return nil, true
	case expr.ParticipantSlotClass:
		// CODE 0xCF2120 (expr.ParticipantSlotClass): component 74's slot byte, -1 for a held entity without it, no value otherwise
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				if f.Slot != nil {
					return *f.Slot, true
				}
				return -1, true
			}
		}
		if w.inWorld(entity) {
			return -1, true
		}
		return nil, true
	case expr.GravityClass:
		// CODE 0xCE3EB0 (expr.GravityClass): the mover's gravity vector, (0, -10, 0) for no entity or one with no mover
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				return expr.GravityOf(f.GravityScale), true
			}
		}
		return expr.GravityOf(nil), true
	case expr.HeadAimClass:
		// CODE 0xD15800 (driver.EntityFacts.HeadAim): the aim updater's direction, else the zero vector
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.HeadAim != nil {
				return *f.HeadAim, true
			}
		}
		return expr.Vec3{}, true
	case viewDirectionClass, aimForwardClass:
		// STUConfigVarGetEntityFacingVector of a made entity (0xcc94d0 -> 0xd18780; no view component: its rotated +Z, as PitchDegrees reads its
		// row 2. INFERRED, 0xd18780 not read to its end). Unanswered, Dragonstrike's 0BA6 n10 read its arrow's direction as
		// null, the dragons' 0132 #433: they stayed where the arrow ended.
		if e := w.set.held(entity); e != nil {
			q := e.Rotation()
			x, y, z, qw := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
			return expr.Vec3{X: expr.F32(2 * (x*z + qw*y)), Y: expr.F32(2 * (y*z - qw*x)), Z: expr.F32(1 - 2*(x*x+y*y))}, true
		}
		// a body or a bot (the client's view component, else its movement transform's +Z), a placed entity (upright by its yaw): a made entity's graph asks them
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				if f.View != nil {
					return *f.View, true
				}
				if f.Yaw != nil {
					return expr.Vec3{X: expr.F32(math.Sin(*f.Yaw)), Z: expr.F32(math.Cos(*f.Yaw))}, true
				}
			}
		}
		if w.set.cfg.Host != nil {
			if _, yaw, ok := w.set.cfg.Host.Place(entity); ok {
				return expr.Vec3{X: expr.F32(math.Sin(yaw)), Z: expr.F32(math.Cos(yaw))}, true
			}
		}
		return nil, false
	case eyeClass:
		// STUConfigVarGetEntityHeadPos (CODE 0xCE47D0 -> 0xD1A410): of ANY entity the world holds, row 3 of its transform plus row 1 times 0xD9F3F0's height: the
		// mover's eye, 1.55 with no mover. Unanswered it was null: null + vector is 0.
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.Place != nil && f.Eye != nil {
				return expr.Vec3{X: expr.F32(f.Place[0]), Y: expr.F32(f.Place[1] + *f.Eye), Z: expr.F32(f.Place[2])}, true
			}
		}
		if at, ok := w.set.EyeOf(entity); ok {
			return at, true
		}
		if w.set.cfg.Host != nil {
			if p, _, ok := w.set.cfg.Host.Place(entity); ok {
				return expr.Vec3{X: p.X, Y: expr.F32(p.Y + defaultEyeHeight), Z: p.Z}, true
			}
		}
		return nil, false
	case movePitchClass:
		// STUConfigVarGetEntityVisualPitchInDegrees (CODE 0xCDBA20): the pitch of its movement state in degrees; no entity or no movement component: 0.0 (0xCDBD56)
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.Pitch != nil {
				return expr.F32(expr.F32(float64(int16(*f.Pitch))*9.5873802e-5) * 57.29578), true
			}
		}
		return 0.0, true
	case turnClass:
		// STUConfigVarGetEntityVisualYawInDegrees (CODE 0xCD4990): the yaw of its movement transform in degrees; no entity or no movement component: 0.0 (0xCD4CC6)
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.Yaw != nil {
				return yawDegrees(*f.Yaw), true
			}
		}
		return 0.0, true
	case expr.PrimaryPossessorClass:
		// 0xCC80B0 -> 0xD14700: no component 86 (a made entity, a body; a bot's is HYPOTHESIS as driver.BodyWorld): false, as for an entity not held
		return false, true
	case onFireClass:
		// CODE 0xCD2370 -> 0xDA6910: the player record of the entity (component 43 or 44), +0x1D2. A made entity has neither: no value, null as here.
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.OnFire != nil {
				return *f.OnFire, true
			}
		}
		return nil, true
	case forwardAxisClass, leftAxisClass:
		// rows 2 and 0 of the entity's transform (0xccdd80 / 0xce8460 -> 0xd1b5e0), as the up axis above reads row 1 of it: a made entity's
		// whole rotation (a mine on a wall, an aimed arrow). Another entity's place holds a yaw alone, upright (0x0070 n31's aim reads its pawn's).
		if v, held := w.set.Axis(entity, class == forwardAxisClass); held {
			return v, true
		}
		yaw, ok := w.set.Facing(entity)
		if !ok && w.set.cfg.Host != nil {
			_, yaw, ok = w.set.cfg.Host.Place(entity)
		}
		if !ok {
			return nil, false
		}
		s, c := math.Sin(yaw), math.Cos(yaw)
		if class == forwardAxisClass {
			return expr.Vec3{X: expr.F32(s), Y: 0, Z: expr.F32(c)}, true
		}
		return expr.Vec3{X: expr.F32(c), Y: 0, Z: expr.F32(-s)}, true
	}
	if class == expr.CharacterMoverClass {
		// STUConfigVarDoesEntityHaveCharacterMoverComponent: whether the entity carries component 31, the character mover's (0xcf3cb0 -> 0x182c470 with 0x1f); a
		// made entity carries it when the client builds its definition with it (clientcomp.Created)
		if e := w.set.held(entity); e != nil {
			return clientcomp.Created(e.Record.Components, clientcomp.CharacterMover), true
		}
		if host, ok := w.set.cfg.Host.(ComponentsHost); ok {
			if classes, known := host.ComponentsOf(entity); known {
				return clientcomp.Created(classes, clientcomp.CharacterMover), true
			}
		}
		return nil, false
	}
	if class == expr.HumanControlledClass {
		// a made entity has no player record (0xDA6910 gives none: false); another as the host's facts say
		if e := w.set.held(entity); e != nil {
			return false, true
		}
		if human, known := driver.HumanControlled(entity, w.relationFacts()); known {
			return human, true
		}
		return nil, false
	}
	if class == aiComponentClass {
		// STUConfigVarIsEntityAIBot {m_controllerEntity}: whether the entity carries component 0x5C (0xbc1d30), an AI controller's. A made entity
		// carries it when the client builds its definition with it (clientcomp, the client's tables); a body or bot the host
		// knows is answered by its facts (EntityFacts.Bot, as driver.BodyWorld). Unanswered, the turret's 1689 n24/n27
		// range read null (tt13 census item 2).
		if e := w.set.held(entity); e != nil {
			return slices.ContainsFunc(e.Record.Components, func(c string) bool { return clientcomp.Builds(c, 0x5C) }), true
		}
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				return f.Bot, true
			}
		}
		return nil, false
	}
	if class == expr.AIUnflaggedClass {
		if e := w.set.held(entity); e != nil {
			return e.Record.AIUnflagged(), true
		}
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				return f.AIUnflagged, true
			}
		}
		return nil, false
	}
	if class == controllerClass {
		// the entity that controls another (component 44, as driver.BodyWorld answers it from the match's facts): Ice Wall
		// piece 0x636 n44 tests STUConfigVarGetEntityExists(STUConfigVarGetPrimaryPossessorEntity(#8117 = Mei's body)) at its begin and on false kills itself with n3
		// (999999 sourced from itself); unanswered it was the null entity, so every piece died at spawn once the damage
		// taken filters tested the package's own source (mw11)
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known {
				return expr.Entity{ID: f.Controller}, true
			}
		}
		return nil, false
	}
	if class == expr.VelocityClass {
		// stock 0xcf28b0 -> 0xd1fd80 always writes a vector: the mover's velocity of an entity the host moves (its facts),
		// else (0,0,0) (no entity, or one without a mover, as a made entity is). Unanswered, Ashe's B.O.B. 25C3, the RIP-Tire
		// 039C and Sigma's 18B7 read null (me10)
		if facts := w.relationFacts(); facts != nil {
			if f, known := facts(entity); known && f.Velocity != nil {
				v := f.Velocity
				return expr.Vec3{X: expr.F32(v[0]), Y: expr.F32(v[1]), Z: expr.F32(v[2])}, true
			}
		}
		return expr.Vec3{}, true
	}
	if class == bodiesClass {
		// stock 0xce2e40 answers every script: the players' bodies (m_alwaysGetPrimaryBody 0 the body each controls, 1 each one's hero).
		// Unanswered here, Symmetra's entrance 0x26F2 (0x157D n44 tracks them, n43 plays 0x163E on them, n24 sends them the
		// message 0xB7) reached no body (tp1)
		host, ok := w.set.cfg.Host.(BodiesHost)
		if !ok {
			return nil, false
		}
		hero := false
		if instance != nil {
			hero = expr.Truthy(instance.Evaluate(cfg[stuname.M_alwaysGetPrimaryBody], nil))
		}
		var all expr.Array
		for _, b := range host.PlayerBodies(hero) {
			all = append(all, expr.Entity{ID: b})
		}
		return all, true
	}
	if class == stuname.STUConfigVarGetRulesetHealthScalar {
		if h, ok := w.set.cfg.Host.(HealthScaleHost); ok {
			return h.HealthScaleOf(entity)
		}
		return nil, false
	}
	if class == petOwnerClass {
		// stock 0xce2cf0 -> 0xd1bee0 answers every entity, itself too: component 72 +0xd8 (a made entity's master, the
		// player, as component 72 goes to the clients), else the null entity (dq16). Asked of itself it was the body whose
		// graph made it, so Symmetra's entrance 0x26F2 read STUConfigVarGetPrimaryPossessedEntity(GetPetMaster(self)).id(1624) (157D n78) as the
		// pawn of her body, null, and never had its exit (lv8; D.Va's mech reads the pilot the same way, dva.md 0x276 n94)
		if e := w.set.held(entity); e != nil {
			return expr.Entity{ID: e.Master}, true
		}
		return expr.Entity{}, true
	}
	return nil, false
}

// aiComponentClass is STUConfigVarIsEntityAIBot {m_controllerEntity}: whether the entity carries component 0x5C (an AI controller).
const aiComponentClass = stuname.STUConfigVarIsEntityAIBot

// bodiesClass is STUConfigVarGameParticipantsBodyList (0xce2e40): the entities of the players' bodies, in the order the match keeps its players.
const bodiesClass = stuname.STUConfigVarGameParticipantsBodyList

// BodiesHost is a Host that lists the players' bodies (STUConfigVarGameParticipantsBodyList): with hero, each player's hero, else the body each
// controls. A Host that is not one leaves the class unanswered in a made entity's script.
type BodiesHost interface {
	PlayerBodies(hero bool) []uint32
}

// PawnHost is a Host that knows which body a player's entity possesses now (0: none); known is false for an entity its world does not
// have. Under a Host that is not one no player is known.
type PawnHost interface {
	Pawn(entity uint32) (pawn uint32, known bool)
}

// pawnOf answers STUConfigVarGetPrimaryPossessedEntity (0xcedbd0): a made entity's own pawn, which a made controller has, and for an
// entity of the world the PawnHost's answer; false when neither knows the entity.
func (w *entityWorld) pawnOf(entity uint32) (expr.Value, bool) {
	if e := w.set.held(entity); e != nil {
		return expr.Entity{ID: e.Pawn}, true // a controller's pawn (MakeEntity), else none
	}
	if entity == w.entity.ID {
		return expr.Entity{ID: w.entity.Pawn}, true
	}
	if host, ok := w.set.cfg.Host.(PawnHost); ok {
		if pawn, known := host.Pawn(entity); known {
			return expr.Entity{ID: pawn}, true
		}
	}
	return nil, false
}

// petOwnerClass is STUConfigVarGetPetMaster {m_petEntity}: the owner an entity's pet component names.
const petOwnerClass = expr.PetOwnerClass

// named is the entity a native config var names (m_entity); an unset m_entity is the null id, not the asking entity
// (expr.NoEntityAnswer; dq16).
func (w *entityWorld) named(cfg expr.Config, instance *runtime.Instance) uint32 {
	if cfg["m_entity"] == nil {
		return expr.InvalidEntity
	}
	if instance == nil {
		return w.entity.ID
	}
	return expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
}

// MakeEntity implements nodes.EntityMaker: an entity a made entity's graph makes.
func (w *entityWorld) MakeEntity(m nodes.Making) (uint32, bool) { return w.set.MakeEntity(m) }

// ReleaseEntity implements nodes.EntityMaker.
func (w *entityWorld) ReleaseEntity(maker, entity uint32) { w.set.ReleaseEntity(maker, entity) }

func (w *entityWorld) StartPetScripts(entity uint32) { w.set.StartPetScripts(entity) }

// DestroyEntity implements nodes.EntityDestroyer: its graphs destroy a made entity, their own one among them.
func (w *entityWorld) DestroyEntity(owner, entity uint32) { w.set.DestroyEntity(owner, entity) }

// HasComponent implements nodes.ComponentWorld for the made entities, from their definitions.
func (w *entityWorld) HasComponent(entity uint32, class string) bool {
	e := w.set.held(entity)
	return e != nil && e.Record.Has(class)
}

// AimsWeapon implements nodes.WeaponTableWorld: whether the controller's targeting component (STUAITargetingComponent,
// STUAITargetingComponent) holds the weapon in the channel. Its table (+0x158, looked in by 0xC82000) maps a channel to the
// weapon records of the channel; the server seeds it from m_initialFireControls, one record per entry, the
// entry's m_targetingID its channel and m_weaponID its weapon. INFERRED, the key: the table keeps
// one target per channel (+0x30 of its value, read by 0xBC8740) and a list of weapons, and m_targetingID is the entry's field
// that several weapons share (the hero AI's 0x23A and 0x250 both 0), m_statescriptWeaponAimID being one per weapon. false
// for known when the entity has no targeting component.
func (w *entityWorld) AimsWeapon(controller uint32, channel int, weapon uint64) (holds, known bool) {
	if w.set == nil {
		return false, false
	}
	e := w.set.held(controller)
	if e == nil || e.Record.ComponentFields[fireControlClass] == nil {
		return false, false
	}
	for _, item := range data.Lst(e.Record.ComponentFields[fireControlClass]["m_initialFireControls"]) {
		entry := data.Obj(item)
		if data.Int(entry["m_targetingID"]) == channel && data.GUID(entry["m_weaponID"]) == weapon {
			return true, true
		}
	}
	return false, true
}

// ControllerOf implements nodes.ComponentWorld and runtime.Controlled: who controls an entity (component 43, the controller
// evaluator STUConfigVarGetEntityController and the local player's controller STUConfigVarGetLocalPlayer), as the host says (Config.Controllers), so a made
// entity's graphs read the same controllers as the bodies' graphs (driver.Config.Controllers): 0 for a body its player
// possesses away from, the player's entity for the pet that took the controls. false for an entity the host says nothing of
// (and with no host answer), which the evaluator reads as the entity itself.
func (w *entityWorld) ControllerOf(entity uint32) (uint32, bool) {
	if w.set == nil {
		return 0, false
	}
	if w.set.cfg.Controllers != nil {
		if c, known := w.set.cfg.Controllers(entity); known {
			return c, true
		}
	}
	// a made pawn is controlled by the controller its definition made (makeController; component 43): Sentry Turret's beam
	// 0x1590 n7 asks F7262B36(self) for the controller 0x0256 whose fire control holds the target
	if c := w.set.controllerOf(entity); c != nil {
		return c.ID, true
	}
	return 0, false
}

// RayHost is a Host that casts a made entity's rays as it casts a body's: the map (and, with a filter asset, the entities)
// along the line (nodes.RayCaster), and the bodies and made entities a ray's own filter takes (nodes.FilteredRayWorld).
type RayHost interface {
	CastRay(q nodes.RayQuery) nodes.RayResult
	RayEntities(s *runtime.State, q nodes.RayQuery, limit float64) (uint32, float64, bool)
}

// CastRay implements nodes.RayCaster through the host (RayHost); Ran false when it casts none.
func (w *entityWorld) CastRay(q nodes.RayQuery) nodes.RayResult {
	if q.Nav && w.entity.ai != nil {
		if pawn := w.set.held(w.entity.Pawn); pawn != nil && pawn.script != nil {
			return pawn.script.World.CastRay(q)
		}
	}
	if h, ok := w.set.cfg.Host.(RayHost); ok {
		return h.CastRay(q)
	}
	return nodes.RayResult{}
}

// RayEntities implements nodes.FilteredRayWorld through the host (RayHost): a made entity's TrackRay (Sentry Turret's beam
// 0x1590 n9, whose filter names no asset) meets bodies as a body's does.
func (w *entityWorld) RayEntities(s *runtime.State, q nodes.RayQuery, limit float64) (uint32, float64, bool) {
	if h, ok := w.set.cfg.Host.(RayHost); ok {
		return h.RayEntities(s, q, limit)
	}
	return 0, 0, false
}

// HardPointHost is a Host that places a node (a bone or a hard point, by its whole id) of an entity's model in the world.
type HardPointHost interface {
	HardPoint(entity uint32, node uint64) (expr.Vec3, bool)
}

// HardPointForwardHost is a Host that knows the way a node's +z axis of an entity's model points in the world.
type HardPointForwardHost interface {
	HardPointForward(entity uint32, node uint64) (expr.Vec3, bool)
}

// ModelNodeInWorld implements nodes.NodeLocator through the host (HardPointHost); false when it places none.
func (w *entityWorld) ModelNodeInWorld(entity uint32, node uint64) (expr.Vec3, bool) {
	if w.set == nil {
		return expr.Vec3{}, false
	}
	if h, ok := w.set.cfg.Host.(HardPointHost); ok {
		return h.HardPoint(entity, node)
	}
	return expr.Vec3{}, false
}

// FireTarget implements runtime.FireTargeted: a made controller's engaged target (engage) in a fire-control slot
// (m_targetingID of STUStatescriptStateAimBase, the field STUConfigVarGetAITarget asks the slot by); no entity for an empty
// slot; false for an entity that is no made controller (expr.FireTargetClass).
func (w *entityWorld) FireTarget(entity uint32, slot int) (uint32, bool) {
	if w.set == nil {
		return 0, false
	}
	return w.set.FireTarget(entity, slot)
}

// FireTarget is a made controller's target in a fire-control slot (entityWorld.FireTarget).
func (s *Set) FireTarget(entity uint32, slot int) (uint32, bool) {
	c := s.held(entity)
	if c == nil || c.gone || c.ai == nil {
		return 0, false
	}
	return c.targets.in(slot), true
}

// AIRecord implements runtime.AIRecorded: a made controller's AI fire control holds a record of the target it engages
// (engage) and of no other, target 0 asking for any (HYPOTHESIS, as match's botBrain.aiRecord: the records' writer is not in the client); false for
// an entity that is no made controller with an AI (expr.AIRecordAsker).
func (w *entityWorld) AIRecord(entity, target uint32) (bool, bool) {
	if w.set == nil {
		return false, false
	}
	c := w.set.held(entity)
	if c == nil || c.gone || c.ai == nil {
		return false, false
	}
	if c.ai.Perceives() {
		if target == 0 {
			records, _ := c.ai.Records()
			return len(records) > 0, true
		}
		_, held := c.ai.Record(target)
		return held, true
	}
	return c.target != 0 && (target == 0 || target == c.target), true
}

// AIRecords implements runtime.AITables: a made controller's table (driver.AIEngine.Records) once its engine perceives.
func (w *entityWorld) AIRecords(controller uint32) ([]expr.AITargetRecord, expr.Vec3, bool, bool) {
	if w.set == nil {
		return nil, expr.Vec3{}, false, false
	}
	c := w.set.held(controller)
	if c == nil || c.gone || c.ai == nil || !c.ai.Perceives() {
		return nil, expr.Vec3{}, false, false
	}
	records, pawn := c.ai.Records()
	return records, pawn, w.set.byID[c.Pawn] != nil, true
}

// controllerOf is the living made controller that plays a pawn; nil for none.
func (s *Set) controllerOf(pawn uint32) *Entity {
	if pawn == 0 {
		return nil
	}
	for _, c := range s.list {
		if !c.gone && c.Pawn == pawn {
			return c
		}
	}
	return nil
}

// ControllerOf gives the controller made for this pawn's definition.
func (s *Set) ControllerOf(pawn uint32) (uint32, bool) {
	if c := s.controllerOf(pawn); c != nil {
		return c.ID, true
	}
	return 0, false
}

// The transform facts a made entity's graphs ask of an entity (expr asked classes): a hard point's place, the forward and
// the left axis.
const (
	hardPointClass = stuname.STUConfigVarGetEntityHardPointPosition
	// bodyHardPointClass is STUConfigVarGetEntityVisualHardPointPosition, as hardPointClass (driver.bodyHardPointClass).
	bodyHardPointClass = stuname.STUConfigVarGetEntityVisualHardPointPosition
	// hardPointForwardClass is STUConfigVarGetEntityHardPointZAxis: the way such a hard point's +z axis points.
	hardPointForwardClass = stuname.STUConfigVarGetEntityHardPointZAxis
	// placeOfClass is STUConfigVarGetProjectileLogicalPosition, knockScaleClass STUConfigVarGetEntityKnockbackScalar, speedScaleClass STUConfigVarGetEntityVisualMovementSpeedScalar, aimForwardClass STUConfigVarGetEntityVisualFacingVector.
	placeOfClass    = stuname.STUConfigVarGetProjectileLogicalPosition
	knockScaleClass = stuname.STUConfigVarGetEntityKnockbackScalar
	speedScaleClass = stuname.STUConfigVarGetEntityVisualMovementSpeedScalar
	aimForwardClass = stuname.STUConfigVarGetEntityVisualFacingVector
	// eyeClass is STUConfigVarGetEntityHeadPos: an entity's eye; movePitchClass STUConfigVarGetEntityVisualPitchInDegrees and turnClass STUConfigVarGetEntityVisualYawInDegrees its movement state's pitch and yaw;
	// onFireClass STUConfigVarHasHighlightStat: whether its player is On Fire.
	eyeClass       = stuname.STUConfigVarGetEntityHeadPos
	movePitchClass = expr.MovePitchClass
	turnClass      = stuname.STUConfigVarGetEntityVisualYawInDegrees
	onFireClass    = stuname.STUConfigVarHasHighlightStat
	// defaultEyeHeight is 0xD9F3F0's height with no mover (0x2613564).
	defaultEyeHeight = 1.55
	// hardPointYawClass is STUConfigVarGetEntityVisualHardPointZAxisYaw: the yaw of that axis, in degrees.
	hardPointYawClass = stuname.STUConfigVarGetEntityVisualHardPointZAxisYaw
	forwardAxisClass  = stuname.STUConfigVarGetEntityForwardVector
	// viewDirectionClass is STUConfigVarGetEntityFacingVector: an entity's facing as a direction.
	viewDirectionClass = stuname.STUConfigVarGetEntityFacingVector
	// yawClass is STUConfigVarGetEntityYaw: an entity's yaw in degrees.
	yawClass = stuname.STUConfigVarGetEntityYaw
	// pitchClass is STUConfigVarGetEntityPitch: an entity's pitch in degrees (0xd1c220).
	pitchClass    = stuname.STUConfigVarGetEntityPitch
	leftAxisClass = stuname.STUConfigVarGetEntityLeftVector
	// upAxisClass is STUConfigVarGetEntityUpVector: row 1 of an entity's transform (0xcee410 -> 0xd1b5e0), its up axis.
	upAxisClass = stuname.STUConfigVarGetEntityUpVector
)

// controllerClass is STUConfigVarGetPrimaryPossessorEntity {m_entity}, the entity that controls an entity (component 44's possessor).
const controllerClass = stuname.STUConfigVarGetPrimaryPossessorEntity

var _ nodes.Placer = (*entityWorld)(nil)

// MadeMover is a Host that puts a made entity that is no body elsewhere when a graph teleports it, and tells the clients'
// copies of it; it returns where the entity now is (the host may settle it onto what is below the place).
type MadeMover interface {
	MoveMade(e *Entity, to expr.Vec3) (expr.Vec3, bool)
}

// MadeFlier is a Host that moves a made entity that is no body on a flight with no hover height, a step with no jump: it
// returns where the entity now is (settled as MoveMade settles it), and the clients' copies go on from their last record.
type MadeFlier interface {
	FlyMade(e *Entity, to expr.Vec3) expr.Vec3
}

// Stands implements nodes.Placer: where a made entity is, or where the host has an entity.
func (w *entityWorld) Stands(entity uint32) (expr.Vec3, bool) {
	if entity == w.entity.ID {
		return w.entity.Position, true
	}
	if place, ok := w.set.Place(entity); ok {
		return place, true
	}
	if host := w.set.cfg.Host; host != nil {
		if place, _, ok := host.Place(entity); ok {
			return place, true
		}
	}
	return expr.Vec3{}, false
}

// MovementOf implements nodes.MovementWorld: the movement state of a made body (its mover after the frame's step,
// Entity.Movement). A made controller's TrackMovement reads its pawn's (0x1158 n19: m_entity GetPrimaryPossessedEntity of
// GetOwner, outputs #417 in the air and #545 on the ground, whose rise opens the Assassin's attack through #14659); the
// client's 0xd3d420 reads the mover of whatever entity m_entity names. Before, the world answered no movement and those
// outputs were never written.
func (w *entityWorld) MovementOf(entity uint32) (nodes.Movement, bool) {
	if e := w.set.held(entity); e != nil {
		now, _, ok := e.Movement()
		return now, ok
	}
	return nodes.Movement{}, false
}

// TrackedMovementOf implements nodes.TrackedMovementWorld: a made body's state before its frame's step (the newest entry of
// its mover's ring while the frame's graphs run).
func (w *entityWorld) TrackedMovementOf(entity uint32) (nodes.Movement, bool) {
	if e := w.set.held(entity); e != nil {
		_, tracked, ok := e.Movement()
		return tracked, ok
	}
	return nodes.Movement{}, false
}

// Teleport implements nodes.Placer for the made entities that are no body: a TeleportTo of a made entity's graph that
// moves one (Symmetra's teleporter search runs 0x15F5 on a turret on the entrance, #7614e from 0x157F st14, and 0x1647
// pos1 puts it at the exit; main's combat.MoveThrown, INFERRED there). Before, the class had no model in a made entity's
// world and only followed its out plug: the turret stayed on the entrance. A body (a pet with a mover) and an entity of
// the host are not moved here.
func (w *entityWorld) Teleport(entity uint32, to expr.Vec3) bool {
	e := w.set.held(entity)
	if e == nil || e.Body {
		return false
	}
	if mover, ok := w.set.cfg.Host.(MadeMover); ok {
		at, moved := mover.MoveMade(e, to)
		if moved {
			e.Position, e.Displaced, e.placed = at, true, true
		}
		return moved
	}
	e.Position, e.Displaced, e.placed = to, true, true
	return true
}

// Fly implements nodes.Flier for the made entities that are no body: a flight's step (Sigma's barrier, 0x1A2A n22), as
// Teleport moves the entity but with no jump, so the clients blend the entity's records (the client samples the two records
// around its render time, MoveRing_sample_at_time 0xC5BEE0, and a changed break counter starts that history over). A
// hovering flight keeps its own height over the ground (nodes.aiFly's m_hoverHeight); one with settle takes the host's
// settle (MadeFlier).
func (w *entityWorld) Fly(entity uint32, to expr.Vec3, settle bool) bool {
	e := w.set.held(entity)
	if e == nil || e.Body {
		return false
	}
	if flier, ok := w.set.cfg.Host.(MadeFlier); ok && settle {
		to = flier.FlyMade(e, to)
	}
	e.Position, e.Displaced, e.placed = to, true, true
	return true
}

// Slide implements nodes.Slider for the made entities that are no body.
func (w *entityWorld) Slide(entity uint32, to expr.Vec3) bool {
	e := w.set.held(entity)
	if e == nil || e.Body {
		return false
	}
	e.Position, e.Displaced, e.placed = to, true, true
	return true
}

// rotationPitch is 0xd1c220's fallback for a rotation (x, y, z, w): asin(2(yz - wx)) in degrees, as the client's float32
// matrix (0x13dbfc0: element 9 = 2yz - 2wx, no sign masks on either term) and asin polynomial (0x5c7970) give it.
// rotationAxis is row i of the client's matrix of the rotation q (x, y, z, w): the image of the unit axis i, float32 as
// the client's quaternion-to-matrix (row 2's y is 2(yz - wx), as rotationPitch reads it).
func rotationAxis(q [4]float32, i int) expr.Vec3 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	f := expr.F32
	switch i {
	case 0:
		return expr.Vec3{X: f(1 - 2*(y*y+z*z)), Y: f(2 * (x*y + w*z)), Z: f(2 * (x*z - w*y))}
	case 1:
		return expr.Vec3{X: f(2 * (x*y - w*z)), Y: f(1 - 2*(x*x+z*z)), Z: f(2 * (y*z + w*x))}
	}
	return expr.Vec3{X: f(2 * (x*z + w*y)), Y: f(2 * (y*z - w*x)), Z: f(1 - 2*(x*x+y*y))}
}

func rotationPitch(q [4]float32) float64 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	m := expr.F32(expr.F32(y*expr.F32(z+z)) - expr.F32(w*expr.F32(x+x)))
	return expr.F32(float64(clientmath.AsinPoly(float32(m))) * float64(float32(57.29578)))
}

// HeroBody implements runtime.HeroRoster through the host: a hero record's m_gameplayEntity (+0x28), which the client's
// STUConfigVarGetHeroGameplayEntityDef answers for a made entity's graphs as for any other (0xce7b80 -> 0xcb7090). A host that does not hold the
// roster does not know.
func (w *entityWorld) HeroBody(hero uint64) (uint64, bool) {
	if r, ok := w.set.cfg.Host.(runtime.HeroRoster); ok {
		return r.HeroBody(hero)
	}
	return 0, false
}

// RosterHeroes implements runtime.HeroRoster through the host.
func (w *entityWorld) RosterHeroes() (expr.Array, bool) {
	if r, ok := w.set.cfg.Host.(runtime.HeroRoster); ok {
		return r.RosterHeroes()
	}
	return nil, false
}

// WorldType is the type of a made entity's world (the world census of package script/census reads its methods).
func WorldType() reflect.Type { return reflect.TypeOf((*entityWorld)(nil)) }
