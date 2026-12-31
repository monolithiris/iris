// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Expression bytecode uses one-byte opcodes, one-byte table indexes and unsigned
// opcode-relative branches.

package exprcode

// Op identifies a native opcode, except If, which assembles a branch4/jump1 pair.
// Names describe the operation; they do not specify runtime coercions or types.
type Op uint16

const (
	And          Op = 2
	Or           Op = 3
	Float        Op = 6
	Dynamic7     Op = 7
	Dynamic8     Op = 8
	Dynamic9     Op = 9
	Dynamic10    Op = 10
	Dynamic13    Op = 13
	Config       Op = 14
	Index        Op = 17
	Add          Op = 23
	Subtract     Op = 24
	Multiply     Op = 25
	Divide       Op = 26
	Modulo       Op = 27
	Power        Op = 28
	Negate       Op = 29
	Not          Op = 30
	LessEqual    Op = 33
	Less         Op = 34
	GreaterEqual Op = 35
	Greater      Op = 36
	Equal        Op = 37
	NotEqual     Op = 38
	If           Op = 256
)

// Node children are evaluated in slice order. If children are condition, true,
// false. Index selects an explicit supplied table slot. Only Dynamic10 has Depth.
type Node struct {
	Op    Op
	Index int
	Depth int
	Args  []*Node
}

// Tables preserves raw uint32 binary32 payloads and caller-supplied instance refs.
// Configs permits -1 for serialized null; no other negative reference is valid.
type Tables struct {
	FloatBits []uint32
	Dynamics  []int
	Configs   []int
}

// Mode makes the native value/reference distinction explicit at the boundary.
type Mode uint8

const (
	ValueMode     Mode = 1
	ReferenceMode Mode = 2
)

// Input identifies the exact table slots, reference range and caller context.
// CallerScope is opaque provenance, not a native store or graph-instance lookup.
// The caller must not mutate the input concurrently with Assemble.
type Input struct {
	Root          *Node
	Tables        Tables
	InstanceCount int
	CallerScope   string
	Mode          Mode
}

// Program owns detached buffers. CallerScope remains metadata for the invoker;
// it is not serialized into Code or proof that a reference target is writable.
type Program struct {
	Code        []byte
	Tables      Tables
	CallerScope string
}
