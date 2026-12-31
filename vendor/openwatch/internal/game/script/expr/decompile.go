// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"fmt"
	"strings"

	"openwatch/internal/game/script/data"
)

// decompileError is the panic that bails out of a decompile that cannot make sense of its bytecode (an operand
// off the stack or the code). decompile recovers it in this package, so it never escapes; threading an error
// through every stack pop and operand read would bury the opcode logic.
type decompileError struct{}

// textStack is the stack of the decompiler: the text of each value.
type textStack []string

func (s *textStack) pop() string {
	if len(*s) == 0 {
		panic(decompileError{})
	}
	v := (*s)[len(*s)-1]
	*s = (*s)[:len(*s)-1]
	return v
}

func (s textStack) last() string {
	if len(s) == 0 {
		return "?"
	}
	return s[len(s)-1]
}

// popN takes the top n texts in order.
func (s *textStack) popN(n int) []string {
	if n > len(*s) {
		panic(decompileError{})
	}
	items := append([]string(nil), (*s)[len(*s)-n:]...)
	*s = (*s)[:len(*s)-n]
	return items
}

// decompiler turns the bytecode of an expression into text.
type decompiler struct {
	names                     *Names
	code                      []int
	dynamics, floats, configs []any
	depth                     int
}

func (n *Names) decompile(code []int, dynamics, floats, configs []any, depth int) (text string, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(decompileError); !is {
				panic(r)
			}
			text, ok = "", false
		}
	}()
	d := &decompiler{names: n, code: code, dynamics: dynamics, floats: floats, configs: configs, depth: depth}
	text, _, _ = d.run(0, nil, -1)
	return text, true
}

func (d *decompiler) codeAt(i int) int {
	if i < 0 || i >= len(d.code) {
		panic(decompileError{})
	}
	return d.code[i]
}

func (d *decompiler) dynamicAt(i int) any {
	if i < 0 || i >= len(d.dynamics) {
		panic(decompileError{})
	}
	return d.dynamics[i]
}

// run is the text of the code from pc up to an END ("end"), a JUMP ("jump", pc = its target) or stop (-1: none).
func (d *decompiler) run(pc int, st textStack, stop int) (string, int, string) {
	for pc < len(d.code) && pc != stop {
		op := d.code[pc]
		arg := 0
		if pc+1 < len(d.code) {
			arg = d.code[pc+1]
		}
		switch {
		case op == OpEnd:
			return st.last(), pc, "end"
		case op == OpJump:
			return st.last(), pc + arg, "jump"
		case op == OpAnd || op == OpOr:
			d.shortCircuit(op, pc, arg, &st)
			pc += arg
			continue
		case op == OpJumpIfFalse || op == OpJumpIfTrue:
			text, next, how, ended := d.branch(op, pc, arg, &st)
			if ended {
				return text, next, how
			}
			pc = next
			continue
		default:
			d.operation(op, arg, pc, &st)
		}
		pc += 1 + operands(op)
	}
	return st.last(), pc, "stop"
}

// shortCircuit pushes left && right or left || right; the right operand is the code up to the jump target.
func (d *decompiler) shortCircuit(op, pc, arg int, st *textStack) {
	left := st.pop()
	right, _, _ := d.run(pc+2, nil, pc+arg)
	symbol := "||"
	if op == OpAnd {
		symbol = "&&"
	}
	*st = append(*st, fmt.Sprintf("(%s %s %s)", left, symbol, right))
}

// branch is a conditional jump. When a branch ends the expression, so does the other and ended is true: text, next
// and how are then the result of run. Otherwise the conditional is pushed and next is the pc where both meet.
func (d *decompiler) branch(op, pc, arg int, st *textStack) (text string, next int, how string, ended bool) {
	cond := st.pop()
	if op == OpJumpIfTrue {
		cond = "!" + cond
	}
	then, merge, how := d.run(pc+2, nil, -1)
	if how != "jump" { // the true branch ends the expression: so does the false one
		other, end, how := d.run(pc+arg, nil, -1)
		return fmt.Sprintf("(%s ? %s : %s)", cond, then, other), end, how, true
	}
	other, _, _ := d.run(pc+arg, nil, merge)
	*st = append(*st, fmt.Sprintf("(%s ? %s : %s)", cond, then, other))
	return "", merge, "", false
}

// operation pushes the text of one value-making opcode.
func (d *decompiler) operation(op, arg, pc int, st *textStack) {
	if text, ok := d.leaf(op, arg, pc); ok {
		*st = append(*st, text)
		return
	}
	switch {
	case op == OpMember || op == OpMemberAlt:
		key := st.pop()
		obj := st.pop()
		*st = append(*st, obj+"."+key)
	case op == OpIndex:
		idx := st.pop()
		obj := st.pop()
		*st = append(*st, fmt.Sprintf("%s[%s]", obj, idx))
	case op == OpMap || op == OpArray:
		count := arg
		name := "array"
		if op == OpMap {
			count, name = arg*2, "map"
		}
		items := st.popN(count)
		*st = append(*st, fmt.Sprintf("%s(%s)", name, strings.Join(items, ", ")))
	case op == OpDeref || op == OpGlobalDeref:
		name := "deref"
		if op == OpGlobalDeref {
			name = "globalDeref"
		}
		key := st.pop()
		*st = append(*st, fmt.Sprintf("%s(%s)", name, key))
	case binarySymbols[op] != "":
		b, a := st.pop(), st.pop()
		*st = append(*st, fmt.Sprintf("(%s %s %s)", a, binarySymbols[op], b))
	case functionNames[op] != "":
		args := st.popN(arity(op))
		name := functionNames[op]
		if op == OpNeg || op == OpNot {
			*st = append(*st, name+args[0])
		} else {
			*st = append(*st, fmt.Sprintf("%s(%s)", name, strings.Join(args, ", ")))
		}
	default:
		*st = append(*st, fmt.Sprintf("op%d", op))
	}
}

// leaf is the text of an opcode that reads no operand from the stack: a constant, a variable, a parameter or a config
// var.
func (d *decompiler) leaf(op, arg, pc int) (string, bool) {
	switch {
	case op == OpFloat:
		if arg < 0 || arg >= len(d.floats) {
			panic(decompileError{})
		}
		return PyFloat(F32(data.Float(d.floats[arg]))), true
	case op == OpIdentifier:
		return fmt.Sprintf("id(%s)", repr(data.Obj(d.dynamicAt(arg))["m_identifier"])), true
	case op == OpVar || op == OpVarAlt:
		return varText(d.dynamicAt(arg)), true
	case op == OpParentVar:
		second := d.codeAt(pc + 2)
		return fmt.Sprintf("parent%d.%s", arg, varText(d.dynamicAt(second))), true
	case op == OpParam:
		return fmt.Sprintf("param(%s)", repr(data.Obj(d.dynamicAt(arg))["m_identifier"])), true
	case op == OpConfig:
		if arg < 0 || arg >= len(d.configs) {
			panic(decompileError{})
		}
		return d.names.Source(d.configs[arg], d.depth+1), true
	case op == OpParentEntity:
		return fmt.Sprintf("parentEntity%d", arg), true
	}
	return "", false
}
