// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerPlacement(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &validatePlacement{Base: runtime.Base{State: s}} }, placementClass)
}

// The placement state and its server answer: the done byte (client +0x240, the only byte that is replicated: at 0 the client
// computes at each of its updates, and the done event sets it) and the plug of either verdict.
const (
	placementClass   = stuname.STUStatescriptStateValidatePlacement
	placementDone    = stuname.M_done
	placementValid   = stuname.M_onServerValidationSucceeded // starts the success chain
	placementInvalid = stuname.M_onServerValidationFailed    // the refusal
)

// placementOutputs are the fields linked to the state's outputs, in the client's slot order (0x8fea60).
var placementOutputs = [7]string{
	stuname.M_outValidatedPosClient,        // the position
	stuname.M_outFoundValidatedPosClient,   // the verdict
	stuname.M_outHitAnything,               // the first sample's ray hit
	stuname.M_outValidatedNormalClient,     // the surface's normal
	stuname.M_outValidatedForwardClient,    // its tangent
	stuname.M_outInitialCastHitPointClient, // the first sample's point
	stuname.M_outBasedEntityClient,         // the surface's entity
}

// placementCommitted are the fields of the decided place: position, normal, tangent, entity. The client writes none of them
// and follows neither plug, yet the graphs read them, so the server does both.
var placementCommitted = [4]string{
	stuname.M_outValidatedPosServer, stuname.M_outValidatedNormalServer, stuname.M_outValidatedForwardServer, stuname.M_outBasedEntityServer,
}

// placementUnmodelled is the field the server does not evaluate: the extra entity list. A state that sets it is not decided,
// because its verdict would be a guess. The preview cast m_clientInitialFindCast (STU +0x100) is not in it: the update 0x8e9a10 runs it
// after the search (0xca6560 from its origin +8 along its direction +0x10 for its length +0x20) and, when that centre ray
// passes, its point, normal, tangent and entity replace the result's; its first point always does and its hit sets +0x295,
// never the valid byte +0x294 the verdict reads (placement.Compute, Query.HasPreview).
var placementUnmodelled = [0]string{}

// placementMoreIgnored is the second entity list (STU +0x198, STUConfigVarArray): the body test 0xcb3d20 hands it to 0x1b7e940
// with the cast it builds (0xcb4158), as the ignore list is. HYPOTHESIS that it adds entities the cast does not count, as
// m_ignoreEntities does (0x1b7e940 not read).
const placementMoreIgnored = stuname.M_clearanceCheckIgnoreTags

// placementPreview is the second cast descriptor (STU +0x100, STUValidationCast as m_initialFindCast): Symmetra's teleporter 0x1571 n72,
// Junkenstein's 0x169 n38 and 0x17E n7.
const placementPreview = stuname.M_clientInitialFindCast

// placementCondition is the state's own condition (STU +0x240): the class's slot 55 (0x8e9e50) answers true with no
// condition, else the condition evaluated in the instance (vt+0x20 with the instance, rbx+0x78, and no parameter of the
// search), and the search 0xcb65e0 ANDs it into the verdict after every candidate (call [vt+0x1b8] at 0xcb6ac2, and bl, then
// the result's valid byte +0x44 at 0xcb6af5). Symmetra's teleporter (0x1571 n72: !STUConfigVarIsPointInArea(param(120))).
const placementCondition = stuname.M_extraValidateConditionClient

// placementEntityFilter is the filter the footing asks of the entity its sweep hit (STU +0x160, read only at 0xcb8676: when
// the sweep's hit carries an object, [rbp-0x50] != 0, the filter is evaluated on its entity, +0xb0, through vt+0x150, and a
// false answer clears the hit). A footing on the map carries no object, so the filter takes no part in its verdict; the
// server decides such a placement and leaves one whose surface is an entity undecided (the filter is not evaluated).
// HYPOTHESIS that the answer's surface entity covers every footing sphere's hit.
const placementEntityFilter = stuname.M_baseFilter

// PlacementWorld is a world that can judge a placement. In a world that is none the state decides nothing.
type PlacementWorld interface {
	// Place is the answer to a placement's query. False when the world cannot decide (it has no map, or a filter asset's masks are
	// unknown): the state asks again at its next update and never judges by itself.
	Place(q placement.Query) (placement.Answer, bool)
}

// validatePlacement is STUStatescriptStateValidatePlacement (begin 0x8e9830; update vt+0x80 0x8e9a10, to 0xcb65e0): the server
// decides once and hands out the place with the plug of its verdict. HYPOTHESIS: retail decides at the update after the begin at
// the earliest, never in the begin; refuted by a trace with the plug in the begin.
type validatePlacement struct {
	runtime.Base
	answer placement.Answer
	done   bool
	linked [len(placementOutputs)]*runtime.Var
}

func (p *validatePlacement) OnBegin() {
	p.answer, p.done, p.linked = placement.Answer{}, false, [len(placementOutputs)]*runtime.Var{}
	for slot, name := range placementOutputs {
		if target, ok := expr.Lvalue(p.Field(name)); ok {
			p.linked[slot] = p.Link(target, slot, 0.0, true, false)
		}
	}
	p.Ticks()
}

func (p *validatePlacement) OnEnd(finished bool) {
	for slot, v := range p.linked {
		if v != nil {
			p.Unlink(v, false)
			p.linked[slot] = nil
		}
	}
}

// Output gives the linked variables the answer, by the slots of placementOutputs.
func (p *validatePlacement) Output(slot int) expr.Value {
	switch slot {
	case 0:
		return vec3(p.answer.Position)
	case 1:
		return p.answer.Valid
	case 2:
		return p.answer.Hit
	case 3:
		return vec3(p.answer.Normal)
	case 4:
		return vec3(p.answer.Tangent)
	case 5:
		return vec3(p.answer.First)
	}
	return expr.Entity{ID: p.answer.Entity}
}

func (p *validatePlacement) Payload() runtime.Payload { return runtime.Payload{placementDone: p.done} }

// Tick asks for the verdict until there is one.
func (p *validatePlacement) Tick() {
	if p.done {
		return
	}
	world, ok := p.Inst.Comp.World.(PlacementWorld)
	if !ok {
		return
	}
	q, ok := p.query()
	if !ok {
		return
	}
	answer, ok := world.Place(q)
	if !ok || (answer.Entity != 0 && p.Field(placementEntityFilter) != nil) {
		return
	}
	if cfg := p.Field(placementCondition); cfg != nil {
		holds := p.Evaluate(cfg, false)
		if holds == nil {
			p.Inst.Comp.Warn().Once(placementClass+placementCondition, "%s: the condition %s gives no value: the placement is not decided", placementClass, placementCondition)
			return
		}
		answer.Valid = answer.Valid && expr.Truthy(holds)
	}
	p.answer, p.done = answer, true
	for i, value := range [len(placementCommitted)]expr.Value{
		vec3(answer.Position), vec3(answer.Normal), vec3(answer.Tangent), expr.Entity{ID: answer.Entity},
	} {
		target, ok := expr.Lvalue(p.Field(placementCommitted[i]))
		p.Inst.Write(target, ok, value)
	}
	eventlog.ServerPlug(p.Inst.Comp.Frame, p.Inst.Graph.Index, p.Node.Pos)
	plug := placementInvalid
	if answer.Valid {
		plug = placementValid
	}
	p.Inst.Follow(p.Node, plug, p.State)
}

func vec3(v placement.Vec) expr.Vec3 {
	return expr.Vec3{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])}
}

// query reads the state's fields for the world, an unset one as the client's default. False when a field that is set cannot be
// read here, since a verdict without it would be a guess; the first such field is the one the warning names.
func (p *validatePlacement) query() (placement.Query, bool) {
	var q placement.Query
	r := placementReader{p: p}
	for _, name := range placementUnmodelled {
		if p.Field(name) != nil {
			r.fail(name)
		}
	}
	desc := data.Obj(p.Field(stuname.M_initialFindCast))
	q.Origin = r.vector(stuname.M_initialFindCast+".origin", desc[stuname.M_castStart])
	q.Dir = r.vector(stuname.M_initialFindCast+".dir", desc[stuname.M_castDir])
	q.Ref = r.vector(stuname.M_initialFindCast+".ref", desc[stuname.M_castUp])
	q.Length = r.number(stuname.M_initialFindCast+".length", desc["m_castLength"], 0)
	if preview := data.Obj(p.Field(placementPreview)); preview != nil {
		q.HasPreview = true
		q.PreviewOrigin, q.PreviewDir = r.vector(placementPreview+".origin", preview[stuname.M_castStart]), r.vector(placementPreview+".dir", preview[stuname.M_castDir])
		q.PreviewLength = r.number(placementPreview+".length", preview["m_castLength"], 0)
	}
	number := func(name string, def float32) float32 { return r.number(name, p.Field(name), def) }
	vector := func(name string) placement.Vec { return r.vector(name, p.Field(name)) }
	flag := func(name string, def bool) bool { return r.flag(name, p.Field(name), def) }
	q.SampleSpacing = number(stuname.M_initialFindCastRepeatRadius, 0)
	q.SideSpacing = number(stuname.M_initialFindCastEndConeRadius, 0)
	q.Facing = vector(stuname.M_initialFindCastValidationForward)
	q.Up = vector(stuname.M_initialFindCastValidateAgainstNormal)
	q.SlopeDegrees = number(stuname.M_initialFindCastValidateAgainstNormalToleranceDeg, 10)
	q.SideDegrees = number(stuname.M_initialFindCastRingNormalToleranceDeg, 10)
	q.StepHeight = number(stuname.M_initialCastPlaneThickness, 0.05)
	q.AnyFooting = flag(stuname.M_allowNonWalkable, false)
	q.Fallback = flag(stuname.M_invalidateOutOfPlayerCollision, false)
	q.FootingDiameter = number(stuname.M_supportCastWidth, 0)
	q.FootingSpacing = number(stuname.M_supportCastRingRadius, 0)
	q.FootingUp = number(stuname.M_supportCastStartHeightOffset, 0.1)
	q.FootingDown = number(stuname.M_supportCastLength, 0.2)
	q.Snap = flag(stuname.M_fixupToHigherCharCollision, false)
	q.BodyHeight = number(stuname.M_clearanceCheckHeight, 0)
	q.BodyRadius = number(stuname.M_clearanceCheckRadius, 0)
	q.CastFilter = filterAsset(p.Field(stuname.M_initialFindCastFilter))
	q.QueryFilter = filterAsset(p.Field("m_castFilter"))
	q.SightFilter = filterAsset(p.Field(stuname.M_lineOfSightFilterOverride))
	q.Self = p.Inst.Comp.Entity
	if cfg := p.Field(placementMoreIgnored); cfg != nil {
		switch v := p.Evaluate(cfg, false).(type) {
		case expr.Array:
			for _, e := range v {
				if id := expr.ToEntity(e); expr.ValidEntity(id) {
					q.Ignore = append(q.Ignore, id)
				}
			}
		case nil:
			r.fail(placementMoreIgnored)
		default:
			if id := expr.ToEntity(v); expr.ValidEntity(id) {
				q.Ignore = append(q.Ignore, id)
			}
		}
	}
	for _, cfg := range data.Lst(p.Field("m_ignoreEntities")) {
		if id := expr.ToEntity(p.Evaluate(cfg, false)); expr.ValidEntity(id) {
			q.Ignore = append(q.Ignore, id)
		}
	}
	if cfg := p.Field(stuname.M_validateSightToEntity); cfg != nil {
		if id := expr.ToEntity(p.Evaluate(cfg, false)); expr.ValidEntity(id) {
			q.Sight = id
			q.HardPoint = data.GUID(data.Obj(p.Field(stuname.M_validateSightToHardpoint))["m_hardPoint"])
		}
	}
	if r.failed != "" {
		p.Inst.Comp.Warn().Once(placementClass+"/"+r.failed, "%s: the field %s is not evaluated on the server: the placement is not decided", placementClass, r.failed)
		return placement.Query{}, false
	}
	return q, true
}

// filterAsset is the asset of a filter config var (STUConfigVarFilter): it holds an object in M_rayCastType, whose own
// M_rayCastType names the asset. 0 for none.
func filterAsset(cfg any) uint64 {
	return data.GUID(data.Obj(data.Obj(cfg)[stuname.M_rayCastType])[stuname.M_rayCastType])
}

// placementReader reads the state's config vars as the query's types and keeps the name of the first it could not read.
type placementReader struct {
	p      *validatePlacement
	failed string
}

func (r *placementReader) fail(name string) {
	if r.failed == "" {
		r.failed = name
	}
}

func (r *placementReader) number(name string, cfg any, def float32) float32 {
	if cfg == nil {
		return def
	}
	switch v := r.p.Evaluate(cfg, false).(type) {
	case int:
		return float32(v)
	case float64:
		return float32(v)
	}
	r.fail(name)
	return def
}

func (r *placementReader) vector(name string, cfg any) placement.Vec {
	if cfg == nil {
		return placement.Vec{}
	}
	v, ok := r.p.Evaluate(cfg, false).(expr.Vec3)
	if !ok {
		r.fail(name)
		return placement.Vec{}
	}
	return placement.Vec{float32(v.X), float32(v.Y), float32(v.Z)}
}

func (r *placementReader) flag(name string, cfg any, def bool) bool {
	if cfg == nil {
		return def
	}
	v := r.p.Evaluate(cfg, false)
	if v == nil {
		r.fail(name)
		return def
	}
	return expr.Truthy(v)
}
