// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// probePlaceClass is the capsule probe STUStatescriptStateTrackLastValidatedPosition (role ai.track_valid_position, STUStatescriptStateTrackLastValidatedPosition; one use, the Translocator 0xC19 n17). Stock class
// image+: begin clears the result (+0x1c0/+0x1d0 vector, the list +0x1f8) and binds the outputs, the
// update runs the search at every update while the state is on, end releases outputs
// 0, 1 and 2. The output getter answers slot 0 with the vector +0x1d0, slot 1 with the
// byte +0x311 and slot 2 with the list +0x1f8. 0xC19 reads out.00 m_out_lastValidPosition (#2478) as the TeleportTo destination n18/n131
// and out.02 m_out_haveValidPosition (#1598) as its verdict (n18 `#1598 ? #2478 : ...`, n19). A valid sample sets +0x311
// and +0x312. A blocked sample clears only +0x312, so the outputs keep the last valid sample until begin.
//
// CODE: the probe point P (+0xE8 m_trackPosition) is held at +0x1C0; with up
// (+0x108, nil = (0,1,0)), radius r (+0xF8 m_capsuleRadius), length L (+0xF0 m_capsuleHeight) and drop d (+0x100
// m_capsuleUpOffset) it tests a capsule whose lower centre is P + (r+d)*up and upper centre r+d+L-2r above P (the cast
// filter). Free: the place +0x1D0 is the lower centre with y - r (= P + d on y, the capsule's foot) and +0x311 found = 1.
// Blocked: when +0x313 is set and the overlap left the
// push-out allowed, it pushes the capsule out (contacts.PushOut: radius 1.25r grown in thirds, character solves,
// taken within half the segment + 1.25r), moves P there, re-tests the capsule at P' and takes P' + d when free. Code
// addresses: the brief's / are the same functions in the
// dump.
// A world that answers no capsule queries (no CapsuleWorld) gets P + d, found.
const probePlaceClass = stuname.STUStatescriptStateTrackLastValidatedPosition

var probePlaceOutputs = [3]string{stuname.M_out_lastValidPosition, stuname.M_out_lastValidPositionHistory, stuname.M_out_haveValidPosition}

type probePlace struct {
	runtime.Base
	place  expr.Vec3
	found  bool
	linked []*runtime.Var
	logged string // the last verdict written to the event log (eventlog.Probe), so a resting beacon logs once
	at     expr.Vec3
	step   string
}

func registerProbePlace(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &probePlace{Base: runtime.Base{State: s}} }, probePlaceClass)
}

func (p *probePlace) OnBegin() {
	p.place, p.found, p.linked = expr.Vec3{}, false, nil
	p.search()
	for slot, name := range probePlaceOutputs {
		if target, ok := expr.Lvalue(p.Field(name)); ok {
			p.linked = append(p.linked, p.Link(target, slot, 0.0, true, false))
		}
	}
	p.Ticks()
}

func (p *probePlace) OnEnd(finished bool) {
	p.log("end")
	for _, v := range p.linked {
		p.Unlink(v, false)
	}
	p.linked = nil
}

func (p *probePlace) Output(slot int) expr.Value {
	if slot == 0 {
		return p.place
	}
	return p.found
}

func (p *probePlace) Tick() { p.search() }

// log writes the probe's verdict (the probe point P, the step that decided, found and the place #2478) to the event log
// when the step or found changed since the last line, and always at the end (the verdict the translocate read).
func (p *probePlace) log(when string) {
	if !eventlog.On {
		return
	}
	key := fmt.Sprintf("%s %v", p.step, p.found)
	if when != "end" && key == p.logged {
		return
	}
	p.logged = key
	eventlog.Probe(when, p.step, p.found, [3]float64{p.at.X, p.at.Y, p.at.Z}, [3]float64{p.place.X, p.place.Y, p.place.Z})
}

func (p *probePlace) search() {
	p.step = "none"
	p.searchStep()
	p.log("tick")
}

func (p *probePlace) searchStep() {
	cfg := p.Field(stuname.M_trackPosition)
	if cfg == nil {
		return
	}
	at, ok := p.Evaluate(cfg, false).(expr.Vec3)
	if !ok {
		return
	}
	r := p.probeNumber(stuname.M_capsuleRadius)
	drop := p.probeNumber(stuname.M_capsuleUpOffset)
	span := p.probeNumber(stuname.M_capsuleHeight) - 2*r
	if span < 0 {
		span = 0
	}
	p.at = at
	foot := func(at expr.Vec3) expr.Vec3 { return expr.Vec3{X: at.X, Y: at.Y + drop, Z: at.Z} }
	w, ok := p.Inst.Comp.World.(CapsuleWorld)
	if !ok {
		p.place, p.found = foot(at), true
		return
	}
	filter, asset := filterOf(p.Field("m_castFilter"))
	q := CapsuleQuery{At: at, Low: expr.Vec3{Y: r + drop}, High: expr.Vec3{Y: r + drop + span}, Radius: r, Filter: filter, Asset: asset, Why: &p.step}
	blocked, allowed, moved, ran := w.Overlap(q, true)
	q.Why = nil
	if !ran {
		p.place, p.found = foot(at), true
		return
	}
	if !blocked {
		p.place, p.found = foot(moved), true // : lower(P') - r, P' written back by the overlap
		return
	}
	if pushes := p.Field(stuname.M_tryResolveNearbyValidPos); pushes == nil || !expr.Truthy(p.Evaluate(pushes, false)) || !allowed {
		return
	}
	q.At = moved
	pushed, ok := w.PushOut(q)
	if !ok {
		p.step += "+pushout-refused"
		return
	}
	q.At = pushed
	if blocked, _, _, _ := w.Overlap(q, false); !blocked {
		p.place, p.found = foot(pushed), true // : lower(P'') stored before the re-test, so its write-back is unused
		p.step += "+pushed"
	} else {
		p.step += "+retest-blocked"
	}
}

// CapsuleQuery is the capsule probe's capsule: the segment Low..High from At with a radius round it, in the node's filter.
type CapsuleQuery struct {
	At, Low, High expr.Vec3
	Radius        float64
	Filter        data.Object
	Asset         uint64
	Category      int
	Why           *string // when set, Overlap writes the step that decided: free, upray, downray, overlap, +sphere (push-out forbidden)
}

// CapsuleWorld is a world that answers the capsule probe's physics queries: Overlap (: blocked, push-out still allowed, the point P' it writes back; ran false when
// the world has no collision to ask) and PushOut (the depenetration: the place the capsule's At moves to, false when
// it is not taken).
type CapsuleWorld interface {
	Overlap(q CapsuleQuery, mayPush bool) (blocked, pushes bool, at expr.Vec3, ran bool)
	PushOut(q CapsuleQuery) (expr.Vec3, bool)
}

func (p *probePlace) probeNumber(name string) float64 {
	if cfg := p.Field(name); cfg != nil {
		return expr.Float(p.Evaluate(cfg, false))
	}
	return 0
}
