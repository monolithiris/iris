// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package exprcode

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type path struct {
	pc        int
	stack     []string
	reads     []string
	decisions string
}

// paths checks the emitted bytes independently of the AST and assembler helpers.
// It enumerates symbolic predicates without evaluating numbers or VM coercions.
func paths(t *testing.T, code []byte) map[string]string {
	t.Helper()
	starts := map[int]bool{}
	for pc := 0; pc < len(code); {
		starts[pc] = true
		size := 1
		switch code[pc] {
		case 1, 2, 3, 4, 6, 7, 8, 9, 13, 14:
			size = 2
		case 10:
			size = 3
		}
		if size > len(code)-pc {
			t.Fatalf("truncated instruction at %d in %x", pc, code)
		}
		pc += size
	}
	work := []path{{}}
	reached := map[int]bool{}
	results := map[string]string{}
	visits := 0
	for len(work) > 0 {
		p := work[len(work)-1]
		work = work[:len(work)-1]
		if !starts[p.pc] {
			t.Fatalf("branch target %d is not an instruction start in %x", p.pc, code)
		}
		visits++
		if visits > 4096 || len(work) > 32 {
			t.Fatal("symbolic path budget exceeded")
		}
		reached[p.pc] = true
		op := code[p.pc]
		switch op {
		case 0:
			if len(p.stack) != 1 || p.pc != len(code)-1 {
				t.Fatalf("halt at %d with stack %v, want final halt with one value", p.pc, p.stack)
			}
			if _, ok := results[p.decisions]; ok {
				t.Fatalf("duplicate decision path %q", p.decisions)
			}
			results[p.decisions] = p.stack[0] + "; reads " + strings.Join(p.reads, " ")
			continue
		case 1:
			p.pc += int(code[p.pc+1])
		case 2, 3, 4:
			if len(p.stack) == 0 {
				t.Fatalf("condition underflow at %d", p.pc)
			}
			jump := p
			jump.stack = slices.Clone(p.stack)
			jump.reads = slices.Clone(p.reads)
			jump.pc += int(code[p.pc+1])
			p.pc += 2
			p.stack = slices.Clone(p.stack[:len(p.stack)-1])
			if op == 4 {
				jump.stack = jump.stack[:len(jump.stack)-1]
			}
			fallChoice, jumpChoice := "T", "F"
			if op == 3 {
				fallChoice, jumpChoice = "F", "T"
			}
			p.decisions += fallChoice
			jump.decisions += jumpChoice
			work = append(work, jump)
		case 6, 7, 8, 9, 10, 13, 14:
			value := fmt.Sprintf("op%d[%d]", op, code[p.pc+1])
			p.pc += 2
			if op == 10 {
				value = fmt.Sprintf("op10[%d,%d]", code[p.pc-1], code[p.pc])
				p.pc++
			}
			p.stack = append(p.stack, value)
			p.reads = append(p.reads, value)
		case 29, 30:
			if len(p.stack) == 0 {
				t.Fatalf("unary underflow at %d", p.pc)
			}
			last := len(p.stack) - 1
			p.stack[last] = fmt.Sprintf("op%d(%s)", op, p.stack[last])
			p.pc++
		case 17, 23, 24, 25, 26, 27, 28, 33, 34, 35, 36, 37, 38:
			if len(p.stack) < 2 {
				t.Fatalf("binary underflow at %d", p.pc)
			}
			last := len(p.stack) - 1
			value := fmt.Sprintf("op%d(%s,%s)", op, p.stack[last-1], p.stack[last])
			p.stack = append(p.stack[:last-1], value)
			p.pc++
		default:
			t.Fatalf("unexpected opcode %d at %d", op, p.pc)
		}
		work = append(work, p)
	}
	if len(reached) != len(starts) {
		t.Fatalf("got %d reachable instructions, want all %d emitted instructions", len(reached), len(starts))
	}
	return results
}

func TestAssembleKeepsEveryStackPathAndReadOrder(t *testing.T) {
	cases := []struct {
		name string
		root *Node
		want map[string]string
	}{
		{"and retains value", tree(And, leaf(Dynamic8, 0), leaf(Config, 0)), map[string]string{
			"T": "op14[0]; reads op8[0] op14[0]", "F": "op8[0]; reads op8[0]",
		}},
		{"or retains value", tree(Or, leaf(Dynamic8, 0), leaf(Config, 0)), map[string]string{
			"T": "op8[0]; reads op8[0]", "F": "op14[0]; reads op8[0] op14[0]",
		}},
		{"prefix survives conditional", tree(Subtract, leaf(Dynamic8, 2), tree(If, leaf(Dynamic8, 0), leaf(Config, 0), leaf(Config, 1))), map[string]string{
			"T": "op24(op8[2],op14[0]); reads op8[2] op8[0] op14[0]",
			"F": "op24(op8[2],op14[1]); reads op8[2] op8[0] op14[1]",
		}},
		{"both arms equal", tree(If, leaf(Config, 2), leaf(Config, 0), leaf(Config, 0)), map[string]string{
			"T": "op14[0]; reads op14[2] op14[0]", "F": "op14[0]; reads op14[2] op14[0]",
		}},
		{"nested lazy reads", tree(Add, tree(And, leaf(Dynamic8, 0), leaf(Dynamic8, 1)), tree(Or, leaf(Config, 0), leaf(Config, 1))), map[string]string{
			"TT": "op23(op8[1],op14[0]); reads op8[0] op8[1] op14[0]",
			"TF": "op23(op8[1],op14[1]); reads op8[0] op8[1] op14[0] op14[1]",
			"FT": "op23(op8[0],op14[0]); reads op8[0] op14[0]",
			"FF": "op23(op8[0],op14[1]); reads op8[0] op14[0] op14[1]",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := input(c.root)
			before, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			program, err := Assemble(in)
			if err != nil {
				t.Fatal(err)
			}
			if got := paths(t, program.Code); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got paths %v, want %v", got, c.want)
			}
			after, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatal("successful input changes")
			}
		})
	}
}
