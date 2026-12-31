// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"sort"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Ring is one ring of an explosion: its radius and the damage scalar inside it.
type Ring struct{ Radius, Scalar float64 }

// Package is what a strike's ModifyHealth package (STUStatescriptModifyHealth) names besides its amount: the loadout
// asset (0 for none), its tags (m_modifyHealthTags, evaluated) and the aura it carries (m_applyAura's record, 0 for none).
type Package struct {
	Loadout uint64
	Tags    []uint64
	Aura    uint64
	// Healing: the package's m_behavior is the healing kind (healingKind), so its amount heals the ally it reaches (reachAlly):
	// Moira's Biotic Grasp spray (0F76 n19: kind 0, amount #420 = 3.5 a projectile at #12163 = 20 a second, relation bytes
	// Allies 1 Enemies 0). The Biotic Rifle's dart and the Biotic Grenade (0B94 n7, 0B97 n1) are kind 1: damage, aura only.
	Healing bool
	// Source is the entity the package names as where it comes from (m_customHitReactSourcePos), 0 for none. The instigator, not it, has the credit:
	// the combat reads it for the party a made entity's modifiers test (modifyMade).
	Source uint32
	// World marks the world's own kill (a kill volume, a fall, a player's own death): no package, so an invincibility
	// refuses it only by m_immuneToKillVolumes (refuses).
	World bool
	// Lethal is the package's m_evenIfInvincible: the hit is not stopped by a StateInvincible (refuses) nor by a StateUnkillable
	// (no floor, no hold at zero). DATA: set
	// on the Workshop Kill 0x1482 (amount 1e9) and on Sombra's EMP 0x0B32 n3, the branch for a target with tag 0x3A (the
	// barriers: n8 STUConfigVarDoesEntityHaveTag 0x3A), not on its n9 branch for the heroes; without it Sigma's 0x2D25 and Brigitte's 0x2284
	// barriers stopped at the spent floor (1) and stood through the EMP. HYPOTHESIS: the client's reader of the field
	// (ModifyHealth package) is not read.
	Lethal bool
	// Commanded marks a test command's kill (Combat.KillByCommand): the test switch Spared does not hold it.
	Commanded bool
	// Through are the entities the strike passed through on its way (PassArena: Baptiste's Amplification Matrix); their dealt
	// modifiers add to the shooter's (modScaleThrough).
	Through []uint32
	// Pools are the base pools, by kind (world.HealthPool, ArmourPool, ShieldsPool), a graph's ModifyHealth state lets its
	// change reach (statePools); nil: every pool, as a volley's impact or explosion, which names no such flags.
	Pools *[3]bool
	// Struck are the part labels of the body's regions the hit struck (a ray's or a projectile's impact, RegionAt), which its
	// hit reaction names (0x77A's 0x404); nil: none known (a blast, a graph's package).
	Struck []uint64
	// ContactSet is the low word of the contact set of the shot's projectile definition (its STUProjectileVisualComponent
	// m_contactSet, contactSetOf): the victim's client plays that set's impact on the material struck, with its sounds, for a
	// 25000 that names it (tellTaken). A blast's is its definition's (blastContactSetOf). 0: none (a graph's package).
	ContactSet   uint16
	contactPoint *Vec // the struck point in the victim's frame, when the ray gives one
}

// HitDef is a hit definition evaluated: ModifyHealth's amount and package, and the volley's own fields.
type HitDef struct {
	Amount float64
	Package
	// PhasedAllies is an explosion's m_affectPhasedOutAllies (phasedAlliesOf): it reaches the phased allies.
	PhasedAllies bool
	// Falloff: full damage to FalloffStart metres, FalloffFloor times it from FalloffEnd on, a line between. The
	// pointers are nil while the volley names none.
	FalloffStart, FalloffEnd, FalloffFloor *float64
	// CritOverride and CritScale are the volley's m_critScalarOverride and m_critDamageScalar (Critical); nil where it names none.
	CritOverride, CritScale *float64
	// Radius is how far off a ray a projectile meets a body: the larger of m_collisionExpandDistMin (+0x18, record +0x28, the sweep's radius stage 0xD76228) and m_collisionExpandDist_Allies (+0x20, record +0x2C,
	// the same stage's radius when 0xD7568A's byte is set). CODE: the builder 0xD883D5..0xD8842x copies them; the sweep 0xD75500 reads the record's +0x28..+0x38 and no +0x24 (m_collisionExpandDist). The
	// radius stages keep a hit only if 0xD6F190 answers true: component 57 by zone, else HealthComponent +0x4B1 = its data's +0x61, m_isProjectileTarget, which none of the 106 instances sets (FILES; its class default is not read), so on a
	// body with health they never land: every body contact is the thin ray (run 20261103-014846 confirms 57 and 1F on Pharah and Junkrat). m_collisionExpandDistMin/m_collisionExpandDist_Allies are non-zero only as variables on
	// 139 n122, 157C n85 and Ana's B94; those were not run and stay in this rule (open).
	// third stage (m_collisionExpandDist_Environment, record +0x30, 0xD763E3) casts with its callback 0xD71A50, which clears the query's bit 2 and sets bit 21. CLIENT (run 20261103-011734, entxf of the
	// flights): neither field grows a body: Mine (m_collisionExpandDist 0.2, m_collisionExpandDist_Environment 0.2) and Steel Trap (m_collisionExpandDist_Environment 0.3) fly past 0.9 m from Roadhog's axis at 15 ms a step and stop on his 0.6
	// belly. INFERRED: the same for every volley, and that the stage with bit 21 meets no body. 0 for most of the install.
	Radius float64
	// ImpactRadius is m_collisionExpandDist (record +0x24): the radius a volley whose impact reaches enemies (Reach.Enemies) meets a body
	// by when its thin ray misses. CLIENT (run 20261103-033546-nl_fresh, fresh Roadhog): the client's own copies of Pharah's rocket (0.2) at 0.80 and Zenyatta's orb
	// (0.15) at 0.91 burst on him; their flights are the eye line as the server's (the drawn muzzle start is component 50's visual offset, 0xB29F00 sets it
	// +0xCA0, 0xB27D90 decays it over the visual's m_modelLerp time), so the thin ray alone misses where the client hits. Its reader in the sweep is not found;
	// bounce volleys (Reach.Enemies clear: Steel Trap, Concussion Mine) keep the thin ray (run 20261103-011734).
	// VERIFIED (runs 20261103-040801, -041242, -041411, fresh bot per shot; the last two correction always): client burst <=> server damage on 13 of 13 rows:
	// Pharah 0.95, 1.00, 1.10, 1.25 (one side of the map) burst and hit, 1.25 (other side), 1.35, 1.50 fly on and miss; Zenyatta 0.88, 0.95 burst and hit,
	// 1.10, 1.25, 1.40 fly on and miss; Junkrat's grenade 0.80 at 6 m -120 and Steel Trap at 3 m -80 as before. The code reading the field is not found (INFERRED
	// that it is the sweep's); Sigma's rock (0.9, not predicted) and the other listed volleys were not run.
	ImpactRadius float64
	// Rings are an explosion's rings, sorted.
	Rings []Ring
	// Push is the push the explosion's package gives the bodies its blast reaches (explosionKnockOf), its Scale the one on the
	// shooter's own body; nil: none.
	Push *Knockback
	// Knock is the push a direct (non-explosion) impact's own package gives the body it strikes, about the centre the package
	// names (knockOf; nil: it pushes nothing). CODE: the spawn-record builder 0xD87AF0 builds the impact's package record with
	// the same knock-record builder as an explosion's (0xD853A0 called at 0xD8B715 with the impact's ModifyHealth at +0x88, the
	// record kept at spawn record +0x90; the explosion's at 0xD8C89B), so the impact pushes by its own centre, push, lift and
	// rings. DATA: Whole Hog's impact (0x01C6 n33 m_projectileImpact) names GetOwner (STUConfigVarGetOwner) as its centre, push 14, lift 10,
	// rings 5/20/100 m and no explosion rings. HYPOTHESIS: a shot pushes each body it strikes once (its pellets' hits summed per
	// body, pelletHits), not once per pellet; refuted by a recorded Whole Hog push 16 times one pellet's.
	Knock *Knockback
	// OwnShare is the share of an explosion's damage its shooter takes (m_selfModifyHealthScalar), nil where the explosion names none: the
	// client's spawn-record builder (RVA 0xD87AF0, at 0xD8C852) reads the field with a default of its own when absent (the
	// client-constants table's combat.own_share_default, 1, expr.Names.Volley().OwnShare), where every other absent float there
	// is 0 (OwnShareOr). That the record slot is the shooter's share is HYPOTHESIS (gap-graph-damage; its reader is not in the
	// client; a rocket launcher's 0.5 and a frag grenade's 0 read like shares). Whether the shooter is reached at all is
	// Reach.Self (m_modifyHealthSelf), not the share: MEASURED over the install's 32 explosions, Self 0 keeps a flashbang off its
	// thrower and a share of 0 keeps a frag grenade's damage off its thrower, as the game does. After LeSqueed's vm-casc-parser
	// commits f62fc71a, f5b22fd8 and a293810a (combat/hitdef.go).
	OwnShare *float64
	// Reach is which bodies the hit or the explosion reaches by their relation to the shooter (reachOf).
	Reach Reach
	// Contact is which bodies a projectile of this impact flies through by their relation to the shooter (contactOf); an
	// explosion's is not read. The zero value meets them all.
	Contact Contact
	// Unchanged is which of the bodies it reaches take none of its amount (noChangeOf): the package's aura and push still go.
	Unchanged Unchanged
	// Pierce is the impact's m_numImpactsWithoutDestroyingSelf (a STUConfigVarInt at STU offset +0x8; 0 when absent): how many entities a projectile
	// may hit and fly on. CODE: the spawn-record builder 0xD87AF0 reads the impact at volley +0x178 and evaluates the field as
	// an int into the impact record's +0x20, default 0 (0xD8AEAF..0xD8AF2B); the record goes to the spawn record's +0x90
	// (0xD8B723). The entity hit handler 0xD79F00 appends the hit entity to the projectile's hit list (+0xD0, count +0xD8;
	// the other list +0xB0, count +0xB8, is added in) and finishes the projectile when that count exceeds +0x20
	// (0xD7A3AC..0xD7A3DD), so 0 finishes it at its first entity and 999 lets it through 999. Within the count the client also
	// finishes it unless it bounced off the entity or the sweep's hit flags have bit 2 (from the physics sweep 0xBEEEB0 via
	// Projectile_SweepWorld 0xD75500); HYPOTHESIS (gap-projectile-flight) that the sweep sets that bit on every body hit of a
	// volley with a count (Fire Strike passes through every enemy in a line in retail); refuted by a volley with a count that
	// stops at its first body in a run. Install (graph cache d52): 25 impacts set it, 999 on 11, 99 on 7, 3 to 50 on the rest.
	Pierce int
	// Filter is the impact's own entity filter condition (m_collisionFilter's m_condition, a STUConfigVarFilter; nil: none), which
	// a body must pass to be met (passesImpactFilter), evaluated by the state that fired (filterState).
	Filter      any
	filterState *runtime.State
	// Props is the explosion's physics blast on the props that break (propBlastOf); zero on a hit definition.
	Props PropBlast
	// Impulse is the impact's physics push on the body it hits (impulseOf); on an explosion block it is not read.
	Impulse PropImpulse
}

// PropImpulse is an impact block's physics push (STUStatescriptWeaponProjectileImpact). CODE (cv2): the spawn-record builder 0xD87AF0 evaluates
// m_physicsImpulse (+0x50, default 0) to the impact record's +0x44, m_physicsLift (+0x58, default 0.75 at 0xD8AE69) to +0x48,
// m_physicsVelocityScale (+0x60, default 1 at 0xD87D7C) to +0x4C and m_damageClass (+0x68, an int, default 3: 0xD8B3DC) to +0x50; the record
// is the spawn record's +0x90. On a hit 0xB27B70 queues nothing when +0x44 is 0, else a 0x50-byte item on the world's +0x1080
// list {hit point, unit direction, body, +0x2C strength, +0x30 offset, +0x34 keep, +0x3C level} (0xB27C89..0xB27CB5), and
// 0xB26C70 flushes it (0xB2735D..0xB27551): the hit body's velocities are multiplied by keep, it is pushed by
// (direction + (0, offset times a body value, 0)) * strength at the hit point, and the props' direct form 0x1AC6BC0 is called
// with the strength (times 1.0, 0x2EAC124) and the level, so a weapon's hit takes the strength off a breakable zone of that level
// or below (the form's (int) of the float; nodes.PropShot). Offset and keep only move simulated bodies, which the server has none of.
type PropImpulse struct {
	Strength, Offset, Keep float64
	Level                  int
}

// PropHealth is what the impact takes off the first breakable zone it hits: its strength cut to an integer, 0 when it names none.
func (p PropImpulse) PropHealth() float64 { return math.Trunc(math.Abs(p.Strength)) }

// impulseOf reads the impact block's physics push with value (nil: the field is absent).
func impulseOf(value func(name string) *float64) PropImpulse {
	p := PropImpulse{Offset: 0.75, Keep: 1, Level: 3}
	if v := value(stuname.M_physicsImpulse); v != nil {
		p.Strength = *v
	}
	if v := value(stuname.M_physicsLift); v != nil {
		p.Offset = *v
	}
	if v := value(stuname.M_physicsVelocityScale); v != nil {
		p.Keep = *v
	}
	if v := value(stuname.M_damageClass); v != nil {
		p.Level = int(*v)
	}
	return p
}

// PropBlast is an explosion block's physics blast (STUStatescriptWeaponProjectileExplosion): the spawn-record builder 0xD87AF0 copies m_physicsExplosion
// (+0x88, default 0) to the explosion record's +0x5C, m_physicsDamageOverride (+0x90, default -1, 0x260FCC4) to +0x60 and m_damageClass
// (+0xA8, an int, default 3: 0xD8CA2F/0xD8CA43) to +0x6C; 0xB27A90 queues {centre, the largest ring radius, +0x5C..+0x6C}
// and 0xB26C70 builds PhysicsExplosion's form from it (+0x30 strength, +0x34 prop damage, +0x58 level; nodes.Explosion), so
// a zone takes PropHealth flat within the last ring when its damage level is at most Level. CODE (q10/q11).
type PropBlast struct {
	Strength, PropDamage float64
	Level                int
}

// PropHealth is what the blast takes off a zone: |prop damage|, or |strength| when the prop damage is below 0, cut to an
// integer (nodes.Explosion.PropHealth, the same form).
func (p PropBlast) PropHealth() float64 {
	damage := p.PropDamage
	if damage < 0 {
		damage = p.Strength
	}
	return math.Trunc(math.Abs(damage))
}

// propBlastOf reads the explosion block's prop blast with value (nil: the field is absent).
func propBlastOf(value func(name string) *float64) PropBlast {
	p := PropBlast{PropDamage: -1, Level: 3}
	if v := value(stuname.M_physicsExplosion); v != nil {
		p.Strength = *v
	}
	if v := value(stuname.M_physicsDamageOverride); v != nil {
		p.PropDamage = *v
	}
	if v := value(stuname.M_damageClass); v != nil {
		p.Level = int(*v)
	}
	return p
}

// Reach is the three relation bytes an impact (STUStatescriptWeaponProjectileImpact) and an explosion (STUStatescriptWeaponProjectileExplosion) both carry: m_modifyHealthEnemies (Enemies,
// schema default 1), m_modifyHealthAllies (Allies) and m_modifyHealthSelf (Self, the shooter's own body), defaults 0. After LeSqueed's
// vm-casc-parser commit c6a7e5c6 (combat/hitdef.go), measured again. CODE: the client's spawn-record builder 0xD87AF0 copies
// them into the impact's record (0xD8B596: m_modifyHealthAllies to +121, m_modifyHealthEnemies to +123, m_modifyHealthSelf to +125) and the explosion's
// (0xD8C723: +42, +43, +44); no reader of either triple is found in the client's projectile code, where the damage is not
// dealt. MEASURED (graph cache d31, the 137 blocks of the install's volleys, every one writing all three): Self is 1 on 18 of the
// 32 explosions, 13 of the 15 that push among them, and 0 on the flashbang's (0x01E9 n7) and the grenades of 0x022A; Allies is
// set on 12 impacts (the healing darts 0x0B94 n7 and n88 among them) and one explosion (0x0B97 n1), none of which pushes but the
// impact of 0x1513 n41; Enemies is 0 on 17 impacts (the placed and thrown things: 0x0C19 n7, 0x09BA n7, 0x0056 n1) and 4
// explosions. HYPOTHESIS (gap-graph-damage) that they are "reaches the enemies, the allies, the shooter"; refuted by a retail explosion of Self 0
// that pushes its shooter.
type Reach struct{ Enemies, Allies, Self bool }

// reachOf reads the three relation bytes of an impact or an explosion; a byte the block does not write takes the schema's
// default.
func reachOf(obj data.Object) Reach {
	flag := func(name string, def bool) bool {
		v, present := obj[name]
		if !present || v == nil {
			return def
		}
		return data.Int(v) != 0
	}
	return Reach{Enemies: flag(stuname.M_modifyHealthEnemies, true), Allies: flag(stuname.M_modifyHealthAllies, false), Self: flag(stuname.M_modifyHealthSelf, false)}
}

// Contact is an impact's contact bytes, which the projectile's sweep meets bodies by, apart from what reaches them (Reach):
// PassesEnemies is m_collideWithEnemies (record +0x7A) clear. CODE (the console build's sweep 0x2699150, reached through a
// table): the projectile's physics query takes query +0x199 = (impact +0x7A == 0), which leaves the enemies out of the query;
// m_modifyHealthEnemies (+0x7B) is not read there. DATA (99 impact blocks): clear on 5 (0x022A, 0x0B9E, 0x0BD7, 0x0CF5, 0x157E:
// the thrown turret 0x157E n30, m_modifyHealthEnemies 1), set elsewhere. MeetsAllies is m_collideWithAllies (+0x78) or
// m_collideWithSelf (+0x7C) set: the same query takes +0x198 = (+0x78 == 0 and +0x7C == 0), which leaves the shooter's allies
// out. DATA: set on 8 blocks (the Biotic Rifle's darts 0x0B94 n7 and n88, the Biotic Grenade 0x0B97 n1, 0x0B9E n4, Moira's
// spray 0x0F76 n19, 0x10E4 n20 and n21 by m_collideWithSelf, 0x1932 n58), clear elsewhere.
type Contact struct{ PassesEnemies, MeetsAllies bool }

// contactOf reads an impact's contact bytes; m_collideWithEnemies the block does not write is set, the others clear (every
// decoded impact writes each).
func contactOf(obj data.Object) Contact {
	set := func(name string, def bool) bool {
		v, present := obj[name]
		if !present || v == nil {
			return def
		}
		return data.Int(v) != 0
	}
	return Contact{PassesEnemies: !set("m_collideWithEnemies", true), MeetsAllies: set("m_collideWithAllies", false) || set("m_collideWithSelf", false)}
}

// Unchanged is an impact's or an explosion's m_doNotApplyHealthValueChangeToEnemies and m_doNotApplyHealthValueChangeToAllies:
// the bodies of that relation it reaches take none of its amount. CODE: the spawn-record builder 0xD87AF0 puts them in the impact
// record (+0x80 allies, +0x81 enemies) and the explosion record (+0x70, +0x71); the console build's builder 0x26A5030 the same.
// DATA (every volley of the install): set on the Biotic Rifle's darts' impacts (0x0B94 rid 7 and rid 78, both), the explosion of
// 0x0B97 (rid 1, both) and the Dynamite's impact (0x14FD rid 16, enemies), whose amount the auras or the entity's own graph deal
// instead; written false on the explosions of 0x16DA (rid 36) and 0x2535 (rid 0); absent elsewhere (false). Whether a reached
// body's aura deals beside it is the aura's (auraChanges), not these flags'.
type Unchanged struct{ Enemies, Allies bool }

// noChangeOf reads the two flags of an impact or an explosion, evaluated by the state that fired.
func noChangeOf(state *runtime.State, obj data.Object) Unchanged {
	flag := func(name string) bool {
		cfg := obj[name]
		return truthy(cfg) && expr.Truthy(state.Evaluate(cfg, false))
	}
	return Unchanged{Enemies: flag("m_doNotApplyHealthValueChangeToEnemies"), Allies: flag("m_doNotApplyHealthValueChangeToAllies")}
}

// phasedAlliesOf is an explosion's m_affectPhasedOutAllies (STUStatescriptWeaponProjectileExplosion +0x60, console build
// registration 0x12C92FF): whether it reaches an ally a PhaseOut state holds. DATA: set on 4 explosions, 1 on 0x007B n2
// and Ana's Biotic Grenade 0x0B97 n1, 0 on 0x16DA n36 and 0x2535 n0; absent elsewhere (0: it does not).
func phasedAlliesOf(state *runtime.State, obj data.Object) bool {
	cfg := obj["m_affectPhasedOutAllies"]
	return truthy(cfg) && expr.Truthy(state.Evaluate(cfg, false))
}

// Scale is (unverified) full damage to the falloff start, the floor from the falloff end on, a straight line between.
func (h *HitDef) Scale(distance float64) float64 {
	start, end, floor := h.FalloffStart, h.FalloffEnd, h.FalloffFloor
	if start == nil || end == nil || floor == nil || *end <= *start || distance <= *start {
		return 1
	}
	if distance >= *end {
		return *floor
	}
	return 1 + (*floor-1)*(distance-*start)/(*end-*start)
}

// Splash is (unverified) an explosion's scalar at a distance: the first ring's inside it, a straight line from ring to
// ring, nothing past the last.
func (h *HitDef) Splash(distance float64) float64 {
	if len(h.Rings) == 0 {
		return 0
	}
	lastRadius, lastScalar := h.Rings[0].Radius, h.Rings[0].Scalar
	if distance <= lastRadius {
		return lastScalar
	}
	for _, ring := range h.Rings[1:] {
		if distance <= ring.Radius {
			share := (distance - lastRadius) / math.Max(epsilon, ring.Radius-lastRadius)
			return lastScalar + (ring.Scalar-lastScalar)*share
		}
		lastRadius, lastScalar = ring.Radius, ring.Scalar
	}
	return 0
}

// number is a value as a float, def when there is none.
func number(value expr.Value, def float64) float64 {
	if value == nil {
		return def
	}
	return expr.ToFloat(value, 0)
}

// NewHitDef evaluates a volley's hit definition (STUStatescriptWeaponProjectileImpact) or explosion (STUStatescriptWeaponProjectileExplosion) with the shooter's body
// script; nil when cfg is no definition.
func NewHitDef(state *runtime.State, cfg any) *HitDef {
	obj, ok := cfg.(data.Object)
	if !ok {
		return nil
	}
	amount, pkg := hitAmount(state, obj)
	// A weapon's hit names no source (m_customHitReactSourcePos is the graph's own entity on every volley that sets it): the
	// party of a made entity's modifiers is the shooter's body (modifyMade), as it was when the source decided an
	// invincibility. Whether a volley's named source should be that party is not checked.
	pkg.Source = 0
	rings := explosionRings(state, obj)
	radius := 0.0
	for _, name := range []string{stuname.M_collisionExpandDistMin, stuname.M_collisionExpandDist_Allies} {
		if r := hitValue(state, obj, name); r != nil && *r > radius {
			radius = *r
		}
	}
	var push *Knockback
	if modify, _ := obj["m_modifyHealth"].(data.Object); modify != nil && len(rings) != 0 {
		own := 1.0 // what the client takes for an unset m_selfKnockbackScalar (0xd87af0)
		if scale := hitValue(state, obj, stuname.M_selfKnockbackScalar); scale != nil {
			own = *scale
		}
		if k, ok := explosionKnockOf(state, modify, own); ok {
			push = &k
		}
	}
	var knock *Knockback
	if modify, _ := obj["m_modifyHealth"].(data.Object); modify != nil && len(rings) == 0 {
		if k, ok := shotKnockOf(state, modify); ok {
			knock = &k
		} else if k, ok := knockOf(state, modify); ok {
			knock = &k
		}
	}
	return &HitDef{
		Push: push, Knock: knock, Amount: amount, Package: pkg, FalloffStart: hitValue(state, obj, stuname.M_modifyHealthFalloffMinDist), FalloffEnd: hitValue(state, obj, stuname.M_modifyHealthFalloffMaxDist),
		FalloffFloor: hitValue(state, obj, stuname.M_modifyHealthScalarAtFalloffMaxDist), Radius: radius,
		CritOverride: hitValue(state, obj, stuname.M_critScalarOverride), CritScale: hitValue(state, obj, stuname.M_critDamageScalar), ImpactRadius: impactRadius(state, obj), Rings: rings, Reach: reachOf(obj),
		OwnShare: hitValue(state, obj, stuname.M_selfModifyHealthScalar), Pierce: pierceOf(state, obj), PhasedAllies: phasedAlliesOf(state, obj),
		Unchanged: noChangeOf(state, obj), Contact: contactOf(obj),
		Filter: data.Obj(obj[stuname.M_collisionFilter])["m_condition"], filterState: state,
		Props:   propBlastOf(func(name string) *float64 { return hitValue(state, obj, name) }),
		Impulse: impulseOf(func(name string) *float64 { return hitValue(state, obj, name) }),
	}
}

// pierceOf is the impact's pierce count (HitDef.Pierce): 0 when it names none.
func pierceOf(state *runtime.State, obj data.Object) int {
	if v := hitValue(state, obj, stuname.M_numImpactsWithoutDestroyingSelf); v != nil && *v > 0 {
		return int(*v)
	}
	return 0
}

// OwnShareOr is the share of the explosion's damage its shooter takes: the one it names, else unnamed.
func (h *HitDef) OwnShareOr(unnamed float64) float64 {
	if h.OwnShare == nil {
		return unnamed
	}
	return *h.OwnShare
}

// Critical is the hit definition's critical multiplier on a head whose crit table gives table (Volume.Crit, Target.HeadCrit;
// 1 = the hit does not crit). The table is the crit info the body's health component pairs with the head's region
// (STUHealthComponent m_critRegions, +0x8: {region, 05C asset}; heroes and bots name 05C:15 = STUCritInfo {m_damageMult: 2,
// m_damageTagOverrides: none}, MEASURED with studump; STUCritInfo registered at 0x220C10, size 0x20, vt 0x27201C0; the definition
// 0x1EBB names 05C:39 = 4 for a second region: CritTable). m_critScalarOverride (+0x98 -> impact record +0x64,
// default -1 at 0xD8B548) is the multiplier itself where a volley writes it: 1 on the volleys that cannot crit (the rocket
// launcher 0x0023 n8, the Helix rocket 0x0254 n38), Soldier's rifle 1 or 2 by its visor var; the volleys that crit write none
// (shurikens 0x0304, arrows 0x00B9), so an unwritten or negative value takes the body's critical table. m_critDamageScalar (+0xA0 ->
// record +0x68, default 1.0 at 0xD8B552..0xD8B580; written 1.25 only on Widowmaker's scoped shot, 01B:1B) scales the critical
// multiplier: 2 x 1.25 = the scoped 2.5x, her body hit unchanged. HYPOTHESIS: the stock reader of record +0x64/+0x68 is not
// traced (no float read of either offset in 0xD60000..0xD90000). m_damageClass (+0x50) is the prop damage level (0xB27B70 ->
// 0xB26C70), never the critical multiplier.
func (h *HitDef) Critical(table float64) float64 {
	critical := table
	if c := h.CritOverride; c != nil && *c >= 0 {
		critical = *c
	}
	if critical <= 1 {
		return 1
	}
	if s := h.CritScale; s != nil && *s > 0 {
		critical *= *s
	}
	return critical
}

// hitValue is a field of the definition as a number; nil when it names none or evaluates to nothing.
func hitValue(state *runtime.State, obj data.Object, name string) *float64 {
	field, present := obj[name]
	if !present || field == nil {
		return nil
	}
	evaluated := state.Evaluate(field, false)
	if evaluated == nil {
		return nil
	}
	v := expr.ToFloat(evaluated, 0)
	return &v
}

// hitAmount is the definition's health change: its amount and its package.
func hitAmount(state *runtime.State, obj data.Object) (float64, Package) {
	modify, _ := obj["m_modifyHealth"].(data.Object)
	return packageOf(state, modify)
}

// packageOf is a ModifyHealth package's amount and what it names besides.
func packageOf(state *runtime.State, modify data.Object) (amount float64, pkg Package) {
	if modify == nil {
		return 0, Package{}
	}
	amount = number(state.Evaluate(modify["m_amount"], false), 0)
	if cfgLoadout := modify["m_loadout"]; truthy(cfgLoadout) {
		if asset, ok := state.Evaluate(cfgLoadout, false).(expr.Asset); ok {
			pkg.Loadout = asset.GUID
		}
	}
	pkg.Tags = tagsOf(state, modify)
	pkg.Aura = nodes.AuraRecord(modify[stuname.M_applyAura])
	if v, kind := modify[stuname.M_behavior]; kind && v != nil && data.Int(v) == healingKind {
		pkg.Healing = true
	}
	pkg.Lethal = truthy(modify[stuname.M_evenIfInvincible]) && expr.Truthy(state.Evaluate(modify[stuname.M_evenIfInvincible], false))
	if from := modify[stuname.M_customHitReactSourcePos]; from != nil {
		if e := expr.ToEntity(state.Evaluate(from, false)); expr.ValidEntity(e) {
			pkg.Source = e
		}
	}
	return amount, pkg
}

// explosionRings are the explosion's rings (radius, scalar), nearest first.
func explosionRings(state *runtime.State, obj data.Object) []Ring {
	var rings []Ring
	ringList, _ := obj[stuname.M_rings].(data.List) // WeaponProjectileExplosionRing {m_radius, m_modifyHealthScalar}
	for _, item := range ringList {
		ring, ok := item.(data.Object)
		if !ok {
			continue
		}
		radius, scalar := 0.0, 0.0
		if ring["m_radius"] != nil {
			radius = number(state.Evaluate(ring["m_radius"], false), 0)
		}
		if ring[stuname.M_modifyHealthScalar] != nil {
			scalar = number(state.Evaluate(ring[stuname.M_modifyHealthScalar], false), 0)
		}
		rings = append(rings, Ring{radius, scalar})
	}
	sort.SliceStable(rings, func(a, b int) bool {
		if rings[a].Radius != rings[b].Radius {
			return rings[a].Radius < rings[b].Radius
		}
		return rings[a].Scalar < rings[b].Scalar
	})
	return rings
}

// truthy is Python's truth of a config field (an empty object or list is false).
func truthy(v any) bool { return data.Truthy(v) }

// impactRadius is the volley's m_collisionExpandDist, 0 when it names none (HitDef.ImpactRadius).
func impactRadius(state *runtime.State, obj data.Object) float64 {
	if r := hitValue(state, obj, stuname.M_collisionExpandDist); r != nil && *r > 0 {
		return *r
	}
	return 0
}
