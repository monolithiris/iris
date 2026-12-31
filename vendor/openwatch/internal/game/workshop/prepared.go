// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

const preparedVersion = 1

// MaxTextBytes bounds preparation work on the lobby's settings path.
const MaxTextBytes = 512 << 10

// PreparedProgram is the bound form of a text import.
type PreparedProgram struct {
	Version      int                        `json:"version"`
	Rules        []preparedRule             `json:"rules"`
	Settings     map[string]preparedSetting `json:"settings,omitempty"`
	MemberLabels map[uint64]string          `json:"memberLabels,omitempty"`
	Skipped      map[string]string          `json:"skipped,omitempty"`
}

type preparedRule struct {
	Name       string              `json:"name"`
	Event      int                 `json:"event"`
	EventKey   uint64              `json:"eventKey,string"`
	Team       uint64              `json:"team,omitempty,string"`
	Hero       uint64              `json:"hero,omitempty,string"`
	Slot       int                 `json:"slot,omitempty"`
	Subroutine int                 `json:"subroutine,omitempty"`
	Conditions []preparedCondition `json:"conditions,omitempty"`
	Actions    []preparedAction    `json:"actions,omitempty"`
}

type preparedCondition struct {
	Left  *preparedValue `json:"left"`
	Op    uint64         `json:"op,string"`
	Right *preparedValue `json:"right"`
}

type preparedAction struct {
	Index int              `json:"index"`
	Key   uint64           `json:"key,string"`
	Args  []*preparedValue `json:"args,omitempty"`
	Flow  preparedFlow     `json:"flow,omitzero"`
}

type preparedFlow struct {
	Kind    int  `json:"kind,omitempty"`
	Abort   bool `json:"abort,omitempty"`
	Restart bool `json:"restart,omitempty"`

	Cond       *preparedValue `json:"cond,omitempty"`
	Count      *preparedValue `json:"count,omitempty"`
	Variable   *preparedValue `json:"variable,omitempty"`
	Value      *preparedValue `json:"value,omitempty"`
	At         *preparedValue `json:"at,omitempty"`
	Operation  uint64         `json:"operation,omitempty,string"`
	Start      *preparedValue `json:"start,omitempty"`
	Stop       *preparedValue `json:"stop,omitempty"`
	Step       *preparedValue `json:"step,omitempty"`
	Subroutine int            `json:"subroutine,omitempty"`
}

type preparedValue struct {
	Kind    uint8            `json:"kind"`
	Data    uint64           `json:"data,omitempty,string"`
	Text    string           `json:"text,omitempty"`
	Args    []*preparedValue `json:"args,omitempty"`
	MinArgs int              `json:"minArgs,omitempty"`
}

const (
	preparedNull uint8 = iota
	preparedNumber
	preparedString
	preparedAsset
	preparedBool
	preparedEntity
	preparedGlobalVar
	preparedPlayerVar
	preparedCall
	preparedLazyCall
	preparedOnce
	preparedEventPlayer
	preparedLocalPlayer
)

// PrepareText compiles a text import while its locale is available and retains its separate display tree.
func PrepareText(cat *Catalogue, store *graph.Store, names *Names, vn *expr.Names, text string) (*NativeScript, error) {
	if len(text) > MaxTextBytes {
		return nil, fmt.Errorf("workshop: the text export exceeds its size limit")
	}
	if cat == nil || store == nil || names == nil {
		return nil, fmt.Errorf("workshop: text import needs catalogue names")
	}
	s, err := names.ParseText(text)
	if err != nil {
		return nil, fmt.Errorf("workshop: parse: %w", err)
	}
	s.locale = names.pickLocale(cat, store, s)
	return prepareParsed(cat, store, names, vn, s)
}

// prepareParsed prepares a parsed text once; a variable so a test can count the prepares of one import.
var prepareParsed = prepareParsedText

func prepareParsedText(cat *Catalogue, store *graph.Store, names *Names, vn *expr.Names, s *Script) (*NativeScript, error) {
	if err := names.resolveTextNames(cat, store, s, true); err != nil {
		return nil, err
	}
	x, cov, err := Compile(cat, store, names, vn, s)
	if err != nil {
		return nil, err
	}
	p := &PreparedProgram{Version: preparedVersion, Rules: make([]preparedRule, 0, len(x.Rules)),
		MemberLabels: map[uint64]string{}, Skipped: cov.NotBound}
	tree := &Tree{Version: 4}
	for _, r := range s.Rules {
		row, err := treeRuleFromText(names, r)
		if err != nil {
			if !r.Disabled {
				p.Skipped[r.Name] = err.Error()
			}
			continue
		}
		tree.Rules = append(tree.Rules, row)
	}
	for _, name := range s.Extensions {
		switch id, ok := names.Extensions[name]; {
		case !ok || len(tree.Extensions) == maxExtensions:
			p.Skipped[name] = "an extension this server does not know"
		case !slices.Contains(tree.Extensions, id):
			tree.Extensions = append(tree.Extensions, id)
		}
	}
	for k, v := range s.Workshop {
		if p.Settings == nil {
			p.Settings = map[string]preparedSetting{}
		}
		p.Settings[k] = prepareSetting(v)
	}
	subs := map[string]int{}
	subID := func(name string) int {
		if name == "" {
			return 0
		}
		if id := subs[name]; id != 0 {
			return id
		}
		id := len(subs) + 1
		subs[name] = id
		return id
	}
	for _, rule := range x.Rules {
		encoded, err := prepareRule(x, rule, subID, p.MemberLabels)
		if err != nil {
			p.Skipped[rule.Name] = err.Error()
			continue
		}
		p.Rules = append(p.Rules, encoded)
	}
	return &NativeScript{Tree: tree, Prepared: p, GlobalVars: s.GlobalVars, PlayerVars: s.PlayerVars, Subroutines: s.Subroutines}, nil
}

func prepareRule(x *Executor, r Rule, subID func(string) int, labels map[uint64]string) (preparedRule, error) {
	out := preparedRule{Name: r.Name, Event: r.Event, EventKey: x.Cat.Events[r.Event].Name, Team: r.Team, Hero: r.Hero, Slot: r.Slot, Subroutine: subID(r.Sub)}
	for i, c := range r.Conditions {
		left, err := prepareValue(c.Left, 0, labels)
		if err != nil {
			return preparedRule{}, fmt.Errorf("condition %d left: %w", i+1, err)
		}
		right, err := prepareValue(c.Right, 0, labels)
		if err != nil {
			return preparedRule{}, fmt.Errorf("condition %d right: %w", i+1, err)
		}
		out.Conditions = append(out.Conditions, preparedCondition{Left: left, Op: c.Op, Right: right})
	}
	for i, c := range r.Actions {
		spec := x.Cat.Actions[c.Action]
		if c.Flow.Kind == FlowNone && x.Graph.Graph(spec.Graph) == nil {
			return preparedRule{}, fmt.Errorf("action %d graph %04X missing", i+1, spec.Graph)
		}
		a := preparedAction{Index: c.Action, Key: spec.Name}
		for j, v := range c.Args {
			arg, err := prepareValue(v, 0, labels)
			if err != nil {
				return preparedRule{}, fmt.Errorf("action %d argument %d: %w", i+1, j+1, err)
			}
			a.Args = append(a.Args, arg)
		}
		f := c.Flow
		a.Flow = preparedFlow{Kind: f.Kind, Abort: f.Abort, Restart: f.Restart, Operation: semanticID(f.Op), Subroutine: subID(f.Sub)}
		values := [...]Value{f.Cond, f.Count, f.Value, f.At, f.Start, f.Stop, f.Step}
		for j, target := range a.Flow.operands() {
			var err error
			*target, err = prepareValue(values[j], 0, labels)
			if err != nil {
				return preparedRule{}, fmt.Errorf("action %d flow: %w", i+1, err)
			}
		}
		if f.Kind == FlowSetVar || f.Kind == FlowFor {
			var err error
			a.Flow.Variable, err = prepareValue(f.Var, 0, labels)
			if err != nil {
				return preparedRule{}, fmt.Errorf("action %d flow variable: %w", i+1, err)
			}
		}
		out.Actions = append(out.Actions, a)
	}
	return out, nil
}

func (f *preparedFlow) operands() [7]**preparedValue {
	return [7]**preparedValue{&f.Cond, &f.Count, &f.Value, &f.At, &f.Start, &f.Stop, &f.Step}
}

func semanticID(name string) uint64 {
	if name == "" {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	return h.Sum64()
}

var semanticValues = sync.OnceValue(func() map[uint64]string {
	out := map[uint64]string{}
	insert := func(name string) {
		id := semanticID(name)
		if old := out[id]; old != "" && old != name {
			panic("workshop: prepared evaluator ID collision")
		}
		out[id] = name
	}
	for name := range builtins {
		insert(name)
	}
	for name := range lazyBuiltins {
		insert(name)
	}
	return out
})

func prepareValue(v Value, depth int, labels map[uint64]string) (*preparedValue, error) {
	if v == nil {
		return nil, nil
	}
	if depth >= maxExprDepth {
		return nil, fmt.Errorf("value exceeds nesting limit")
	}
	p := &preparedValue{}
	var args []Value
	switch x := v.(type) {
	case Literal:
		switch value := x.V.(type) {
		case nil:
			p.Kind = preparedNull
		case float64:
			p.Kind, p.Data = preparedNumber, math.Float64bits(value)
		case string:
			p.Kind, p.Text = preparedString, value
		case expr.Asset:
			p.Kind, p.Data = preparedAsset, value.GUID
			if x.authored != "" && labels[value.GUID] == "" {
				labels[value.GUID] = x.authored
			}
		case bool:
			p.Kind = preparedBool
			if value {
				p.Data = 1
			}
		case expr.Entity:
			p.Kind, p.Data = preparedEntity, uint64(value.ID)
		default:
			return nil, fmt.Errorf("unsupported literal %T", value)
		}
	case VarRead:
		if x.Index < 0 || x.Index >= 128 {
			return nil, fmt.Errorf("invalid variable slot %d", x.Index)
		}
		p.Kind, p.Data = preparedGlobalVar, uint64(x.Index)
		if !x.Global {
			p.Kind, args = preparedPlayerVar, []Value{x.Of}
		}
	case call:
		if builtins[x.op] == nil {
			return nil, fmt.Errorf("unidentified value evaluator")
		}
		p.Kind, p.Data, p.MinArgs, args = preparedCall, semanticID(x.op), x.minArgs, x.args
	case lazyCall:
		if lazyBuiltins[x.op] == nil {
			return nil, fmt.Errorf("unidentified lazy value evaluator")
		}
		p.Kind, p.Data, args = preparedLazyCall, semanticID(x.op), x.args
	case evalOnce:
		p.Kind, args = preparedOnce, []Value{x.arg}
	case localPlayer:
		p.Kind = preparedLocalPlayer
	case EventPlayer:
		p.Kind = preparedEventPlayer
	default:
		return nil, fmt.Errorf("unsupported value %T", v)
	}
	for _, v := range args {
		a, err := prepareValue(v, depth+1, labels)
		if err != nil {
			return nil, err
		}
		p.Args = append(p.Args, a)
	}
	return p, nil
}

func compilePrepared(cat *Catalogue, store *graph.Store, names *Names, vn *expr.Names, script *NativeScript) (*Executor, *Names, *Coverage, error) {
	p := script.Prepared
	if p.Version != preparedVersion {
		return nil, nil, nil, fmt.Errorf("workshop: unsupported prepared program version %d", p.Version)
	}
	ops, err := compileOperators(cat, store, vn)
	if err != nil {
		return nil, nil, nil, err
	}
	rules := make([]Rule, 0, len(p.Rules))
	cov := &Coverage{NotBound: p.Skipped}
	for i, r := range p.Rules {
		bound, err := r.decode(cat, store, names.Actions["End"], ops)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("workshop: prepared rule %d %q: %w", i+1, r.Name, err)
		}
		rules = append(rules, bound)
		cov.Bound = append(cov.Bound, r.Name)
	}
	x, err := compiledExecutor(cat, store, names, rules, ops)
	if err != nil {
		return nil, nil, nil, err
	}
	x.preparedSettings = p.Settings
	x.memberLabels = p.MemberLabels
	return x, names, cov, nil
}

func (p preparedRule) decode(cat *Catalogue, store *graph.Store, end int, ops map[string]uint64) (Rule, error) {
	if p.Event < 0 || p.Event >= len(cat.Events) || cat.Events[p.Event].Name != p.EventKey {
		return Rule{}, fmt.Errorf("event %d does not match the catalogue", p.Event)
	}
	r := Rule{Name: p.Name, Event: p.Event, Team: p.Team, Hero: p.Hero, Slot: p.Slot, Sub: subName(p.Subroutine)}
	for i, c := range p.Conditions {
		known := false
		for _, raw := range ops {
			known = known || raw == c.Op
		}
		if !known {
			return Rule{}, fmt.Errorf("condition %d operator %016X does not match the catalogue", i+1, c.Op)
		}
		left, err := c.Left.decode(0)
		if err != nil {
			return Rule{}, fmt.Errorf("condition %d left: %w", i+1, err)
		}
		right, err := c.Right.decode(0)
		if err != nil {
			return Rule{}, fmt.Errorf("condition %d right: %w", i+1, err)
		}
		r.Conditions = append(r.Conditions, Condition{Left: left, Op: c.Op, Right: right})
	}
	for i, a := range p.Actions {
		if a.Index < 0 || a.Index >= len(cat.Actions) || a.Key != cat.Actions[a.Index].Name {
			return Rule{}, fmt.Errorf("action %d index %d does not match the catalogue", i+1, a.Index)
		}
		if a.Flow.Kind == FlowNone && store.Graph(cat.Actions[a.Index].Graph) == nil {
			return Rule{}, fmt.Errorf("action %d graph %04X missing", i+1, cat.Actions[a.Index].Graph)
		}
		c := Call{Action: a.Index}
		for j, arg := range a.Args {
			v, err := arg.decode(0)
			if err != nil {
				return Rule{}, fmt.Errorf("action %d argument %d: %w", i+1, j+1, err)
			}
			c.Args = append(c.Args, v)
		}
		var err error
		c.Flow, err = a.Flow.decode()
		if err != nil {
			return Rule{}, fmt.Errorf("action %d flow: %w", i+1, err)
		}
		r.Actions = append(r.Actions, c)
	}
	var err error
	r.Actions, err = link(r.Actions, end)
	return r, err
}

func (p preparedFlow) decode() (Flow, error) {
	f := Flow{Kind: p.Kind, Abort: p.Abort, Restart: p.Restart, Sub: subName(p.Subroutine)}
	if f.Kind < FlowNone || f.Kind > FlowSetVar {
		return Flow{}, fmt.Errorf("unknown flow kind %d", f.Kind)
	}
	fields := [...]*Value{&f.Cond, &f.Count, &f.Value, &f.At, &f.Start, &f.Stop, &f.Step}
	for i, encoded := range p.operands() {
		if *encoded != nil {
			var err error
			*fields[i], err = (*encoded).decode(0)
			if err != nil {
				return Flow{}, err
			}
		}
	}
	if f.Kind == FlowFor || f.Kind == FlowSetVar {
		v, err := p.Variable.decode(0)
		if err != nil {
			return Flow{}, err
		}
		var ok bool
		if f.Var, ok = v.(VarRead); !ok {
			return Flow{}, fmt.Errorf("invalid flow variable")
		}
	}
	if p.Operation != 0 {
		for name := range modifyKnown {
			if semanticID(name) == p.Operation {
				f.Op = name
				break
			}
		}
		if f.Op == "" {
			return Flow{}, fmt.Errorf("unknown modify operation %016X", p.Operation)
		}
	}
	switch f.Kind {
	case FlowIf, FlowElseIf, FlowWhile, FlowSkipIf, FlowWaitUntil:
		if f.Cond == nil {
			return Flow{}, fmt.Errorf("missing condition")
		}
	}
	switch f.Kind {
	case FlowSkip, FlowSkipIf, FlowWaitUntil:
		if f.Count == nil {
			return Flow{}, fmt.Errorf("missing count or timeout")
		}
	case FlowFor:
		if f.Start == nil || f.Stop == nil || f.Step == nil {
			return Flow{}, fmt.Errorf("missing loop bounds")
		}
	case FlowSetVar:
		if f.Value == nil {
			return Flow{}, fmt.Errorf("missing assigned value")
		}
	}
	return f, nil
}

func (p *preparedValue) decode(depth int) (Value, error) {
	if p == nil {
		return nil, fmt.Errorf("value missing")
	}
	if depth >= maxExprDepth {
		return nil, fmt.Errorf("value exceeds nesting limit")
	}
	var args []Value
	for _, child := range p.Args {
		v, err := child.decode(depth + 1)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	switch p.Kind {
	case preparedNull:
		return Literal{}, nil
	case preparedNumber:
		return Literal{V: math.Float64frombits(p.Data)}, nil
	case preparedString:
		return Literal{V: p.Text}, nil
	case preparedAsset:
		return Literal{V: expr.Asset{GUID: p.Data}}, nil
	case preparedBool:
		if p.Data <= 1 {
			return Literal{V: p.Data == 1}, nil
		}
	case preparedEntity:
		if p.Data <= math.MaxUint32 {
			return Literal{V: expr.Entity{ID: uint32(p.Data)}}, nil
		}
	case preparedGlobalVar:
		if p.Data < 128 {
			return VarRead{Global: true, Index: int(p.Data)}, nil
		}
	case preparedPlayerVar:
		if p.Data < 128 && len(args) == 1 {
			return VarRead{Of: args[0], Index: int(p.Data)}, nil
		}
	case preparedCall:
		name := semanticValues()[p.Data]
		if f := builtins[name]; f != nil && p.MinArgs >= 0 && p.MinArgs <= 64 {
			return call{f: f, args: args, minArgs: max(6, p.MinArgs), op: name}, nil
		}
	case preparedLazyCall:
		name := semanticValues()[p.Data]
		if f := lazyBuiltins[name]; f != nil && (name == "Array" || len(args) >= 3) {
			return lazyCall{f: f, args: args, op: name}, nil
		}
	case preparedOnce:
		if len(args) == 1 {
			return evalOnce{args[0]}, nil
		}
	case preparedEventPlayer:
		return EventPlayer{}, nil
	case preparedLocalPlayer:
		return localPlayer{}, nil
	}
	return nil, fmt.Errorf("invalid value kind %d data %016X", p.Kind, p.Data)
}

func subName(id int) string {
	if id == 0 {
		return ""
	}
	return strconv.Itoa(id)
}

type preparedSetting struct {
	Choice string  `json:"choice,omitempty"`
	Number *uint64 `json:"number,omitempty,string"`
	Toggle bool    `json:"toggle,omitempty"`
}

func prepareSetting(text string) preparedSetting {
	p := preparedSetting{Choice: text, Toggle: strings.EqualFold(text, "On") || strings.EqualFold(text, "True")}
	if number, err := strconv.ParseFloat(text, 64); err == nil {
		bits := math.Float64bits(number)
		p.Number = &bits
	}
	return p
}

func (p preparedSetting) eval(ev Event, kind string, args []expr.Value) expr.Value {
	switch kind {
	case "toggle":
		return p.Toggle
	case "combo":
		choices := arrayOf(args[3])
		if i := slices.IndexFunc(choices, func(v expr.Value) bool { return textOfIn(Event{X: ev.X}, v) == p.Choice }); i >= 0 {
			return float64(i)
		}
	}
	if p.Number != nil {
		f := math.Float64frombits(*p.Number)
		switch kind {
		case "integer":
			return float64(int(f))
		case "combo":
			return f
		}
		return expr.F32(f)
	}
	return args[2]
}
