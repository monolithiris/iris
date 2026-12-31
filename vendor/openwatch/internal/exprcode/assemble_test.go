// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package exprcode

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func leaf(op Op, index int) *Node { return &Node{Op: op, Index: index} }

func tree(op Op, args ...*Node) *Node { return &Node{Op: op, Args: args} }

func input(root *Node) Input {
	return Input{
		Root: root, CallerScope: "caller-store-a", Mode: ValueMode, InstanceCount: 1000,
		Tables: Tables{
			FloatBits: []uint32{0x3f99999a, 0x3e4ccccd},
			Dynamics:  []int{21, 22, 23}, Configs: []int{31, -1, 33},
		},
	}
}

// Literal vectors catch swapped operands, implicit table interning, wrong scope
// opcodes, branch offsets relative to the following instruction, and folding.
func TestAssembleMatchesHandwrittenByteVectors(t *testing.T) {
	cases := []struct {
		name string
		root *Node
		want string
	}{
		{"float slot", leaf(Float, 1), "060100"},
		{"config slot", leaf(Config, 2), "0e0200"},
		{"null config", leaf(Config, 1), "0e0100"},
		{"dynamic7", leaf(Dynamic7, 1), "070100"},
		{"dynamic8", leaf(Dynamic8, 1), "080100"},
		{"dynamic9", leaf(Dynamic9, 1), "090100"},
		{"dynamic10", &Node{Op: Dynamic10, Index: 1, Depth: 7}, "0a070100"},
		{"dynamic13", leaf(Dynamic13, 1), "0d0100"},
		{"index order", tree(Index, leaf(Config, 0), leaf(Dynamic8, 1)), "0e0008011100"},
		{"add", tree(Add, leaf(Float, 1), leaf(Float, 0)), "060106001700"},
		{"subtract", tree(Subtract, leaf(Float, 1), leaf(Float, 0)), "060106001800"},
		{"multiply", tree(Multiply, leaf(Float, 1), leaf(Float, 0)), "060106001900"},
		{"divide", tree(Divide, leaf(Float, 1), leaf(Float, 0)), "060106001a00"},
		{"modulo", tree(Modulo, leaf(Float, 1), leaf(Float, 0)), "060106001b00"},
		{"power", tree(Power, leaf(Float, 1), leaf(Float, 0)), "060106001c00"},
		{"negate", tree(Negate, leaf(Float, 1)), "06011d00"},
		{"not", tree(Not, leaf(Config, 0)), "0e001e00"},
		{"less equal", tree(LessEqual, leaf(Float, 1), leaf(Float, 0)), "060106002100"},
		{"less", tree(Less, leaf(Float, 1), leaf(Float, 0)), "060106002200"},
		{"greater equal", tree(GreaterEqual, leaf(Float, 1), leaf(Float, 0)), "060106002300"},
		{"greater", tree(Greater, leaf(Float, 1), leaf(Float, 0)), "060106002400"},
		{"equal", tree(Equal, leaf(Float, 1), leaf(Float, 0)), "060106002500"},
		{"not equal", tree(NotEqual, leaf(Float, 1), leaf(Float, 0)), "060106002600"},
		{"and", tree(And, leaf(Dynamic8, 0), leaf(Config, 0)), "080002040e0000"},
		{"or", tree(Or, leaf(Dynamic8, 0), leaf(Config, 0)), "080003040e0000"},
		{"if", tree(If, leaf(Dynamic8, 0), leaf(Config, 0), leaf(Config, 1)), "080004060e0001040e0100"},
		{"saved input across if", tree(Subtract, leaf(Dynamic8, 2), tree(If, leaf(Dynamic8, 0), leaf(Config, 0), leaf(Config, 1))), "0802080004060e0001040e011800"},
		{"same arms keep condition", tree(If, leaf(Config, 2), leaf(Config, 0), leaf(Config, 0)), "0e0204060e0001040e0000"},
		{"constant branch not folded", tree(If, leaf(Float, 0), leaf(Float, 0), leaf(Float, 1)), "0600040606000104060100"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			program, err := Assemble(input(c.root))
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(program.Code); got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
		})
	}
}

// Extracted code is an independent oracle; the ASTs are handwritten rather than
// obtained by the assembler or the readable renderer.
func TestAssembleMatchesExtractedNativePrograms(t *testing.T) {
	data, err := os.ReadFile("testdata/native-programs.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Name, Graph, CodeHex string
		Instance             int
		Tables               Tables
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	roots := map[string]*Node{
		"greater":          tree(Greater, leaf(Config, 0), leaf(Float, 0)),
		"equal":            tree(Equal, leaf(Dynamic8, 0), leaf(Config, 0)),
		"repeated dynamic": tree(Subtract, leaf(Dynamic8, 0), tree(Multiply, leaf(Dynamic8, 0), leaf(Dynamic8, 1))),
		"divide":           tree(Subtract, leaf(Float, 0), tree(Divide, leaf(Dynamic8, 0), leaf(Dynamic8, 1))),
		"modulo":           tree(Equal, tree(Modulo, leaf(Dynamic8, 0), leaf(Float, 0)), leaf(Float, 1)),
		"ancestor":         &Node{Op: Dynamic10, Depth: 1, Index: 0},
		"input index":      tree(Index, leaf(Dynamic8, 0), leaf(Dynamic13, 1)),
		"nested and":       tree(And, tree(NotEqual, leaf(Dynamic8, 0), leaf(Float, 0)), tree(And, tree(NotEqual, leaf(Dynamic8, 1), leaf(Float, 0)), leaf(Dynamic8, 2))),
		"or":               tree(Or, leaf(Dynamic8, 0), leaf(Dynamic8, 1)),
		"not and":          tree(And, tree(Not, leaf(Dynamic8, 0)), tree(Not, leaf(Dynamic8, 1))),
		"null or":          tree(Or, leaf(Config, 0), leaf(Config, 1)),
	}
	if len(vectors) != len(roots) {
		t.Fatalf("got %d vectors, want %d handwritten roots", len(vectors), len(roots))
	}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			root, ok := roots[v.Name]
			if !ok {
				t.Fatalf("unknown vector %q", v.Name)
			}
			in := input(root)
			in.Tables = v.Tables
			program, err := Assemble(in)
			if err != nil {
				t.Fatal(err)
			}
			if got := hex.EncodeToString(program.Code); got != v.CodeHex {
				t.Fatalf("%s/%d: got %s, want %s", v.Graph, v.Instance, got, v.CodeHex)
			}
			if !reflect.DeepEqual(program.Tables, v.Tables) {
				t.Fatalf("got tables %+v, want %+v", program.Tables, v.Tables)
			}
		})
	}
}

// Changing read order or reusing the result of a shared pointer is a semantic
// change: native config/dynamic reads can have stateful behavior.
func TestAssembleRepeatsSharedReadsInOrder(t *testing.T) {
	shared := leaf(Config, 0)
	in := input(tree(Subtract, shared, tree(Add, leaf(Dynamic8, 1), shared)))
	program, err := Assemble(in)
	if err != nil {
		t.Fatal(err)
	}
	want, err := hex.DecodeString("0e0008010e00171800")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(program.Code, want) {
		t.Fatalf("got %x, want %x", program.Code, want)
	}
}

func TestAssemblePreservesRawBitsAndOwnsOutput(t *testing.T) {
	in := input(tree(Add, leaf(Float, 0), leaf(Float, 1)))
	in.Tables.FloatBits = []uint32{0x80000000, 0x7fa12345, 0xffc12345, 0x00000001, 0x7f800000, 0xff800000, 0x3f99999a, 0x3e4ccccd}
	wantBits := append([]uint32(nil), in.Tables.FloatBits...)
	program, err := Assemble(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in.Tables.FloatBits, wantBits) || !reflect.DeepEqual(program.Tables.FloatBits, wantBits) {
		t.Fatalf("got input %x and output %x, want %x", in.Tables.FloatBits, program.Tables.FloatBits, wantBits)
	}
	if program.CallerScope != "caller-store-a" {
		t.Fatalf("got scope %q, want caller-store-a", program.CallerScope)
	}
	program.Tables.FloatBits[0] = 0
	program.Tables.Dynamics[0] = 0
	program.Tables.Configs[0] = 0
	program.Code[0] = 0
	if !reflect.DeepEqual(in.Tables.FloatBits, wantBits) || in.Tables.Dynamics[0] != 21 || in.Tables.Configs[0] != 31 || in.Root.Args[0].Op != Float {
		t.Fatal("output mutation changes input")
	}
	in.Tables.FloatBits[1] = 0
	if program.Tables.FloatBits[1] != 0x7fa12345 {
		t.Fatalf("got output bits %x after input mutation, want 7fa12345", program.Tables.FloatBits[1])
	}
}

func assertRefusal(t *testing.T, in Input, want string) {
	t.Helper()
	before, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	program, err := Assemble(in)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got program %+v and error %v, want refusal containing %q", program, err, want)
	}
	if !reflect.DeepEqual(program, Program{}) {
		t.Fatalf("got partial program %+v, want zero program", program)
	}
	after, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("refused input changes")
	}
}
