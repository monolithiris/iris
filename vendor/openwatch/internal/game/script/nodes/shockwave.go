// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"reflect"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

func registerShockwave(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &shockwave{Base: runtime.Base{State: s}} },
		"STUStatescriptStateShockwave")
}

// shockwave is a front that runs its distance (m_distance) at its speed (m_speed) from the state's begin: the state
// finishes when the front has run it, at once when it is instant (m_instantTravel). A ticked one (m_useNewShockwave) finishes at the
// end of the frame its last tick falls in.
//
// Who the front hits is the target search of a TrackTargets state over the sector the front covers (from the origin
// m_lineOfSightOverrideStartPos or m_posOffset, along the yaw m_coneYawInDegrees, m_coneWidthInDegrees degrees wide, its filters and its line of sight, at most
// m_contactSetAngleInDegreesBetween of them, nearest first), with the front's radius as the search's: the whole distance at once when the wave
// is instant, the speed's share of the time since it began otherwise, the list only growing. The entities go into the
// output variable m_out_Targets as an array, before the state's subgraph begins (HYPOTHESIS for the sector: the fields are
// the search's own and the data of the Uppercut, 60 degrees and 8 m, and Earthshatter, 50 and 20, read as one; a wave
// that is not ticked walks the ground and a ticked one tests its band: query.inBand, query.walks). A world that runs no target search leaves the list as it was.
// After commit bd2698de.
type shockwave struct {
	runtime.Base
	begun int
	// beganFrame is the frame of the begin: an instant wave ends at its first update in a later frame, so that the frame
	// written at the end of its begin's frame carries it on (s120).
	beganFrame int
	dist       float64
	speed      float64
	grows      bool
	instant    bool
	hit        []uint32
	searched   bool

	frame      WaveFrame
	band       []waveSegment
	banded     bool
	front      float64
	rise, drop float64
}

// Payload is the band and the front a ticked wave's clients draw its effect from (see waveSegment).
func (s *shockwave) Payload() runtime.Payload {
	if !s.banded {
		return nil
	}
	return runtime.Payload{"has_list": true, "n": len(s.band), "items": waveBandItems(s.band), "f": s.front}
}

// beginBand lays the band of a ticked wave that runs in a world that tells its frame.
func (s *shockwave) beginBand() {
	framer, ok := s.Inst.Comp.World.(WaveFramer)
	if !ok {
		return
	}
	// The frame's origin is the centre m_posOffset, not the sight
	// origin m_lineOfSightOverrideStartPos a search swaps in. INFERRED that +0x110 is that field: the read rules drop a band that starts 2 m over the floor.
	shadow := s.searchShadow(0)
	if centre := s.Node.Fields["m_posOffset"]; centre != nil {
		fields := make(data.Object, len(shadow.Node.Fields))
		for k, v := range shadow.Node.Fields {
			fields[k] = v
		}
		fields["m_posOffset"] = centre
		node := *shadow.Node
		node.Fields = fields
		shadow.Node = &node
	}
	frame, ok := framer.WaveFrame(shadow)
	if !ok {
		return
	}
	s.frame, s.band, s.banded = frame, waveBandBegin(frame), true
	s.rise, s.drop = expr.Float(s.EvalField("m_maxStepUpHeight", false)), expr.Float(s.EvalField("m_maxStepDownHeight", false))
}

func (s *shockwave) OnEnter() {
	s.begun, s.hit, s.searched, s.grows = s.Now(), nil, false, false
	s.beganFrame = s.Inst.Comp.Frame
	s.band, s.banded, s.front = nil, false, 0
	dist, speed, spanned := s.span()
	instant := false
	if f := s.Field("m_instantTravel"); f != nil && expr.Truthy(s.Evaluate(f, false)) {
		instant = true
	}
	if spanned {
		s.dist, s.speed = dist, speed
	}
	switch {
	case instant && spanned:
		s.reach(dist)
	case instant:
		s.reach(math.Inf(1))
	case spanned:
		s.reach(0)
		s.grows = true
		s.Ticks()
	}
	if instant {
		// Its children and its begin plug's states have begun when it ends (the retail server's Uppercut: the search under
		// it found a barrier and its transition began the 500 damage), so it ends at its first update, not at its begin
		// where its queued finish would drop the begins of its subgraph.
		s.instant = true
		s.Ticks()
		return
	}
	if !spanned {
		return
	}
	seconds := dist / max(speed, 1e-5)
	ticked := s.Field("m_useNewShockwave")
	if ticked == nil || !expr.Truthy(s.Evaluate(ticked, false)) {
		s.RequestFinish(int(seconds * 1000))
		return
	}
	comp := s.Inst.Comp
	s.beginBand()
	frames := max(int(math.Ceil(seconds*1000/float64(comp.FrameMS)-1e-9)), 1)
	s.RequestFinish((comp.Frame+frames)*comp.FrameMS + comp.FrameMS - 1 - s.Now())
}

// OwnersOwn reports that the owner's client runs the state itself, so the owner's frames leave it out (driver sendsState): an
// instant wave, which the owner's client begins and ends by its own chain (the Seismic Slam's 37 -> 60 -> 44, the only
// instant one in the data). A frame with it on that reached the owner's client before its own begin began it from the frame,
// where the client follows no link to a networked node, and the explosion off its begin plug (0B27 n102) was lost
// (glorp-doom's moveTo/shockwave, 2026-10-14: there no frame had it on). The other clients still get it on in one frame (s120).
func (s *shockwave) OwnersOwn() bool { return s.instant }

func (s *shockwave) Tick() {
	if s.instant && s.Inst.Comp.Frame > s.beganFrame {
		s.instant = false
		s.RequestFinish(0)
	}
	if s.grows {
		front := math.Min(s.dist, s.speed*float64(s.Now()-s.begun)/1000)
		s.reach(front)
		if s.banded {
			s.front = front
			s.band = waveBandAdvance(s.band, s.frame, front, s.speed*float64(s.Inst.Comp.FrameMS)/1000, s.rise, s.drop)
		}
	}
	s.Base.Tick()
}

// reach finds the entities the front has reached at this radius and writes them to the output variable when the list grew.
func (s *shockwave) reach(radius float64) {
	searcher, ok := s.Inst.Comp.World.(TargetSearcher)
	if !ok {
		return
	}
	found, runs := searcher.SearchTargets(s.searchShadow(radius))
	if !runs {
		return
	}
	s.searched = true
	grew := false
	for _, id := range found {
		if !slices.Contains(s.hit, id) {
			s.hit = append(s.hit, id)
			grew = true
		}
	}
	// The client writes when an entity joined or the variable holds no list, an empty one too.
	if !grew && holdsList(s.State, "m_out_Targets") {
		return
	}
	if target, ok := expr.Lvalue(s.Field("m_out_Targets")); ok {
		items := make(expr.Array, len(s.hit))
		for i, id := range s.hit {
			items[i] = expr.Entity{ID: id}
		}
		s.Inst.Write(target, true, items)
	}
}

// searchShadow is the state as a target search of the front's radius sees it.
func (s *shockwave) searchShadow(radius float64) *runtime.State {
	fields := make(data.Object, len(s.Node.Fields)+4)
	for k, v := range s.Node.Fields {
		fields[k] = v
	}
	fields["m_radius"] = data.Object{"$": "STUConfigVarFloat", "m_jitPtr": 0, "m_value": radius}
	fields["m_maxNumberOfTargets"] = s.Node.Fields["m_contactSetAngleInDegreesBetween"]
	fields["$shockwave"] = true // query.ShockwaveField (that package imports this one): the client's wave shape
	if origin := s.Node.Fields["m_lineOfSightOverrideStartPos"]; origin != nil && s.Node.Fields["m_posEntity"] == nil {
		if centre := s.Node.Fields["m_posOffset"]; centre != nil {
			fields["$waveBandOrigin"] = centre // query.WaveBandOriginField: the band's own origin, which the swap below hides
		}
		fields["m_posOffset"] = origin
	}
	shadow := *s.State
	node := *s.Node
	node.Fields = fields
	shadow.Node = &node
	return &shadow
}

// span is the front's distance and speed, evaluated; a value that is no number leaves the span unknown. Where both are
// one float times the same operand (the scaled form) and the runtime does not answer that operand, the operand cancels
// and the two floats are taken.
func (s *shockwave) span() (dist, speed float64, ok bool) {
	dc, sc := s.Field("m_distance"), s.Field("m_speed")
	if dc == nil || sc == nil {
		return 0, 0, false
	}
	if fd, od, okd := scaled(dc); okd {
		if fs, os, oks := scaled(sc); oks && reflect.DeepEqual(od, os) && s.Evaluate(od, false) == nil {
			return fd, fs, true
		}
	}
	d, sp := s.Evaluate(dc, false), s.Evaluate(sc, false)
	if !number(d) || !number(sp) {
		return 0, 0, false
	}
	return expr.Float(d), expr.Float(sp), true
}

// scaledForm is the expression "float 0 times config variable 0".
var scaledForm = []int{6, 0, 14, 0, 25, 0}

// scaled is an expression's float and its one operand when the expression is the scaled form.
func scaled(cfg any) (float64, any, bool) {
	v := data.Obj(cfg)
	if data.Str(v["$"]) != "STUConfigVarExpressionTyped" {
		return 0, nil, false
	}
	e := data.Obj(v["m_expression"])
	var ops []int
	for _, op := range data.Lst(e["m_opcodes"]) {
		ops = append(ops, data.Int(op))
	}
	floats, operands := data.Lst(e["m_floatLiterals"]), data.Lst(v["m_configVars"])
	if !slices.Equal(ops, scaledForm) || len(floats) != 1 || len(operands) != 1 {
		return 0, nil, false
	}
	return data.Float(floats[0]), operands[0], true
}

func number(v expr.Value) bool {
	switch v.(type) {
	case int, float64:
		return true
	}
	return false
}
