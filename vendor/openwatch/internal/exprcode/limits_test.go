// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package exprcode

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Each refusal catches a path that could silently truncate an immediate, guess a
// missing operand, accept unsupported semantics, or publish an invalid table.
func TestAssembleRefusesMalformedOrUnprovedInput(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Input)
		want string
	}{
		{"nil root", func(in *Input) { in.Root = nil }, "nil node"},
		{"halt as node", func(in *Input) { in.Root.Op = 0 }, "unsupported operation 0"},
		{"unknown", func(in *Input) { in.Root.Op = 65535 }, "unsupported operation 65535"},
		{"raw jump", func(in *Input) { in.Root.Op = 1 }, "unsupported operation 1"},
		{"raw pop branch", func(in *Input) { in.Root.Op = 4 }, "unsupported operation 4"},
		{"unobserved lookup", func(in *Input) { in.Root.Op = 11 }, "unsupported operation 11"},
		{"opcode72", func(in *Input) { in.Root = tree(72, leaf(Config, 0), leaf(Float, 0)) }, "opcode72 authoring contract"},
		{"nested opcode72", func(in *Input) { in.Root = tree(Add, leaf(Float, 0), tree(72, leaf(Config, 0), leaf(Float, 0))) }, "opcode72 authoring contract"},
		{"leaf children", func(in *Input) { in.Root.Args = []*Node{leaf(Float, 0)} }, "arity"},
		{"unary children", func(in *Input) { in.Root = tree(Not, leaf(Float, 0), leaf(Float, 1)) }, "arity"},
		{"binary child missing", func(in *Input) { in.Root = tree(Add, leaf(Float, 0)) }, "arity"},
		{"nil child", func(in *Input) { in.Root = tree(Add, leaf(Float, 0), nil) }, "nil node"},
		{"if child missing", func(in *Input) { in.Root = tree(If, leaf(Float, 0), leaf(Float, 1)) }, "arity"},
		{"unused index", func(in *Input) { in.Root = tree(Not, leaf(Float, 0)); in.Root.Index = 1 }, "unexpected index"},
		{"unused depth", func(in *Input) { in.Root.Depth = 1 }, "unexpected depth"},
		{"negative float index", func(in *Input) { in.Root.Index = -1 }, "table index -1"},
		{"wide float index", func(in *Input) { in.Root.Index = 256 }, "table index 256"},
		{"missing float", func(in *Input) { in.Root.Index = 2 }, "float table index 2"},
		{"negative dynamic index", func(in *Input) { in.Root = leaf(Dynamic8, -1) }, "table index -1"},
		{"wide dynamic index", func(in *Input) { in.Root = leaf(Dynamic8, 256) }, "table index 256"},
		{"missing dynamic", func(in *Input) { in.Root = leaf(Dynamic8, 3) }, "dynamic table index 3"},
		{"negative config index", func(in *Input) { in.Root = leaf(Config, -1) }, "table index -1"},
		{"wide config index", func(in *Input) { in.Root = leaf(Config, 256) }, "table index 256"},
		{"missing config", func(in *Input) { in.Root = leaf(Config, 3) }, "config table index 3"},
		{"negative depth", func(in *Input) { in.Root = &Node{Op: Dynamic10, Depth: -1} }, "ancestor depth -1"},
		{"wide depth", func(in *Input) { in.Root = &Node{Op: Dynamic10, Depth: 256} }, "ancestor depth 256"},
		{"wide float table", func(in *Input) { in.Tables.FloatBits = make([]uint32, 257) }, "float table count 257"},
		{"wide dynamic table", func(in *Input) { in.Tables.Dynamics = make([]int, 257) }, "dynamic table count 257"},
		{"wide config table", func(in *Input) { in.Tables.Configs = make([]int, 257) }, "config table count 257"},
		{"negative dynamic ref", func(in *Input) { in.Tables.Dynamics[0] = -1 }, "dynamic reference -1"},
		{"outside dynamic ref", func(in *Input) { in.Tables.Dynamics[0] = 1000 }, "dynamic reference 1000"},
		{"negative config ref", func(in *Input) { in.Tables.Configs[0] = -2 }, "config reference -2"},
		{"outside config ref", func(in *Input) { in.Tables.Configs[0] = 1000 }, "config reference 1000"},
		{"negative instance count", func(in *Input) { in.InstanceCount = -1 }, "instance count -1"},
		{"missing scope", func(in *Input) { in.CallerScope = "" }, "caller scope length 0"},
		{"oversized scope", func(in *Input) { in.CallerScope = strings.Repeat("x", 257) }, "caller scope length 257"},
		{"unspecified mode", func(in *Input) { in.Mode = 0 }, "evaluation mode 0"},
		{"unknown mode", func(in *Input) { in.Mode = 255 }, "evaluation mode 255"},
		{"reference mode", func(in *Input) { in.Mode = ReferenceMode }, "reference mode"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := input(leaf(Float, 0))
			c.edit(&in)
			assertRefusal(t, in, c.want)
		})
	}
}

func TestAssembleAcceptsByteWidthEdges(t *testing.T) {
	for _, op := range []Op{Float, Dynamic7, Dynamic8, Dynamic9, Dynamic10, Dynamic13, Config} {
		t.Run(fmt.Sprintf("opcode%d", op), func(t *testing.T) {
			in := input(leaf(op, 255))
			in.Tables = Tables{FloatBits: make([]uint32, 256), Dynamics: make([]int, 256), Configs: make([]int, 256)}
			if op == Dynamic10 {
				in.Root.Depth = 255
			}
			program, err := Assemble(in)
			if err != nil {
				t.Fatal(err)
			}
			want := []byte{byte(op), 255, 0}
			if op == Dynamic10 {
				want = []byte{10, 255, 255, 0}
			}
			if !bytes.Equal(program.Code, want) {
				t.Fatalf("got %x, want %x", program.Code, want)
			}
		})
	}
}

// sized returns a small-depth AST whose native fragment has the requested byte
// count. Expected boundary255 comes from the wire width, not assembler helpers.
func sized(n int) *Node {
	if n == 2 {
		return leaf(Dynamic8, 0)
	}
	if n < 5 {
		return tree(Not, sized(n-1))
	}
	left := (n - 1) / 2
	return tree(Add, sized(left), sized(n-1-left))
}

func TestAssembleChecksBranchByteOffsets(t *testing.T) {
	cases := []struct {
		name string
		root *Node
		at   int
		want string
	}{
		{"and255", tree(And, leaf(Dynamic8, 0), sized(253)), 3, ""},
		{"or255", tree(Or, leaf(Dynamic8, 0), sized(253)), 3, ""},
		{"if false255", tree(If, leaf(Dynamic8, 0), sized(251), leaf(Dynamic8, 0)), 3, ""},
		{"if join255", tree(If, leaf(Dynamic8, 0), leaf(Dynamic8, 0), sized(253)), 7, ""},
		{"and256", tree(And, leaf(Dynamic8, 0), sized(254)), 0, "branch offset 256"},
		{"or256", tree(Or, leaf(Dynamic8, 0), sized(254)), 0, "branch offset 256"},
		{"if false256", tree(If, leaf(Dynamic8, 0), sized(252), leaf(Dynamic8, 0)), 0, "branch offset 256"},
		{"if join256", tree(If, leaf(Dynamic8, 0), leaf(Dynamic8, 0), sized(254)), 0, "branch offset 256"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := input(c.root)
			if c.want != "" {
				assertRefusal(t, in, c.want)
				return
			}
			program, err := Assemble(in)
			if err != nil {
				t.Fatal(err)
			}
			if got := program.Code[c.at]; got != 255 {
				t.Fatalf("got branch operand %d, want 255", got)
			}
		})
	}
}

func full(depth int, op Op) *Node {
	if depth == 0 {
		return leaf(op, 0)
	}
	shared := full(depth-1, op)
	return tree(Add, shared, shared)
}

func TestAssembleBoundsExpandedWorkDepthAndAllocation(t *testing.T) {
	t.Run("depth128", func(t *testing.T) {
		root := leaf(Float, 0)
		for i := 1; i < 128; i++ {
			root = tree(Not, root)
		}
		program, err := Assemble(input(root))
		if err != nil || len(program.Code) != 130 {
			t.Fatalf("got length %d and error %v, want length130", len(program.Code), err)
		}
		assertRefusal(t, input(tree(Not, root)), "depth exceeds 128")
	})
	t.Run("expanded visits", func(t *testing.T) {
		root := tree(Not, tree(Not, full(11, Dynamic8)))
		assertRefusal(t, input(root), "work exceeds 4096")
	})
	t.Run("code8192", func(t *testing.T) {
		root := full(11, Dynamic10)
		program, err := Assemble(input(root))
		if err != nil || len(program.Code) != 8192 || cap(program.Code) != 8192 {
			t.Fatalf("got length %d capacity %d and error %v, want length/capacity8192", len(program.Code), cap(program.Code), err)
		}
		assertRefusal(t, input(tree(Not, root)), "code exceeds 8192")
	})
	t.Run("cycle", func(t *testing.T) {
		root := tree(Not, nil)
		root.Args[0] = root
		program, err := Assemble(input(root))
		if err == nil || !strings.Contains(err.Error(), "cycle") || !reflect.DeepEqual(program, Program{}) || root.Args[0] != root {
			t.Fatalf("got program %+v and error %v, want atomic cycle refusal", program, err)
		}
	})
}
