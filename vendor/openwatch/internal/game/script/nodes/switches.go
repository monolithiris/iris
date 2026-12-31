// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerSwitches(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &booleanSwitch{Base: runtime.Base{State: s}} },
		"STUStatescriptStateBooleanSwitch")
	r.State(func(s *runtime.State) runtime.Hooks { return &switchState{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateSwitch)
	r.State(func(s *runtime.State) runtime.Hooks { return &watchState{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateWatch)
	r.State(func(s *runtime.State) runtime.Hooks { return &holdSwitch{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateBooleanSwitchAdvanced)
	r.State(func(s *runtime.State) runtime.Hooks { return &flagPick{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateProductSwitch)
}

// booleanSwitch is OnBegin client routine: evaluate m_condition (its variables become watched), follow the true or
// the false plug and subgraph. A watched change queues one re-evaluation; the branch switches only when the result
// changed.
type booleanSwitch struct {
	runtime.Base
	current bool
	pending bool
	recheck runtime.Recheck // the condition's last evaluation's reads
}

func (b *booleanSwitch) condition() bool {
	return expr.Truthy(b.EvalField("m_condition", true))
}

// recheckedCondition is the condition, evaluated again only when a read of its last evaluation answers otherwise
// (runtime.Recheck): the switch holds the last evaluation's value (reevaluate).
func (b *booleanSwitch) recheckedCondition() bool {
	if b.recheck.Same(b.State) {
		return b.current
	}
	var current bool
	b.recheck.Record(b.State, func() { current = b.condition() })
	return current
}

func (b *booleanSwitch) OnBegin() {
	b.pending = false
	b.recheck.Forget()
	b.current = b.condition()
	b.enter()
}

func (b *booleanSwitch) enter() {
	side, lower := "True", "true"
	if !b.current {
		side, lower = "False", "false"
	}
	b.Inst.Follow(b.Node, "m_on"+side+"Plug", b.State)
	if b.Active {
		b.Inst.Follow(b.Node, "m_"+lower+"SubgraphPlug", b.State)
	}
}

// DependencyChanged re-checks at once: the runtime's Changed event is the stock switch's one queued kind-1 event (the write
// calls slot 25 0x1b991d0 synchronously from 0x1b8ed40 at 0x1b8eded, which posts it, deduped by 0x1b935a0; the drain, slot 14
// -> slot 18 0x1b99090, reads the condition). A second hop here put the read after begins the writing chain queued, so a
// variable those begins cleared was never seen (Wrecking Ball 0x14E4 n66 on #435 -> #15250, ds14).
func (b *booleanSwitch) DependencyChanged() {
	b.pending = false
	b.reevaluate()
}

// ChangesByTimer: the stock slot 25 (0x1B991D0) posts a timer (type 1, param 1), whose run tries the switch's transitions
// after the re-evaluation (0x1B91690 case 1).
func (b *booleanSwitch) ChangesByTimer() bool { return true }

// Tick re-evaluates a condition on something that is no variable every update.
func (b *booleanSwitch) Tick() {
	if b.Polled {
		b.reevaluate()
	}
}

func (b *booleanSwitch) Timer(param int) {
	if param == reevaluate {
		b.pending = false
		b.reevaluate()
	}
}

func (b *booleanSwitch) reevaluate() {
	current := b.recheckedCondition()
	if current == b.current {
		return
	}
	b.exit()
	b.current = current
	b.PayloadChanged()
	b.enter()
}

func (b *booleanSwitch) exit() {
	side := "m_falseSubgraphPlug"
	if b.current {
		side = "m_trueSubgraphPlug"
	}
	b.Inst.ExitSubgraph(b.Node, side)
}

func (b *booleanSwitch) OnEnd(finished bool) {
	b.recheck.Forget()
	b.exit()
}

// A snapshot only reads a payload list, so a switch has one of two.
var (
	switchOnItems  = []runtime.PayloadItem{{Name: "current", Value: true}}
	switchOffItems = []runtime.PayloadItem{{Name: "current", Value: false}}
)

func (b *booleanSwitch) PayloadItems() []runtime.PayloadItem {
	if b.current {
		return switchOnItems
	}
	return switchOffItems
}

func (b *booleanSwitch) Payload() runtime.Payload { return runtime.Payload{"current": b.current} }

// switchState is STUStatescriptStateSwitch (Begin 0x1b99440, the matching 0x1b9b3c0). It watches m_switchValue and holds the first
// case of m_caseSubgraphPlugs whose m_value equals it, or every such case with m_allowMultipleActiveSubgraphs. A case without a
// value stands for its index when m_nullCaseBehavior is 1, else for 0. A variable that was never written is empty (kind 0xff,
// 0x1ba24f0) and equals false and 0 (0xf638c0 at 0xf63bbb; expr.Equal has null do so), so a case of those holds, not the default.
// With a null m_switchValue the client holds no case (0x1b9b3f6); no graph has that. The cases go in their order: one that comes to
// hold has its links followed, one that no longer does has the states of its m_subgraphStateIndices aborted.
// m_defaultSubgraphPlug is followed while no case holds
// and aborted when one comes to. A watched change re-evaluates it once. The cases' values are watched too: the match evaluates each
// by the call it evaluates m_switchValue by, the config var's slot +40 given the state; a switch on the constant true over cases that
// read a variable (Busan's point platform, graph 0x123F n19) re-picks when the variable is written.
type switchState struct {
	runtime.Base
	mask    uint64
	none    bool
	pending bool
	recheck runtime.Recheck // the last pick's reads
	picked  uint64          // what it gave
}

const switchCases = stuname.M_caseSubgraphPlugs

// switchCaseKeys are the plug keys of a switch's first cases, each made once: a switch asks them on every change of its pick.
var switchCaseKeys = func() (keys [16]string) {
	for k := range keys {
		keys[k] = fmt.Sprintf("%s[%d]", switchCases, k)
	}
	return keys
}()

func switchCaseKey(k int) string {
	if k < len(switchCaseKeys) {
		return switchCaseKeys[k]
	}
	return fmt.Sprintf("%s[%d]", switchCases, k)
}

func (w *switchState) cases() []any { return data.Lst(w.Field(switchCases)) }

func (w *switchState) pick() uint64 {
	value := w.EvalField(stuname.M_switchValue, true)
	every := expr.Truthy(w.EvalField(stuname.M_allowMultipleActiveSubgraphs, false))
	byIndex := data.Int(w.Field(stuname.M_nullCaseBehavior)) == 1
	var mask uint64
	for k, item := range w.cases() {
		if k >= 64 {
			break
		}
		var want expr.Value = 0
		c, _ := item.(data.Object)
		switch {
		case c != nil && c["m_value"] != nil:
			want = w.Evaluate(c["m_value"], true) // watched: 0x1B9B3C0 evaluates it by the switch value's call (slot +40, the state)
		case byIndex:
			want = k
		}
		if expr.Equal(value, want) {
			mask |= 1 << k
			if !every {
				break
			}
		}
	}
	return mask
}

// rechecked is pick, picked again only when a read of the last pick answers otherwise (runtime.Recheck).
func (w *switchState) rechecked() uint64 {
	if !w.recheck.Same(w.State) {
		w.recheck.Record(w.State, func() { w.picked = w.pick() })
	}
	return w.picked
}

func (w *switchState) apply(mask uint64) {
	old := w.mask
	w.mask = mask
	for k := range w.cases() {
		if k >= 64 || !w.Active {
			break
		}
		now, had := mask>>k&1 != 0, old>>k&1 != 0
		key := switchCaseKey(k)
		switch {
		case now && !had:
			w.Inst.Follow(w.Node, key, w.State)
		case !now && had:
			w.Inst.ExitSubgraph(w.Node, key)
		}
	}
	switch {
	case !w.Active:
	case !w.none && mask == 0:
		w.none = true
		w.Inst.Follow(w.Node, stuname.M_defaultSubgraphPlug, w.State)
	case w.none && mask != 0:
		w.none = false
		w.Inst.ExitSubgraph(w.Node, stuname.M_defaultSubgraphPlug)
	}
}

func (w *switchState) OnBegin() {
	w.mask, w.none, w.pending = 0, false, false
	w.recheck.Forget()
	w.apply(w.rechecked())
}

// DependencyChanged picks again at once: the Changed event is the one event the stock slot 25 0x1b995c0 posts (0x1b92fe0) from
// the write, as for the BooleanSwitch (ds19).
func (w *switchState) DependencyChanged() {
	w.pending = false
	w.apply(w.rechecked())
}

// ChangedAtFront: the stock slot 25 0x1B995C0 posts its re-pick (kind 1, param 1) through 0x1B92B60, at the head of the queue.
func (w *switchState) ChangedAtFront() bool { return true }

// ChangesByTimer: that re-pick is a timer (kind 1), whose run tries the switch's transitions after it (0x1B91690 case 1).
func (w *switchState) ChangesByTimer() bool { return true }

func (w *switchState) Timer(param int) {
	if param == reevaluate {
		w.pending = false
		w.apply(w.rechecked())
	}
}

func (w *switchState) OnEnd(finished bool) {
	for k := range w.cases() {
		if k < 64 && w.mask>>k&1 != 0 {
			w.Inst.ExitSubgraph(w.Node, switchCaseKey(k))
		}
	}
	if w.none {
		w.Inst.ExitSubgraph(w.Node, stuname.M_defaultSubgraphPlug)
	}
	w.mask, w.none = 0, false
	w.recheck.Forget()
}

// flagPick is STUStatescriptStateProductSwitch ("Pick one by value, while on" without a value; mt6). Begin 0x1b95f50 takes the node
// (0x1b71c90), picks through 0x1b9f0f0 the first case of m_caseSubgraphPlugs (+0xe8) whose m_product (STUStatescriptOutputPlugProductCaseSubgraph +0x30) is 1,
// else the plug m_defaultSubgraphPlug (+0xf8), and follows it (0x1b73fa0); end 0x1b95fb0 picks the same way and aborts its states
// (0x1b6fc00, +0x20). The pick reads data only, so nothing is watched; slot 25 is the base 0x1ce5640.
type flagPick struct {
	runtime.Base
	key string
}

func (f *flagPick) OnBegin() {
	f.key = stuname.M_defaultSubgraphPlug
	for k, item := range data.Lst(f.Field(switchCases)) {
		if c, _ := item.(data.Object); c != nil && data.Int(c[stuname.M_product]) == 1 {
			f.key = switchCaseKey(k)
			break
		}
	}
	f.Inst.Follow(f.Node, f.key, f.State)
}

func (f *flagPick) OnEnd(finished bool) {
	if f.key != "" {
		f.Inst.ExitSubgraph(f.Node, f.key)
	}
	f.key = ""
}

// watchState (stock reads the watched value by reference, slot 5 +0x28 via 0x1ba1460: a list is compared whole; gr1 read_slots)
// watchState follows m_onChangedPlug when the watched value (m_watchedVal) changes, after writing the old
// value into m_out_PreviousValue.
type watchState struct {
	runtime.Base
	seen    expr.Value
	noticed bool // a write posted the change (NoticeWrite): its drain follows without comparing again
}

func (w *watchState) OnBegin() { w.seen, w.noticed = w.EvalFieldRef(stuname.M_watchedVal, true), false }

// NoticeWrite is the stock slot 25 0x1b98d60 at the write: a write of its own Previous variable (m_out_PreviousValue, +0xf0) posts
// nothing; otherwise it reads the watched value (0x1b72180) and posts the change (0x1b9ef20) only when it differs from the
// list it saw (+0x1c0, count +0x1c8; 0xf638c0 on each key and value). A value that changes and comes back before the drain
// is a change all the same.
func (w *watchState) NoticeWrite(v *runtime.Var) bool {
	if previous, ok := expr.Lvalue(w.Field(stuname.M_out_PreviousValue)); ok && w.Inst.FindVar(previous.Scope, previous.ID, false) == v {
		return false
	}
	// An unchanged value can have a new source, such as a score on the first ranked player.
	if now := w.EvalFieldRef(stuname.M_watchedVal, true); now == nil || sameWatched(now, w.seen) {
		return false
	}
	w.noticed = true
	return true
}

// DependencyChanged is the drain of the posted change, slot 18 0x1b98ef0(1) -> 0x1ba0660: it writes the old value (0x1ba5c40)
// and follows (0x1b73fa0) with no second compare, then takes the value it sees now (0x1ba1460). The Changed event is that
// event; a second timer hop let a BooleanSwitch's re-check (one hop) run first and lose its write to this follow's chain
// (Control 0xE8E n21 -> n32 after n9 -> n100, ds19). A polled watch (Tick, no write to notice) compares here.
func (w *watchState) DependencyChanged() {
	if w.noticed {
		w.noticed = false
		w.changed()
		return
	}
	if !sameWatched(w.EvalFieldRef("m_watchedVal", true), w.seen) {
		w.changed()
	}
}

// sameWatched is the watch's compare of the list it reads with the list it saw: the counts (+0x1c8), then each entry. An unset
// value is the empty list (its read fails and the begin 0x1ba1460 clears the list), so unset and an empty list are the same:
// Reinhardt's swing writes [] to 0x48's unset #375 and the client's watch n55 does not vibrate (st27 0 of 59 before).
func sameWatched(now, seen expr.Value) bool {
	if watchedEmpty(now) && watchedEmpty(seen) {
		return true
	}
	return expr.Equal(now, seen)
}

func watchedEmpty(v expr.Value) bool {
	switch v := v.(type) {
	case nil:
		return true
	case expr.Array:
		return len(v) == 0
	case expr.Map:
		return len(v.Items) == 0
	}
	return false
}

// ChangedAtFront: the stock slot 25 0x1B98D60 posts its change (kind 1, param 1) through 0x1B9EF20, which links it at the head
// of the queue as 0x1B92B60 does.
func (w *watchState) ChangedAtFront() bool { return true }

// ChangesByTimer: that change is a timer (kind 1), whose run tries the watch's transitions after it (0x1B91690 case 1).
func (w *watchState) ChangesByTimer() bool { return true }

func (w *watchState) Timer(param int) {
	if param == reevaluate {
		w.changed()
	}
}

func (w *watchState) changed() {
	if previous, ok := expr.Lvalue(w.Field(stuname.M_out_PreviousValue)); ok {
		w.Inst.Write(previous, true, previousList(w.seen))
	}
	w.Inst.Follow(w.Node, stuname.M_onChangedPlug, w.State)
	w.seen = w.EvalFieldRef(stuname.M_watchedVal, true)
}

// previousList is the old value as the watch's drain writes it: the state keeps what it saw as a list of {key, value} entries
// (state +0x1c0, count +0x1c8, filled by 0x1b72180 at the begin and after each follow, 0x1ba1460) and the drain 0x1b98ef0 copies
// that list into the variable whole (0x1ba5c40 -> 0x1ba7700, the list setter), so a number watched leaves a list of one in
// m_out_PreviousValue. The DLL saw it as L1 against the server's plain number at every change of Doomfist's AmmoInClip (0xD0A n62 #7457,
// 50 real rows at 300 ms, p110_pingrb). A list read as a number is its first entry (expr.ToFloat, ToInt, Equal), so the graph's
// tests of it read the same. A list or map stays itself; none stays none (what 0x1b72180 leaves for it is not read).
func previousList(seen expr.Value) expr.Value {
	switch seen.(type) {
	case nil, expr.Array, expr.Map:
		return seen
	}
	return expr.Array{seen}
}

// The hold switch's timers: param 1 is the re-evaluation (reevaluate), these two the delayed changes.
const (
	holdGoesOn  = 2
	holdGoesOff = 3
)

// holdSwitch is STUStatescriptStateBooleanSwitchAdvanced (client begin 0x1b99670, re-evaluation 0x1b99820, mirror writer 0x1b99cb0): a BooleanSwitch
// whose branch changes only after a delay, a debounce. Its fields: m_trueCondition the condition, m_delayBeforeTrue the seconds before
// the branch goes on once the condition holds, m_delayBeforeFalse the seconds before it goes off once it stops holding, m_initialValue
// the value it starts with (the condition when it names none) and m_initialValueIsNeither a start condition that, when true, starts it
// off with its pending bit set (no graph has one).
//
// At its begin the branch is the start value, with no delay, and it is re-evaluated at once. A re-evaluation (a watched
// variable of the condition changing; a polled condition every update): on with the condition false, it goes off after
// m_delayBeforeFalse (at once with none); off with the condition true, it goes on after m_delayBeforeTrue. A delay already pending is not
// restarted, and the condition going back cancels it. When the delay is out the branch changes without looking at the
// condition again. The plugs are a BooleanSwitch's.
//
// Its payload is two bits: on, and while off the pending-start bit.
//
// Evidence: CODE the client's begin, re-evaluation, timer callbacks and mirror writer (menkais health-pools.md 4, which
// also gives the engine rule that runs it); MEASURED its nine nodes in eight graphs: delays of 0.01 to 0.2 s on conditions
// about variables, existence and the shield (0x33, whose off delay is the shield's regeneration wait).
type holdSwitch struct {
	runtime.Base
	on      bool
	flag    bool            // the pending bit the begin set from m_initialValueIsNeither
	queued  bool            // a re-evaluation is queued
	delayed int             // the delayed change that is pending: holdGoesOn, holdGoesOff, 0 for none
	recheck runtime.Recheck // the last re-evaluation's reads of m_trueCondition
	holds   bool            // what it gave
}

func (h *holdSwitch) value(field string) bool {
	return expr.Truthy(h.Evaluate(h.Field(field), field == stuname.M_trueCondition))
}

func (h *holdSwitch) OnBegin() {
	h.recheck.Forget()
	h.queued, h.delayed = false, 0
	h.flag = h.Field(stuname.M_initialValueIsNeither) != nil && h.value(stuname.M_initialValueIsNeither)
	h.on = false
	if !h.flag {
		field := stuname.M_initialValue
		if h.Field(field) == nil {
			field = stuname.M_trueCondition
		}
		h.on = h.value(field)
	}
	h.enter()
	h.reevaluate()
}

func (h *holdSwitch) side() (plug, subgraph string) {
	if h.on {
		return "m_onTruePlug", "m_trueSubgraphPlug"
	}
	return "m_onFalsePlug", "m_falseSubgraphPlug"
}

// enter is the client's 0x1b9cdc0: on follows the true plug and subgraph (+0x118/+0x128); off follows the false ones
// (+0x120/+0x130) only while the pending-start bit (+0x239) is clear, so a begin with m_initialValueIsNeither true follows nothing.
func (h *holdSwitch) enter() {
	if !h.on && h.flag {
		return
	}
	plug, subgraph := h.side()
	h.Inst.Follow(h.Node, plug, h.State)
	if h.Active {
		h.Inst.Follow(h.Node, subgraph, h.State)
	}
}

func (h *holdSwitch) exit() {
	_, subgraph := h.side()
	h.Inst.ExitSubgraph(h.Node, subgraph)
}

func (h *holdSwitch) swap(on bool) {
	h.delayed = 0
	if on == h.on {
		return
	}
	h.exit()
	h.on = on
	if on {
		h.flag = false
	}
	h.enter()
}

func (h *holdSwitch) cancel() {
	h.delayed = 0
	h.Inst.CancelWhere(func(e *runtime.Event) bool {
		return e.State == h.State && e.Kind == runtime.Timer && (e.Param == holdGoesOn || e.Param == holdGoesOff)
	})
}

// delay starts the delayed change to on, at once when its time is none; a change already pending is left as it is.
func (h *holdSwitch) delay(on bool, field string) {
	want := holdGoesOff
	if on {
		want = holdGoesOn
	}
	if h.delayed == want {
		return
	}
	if h.delayed != 0 {
		h.cancel()
	}
	var ms int
	if cfg := h.Field(field); cfg != nil {
		ms = max(0, secondsToMS(h.Evaluate(cfg, false)))
	}
	if ms == 0 {
		h.swap(on)
		return
	}
	h.delayed = want
	h.TimerAt(ms, want, false)
}

func (h *holdSwitch) reevaluate() {
	if !h.recheck.Same(h.State) { // the condition, evaluated again only when a read of the last answers otherwise
		h.recheck.Record(h.State, func() { h.holds = h.value(stuname.M_trueCondition) })
	}
	holds := h.holds
	switch {
	case h.on && !holds:
		h.delay(false, stuname.M_delayBeforeFalse)
	case !h.on && holds:
		h.delay(true, stuname.M_delayBeforeTrue)
	default:
		if h.delayed != 0 {
			h.cancel()
		}
	}
}

// DependencyChanged re-evaluates at once: stock slot 25 0x1b99c00 posts one deduped event (0x1b935a0, 0x1b92fe0) like the
// BooleanSwitch's 0x1b991d0; the Changed event is it (ds19).
func (h *holdSwitch) DependencyChanged() {
	h.queued = false
	h.reevaluate()
}

func (h *holdSwitch) Timer(param int) {
	switch param {
	case reevaluate:
		h.queued = false
		h.reevaluate()
	case holdGoesOn:
		h.swap(true)
	case holdGoesOff:
		h.swap(false)
	}
}

func (h *holdSwitch) OnEnd(finished bool) {
	h.recheck.Forget()
	h.cancel()
	h.exit()
}

func (h *holdSwitch) Payload() runtime.Payload {
	return runtime.Payload{"a": h.on, "b": h.flag && !h.on}
}
