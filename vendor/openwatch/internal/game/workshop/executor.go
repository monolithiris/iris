// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
)

// Value is a Workshop value: what an argument or a comparison side evaluates to for the rule's event.
type Value interface {
	Eval(ev Event) expr.Value
}

// Literal is a constant value (a Number, Boolean, enum member... literal of the editor).
type Literal struct {
	V        expr.Value
	authored string
}

func (l Literal) Eval(Event) expr.Value { return l.V }

// EventPlayer is the value "Event Player": the player the rule runs for.
type EventPlayer struct{}

func (EventPlayer) Eval(ev Event) expr.Value { return expr.Entity{ID: ev.Player} }

// Condition is one comparison of a rule (the catalogue's condition, graph 0x14A4): left, the operator's enum member identifier
// (the Switch cases of 0x14A4), right.
type Condition struct {
	Left  Value
	Op    uint64
	Right Value
}

// Call is one action of a rule: the catalogue action (its index in 0x155) and its arguments in parameter order. A flow control
// action without a graph is run by the executor (Abort). Flow.Abort is a wait behaviour argument "Abort When False".
type Call struct {
	Action int
	Args   []Value
	Flow   Flow
}

// Flow is the executor's own flow control action of a Call (FlowNone: run the action's graph; flow.go runs the rest).
type Flow struct {
	Kind    int  // FlowNone, FlowAbort, FlowIf...
	Abort   bool // a wait behaviour "Abort When False": the rule stops when its conditions no longer hold while the action runs
	Restart bool // "Restart When True" (a wait); for Start Rule: "Restart Rule"
	// Cond is the condition of If / Else If / While / Skip If / Wait Until; Count the Skip count or Wait Until's timeout.
	Cond, Count Value
	// Jump: an If's / Else If's next Else If, Else or End; an End's While or For (-1: an If's End). End: the block's End.
	Jump, End         int
	Var               VarRead // For Global/Player Variable's variable; a variable action's
	Value, At         Value   // a variable action's value and element (At nil: the whole variable)
	Op                string  // a Modify action's operation ("": set)
	Start, Stop, Step Value
	Sub               string // Call Subroutine / Start Rule: the subroutine's name
}

// Flow kinds.
const (
	FlowNone = iota
	FlowAbort
	FlowIf
	FlowElseIf
	FlowElse
	FlowEnd
	FlowWhile
	FlowFor
	FlowBreak
	FlowContinue
	FlowSkip
	FlowSkipIf
	FlowCall
	FlowStartRule
	FlowWaitUntil
	FlowSetVar
)

// Rule is one Workshop rule: its event (index in 0x154's m_targets), conditions (all must hold) and actions.
type Rule struct {
	Name  string
	Event int
	// Team and Hero are the event's filters: the Team member and the hero (075) the player must be on / be (0: All).
	Team, Hero uint64
	Slot       int    // the event's "Slot N" filter as N+1 (0: All)
	Sub        string // a Subroutine rule's subroutine name
	Conditions []Condition
	Actions    []Call
	Disabled   bool
}

// Event is one firing of a rule: the player it runs for (0 for a global event).
type Event struct {
	Player  uint32
	Players []uint32   // every player the ongoing events run for (All Players)
	Match   MatchState // the match the values read (nil: none)
	Vars    *Globals   // the variable store "X.Var" reads (nil: none)
	// the event's own values: Attacker / Healer, Victim / Healee, Event Damage / Event Healing, Event Was Critical Hit
	Attacker, Victim uint32
	Amount           float64
	Critical         bool
	// Ability is Event Ability: the Button member of the ability whose hit the event is (0: none, as for the Workshop's own
	// Damage, whose package names no loadout).
	Ability uint64
	// Elem and Index are Current Array Element / Current Array Index inside Filtered Array, Sorted Array...
	Elem  expr.Value
	Index int
	// LocalPlayer is Local Player: the viewer a viewer copy runs for (localplayer.go), 0 elsewhere.
	LocalPlayer uint32
	// X is the executor the event runs in (the values that read its own records: Last Text ID, Has Status, the settings).
	X *Executor
}

// Player is a player the ongoing events run for: its entity and the statescript component the graphs run on.
//
// Actions, when set, is the component the action graphs run on instead of Comp: the settings entity's (STUConfigVarGetMasterEntity, the
// game mode entity's) component, whose frames carry the instances to every client. The data puts them there: Destroy All HUD
// Text (0x1D8C n1) and Destroy HUD Text (0x1D8B n1) send 0xE36 / 0xE35 to STUConfigVarGetMasterEntity, and the only receivers are Create HUD
// Text's own entries (0x1D8A n2 / n4); an entry takes the messages of its own entity, so 0x1D8A's instance is the settings
// entity's (msgsend.sh E36 / E35). Stock delivers an action's presentation so:
// the networked nodes of an action graph (Small Message 0x1D7B n4, STUStatescriptActionSendClientOnlyGameMessage with remote-sync vars 0x4933 and 0x4ED0) run
// on the client's copy of the instance, which sends the game message (0xF70) to the settings entity (m_targets STUConfigVarGetMasterEntity =
// the game mode entity), where the mode graph's ClientOnly 0x1FC0 takes it; the server never sends the message itself
// (docs/WORKSHOP.md 3g). Driven says Actions is stepped by its owner (the controller's command frames), not by the executor:
// an action graph started there runs at the owner's next frame and is kept until it finished and a frame carried it
// (Instance.Sent), so that the client gets it before it goes; Unsent says no client takes Actions' frames yet (none waits for
// one). Conditions always run on Comp.
type Player struct {
	Entity  uint32
	Comp    *runtime.Component
	Actions *runtime.Component
	Driven  bool
	Unsent  bool
}

// actions is the component the player's action graphs run on.
func (p Player) actions() *runtime.Component {
	if p.Actions != nil {
		return p.Actions
	}
	return p.Comp
}

// done: an action graph's instance can go: it finished, and on a driven component a frame has carried it to the client,
// with the actions it kept for the clients (Small Message's send runs a frame after the one that carried the instance: freed
// then, the RM item that runs it on the client found no instance and was dropped, so no message ever showed, live 2026-11-09).
func (p Player) done(inst *runtime.Instance) bool {
	return !running(inst) && (p.Actions == nil || !p.Driven || p.Unsent || inst.Sent && !p.Actions.Playing(inst.ID))
}

// playHold is how long an action graph's instance stays after it last played something for the clients (ms): its RM item
// goes again in each chunk until the client acknowledges one (runtime.Component.PlayedWithin).
const playHold = 1000

// heldForPlays: the instance played for the clients within playHold, on a driven component; it is kept that long, while
// the rule goes on (a Small Message does not hold its rule).
func (p Player) heldForPlays(inst *runtime.Instance) bool {
	return p.Actions != nil && p.Driven && !p.Unsent && p.Actions.PlayedWithin(inst.ID, playHold)
}

// Executor runs a rule set: each Tick fires the ongoing rules whose conditions became true (a rule fires on the false-to-true
// edge of its conditions and again only after they went false, as the catalogue's "Ongoing" events describe).
type Executor struct {
	Cat   *Catalogue
	Graph *graph.Store
	Rules []Rule // bound rules in script order, fixed once Tick starts
	// Logf writes the executor's lines (nil: none).
	Logf func(format string, args ...any)

	// Match answers the match and player values (nil: those values read false / no entity).
	Match MatchState
	// Vars is the variable store the graphs write and "X.Var" reads (the components' world; nil: variables read null).
	Vars *Globals
	// Fired counts the rule firings (each rule's actions run once per firing); Ran counts the action graphs started, by
	// catalogue action index.
	Fired int
	Ran   map[int]int

	// EventNames are the events by display name (Names.Events: Trigger's names); Global is what Ongoing - Global rules run
	// on (nil: the first player's components).
	EventNames map[string]int
	Global     *Player
	// ActionNames are the actions by catalogue index (Names.Actions inverted); Settings the script's Workshop Settings.
	ActionNames      map[int]string
	Settings         map[string]string
	nativeSettings   map[string]NativeWorkshopSetting
	preparedSettings map[string]preparedSetting

	frame   int
	made    map[[2]uint64]expr.Value // (kind, event player) -> the token of the last made entity / text / over-time
	tokens  map[uint64]madeInst      // token -> the action instance that made it
	nextTok uint64
	status  map[[2]uint64]int // (player, status member) -> the frame the status ends (-1: until cleared)

	argsRef      expr.VarRef
	onRef        expr.VarRef           // OnVar's scope in the condition graph
	active       map[threadKey]bool    // rule index, player -> conditions held at the last tick
	threads      map[threadKey]*thread // the running action lists
	starts       int                   // the Start Rule runs within each other now (startThread)
	spent        int                   // the actions every thread ran in this Tick (run, tickBudget)
	overran      bool                  // a Tick ran out of tickBudget, and it was logged
	queue        []trigger             // player events for the next Tick
	queueRoom    []trigger
	seen         map[uint32][]int // each prior player's matching Player Left Match rules
	seenRoom     map[uint32][]int
	playersByID  map[uint32]Player
	threadKeys   []threadKey
	subs         map[string]int // subroutine name -> its rule
	byEvent      map[int][]int
	ongoingRules []int
	// lasting: finished actions whose graph still holds a state (Create HUD Text 0x1D8A, In-World Text 0x1D8D, Icon 0x1AB1,
	// Effect 0x1CE8...): kept after the rule went on, until their states end or their graph stops itself (lastsAfter).
	lasting      []lastingInst
	reevalRoom   []expr.Value                 // arguments that were checked but did not change
	calls        map[*runtime.Instance]reeval // a launched action's call, until finish keeps or drops it
	chases       map[[2]uint64]*chase         // (entity, variable key) -> its chase (chase.go)
	noneMembers  map[uint64]bool              // the enum members named None (a chase's reevaluation)
	noneShown    map[uint64]uint64            // a reevaluation's None -> its enum's Visible To (graphValues)
	memberNames  map[uint64]string            // enum member -> its engine name
	memberLabels map[uint64]string            // enum member -> the text import's authored label
	heroNames    map[uint64]string            // hero record (075) -> its name text (textOfIn)
	customString uint64                       // the value Custom String's identifier (.0D8; 0: not in the catalogue)
	named        map[string][]uint64          // name -> its members (membersNamed)
	opSyms       map[uint64]string            // condition operator -> its symbol (compare)
	scores       map[uint32]float64           // player -> score (noteScore)
	teamScores   map[uint64]float64           // Team member -> score
	abilities    map[abilityKey]float64       // Set Ability Charge / Resource's values (noteScore)
	present      []uint32                     // the players of this frame (Tick), which a reevaluation reads
	viewers      []*viewerCall                // the Create actions that read Local Player (localplayer.go)
	copies       []pendingCopy
}

// lastingInst is a finished action's instance kept for its presentation (sweepLasting).
type lastingInst struct {
	inst   *runtime.Instance
	player Player
	reeval
}

// reeval is a lasting action's parameters as it evaluates them again every frame (reevaluate): its arguments with every
// Evaluate Once frozen (Freeze), the event it ran for and the values it last wrote.
type reeval struct {
	args []Value
	ev   Event
	last []expr.Value
}

// NewExecutor checks the rules against the catalogue and finds the argument variable's scope in the condition graph.
func NewExecutor(cat *Catalogue, store *graph.Store, rules []Rule) (*Executor, error) {
	x := &Executor{Cat: cat, Graph: store, Rules: rules, Ran: map[int]int{}, active: map[threadKey]bool{}, threads: map[threadKey]*thread{},
		subs: map[string]int{}}
	cond := store.Graph(cat.Condition.Graph)
	if cond == nil {
		return nil, fmt.Errorf("workshop: no condition graph %04X", cat.Condition.Graph)
	}
	ref, ok := findDynamic(cond, ArgsVar)
	if !ok {
		return nil, fmt.Errorf("workshop: graph %04X reads no variable %04X", cat.Condition.Graph, ArgsVar)
	}
	x.argsRef = ref
	if x.onRef, ok = findDynamic(cond, OnVar); !ok {
		return nil, fmt.Errorf("workshop: graph %04X reads no variable %04X", cat.Condition.Graph, OnVar)
	}
	for i, r := range rules {
		if r.Sub != "" {
			if _, dup := x.subs[r.Sub]; !dup {
				x.subs[r.Sub] = i
			}
		}
		if r.Event < 0 || r.Event >= len(cat.Events) {
			return nil, fmt.Errorf("workshop: rule %d: event %d not in the catalogue", i, r.Event)
		}
		for _, c := range r.Actions {
			if c.Action < 0 || c.Action >= len(cat.Actions) {
				return nil, fmt.Errorf("workshop: rule %d: action %d not in the catalogue", i, c.Action)
			}
			a := cat.Actions[c.Action]
			if a.Graph == 0 && c.Flow.Kind == FlowNone {
				return nil, fmt.Errorf("workshop: rule %d: action %d is flow control (no graph), not run yet", i, c.Action)
			}
			if c.Flow.Kind == FlowNone && len(c.Args) != len(a.Params) {
				return nil, fmt.Errorf("workshop: rule %d: action %d takes %d arguments, given %d", i, c.Action, len(a.Params), len(c.Args))
			}
		}
	}
	return x, nil
}

// findDynamic is the reference of the first STUConfigVarDynamic with the identifier id anywhere in the graph's nodes.
func findDynamic(g *graph.Graph, id int) (expr.VarRef, bool) {
	var walk func(v any) (expr.VarRef, bool)
	walk = func(v any) (expr.VarRef, bool) {
		switch x := v.(type) {
		case data.Object:
			if data.Str(x["$"]) == "STUConfigVarDynamic" {
				if ref, ok := expr.Dynamic(x); ok && ref.ID == id {
					return ref, true
				}
			}
			for _, e := range x {
				if ref, ok := walk(e); ok {
					return ref, true
				}
			}
		case []any:
			for _, e := range x {
				if ref, ok := walk(e); ok {
					return ref, true
				}
			}
		}
		return expr.VarRef{}, false
	}
	for _, n := range g.Nodes {
		if ref, ok := walk(n.Fields); ok {
			return ref, true
		}
	}
	return expr.VarRef{}, false
}

func (x *Executor) logf(format string, args ...any) {
	if x.Logf != nil {
		x.Logf(format, args...)
	}
}

// running: an action graph's instance has not finished, a state of it is still on. HYPOTHESIS: the action graphs end in
// STUStatescriptActionCGLogicActionDone ("action finished") with no state left on; one that waits (Wait 0x1370's StateWait) keeps its state on until then.
func running(inst *runtime.Instance) bool {
	if inst.Finished {
		return false // its "action finished" ran: a state still on (0x1D7B's sync state n3) does not hold the rule
	}
	if !inst.Updated {
		return true // made, its Entries not run yet (a driven component steps it in its owner's next frame)
	}
	for _, st := range inst.States() {
		if st.Active {
			return true
		}
	}
	return false
}

// filtered: the player passes the event's team and hero filters.
func (x *Executor) filtered(r Rule, p uint32) bool {
	if r.Team != 0 && (x.Match == nil || !onTeamIndex(x.Match, p, r.Team)) {
		return false
	}
	if r.Slot != 0 && (x.Match == nil || x.Match.Slot(p) != r.Slot-1) {
		return false
	}
	return r.Hero == 0 || x.Match != nil && x.Match.Hero(p) == r.Hero
}

func (x *Executor) holds(r Rule, p Player, frame int, ev Event) bool {
	for _, c := range r.Conditions {
		if !x.compare(p.Comp, frame, c.Left.Eval(ev), c.Op, c.Right.Eval(ev)) {
			return false
		}
	}
	return true
}

// compareCheck (OW_WS_CMPCHECK set) runs the condition graph as well as the direct comparison and logs any disagreement.
var compareCheck = os.Getenv("OW_WS_CMPCHECK") != ""

// compare is Compare without the graph: every condition of every rule ran the condition graph 0x14A4 each frame for each
// player, and a 600-rule script took 30 ms a 16 ms frame (soak 2026-11-09). Two numbers or two booleans (== / != for
// booleans) go by the operator's symbol (OpsByBehaviour) on the same float32 values; any other pair (null, entities, texts,
// vectors, mixed kinds) by graphCompare. An operator with no symbol still runs the graph.
func (x *Executor) compare(comp *runtime.Component, frame int, left expr.Value, op uint64, right expr.Value) bool {
	left, right = nullAsZero(left), nullAsZero(right)
	sym, ok := x.opSyms[op]
	if !ok {
		return x.Compare(comp, frame, left, op, right)
	}
	v, ok := plainCompare(sym, left, right)
	if !ok {
		v = graphCompare(sym, left, right)
	}
	if compareCheck {
		if g := x.Compare(comp, frame, left, op, right); g != v {
			x.logf("workshop: compare %v %s %v: direct %v, graph %v", left, sym, right, v, g)
			return g
		}
	}
	return v
}

// compareOps are the comparison opcodes of the condition graph's operators (0x14A4 n9, n8, n7, n6, n5, n2).
var compareOps = map[string]int{"==": expr.OpEqual, "!=": expr.OpNotEqual, "<": expr.OpLess, "<=": expr.OpLessEqual,
	">": expr.OpGreater, ">=": expr.OpGreaterEqual}

// graphCompare is the condition of the operator's BooleanSwitch in 0x14A4: both parameters read through
// STUConfigVarGetCGLogicValue within -10000000 and 10000000, then the operator's comparison opcode.
func graphCompare(sym string, left, right expr.Value) bool {
	const bound = 10000000
	return expr.Compare(compareOps[sym], expr.WorkshopParameter(left, -bound, bound), expr.WorkshopParameter(right, -bound, bound))
}

func plainCompare(sym string, left, right expr.Value) (bool, bool) {
	if a, ok := left.(bool); ok {
		b, ok := right.(bool)
		if !ok || sym != "==" && sym != "!=" {
			return false, false
		}
		return (a == b) == (sym == "=="), true
	}
	num := func(v expr.Value) (float32, bool) {
		switch n := v.(type) {
		case float64:
			return float32(n), true
		case int:
			return float32(n), true
		}
		return 0, false
	}
	a, ok := num(left)
	if !ok {
		return false, false
	}
	b, ok := num(right)
	if !ok {
		return false, false
	}
	switch sym {
	case "==":
		return a == b, true
	case "!=":
		return a != b, true
	case "<":
		return a < b, true
	case "<=":
		return a <= b, true
	case ">":
		return a > b, true
	case ">=":
		return a >= b, true
	}
	return false, false
}

// lastsAfter: a finished action's instance outlives its call while one of its states is on or a section child it made is
// still on. The created presentations (Create HUD Text 0x1D8A, In-World Text 0x1D8D, Icon 0x1AB1, Effect 0x1CE8, Beam
// 0x20EA) pass "action finished" (STUStatescriptActionCGLogicActionDone) with their presenting states still on and end by their own entries.
// 0x1D8A's presentation is its section-31 child: n10 (per-target over the settings entity, m_persistent on) aborts itself in
// its begin and leaves the child running; 0xE36 / 0xE35 are section-31 entries (n2 / n4),
// taken by that child only (runtime takesEntry), which lowers the count #20988 and runs StopScript (STUStatescriptActionStopScript,
// ): the child goes, and with it the reason to keep the root. The value states hold no presentation of their
// own and do not keep an instance: the sync STUStatescriptStateForceSyncVars ("send values from the server", 0x1D7B n3 and every other action
// graph's s0) and the client-only shared variables STUStatescriptStateClientOnlySharedVars (a plain State with a variable list m_sharedVars, 0x1D8A s24
// begun by its play entry n58). HYPOTHESIS: STUStatescriptActionCGLogicActionDone and STUStatescriptStateForceSyncVars are server-only
// (no client implementation), so the release of a finished instance is inferred; this rule is "kept while a state
// that is not a value state is on or a section child it made runs, freed by its StopScript or its child's".
func lastsAfter(inst *runtime.Instance) bool {
	if inst == nil || !inst.Finished || inst.Stopped || inst.Graph == nil {
		return false
	}
	for _, st := range inst.States() {
		if st.Active && !valueState(inst, st) {
			return true
		}
	}
	// its section children on any component (runtime.Instance.Below): Create Effect's child runs on the entity it made, and its
	// per-target state ends once that child is staged (main's s194 per-target, STUStatescriptStateProxyDone)
	for _, child := range inst.Below {
		if child.Held() && !child.Stopped {
			return true
		}
	}
	return false
}

// valueClasses are the Workshop value states: the sync ("send values from the server", m_vars kept in step on the clients)
// and the client-only shared variables.
var valueClasses = []string{"STUStatescriptStateForceSyncVars", "STUStatescriptStateClientOnlySharedVars"}

// valueState: st is a value state: every node of its state index is of a value class.
func valueState(inst *runtime.Instance, st *runtime.State) bool {
	found := false
	for _, n := range inst.Graph.Nodes {
		if n.State == st.Index && n.State >= 0 {
			if !slices.Contains(valueClasses, n.Class) {
				return false
			}
			found = true
		}
	}
	return found
}

// finish ends an action's call: a lasting instance is kept (sweepLasting destroys it once its states ended and, on a driven
// component, a frame carried it), any other is destroyed.
func (x *Executor) finish(p Player, inst *runtime.Instance) {
	if inst.Stopped {
		return // its graph stopped itself (StopScript): already gone from the component
	}
	x.noteBot(inst)
	// whether a client could have run its presentation (live 2026-11-08: a fired Small Message showed nothing)
	x.logf("workshop: action graph %04X done: on the mode entity %v, driven %v, no client takes its frames %v, sent %v",
		inst.Graph.Index, p.Actions != nil, p.Driven, p.Unsent, inst.Sent)
	r := x.calls[inst]
	delete(x.calls, inst)
	if lastsAfter(inst) || p.heldForPlays(inst) {
		const maxLasting = 512
		if len(x.lasting) >= maxLasting {
			x.sweepLasting()
		}
		if len(x.lasting) >= maxLasting {
			p.actions().Destroy(inst)
			return
		}
		x.lasting = append(x.lasting, lastingInst{inst: inst, player: p, reeval: r})
		return
	}
	p.actions().Destroy(inst)
}

// sweepLasting destroys the kept instances whose states all ended (StopScript or their Destroy* message).
func (x *Executor) sweepLasting() {
	kept := x.lasting[:0]
	for _, l := range x.lasting {
		if l.inst.Stopped {
			continue // StopScript took it from the component
		}
		if lastsAfter(l.inst) || !l.player.done(l.inst) || l.player.heldForPlays(l.inst) {
			kept = append(kept, l)
			continue
		}
		l.player.actions().Destroy(l.inst)
	}
	x.lasting = kept
}

// reevaluate evaluates every lasting action's parameters again, as stock keeps a reevaluated parameter (Create Effect's
// "Visible To, Position, and Radius") following its expression: a changed one goes into the instance's 0x4933, and every
// copy its sections keep evaluating through GetCGLogicValue (statescript.Reevaluated) takes it again from its own SetVar /
// SetVars pair, which reads it from 0x4933 one level up. A copy read as it is keeps the value of the action's run. The
// parkour's next checkpoint ring was made before its goal was set, so its visible-to and position stayed Null (live
// 2026-11-09).
func (x *Executor) reevaluate() {
	room := x.reevalRoom
	for k := range x.lasting {
		l := &x.lasting[k]
		if l.args == nil || l.inst.Stopped {
			continue
		}
		// the players of now: All Players in a visible-to kept the list of the action's run, so the Hanamura parkour's level
		// rings, made at the start beside its dummy bot, stayed visible to the bot alone (ssscan, live 2026-11-10)
		ev := l.ev
		ev.Players = x.present
		values := slices.Grow(room[:0], len(l.args))[:len(l.args)]
		for i, v := range l.args {
			values[i] = argValue(v, ev)
		}
		if l.last != nil && slices.EqualFunc(values, l.last, sameArg) {
			room = values
			continue
		}
		if values == nil {
			values = []expr.Value{}
		}
		room = nil // the action's graph can keep the argument array
		l.last = values
		l.inst.Write(x.argsRef, true, expr.Array(values))
		for _, sec := range l.inst.Below {
			if sec.Held() {
				refreshCopies(sec)
			}
		}
	}
	clear(room[:cap(room)])
	x.reevalRoom = room[:0]
}

// sameArg is reflect.DeepEqual of two parameter values, without reflection for the forms the frames hold (expr.Same) and a
// text the clients format (its text and value map).
func sameArg(a, b expr.Value) bool {
	if x, ok := a.(*expr.ClientText); ok {
		y, ok := b.(*expr.ClientText)
		return ok && (x == y || x != nil && y != nil && x.Text == y.Text && sameArg(x.Value, y.Value))
	}
	if expr.Same(a, b) {
		return true
	}
	// Never fall back to unbounded reflect.DeepEqual on script arrays/maps (which may form shared-slice DAGs).
	switch a.(type) {
	case expr.Array, expr.Map:
		return false
	}
	switch b.(type) {
	case expr.Array, expr.Map:
		return false
	}
	return reflect.DeepEqual(a, b)
}

// refreshCopies runs again the SetVar / SetVars pairs of a section that write a copy the section keeps evaluating.
func refreshCopies(sec *runtime.Instance) {
	holds := func(cond any) bool { return expr.Truthy(sec.Evaluate(cond, nil)) }
	again := func(out, value any) {
		ref, ok := expr.Lvalue(out)
		if !ok || ref.Scope != expr.InstanceScope || value == nil || !statescript.Reevaluated(sec.Graph, ref.ID, holds) {
			return
		}
		// as the SetVar / SetVars nodes read it (EvaluateRef): Evaluate takes a list's first item (expr.Scalar), so every
		// refresh cut a reevaluated visible-to list to its first player, the Hanamura parkour's dummy bot (ssscan, live
		// 2026-11-10: its level rings visible to A0006500 alone)
		sec.Write(ref, true, sec.EvaluateRef(value, nil))
		// a remote Stack resolves the copy on the server (0x1CE8 n9 visible-to, n16 radius) and never watches its own
		// variable (nodes.stackState): it takes the new copy only when told
		for _, st := range sec.States() {
			if st.Active && st.Node.Class == statescript.StackClass {
				if out, ok := expr.Lvalue(st.Node.Fields["m_out_Var"]); ok && out == ref {
					st.H.DependencyChanged()
				}
			}
		}
	}
	for _, n := range sec.Graph.Nodes {
		switch {
		case n == nil:
		case n.Class == "STUStatescriptActionSetVar":
			again(n.Fields["m_out_Var"], n.Fields["m_value"])
		case n.Class == "STUStatescriptActionSetVars": // SetVars
			for _, item := range data.Lst(n.Fields["m_varValuePairs"]) {
				if pair, ok := item.(data.Object); ok {
					again(pair["m_out_Var"], pair["m_value"])
				}
			}
		}
	}
}

// createReeval is, for each Create action, its reevaluation parameter's slot and the slots each word of the option's name
// reevaluates ("Visible To, Position, and Radius": slots of Visible To, Position and Radius).
var createReeval = map[string]struct {
	at    int
	words map[string][]int
}{
	"Create Effect":        {5, map[string][]int{"Visible To": {0}, "Position": {3}, "Radius": {4}, "Color": {2}}},
	"Create Beam Effect":   {5, map[string][]int{"Visible To": {0}, "Position": {2, 3}, "Color": {4}}},
	"Create Icon":          {3, map[string][]int{"Visible To": {0}, "Position": {1}, "Color": {4}}},
	"Create In-World Text": {5, map[string][]int{"Visible To": {0}, "Position": {2}, "String": {1}, "Color": {6}}},
	"Create HUD Text":      {9, map[string][]int{"Visible To": {0}, "String": {1, 2, 3}, "Sort Order": {5}, "Color": {6, 7, 8}}},
}

// unreevaluated is a Create action's arguments with every one its reevaluation option leaves out held at its value of the
// run (values): reevaluate rewrites the whole 0x4933, and a client that takes the instance later reads it from there. The
// Eichenwalde parkour makes its level rings, icons and names at the start from Global.CPposition, then clears it: every one
// went to the client with a Null place (live 2026-11-09: no difficulties shown). Other actions keep all theirs.
func (x *Executor) unreevaluated(name string, args []Value, values []expr.Value) []Value {
	r, ok := createReeval[name]
	if !ok || r.at >= len(values) {
		return args
	}
	m, _ := values[r.at].(expr.Asset)
	option := x.memberNames[m.GUID]
	if option == "" {
		return args
	}
	keep := map[int]bool{}
	for word, slots := range r.words {
		if strings.Contains(option, word) {
			for _, i := range slots {
				keep[i] = true
			}
		}
	}
	out := make([]Value, len(args))
	for i := range args {
		if out[i] = args[i]; !keep[i] && i < len(values) {
			out[i] = Literal{V: values[i]}
		}
	}
	return out
}

// graphValues are a call's values as its graph takes them: a Create action's reevaluation None goes as Visible To. The client
// draws such a presentation only while one of its Stacks runs (0x1CE8 n9 visible-to, n11 position, n15 radius: ssscan, live
// 2026-11-10, a None ring's effect stayed at its begin, flags 0x4021 and +0x268 0, while a Visible To one drew); None has none.
// With Visible To its visible-to Stack runs, and the server still evaluates the call as None (unreevaluated freezes every
// parameter, the visible-to too), so the list it resolves never changes: the same presentation, drawn.
func (x *Executor) graphValues(name string, values []expr.Value) []expr.Value {
	r, ok := createReeval[name]
	if !ok || r.at >= len(values) {
		return values
	}
	m, _ := values[r.at].(expr.Asset)
	shown, ok := x.noneShown[m.GUID]
	if !ok {
		return values
	}
	out := append([]expr.Value(nil), values...)
	out[r.at] = expr.Asset{GUID: shown}
	return out
}

// Lasting is the number of finished actions kept for their presentation.
func (x *Executor) Lasting() int { return len(x.lasting) }

// args is the argument array of a call as the graphs read 0x4933.
func args(values []expr.Value) runtime.VarValue {
	return runtime.VarValue{Value: expr.Array(values)}
}

// Compare evaluates one comparison through the condition graph 0x14A4 on comp: the graph's Switch on the operator begins the
// BooleanSwitch of that operator, whose true plug begins the graph's final state; the comparison holds when that state is on.
func (x *Executor) Compare(comp *runtime.Component, frame int, left expr.Value, op uint64, right expr.Value) bool {
	g := x.Graph.Graph(x.Cat.Condition.Graph)
	on := runtime.VarValue{Value: true, Scope: x.onRef.Scope, ID: x.onRef.ID}
	inst, ok := x.start(comp, frame, g, []expr.Value{left, expr.Asset{GUID: op}, right}, on)
	if !ok {
		return false
	}
	defer comp.Destroy(inst)
	for _, n := range g.Nodes {
		if n.Class == "STUStatescriptStatePassCGLogicCondition" && n.State >= 0 { // the state the true plugs begin (one per graph)
			s := inst.State(n.State)
			return s != nil && s.Active
		}
	}
	return false
}

// Run runs one action: its graph on comp with the evaluated arguments in 0x4933, for one frame (the action graphs end in
// STUStatescriptActionCGLogicActionDone, "action finished", within the frame; the graphs that wait are queued: docs/WORKSHOP.md plan E3).
func (x *Executor) Run(comp *runtime.Component, frame int, c Call, ev Event) {
	if inst := x.launch(comp, frame, c, ev); inst != nil {
		comp.Destroy(inst)
	}
}

// launch starts an action's graph and runs its first frame; the caller destroys the instance when it finished.
func (x *Executor) launch(comp *runtime.Component, frame int, c Call, ev Event) *runtime.Instance {
	return x.launchOn(comp, true, frame, c, ev)
}

// launchOn is launch; without step the instance only starts, and comp's owner runs it in its next frame.
func (x *Executor) launchOn(comp *runtime.Component, step bool, frame int, c Call, ev Event) *runtime.Instance {
	a := x.Cat.Actions[c.Action]
	values := make([]expr.Value, len(c.Args))
	for i, v := range c.Args {
		values[i] = argValue(v, ev)
	}
	g := x.Graph.Graph(a.Graph)
	var inst *runtime.Instance
	ok := false
	if inst, ok = x.create(comp, g, x.graphValues(x.ActionNames[c.Action], values), x.eventVars(ev)...); !ok {
		return nil
	}
	if x.calls == nil {
		x.calls = map[*runtime.Instance]reeval{}
	}
	for k := range x.calls {
		if !k.Held() {
			delete(x.calls, k) // a thread that never finished its action
		}
	}
	x.calls[inst] = reeval{args: freezeAll(x.unreevaluated(x.ActionNames[c.Action], c.Args, values), ev), ev: ev, last: values}
	inst.Launched = true // made while its entity runs: its StopScript ends it (runtime.Component.Stop)
	if step {
		comp.RunFrame(frame, nil)
	}
	x.Ran[c.Action]++
	return inst
}

func (x *Executor) start(comp *runtime.Component, frame int, g *graph.Graph, values []expr.Value, more ...runtime.VarValue) (*runtime.Instance, bool) {
	inst, ok := x.create(comp, g, values, more...)
	if ok {
		comp.RunFrame(frame, nil)
	}
	return inst, ok
}

// create makes g's instance on comp with the arguments in 0x4933; its Entries run in comp's next update.
func (x *Executor) create(comp *runtime.Component, g *graph.Graph, values []expr.Value, more ...runtime.VarValue) (*runtime.Instance, bool) {
	if g == nil {
		return nil, false
	}
	v := args(values)
	v.Scope, v.ID = x.argsRef.Scope, x.argsRef.ID
	inst, err := comp.Create(g, runtime.NoID, nil, -1, append([]runtime.VarValue{v}, more...), true)
	if err != nil {
		x.logf("workshop: graph %04X: %v", g.Index, err)
		return nil, false
	}
	inst.ServerRun = true // no client runs rules: what the action graph does to a body reaches its owner from the server alone
	return inst, true
}

// The event's variables on an action instance, as the client's Workshop values read them (graph 0x1B4A's implementations,
// docs/WORKSHOP.md 3j): Event Player is variable 0x4C0B, and Attacker, Victim, Healer, Healee, Event Damage / Healing and Event
// Was Critical Hit are keys of the map 0x56C5. Every action graph whose presentation the client runs (Small Message 0x1D7B,
// Create HUD Text 0x1D8A, Create Icon 0x1AB1, Create Effect 0x1CE8...) holds STUStatescriptStateForceSyncVars naming the two
// (its remote-sync prerequisites); the executor set neither, and none of those showed live (2026-11-08).
const (
	EventPlayerVar = 0x4C0B
	EventVar       = 0x56C5
)

// Keys of the event map 0x56C5 (the identifiers 0x1B4A's values read it by).
const (
	eventAttacker = 392   // Attacker (0x4C0D)
	eventVictim   = 393   // Victim (0x4C0E)
	eventHealer   = 7617  // Healer (0x5AED)
	eventHealee   = 1950  // Healee (0x5AEE)
	eventAmount   = 22212 // Event Damage (0x56CC) and Event Healing (0x5AF4)
	eventCritical = 1821  // Event Was Critical Hit (0x56CD)
)

func eventKey(id int) expr.Asset { return expr.Asset{GUID: 0x0D80000000000000 | uint64(id)} }

// eventVars are an action instance's event variables for ev, in the arguments' scope.
func (x *Executor) eventVars(ev Event) []runtime.VarValue {
	var player expr.Value
	if ev.Player != 0 {
		player = expr.Entity{ID: ev.Player}
	}
	var items []expr.MapItem
	add := func(key int, v expr.Value) { items = append(items, expr.MapItem{Key: eventKey(key), Value: v}) }
	if ev.Attacker != 0 {
		add(eventAttacker, expr.Entity{ID: ev.Attacker})
		add(eventHealer, expr.Entity{ID: ev.Attacker})
	}
	if ev.Victim != 0 {
		add(eventVictim, expr.Entity{ID: ev.Victim})
		add(eventHealee, expr.Entity{ID: ev.Victim})
	}
	if ev.Amount != 0 {
		add(eventAmount, ev.Amount)
	}
	if ev.Critical {
		add(eventCritical, true)
	}
	return []runtime.VarValue{
		{Scope: x.argsRef.Scope, ID: EventPlayerVar, Value: player},
		{Scope: x.argsRef.Scope, ID: EventVar, Value: expr.Map{Items: items}},
	}
}
