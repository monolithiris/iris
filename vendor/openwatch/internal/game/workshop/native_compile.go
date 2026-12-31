// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

const (
	nativeIdentifierType = 0x0D80000000000000
	nativeHeroType       = 0x02E0000000000000
)

// CompileNative binds the editor's rule tree to the same executor used for text exports.
func CompileNative(store *graph.Store, vn *expr.Names, script *NativeScript) (*Executor, *Names, *Coverage, error) {
	if script == nil || script.Tree == nil {
		return nil, nil, nil, fmt.Errorf("workshop: native rule tree missing")
	}
	if store == nil {
		return nil, nil, nil, fmt.Errorf("workshop: native catalogue missing")
	}
	cat, err := LoadCatalogue(store)
	if err != nil {
		return nil, nil, nil, err
	}
	names := nativeCatalogueNames(cat)
	if script.Prepared != nil {
		return compilePrepared(cat, store, names, vn, script)
	}
	n := nativeDecoder{cat: cat, values: map[uint32]Action{}, actions: map[int]string{}, events: map[int]string{},
		heroes: map[string]uint64{}, script: script,
		names: names}
	for _, body := range store.Bodies() {
		if body.Hero != 0 {
			n.heroes[strconv.FormatUint(body.Hero, 16)] = body.Hero
		}
	}
	for name, index := range names.Events {
		n.events[index] = name
	}
	for name, index := range names.Actions {
		n.actions[index] = name
	}
	for _, v := range cat.Values {
		id := uint32(v.ID)
		if id == 0 || v.ID != nativeIdentifierType|uint64(id) {
			return nil, nil, nil, fmt.Errorf("workshop: unexpected value identifier %016X in native catalogue", v.ID)
		}
		if _, exists := n.values[id]; exists {
			return nil, nil, nil, fmt.Errorf("workshop: duplicate native value identifier %08X", id)
		}
		n.values[id] = v
	}
	slots := make(map[int]string, 128)
	for slot := 0; slot < 128; slot++ {
		slots[slot] = strconv.Itoa(slot)
	}
	s := &Script{GlobalVars: slots, PlayerVars: slots}
	for i, r := range script.Tree.Rules {
		if r.Disabled {
			continue
		}
		rule, err := n.rule(r)
		if err != nil {
			return nil, n.names, nil, fmt.Errorf("workshop: native rule %d %q: %w", i+1, r.Name, err)
		}
		s.Rules = append(s.Rules, rule)
	}
	x, coverage, err := compile(cat, store, n.names, vn, s, n.heroes)
	if err != nil {
		return nil, n.names, coverage, err
	}
	if len(coverage.NotBound) != 0 {
		for _, r := range s.Rules {
			if reason, failed := coverage.NotBound[r.Name]; failed {
				return nil, n.names, coverage, fmt.Errorf("workshop: native rule %q: %s", r.Name, reason)
			}
		}
	}
	for _, r := range x.Rules {
		for _, a := range r.Actions {
			spec := cat.Actions[a.Action]
			if a.Flow.Kind == FlowNone && store.Graph(spec.Graph) == nil {
				return nil, n.names, coverage, fmt.Errorf("workshop: native rule %q: action %d graph %04X missing", r.Name, a.Action, spec.Graph)
			}
		}
	}
	x.nativeSettings = script.Workshop
	return x, n.names, coverage, nil
}

func nativeCatalogueNames(cat *Catalogue) *Names {
	names := &Names{Actions: map[string]int{}, Events: map[string]int{}, Values: map[string]int{}, Members: map[string][]Member{}}
	for _, event := range cat.Events {
		if name := nativeEventNames[uint32(event.Name)]; name != "" {
			names.Events[name] = event.Index
		}
	}
	for _, action := range cat.Actions {
		name := nativeActionNames[uint32(action.Name)]
		if name == "" {
			name = fmt.Sprintf("Action %d", action.Index)
		}
		names.Actions[name] = action.Index
	}
	for _, value := range cat.Values {
		if name := nativeValueNames[uint32(value.ID)]; name != "" {
			names.Values[name] = value.Index
		}
	}
	for _, member := range cat.Members {
		if name := nativeMemberName(member.ID); name != "" {
			names.Members[name] = append(names.Members[name], member)
		}
	}
	return names
}

// nativeMemberName is the name of an enum's own choice; an extension's effect (an asset, not a .0D8 identifier) has none here.
func nativeMemberName(id uint64) string {
	if id != nativeIdentifierType|uint64(uint32(id)) {
		return ""
	}
	return nativeMemberNames[uint32(id)]
}

type nativeDecoder struct {
	cat     *Catalogue
	names   *Names
	actions map[int]string
	events  map[int]string
	values  map[uint32]Action
	heroes  map[string]uint64
	script  *NativeScript
}

func (n nativeDecoder) rule(r TreeRule) (TextRule, error) {
	event := n.events[int(r.Event.Event)]
	if event == "" {
		return TextRule{}, fmt.Errorf("event index %d is outside the 1.74 catalogue", r.Event.Event)
	}
	rule := TextRule{Name: r.Name, Event: []string{event}}
	switch event {
	case "Ongoing - Global":
		// Global events have no team or player parameters.
	case "Subroutine":
		sub, err := n.subroutine(uint64(r.Event.Player))
		if err != nil {
			return TextRule{}, err
		}
		rule.Event = append(rule.Event, sub)
	default:
		if r.Event.Team < 0 || r.Event.Team > 2 || r.Event.Player < -1 || r.Event.Player > 11 {
			return TextRule{}, fmt.Errorf("invalid event %d filter (team %d, player %d)", r.Event.Event, r.Event.Team, r.Event.Player)
		}
		team, player := [...]string{"All", "Team 1", "Team 2"}[r.Event.Team], "All"
		switch {
		case r.Event.ID != 0:
			player = strconv.FormatUint(r.Event.ID, 16)
			if n.heroes[player] == 0 || r.Event.Player != -1 {
				return TextRule{}, fmt.Errorf("invalid hero filter %016X for player filter %d", r.Event.ID, r.Event.Player)
			}
		case r.Event.Player >= 0:
			player = fmt.Sprintf("Slot %d", r.Event.Player)
		}
		rule.Event = append(rule.Event, team, player)
	}
	for i, c := range r.Conditions {
		if c.Disabled {
			continue
		}
		if int(c.Index) != n.cat.Condition.Index {
			return TextRule{}, fmt.Errorf("condition %d index %d is outside the catalogue", i+1, c.Index)
		}
		args, err := n.arguments(n.cat.Condition, c.Nodes)
		if err != nil {
			return TextRule{}, fmt.Errorf("condition %d: %w", i+1, err)
		}
		if len(args) != 3 {
			return TextRule{}, fmt.Errorf("condition %d: expected left operand, operator and right operand", i+1)
		}
		rule.Conditions = append(rule.Conditions, Stmt{Left: args[0], Op: args[1].Name, Right: args[2]})
	}
	for i, a := range r.Actions {
		if a.Disabled {
			continue
		}
		index := int(a.Index)
		name := n.actions[index]
		if name == "" {
			return TextRule{}, fmt.Errorf("action %d index %d is outside the catalogue", i+1, a.Index)
		}
		args, err := n.arguments(n.cat.Actions[index], a.Nodes)
		if err != nil {
			return TextRule{}, fmt.Errorf("action %d (index %d): %w", i+1, a.Index, err)
		}
		rule.Actions = append(rule.Actions, Stmt{Left: &Expr{Name: name, Call: true, Args: args}})
	}
	return rule, nil
}

func (n nativeDecoder) arguments(a Action, nodes []TreeNode) ([]*Expr, error) {
	if len(nodes) != len(a.Params) {
		return nil, fmt.Errorf("have %d parameter nodes, need %d", len(nodes), len(a.Params))
	}
	args := make([]*Expr, len(nodes))
	for i, node := range nodes {
		stream := nativeStream{words: node.Stream, strings: node.Strings}
		p := a.Params[i]
		var err error
		switch nativeParamKind(p.Class) {
		case nativeValue:
			args[i], err = n.value(uint64(uint32(node.ValueIndex)), &stream, 0)
		case nativeString:
			if len(node.Strings) == 1 {
				args[i] = &Expr{Str: &node.Strings[0]}
			} else {
				err = fmt.Errorf("root string has %d strings, need one", len(node.Strings))
			}
		case nativeVariable, nativeOperator, nativeSub, nativeWait:
			args[i], err = n.literal(p, uint64(node.A), &stream)
		default:
			args[i], err = n.literal(p, node.Value, &stream)
		}
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i+1, err)
		}
		if len(stream.words) != 0 {
			return nil, fmt.Errorf("parameter %d: %d unused stream words", i+1, len(stream.words))
		}
	}
	return args, nil
}

// The parameter classes use the tags returned by 1.74's.
const (
	nativeTeam     = 1
	nativeHero     = 3
	nativeBool     = 4
	nativeInt      = 5
	nativeFloat    = 6
	nativeVariable = 8
	nativeString   = 11
	nativeValue    = 12
	nativeEnum     = 13
	nativeCanned   = 14
	nativeOperator = 15
	nativeArray    = 16
	nativeMap      = 17
	nativeMode     = 18
	nativeSub      = 19
	nativeButton   = 20
	nativeWait     = 255 // The wait behavior is a root-only selector.
)

func nativeParamKind(class string) uint64 {
	switch class {
	case "STUCGLogicTeam":
		return nativeTeam
	case "STUCGLogicHero":
		return nativeHero
	case "STUCGLogicBool":
		return nativeBool
	case "STUCGLogicInt":
		return nativeInt
	case "STUCGLogicFloat":
		return nativeFloat
	case "STUCGLogicVariable":
		return nativeVariable
	case "STUCGLogicString":
		return nativeString
	case typedValue, "STUCGLogicParamValueObject":
		return nativeValue
	case EnumParam:
		return nativeEnum
	case "STUCGLogicParamCannedString":
		return nativeCanned
	case "STUCGLogicOperator":
		return nativeOperator
	case "STUCGLogicParamArray":
		return nativeArray
	case "STUCGLogicMap":
		return nativeMap
	case "STUCGLogicGameMode":
		return nativeMode
	case "STUCGLogicSubroutine":
		return nativeSub
	case "STUCGLogicButton":
		return nativeButton
	case "STUCGLogicWaitBehavior":
		return nativeWait
	}
	return 0
}

type nativeStream struct {
	words   []uint64
	strings []string
}

func (s *nativeStream) take() (uint64, error) {
	if len(s.words) == 0 {
		return 0, fmt.Errorf("truncated value stream")
	}
	word := s.words[0]
	s.words = s.words[1:]
	return word, nil
}

func (n nativeDecoder) value(id uint64, stream *nativeStream, depth int) (*Expr, error) {
	if depth >= 64 {
		return nil, fmt.Errorf("value stream exceeds nesting limit")
	}
	i := uint32(id)
	a, known := n.values[i]
	if !known || (id != uint64(i) && id != a.ID) {
		return nil, fmt.Errorf("unknown value identifier %016X", id)
	}
	name := nativeValueNames[i]
	args := make([]*Expr, len(a.Params))
	for i, p := range a.Params {
		arg, err := n.argument(p, stream, depth+1)
		if err != nil {
			return nil, fmt.Errorf("value %04X argument %d: %w", uint32(a.ID), i+1, err)
		}
		args[i] = arg
	}
	switch name {
	case "Number", "Array":
		if len(args) == 1 {
			return args[0], nil
		}
		return nil, fmt.Errorf("value %04X has %d parameters, need one", i, len(args))
	case "Current Map":
		return &Expr{Name: name, bound: nativeMapOrMode{}}, nil
	case "Current Game Mode":
		return &Expr{Name: name, bound: nativeMapOrMode{mode: true}}, nil
	}
	if builtins[name] == nil && lazyBuiltins[name] == nil && len(a.Params) == 1 {
		switch nativeParamKind(a.Params[0].Class) {
		case nativeEnum, nativeButton, nativeTeam, nativeHero, nativeMap, nativeMode:
			return args[0], nil
		}
	}
	if strings.HasPrefix(name, "Workshop Setting ") {
		// The first native parameter is the hidden setting index.
		if len(args) < 2 || !a.Params[0].Hidden {
			return nil, fmt.Errorf("value %04X has no hidden settings index", i)
		}
		args = args[1:]
	}
	if builtins[name] == nil && lazyBuiltins[name] == nil && name != "Global Variable" && name != "Player Variable" {
		return nil, fmt.Errorf("value %04X is unsupported", i)
	}
	return &Expr{Name: name, Call: true, Args: args}, nil
}

func (n nativeDecoder) argument(p Param, stream *nativeStream, depth int) (*Expr, error) {
	kind := nativeParamKind(p.Class)
	if kind == 0 {
		return nil, fmt.Errorf("unsupported parameter class %s", p.Class)
	}
	tag, err := stream.take()
	if err != nil {
		return nil, err
	}
	if tag != kind {
		return nil, fmt.Errorf("tag %d, want %d for %s", tag, kind, p.Class)
	}
	word, err := stream.take()
	if err != nil {
		return nil, err
	}
	switch kind {
	case nativeValue:
		return n.value(word, stream, depth)
	case nativeArray:
		if word > 1000 || word > uint64(len(stream.words)/2) {
			return nil, fmt.Errorf("invalid array item count %d", word)
		}
		args := make([]*Expr, 0, int(word))
		for range word {
			item, err := n.argument(Param{Class: typedValue}, stream, depth+1)
			if err != nil {
				return nil, err
			}
			args = append(args, item)
		}
		return &Expr{Name: "Array", Call: true, Args: args}, nil
	case nativeHero:
		// reads the hero GUID from the second payload word.
		word, err = stream.take()
		if err != nil {
			return nil, err
		}
	}
	return n.literal(p, word, stream)
}

func (n nativeDecoder) literal(p Param, value uint64, stream *nativeStream) (*Expr, error) {
	switch nativeParamKind(p.Class) {
	case nativeBool:
		if value <= 1 {
			return &Expr{bound: Literal{V: value == 1}}, nil
		}
	case nativeInt:
		if value == uint64(uint32(value)) || value == uint64(int64(int32(value))) {
			number := float64(int32(value))
			return &Expr{Num: &number}, nil
		}
	case nativeFloat:
		if value <= math.MaxUint32 {
			number := float64(math.Float32frombits(uint32(value)))
			if !math.IsNaN(number) && !math.IsInf(number, 0) {
				return &Expr{Num: &number}, nil
			}
		}
	case nativeVariable:
		if value < 128 {
			return &Expr{Name: strconv.FormatUint(value, 10)}, nil
		}
	case nativeOperator:
		// selects these comparison tokens by ordinal.
		ops := [...]string{"==", "!=", "<", "<=", ">", ">="}
		if value < uint64(len(ops)) {
			return &Expr{Name: ops[value]}, nil
		}
		return nil, fmt.Errorf("invalid comparison operator %d", value)
	case nativeWait:
		options := [...]string{"Ignore Condition", "Abort When False", "Restart When True"}
		if value < uint64(len(options)) {
			return &Expr{Name: options[value]}, nil
		}
	case nativeString:
		if value < uint64(len(stream.strings)) {
			return &Expr{Str: &stream.strings[value]}, nil
		}
		return nil, fmt.Errorf("string index %d outside the node's string table", value)
	case nativeCanned:
		text, err := n.canned(value)
		if err != nil {
			return nil, err
		}
		return &Expr{Str: &text}, nil
	case nativeEnum, nativeButton:
		return n.member(p, value)
	case nativeTeam:
		if value <= 2 {
			return n.member(p, nativeIdentifierType|uint64(0x4D4E+value))
		}
	case nativeHero:
		if n.heroes[strconv.FormatUint(value, 16)] != 0 {
			return &Expr{bound: Literal{V: expr.Asset{GUID: value}}}, nil
		}
	case nativeMap:
		// The client's editor sends the map's header or the map itself (#796); Current Map is the header (nativeMapOrMode).
		if t := value & 0xFFF0000000000000; t == guidname.TypeMapHeader || t == guidname.TypeMap {
			return &Expr{bound: Literal{V: expr.Asset{GUID: guidname.TypeMapHeader | value&0xFFFFFFFF}}}, nil
		}
	case nativeMode:
		if value&0xFFF0000000000000 == guidname.TypeMode {
			return &Expr{bound: Literal{V: expr.Asset{GUID: value}}}, nil
		}
	case nativeSub:
		name, err := n.subroutine(value)
		if err != nil {
			return nil, err
		}
		return &Expr{Name: name}, nil
	default:
		return nil, fmt.Errorf("unsupported parameter class %s", p.Class)
	}
	return nil, fmt.Errorf("invalid %s payload %016X", p.Class, value)
}

type nativeMapOrMode struct{ mode bool }

func (v nativeMapOrMode) Eval(ev Event) expr.Value {
	m, ok := ev.Match.(interface{ MapAndMode() (uint64, uint64) })
	if !ok {
		return expr.Asset{}
	}
	mapGUID, modeGUID := m.MapAndMode()
	if v.mode {
		return expr.Asset{GUID: modeGUID}
	}
	if mapGUID == 0 {
		return expr.Asset{}
	}
	return expr.Asset{GUID: guidname.TypeMapHeader | (mapGUID & 0xFFFFFFFF)}
}

// canned is the text of a built-in string: kept with the script, or read now from the install and kept.
func (n nativeDecoder) canned(index uint64) (string, error) {
	if text, ok := n.script.Canned[index]; ok {
		return text, nil
	}
	if index >= uint64(len(n.cat.Canned)) {
		return "", fmt.Errorf("canned string index %d outside the catalogue", index)
	}
	if n.script.Text == nil {
		return "", fmt.Errorf("canned string index %d requires localized text", index)
	}
	text, err := n.script.Text(n.cat.Canned[index])
	if err != nil {
		return "", err
	}
	if n.script.Canned == nil {
		n.script.Canned = map[uint64]string{}
	}
	n.script.Canned[index] = text
	return text, nil
}

func (n nativeDecoder) subroutine(value uint64) (string, error) {
	if value < maxSubroutines && (value < 8 || n.script.Subroutines[int(value)] != "") {
		return strconv.FormatUint(value, 10), nil
	}
	return "", fmt.Errorf("invalid or undeclared subroutine slot %d", value)
}

func (n nativeDecoder) member(p Param, value uint64) (*Expr, error) {
	id := nativeIdentifierType | uint64(uint32(value))
	enum := p.Type
	switch nativeParamKind(p.Class) {
	case nativeButton:
		enum = nativeIdentifierType | 0x4A39
	case nativeTeam:
		enum = nativeIdentifierType | 0x4D4D
	}
	if value != uint64(uint32(value)) {
		id = value
	}
	for _, m := range n.cat.Members {
		if m.ID == id && (enum == 0 || m.Enum == enum) {
			return &Expr{Name: nativeMemberName(id), bound: Literal{V: expr.Asset{GUID: id}}}, nil
		}
	}
	return nil, fmt.Errorf("unknown %s member %016X (enum %016X)", p.Class, value, enum)
}
