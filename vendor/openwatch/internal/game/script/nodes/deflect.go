// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerDeflect(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &Deflect{Base: runtime.Base{State: s}} },
		"STUStatescriptStateDeflectProjectiles")
}

// DeflectBox is one of the boxes a Deflect state turns projectiles away in: the corners in the owner's own space (x
// right, y forward, z up, as the graphs have them: the first box is 1.25 m to the left of the body to its
// middle, 10 m ahead).
type DeflectBox struct {
	Min, Max expr.Vec3
	// Reflects: the state sends what it takes back (its destroy flag m_nullifyInsteadOfDeflect is 0); set, it removes it.
	Reflects bool
	// Filter is the state's m_filter: which projectiles it takes.
	Filter DeflectFilter
	// Cone is the state's m_maxIncomingAngleInDegrees (STUConfigVarInt at +0x128, degrees; 90 Genji 0x3A3/0x22F0, 180 D.Va 0x2CC/0x1D02): the
	// widest angle between where the shot comes from and where the owner looks that the state takes. PROVEN (the
	// take test the projectile sweep calls before the filter): eval +0x128 (default 0) * deg->rad
	// , cos; refused when cos > -dot(a, b). PROVEN: a is the
	// take test's r8 = the sweep's own 5th argument, b its 5th = a copy of the hit record +0x20
	// . PROVEN (cv3) a = the shot's travel direction: the sweep puts the take point at its 4th argument (the start)
	// + a * (amount - the projectile's +0x120), its 6th being the length. PROVEN (cv3) b = the met box's
	// forward axis: the hit records are 0x50-byte boxes that the slab test
	// reads as three axes +0x00/+0x10/+0x20, centre +0x30 and half extents +0x40, so
	// +0x20 is the box's z axis = where the owner looks (the boxes' space). HYPOTHESIS: the axes are unit (divides
	// by |axis 0|^2 only).
	//
	// The state's other stock reads: begin
	// evaluates +0x130 (m_minDistSinceLaunch, D.Va 3) and +0x110 (m_relativeToEntity); +0x190 (m_outgoingVisualPos_Offset3P_Max); and the
	// commit +0x118 (m_deflectorEntity) as an entity id (vcall +0x168) and, when +0xF8 (m_lineOfSightFilter, a filter) is set, a
	// cast from it to the take point before the deflection commits. No reader found for +0x158, +0x160,
	// +0x188, +0x1a2, +0x1a4.
	Cone float64
	// Sight: the state casts from the box space's origin to the take point before it takes the shot (its m_lineOfSightFilter, a
	// STUConfigVarFilter at +0xF8, is set), and SightFilter is the filter asset that cast meets the map by (0 for none).
	// PROVEN stock commit check (combat.DeflectSight).
	Sight       bool
	SightFilter uint64
}

// DeflectFilter is a Deflect state's m_filter (STUConfigVarFilter, the state's +0x120) as a projectile's entity definition is
// tested against it: its three tag lists, one of which (m_acceptTargetTags), all of which (m_requireTargetTags) and none of which (m_rejectTargetTags)
// the definition's target tags must carry. After commit c6a7e5c6 (nodes/deflect.go), measured again:
// MEASURED (graph cache d31) the install's four DeflectProjectiles nodes (0x2CC n9, 0x3A3 n18, 0x1D02 n7, 0x22F0 n14) write one
// mask, m_acceptRelativeBitmask = 2 (an enemy whatever its kinds: the server asks a deflector only of its enemies' shots, so the masks are not
// read), and one list, none of the tag 0x0D60000000000145 (STUConfigVarTargetTag); only 0x3A3 n18 writes m_nullifyInsteadOfDeflect = 0. HYPOTHESIS (gap-deflection) that
// the client tests the projectile's entity: the state's begin, end and update do not read +0x120, so
// the test sits in the deflector registry's query, which is not read; refuted by a shot
// of a definition with that tag that the client turns away.
type DeflectFilter struct {
	Any, All, None []uint64
}

// Admits reports whether the filter takes a projectile whose definition carries tags.
func (f DeflectFilter) Admits(tags []uint64) bool {
	if len(f.Any) > 0 && !slices.ContainsFunc(f.Any, func(tag uint64) bool { return slices.Contains(tags, tag) }) {
		return false
	}
	for _, tag := range f.All {
		if !slices.Contains(tags, tag) {
			return false
		}
	}
	return !slices.ContainsFunc(f.None, func(tag uint64) bool { return slices.Contains(tags, tag) })
}

// filter reads the state's m_filter, evaluated now.
func (d *Deflect) filter() DeflectFilter {
	cfg, ok := d.Field("m_filter").(data.Object)
	if !ok {
		return DeflectFilter{}
	}
	return DeflectFilter{Any: d.tagList(cfg[stuname.M_acceptTargetTags]), All: d.tagList(cfg[stuname.M_requireTargetTags]), None: d.tagList(cfg[stuname.M_rejectTargetTags])}
}

// tagList is a filter's tag list: one tag (STUConfigVarTargetTag, which names it by m_targetTag), or the assets a config var gives.
func (d *Deflect) tagList(cfg any) []uint64 {
	if o, ok := cfg.(data.Object); ok && data.Str(o["$"]) == stuname.STUConfigVarTargetTag {
		if guid := data.GUID(o[stuname.M_targetTag]); guid != 0 {
			return []uint64{guid}
		}
		return nil
	}
	var tags []uint64
	switch v := d.Evaluate(cfg, false).(type) {
	case expr.Asset:
		tags = append(tags, v.GUID)
	case expr.Array:
		for _, item := range v {
			if a, ok := item.(expr.Asset); ok {
				tags = append(tags, a.GUID)
			}
		}
	}
	return tags
}

// Deflect is DeflectProjectiles (a shield the owner holds up): the engine's own code removes the
// projectiles that enter its boxes while it is on. It sends nothing but its on state (codec `none`), so on the server
// it only has to say where its boxes are: Boxes.
type Deflect struct{ runtime.Base }

// Boxes are the boxes of the state, evaluated now.
func (d *Deflect) Boxes() []DeflectBox {
	var boxes []DeflectBox
	reflects := !expr.Truthy(d.EvalField(stuname.M_nullifyInsteadOfDeflect, false))
	filter := d.filter()
	cone := expr.ToFloat(d.EvalField(stuname.M_maxIncomingAngleInDegrees, false), 0)
	sightCfg := d.Field(stuname.M_lineOfSightFilter)
	sight, sightFilter := sightCfg != nil, filterAsset(sightCfg)
	for _, item := range data.Lst(d.Field("m_boxes")) {
		o, ok := item.(data.Object)
		if !ok {
			continue
		}
		low, high := d.Evaluate(o[stuname.M_cornerA], false), d.Evaluate(o[stuname.M_cornerB], false)
		a, okA := low.(expr.Vec3)
		b, okB := high.(expr.Vec3)
		if okA && okB {
			boxes = append(boxes, DeflectBox{Min: a, Max: b, Reflects: reflects, Filter: filter, Cone: cone, Sight: sight, SightFilter: sightFilter})
		}
	}
	return boxes
}

// Deflected is the event the state raises for a projectile it took: the damage the projectile would have done goes to the
// variable m_out_ProjectileDamage names (#6584 in the graphs that have it), its owner to m_out_ProjectileInstigator (#41), then the state's output plug
// m_onDeflectionPlug is followed: the graphs' reaction (the reflected-damage stats, 5 % of the damage as ultimate charge, the effect on
// the shooter, the voice line) is theirs. The projectile's tags go to the list m_out_ProjectileTargetTags names (#10581: 0x3A3 n142 and
// 0x2CC n91/n95 test it for a tag): stock slot 18 writes +0x138 the event's float, then fills the array
// var +0x140 with each entry of the event's list, +0x148 the event's entity
// . The vec3 it writes to +0x150 (m_out_ProjectilePos, D.Va 0x2CC only, event +0x40) is not known to the server: unset.
func (d *Deflect) Deflected(amount float64, instigator uint32, tags []uint64) {
	list := make(expr.Array, 0, len(tags))
	for _, tag := range tags {
		list = append(list, expr.Asset{GUID: tag})
	}
	for _, w := range []struct {
		field string
		value expr.Value
	}{{stuname.M_out_ProjectileDamage, expr.F32(amount)}, {stuname.M_out_ProjectileTargetTags, list}, {stuname.M_out_ProjectileInstigator, expr.Entity{ID: instigator}}} {
		if target, ok := expr.Lvalue(d.Node.Field(w.field)); ok {
			d.Inst.Write(target, true, w.value)
		}
	}
	d.Inst.Follow(d.Node, stuname.M_onDeflectionPlug, d.State)
}
