// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The bodies a hit meets, by its relation bytes and its own filter, after commit c6a7e5c6
// (combat/allies.go, targets.go reachable).

// meetBody is a body a shot or a projectile may meet: an enemy, or an ally the hit has something for.
type meetBody struct {
	Target
	ally bool
}

// meetable are the living bodies a shooter's hit meets: the enemies when its impact reaches them (Reach.Enemies, the schema's
// default; 17 of the install's 105 impacts, the placed and thrown things, reach none) that are not phased (status.go), the allies
// when allies says so (shotMeetsAllies for a shot, Contact.MeetsAllies for a projectile) and they are not phased from their allies
// (phasedFromAllies), never the shooter's own, each passing the impact's own filter (passesImpactFilter). A nil hit meets the
// enemies. all is the list of targets they are taken from. They are added to found.
func (c *Combat) meetable(found []meetBody, all []Target, shooter Combatant, hit *HitDef, allies bool) []meetBody {
	enemies := hit == nil || hit.Reach.Enemies
	for _, t := range all {
		if sameShooter(t, shooter) || c.vitalsOf(t).Dead() {
			continue
		}
		ally := c.allied(shooter, t)
		if (ally && !allies) || (!ally && !enemies) || c.phasedTo(t, ally) || (hit != nil && !c.passesImpactFilter(hit, shooter, t)) {
			continue
		}
		found = append(found, meetBody{Target: t, ally: ally})
	}
	return found
}

// BodySweeper is an arena that knows whether a projectile's sweep with a cast filter asset meets a body's shapes, and whether it
// tests an entity's hit volumes.
type BodySweeper interface {
	SweepMeetsBody(filter uint64) bool
	SweepMeetsVolumes(filter uint64) bool
}

// bouncesOffEnemies are the enemy bodies a volley with the bounce block's entity byte meets though its impact does not reach them (Reach.Enemies clear: Steel Trap
// 0x09BA n7, Concussion Mine 0x096A n13, the Translocator's 0x0C19 n7). CODE: the client's sweep does not read the record's +0x7B
// and its contact goes by the sweep's cast filter (spawn record +0xC8, m_rayCastType, else the default 0x...02) and then
// evaluates only the impact filter's condition (none: passes), so a tag list on the filter (m_rejectTargetTags 0x36F) does not stop it. The hit deals nothing here
// (rocketDamage): the byte's reading for damage stays Reach's. The enemy's made entities (a shield, a turret) are met by the same rule where the filter tests
// their hit volumes, what a shot meets of a shield: the Steel Trap's and the Concussion Mine's (0x...02) and the thrown turret's (0x...130, 0x...131). The
// Biotic Orbs' (0x...120, 0x...121), the Translocator's (0x...113, 0x...114) and Halt's (0x...12A) do not test them, and players say the Orbs and Halt fly
// through a shield (issue 692). INFERRED: that the sweep's physics query returns the bodies whose proxies pass the filter's pair test. The
// entries a RayCast decides a body by (Match.castMeetsBody) are not its rule: they ignore a body for the default 0x...02, which every Pharah rocket hits bodies with.
func (c *Combat) bouncesOffEnemies(r *Rocket, all []Target) []meetBody {
	if r.Direct == nil || r.Direct.Reach.Enemies || r.Flight.Bounce == nil || !r.Flight.Bounce.Entity {
		return nil
	}
	sweeper, ok := c.cfg.Arena.(BodySweeper)
	if !ok || !sweeper.SweepMeetsBody(r.Filter) {
		return nil
	}
	var found []meetBody
	for _, t := range all {
		if sameShooter(t, r.Shooter) || c.vitalsOf(t).Dead() || c.allied(r.Shooter, t) || c.phased(t) {
			continue
		}
		if !c.passesImpactFilter(r.Direct, r.Shooter, t) {
			continue
		}
		found = append(found, meetBody{Target: t})
	}
	if !sweeper.SweepMeetsVolumes(r.Filter) {
		return found
	}
	meets := *r.Direct
	meets.Reach.Enemies = true
	return c.meetableMade(found, r.Shooter, &meets, false, r.Filter)
}

// madeAppender is a MadeTargeter that adds its answer to a list the caller has.
type madeAppender interface {
	AppendMadeTargets(found []Target, filter uint64, caster uint32) []Target
}

// meetableMade are the made entities with health a shooter's hit meets at their model's shapes (MadeTargeter), by the same
// rules as meetable, the ones the cast filter asset counts for the shooter's body: what a weapon's shot or projectile meets of
// a barrier or a turret. The filter is the volley's (castFilter). HYPOTHESIS (gap-probe-filter): the client's shot meets a made entity by its
// cast filter's entity stage, as its other casts do (the volley's m_rayCastType goes into its spawn record's +0xC8 beside the
// impact's, the projectile sweep that would read it, is junk code); refuted by a
// retail hitscan shot that passes through an enemy's barrier. They are added to found (the bodies meetable gave), which is
// returned: one list, not two copied into a third. One is met while its shapes meet casts on the server
// (deflectionOn: what a body has on is the present's).
// A phased one is left out as a phased body is (phasedTo), but by its maker (ownsMade: Ashe's shot sets off her Dynamite):
// Brigitte's barrier is phased from the lower on (0x0EE4 n29's false branch begins the PhaseOut n38) while its shapes still meet
// casts for 7 ticks (MEASURED: its pose category goes off then), and was met there and spared every hit (damage's phasedFrom).
func (c *Combat) meetableMade(found []meetBody, shooter Combatant, hit *HitDef, allies bool, filter uint64) []meetBody {
	made, ok := c.cfg.Arena.(MadeTargeter)
	if !ok {
		return found
	}
	enemies := hit == nil || hit.Reach.Enemies
	var targets []Target
	if in, ok := made.(madeAppender); ok {
		room := c.madeRoom[:0]
		c.madeRoom = nil // a call made while this one reads its list gets one of its own
		targets = in.AppendMadeTargets(room, filter, shooter.Body())
		defer func() { clear(targets); c.madeRoom = targets[:0] }()
	} else {
		targets = made.MadeTargets(filter, shooter.Body())
	}
	found = slices.Grow(found, len(targets)) // a Target is large: one copy of the list, not one at each doubling
	for _, t := range targets {
		if t.Entity == shooter.Body() || c.vitalsOf(t).Dead() {
			continue
		}
		ally := c.allied(shooter, t)
		if (ally && !allies) || (!ally && !enemies) || (!ownsMade(t, shooter) && c.phasedTo(t, ally)) || (hit != nil && !c.passesImpactFilter(hit, shooter, t)) {
			continue
		}
		found = append(found, meetBody{Target: t, ally: ally})
	}
	return found
}

// castFilter is the cast filter asset a volley's shots meet entities by: its m_rayCastType evaluated, or, when it names none, the
// client's default (expr.Names.ShotFilter: CODE, the spawn-record builder stores 0x.02 when the
// volley's +0x150, m_rayCastType, gives no asset). MEASURED (d36 graph cache): 26 of the install's 106 volleys carry the field,
// 17 a literal asset (0x...2A, 0x...108, 0x...123, 0x...F2 and five others), 4 a literal of none and 5 a variable (8518).
func (c *Combat) castFilter(state *runtime.State) uint64 {
	if state != nil {
		if cfg := state.Node.Field(stuname.M_rayCastType); cfg != nil {
			if o := data.Obj(cfg); o != nil && o["$"] == shotFilterLiteral {
				if asset := data.GUID(o[stuname.M_rayCastType]); asset != 0 {
					return asset
				}
			} else if a, ok := state.Evaluate(cfg, false).(expr.Asset); ok && a.GUID != 0 {
				return a.GUID
			}
		}
	}
	if c.cfg.Names == nil {
		return 0
	}
	return c.cfg.Names.ShotFilter()
}

// shotFilterLiteral is the config var class of a filter asset literal (STUConfigVarRayCastType: the asset in its m_rayCastType).
const shotFilterLiteral = stuname.STUConfigVarRayCastType

// shotMeetsAllies reports whether a shot (no projectile: no sweep, so no contact bytes) of this hit meets the shooter's allies:
// when it reaches them (Reach.Allies) and has something for them (meetsAlly).
func shotMeetsAllies(hit *HitDef) bool { return hit != nil && hit.Reach.Allies && meetsAlly(hit) }

// projectileMeetsAllies reports whether a projectile of this impact meets the shooter's allies: its contact bytes say so
// (Contact.MeetsAllies, the sweep's query); a projectile with no impact meets none.
func projectileMeetsAllies(hit *HitDef) bool { return hit != nil && hit.Contact.MeetsAllies }

// meetsAlly reports whether a hit has something for one of the shooter's allies: an aura on its impact's package or a healing
// (an aura's graph picks the friend's branch: the Biotic Rifle's 0x0B95 heals a friend by n0 and hurts an enemy by n9). Before
// a projectile's ally contact was its contact bytes, the aura of the explosion it sets off, where that reaches allies, counted
// too. Any other ally is passed through, as in the game an ally never blocks a
// teammate's shot, whatever the impact's m_modifyHealthAllies says (0x013A n26, 0x14FC n14 and n220, 0x1514 n24, 0x1513 n41 and 0x0BD7 n1
// set it with no aura). HYPOTHESIS (gap-ana-dart): the client's contact is not read (its sweep returns the hit flags
// Projectile_OnEntityHit takes, after tests the entity met for its components 57 and 51, junk code past
// them); refuted by a retail run where an ally stops one of those shots. A projectile's ally contact is its impact's contact
// bytes instead (projectileMeetsAllies).
func meetsAlly(hit *HitDef) bool { return hit.Aura != 0 || hit.heals() }

// heals reports whether the hit's package is a healing with an amount (Package.Healing): something for an ally on its own.
func (h *HitDef) heals() bool { return h.Healing && h.Amount > 0 }

// strikeUnchanged is a hit on an enemy that takes none of the hit's amount (Unchanged): the package's aura alone is put on it,
// where a strike would have put it (damage: not on a dead, phased, sheltered or refusing body).
func (c *Combat) strikeUnchanged(shooter Combatant, target Target, pkg Package) {
	if pkg.Aura != 0 && !c.cfg.NoAuras && !c.vitalsOf(target).Dead() && !c.phasedFrom(shooter, target) && !c.sheltered(shooter, target) &&
		!c.refuses(pkg, target.Entity) {
		c.strikeAura(shooter, target, pkg.Aura)
	}
}

// allyAmount is what a hit's amount gives an ally it reaches: none where the hit leaves allies unchanged (Unchanged.Allies).
func allyAmount(h *HitDef, amount float64) float64 {
	if h.Unchanged.Allies {
		return 0
	}
	return amount
}

// reachAlly is a hit on one of the shooter's allies: the ally takes the package's aura, and its amount only when the package
// is a healing (Package.Healing, the m_behavior a graph's ModifyHealth state heals by in Modify): a damage package's effect on
// a friend is the aura graph's own branch. Moira's spray (0F76 n19) heals its 3.5 a projectile here and puts aura 0x2C8 (the
// 10B4/10B3 lingering heal). HYPOTHESIS (gap-ana-dart; docs read it the same way; the server deals the damage, so the
// client has no code for it): refuted by a retail Biotic Rifle dart that takes health from a hurt ally. A body pet of an ally
// (D.Va's mech) is healed and its healer told as a hero's body is (healThrough).
func (c *Combat) reachAlly(shooter Combatant, target Target, amount float64, pkg Package) {
	if c.vitalsOf(target).Dead() {
		return
	}
	if pkg.Aura != 0 && !c.cfg.NoAuras {
		c.strikeAura(shooter, target, pkg.Aura)
	}
	if pkg.Healing && amount > 0 {
		c.healThrough(shooter, target, amount, pkg.Tags, 0, pkg.Through, pkg.Pools)
	}
}

// passesImpactFilter reports whether a body passes the impact's filter condition, evaluated by the statescript that fired
// with its two parameters (opcode 13), hit.candidate the body met and hit.source the shooter's body (expr.Names
// ImpactFilterParams): the client's spawn-record builder keeps whether the impact has a filter (the
// record's +126). MEASURED (graph cache d31): 11 of the install's 106 volleys name a filter, 4 a condition (0x0B94 n7 and n88,
// 0x0B97 n1: "an enemy of the shooter, or less health now than its most"; 0x1932 n58), each reading the body's health from the
// first parameter and asking its hostility to the second; the others name only a tag list, not read here. A filter with no
// condition passes every body. The Biotic Rifle's dart thus passes through an ally at full health and stops on a hurt one.
func (c *Combat) passesImpactFilter(hit *HitDef, shooter Combatant, t Target) bool {
	if hit.Filter == nil || hit.filterState == nil || c.cfg.Names == nil {
		return true
	}
	candidate, source := c.cfg.Names.ImpactFilterParams()
	inst := hit.filterState.Inst
	endCandidate := inst.WithParam(candidate, expr.Entity{ID: t.Entity})
	endSource := inst.WithParam(source, expr.Entity{ID: shooter.Body()})
	passes := expr.Truthy(hit.filterState.Evaluate(hit.Filter, false))
	endSource()
	endCandidate()
	return passes
}
