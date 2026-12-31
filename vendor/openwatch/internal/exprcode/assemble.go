// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Expression assembly emits explicit table slots and leaves runtime value
// evaluation and coercions to the expression interpreter.

package exprcode

import (
	"fmt"
	"slices"
)

// These are authoring-resource limits, not native-format validity claims.
const (
	maxDepth     = 128
	maxVisits    = 4096
	maxCodeBytes = 8192
	byteValues   = 256
)

// Assemble validates the whole input before returning a detached candidate.
func Assemble(in Input) (Program, error) {
	if err := validateInput(in); err != nil {
		return Program{}, err
	}
	b := builder{tables: in.Tables, active: make(map[*Node]bool)}
	size, err := b.measure(in.Root, 1)
	if err != nil {
		return Program{}, err
	}
	code := emit(make([]byte, 0, size+1), in.Root)
	code = append(code, 0)
	return Program{
		Code: code, CallerScope: in.CallerScope,
		Tables: Tables{
			FloatBits: slices.Clone(in.Tables.FloatBits),
			Dynamics:  slices.Clone(in.Tables.Dynamics),
			Configs:   slices.Clone(in.Tables.Configs),
		},
	}, nil
}

func validateInput(in Input) error {
	if in.Mode == ReferenceMode {
		return fmt.Errorf("reference mode authoring contract is unsupported")
	}
	if in.Mode != ValueMode {
		return fmt.Errorf("unsupported evaluation mode %d", in.Mode)
	}
	if len(in.CallerScope) == 0 || len(in.CallerScope) > byteValues {
		return fmt.Errorf("caller scope length %d is outside 1..%d", len(in.CallerScope), byteValues)
	}
	if in.InstanceCount < 0 {
		return fmt.Errorf("instance count %d is negative", in.InstanceCount)
	}
	if len(in.Tables.FloatBits) > byteValues {
		return fmt.Errorf("float table count %d exceeds %d", len(in.Tables.FloatBits), byteValues)
	}
	if len(in.Tables.Dynamics) > byteValues {
		return fmt.Errorf("dynamic table count %d exceeds %d", len(in.Tables.Dynamics), byteValues)
	}
	if len(in.Tables.Configs) > byteValues {
		return fmt.Errorf("config table count %d exceeds %d", len(in.Tables.Configs), byteValues)
	}
	for i, ref := range in.Tables.Dynamics {
		if ref < 0 || ref >= in.InstanceCount {
			return fmt.Errorf("dynamic reference %d at table index %d is outside instance count %d", ref, i, in.InstanceCount)
		}
	}
	for i, ref := range in.Tables.Configs {
		if ref < -1 || ref >= in.InstanceCount {
			return fmt.Errorf("config reference %d at table index %d is outside instance count %d", ref, i, in.InstanceCount)
		}
	}
	return nil
}

type builder struct {
	tables Tables
	active map[*Node]bool
	visits int
}

// measure visits every occurrence, including reused pointers. The active set
// detects cycles; it never caches a read or its resulting bytecode.
func (b *builder) measure(n *Node, depth int) (int, error) {
	if n == nil {
		return 0, fmt.Errorf("nil node at depth %d", depth)
	}
	if depth > maxDepth {
		return 0, fmt.Errorf("expression depth exceeds %d", maxDepth)
	}
	if b.visits == maxVisits {
		return 0, fmt.Errorf("expression work exceeds %d visits", maxVisits)
	}
	b.visits++
	if b.active[n] {
		return 0, fmt.Errorf("expression cycle at depth %d", depth)
	}
	size, err := b.shape(n)
	if err != nil {
		return 0, err
	}
	b.active[n] = true
	defer delete(b.active, n)
	var sizes [3]int
	for i, arg := range n.Args {
		sizes[i], err = b.measure(arg, depth+1)
		if err != nil {
			return 0, err
		}
		if sizes[i] > maxCodeBytes-1-size {
			return 0, fmt.Errorf("expression code exceeds %d bytes including halt", maxCodeBytes)
		}
		size += sizes[i]
	}
	if (n.Op == And || n.Op == Or) && sizes[1]+2 >= byteValues {
		return 0, fmt.Errorf("branch offset %d exceeds 255 for operation %d", sizes[1]+2, n.Op)
	}
	if n.Op == If {
		if sizes[1]+4 >= byteValues {
			return 0, fmt.Errorf("branch offset %d exceeds 255 for false arm", sizes[1]+4)
		}
		if sizes[2]+2 >= byteValues {
			return 0, fmt.Errorf("branch offset %d exceeds 255 for join", sizes[2]+2)
		}
	}
	return size, nil
}

func (b *builder) shape(n *Node) (int, error) {
	arity, size := 0, 1
	switch n.Op {
	case Float, Dynamic7, Dynamic8, Dynamic9, Dynamic10, Dynamic13, Config:
		size = 2
	case Negate, Not:
		arity = 1
	case Index, Add, Subtract, Multiply, Divide, Modulo, Power, LessEqual, Less, GreaterEqual, Greater, Equal, NotEqual:
		arity = 2
	case And, Or:
		arity, size = 2, 2
	case If:
		arity, size = 3, 4
	case 72:
		return 0, fmt.Errorf("opcode72 authoring contract is unsupported")
	default:
		return 0, fmt.Errorf("unsupported operation %d", n.Op)
	}
	if len(n.Args) != arity {
		return 0, fmt.Errorf("operation %d arity %d, want %d", n.Op, len(n.Args), arity)
	}
	if n.Op == Dynamic10 {
		if n.Depth < 0 || n.Depth >= byteValues {
			return 0, fmt.Errorf("ancestor depth %d is outside 0..255", n.Depth)
		}
		size = 3
	}
	if n.Op != Dynamic10 && n.Depth != 0 {
		return 0, fmt.Errorf("unexpected depth %d for operation %d", n.Depth, n.Op)
	}
	if arity == 0 {
		if err := b.tableIndex(n); err != nil {
			return 0, err
		}
		return size, nil
	}
	if n.Index != 0 {
		return 0, fmt.Errorf("unexpected index %d for operation %d", n.Index, n.Op)
	}
	return size, nil
}

func (b *builder) tableIndex(n *Node) error {
	if n.Index < 0 || n.Index >= byteValues {
		return fmt.Errorf("table index %d is outside 0..255 for operation %d", n.Index, n.Op)
	}
	count, name := len(b.tables.Dynamics), "dynamic"
	if n.Op == Float {
		count, name = len(b.tables.FloatBits), "float"
	}
	if n.Op == Config {
		count, name = len(b.tables.Configs), "config"
	}
	if n.Index >= count {
		return fmt.Errorf("%s table index %d is outside count %d", name, n.Index, count)
	}
	return nil
}

// emit uses the validated shape and exact capacity, encoding unsigned
// opcode-relative branches, including retained values for opcodes 2 and 3.
func emit(code []byte, n *Node) []byte {
	if n.Op == Dynamic10 {
		return append(code, byte(n.Op), byte(n.Depth), byte(n.Index))
	}
	if len(n.Args) == 0 {
		return append(code, byte(n.Op), byte(n.Index))
	}
	if n.Op == If {
		code = emit(code, n.Args[0])
		branch := len(code)
		code = emit(append(code, 4, 0), n.Args[1])
		jump := len(code)
		code = append(code, 1, 0)
		code[branch+1] = byte(len(code) - branch)
		code = emit(code, n.Args[2])
		code[jump+1] = byte(len(code) - jump)
		return code
	}
	if n.Op == And || n.Op == Or {
		code = emit(code, n.Args[0])
		branch := len(code)
		code = emit(append(code, byte(n.Op), 0), n.Args[1])
		code[branch+1] = byte(len(code) - branch)
		return code
	}
	for _, arg := range n.Args {
		code = emit(code, arg)
	}
	return append(code, byte(n.Op))
}
