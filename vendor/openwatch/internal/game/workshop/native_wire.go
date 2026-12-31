// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"math"

	"openwatch/internal/jamcodec"
)

const (
	maxNativeRuleParts = 2048
	maxNativeRuleItems = 1 << 20
)

// DecodeNativeRules reads the rule parts of a completed 40905 or 40806 batch.
func DecodeNativeRules(parts []jamcodec.Message) (*Tree, error) {
	if len(parts) == 0 {
		return nil, fmt.Errorf("workshop: batch has no parts")
	}
	if len(parts) > maxNativeRuleParts {
		return nil, fmt.Errorf("workshop: batch exceeds %d parts", maxNativeRuleParts)
	}
	reader := nativeRuleReader{remaining: maxNativeRuleItems}
	tree := &Tree{Version: 4}
	for i, part := range parts {
		kind, ok := jamcodec.Uint(part["+0x1D0"])
		if !ok || kind > 6 {
			return nil, fmt.Errorf("workshop: part %d: invalid +0x1D0 kind", i)
		}
		more, ok := part["+0x1D1"].(bool)
		if !ok || !more && i != len(parts)-1 {
			return nil, fmt.Errorf("workshop: part %d: invalid +0x1D1 continuation", i)
		}
		// appends kind 0 to the rule list. Only kind 6 uses +0x1C8.
		if kind != 0 {
			continue
		}
		rule := reader.rule(part["+0x78"])
		if reader.err != nil {
			return nil, fmt.Errorf("workshop: part %d +0x78: %w", i, reader.err)
		}
		tree.Rules = append(tree.Rules, rule)
	}
	return tree, nil
}

type nativeRuleReader struct {
	remaining int
	err       error
}

func (r *nativeRuleReader) invalid(field, want string) {
	if r.err == nil {
		r.err = fmt.Errorf("%s must be %s", field, want)
	}
}

func (r *nativeRuleReader) take(n int) bool {
	if r.err != nil {
		return false
	}
	if n > r.remaining {
		r.err = fmt.Errorf("workshop: rule data exceeds its size limit")
		return false
	}
	r.remaining -= n
	return true
}

func nativeRuleField[T any](r *nativeRuleReader, raw any, field, want string) T {
	value, ok := raw.(T)
	if !ok {
		r.invalid(field, want)
	}
	return value
}

func (r *nativeRuleReader) u64(raw any, field string) uint64 {
	n, ok := jamcodec.Uint(raw)
	if !ok {
		r.invalid(field, "a u64")
	}
	return n
}

func (r *nativeRuleReader) i32(raw any, field string) int32 {
	n, ok := jamcodec.Int(raw)
	if !ok || n < math.MinInt32 || n > math.MaxInt32 {
		r.invalid(field, "an i32")
	}
	return int32(n)
}

func (r *nativeRuleReader) str(raw any, field string) string {
	s := nativeRuleField[string](r, raw, field, "a string")
	r.take(len(s))
	return s
}

func nativeRuleList[T any](r *nativeRuleReader, raw any, field string, decode func(*nativeRuleReader, any) T) []T {
	values := nativeRuleField[[]any](r, raw, field, "a list")
	if len(values) == 0 || !r.take(len(values)) {
		return nil
	}
	out := make([]T, len(values))
	for i, value := range values {
		out[i] = decode(r, value)
		if r.err != nil {
			r.err = fmt.Errorf("%s[%d]: %w", field, i, r.err)
			return nil
		}
	}
	return out
}

func (r *nativeRuleReader) rule(raw any) TreeRule {
	m := nativeRuleField[jamcodec.Message](r, raw, "rule", "a message")
	event := nativeRuleField[jamcodec.Message](r, m["+0x30"], "event +0x30", "a message")
	return TreeRule{
		Event: TreeEvent{
			ID:     r.u64(event["+0x0"], "event ID +0x0"),
			Event:  r.i32(event["+0x8"], "event index +0x8"),
			Team:   r.i32(event["+0xC"], "event team +0xC"),
			Player: r.i32(event["+0x10"], "event player +0x10"),
		},
		Disabled:   nativeRuleField[bool](r, m["+0x48"], "rule disabled +0x48", "a bool"),
		Name:       r.str(m["+0x50"], "rule name +0x50"),
		Conditions: nativeRuleList(r, m["+0x0"], "conditions +0x0", (*nativeRuleReader).condition),
		Actions:    nativeRuleList(r, m["+0x18"], "actions +0x18", (*nativeRuleReader).element),
	}
}

func (r *nativeRuleReader) condition(raw any) TreeElement {
	m := nativeRuleField[jamcodec.Message](r, raw, "condition", "a message")
	element := r.element(m)
	legacyFlag := element.Disabled
	element.LegacyConditionFlag = &legacyFlag
	element.Disabled = nativeRuleField[bool](r, m["+0x1D"], "condition disabled +0x1D", "a bool")
	return element
}

func (r *nativeRuleReader) element(raw any) TreeElement {
	m := nativeRuleField[jamcodec.Message](r, raw, "element", "a message")
	return TreeElement{
		Index:    r.i32(m["+0x18"], "element index +0x18"),
		Disabled: nativeRuleField[bool](r, m["+0x1C"], "element disabled +0x1C", "a bool"),
		Comment:  r.str(m["+0x20"], "element comment +0x20"),
		Nodes:    nativeRuleList(r, m["+0x0"], "nodes +0x0", (*nativeRuleReader).node),
	}
}

func (r *nativeRuleReader) node(raw any) TreeNode {
	m := nativeRuleField[jamcodec.Message](r, raw, "node", "a message")
	return TreeNode{
		Value:      r.u64(m["+0x0"], "node value +0x0"),
		A:          r.i32(m["+0x20"], "node field +0x20"),
		ValueIndex: r.i32(m["+0x24"], "value index +0x24"),
		F28:        nativeRuleField[bool](r, m["+0x28"], "node flag +0x28", "a bool"),
		F29:        nativeRuleField[bool](r, m["+0x29"], "node flag +0x29", "a bool"),
		Stream: nativeRuleList(r, m["+0x8"], "stream +0x8", func(r *nativeRuleReader, word any) uint64 {
			return r.u64(word, "stream word")
		}),
		Strings: nativeRuleList(r, m["+0x30"], "strings +0x30", func(r *nativeRuleReader, text any) string {
			return r.str(text, "node string")
		}),
	}
}
