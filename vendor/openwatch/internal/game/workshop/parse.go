// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxWorkshopVars = 256

// Script is a Workshop text export (the editor's "Copy Settings" text): the variable and subroutine names and the rules.
// The settings block (main / lobby / modes / heroes) is skipped here: it is the custom game's settings, not rules.
type Script struct {
	GlobalVars  map[int]string
	PlayerVars  map[int]string
	Subroutines map[int]string
	Rules       []TextRule
	Extensions  []string // the names in the export's extensions block
	// Workshop are the export's Workshop Settings ("settings { main ... workshop { Name: value } }"), by setting name: what
	// Workshop Setting Integer / Real / Toggle / Combo read before their default.
	Workshop   map[string]string
	varNames   map[string]struct{}
	locale     int
	localeMask uint16
}

// TextRule is one rule of the export: its name, the event block's lines (event name, then the team and player filters),
// the conditions (comparisons) and the actions.
type TextRule struct {
	Name       string
	Disabled   bool
	Event      []string
	Conditions []Stmt
	Actions    []Stmt
}

// Stmt is a condition (Left Op Right, Op a comparison) or an action (Left alone, or Left Op Right with Op an assignment,
// the export's form of Set/Modify Global/Player Variable).
type Stmt struct {
	Disabled bool
	Left     *Expr
	Op       string
	Right    *Expr
}

// Expr is a value or action as the export writes it: Name(Args) (Call set), a bare name (a value without parameters or an enum
// member), a number, a string, or Of.Var (a variable of the global store, Of named "Global", or of a player).
type Expr struct {
	Name         string
	Call         bool
	Args         []*Expr
	Num          *float64
	Str          *string
	Of           *Expr
	Var          string
	bound        Value
	authoredName string
}

func (e *Expr) String() string {
	switch {
	case e == nil:
		return "<nil>"
	case e.Num != nil:
		return strconv.FormatFloat(*e.Num, 'g', -1, 64)
	case e.Str != nil:
		return strconv.Quote(*e.Str)
	case e.Of != nil:
		return e.Of.String() + "." + e.Var
	case e.Call:
		parts := make([]string, len(e.Args))
		for i, a := range e.Args {
			parts[i] = a.String()
		}
		return e.Name + "(" + strings.Join(parts, ", ") + ")"
	}
	return e.Name
}

// Walk calls f on e and every expression under it.
func (e *Expr) Walk(f func(*Expr)) {
	if e == nil {
		return
	}
	f(e)
	e.Of.Walk(f)
	for _, a := range e.Args {
		a.Walk(f)
	}
}

type scanner struct {
	s      string
	pos    int
	locale *textLocale
}

func (sc *scanner) skip() {
	for sc.pos < len(sc.s) {
		switch {
		case strings.HasPrefix(sc.s[sc.pos:], "//"):
			if i := strings.IndexByte(sc.s[sc.pos:], '\n'); i >= 0 {
				sc.pos += i
			} else {
				sc.pos = len(sc.s)
			}
		case strings.HasPrefix(sc.s[sc.pos:], "/*"):
			if i := strings.Index(sc.s[sc.pos+2:], "*/"); i >= 0 {
				sc.pos += i + 4
			} else {
				sc.pos = len(sc.s)
			}
		case strings.ContainsRune(" \t\r\n", rune(sc.s[sc.pos])):
			sc.pos++
		default:
			return
		}
	}
}

func (sc *scanner) word() string {
	sc.skip()
	start := sc.pos
	for sc.pos < len(sc.s) {
		r, n := utf8.DecodeRuneInString(sc.s[sc.pos:])
		if !unicode.IsLetter(r) && r != '_' && r != '-' && r != '.' {
			break
		}
		sc.pos += n
	}
	return sc.s[start:sc.pos]
}

func (sc *scanner) keyword() string { return sc.locale.keyword(sc.word()) }

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_' }

// block reads a balanced { ... } and returns its inside (strings respected).
func (sc *scanner) block() (string, error) {
	sc.skip()
	if sc.pos >= len(sc.s) || sc.s[sc.pos] != '{' {
		return "", fmt.Errorf("workshop text: '{' expected at %d", sc.pos)
	}
	start := sc.pos + 1
	if sc.balanced('{', '}') {
		return sc.s[start : sc.pos-1], nil
	}
	return "", fmt.Errorf("workshop text: unbalanced block from %d", start)
}

// balanced advances past a matching delimiter, ignoring delimiters inside strings.
func (sc *scanner) balanced(open, close byte) bool {
	depth, inStr := 0, false
	for ; sc.pos < len(sc.s); sc.pos++ {
		c := sc.s[sc.pos]
		switch {
		case inStr:
			if c == '\\' {
				sc.pos++
			} else if c == '"' {
				inStr = false
			}
		case c == '"':
			inStr = true
		case c == open:
			depth++
		case c == close:
			depth--
			if depth == 0 {
				sc.pos++
				return true
			}
		}
	}
	return false
}

// ParseText reads an English Workshop text export.
func ParseText(src string) (*Script, error) { return parseText(src, englishTextGrammar) }

// ParseText reads a Workshop text export using the install's language assets.
func (n *Names) ParseText(src string) (*Script, error) {
	script, err := parseText(src, n.textGrammar())
	return script, n.textError(err)
}

func parseText(src string, grammar *textGrammar) (*Script, error) {
	s := &Script{
		GlobalVars:  map[int]string{},
		PlayerVars:  map[int]string{},
		Subroutines: map[int]string{},
		Workshop:    map[string]string{},
		varNames:    map[string]struct{}{},
	}
	locale := textLocale{grammar: grammar}
	if set, err := parseSettings(src, &locale); err == nil {
		if ws := set.Block("workshop"); ws != nil {
			for _, line := range ws.Lines {
				if k, v, ok := SettingsOption(line); ok {
					s.Workshop[k] = v
				}
			}
		}
	} else if errors.Is(err, errSettingsLimit) {
		return nil, err
	}
	sc := &scanner{s: strings.TrimPrefix(src, "\ufeff"), locale: &locale}
	for {
		sc.skip()
		if sc.pos >= len(sc.s) {
			s.locale, s.localeMask = locale.best()
			return s, nil
		}
		w := sc.keyword()
		disabled := false
		if w == "disabled" {
			disabled, w = true, sc.keyword()
		}
		switch w {
		case "settings": // the custom game's settings: not rules
			if _, err := sc.block(); err != nil {
				return nil, err
			}
		case "extensions":
			body, err := sc.block()
			if err != nil {
				return nil, err
			}
			for _, line := range strings.Split(body, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					s.Extensions = append(s.Extensions, line)
				}
			}
		case "variables", "subroutines":
			body, err := sc.block()
			if err != nil {
				return nil, err
			}
			into := s.Subroutines
			for _, line := range strings.Split(body, "\n") {
				line = strings.TrimSpace(line)
				key, value, ok := strings.Cut(line, ":")
				switch header := locale.keyword(strings.TrimSpace(key)); {
				case ok && header == "global":
					into = s.GlobalVars
				case ok && header == "player":
					into = s.PlayerVars
				case line != "":
					i, err := strconv.Atoi(strings.TrimSpace(key))
					if !ok || err != nil {
						return nil, fmt.Errorf("workshop text: %s line %q", w, line)
					}
					if _, exists := into[i]; !exists && len(into) >= maxWorkshopVars {
						return nil, fmt.Errorf("workshop text: more than %d entries in %s", maxWorkshopVars, w)
					}
					val := strings.TrimSpace(value)
					into[i] = val
					if w == "variables" && val != "" {
						s.varNames[val] = struct{}{}
					}
				}
			}
		case "rule":
			r, err := s.rule(sc)
			if err != nil {
				return nil, err
			}
			r.Disabled = disabled
			locale.filters(r.Event)
			s.Rules = append(s.Rules, r)
		default:
			return nil, fmt.Errorf("workshop text: unexpected %q at %d", w, sc.pos)
		}
	}
}

func (s *Script) rule(sc *scanner) (TextRule, error) {
	var r TextRule
	sc.skip()
	head := sc.s[sc.pos:]
	// the name ends at the first unescaped quote: a name may hold \" (4J1T6's "so he can't \"die\"")
	close := -1
	for i := 2; strings.HasPrefix(head, "(\"") && i < len(head); i++ {
		if head[i] == '\\' {
			i++
		} else if head[i] == '"' {
			close = i
			break
		}
	}
	if close < 0 || !strings.HasPrefix(head[close:], "\")") {
		return r, fmt.Errorf("workshop text: rule name expected at %d", sc.pos)
	}
	r.Name = strings.ReplaceAll(head[2:close], "\\\"", "\"")
	sc.pos += close + 2
	body, err := sc.block()
	if err != nil {
		return r, err
	}
	in := &scanner{s: body, locale: sc.locale}
	for {
		in.skip()
		if in.pos >= len(in.s) {
			return r, nil
		}
		sec := in.keyword()
		b, err := in.block()
		if err != nil {
			return r, err
		}
		stmts := statements(b, sc.locale)
		switch sec {
		case "event":
			for _, st := range stmts {
				r.Event = append(r.Event, st.text)
			}
		case "conditions", "actions":
			for _, st := range stmts {
				if sec == "conditions" {
					// a condition is a comparison; a bare value is "value == True" (the later editors' short form)
					left, err := s.readExpr(st.text)
					if err != nil {
						return r, fmt.Errorf("workshop text: rule %q: %w", r.Name, err)
					}
					stmt := Stmt{Disabled: st.disabled, Left: left, Op: "=="}
					if c := stmt.Left; c.Call && c.Name == "Compare" && len(c.Args) == 3 {
						stmt.Left, stmt.Op, stmt.Right = c.Args[0], c.Args[1].Name, c.Args[2]
					} else {
						stmt.Right = &Expr{Name: "True"}
					}
					r.Conditions = append(r.Conditions, stmt)
					continue
				}
				left, op, right := splitTop(st.text, assignOps)
				l, err := s.readExpr(left)
				if err != nil {
					return r, fmt.Errorf("workshop text: rule %q: %w", r.Name, err)
				}
				stmt := Stmt{Disabled: st.disabled, Left: l, Op: op}
				if op != "" {
					if stmt.Right, err = s.readExpr(right); err != nil {
						return r, fmt.Errorf("workshop text: rule %q: %w", r.Name, err)
					}
				}
				r.Actions = append(r.Actions, stmt)
			}
		default:
			return r, fmt.Errorf("workshop text: rule %q: section %q", r.Name, sec)
		}
	}
}

var assignOps = []string{"+=", "-=", "*=", "/=", "%=", "^=", "="}

type stmtText struct {
	text     string
	disabled bool
}

// closingQuote is the index of the quote that closes the string t begins with, past escaped ones (\" in a comment: FCMNT's
// README rule, live 2026-11-08, cut there and failed the whole script); -1 for none.
func closingQuote(t string) int {
	for i := 1; i < len(t); i++ {
		switch t[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// statements splits a section on the top-level ';', drops a leading comment string (the editor's per-statement comment) and
// reads the "disabled" prefix.
func statements(b string, locale *textLocale) []stmtText {
	var out []stmtText
	depth, start, inStr := 0, 0, false
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case inStr:
			if c == '\\' {
				i++
			} else if c == '"' {
				inStr = false
			}
		case c == '"':
			inStr = true
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ';' && depth == 0:
			t := strings.TrimSpace(b[start:i])
			start = i + 1
			if strings.HasPrefix(t, "\"") { // "comment" then the statement on the next line
				if end := closingQuote(t); end > 0 && strings.TrimSpace(t[end+1:]) != "" {
					t = strings.TrimSpace(t[end+1:])
				}
			}
			st := stmtText{text: t}
			sc := scanner{s: t}
			if word := sc.word(); sc.pos < len(t) && isBlank(t[sc.pos]) && locale.keyword(word) == "disabled" {
				st = stmtText{text: strings.TrimSpace(t[sc.pos:]), disabled: true}
			}
			out = append(out, st)
		}
	}
	return out
}

// splitTop splits s at the first top-level operator of ops (the longest at a position wins; "==" is never an assignment).
func splitTop(s string, ops []string) (string, string, string) {
	depth, inStr := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inStr:
			if c == '\\' {
				i++
			} else if c == '"' {
				inStr = false
			}
			continue
		case c == '"':
			inStr = true
			continue
		case c == '(' || c == '[':
			depth++
			continue
		case c == ')' || c == ']':
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		for _, op := range ops {
			if !strings.HasPrefix(s[i:], op) {
				continue
			}
			if op == "=" && (strings.HasPrefix(s[i:], "==") || i > 0 && strings.ContainsRune("=!<>", rune(s[i-1]))) {
				continue
			}
			return strings.TrimSpace(s[:i]), op, strings.TrimSpace(s[i+len(op):])
		}
	}
	return strings.TrimSpace(s), "", ""
}

// parseExpr reads one value: the export's call form (Name(args), bare names, numbers, strings, X.Var) and the infix form the
// later editors write (a + b, a == b, !a, a && b, a ? b : c, x[i]), which is read into the catalogue's values by name: Add,
// Subtract, Multiply, Divide, Modulo, Raise To Power, Compare (Args[1] the operator as a bare name), And, Or, Not,
// If-Then-Else, Value In Array. HYPOTHESIS (editor code, not data): the infix-to-value pairs and their precedence (ternary,
// ||, &&, comparison, + -, * / %, ^, unary, postfix) are OverPy's/the editor's documented text form.
func (s *Script) parseExpr(t string) *Expr {
	e, _ := s.readExpr(t)
	return e
}

// maxExprDepth bounds the parser's recursion: each nesting level of a value (a bracket, a call's argument, an index, a "!" or
// "-", a ternary's branch) costs one or two. A crafted code nested a million deep overflowed the goroutine's stack, a fatal
// error no recover catches; real exports stay far below (256 brackets deep is past anything the editor writes).
const maxExprDepth = 512

// readExpr is parseExpr that refuses a value nested past maxExprDepth (an error, so the whole script is refused) instead of
// keeping it whole as an unreadable name.
func (s *Script) readExpr(t string) (*Expr, error) {
	p := &exprParser{s: s, toks: tokenize(t)}
	if len(p.toks) == 0 {
		return &Expr{Name: ""}, nil
	}
	e := p.ternary()
	if p.deep || exprDepth(e) > maxExprDepth { // the second: a chain built without recursing ("1 + 1 + ...", "A.A.A...")
		return nil, fmt.Errorf("a value nested more than %d deep", maxExprDepth)
	}
	if p.pos < len(p.toks) {
		p.err = true
	}
	if p.err {
		return &Expr{Name: strings.Join(strings.Fields(t), " ")}, nil // unreadable: kept whole, so the binder names it
	}
	return e, nil
}

// exprDepth is the depth of e's tree, counted without recursing (the tree is what is being checked).
func exprDepth(e *Expr) int {
	type at struct {
		e     *Expr
		depth int
	}
	deepest, stack := 0, []at{{e, 1}}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.e == nil {
			continue
		}
		deepest = max(deepest, n.depth)
		if n.depth > maxExprDepth {
			return n.depth
		}
		stack = append(stack, at{n.e.Of, n.depth + 1})
		for _, a := range n.e.Args {
			stack = append(stack, at{a, n.depth + 1})
		}
	}
	return deepest
}

type token struct {
	kind byte // 'n' name, '#' number, '"' string, 'o' operator
	text string
	num  float64
}

var operators = []string{"==", "!=", "<=", ">=", "&&", "||", "(", ")", "[", "]", ",", "?", ":", "+", "-", "*", "/", "%", "^", "!", "<", ">", "."}

func isNameByte(c byte) bool { return isLetter(c) || c >= 0x80 }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// tokenize splits a value's text. A name runs over letters, digits, inner spaces and dots ("Event Player", "D.Va"), a '-'
// between letters ("In-World"), a ':' right after a letter ("Soldier: 76") and an apostrophe; its spaces are collapsed.
func tokenize(t string) []token {
	var out []token
	for i := 0; i < len(t); {
		c := t[i]
		switch {
		case isBlank(c):
			i++
		case c == '"':
			j := i + 1
			for j < len(t) && t[j] != '"' {
				if t[j] == '\\' {
					j++
				}
				j++
			}
			raw := t[i:min(j+1, len(t))]
			v, err := strconv.Unquote(raw)
			if err != nil {
				v = strings.Trim(raw, `"`)
			}
			out = append(out, token{kind: '"', text: v})
			i = j + 1
		case isDigit(c) || c == '.' && i+1 < len(t) && isDigit(t[i+1]):
			j := i
			for j < len(t) && (isDigit(t[j]) || t[j] == '.') {
				j++
			}
			v, _ := strconv.ParseFloat(t[i:j], 64)
			out = append(out, token{kind: '#', text: t[i:j], num: v})
			i = j
		case isNameByte(c):
			j := i
			for j < len(t) {
				d := t[j]
				switch {
				case isNameByte(d) || isDigit(d) || isBlank(d) || d == '\'':
				case d == '.' && j+1 < len(t) && (isNameByte(t[j+1]) || isDigit(t[j+1])):
				case d == '-' && j > i && isNameByte(t[j-1]) && j+1 < len(t) && isNameByte(t[j+1]):
				case d == ':' && isNameByte(t[j-1]) && j+1 < len(t) && t[j+1] == ' ':
				default:
					goto done
				}
				j++
			}
		done:
			out = append(out, token{kind: 'n', text: strings.Join(strings.Fields(t[i:j]), " ")})
			i = j
		default:
			op := ""
			for _, o := range operators {
				if strings.HasPrefix(t[i:], o) {
					op = o
					break
				}
			}
			if op == "" {
				op = t[i : i+1]
			}
			out = append(out, token{kind: 'o', text: op})
			i += len(op)
		}
	}
	return out
}

type exprParser struct {
	s     *Script
	toks  []token
	pos   int
	err   bool
	depth int  // the recursion's current nesting (ternary and unary calls)
	deep  bool // depth passed maxExprDepth: the parse stopped
}

// enter counts one nesting level; false past maxExprDepth, where the parse stops (err and deep set, every caller unwinds).
func (p *exprParser) enter() bool {
	p.depth++
	if p.depth > maxExprDepth {
		p.err, p.deep = true, true
		return false
	}
	return true
}

func (p *exprParser) peek(op string) bool {
	return p.pos < len(p.toks) && p.toks[p.pos].kind == 'o' && p.toks[p.pos].text == op
}

func (p *exprParser) eat(op string) bool {
	if p.peek(op) {
		p.pos++
		return true
	}
	return false
}

func callExpr(name string, args ...*Expr) *Expr { return &Expr{Name: name, Call: true, Args: args} }

func (p *exprParser) ternary() *Expr {
	defer func() { p.depth-- }()
	if !p.enter() {
		p.pos = len(p.toks)
		return &Expr{}
	}
	c := p.binary(0)
	if p.eat("?") {
		a := p.ternary()
		if !p.eat(":") {
			p.err = true
		}
		return callExpr("If-Then-Else", c, a, p.ternary())
	}
	return c
}

// infix levels, lowest first: the value each operator is.
var infix = [][]struct{ op, value string }{
	{{"||", "Or"}},
	{{"&&", "And"}},
	{{"==", ""}, {"!=", ""}, {"<=", ""}, {">=", ""}, {"<", ""}, {">", ""}},
	{{"+", "Add"}, {"-", "Subtract"}},
	{{"*", "Multiply"}, {"/", "Divide"}, {"%", "Modulo"}},
	{{"^", "Raise To Power"}},
}

func (p *exprParser) binary(level int) *Expr {
	if level == len(infix) {
		return p.unary()
	}
	left := p.binary(level + 1)
	for {
		matched := false
		for _, o := range infix[level] {
			if p.eat(o.op) {
				right := p.binary(level + 1)
				if o.value == "" {
					left = callExpr("Compare", left, &Expr{Name: o.op}, right)
				} else {
					left = callExpr(o.value, left, right)
				}
				matched = true
				break
			}
		}
		if !matched {
			return left
		}
	}
}

func (p *exprParser) unary() *Expr {
	defer func() { p.depth-- }()
	if !p.enter() {
		p.pos = len(p.toks)
		return &Expr{}
	}
	switch {
	case p.eat("!"):
		return callExpr("Not", p.unary())
	case p.eat("-"):
		e := p.unary()
		if e.Num != nil {
			v := -*e.Num
			return &Expr{Num: &v}
		}
		m := -1.0
		return callExpr("Multiply", e, &Expr{Num: &m})
	}
	return p.postfix(p.primary())
}

func (p *exprParser) postfix(e *Expr) *Expr {
	for {
		switch {
		case p.eat("["):
			i := p.ternary()
			if !p.eat("]") {
				p.err = true
			}
			e = callExpr("Value In Array", e, i)
		case p.peek(".") && p.pos+1 < len(p.toks) && p.toks[p.pos+1].kind == 'n':
			p.pos++
			e = &Expr{Of: e, Var: p.toks[p.pos].text}
			p.pos++
		default:
			return e
		}
	}
}

// compareArg reports whether the next token is a comparison operator standing alone as an argument (followed by , or)).
func (p *exprParser) compareArg() bool {
	if p.pos+1 >= len(p.toks) {
		return false
	}
	t, next := p.toks[p.pos], p.toks[p.pos+1]
	switch t.text {
	case "==", "!=", "<=", ">=", "<", ">":
		return t.kind == 'o' && next.kind == 'o' && (next.text == "," || next.text == ")")
	}
	return false
}

func (p *exprParser) primary() *Expr {
	if p.pos >= len(p.toks) {
		p.err = true
		return &Expr{}
	}
	t := p.toks[p.pos]
	p.pos++
	switch t.kind {
	case '#':
		v := t.num
		return &Expr{Num: &v}
	case '"':
		v := t.text
		return &Expr{Str: &v}
	case 'n':
		if p.eat("(") {
			e := &Expr{Name: t.text, Call: true}
			for !p.eat(")") {
				if p.pos >= len(p.toks) || p.err {
					p.err = true
					return e
				}
				if p.compareArg() {
					// the old export's Compare(x, !=, y): the operator is an argument of its own (2DK1M), read as a bare name
					e.Args = append(e.Args, &Expr{Name: p.toks[p.pos].text})
					p.pos++
				} else {
					e.Args = append(e.Args, p.ternary())
				}
				if !p.eat(",") && !p.peek(")") {
					p.err = true
					return e
				}
			}
			return e
		}
		return p.s.member(t.text)
	case 'o':
		if t.text == "(" {
			e := p.ternary()
			if !p.eat(")") {
				p.err = true
			}
			return e
		}
	}
	p.err = true
	return &Expr{}
}

// member reads "Of.Var" out of a name: the last '.' whose right side is a declared variable (names may hold dots: "D.Va"),
// any name after "Global.", or a default letter name (a variable the export did not declare: A..Z, AA..DX).
// It splits from the right in a loop, not by recursing: a name may be a million dots long.
func (s *Script) member(name string) *Expr {
	var vars []string // the variables read, outermost first
	for more := true; more && len(vars) < maxExprDepth; {
		more = false
		for i := len(name) - 1; i > 0; i-- {
			if name[i] != '.' {
				continue
			}
			left, right := strings.TrimSpace(name[:i]), strings.TrimSpace(name[i+1:])
			if _, letters := defaultVar(right); s.isVar(right) || left == "Global" || letters {
				vars, name, more = append(vars, right), left, true
				break
			}
		}
	}
	e := &Expr{Name: name}
	for i := len(vars) - 1; i >= 0; i-- {
		e = &Expr{Of: e, Var: vars[i]}
	}
	return e
}

func (s *Script) isVar(name string) bool {
	if s.varNames != nil {
		_, ok := s.varNames[name]
		return ok
	}
	for _, m := range []map[int]string{s.GlobalVars, s.PlayerVars} {
		for _, v := range m {
			if v == name {
				return true
			}
		}
	}
	return false
}
