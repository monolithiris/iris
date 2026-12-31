// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

type localizedOpener interface {
	OpenLocalized(guid uint64, locale string) ([]byte, error)
}

type localeNames struct {
	mu          sync.Mutex // guards loaded; a locale's tables are built outside it (localeLoad.once)
	source      Opener
	loaded      map[string]*localeLoad
	grammarOnce sync.Once
	grammar     *textGrammar
	englishOnly bool // the grammar's read panicked: grammar is English's alone
}

// localeLoad is one locale's name tables, built once.
type localeLoad struct {
	once    sync.Once
	aliases *nameAliases
	err     error
}

type nameAliases struct {
	actions, events, values, heroes, extensions map[string]string
	members                                     map[uint64]map[string]string
}

type localizedStrings struct {
	Opener
	local  localizedOpener
	locale string
}

func (s localizedStrings) Open(guid uint64) ([]byte, error) {
	if guid>>48&0xFFF == graphmap.TypeText {
		return s.local.OpenLocalized(guid, s.locale)
	}
	return s.Opener.Open(guid)
}

func (n *Names) aliases(c *Catalogue, store *graph.Store, locale string) (*nameAliases, error) {
	loc := n.locales
	if loc == nil {
		return nil, fmt.Errorf("workshop: no install to read %s text assets from", locale)
	}
	loc.mu.Lock()
	load := loc.loaded[locale]
	if load == nil {
		load = &localeLoad{}
		loc.loaded[locale] = load
	}
	loc.mu.Unlock()
	load.once.Do(func() {
		load.err = fmt.Errorf("workshop: reading the %s names failed", locale) // when it panics: Do runs once
		load.aliases, load.err = n.buildAliases(c, store, loc, locale)
	})
	return load.aliases, load.err
}

// WarmLocales builds every locale's name tables now, so the first text import whose keywords several locales share
// (pickLocale) does not read them under the lobby's lock (MEASURED 2026-12-06: about 40 ms a locale, 0.55 s for all 12).
func (n *Names) WarmLocales(c *Catalogue, store *graph.Store) {
	for _, locale := range textLocales[1:] {
		_, _ = n.aliases(c, store, locale)
	}
}

func (n *Names) buildAliases(c *Catalogue, store *graph.Store, loc *localeNames, locale string) (*nameAliases, error) {
	open, ok := loc.source.(localizedOpener)
	if !ok {
		return nil, fmt.Errorf("workshop: install cannot read %s text assets", locale)
	}
	source := localizedStrings{Opener: loc.source, local: open, locale: locale}
	if _, err := source.Open(0x0DE000000000C7B4); err != nil {
		return nil, fmt.Errorf("workshop: the server needs the client's %s text assets: %w", locale, err)
	}
	a := &nameAliases{
		actions: map[string]string{}, events: map[string]string{}, values: map[string]string{},
		heroes: map[string]string{}, extensions: map[string]string{}, members: map[uint64]map[string]string{0: {}},
	}
	text := func(g uint64) string {
		raw, _ := source.Open(g)
		return strings.Join(strings.Fields(ReadString(raw)), " ")
	}
	for _, set := range []struct {
		entries []Action
		into    map[string]string
	}{{c.Actions, a.actions}, {c.Events, a.events}, {c.Values, a.values}} {
		for _, e := range set.entries {
			addNameAlias(set.into, text(e.Name), n.Text[e.Name])
		}
	}
	for _, member := range c.Members {
		label, canonical := text(member.Name), n.Text[member.Name]
		if a.members[member.Enum] == nil {
			a.members[member.Enum] = map[string]string{}
		}
		addNameAlias(a.members[member.Enum], label, canonical)
		addNameAlias(a.members[0], label, canonical)
		addNameAlias(a.members[member.Enum], strings.ReplaceAll(label, ",", ""), canonical)
		addNameAlias(a.members[0], strings.ReplaceAll(label, ",", ""), canonical)
	}
	for _, e := range c.Extensions {
		addNameAlias(a.extensions, text(e.Name), n.Text[e.Name])
	}
	for _, e := range []struct {
		guid      uint64
		canonical string
		into      map[string]string
	}{
		{0x0DE0000000007819, "Global", a.values},
		{0x0DE000000000B0F9, "Global Variable", a.values},
		{0x0DE000000000B0FD, "Player Variable", a.values},
		{0x0DE000000000B276, "Compare", a.values},
		{0x0DE000000000787C, "Ignore Condition", a.members[0]},
		{0x0DE000000000787D, "Abort When False", a.members[0]},
		{0x0DE000000000787E, "Restart When True", a.members[0]},
		{0x0DE0000000010025, "Restart Rule", a.members[0]},
		{0x0DE0000000010026, "Do Nothing", a.members[0]},
	} {
		addNameAlias(e.into, text(e.guid), e.canonical)
	}
	if reg, err := schema.Builtin(); err == nil {
		mapper := graphmap.NewMapper(reg)
		for _, g := range store.BodyGUIDs() {
			b := store.Bodies()[g]
			if b.Hero != 0 && b.Name != "" {
				addNameAlias(a.heroes, mapper.HeroName(openOnly{source}, b.Hero), b.Name)
			}
		}
	}
	return a, nil
}

func addNameAlias(aliases map[string]string, label, canonical string) {
	key := nameAliasKey(label)
	if key != "" && canonical != "" && aliases[key] == "" {
		aliases[key] = canonical
	}
}

func nameAliasKey(label string) string {
	return strings.ToLower(strings.Join(strings.Fields(label), " "))
}

func knownName(aliases map[string]string, label string) string {
	if name := aliases[nameAliasKey(label)]; name != "" {
		return name
	}
	return label
}

// ResolveTextNames converts editor labels to the names used by the executor and the rule tree.
func (n *Names) ResolveTextNames(c *Catalogue, store *graph.Store, s *Script) error {
	return n.resolveTextNames(c, store, s, false)
}

// pickLocale breaks a tie between the locales whose headings the text matches equally (localeOptions; the first is the
// scanner's best) by the names each translates: the locale whose labels translate most of the text's names, the first on a
// tie or when none does. A locale without text assets translates none.
func (n *Names) pickLocale(c *Catalogue, store *graph.Store, s *Script) int {
	options := s.localeOptions()
	best, most := options[0], 0
	for _, locale := range options {
		if locale == 0 {
			continue
		}
		a, err := n.aliases(c, store, textLocales[locale])
		if err != nil {
			continue
		}
		if hits := a.translated(s); hits > most {
			best, most = locale, hits
		}
	}
	return best
}

// translated counts the text's event and expression labels the locale's names translate to another name.
func (a *nameAliases) translated(s *Script) int {
	hits := 0
	count := func(label string) {
		key := nameAliasKey(label)
		for _, m := range []map[string]string{a.actions, a.events, a.values, a.heroes, a.members[0]} {
			if name := m[key]; name != "" && name != label {
				hits++
				return
			}
		}
	}
	var walk func(*Expr)
	walk = func(e *Expr) {
		if e == nil || e.Num != nil || e.Str != nil {
			return
		}
		if e.Of != nil {
			walk(e.Of)
			return
		}
		count(e.Name)
		for _, arg := range e.Args {
			walk(arg)
		}
	}
	for _, r := range s.Rules {
		for _, label := range r.Event {
			count(label)
		}
		for _, st := range append(slices.Clone(r.Conditions), r.Actions...) {
			walk(st.Left)
			walk(st.Right)
		}
	}
	return hits
}

func (n *Names) resolveTextNames(c *Catalogue, store *graph.Store, s *Script, captureLabels bool) error {
	s.localeMask = 0
	if s.locale == 0 || len(s.Rules) == 0 {
		return nil
	}
	dialect := n.textGrammar().dialects[s.locale]
	a, err := n.aliases(c, store, textLocales[s.locale])
	if err != nil {
		return err
	}
	for i, name := range s.Extensions {
		s.Extensions[i] = knownName(a.extensions, name)
	}
	for i := range s.Rules {
		r := &s.Rules[i]
		if len(r.Event) > 0 {
			r.Event[0] = knownName(a.events, r.Event[0])
			if len(r.Event) > 1 && r.Event[0] != "Subroutine" {
				if strings.EqualFold(r.Event[1], dialect.all) {
					r.Event[1] = "All"
				} else {
					r.Event[1] = knownName(a.members[0], r.Event[1])
				}
			}
			if len(r.Event) > 2 {
				player := r.Event[2]
				if strings.EqualFold(player, dialect.all) {
					player = "All"
				}
				r.Event[2] = knownName(a.heroes, slotFilter(player, dialect.slot))
			}
		}
		for j := range r.Conditions {
			st := &r.Conditions[j]
			a.resolveExpr(c, n, st.Left, false, 0, captureLabels)
			a.resolveExpr(c, n, st.Right, false, 0, captureLabels)
			if e := st.Left; e.Call && e.Name == "Compare" && len(e.Args) == 3 && st.Op == "==" && st.Right.Name == "True" {
				st.Left, st.Op, st.Right = e.Args[0], e.Args[1].Name, e.Args[2]
			}
		}
		for j := range r.Actions {
			st := &r.Actions[j]
			a.resolveExpr(c, n, st.Left, st.Op == "", 0, captureLabels)
			a.resolveExpr(c, n, st.Right, false, 0, captureLabels)
		}
	}
	s.locale = 0
	return nil
}

func (a *nameAliases) resolveExpr(c *Catalogue, n *Names, e *Expr, action bool, enum uint64, captureLabels bool) {
	if e == nil || e.Num != nil || e.Str != nil {
		return
	}
	if e.Of != nil {
		a.resolveExpr(c, n, e.Of, false, 0, captureLabels)
		return
	}
	if captureLabels && e.authoredName == "" {
		e.authoredName = e.Name
	}
	var params []Param
	switch {
	case action:
		e.Name = knownName(a.actions, e.Name)
		if i, ok := n.Actions[e.Name]; ok {
			params = c.Actions[i].Params
		}
	case e.Call:
		e.Name = knownName(a.values, e.Name)
		if i, ok := n.Values[e.Name]; ok {
			params = c.Values[i].Params
		}
	default:
		name := knownName(a.members[enum], e.Name)
		if name == e.Name {
			name = knownName(a.members[0], e.Name)
		}
		if name == e.Name {
			name = knownName(a.values, e.Name)
		}
		e.Name = name
	}
	for i, arg := range e.Args {
		var param Param
		if i < len(params) {
			param = params[i]
		}
		switch {
		case param.Class == "STUCGLogicVariable", param.Class == "STUCGLogicSubroutine":
		case e.Name == "Global Variable" && i == 0, e.Name == "Player Variable" && i == 1:
		case e.Name == "Hero" && !arg.Call && arg.Of == nil:
			arg.Name = knownName(a.heroes, arg.Name)
		case param.Class == EnumParam:
			a.resolveExpr(c, n, arg, false, param.Type, captureLabels)
		default:
			a.resolveExpr(c, n, arg, false, 0, captureLabels)
		}
	}
}
