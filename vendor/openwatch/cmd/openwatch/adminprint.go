// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
)

// formatReply writes an act's result for a person; false for a result that is printed as its JSON. The results of players, bots
// and match.snapshot stay JSON, because the test tools read them.
func formatReply(act string, result json.RawMessage) (string, bool) {
	if text, ok := formatMapReply(act, result); ok {
		return text, true
	}
	var sentence *string
	if json.Unmarshal(result, &sentence) == nil && sentence != nil {
		return *sentence, true
	}
	var change struct{ Message, Warning, Note string }
	if json.Unmarshal(result, &change) == nil && change.Message != "" {
		text := change.Message
		if change.Warning != "" {
			text += "\nwarning: " + change.Warning
		}
		if change.Note != "" {
			text += "\n" + change.Note
		}
		return text, true
	}
	if write := writers[act]; write != nil {
		return write(result)
	}
	return "", false
}

// writers have the acts whose result has a short form.
var writers = map[string]func(json.RawMessage) (string, bool){
	"acts":     writer(writeActs),
	"arcade":   writer(writeArcade),
	"card":     writer(writeCard),
	"changes":  writer(writeChanges),
	"items":    writer(writeItems),
	"log.tail": writer(writeLog),
	"maps":     writer(writeMaps),
	"match":    writer(writeMatch),
	"season":   writer(writeSeason),
}

func writer[T any](write func(b *strings.Builder, reply T)) func(json.RawMessage) (string, bool) {
	return func(result json.RawMessage) (string, bool) {
		var reply T
		if json.Unmarshal(result, &reply) != nil {
			return "", false
		}
		var b strings.Builder
		write(&b, reply)
		return strings.TrimSuffix(b.String(), "\n"), true
	}
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

type actsText struct {
	Acts []struct {
		Name, About string
		Audited     bool
		Args        []struct {
			Name     string
			Optional bool
		}
	}
}

func writeActs(b *strings.Builder, r actsText) {
	for _, a := range r.Acts {
		mark := " "
		if a.Audited {
			mark = "*"
		}
		fmt.Fprintf(b, "%s %s", mark, a.Name)
		for _, arg := range a.Args {
			if arg.Optional {
				fmt.Fprintf(b, " [%s]", arg.Name)
			} else {
				fmt.Fprintf(b, " %s", arg.Name)
			}
		}
		fmt.Fprintf(b, "\n      %s\n", a.About)
	}
	b.WriteString("* changes something, and is written to the audit log. Arguments in [ ] may be left out.\n")
}

type cardText struct {
	Card    string
	Name    string
	PairsOn int `json:"pairs_on"`
	Pairs   int
}

func (c cardText) line() string {
	return fmt.Sprintf("%s  %s: %d of %d pairs of a map and a mode are on", c.Card, cmp.Or(c.Name, "(no name)"), c.PairsOn, c.Pairs)
}

type cardReplyText struct {
	Cards []cardText // without a card, or all
	Card  cardText
	Pairs []struct {
		Map, Mode string
		MapName   string `json:"map_name"`
		ModeName  string `json:"mode_name"`
		On        bool
		Why       string
	}
}

func writeCard(b *strings.Builder, r cardReplyText) {
	if r.Card.Card == "" {
		for _, c := range r.Cards {
			fmt.Fprintln(b, c.line())
		}
		return
	}
	fmt.Fprintln(b, r.Card.line())
	for _, p := range r.Pairs {
		fmt.Fprintf(b, "  %-3s  %s (%s)  %s", onOff(p.On), p.MapName, p.Map, p.ModeName)
		if p.Mode != "" {
			fmt.Fprintf(b, " (%s)", p.Mode)
		}
		if p.Why != "" {
			fmt.Fprintf(b, "  cannot be played: %s", p.Why)
		}
		b.WriteByte('\n')
	}
}

// matchText is the result of match, and a part of that of changes.
type matchText struct {
	PlayersToStart int `json:"players_to_start"`
	Cards          []struct {
		Card, Name     string
		PlayersToStart int  `json:"players_to_start"`
		FillRunning    bool `json:"fill_running"`
		PairsChanged   bool `json:"pairs_changed"` // of changes alone
	}
}

func writeMatch(b *strings.Builder, r matchText) {
	number := fmt.Sprintf("%d", r.PlayersToStart)
	if r.PlayersToStart == 0 {
		number = "0, which means full teams"
	}
	fmt.Fprintf(b, "players that start a match: %s\n", number)
	for _, c := range r.Cards {
		own := "the number above"
		if c.PlayersToStart != 0 {
			own = fmt.Sprint(c.PlayersToStart)
		}
		fmt.Fprintf(b, "  %s  %s: players to start %s; joining running matches %s", c.Card, c.Name, own, onOff(c.FillRunning))
		if c.PairsChanged {
			b.WriteString("; its maps and modes are changed (card CARD lists them)")
		}
		b.WriteByte('\n')
	}
}

type changesText struct {
	matchText
	ForcedMap *struct {
		Map, Name  string
		CannotPlay []struct{ Name string } `json:"cannot_play"`
	} `json:"forced_map"`
	Settings []struct{ Name, Value string }
	Arcade   []struct {
		Slot        int
		Group, Name string
	}
	Season     int  `json:"competitive_season"`
	LoginLimit *int `json:"login_limit"`
}

func writeChanges(b *strings.Builder, r changesText) {
	writeMatch(b, r.matchText)
	if m := r.ForcedMap; m != nil {
		fmt.Fprintf(b, "forced map: %s (%s)\n", m.Name, m.Map)
		if len(m.CannotPlay) > 0 {
			names := make([]string, len(m.CannotPlay))
			for i, c := range m.CannotPlay {
				names[i] = c.Name
			}
			fmt.Fprintf(b, "  cards that cannot play it and keep their own maps: %s\n", strings.Join(names, ", "))
		}
	}
	for _, s := range r.Settings {
		fmt.Fprintf(b, "setting %s = %s\n", s.Name, s.Value)
	}
	for _, a := range r.Arcade {
		shows := "nothing"
		if a.Group != "" {
			shows = fmt.Sprintf("%s (%s)", a.Name, a.Group)
		}
		fmt.Fprintf(b, "Arcade slot %d shows %s\n", a.Slot, shows)
	}
	if r.Season != 0 {
		fmt.Fprintf(b, "competitive season %d\n", r.Season)
	}
	if r.LoginLimit != nil {
		limit := fmt.Sprint(*r.LoginLimit)
		if *r.LoginLimit == 0 {
			limit = "none"
		}
		fmt.Fprintf(b, "login limit: %s\n", limit)
	}
}

type seasonText struct {
	Season struct {
		Season int
		Card   struct {
			Card string
			Name struct{ Text string }
		}
		PlaysWhy string `json:"plays_why"`
	}
	Default int
	Install string
	Choices []struct {
		Season       int
		Name, Record string
		Current      bool
	}
}

func writeSeason(b *strings.Builder, r seasonText) {
	fmt.Fprintf(b, "competitive season %d runs: card %s", r.Season.Season, r.Season.Card.Card)
	if name := r.Season.Card.Name.Text; name != "" {
		fmt.Fprintf(b, ", %s", name)
	}
	fmt.Fprintf(b, " (the default is season %d)\n", r.Default)
	if r.Season.PlaysWhy != "" {
		fmt.Fprintf(b, "no match can be made for it: %s\n", r.Season.PlaysWhy)
	}
	if r.Install != "" {
		fmt.Fprintf(b, "the game install could not be read: %s\n", r.Install)
	}
	for _, c := range r.Choices {
		mark, hint := " ", ""
		if c.Current {
			mark = "*"
		}
		if c.Record == "none" {
			hint = " (cannot be chosen)"
		}
		fmt.Fprintf(b, "%s %3d  %-28s record: %s%s\n", mark, c.Season, c.Name, c.Record, hint)
	}
	b.WriteString("* runs now\n")
}

type arcadeText struct {
	Account, Event string
	Slots          []struct {
		Slot       int
		Name       string
		Group      string
		Cards      []struct{}
		Why, Event string
		Own        *struct{ Name string }
		Plays      bool
		PlaysWhy   string `json:"plays_why"`
	}
	Candidates []struct {
		Name, Source string
		Cards        []string
		Available    bool
		Why          string
		Slot         int
	}
}

func writeArcade(b *strings.Builder, r arcadeText) {
	fmt.Fprintf(b, "the Arcade of %s, event %s\n", r.Account, r.Event)
	for _, s := range r.Slots {
		what := "nothing"
		if s.Group != "" {
			what = fmt.Sprintf("%s (cards: %d)", s.Name, len(s.Cards))
		}
		why := s.Why
		if s.Event != "" {
			why += " " + s.Event
		}
		fmt.Fprintf(b, "  %d  %s  [%s]", s.Slot, what, why)
		if s.Own != nil {
			fmt.Fprintf(b, "  the game itself would show %s", s.Own.Name)
		}
		if s.PlaysWhy != "" && !s.Plays {
			fmt.Fprintf(b, "  no match can be made: %s", s.PlaysWhy)
		}
		b.WriteByte('\n')
	}
	b.WriteString("groups that arcade-set can show:\n")
	single := 0
	for _, c := range r.Candidates {
		if c.Source == "card" {
			single++
			continue
		}
		fmt.Fprintf(b, "  %s  [%s]  cards: %d", c.Name, c.Source, len(c.Cards))
		switch {
		case c.Slot != 0:
			fmt.Fprintf(b, "  in slot %d", c.Slot)
		case !c.Available:
			fmt.Fprintf(b, "  not available: %s", c.Why)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(b, "and %d single cards: openwatch admin card lists them, and arcade --fields all prints everything\n", single)
}

type itemsText struct {
	Account string
	Total   int
	Owned   *int
	Groups  []struct {
		Name  string
		Kinds []struct {
			Kind  string
			Items []struct {
				GUID, Name, Rarity string
				Owned              *bool
			}
		}
	}
	NamesError string `json:"names_error"`
}

func writeItems(b *strings.Builder, r itemsText) {
	for _, g := range r.Groups {
		fmt.Fprintln(b, g.Name)
		for _, k := range g.Kinds {
			fmt.Fprintf(b, "  %s\n", k.Kind)
			for _, i := range k.Items {
				fmt.Fprintf(b, "    %s  %-9s  %s", i.GUID, i.Rarity, i.Name)
				if i.Owned != nil && *i.Owned {
					b.WriteString("  (owned)")
				}
				b.WriteByte('\n')
			}
		}
	}
	fmt.Fprintf(b, "%d items", r.Total)
	if r.Owned != nil {
		fmt.Fprintf(b, ", %s owns %d of them", r.Account, *r.Owned)
	}
	b.WriteByte('\n')
	if r.NamesError != "" {
		fmt.Fprintf(b, "the items have no names, because the game install could not be read: %s\n", r.NamesError)
	}
}

type logText struct {
	Lines []struct{ Time, Level, Text string }
}

func writeLog(b *strings.Builder, r logText) {
	for _, l := range r.Lines {
		if l.Time != "" {
			b.WriteString(l.Time + " ")
		}
		if l.Level == "warn" {
			b.WriteString("! ")
		}
		fmt.Fprintln(b, l.Text)
	}
}

type mapsText struct {
	Maps []struct{ GUID, Name string }
}

func writeMaps(b *strings.Builder, r mapsText) {
	for _, m := range r.Maps {
		fmt.Fprintf(b, "%s  %s\n", m.GUID, m.Name)
	}
}
