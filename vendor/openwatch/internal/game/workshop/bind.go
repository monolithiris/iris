// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// MatchState answers the values that read the match or a player (the 267 values have no graphs: server code). The match
// implements it; a nil MatchState makes those values unknown (the rule is not bound).
type MatchState interface {
	Spawned(player uint32) bool
	Alive(player uint32) bool
	ButtonHeld(player uint32, button uint64) bool // button: the Button enum member's identifier
	BetweenRounds() bool
	Host() uint32
	OnTeam(player uint32, team uint64) bool // team: the Team enum member's identifier ("All Teams" holds for every player)
	Hero(player uint32) uint64              // the player's hero (075), 0 for none
	// UsingAbility: the player's hero is using the ability of slot 1, 2 or 3 (the ultimate).
	UsingAbility(player uint32, slot int) bool
	Health(player uint32) float64          // the player's pools together (health, armour, shields)
	UltimatePercent(player uint32) float64 // the ultimate's charge as a percentage of its cost
	Slot(player uint32) int                // the player's slot (the event's player filter "Slot N")
	AllowedHeroes(player uint32) []uint64  // the heroes the player may pick (075), the hero select's order
	TeamOf(player uint32) uint64           // the Team member of the player's team (0: none)
}

// valueFunc evaluates a value from its evaluated arguments.
type valueFunc func(ev Event, args []expr.Value) expr.Value

// builtins are the values the executor evaluates, by display name (the 0x0DE text of 0x162's m_displayName, as the export
// writes it). Values whose only parameter is an enum (Button, Hero, Team...) are the generic enum form (bind: the member).
var builtins = map[string]valueFunc{
	"Event Player": func(ev Event, _ []expr.Value) expr.Value { return expr.Entity{ID: ev.Player} },
	"True":         func(Event, []expr.Value) expr.Value { return true },
	"False":        func(Event, []expr.Value) expr.Value { return false },
	"All Players": func(ev Event, a []expr.Value) expr.Value {
		team, _ := a[0].(expr.Asset)
		out := expr.Array{}
		for _, p := range ev.Players {
			if ev.Match == nil || ev.Match.OnTeam(p, team.GUID) {
				out = append(out, expr.Entity{ID: p})
			}
		}
		return out
	},
	"Has Spawned":       playerBool(func(m MatchState, p uint32) bool { return m.Spawned(p) }),
	"Is Alive":          playerBool(func(m MatchState, p uint32) bool { return m.Alive(p) }),
	"Is Between Rounds": func(ev Event, _ []expr.Value) expr.Value { return ev.Match != nil && ev.Match.BetweenRounds() },
	"Host Player": func(ev Event, _ []expr.Value) expr.Value {
		if ev.Match == nil {
			return expr.Entity{}
		}
		return expr.Entity{ID: ev.Match.Host()}
	},
	"Null": func(Event, []expr.Value) expr.Value { return expr.Entity{} },
	"Hero Of": func(ev Event, a []expr.Value) expr.Value {
		p, _ := a[0].(expr.Entity)
		if ev.Match == nil {
			return expr.Asset{}
		}
		return expr.Asset{GUID: ev.Match.Hero(p.ID)}
	},
	"Players On Hero": func(ev Event, a []expr.Value) expr.Value {
		hero, _ := a[0].(expr.Asset)
		team, _ := a[1].(expr.Asset)
		out := expr.Array{}
		for _, p := range ev.Players {
			if ev.Match != nil && ev.Match.Hero(p) == hero.GUID && ev.Match.OnTeam(p, team.GUID) {
				out = append(out, expr.Entity{ID: p})
			}
		}
		return out
	},
	"Is Using Ability 1":      usingAbility(1),
	"Is Using Ability 2":      usingAbility(2),
	"Is Using Ultimate":       usingAbility(3),
	"Health":                  playerNumber(func(m MatchState, p uint32) float64 { return m.Health(p) }),
	"Ultimate Charge Percent": playerNumber(func(m MatchState, p uint32) float64 { return m.UltimatePercent(p) }),
	"Allowed Heroes": func(ev Event, a []expr.Value) expr.Value {
		p, _ := a[0].(expr.Entity)
		out := expr.Array{}
		if ev.Match != nil {
			for _, h := range ev.Match.AllowedHeroes(p.ID) {
				out = append(out, expr.Asset{GUID: h})
			}
		}
		return out
	},
	"Team Of": func(ev Event, a []expr.Value) expr.Value {
		p, _ := a[0].(expr.Entity)
		if ev.Match == nil {
			return expr.Asset{}
		}
		return expr.Asset{GUID: ev.Match.TeamOf(p.ID)}
	},
	"First Of": func(_ Event, a []expr.Value) expr.Value {
		if arr, ok := a[0].(expr.Array); ok {
			if len(arr) == 0 {
				return nil
			}
			return arr[0]
		}
		return a[0]
	},
	"Randomized Array": func(_ Event, a []expr.Value) expr.Value {
		arr, ok := a[0].(expr.Array)
		if !ok {
			return a[0]
		}
		out := append(expr.Array{}, arr...)
		rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
		return out
	},
	// Custom String: the text with {0} {1} {2} replaced by the other arguments (the catalogue's description; an argument left
	// out of the export is Null).
	"Custom String": func(ev Event, a []expr.Value) expr.Value { return formatString(ev, a) },
	"Is Button Held": func(ev Event, a []expr.Value) expr.Value {
		p, _ := a[0].(expr.Entity)
		b, _ := a[1].(expr.Asset)
		return ev.Match != nil && ev.Match.ButtonHeld(p.ID, b.GUID)
	},
}

// textOf is a value as a Custom String argument writes it.
func textOf(v expr.Value) string { return textOfIn(Event{}, v) }

// textOfIn is textOf with the event's match (a player is written by its name). The forms are the client's text of a value
//
// a vector "(%.2f, %.2f, %.2f)", a colour "(r, g, b, a)", an array its first element ("0" when empty), an entity without
// a name "Entity N" ("0" for Null; string 0x0DE000000000BAC1).
func textOfIn(ev Event, v expr.Value) string {
	return clampString(textOfInDepth(ev, v, 0))
}

func textOfInDepth(ev Event, v expr.Value, depth int) string {
	if depth > maxArrayDepth+2 {
		return ""
	}
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case expr.Entity:
		if w := world(ev); w != nil && expr.ValidEntity(x.ID) {
			return w.Name(x.ID)
		}
		if x.ID == 0 {
			return "0"
		}
		return fmt.Sprintf("Entity %d", x.ID)
	case expr.Vec3:
		return fmt.Sprintf("(%.2f, %.2f, %.2f)", float64(float32(x.X)), float64(float32(x.Y)), float64(float32(x.Z)))
	case expr.Color:
		return fmt.Sprintf("(%d, %d, %d, %d)", uint8(x), uint8(x>>8), uint8(x>>16), uint8(x>>24))
	case expr.Asset:
		if ev.X != nil && ev.X.memberLabels[x.GUID] != "" {
			return ev.X.memberLabels[x.GUID]
		}
		// a hero record (075) is its STUHero m_externalName text
		if ev.X != nil && ev.X.heroNames[x.GUID] != "" {
			return ev.X.heroNames[x.GUID]
		}
		return memberName(ev, x)
	case expr.Array:
		if len(x) == 0 {
			return "0"
		}
		return textOfInDepth(ev, x[0], depth+1)
	}
	return numText(expr.Float(v))
}

// numText is a number as the client writes it: the integer when the number is within 1.19e-5 of it (rounded
// half away from zero, in float32), else two decimals.
func numText(f float64) string {
	x := float32(f)
	r := x + 0.5
	if x <= 0 {
		r = x - 0.5
	}
	if r > math.MinInt32 && r < math.MaxInt32 {
		if i := int32(r); math.Abs(float64(float32(i)-x)) < 1.1920929e-5 {
			return strconv.Itoa(int(i))
		}
	}
	return strconv.FormatFloat(float64(x), 'f', 2, 64)
}

func playerNumber(f func(MatchState, uint32) float64) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		p, _ := a[0].(expr.Entity)
		if ev.Match == nil {
			return expr.F32(0)
		}
		return expr.F32(f(ev.Match, p.ID))
	}
}

func usingAbility(slot int) valueFunc {
	return playerBool(func(m MatchState, p uint32) bool { return m.UsingAbility(p, slot) })
}

func playerBool(f func(MatchState, uint32) bool) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		p, _ := a[0].(expr.Entity)
		return ev.Match != nil && f(ev.Match, p.ID)
	}
}

// call is a bound value: a builtin over bound arguments.
type call struct {
	f       valueFunc
	args    []Value
	minArgs int // absent arguments are nil
	op      string
}

func (c call) Eval(ev Event) expr.Value {
	vals := make([]expr.Value, max(len(c.args), c.minArgs))
	for i, a := range c.args {
		vals[i] = a.Eval(ev)
	}
	return c.f(ev, vals)
}

// Coverage is how much of a script the catalogue and the executor know: per kind (action, value, event, member) the distinct
// names the script uses, those the catalogue names (Known), the actions with a graph, and the values the executor evaluates.
type Coverage struct {
	Actions, Values, Events                 map[string]int // name -> uses
	KnownActions, GraphActions, KnownValues []string
	KnownEvents, EvalValues, Members        []string
	Heroes                                  []string // hero names (Binder.Heroes)
	Unknown                                 []string // names in neither the catalogue's entries nor its enum members
	Bound                                   []string // rules bound to executor rules
	NotBound                                map[string]string
	// Missing: every construct a rule could not bind for ("value: Distance Between", "action: ..."), counted per rule.
	Missing map[string]int
}

func (c *Coverage) String() string {
	return fmt.Sprintf("actions %d distinct (%d in catalogue, %d with graph); values %d distinct (%d catalogue values, %d enum members, %d heroes, %d evaluated); events %d (%d in catalogue); unknown %v; rules bound %d/%d",
		len(c.Actions), len(c.KnownActions), len(c.GraphActions), len(c.Values), len(c.KnownValues), len(c.Members), len(c.Heroes), len(c.EvalValues),
		len(c.Events), len(c.KnownEvents), c.Unknown, len(c.Bound), len(c.Bound)+len(c.NotBound))
}

// Binder turns a parsed script into executor rules over the catalogue.
type Binder struct {
	script  *Script           // the script being bound (its declared variables)
	miss    map[string]bool   // the constructs the current rule misses (Coverage.Missing)
	noComma map[string]string // member names without their commas (commaName)
	Cat     *Catalogue
	Names   *Names
	// Ops maps the export's comparison symbols to the condition graph's operator identifiers (the members of the operator
	// enum, by display name).
	Ops map[string]uint64
	// Heroes maps hero names to the hero records (075): a record's name text (m_externalName, graph.Body.Name; HeroNames).
	Heroes map[string]uint64
}

// HeroNames are the hero records' names (graph.Store bodies: the 075 record's m_externalName text): the playable heroes first,
// a non-playable record only for a name no playable hero has.
func HeroNames(store *graph.Store) map[string]uint64 {
	out := map[string]uint64{}
	for _, npc := range []bool{false, true} {
		for _, g := range store.BodyGUIDs() {
			b := store.Bodies()[g]
			if _, seen := out[b.Name]; b.NPC == npc && b.Name != "" && b.Hero != 0 && !seen {
				out[b.Name] = b.Hero
			}
		}
	}
	return out
}

// heroTexts is each hero record's (075) name for the server's text (textOfIn): a playable body's name before an NPC body's
// that shares the record, the alphabetically first of those, so the same every run.
func heroTexts(store *graph.Store) map[uint64]string {
	out := map[uint64]string{}
	for _, npc := range []bool{false, true} {
		names := map[uint64]string{}
		for _, b := range store.Bodies() {
			if b.NPC == npc && b.Name != "" && b.Hero != 0 && out[b.Hero] == "" && (names[b.Hero] == "" || b.Name < names[b.Hero]) {
				names[b.Hero] = b.Name
			}
		}
		maps.Copy(out, names)
	}
	return out
}

// waitBehaviours are Wait's behaviour literals (STUCGLogicWaitBehavior, named in the editor's code, not 0x162): whether the rule aborts
// when its conditions go false during the wait, or starts over when they go false and true again (flow.go stepThreads).
var waitBehaviours = map[string]int{"Ignore Condition": waitIgnore, "Abort When False": waitAbort, "Restart When True": waitRestart}

const (
	waitIgnore = iota
	waitAbort
	waitRestart
)

// Bind binds every enabled rule it can (all its names known, every action a graph with the catalogue's parameter count, every
// value evaluated) and reports the coverage; the rest are listed in NotBound with the first reason.
func (b *Binder) Bind(s *Script) ([]Rule, *Coverage) {
	b.script = s
	cov := &Coverage{Actions: map[string]int{}, Values: map[string]int{}, Events: map[string]int{}, NotBound: map[string]string{}, Missing: map[string]int{}}
	for _, r := range s.Rules {
		if len(r.Event) > 0 {
			cov.Events[r.Event[0]]++
		}
		count := func(st Stmt, isAction bool) {
			for _, e := range []*Expr{st.Left, st.Right} {
				e.Walk(func(x *Expr) {
					if x.Name == "" || x.Name == "Global" {
						return
					}
					if isAction && x == st.Left && st.Op == "" {
						cov.Actions[x.Name]++
						return
					}
					cov.Values[x.Name]++
				})
			}
		}
		for _, st := range r.Conditions {
			count(st, false)
		}
		for _, st := range r.Actions {
			count(st, true)
		}
	}
	for n := range cov.Actions {
		if i, ok := b.Names.Actions[n]; ok {
			cov.KnownActions = append(cov.KnownActions, n)
			if b.Cat.Actions[i].Graph != 0 {
				cov.GraphActions = append(cov.GraphActions, n)
			}
		} else {
			cov.Unknown = append(cov.Unknown, n)
		}
	}
	for n := range cov.Values {
		_, isValue := b.Names.Values[n]
		_, isMember := b.Names.Members[n]
		_, isWait := waitBehaviours[n]
		switch {
		case b.Heroes[n] != 0:
			cov.Heroes = append(cov.Heroes, n)
		case isWait:
			cov.Members = append(cov.Members, n)
		case isValue:
			cov.KnownValues = append(cov.KnownValues, n)
			if _, ok := builtins[n]; ok || lazyBuiltins[n] != nil || b.enumForm(n) {
				cov.EvalValues = append(cov.EvalValues, n)
			}
		case builtins[n] != nil || lazyBuiltins[n] != nil || n == "Compare" || n == "Global Variable" || n == "Player Variable":
			cov.EvalValues = append(cov.EvalValues, n) // the server's own value, not in the 1.74 catalogue
		case isMember:
			cov.Members = append(cov.Members, n)
		default:
			cov.Unknown = append(cov.Unknown, n)
		}
	}
	for n := range cov.Events {
		if _, ok := b.Names.Events[n]; ok {
			cov.KnownEvents = append(cov.KnownEvents, n)
		} else {
			cov.Unknown = append(cov.Unknown, n)
		}
	}
	for _, l := range [][]string{cov.KnownActions, cov.GraphActions, cov.KnownValues, cov.KnownEvents, cov.EvalValues, cov.Members, cov.Heroes, cov.Unknown} {
		sort.Strings(l)
	}
	var rules []Rule
	for _, r := range s.Rules {
		if r.Disabled {
			continue
		}
		b.miss = map[string]bool{}
		rule, err := b.rule(s, r)
		for k := range b.miss {
			cov.Missing[k]++
		}
		if err != nil {
			cov.NotBound[r.Name] = err.Error()
			continue
		}
		cov.Bound = append(cov.Bound, r.Name)
		rules = append(rules, rule)
	}
	return rules, cov
}

// enumForm: the value takes exactly one parameter that is not a typed value (STUCGLogicParamValue): an enum (STUCGLogicParamEnum, its enum
// in Param.Type) or a literal kind (Button STUCGLogicButton, Team STUCGLogicTeam, Hero STUCGLogicHero...). Its argument is a member
// name and the value is that member. HYPOTHESIS for the literal kinds: they name no enum, and the member is taken from the
// enum that holds the name (Button's names are the members of one 0x162 enum: Primary Fire, Jump, Interact, Ability 1...);
// hero names are no enum members (Hero(X) stays unbound: the hero GUIDs).
func (b *Binder) enumForm(name string) bool {
	i, ok := b.Names.Values[name]
	if !ok {
		return false
	}
	p := b.Cat.Values[i].Params
	return len(p) == 1 && p[0].Class != typedValue
}

const typedValue = stuname.STUCGLogicParamValue

func (b *Binder) rule(s *Script, r TextRule) (Rule, error) {
	var first error
	fail := func(err error) {
		if first == nil {
			first = err
		}
	}
	if len(r.Event) == 0 {
		return Rule{}, fmt.Errorf("no event")
	}
	ev, ok := b.Names.Events[r.Event[0]]
	if !ok {
		ev, ok = b.Names.Events[folded(b.Names.Events, r.Event[0])] // "Player dealt damage"
	}
	if !ok {
		b.missing("event: " + r.Event[0])
		return Rule{}, fmt.Errorf("event %q not in the catalogue", r.Event[0])
	}
	out := Rule{Name: r.Name, Event: ev}
	if r.Event[0] == "Subroutine" {
		if len(r.Event) < 2 {
			return Rule{}, fmt.Errorf("subroutine rule without a name")
		}
		out.Sub = r.Event[1]
	} else {
		if len(r.Event) > 1 && r.Event[1] != "All" {
			v, err := b.member(r.Event[1], 0)
			if err != nil {
				return Rule{}, fmt.Errorf("event team %q: %v", r.Event[1], err)
			}
			out.Team = v.V.(expr.Asset).GUID
		}
		if len(r.Event) > 2 && r.Event[2] != "All" {
			var slot int
			if n, err := fmt.Sscanf(r.Event[2], "Slot %d", &slot); err == nil && n == 1 {
				out.Slot = slot + 1
			} else if out.Hero = b.Heroes[r.Event[2]]; out.Hero == 0 {
				b.missing("event filter: " + r.Event[2])
				return Rule{}, fmt.Errorf("event player filter %q is neither a hero nor a slot", r.Event[2])
			}
		}
	}
	for _, c := range r.Conditions {
		if c.Disabled {
			continue
		}
		op, ok := b.Ops[c.Op]
		if !ok {
			b.missing("operator: " + c.Op)
			fail(fmt.Errorf("operator %q", c.Op))
			continue
		}
		l, err := b.value(c.Left)
		if err != nil {
			fail(err)
			continue
		}
		rv, err := b.value(c.Right)
		if err != nil {
			fail(err)
			continue
		}
		out.Conditions = append(out.Conditions, Condition{Left: l, Op: op, Right: rv})
	}
	for _, a := range r.Actions {
		if a.Disabled {
			continue
		}
		c, err := b.action(a)
		if err != nil {
			fail(err)
			continue
		}
		out.Actions = append(out.Actions, c)
	}
	if first == nil {
		var err error
		if out.Actions, err = link(out.Actions, b.Names.Actions["End"]); err != nil {
			b.missing("flow: " + err.Error())
			fail(err)
		}
	}
	return out, first
}

// action binds one action statement: an assignment, a flow control action the executor runs, or an action graph call.
func (b *Binder) action(a Stmt) (Call, error) {
	if a.Op != "" {
		return b.assignment(a.Left, a.Op, a.Right)
	}
	if _, ok := b.Names.Actions[a.Left.Name]; !ok && a.Left != nil {
		if n := folded(b.Names.Actions, a.Left.Name); n != "" {
			renamed := *a.Left // "Log to Inspector" is 1.74's "Log To Inspector"
			renamed.Name = n
			a.Left = &renamed
		}
	}
	i, ok := b.Names.Actions[a.Left.Name]
	if !ok {
		b.missing("action: " + a.Left.Name)
		return Call{}, fmt.Errorf("action %q not in the catalogue", a.Left.Name)
	}
	act := b.Cat.Actions[i]
	if c, isVar, err := b.varCall(a.Left); isVar {
		return c, err
	}
	if c, isFlow, err := b.flow(a.Left, i); isFlow {
		return c, err
	}
	if act.Graph == 0 {
		b.missing("flow: " + a.Left.Name)
		return Call{}, fmt.Errorf("action %q is flow control (not run yet)", a.Left.Name)
	}
	if len(a.Left.Args) < len(act.Params) {
		a.Left = b.withDefaults(a.Left, act.Params)
	}
	if len(a.Left.Args) != len(act.Params) {
		b.missing(fmt.Sprintf("action arguments: %s (%d, catalogue %d)", a.Left.Name, len(a.Left.Args), len(act.Params)))
		return Call{}, fmt.Errorf("action %q: %d arguments, catalogue %d", a.Left.Name, len(a.Left.Args), len(act.Params))
	}
	c := Call{Action: i}
	var first error
	for ai, arg := range a.Left.Args {
		if behaviour, ok := waitBehaviours[arg.Name]; ok && !arg.Call {
			// a wait behaviour (STUCGLogicWaitBehavior) argument: the executor applies it; the graph gets no member (its identifiers are
			// not in 0x162: open).
			c.Flow.Abort = behaviour == waitAbort
			c.Flow.Restart = behaviour == waitRestart
			c.Args = append(c.Args, Literal{V: expr.Asset{}})
			continue
		}
		if idx, ok := b.varIndex(arg, strings.Contains(a.Left.Name, "Global")); ok && strings.Contains(a.Left.Name, "Variable") {
			c.Args = append(c.Args, Literal{V: expr.F32(float64(idx))}) // the variable parameter: its index (opcode 72)
			continue
		}
		var v Value
		var err error
		if _, member := b.Names.Members[arg.Name]; member && arg.bound == nil && act.Params[ai].Class != typedValue && !arg.Call && arg.Of == nil {
			v, err = b.memberExpr(arg, act.Params[ai].Type) // an enum parameter: the member, not a value of that name (Left)
		} else {
			v, err = b.value(arg)
		}
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		c.Args = append(c.Args, v)
	}
	return c, first
}

// flow binds the flow control actions the executor runs (flow.go): the 11 without a graph, Skip / Skip If / Wait Until in
// place of their graphs (whose own nodes are no Workshop flow nodes the runtime models), and Abort without a graph.
// isFlow: the name is one of them.
func (b *Binder) flow(e *Expr, action int) (c Call, isFlow bool, err error) {
	c = Call{Action: action}
	arg := func(i int) Value {
		if i >= len(e.Args) {
			if err == nil {
				err = fmt.Errorf("%s: argument %d missing", e.Name, i)
			}
			return Literal{}
		}
		v, verr := b.value(e.Args[i])
		if verr != nil && err == nil {
			err = verr
		}
		return v
	}
	name := func(i int) string {
		if i >= len(e.Args) {
			if err == nil {
				err = fmt.Errorf("%s: argument %d missing", e.Name, i)
			}
			return ""
		}
		return e.Args[i].Name
	}
	forVar := func(global bool, of *Expr, at int) {
		if at >= len(e.Args) {
			err = fmt.Errorf("%s: no variable", e.Name)
			return
		}
		idx, ok := b.varIndex(e.Args[at], global)
		if !ok {
			err = fmt.Errorf("%s: variable %s not declared", e.Name, e.Args[at])
			return
		}
		c.Flow.Var = VarRead{Global: global, Index: idx}
		if !global {
			c.Flow.Var.Of, err = b.value(of)
		}
		c.Flow.Start, c.Flow.Stop, c.Flow.Step = arg(at+1), arg(at+2), arg(at+3)
	}
	switch e.Name {
	case "If":
		c.Flow.Kind, c.Flow.Cond = FlowIf, arg(0)
	case "Else If":
		c.Flow.Kind, c.Flow.Cond = FlowElseIf, arg(0)
	case "Else":
		c.Flow.Kind = FlowElse
	case "End":
		c.Flow.Kind = FlowEnd
	case "While":
		c.Flow.Kind, c.Flow.Cond = FlowWhile, arg(0)
	case "Break":
		c.Flow.Kind = FlowBreak
	case "Continue":
		c.Flow.Kind = FlowContinue
	case "For Global Variable":
		c.Flow.Kind = FlowFor
		forVar(true, nil, 0)
	case "For Player Variable":
		c.Flow.Kind = FlowFor
		if len(e.Args) > 0 {
			forVar(false, e.Args[0], 1)
		}
	case "Skip":
		c.Flow.Kind, c.Flow.Count = FlowSkip, arg(0)
	case "Skip If":
		c.Flow.Kind, c.Flow.Cond, c.Flow.Count = FlowSkipIf, arg(0), arg(1)
	case "Wait Until":
		c.Flow.Kind, c.Flow.Cond, c.Flow.Count = FlowWaitUntil, arg(0), arg(1)
	case "Call Subroutine":
		c.Flow.Kind, c.Flow.Sub = FlowCall, name(0)
	case "Start Rule":
		c.Flow.Kind, c.Flow.Sub = FlowStartRule, name(0)
		c.Flow.Restart = len(e.Args) > 1 && e.Args[1].Name == "Restart Rule"
	case "Abort":
		if b.Cat.Actions[action].Graph != 0 {
			return c, false, nil // the graph's STUStatescriptActionAbortCGLogicAction (nodes.workshopFlow)
		}
		c.Flow.Kind = FlowAbort
	default:
		return c, false, nil
	}
	if err != nil {
		b.missing("flow: " + e.Name + " (arguments)")
	}
	return c, true, err
}

// link sets the jumps of a rule's blocks: each If / Else If / Else to the next branch, every branch's End, a While's and
// For's End and back, Break / Continue to their loop's End. A block left open at the end of the actions is closed there (the
// editor writes no End for it), an End without a block does nothing. end is the End action's index (the closing Calls').
func link(acts []Call, end int) ([]Call, error) {
	type block struct {
		open, last int
		members    []int // the Else Ifs and the Else
		escapes    []int // the Breaks and Continues of a loop
	}
	var stack []*block
	innerLoop := func() *block {
		for i := len(stack) - 1; i >= 0; i-- {
			if k := acts[stack[i].open].Flow.Kind; k == FlowWhile || k == FlowFor {
				return stack[i]
			}
		}
		return nil
	}
	for j := 0; j < len(acts) || len(stack) > 0; j++ {
		if j == len(acts) {
			acts = append(acts, Call{Action: end, Flow: Flow{Kind: FlowEnd}})
		}
		f := &acts[j].Flow
		switch f.Kind {
		case FlowIf, FlowWhile, FlowFor:
			stack = append(stack, &block{open: j, last: j})
		case FlowElseIf, FlowElse:
			if len(stack) == 0 || acts[stack[len(stack)-1].open].Flow.Kind != FlowIf {
				return nil, fmt.Errorf("an Else outside an If")
			}
			top := stack[len(stack)-1]
			acts[top.last].Flow.Jump = j
			top.last = j
			top.members = append(top.members, j)
		case FlowBreak, FlowContinue:
			l := innerLoop()
			if l == nil && f.Kind == FlowContinue {
				// outside a loop a Continue does nothing: scripts keep a Continue to carry a comment (Taw's Mercy Parkour Editor's
				// "-- INSTRUCTIONS --"). INFERRED: the editor takes it and the stock runner passes it.
				*f = Flow{Kind: FlowSkip, Count: Literal{V: expr.F32(0)}}
				continue
			}
			if l == nil {
				return nil, fmt.Errorf("a Break outside a loop")
			}
			l.escapes = append(l.escapes, j)
		case FlowEnd:
			if len(stack) == 0 {
				// an End with no block does nothing: under a comment (5D4FX's README) or a disabled While's (FBZHE). INFERRED: the
				// editor takes it, as a lone Continue.
				*f = Flow{Kind: FlowSkip, Count: Literal{V: expr.F32(0)}}
				continue
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			f.Jump = -1
			if acts[top.open].Flow.Kind == FlowIf {
				if acts[top.last].Flow.Kind != FlowElse {
					acts[top.last].Flow.Jump = j
				}
				for _, m := range top.members {
					acts[m].Flow.End = j
				}
				continue
			}
			acts[top.open].Flow.End = j
			f.Jump = top.open
			for _, e := range top.escapes {
				acts[e].Flow.End = j
			}
		}
	}
	return acts, nil
}

// withDefaults is a call that leaves out trailing parameters a later editor added, each an enum with a "Default" member
// (Start Forcing Player Outlines' outline type, which older exports do not write), with Default for them; the call as it was
// otherwise.
func (b *Binder) withDefaults(e *Expr, params []Param) *Expr {
	args := append([]*Expr(nil), e.Args...)
	for _, p := range params[len(args):] {
		found := false
		for _, m := range b.Names.Members["Default"] {
			found = found || p.Class == EnumParam && (p.Type == 0 || m.Enum == p.Type) // the outline type names no enum
		}
		if !found {
			return e
		}
		args = append(args, &Expr{Name: "Default"})
	}
	out := *e
	out.Args = args
	return &out
}

// folded is the name in names equal to name but for its case ("": none).
func folded(names map[string]int, name string) string {
	for n := range names {
		if strings.EqualFold(n, name) {
			return n
		}
	}
	return ""
}

// foldedValue is the catalogue's value whose name is name but for its case, when name itself names none ("": none).
func (b *Binder) foldedValue(name string) string {
	if _, ok := b.Names.Values[name]; ok || builtins[name] != nil || lazyBuiltins[name] != nil {
		return ""
	}
	for n := range b.Names.Values {
		if strings.EqualFold(n, name) {
			return n
		}
	}
	return ""
}

// missing records a construct the rule being bound needs and the executor does not have (Coverage.Missing).
func (b *Binder) missing(what string) {
	if b.miss != nil {
		b.miss[what] = true
	}
}

// value binds one value expression: a literal, a variable, a value the executor evaluates (builtins, lazyBuiltins: their
// own server code, so also values the 1.74 catalogue does not list, which the later editors write), an enum member.
func (b *Binder) value(e *Expr) (Value, error) {
	switch {
	case e.bound != nil:
		return e.bound, nil
	case e.Num != nil:
		return Literal{V: expr.F32(*e.Num)}, nil
	case e.Str != nil:
		return Literal{V: *e.Str}, nil
	case e.Of != nil:
		v, _, err := b.variable(e)
		return v, err
	}
	switch {
	case (e.Name == "Global Variable" && len(e.Args) == 1) || (e.Name == "Player Variable" && len(e.Args) == 2):
		// the call form of a variable read: Global Variable(A), Player Variable(Event Player, A)
		global := len(e.Args) == 1
		of := &Expr{Name: "Global"}
		if !global {
			of = e.Args[0]
		}
		v, _, err := b.variable(&Expr{Of: of, Var: e.Args[len(e.Args)-1].Name})
		return v, err
	case e.Name == "Compare" && len(e.Args) == 3 && e.Args[1].Name != "" && !e.Args[1].Call:
		l, err := b.value(e.Args[0])
		if err != nil {
			return nil, err
		}
		r, err := b.value(e.Args[2])
		if err != nil {
			return nil, err
		}
		return call{f: builtins["Compare"], op: "Compare", args: []Value{l, Literal{V: e.Args[1].Name}, r}}, nil
	}
	if n := b.foldedValue(e.Name); n != "" {
		renamed := *e // a later editor's casing of a 1.74 value: "Number of Players" is 1.74's "Number Of Players"
		renamed.Name = n
		e = &renamed
	}
	if f, ok := lazyBuiltins[e.Name]; ok {
		c := lazyCall{f: f, op: e.Name}
		for _, a := range e.Args {
			v, err := b.value(a)
			if err != nil {
				return nil, err
			}
			c.args = append(c.args, v)
		}
		for len(c.args) < 3 && e.Name != "Array" { // Array takes its items as they are: padded, Array(1, 3) held a null third
			c.args = append(c.args, Literal{})
		}
		return c, nil
	}
	if (e.Name == "Map" || e.Name == "Game Mode") && len(e.Args) == 1 && !e.Args[0].Call && e.Args[0].Name != "" {
		// the map / mode literal (STUCGLogicMap / STUCGLogicGameMode: no enum member), compared by name with Current Map / Current
		// Game Mode (values.go)
		return Literal{V: e.Args[0].Name}, nil
	}
	vi, isValue := b.Names.Values[e.Name]
	var params []Param
	if isValue {
		params = b.Cat.Values[vi].Params
	}
	if f, ok := builtins[e.Name]; ok && (e.Call || len(params) == 0) {
		c := call{f: f, minArgs: max(len(params), 6), op: e.Name}
		for i, a := range e.Args {
			switch {
			case i < len(params) && params[i].Class == EnumParam && a.bound == nil && !a.Call && a.Name != "":
				v, err := b.memberExpr(a, params[i].Type)
				if err != nil {
					return nil, err
				}
				c.args = append(c.args, v)
			default:
				v, err := b.value(a)
				if err != nil {
					return nil, err
				}
				c.args = append(c.args, v)
			}
		}
		if e.Name == "Evaluate Once" {
			if len(c.args) == 0 {
				return evalOnce{Literal{}}, nil
			}
			return evalOnce{c.args[0]}, nil
		}
		if e.Name == "Local Player" {
			return localPlayer{}, nil
		}
		return c, nil
	}
	if isValue {
		if b.enumForm(e.Name) && len(e.Args) == 1 && b.Heroes[e.Args[0].Name] != 0 && !e.Args[0].Call {
			return Literal{V: expr.Asset{GUID: b.Heroes[e.Args[0].Name]}}, nil
		}
		if b.enumForm(e.Name) && len(e.Args) == 1 {
			return b.memberExpr(e.Args[0], params[0].Type)
		}
		if _, isMember := b.Names.Members[e.Name]; isMember && !e.Call {
			return b.memberExpr(e, 0) // a member that shares a value's name (Health, Add, Append To Array as an operation)
		}
		b.missing("value: " + e.Name)
		return nil, fmt.Errorf("value %q not evaluated yet", e.Name)
	}
	if !e.Call {
		return b.memberExpr(e, 0)
	}
	b.missing("value: " + e.Name + " (not in the catalogue)")
	return nil, fmt.Errorf("value %q not in the catalogue", e.Name)
}

// lazyFunc evaluates a value from its bound arguments (the array values that evaluate an argument per element, If-Then-Else).
type lazyFunc func(ev Event, args []Value) expr.Value

var lazyBuiltins = map[string]lazyFunc{}

type lazyCall struct {
	f    lazyFunc
	args []Value
	op   string
}

func (c lazyCall) Eval(ev Event) expr.Value { return c.f(ev, c.args) }

// evalOnce is Evaluate Once: a reevaluated parameter keeps the value it had when the action ran (Freeze).
type evalOnce struct{ arg Value }

func (o evalOnce) Eval(ev Event) expr.Value { return o.arg.Eval(ev) }

// Freeze is an action parameter v with every Evaluate Once in it replaced by its value now: the form a lasting action's
// reevaluated parameters are evaluated in again every frame (Executor.reevaluate). An Evaluate Once that is the whole
// parameter keeps the parameter's value as the graph takes it (argValue); one inside a value keeps that value's own.
func Freeze(v Value, ev Event) Value {
	if x, ok := v.(evalOnce); ok {
		return Literal{V: argValue(x.arg, ev)}
	}
	return freezeIn(v, ev)
}

func freezeAll(args []Value, ev Event) []Value {
	out := make([]Value, len(args))
	for i, a := range args {
		out[i] = Freeze(a, ev)
	}
	return out
}

// freezeIn is Freeze inside a value: an Evaluate Once there is the value its parent reads, and over a Custom String the
// text that keeps its client map for a Custom String around it (frozenText).
func freezeIn(v Value, ev Event) Value {
	switch x := v.(type) {
	case evalOnce:
		if c, ok := x.arg.(call); ok && c.op == customString && ev.X != nil && ev.X.customString != 0 {
			return frozenText{customText(c, ev)}
		}
		if c, ok := x.arg.(call); ok && (c.op == "Current Map" || c.op == "Current Game Mode") {
			return c // the same all match: kept as the call, so a Custom String around it still sends the record (clientRecord)
		}
		return Literal{V: x.arg.Eval(ev)}
	case call:
		x.args = freezeInAll(x.args, ev)
		return x
	case lazyCall:
		x.args = freezeInAll(x.args, ev)
		return x
	case VarRead:
		if x.Of != nil {
			x.Of = freezeIn(x.Of, ev)
		}
		return x
	}
	return v
}

func freezeInAll(args []Value, ev Event) []Value {
	out := make([]Value, len(args))
	for i, a := range args {
		out[i] = freezeIn(a, ev)
	}
	return out
}

// frozenText is a nested Evaluate Once over a Custom String once frozen: any value reads the server's text, as before it
// froze, and a Custom String around it takes the client map (customText).
type frozenText struct{ t *expr.ClientText }

func (f frozenText) Eval(Event) expr.Value { return f.t.Text }

// member is an enum member literal; enum names the enum when the parameter says it (0: the name must be unambiguous, or every
// candidate shares the name across enums and the first is taken: HYPOTHESIS, the argument's parameter type decides in stock).
func (b *Binder) memberExpr(e *Expr, enum uint64) (Value, error) {
	v, err := b.member(e.Name, enum)
	if err != nil {
		return nil, err
	}
	label := e.authoredName
	if label == "" {
		label = e.Name
	}
	v.authored = label
	return v, nil
}

func (b *Binder) member(name string, enum uint64) (Literal, error) {
	ms := b.Names.Members[name]
	if len(ms) == 0 {
		ms = b.Names.Members[b.commaName(name)]
	}
	if len(ms) == 0 {
		b.missing("name: " + name)
		return Literal{}, fmt.Errorf("name %q is neither a value nor an enum member", name)
	}
	for _, m := range ms {
		memberNames.Store(m.ID, name)
	}
	for _, m := range ms {
		if enum != 0 && m.Enum == enum {
			return Literal{V: expr.Asset{GUID: m.ID}}, nil
		}
	}
	return Literal{V: expr.Asset{GUID: ms[0].ID}}, nil
}

// commaName is the catalogue's name of a member the export writes without its commas ("Visible To Position and Radius" for
// "Visible To, Position, and Radius": the text form drops them, since ',' splits the arguments).
func (b *Binder) commaName(name string) string {
	if b.noComma == nil {
		b.noComma = map[string]string{}
		for n := range b.Names.Members {
			if strings.Contains(n, ",") {
				b.noComma[strings.ReplaceAll(n, ",", "")] = n
			}
		}
	}
	return b.noComma[name]
}

// OpsByBehaviour names the condition graph's operators (ids: its Switch cases) by what the stock graph answers for an equal, a
// less and a greater pair (5,5 / 3,5 / 5,3): the operator parameter (STUCGLogicOperator) carries no names and the operator identifiers
// are no enum members of 0x162, so the symbol is read from the graph's behaviour, not from a table.
func (x *Executor) OpsByBehaviour(comp *runtime.Component, ids []uint64) map[string]uint64 {
	symbols := map[[3]bool]string{
		{true, false, false}: "==", {false, true, true}: "!=", {false, true, false}: "<",
		{true, true, false}: "<=", {false, false, true}: ">", {true, false, true}: ">=",
	}
	out := map[string]uint64{}
	for _, op := range ids {
		var p [3]bool
		for i, pr := range [3][2]float64{{5, 5}, {3, 5}, {5, 3}} {
			p[i] = x.Compare(comp, 0, expr.F32(pr[0]), op, expr.F32(pr[1]))
		}
		if sym, ok := symbols[p]; ok {
			out[sym] = op
		}
	}
	return out
}
