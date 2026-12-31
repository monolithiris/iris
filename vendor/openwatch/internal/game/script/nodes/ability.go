// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"
	"strings"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/graph"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

func registerAbility(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &Ability{Base: runtime.Base{State: s}, rate: 1.0} },
		"STUStatescriptStateAbility")
	r.Handler(showAbilityState, "STUStatescriptActionSetAbilityValue")
}

// Ability flags.
const (
	AbilityRunning = 1
	abilityPushed  = 2
	abilityHeld    = 4
)

type press struct {
	time, button, activation int
}

// Ability is an ability on a button, as the PC client runs it: update, keep, start
// , stop, push, stack hook, output, field
// offsets from the class's field list. The start check: a buffered press of the start button (within the early-press time, for this activation) or the
// start button held, the cooldown at 0, the start and continue conditions true, and the stack variable taking the
// "starting" priority.
//
// Every update while active: a running ability checks whether it keeps running (else it stops); one that is not
// running checks whether it can start. Keep: with no hold button (or m_disableAutoHoldCancel set) a press of the stop button
// stops it, and when that is the start button the press is latched (flag 4) so that it does not start it again
// while it is down; with a hold button, letting it go stops it; then the continue condition and the stack
// variable's "continuing" priority. An ability with a stack variable and a priority to set (m_stackPriorityToSet) does not
// start at once: it pushes itself onto the variable (flag 2, slot 1, value true) and starts when its entry is the
// top; when its entry is no longer the top it stops. Running (flag 1): the ability subgraph, the on-start plug and
// its variables. The cooldown variable is linked as slot 0: it falls by rate per second from the value last written
// to it, and its readers hear of it when it reaches 0.
type Ability struct {
	matrixFrom expr.Vec3 // the body's feet at the run's begin (eventlog.AbilityMoved)
	runtime.Base
	items    []runtime.PayloadItem // PayloadItems' list
	told     runtime.Payload       // what observers are told of the running cooldown (RemotePayload)
	restarts int                   // restart's count; toldOf is its value when told was made
	toldOf   int
	Flags    int
	presses  []press
	cur      float64
	rate     float64
	last     int
	v        *runtime.Var
	stackVar *runtime.Var
	cooled   bool    // the readers of the cooldown variable were told it reached 0
	written  float64 // the cooldown as last written (restart): what its readers saw before it fell to 0
	starts   int     // the runs begun (bench matrix: a run that ends within its tick still counts)
	waiting  bool    // its last start check had a press or its button down and only the cooldown, a condition or the stack against it
	// read is what the node's fields hold, read once per node (the graph data does not change): Lvalue and a field lookup by name
	// were a tick's most asked map reads
	read abilityRead
}

// abilityRead is an Ability node's fields as its updates read them (Ability.fields).
type abilityRead struct {
	node                               *graph.Node
	buttons                            [3]any // m_startButton, m_holdButton, m_stopButton
	early, stackPriority               any    // m_earlyPressDuration, m_stackPriorityToSet
	cooldown, stack                    expr.VarRef
	hasCooldown, hasStack, stackVarSet bool // Lvalue of m_out_CooldownVar and m_out_StackVar; m_out_StackVar set
}

// fields is the node's fields, read the first time a node asks.
func (a *Ability) fields() *abilityRead {
	if r := &a.read; r.node != a.Node {
		r.node = a.Node
		r.buttons = [3]any{a.Field("m_startButton"), a.Field("m_holdButton"), a.Field("m_stopButton")}
		r.early, r.stackPriority = a.Field("m_earlyPressDuration"), a.Field("m_stackPriorityToSet")
		r.cooldown, r.hasCooldown = expr.Lvalue(a.Field("m_out_CooldownVar"))
		r.stack, r.hasStack = expr.Lvalue(a.Field("m_out_StackVar"))
		r.stackVarSet = a.Field("m_out_StackVar") != nil
	}
	return &a.read
}

// Waiting reports whether the ability's last start check found its button pressed or down and only the cooldown, a condition or
// the stack in the way: its owner's client starts it itself at the update that finds it free (driver deltaBuild.begin). After
// glorp-doom's.
func (a *Ability) Waiting() bool { return a.waiting }

// Busy reports whether the ability runs or waits on its stack variable (glorp-doom's).
func (a *Ability) Busy() bool { return a.Flags&(AbilityRunning|abilityPushed) != 0 }

func (a *Ability) OnBegin() {
	a.Flags = 0
	a.restart()
	a.Ticks()
}

func (a *Ability) cooldownRate() float64 {
	modifier := a.Inst.Comp.EntityVar(3652, false)
	rate := 1.0
	if modifier != nil {
		if value := modifier.Value(); value != nil {
			rate = expr.F32(expr.Float(value) + 1.0)
		}
	}
	if scalar := a.Field("m_cooldownRateScalar"); scalar != nil {
		return expr.F32(rate * expr.Float(a.Evaluate(scalar, false)))
	}
	return rate
}

// CooldownLeft is the cooldown variable's value now: the seconds the ability still cools (the variable Set Ability Cooldown's
// STUStatescriptActionSetAbilityValue writes, read back for the Workshop's Ability Cooldown); 0 without one.
func (a *Ability) CooldownLeft() float64 {
	target, ok := expr.Lvalue(a.Field("m_out_CooldownVar"))
	if !ok {
		return 0
	}
	if v := a.Inst.FindVar(target.Scope, target.ID, false); v != nil {
		return atLeastZero(expr.Float(v.Value()))
	}
	return 0
}

// restart takes the cooldown from the variable's value now (a write to it restarts it).
func (a *Ability) restart() {
	target, ok := expr.Lvalue(a.Field("m_out_CooldownVar"))
	if !ok {
		return
	}
	v := a.Inst.FindVar(target.Scope, target.ID, true)
	if a.v == v {
		v.WithoutLinksOf(a.State)
	}
	a.cur = atLeastZero(expr.Float(v.Base()))
	a.restarts++
	a.written = a.cur
	a.rate = a.cooldownRate()
	a.last = a.Now()
	a.cooled = a.cur <= 0
	// The client's link: the level and above of the m_stackPriorityToSet
	// record. The frames send it as it is, and the client's compare
	// keeps its own link only when the level, above and +41 are the same (glorp-doom's restart).
	record := a.StackPriority(a.Field("m_stackPriorityToSet"))
	a.v = a.Link(target, 0, record.Level, record.Above, false)
	if a.cur > 0 {
		eventlog.CooldownStarted(a.MatrixButton(), a.cur)
	}
	// -: the first end timer (param 2) goes, then the end comes as the re-base posts it
	a.CancelTimer(2)
	a.postEnd()
}

// cooldownEpsilon is the client's float epsilon (0x37480000, 1.1920929e-05) a rate must be above for an end timer.
var cooldownEpsilon = expr.F32(1.1920928955078125e-05)

// postEnd is the end timer (param 2) of restart and rebase: while some cooldown is left
// and the rate is above cooldownEpsilon, at now + max(1, round(left / rate * 1000)), the division first, in float32.
func (a *Ability) postEnd() {
	if ms, ok := endDelay(a.cur, a.rate); ok {
		a.TimerAt(ms, 2, false)
	}
}

// endDelay is the delay of the end timer for what is left at the rate; false: none is posted.
func endDelay(left, rate float64) (int, bool) {
	if left <= 0 || rate <= cooldownEpsilon {
		return 0, false
	}
	return max(1, expr.RoundHalfAway(expr.F32(expr.F32(left/rate)*1000.0))), true
}

func (a *Ability) remaining() float64 {
	elapsed := expr.F32(float64(a.Now() - a.last))
	return atLeastZero(expr.F32(expr.F32(expr.F32(elapsed*-ms())*a.rate) + a.cur))
}

// Output is slot 0: the cooldown left (the cooldown variable); slot 1: true (the stack variable).
func (a *Ability) Output(slot int) expr.Value {
	if slot == 0 {
		return a.remaining()
	}
	return true
}

func (a *Ability) VarWritten(v *runtime.Var) {
	if v == a.v {
		a.restart()
		// case 4: the key is lit while the stored value is above 0.
		a.keyLighting(a.cur > 0)
	}
}

// keyLighting is (state, lit), the ability key's lighting: the start button m_startButton (+0x158) 35 / 36 / 37
// picks the entity variable 0x195A / 0x195B / 0x195C, written (only when it differs) to 2 when lit, else 1. Its callers are
// shared Ability code with no client-side gate: event 4 and
// the cooldown re-base, so the server keeps it as the client does (its reader
// is the client-only graph 0xB3B).
func (a *Ability) keyLighting(lit bool) {
	var id int
	switch a.StartButton() {
	case 0x23:
		id = 0x195A
	case 0x24:
		id = 0x195B
	case 0x25:
		id = 0x195C
	default:
		return
	}
	value := 1
	if lit {
		value = 2
	}
	target := expr.VarRef{Scope: expr.EntityScope, ID: id}
	if v := a.Inst.FindVar(target.Scope, target.ID, false); v != nil && expr.Int(v.Value()) == value {
		return
	}
	// a queued write: it lands at the
	// component's next stop, after the event that lit the key
	a.Inst.WriteQueued(target, true, value)
}

// buttonID is the button of the node's button field: 0 m_startButton, 1 m_holdButton, 2 m_stopButton.
func (a *Ability) buttonID(field int) int {
	if cfg := a.fields().buttons[field]; cfg != nil {
		return expr.Int(a.Evaluate(cfg, false))
	}
	return 0
}

// StartButton is the logical button that starts the ability (m_startButton).
func (a *Ability) StartButton() int { return a.buttonID(0) }

func (a *Ability) buttons() (start, hold, stop int) {
	return a.buttonID(0), a.buttonID(1), a.buttonID(2)
}

func (a *Ability) held(button int) bool {
	comp := a.Inst.Comp
	return slices.Contains(comp.Held, button) && len(comp.Disabled[button]) == 0
}

func (a *Ability) Button(button int, pressed bool) {
	if button == 0 || len(a.Inst.Comp.Disabled[button]) > 0 {
		return
	}
	start, hold, stop := a.buttons()
	if button == start || button == hold || button == stop {
		// The client's hook: for the hold, start or stop button (config +0x150 / +0x158 /
		// +0x160) that no DisableLogicalButton holds, a press (edge +0x34 set) records {now, button, the
		// activation counter word [state+0x44] as it is} in the list +0x280; then press or release posts timer param 1 at now
		// unless one is queued, active or not: no +1, no active check. The release's timer runs the
		// keep check at the release edge's own time, so a hold ability stops in the frame the button comes up.
		if pressed {
			a.presses = slices.DeleteFunc(slices.Clone(a.presses), func(p press) bool { return a.Now()-p.time >= 2000 })
			a.presses = append(a.presses, press{a.Now(), button, a.Counter & 0xFFFF})
		}
		if !a.TimerPending(1) {
			a.TimerAt(0, 1, true)
		}
	}
}

// peekPress finds a press of the button still inside the early-press window, without using it up.
func (a *Ability) peekPress(button int) (int, bool) {
	limit := 0
	if early := a.fields().early; early != nil {
		limit = secondsToMS(a.Evaluate(early, false))
	}
	for i, p := range a.presses {
		if p.button == button && a.Now()-p.time <= limit && p.activation <= a.Counter {
			return i, true
		}
	}
	return 0, false
}

func (a *Ability) dropPress(i int) {
	a.presses = slices.Delete(slices.Clone(a.presses), i, i+1)
}

func (a *Ability) takePress(button int) bool {
	i, ok := a.peekPress(button)
	if ok {
		a.dropPress(i)
	}
	return ok
}

func (a *Ability) Tick() {
	// Every update begins with the cooldown re-base, which
	// writes the key lighting from what is left; the begin sets the state ticking
	// , so an idle hero's keys hold 1 as on the client.
	a.rebase()
	a.cool()
	a.settleLink()
	a.activate()
}

// settleLink is the update's cooldown block after the re-base (the branch where or
// m_godmodeCancelsCooldown is false; the other one is not modelled): the cooldown variable is read with its links (ToFloat
// ); linked and at most 0 it is let go with 0.0 written to its base, unlinked and above
// 0 the cooldown restarts from it. So a later write of the variable stays as written (Mercy's Valkyrie sets #61 to
// the int 0, graph 0x6E n58) and a write while unlinked restarts the cooldown at the next update, not at the write.
func (a *Ability) settleLink() {
	f := a.fields()
	target, ok := f.cooldown, f.hasCooldown
	if !ok {
		return
	}
	v := a.Inst.FindVar(target.Scope, target.ID, false)
	if v == nil {
		return
	}
	// the read names the Ability as its reader: a later write wakes it
	// (DependencyChanged), so a write while unlinked restarts the cooldown at the write's clock
	a.Watch(v)
	left := expr.Float(v.Value())
	switch {
	case a.v == nil && left > 0:
		a.restart()
	case a.v != nil && left <= 0:
		a.v = nil
		before := v.Value()
		v.SetBase(0.0)
		v.WithoutLinksOf(a.State)
		a.Inst.Changed(v, before)
	}
}

// rebase is the cooldown re-base that begins every update: what is left is stored back each time (+0x268 =
// max(0, +0x268 - float(now - last) * 0.001f * rate), last +0x260 = now, -), the rate re-read after it
// , the key lit from the stored value, and while some is left and the rate is above
// 1.1920929e-05 the end timer is set again for round(left / rate * 1000) ms, at least 1. The
// stored value falls by one float step per update, so at the first end timer a remainder of a few ulps can be left: the key
// then stays lit one more update, as the client's does (DLL desync 0x195A/B c=2 s=1, fresh_w144 item 12).
// rebasedLeft is the stored cooldown after one re-base step: max(0, left - float(ms) * 0.001f * rate).
func rebasedLeft(left, elapsedMS, rate float64) float64 {
	return atLeastZero(expr.F32(left - expr.F32(expr.F32(expr.F32(elapsedMS)*ms())*rate)))
}

func (a *Ability) rebase() {
	if a.cur <= 0 {
		a.keyLighting(false) // ja not taken: with lit false, nothing stored
		return
	}
	now := a.Now()
	elapsed := expr.F32(float64(now - a.last))
	a.last = now
	a.cur = rebasedLeft(a.cur, elapsed, a.rate)
	a.rate = a.cooldownRate()
	a.keyLighting(a.cur > 0)
	// : the first end timer goes whatever is left; a new one only while some is left and the rate allows (postEnd)
	a.CancelTimer(2)
	a.postEnd()
}

func (a *Ability) Timer(param int) {
	if param == 1 || param == 2 {
		// Both are the update: the re-base and the key lighting from
		// what is left, the cooldown link's settling, then the start or keep.
		a.rebase()
		a.cool()
		a.settleLink()
		a.activate()
	}
}

// DependencyChanged is vt+0xC8: a variable the update read changed (the cooldown, settleLink); the state ticks
// and timer 1 is posted at now unless one is queued, so the update runs at this clock.
func (a *Ability) DependencyChanged() {
	a.Ticks()
	if !a.TimerPending(1) {
		a.TimerAt(0, 1, true)
	}
}

// cool tells the readers of the cooldown variable, once, that the cooldown reached 0: it falls with time, and no write
// says so.
func (a *Ability) cool() {
	if a.cooled || a.v == nil || a.remaining() > 0 {
		return
	}
	a.cooled = true
	// the value before is the one written, not a.cur: the re-base just ahead of this stored 0 in a.cur, so a.cur as the value
	// before equalled the 0 read now, Changed saw no change and no reader was told (bs1: Sigma's 0x1B55 n158 switch on !#61
	// stayed false after the recall's 2 s cooldown, so Experimental Barrier never threw again).
	a.Inst.Changed(a.v, a.written)
}

func (a *Ability) PlugEnter(inputPath string) bool {
	if inputPath == "m_stopAbility" { // m_stopAbility
		a.Stop()
		return true
	}
	return a.Base.PlugEnter(inputPath)
}

func (a *Ability) condition(name string) bool {
	cfg := a.Field(name)
	return cfg == nil || expr.Truthy(a.Evaluate(cfg, true))
}

func (a *Ability) stackAllows(name string) bool {
	f := a.fields()
	target, ok := f.stack, f.hasStack
	if !ok || a.Field(name) == nil {
		return true
	}
	v := a.Inst.FindVar(target.Scope, target.ID, true)
	a.Watch(v)
	return runtime.WouldStackToTop(v, a.StackPriority(a.Field(name)), a.State)
}

func (a *Ability) stacked() bool {
	f := a.fields()
	return f.stackVarSet && f.stackPriority != nil
}

func (a *Ability) activate() {
	flag := AbilityRunning
	if a.stacked() {
		flag = abilityPushed
	}
	switch {
	case a.Flags&flag != 0:
		if !a.keep() {
			a.Stop()
		}
	case a.canStart():
		if a.stacked() {
			a.push()
		} else {
			a.startAbility()
		}
	}
}

func (a *Ability) canStart() bool {
	a.waiting = false
	start, hold, _ := a.buttons()
	pressed := false
	pressIndex := 0
	if start != 0 {
		pressIndex, pressed = a.peekPress(start)
		if !pressed {
			if !a.held(start) {
				a.Flags &^= abilityHeld
				return false
			}
			if a.Flags&abilityHeld != 0 {
				return false
			}
		}
	} else if hold != 0 && !a.held(hold) {
		return false
	}
	// The start check asks the stack variable (+0x1c0) for each priority it has, the starting one
	// m_stackPriorityForStarting (+0x1d0), the continuing one m_stackPriorityForContinuing (+0x1c8) and the one to set m_stackPriorityToSet (+0x1d8), whether it would go
	// to the top; any no fails the start, and the press it took goes back to the list +0x280
	// , so a press made while another ability holds the variable at the same priority (Rocket Punch pressed
	// during Rising Uppercut, both on #33) starts when that one leaves, inside the early-press window (df1).
	// The same check asks whether the owner is dead unless
	// m_allowAbilityToStartWhileDead is true; a dead owner fails the start like a false condition.
	ready := a.remaining() <= 0 && a.condition("m_startCondition") && a.condition("m_continueCondition") && !a.deadRefuses("m_allowAbilityToStartWhileDead") &&
		a.stackAllows("m_stackPriorityForStarting") && a.stackAllows("m_stackPriorityForContinuing") && a.stackAllows("m_stackPriorityToSet")
	if !ready {
		a.waiting = pressed || hold != 0 || a.held(start)
		return false // a press waits, with its own time: it lapses after the early-press window
	}
	if pressed {
		a.dropPress(pressIndex)
		// one start uses up every press of the button waiting: a quick run of presses must not start it again
		a.presses = slices.DeleteFunc(slices.Clone(a.presses), func(p press) bool { return p.button == start })
	}
	if start != 0 {
		a.Flags |= abilityHeld
	}
	return true
}

func (a *Ability) keep() bool {
	start, hold, stop := a.buttons()
	if a.Flags&abilityHeld != 0 && !a.held(start) {
		a.Flags &^= abilityHeld
	}
	keepHeld := a.Field("m_disableAutoHoldCancel")
	if hold == 0 || (keepHeld != nil && expr.Truthy(a.Evaluate(keepHeld, true))) {
		if stop != 0 && a.takePress(stop) {
			if stop == start {
				a.Flags |= abilityHeld // the stopping press must not start it again while it is down
			}
			return false
		}
	} else if !a.held(hold) {
		return false
	}
	// The keep check ends with the continue condition (+0x1a0), the owner alive unless
	// m_allowAbilityToContinueWhileDead is true, and the stack variable at the priority for continuing.
	return a.condition("m_continueCondition") && !a.deadRefuses("m_allowAbilityToContinueWhileDead") && a.stackAllows("m_stackPriorityForContinuing")
}

// deadRefuses: the owner is dead and the node's allow field is not true.
func (a *Ability) deadRefuses(allow string) bool {
	if !a.Inst.Comp.OwnerDead {
		return false
	}
	cfg := a.Field(allow)
	return cfg == nil || !expr.Truthy(a.Evaluate(cfg, true))
}

// push puts the ability onto the stack variable at the priority to set; the stack hook starts it when it is the top.
func (a *Ability) push() {
	target, _ := expr.Lvalue(a.Field("m_out_StackVar"))
	priority := a.StackPriority(a.Field("m_stackPriorityToSet"))
	a.Flags |= abilityPushed
	a.stackVar = a.Inst.FindVar(target.Scope, target.ID, true)
	a.Link(target, 1, priority.Level, priority.Above, true)
}

func (a *Ability) StackChanged(v *runtime.Var) {
	if v != a.stackVar || !a.Active || a.Flags&abilityPushed == 0 {
		return
	}
	var top *runtime.Link
	if len(v.Links) > 0 {
		top = &v.Links[len(v.Links)-1]
	}
	if top != nil && top.State == a.State && top.Slot == 1 {
		if a.Flags&AbilityRunning == 0 {
			a.startAbility()
		}
	} else {
		a.Stop()
	}
}

func (a *Ability) setVars(name string) {
	for _, item := range data.Lst(a.Field(name)) {
		if o, ok := item.(data.Object); ok {
			value := a.Evaluate(o["m_value"], false)
			target, has := expr.Lvalue(o["m_out_Var"])
			a.Inst.Write(target, has, value)
		}
	}
}

func (a *Ability) startAbility() {
	a.Flags |= AbilityRunning
	a.starts++
	if eventlog.On {
		ends, cool := a.matrixShape()
		eventlog.AbilityBegan(a.MatrixButton(), a.Inst.Graph.Index, a.Node.Pos, ends, cool, a.Inst.Comp.Entity)
		a.matrixFrom = a.Inst.Comp.World.Position(a.Inst.Comp.Entity)
	}
	a.Inst.Follow(a.Node, "m_abilitySubgraph", a.State)
	a.Inst.Follow(a.Node, "m_onAbilityStart", a.State)
	a.setVars("m_varsToSetOnAbilityStart")
}

// Stop takes the ability off the stack variable, then out of running: the subgraph exits, the on-stop plug and its
// variables.
func (a *Ability) Stop() {
	if a.Flags&abilityPushed != 0 {
		a.Flags &^= abilityPushed
		v := a.stackVar
		a.stackVar = nil
		if v != nil {
			a.Unlink(v, false)
		}
	}
	if a.Flags&AbilityRunning != 0 {
		a.Flags &^= AbilityRunning
		if eventlog.On {
			at := a.Inst.Comp.World.Position(a.Inst.Comp.Entity)
			eventlog.AbilityMoved(a.MatrixButton(), math.Hypot(at.X-a.matrixFrom.X, at.Z-a.matrixFrom.Z), at.Y-a.matrixFrom.Y)
			eventlog.AbilityPlace(a.MatrixButton(), [3]float64{a.matrixFrom.X, a.matrixFrom.Y, a.matrixFrom.Z}, [3]float64{at.X, at.Y, at.Z})
		}
		eventlog.AbilityEnded(a.MatrixButton())
		a.Inst.ExitSubgraph(a.Node, "m_abilitySubgraph")
		a.Inst.Follow(a.Node, "m_onAbilityStop", a.State)
		a.setVars("m_varsToSetOnAbilityStop")
	}
}

// MemberAborted stops a running ability whose interruptible flag (m_buttonDownMustBeWitnessed) is true when a state of its running
// subgraph (m_abilitySubgraph) is aborted from outside the ability: an interruption. An abort that comes from the ability's own
// flow is none: a state of the subgraph that aborts another one (a jump that breaks off a flight) leaves the states after it as the
// rest of the run. An ability without the flag goes on whatever is aborted from outside.
func (a *Ability) MemberAborted(member *runtime.State) {
	flag := a.Field("m_buttonDownMustBeWitnessed")
	if a.Flags&AbilityRunning == 0 || flag == nil || !expr.Truthy(a.Evaluate(flag, false)) {
		return
	}
	if a.Inst.Within(a.Node, member.AbortedFrom) {
		return
	}
	sub, _ := a.Node.Fields["m_abilitySubgraph"].(data.Object)
	for _, index := range data.Lst(sub["m_subgraphStateIndices"]) {
		if data.Int(index) == member.Index {
			a.Stop()
			return
		}
	}
}

func (a *Ability) OnEnd(finished bool) {
	a.Flags &^= abilityHeld
	a.Stop()
	if a.v != nil {
		v := a.v
		a.v = nil
		before := v.Value()
		v.SetBase(a.remaining())
		v.WithoutLinksOf(a.State)
		a.Inst.Changed(v, before)
	}
}

func (a *Ability) Payload() runtime.Payload {
	return runtime.Payload{"flags": a.Flags, "cur": a.cur, "rate": a.rate, "last": a.last}
}

// RemotePayload implements runtime.RemotePayloader: a running cooldown is told once, as it began, and again when its rate or flags
// change. The client's copy counts it down from there, and the
// cooldown variable goes bound to that copy with the charge under it (observers' varFilter), as an owner's goes (cooling, driver).
// At 0 the Ability goes as its payload and the variable as 0.0 with no writer.
func (a *Ability) RemotePayload() (runtime.Payload, bool) {
	if a.remaining() <= 0 {
		return nil, false
	}
	if a.told == nil || a.toldOf != a.restarts || a.told["rate"] != a.rate || a.told["flags"] != a.Flags {
		a.told, a.toldOf = a.Payload(), a.restarts
	}
	return a.told, true
}

// JoinItems is the cooldown as it stands, for a client that was not there at its begin.
func (a *Ability) JoinItems() []runtime.PayloadItem { return a.PayloadItems() }

// PayloadItems is Payload as the list sorted by name (runtime.PayloadItemsOf), made with no map, and the one list while its values
// stay: a capture every tick only holds and compares it.
func (a *Ability) PayloadItems() []runtime.PayloadItem {
	if i := a.items; i == nil || !sameBits(i[0].Value, a.cur) || i[1].Value != a.Flags || i[2].Value != a.last || !sameBits(i[3].Value, a.rate) {
		a.items = []runtime.PayloadItem{{Name: "cur", Value: a.cur}, {Name: "flags", Value: a.Flags}, {Name: "last", Value: a.last}, {Name: "rate", Value: a.rate}}
	}
	return a.items
}

// sameBits reports whether a kept value is exactly f: == takes -0 for 0, and the list must hold what Payload would.
func sameBits(kept any, f float64) bool {
	x, _ := kept.(float64)
	return math.Float64bits(x) == math.Float64bits(f)
}

// atLeastZero is Python's max(0.0, x): 0 unless x is above it (so NaN gives 0).
func atLeastZero(x float64) float64 {
	if x > 0 {
		return x
	}
	return 0
}

// matrixShape says what in the ability's data can end its run and what counts its uses (eventlog.AbilityBegan).
func (a *Ability) matrixShape() (ends, cool string) {
	var parts []string
	if len(a.Node.Links("m_abilitySubgraph")) > 0 {
		parts = append(parts, "run")
	}
	if a.Field("m_stopButton") != nil {
		parts = append(parts, "stop")
	}
	if a.Field("m_holdButton") != nil {
		parts = append(parts, "hold")
	}
	if stopLinked(a.Inst.Graph.Nodes, a.Node.Pos) {
		parts = append(parts, "plug")
	}
	ends = strings.Join(parts, "+")
	if ends == "" {
		ends = "bare"
	}
	switch {
	case a.Field("m_out_CooldownVar") != nil:
		cool = "cooldown"
	case a.Field("m_forCode_ChargeVar") != nil:
		cool = "charges"
	default:
		cool = "none"
	}
	return ends, cool
}

// stopLinked says whether a plug of any node links to the stop plug (m_stopAbility) of the node at pos.
func stopLinked(nodes []*graph.Node, pos int) bool {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		for _, plug := range n.Plugs() {
			for _, l := range graph.LinksOf(plug) {
				if l.Pos == pos && l.Input == "m_stopAbility" {
					return true
				}
			}
		}
	}
	return false
}
