// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Tree is the GameSetup's 168-byte rule block as the client's
// compact text reader fills it from GameSetup +0x110 (docs/WORKSHOP.md s3e). Only the fields the compact text carries
// are set by ParseCompact; Name, Disabled and the element Comment are the binary tree's strings/flags (+0x50, +0x48, +0x20) that
// the compact form leaves out.
type Tree struct {
	Version int // 3 or 4 (: "Expected version between %d and %d (inclusive)", 3, 4)
	Rules   []TreeRule
	// Extensions are the Workshop Extensions the script turns on (+0x48, u32 identifiers of 0x1D5; not in the compact text).
	// The client loads their effects' assets by it (20300 world-setup handler) and draws an extension's effect only
	// for one named here (STUConfigVarGetCGLogicExtensionAssetIfValid).
	Extensions []uint32 `json:",omitempty"`
}

// maxExtensions is the most extensions the client takes: with more, it loads none.
const maxExtensions = 32

// TreeRule is one 0x78-byte rule.
type TreeRule struct {
	Event      TreeEvent
	Conditions []TreeElement // +0x00
	Actions    []TreeElement // +0x18
	Disabled   bool          // +0x48 (not in the compact text)
	Name       string        // +0x50 (not in the compact text)
}

// TreeEvent is the rule's event block at +0x30. Event indexes 0x154 m_targets (the validator skips rules whose +0x38
// is 14 or more); Team and Player are the filters (encoding not proven: HYPOTHESIS); ID is the u64 at +0x30 (meaning open).
type TreeEvent struct {
	ID     uint64 // +0x30
	Event  int32  // +0x38
	Team   int32  // +0x3C
	Player int32  // +0x40
}

// TreeElement is a condition or action (0x48 bytes). Index (+0x18) is the catalogue index: actions index 0x155 m_actions,
// conditions the 0x154 list at record +0x18. Nodes are the parameters in order: the validator pads a short list to
// the entry's parameter count with defaults, so trailing nodes may be left out.
type TreeElement struct {
	Index               int32  // +0x18
	Disabled            bool   // +0x1D for native conditions, +0x1C for native actions and compact conditions
	Comment             string // +0x20 (not in the compact text)
	Nodes               []TreeNode
	LegacyConditionFlag *bool `json:",omitempty"` // The original native condition's +0x1C.
}

// TreeNode is one 0x48-byte node. Value (+0x00) is the parameter's literal or identifier (by parameter kind:
// 4 bool, 5 int, 6 u32, 0xD enum member id, 0x15.); Stream (+0x08) the nested value as a u64 stream (pushes the
// parameter kind then its payload per sub-parameter: HYPOTHESIS, grammar open); ValueIndex (+0x24) the value's index for a
// value-kind parameter.
type TreeNode struct {
	Value      uint64   // +0x00
	Stream     []uint64 // +0x08
	A          int32    // +0x20 (meaning open)
	ValueIndex int32    // +0x24
	F28, F29   bool     // +0x28, +0x29 (meaning open)
	Strings    []string // +0x30 (v3: exactly one)
}

// Float32Value is the node value the reader stores for a number written with '.' or a leading '-': the float's bits
func Float32Value(f float32) uint64 { return uint64(math.Float32bits(f)) }

// compact text lexing.

// isSpace is the reader's skip set: mask 0x100100002600 over bytes < 0x2D: tab, LF, CR, space and comma.
func isSpace(b byte) bool { return b == '\t' || b == '\n' || b == '\r' || b == ' ' || b == ',' }

// Expand undoes the run-length code: "#N" is N '0' characters, "@N" is N copies of "0,", N in 2..9.
func Expand(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '#' && c != '@' {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) || s[i+1] < '2' || s[i+1] > '9' {
			return "", fmt.Errorf("String decompression failed (each @ and # must be followed by a number from 2 to 9)")
		}
		n := int(s[i+1] - '0')
		i++
		unit := "0"
		if c == '@' {
			unit = "0,"
		}
		b.WriteString(strings.Repeat(unit, n))
	}
	return b.String(), nil
}

// Compress is Expand's inverse: runs of "0," then of '0' (2..9 at a time). No client writer was found (the escape tables are
// referenced only by the reader), so this is our writer; Expand(Compress(s)) == s for any s without '#' or '@'.
func Compress(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		n := 0
		for n < 9 && strings.HasPrefix(s[i+2*n:], "0,") {
			n++
		}
		if n >= 2 {
			fmt.Fprintf(&b, "@%d", n)
			i += 2 * n
			continue
		}
		n = 0
		for n < 9 && i+n < len(s) && s[i+n] == '0' {
			n++
		}
		if n >= 2 {
			fmt.Fprintf(&b, "#%d", n)
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// escapes: maps "\x" for x in "\\trfn^'ha" to the byte at the same position of.
const escFrom, escTo = "\\trfn^'ha", "\\\t\r\f\n\"'#@"

type lexer struct {
	s string
	i int
}

func (l *lexer) skip() {
	for l.i < len(l.s) && isSpace(l.s[l.i]) {
		l.i++
	}
}

func (l *lexer) rest() string { return l.s[l.i:] }

func (l *lexer) expect(c byte) error {
	l.skip()
	if l.i >= len(l.s) || l.s[l.i] != c {
		return fmt.Errorf("expected '%c' at %q", c, l.rest())
	}
	l.i++
	return nil
}

// peekClose consumes ']' when it is next.
func (l *lexer) peekClose() bool {
	l.skip()
	if l.i < len(l.s) && l.s[l.i] == ']' {
		l.i++
		return true
	}
	return false
}

// number scans the reader's number token: optional '-', then "0x"/"0X" and hex digits, or decimal digits with at most one '.'.
func (l *lexer) number() (tok string, hex, dot, neg bool) {
	l.skip()
	j := l.i
	if j < len(l.s) && l.s[j] == '-' {
		neg = true
		j++
	}
	if j+1 < len(l.s) && l.s[j] == '0' && (l.s[j+1] == 'x' || l.s[j+1] == 'X') {
		hex = true
		j += 2
		for j < len(l.s) && strings.IndexByte("0123456789abcdefABCDEF", l.s[j]) >= 0 {
			j++
		}
	} else {
		for j < len(l.s) && (l.s[j] >= '0' && l.s[j] <= '9' || l.s[j] == '.' && !dot) {
			if l.s[j] == '.' {
				dot = true
			}
			j++
		}
	}
	tok = l.s[l.i:j]
	l.i = j
	return
}

// integer is: an i32, decimal or 0x hex, no '.'.
func (l *lexer) integer() (int32, error) {
	at := l.rest()
	tok, hex, dot, _ := l.number()
	digits := strings.TrimLeft(tok, "-")
	if digits == "" || digits == "0x" || digits == "0X" || dot {
		return 0, fmt.Errorf("expected integer at %q", at)
	}
	v, err := strconv.ParseInt(tok, 0, 64)
	if err != nil && hex {
		var u uint64
		u, err = strconv.ParseUint(digits, 0, 32)
		v = int64(u)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to parse integer %q", tok)
	}
	return int32(v), nil
}

// value is: a u64; a token with '.' or a leading '-' is a float stored as its 32 bits.
func (l *lexer) value() (uint64, error) {
	at := l.rest()
	tok, _, dot, neg := l.number()
	digits := strings.TrimLeft(tok, "-")
	if digits == "" || digits == "." {
		return 0, fmt.Errorf("expected number at %q", at)
	}
	if dot || neg {
		f, err := strconv.ParseFloat(tok, 32)
		if err != nil {
			return 0, fmt.Errorf("failed to parse float %q", tok)
		}
		return Float32Value(float32(f)), nil
	}
	u, err := strconv.ParseUint(tok, 0, 64)
	if err != nil {
		return 0, fmt.Errorf("expected number at %q", at)
	}
	return u, nil
}

// str is: a single-quoted string; "\x" escapes per escFrom/escTo, an unknown escape is the character itself.
func (l *lexer) str() (string, error) {
	if err := l.expect('\''); err != nil {
		return "", err
	}
	var b strings.Builder
	for l.i < len(l.s) {
		c := l.s[l.i]
		if c == '\'' {
			l.i++
			return b.String(), nil
		}
		if c == '\\' && l.i+1 < len(l.s) {
			l.i++
			c = l.s[l.i]
			if k := strings.IndexByte(escFrom, c); k >= 0 {
				c = escTo[k]
			}
		}
		b.WriteByte(c)
		l.i++
	}
	return "", fmt.Errorf("expected '%c' at %q", '\'', "")
}

// ParseCompact reads the compact text form: RLE expansion, then "v<3|4>" and "[" rules "]".
// rule = "{" "{" i32(+0x38) i32(+0x3C) i32(+0x40) u64(+0x30) "}" "[" cond* "]" "[" action* "]" "}"
// cond = "{" i32(disabled +0x1C) i32(index +0x18) "[" node* "]" "}"
// action = "{" i32(index +0x18) "[" node* "]" "}"
// node = "{" i32(+0x20) u64(+0x00) i32(+0x28) i32(+0x29) i32(+0x24) "[" u64* "]" (v3: str | v4: "[" str* "]") "}"
// Whitespace and commas separate tokens anywhere.
func ParseCompact(src string) (*Tree, error) {
	s, err := Expand(src)
	if err != nil {
		return nil, err
	}
	l := &lexer{s: s}
	l.skip()
	if l.i >= len(s) {
		return &Tree{}, nil // returns the empty tree for blank text
	}
	if s[l.i] != 'v' {
		return nil, fmt.Errorf("expected '%c' at %q", 'v', l.rest())
	}
	l.i++
	ver, err := l.integer()
	if err != nil {
		return nil, err
	}
	if ver < 3 || ver > 4 {
		return nil, fmt.Errorf("expected version between %d and %d (inclusive)", 3, 4)
	}
	t := &Tree{Version: int(ver)}
	if l.skip(); l.i >= len(s) {
		return t, nil
	}
	if err := l.expect('['); err != nil {
		return nil, err
	}
	for !l.peekClose() {
		r, err := l.rule(t.Version)
		if err != nil {
			return nil, err
		}
		t.Rules = append(t.Rules, r)
	}
	if l.skip(); l.i < len(s) {
		return nil, fmt.Errorf("unexpected extra characters at %q", l.rest())
	}
	return t, nil
}

func (l *lexer) rule(ver int) (TreeRule, error) {
	var r TreeRule
	var err error
	if err = l.expect('{'); err != nil {
		return r, err
	}
	if err = l.expect('{'); err != nil {
		return r, err
	}
	for _, p := range []*int32{&r.Event.Event, &r.Event.Team, &r.Event.Player} {
		if *p, err = l.integer(); err != nil {
			return r, err
		}
	}
	if r.Event.ID, err = l.value(); err != nil {
		return r, err
	}
	if err = l.expect('}'); err != nil {
		return r, err
	}
	for k, list := range []*[]TreeElement{&r.Conditions, &r.Actions} {
		if err = l.expect('['); err != nil {
			return r, err
		}
		for !l.peekClose() {
			var e TreeElement
			if err = l.expect('{'); err != nil {
				return r, err
			}
			if k == 0 {
				d, err := l.integer()
				if err != nil {
					return r, err
				}
				e.Disabled = d != 0
			}
			if e.Index, err = l.integer(); err != nil {
				return r, err
			}
			if err = l.expect('['); err != nil {
				return r, err
			}
			for !l.peekClose() {
				n, err := l.node(ver)
				if err != nil {
					return r, err
				}
				e.Nodes = append(e.Nodes, n)
			}
			if err = l.expect('}'); err != nil {
				return r, err
			}
			*list = append(*list, e)
		}
	}
	return r, l.expect('}')
}

func (l *lexer) node(ver int) (TreeNode, error) {
	var n TreeNode
	var err error
	if err = l.expect('{'); err != nil {
		return n, err
	}
	if n.A, err = l.integer(); err != nil {
		return n, err
	}
	if n.Value, err = l.value(); err != nil {
		return n, err
	}
	for _, p := range []*bool{&n.F28, &n.F29} {
		v, err := l.integer()
		if err != nil {
			return n, err
		}
		*p = v != 0
	}
	if n.ValueIndex, err = l.integer(); err != nil {
		return n, err
	}
	if err = l.expect('['); err != nil {
		return n, err
	}
	for !l.peekClose() {
		v, err := l.value()
		if err != nil {
			return n, err
		}
		n.Stream = append(n.Stream, v)
	}
	if ver == 3 {
		s, err := l.str()
		if err != nil {
			return n, err
		}
		n.Strings = []string{s}
	} else {
		if err = l.expect('['); err != nil {
			return n, err
		}
		for !l.peekClose() {
			s, err := l.str()
			if err != nil {
				return n, err
			}
			n.Strings = append(n.Strings, s)
		}
	}
	return n, l.expect('}')
}

// Compact writes t in the form ParseCompact reads (values as unsigned decimal, so float bits survive unchanged), RLE-compressed.
// A v3 node writes its first string (” when it has none); the reader keeps exactly one.
func (t *Tree) Compact() string {
	var b strings.Builder
	ver := t.Version
	if ver == 0 {
		ver = 4
	}
	b01 := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	fmt.Fprintf(&b, "v%d[", ver)
	for _, r := range t.Rules {
		fmt.Fprintf(&b, "{{%d,%d,%d,%d}", r.Event.Event, r.Event.Team, r.Event.Player, r.Event.ID)
		for k, list := range [][]TreeElement{r.Conditions, r.Actions} {
			b.WriteByte('[')
			for _, e := range list {
				b.WriteByte('{')
				if k == 0 {
					b.WriteString(b01(e.Disabled) + ",")
				}
				fmt.Fprintf(&b, "%d[", e.Index)
				for _, n := range e.Nodes {
					fmt.Fprintf(&b, "{%d,%d,%s,%s,%d[", n.A, n.Value, b01(n.F28), b01(n.F29), n.ValueIndex)
					for i, v := range n.Stream {
						if i > 0 {
							b.WriteByte(',')
						}
						fmt.Fprintf(&b, "%d", v)
					}
					b.WriteByte(']')
					if ver == 3 {
						s := ""
						if len(n.Strings) > 0 {
							s = n.Strings[0]
						}
						b.WriteString(quote(s))
					} else {
						b.WriteByte('[')
						for i, s := range n.Strings {
							if i > 0 {
								b.WriteByte(',')
							}
							b.WriteString(quote(s))
						}
						b.WriteByte(']')
					}
					b.WriteByte('}')
				}
				b.WriteString("]}")
			}
			b.WriteByte(']')
		}
		b.WriteByte('}')
	}
	b.WriteByte(']')
	return Compress(b.String())
}

func quote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for i := 0; i < len(s); i++ {
		if k := strings.IndexByte(escTo, s[i]); k >= 0 {
			b.WriteByte('\\')
			b.WriteByte(escFrom[k])
			continue
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('\'')
	return b.String()
}

// TreeFromScript maps a text export onto the tree at the element level (S2): the event index (0x154 m_targets), condition
// elements (index 0, the one condition entry; disabled flag), action elements by catalogue index (assignments as Set/Modify
// Global/Player Variable, as vars.go binds them), rule name and disabled flag. Parameter nodes are left empty: their nested
// encoding (Stream) is not proven, and the validator pads missing nodes with defaults. Team/Player filters stay 0 (open).
func TreeFromScript(n *Names, s *Script) (*Tree, error) {
	t := &Tree{Version: 4}
	for _, r := range s.Rules {
		tr, err := treeRuleFromText(n, r)
		if err != nil {
			return nil, err
		}
		t.Rules = append(t.Rules, tr)
	}
	return t, nil
}

func treeRuleFromText(n *Names, r TextRule) (TreeRule, error) {
	if len(r.Event) == 0 {
		return TreeRule{}, fmt.Errorf("rule %q: no event", r.Name)
	}
	ev, ok := n.Events[r.Event[0]]
	if !ok {
		return TreeRule{}, fmt.Errorf("rule %q: event %q not in the catalogue", r.Name, r.Event[0])
	}
	tr := TreeRule{Name: r.Name, Disabled: r.Disabled, Event: TreeEvent{Event: int32(ev)}}
	for _, c := range r.Conditions {
		tr.Conditions = append(tr.Conditions, TreeElement{Disabled: c.Disabled})
	}
	for _, a := range r.Actions {
		name := ActionName(a)
		i, ok := n.Actions[name]
		if !ok {
			return TreeRule{}, fmt.Errorf("rule %q: action %q not in the catalogue", r.Name, name)
		}
		tr.Actions = append(tr.Actions, TreeElement{Index: int32(i), Disabled: a.Disabled})
	}
	return tr, nil
}

// ActionName is the catalogue action a text statement is: its call name, or for "X.Var op= v" the Set/Modify Global/Player
// Variable action (the same choice as Binder.assignment).
func ActionName(a Stmt) string {
	if a.Op == "" {
		return a.Left.Name
	}
	left, suffix := a.Left, ""
	if left.Call && left.Name == "Value In Array" && len(left.Args) == 2 && left.Args[0].Of != nil {
		left, suffix = left.Args[0], " At Index" // X.Var[i] = v
	}
	scope := "Player"
	if left.Of != nil && left.Of.Name == "Global" {
		scope = "Global"
	}
	if a.Op == "=" {
		return "Set " + scope + " Variable" + suffix
	}
	return "Modify " + scope + " Variable" + suffix
}
