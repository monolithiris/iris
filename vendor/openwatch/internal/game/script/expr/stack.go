// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"slices"

	"openwatch/internal/game/script/data"
)

// broken is the panic value of a stream that cannot run: the evaluator turns it into null.
type broken struct{ msg string }

func (b broken) Error() string { return b.msg }

func fail(msg string) { panic(broken{msg}) }

type stack []Value

func (s *stack) pop() Value {
	if len(*s) == 0 {
		fail("stack underflow")
	}
	v := (*s)[len(*s)-1]
	*s = (*s)[:len(*s)-1]
	return v
}

func (s *stack) top() Value {
	if len(*s) == 0 {
		return nil
	}
	return (*s)[len(*s)-1]
}

// popN takes the top n values in order.
func (s *stack) popN(n int) []Value {
	if n < 0 || n > len(*s) {
		fail("stack underflow")
	}
	out := slices.Clone((*s)[len(*s)-n:])
	*s = (*s)[:len(*s)-n]
	return out
}

func dynamicAt(dynamics []any, i int) VarRef {
	if i < 0 || i >= len(dynamics) {
		fail("dynamic var index")
	}
	ref, ok := Dynamic(dynamics[i])
	if !ok {
		fail("not a dynamic var")
	}
	return ref
}

func identifierAt(dynamics []any, i int) int {
	if i < 0 || i >= len(dynamics) {
		fail("dynamic var index")
	}
	return data.Int(data.Obj(dynamics[i])["m_identifier"])
}

func at(code []int, i int) int {
	if i < 0 || i >= len(code) {
		fail("code index")
	}
	return code[i]
}
