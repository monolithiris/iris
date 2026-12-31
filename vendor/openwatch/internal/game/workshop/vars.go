// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"math"

	"openwatch/internal/game/script/expr"
)

// VarRead is "X.Var" / "Global.Var" as a value: Workshop variable i is entity variable 0xFF7F + i (opcode 72, docs/WORKSHOP.md
// s1) of the player entity X, or of the settings entity for a global. It reads the store the action graphs write
// (Executor.Vars: Set Global Variable / Set Player Variable write through nodes.EntityVarWriter).
type VarRead struct {
	Of     Value // nil: a global variable
	Global bool
	Index  int
}

func (v VarRead) Eval(ev Event) expr.Value {
	if ev.Vars == nil {
		return nil
	}
	key := int(expr.EntityVarKey(v.Index))
	if v.Global {
		return ev.Vars.EntityVar(ev.Vars.Entity, key)
	}
	e, ok := v.Of.Eval(ev).(expr.Entity)
	if !ok {
		return nil
	}
	val, _ := ev.Vars.PlayerVar(e.ID, key)
	return val
}

// variable binds "X.Var" (read) against the script's declared variables (or a default name, defaultVar).
func (b *Binder) variable(e *Expr) (Value, int, error) {
	if b.script == nil {
		return nil, 0, fmt.Errorf("variable %s: no script", e)
	}
	global := e.Of.Name == "Global" && !e.Of.Call
	i, ok := b.varIndex(&Expr{Name: e.Var}, global)
	if !ok {
		b.missing("variable: " + e.Var)
		return nil, 0, fmt.Errorf("variable %s not declared", e)
	}
	if global {
		return VarRead{Global: true, Index: i}, i, nil
	}
	of, err := b.value(e.Of)
	if err != nil {
		return nil, 0, err
	}
	return VarRead{Of: of, Index: i}, i, nil
}

// varIndex is the index of a variable named by a bare name: a declared one of the store, else a default name (A..Z, AA..DX
// are 0..127, the editor's names for undeclared variables).
func (b *Binder) varIndex(e *Expr, global bool) (int, bool) {
	if e == nil || e.Call || e.Name == "" || b.script == nil {
		return 0, false
	}
	decl := b.script.PlayerVars
	if global {
		decl = b.script.GlobalVars
	}
	for i, n := range decl {
		if n == e.Name {
			return i, true
		}
	}
	if i, ok := defaultVar(e.Name); ok {
		if _, taken := decl[i]; !taken {
			return i, true
		}
	}
	return 0, false
}

// defaultVar is a default variable name's index: A..Z 0..25, then AA..DX 26..127.
func defaultVar(name string) (int, bool) {
	up := func(c byte) bool { return c >= 'A' && c <= 'Z' }
	switch {
	case len(name) == 1 && up(name[0]):
		return int(name[0] - 'A'), true
	case len(name) == 2 && up(name[0]) && up(name[1]):
		if i := 26 + int(name[0]-'A')*26 + int(name[1]-'A'); i < 128 {
			return i, true
		}
	}
	return 0, false
}

// assignment binds "X.Var = v" to the catalogue's Set Player Variable (X, index, v) or "Global.Var = v" to Set Global Variable
// (index, v): the graphs read the variable as a number index (opcode 72 pops it, docs/WORKSHOP.md s1). Other operators
// (+=, -=...) are Modify * Variable: not bound yet.
// modifyOps are the export's compound assignments: "X.V += v" is Modify Player Variable (Modify Global Variable for Global)
// with the operation member of that name (0x162's operation enum: Add, Subtract, Multiply, Divide, Modulo, Raise To Power).
// HYPOTHESIS: the symbol-to-member pairs are the editor's text form, not read from data (the export code is client code).
var modifyOps = map[string]string{"+=": "Add", "-=": "Subtract", "*=": "Multiply", "/=": "Divide", "%=": "Modulo", "^=": "Raise To Power"}

func (b *Binder) assignment(left *Expr, op string, right *Expr) (Call, error) {
	modify, compound := modifyOps[op]
	if op != "=" && !compound {
		return Call{}, fmt.Errorf("assignment %s %s", left, op)
	}
	var at *Expr
	if left.Call && left.Name == "Value In Array" && len(left.Args) == 2 && left.Args[0].Of != nil {
		left, at = left.Args[0], left.Args[1] // X.Var[i] = v
	}
	if left.Of == nil {
		return Call{}, fmt.Errorf("assignment to %s (not a variable)", left)
	}
	read, _, err := b.variable(left)
	if err != nil {
		return Call{}, err
	}
	name := ActionName(Stmt{Left: left, Op: op})
	if at != nil {
		name += " At Index"
	}
	return b.setVar(name, read.(VarRead), at, modify, right)
}

// varActions are the variable actions the executor runs itself (FlowSetVar): Set / Modify Global / Player Variable [At
// Index], by their parameters after the player: whether they take an index and an operation. The graphs (0x1367...) write
// the settings or player entity's variable 0xFF7F + i through STUStatescriptActionCGLogicSetVar, whose server port takes one value (an array
// collapses to its first element) and makes no indexed write of another entity's variable (nodes.writeEntityVar), so the
// executor writes the same store (Globals) itself. HYPOTHESIS: the stock write is the graph's (docs/WORKSHOP.md 3i).
var varActions = map[string]struct{ global, index, modify bool }{
	"Set Global Variable": {true, false, false}, "Set Player Variable": {false, false, false},
	"Set Global Variable At Index": {true, true, false}, "Set Player Variable At Index": {false, true, false},
	"Modify Global Variable": {true, false, true}, "Modify Player Variable": {false, false, true},
	"Modify Global Variable At Index": {true, true, true}, "Modify Player Variable At Index": {false, true, true},
}

// varCall binds the call form of a variable action: Set Global Variable(A, v), Modify Player Variable(P, A, Add, v)...
// false: e is no variable action.
func (b *Binder) varCall(e *Expr) (Call, bool, error) {
	form, ok := varActions[e.Name]
	if !ok {
		return Call{}, false, nil
	}
	args := e.Args
	want := 2
	if !form.global {
		want++
	}
	if form.index {
		want++
	}
	if form.modify {
		want++
	}
	if len(args) != want {
		return Call{}, true, fmt.Errorf("%s: %d arguments, want %d", e.Name, len(args), want)
	}
	r := VarRead{Global: form.global}
	if !form.global {
		of, err := b.value(args[0])
		if err != nil {
			return Call{}, true, err
		}
		r.Of, args = of, args[1:]
	}
	idx, ok := b.varIndex(args[0], form.global)
	if !ok {
		b.missing("variable: " + args[0].Name)
		return Call{}, true, fmt.Errorf("%s: variable %s not declared", e.Name, args[0])
	}
	r.Index, args = idx, args[1:]
	var at *Expr
	if form.index {
		at, args = args[0], args[1:]
	}
	op := ""
	if form.modify {
		op, args = args[0].Name, args[1:]
	}
	c, err := b.setVar(e.Name, r, at, op, args[0])
	return c, true, err
}

// setVar is the executor's variable write: the variable, its element at (nil: the whole), the operation (Modify's member
// name; "": set) and the value.
func (b *Binder) setVar(name string, r VarRead, at *Expr, op string, value *Expr) (Call, error) {
	i, ok := b.Names.Actions[name]
	if !ok {
		b.missing("action: " + name)
		return Call{}, fmt.Errorf("action %q not in the catalogue", name)
	}
	if op != "" && !modifyKnown[op] {
		b.missing("modify operation: " + op)
		return Call{}, fmt.Errorf("%s: operation %q", name, op)
	}
	v, err := b.value(value)
	if err != nil {
		return Call{}, err
	}
	c := Call{Action: i, Flow: Flow{Kind: FlowSetVar, Var: r, Value: v, Op: op}}
	if at != nil {
		if c.Flow.At, err = b.value(at); err != nil {
			return Call{}, err
		}
	}
	return c, nil
}

// modifyKnown are the Modify * Variable operations the executor applies (the members of graph 0x136C's Switch).
var modifyKnown = map[string]bool{"Add": true, "Subtract": true, "Multiply": true, "Divide": true, "Modulo": true,
	"Raise To Power": true, "Min": true, "Max": true, "Append To Array": true, "Remove From Array By Value": true,
	"Remove From Array By Index": true}

// modifyValue applies a Modify operation to the variable's value.
func modifyValue(ev Event, op string, cur, v expr.Value) expr.Value {
	switch op {
	case "":
		return v
	case "Add":
		return arith(ev, '+', cur, v)
	case "Subtract":
		return arith(ev, '-', cur, v)
	case "Multiply":
		return arith(ev, '*', cur, v)
	case "Divide":
		return arith(ev, '/', cur, v)
	case "Modulo":
		return expr.F32(mod(num(cur), num(v)))
	case "Raise To Power":
		if num(cur) <= 0 {
			return 0.0 // "If the Variable is zero or less, the result is zero" (the client's text, 0DE000000000C457)
		}
		return expr.F32(math.Pow(num(cur), num(v)))
	case "Min":
		return math.Min(num(cur), num(v))
	case "Max":
		return math.Max(num(cur), num(v))
	case "Append To Array":
		return appendItems(cur, v)
	case "Remove From Array By Value":
		out := expr.Array{}
		drop := itemsOf(v)
		for _, e := range arrayOf(cur) {
			if !contains(drop, e) {
				out = append(out, e)
			}
		}
		return out
	case "Remove From Array By Index":
		arr, i := arrayOf(cur), int(num(v))
		if i < 0 || i >= len(arr) {
			return arr
		}
		return append(append(expr.Array{}, arr[:i]...), arr[i+1:]...)
	}
	return cur
}
