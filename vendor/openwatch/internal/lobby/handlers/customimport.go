// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"openwatch/internal/game/guidname"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openwatch/internal/accounts"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
	"openwatch/internal/workshopcodes"
)

// A retail code's settings: the `settings` block of its Workshop text export (workshop.ParseSettings) put onto a room's
// settings, the structures Share Code, Import Code and the presets carry (custompreset.go, customroom.go). What has no
// field or no known setting here is kept in the report, never dropped unseen.

// WorkshopFetchSwitch is OW174_WORKSHOP_FETCH (bodyscript.EnvWorkshopFetch): `off` imports only kept codes.
const WorkshopFetchSwitch = "OW174_WORKSHOP_FETCH"

// importSection is what one block of the settings gave: how many lines were applied and the lines kept unapplied.
type importSection struct {
	report  *importReport
	name    string
	applied int
	kept    []string
}

// importReport is the coverage of an import, per section in the export's order.
type importReport struct {
	sections  []*importSection
	totalKept int
}

func (r *importReport) section(name string) *importSection {
	for _, s := range r.sections {
		if s.name == name {
			return s
		}
	}
	s := &importSection{report: r, name: name}
	r.sections = append(r.sections, s)
	return s
}

func (s *importSection) keep(format string, args ...any) {
	if s.report != nil {
		if s.report.totalKept >= maxKeptEntries {
			return
		}
		s.report.totalKept++
	} else if len(s.kept) >= maxKeptEntries {
		return
	}
	s.kept = append(s.kept, truncate(fmt.Sprintf(format, args...), maxKeptLine))
}

// String is one part per section: applied of all, then the kept lines.
func (r *importReport) String() string {
	parts := make([]string, 0, len(r.sections))
	for _, s := range r.sections {
		text := fmt.Sprintf("%s %d/%d", s.name, s.applied, s.applied+len(s.kept))
		if len(s.kept) > 0 {
			text += " (kept: " + strings.Join(s.kept, "; ") + ")"
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}

// Short is the report without the kept lines, for the player's chat.
func (r *importReport) Short() string {
	parts := make([]string, 0, len(r.sections))
	for _, s := range r.sections {
		parts = append(parts, fmt.Sprintf("%s %d/%d", s.name, s.applied, s.applied+len(s.kept)))
	}
	return strings.Join(parts, ", ")
}

// lobbyOption is a lobby line of the export: the field of the room's settings it sets and how its value reads.
type lobbyOption struct {
	set func(settings jamcodec.Message, value string) bool
}

// The lobby rules' words in the export (CGPerformTeamShuffleRule, CGMapChangeRule, CGBackToLobbyRule: EveryMatchPerformRule,
// OnMapFinishPerformRule, never). HYPOTHESIS: the words' order is the enums' (the editor's choice text, no client table read).
var (
	ruleWords   = map[string]int32{"after a game": EveryMatchPerformRule, "after a mirror match": OnMapFinishPerformRule}
	neverWords  = map[string]bool{"paused": true, "never": true, "off": true}
	yesWords    = map[string]bool{"yes": true, "on": true, "enabled": true}
	noWords     = map[string]bool{"no": true, "off": true, "disabled": true}
	lobbyFields = map[string]lobbyOption{
		"max spectators":                       {intField("+0x1D0", "+0x8", 0, 12)},
		"team balancing":                       {ruleField("+0x1D0", "+0x0")},
		"swap teams after match":               {boolField("+0x1D0", "+0xC")},
		"pause game on player disconnect":      {boolField("+0x1D0", "+0xD")},
		"map rotation":                         {ruleField("+0x1E0", "+0x4")},
		"return to lobby":                      {ruleField("+0x1E0", "+0x8")},
		"match voice chat":                     {boolField("", "+0x1EC")},
		"use experimental update if available": {boolField("", "+0x1ED")},
		"allow players who are in queue":       {boolField("", allowQueuedField)},
		"minimum latency":                      {latencyField},
		"minimum latency (milliseconds)":       {latencyField},
	}
)

// at is the message a field of the settings sits in: the settings themselves for "".
func at(settings jamcodec.Message, outer string) jamcodec.Message {
	if outer == "" {
		return settings
	}
	m := jamcodec.MessageAt(settings, outer)
	if m == nil {
		m = jamcodec.Message{}
		settings[outer] = m
	}
	return m
}

func boolField(outer, field string) func(jamcodec.Message, string) bool {
	return func(settings jamcodec.Message, value string) bool {
		v := strings.ToLower(value)
		if !yesWords[v] && !noWords[v] {
			return false
		}
		at(settings, outer)[field] = yesWords[v]
		return true
	}
}

func intField(outer, field string, low, high int) func(jamcodec.Message, string) bool {
	return func(settings jamcodec.Message, value string) bool {
		n, err := strconv.Atoi(value)
		if err != nil || n < low || n > high {
			return false
		}
		at(settings, outer)[field] = int32(n)
		return true
	}
}

func ruleField(outer, field string) func(jamcodec.Message, string) bool {
	return func(settings jamcodec.Message, value string) bool {
		v := strings.ToLower(value)
		rule, ok := ruleWords[v]
		if neverWords[v] {
			rule, ok = NeverPerformRule, true
		}
		if !ok {
			return false
		}
		at(settings, outer)[field] = rule
		return true
	}
}

// latencyField is Minimum Latency, in milliseconds in the text and nanoseconds in the settings (CGOptions.minimumLatencyNS).
func latencyField(settings jamcodec.Message, value string) bool {
	ms, err := strconv.Atoi(value)
	if err != nil || ms < 0 || ms > 1000 {
		return false
	}
	settings[minimumLatencyField] = int64(ms) * 1_000_000
	return true
}

// modeAliases are the export's names of a mode the client's map list names otherwise (HYPOTHESIS: the editor's text).
var modeAliases = map[string]string{"assaultescort": "hybrid"}

// accents are the accented letters of the map and mode names, folded so that the export's spelling meets the list's.
var accents = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "è", "e", "ê", "e", "í", "i", "ó", "o",
	"ô", "o", "ö", "o", "ú", "u", "ü", "u", "ç", "c")

// exportName is a mode's or a map's name as the editor writes it, less what later editors add (HYPOTHESIS, seen in
// exports of workshop.codes): a mode's team format ("Control 6v6") and a map's variant number ("Workshop Island Night
// 972777519512064579").
func exportName(name string) string {
	name = strings.TrimSpace(name)
	for _, suffix := range []string{" 6v6", " 5v5"} {
		name = strings.TrimSuffix(name, suffix)
	}
	if i := strings.LastIndexByte(name, ' '); i > 0 && len(name)-i > 6 && strings.Trim(name[i+1:], "0123456789") == "" {
		name = name[:i]
	}
	return name
}

// plainName is a name's lower-case letters and digits, accents folded: "Workshop Expanse Night" meets "Workshop Expanse
// (Night)", "Estadio Das Ras" meets "Estádio das Rãs".
func plainName(name string) string {
	var b strings.Builder
	for _, c := range accents.Replace(strings.ToLower(name)) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// importSettings puts the export's settings onto a copy of base (the room's settings, or a new room's) and reports what
// it applied. choices are the maps and modes the server hosts; heroes finds a hero by its name.
func importSettings(s *lobby.Server, base jamcodec.Message, text string, choices []matchmaker.CustomChoice) (jamcodec.Message, *importReport, error) {
	parse := s.ParseWorkshopSettings
	if parse == nil {
		parse = workshop.ParseSettings
	}
	top, err := parse(text)
	if err != nil {
		return nil, nil, err
	}
	settings := jamcodec.Clone(base).(jamcodec.Message)
	r := &importReport{}
	if top == nil {
		return settings, r, nil
	}
	var sizes [2]int
	for _, b := range top.Blocks {
		switch strings.ToLower(b.Name) {
		case "main":
			importMain(settings, b, r.section("main"))
		case "lobby":
			sizes = importLobby(settings, b, r.section("lobby"))
		case "modes", "heroes":
			// After the lobby: the team sizes go into each mode entry the modes make.
		default: // workshop (Workshop Settings), extensions, and any block the server has no field for
			sec := r.section(strings.ToLower(b.Name))
			countKept(b, sec, "")
		}
	}
	if b := top.Block("modes"); b != nil {
		importModes(s, settings, b, r.section("modes"), choices)
	}
	modes := jamcodec.ListAt(settings, roomModeList)
	for _, raw := range modes {
		if mode, ok := raw.(jamcodec.Message); ok {
			setTeamSizes(mode, sizes)
		}
	}
	if b := top.Block("heroes"); b != nil {
		importHeroes(s, modes, b, r.section("heroes"))
	}
	for _, raw := range jamcodec.ListAt(settings, roomMapList) {
		if entry, ok := raw.(jamcodec.Message); ok {
			setTeamSizes(jamcodec.MessageAt(entry, "+0x0"), sizes)
		}
	}
	return settings, r, nil
}

const (
	maxKeptEntries = 4096
	maxKeptPrefix  = 512
	maxKeptLine    = 256
)

// countKept lists every line of b and its blocks as kept without recursion, bounding prefix length and total entries.
func countKept(b *workshop.SettingsBlock, sec *importSection, prefix string) {
	if b == nil {
		return
	}
	atCap := func() bool {
		if sec.report != nil {
			return sec.report.totalKept >= maxKeptEntries
		}
		return len(sec.kept) >= maxKeptEntries
	}
	type frame struct {
		blk    *workshop.SettingsBlock
		prefix string
	}
	stack := []frame{{blk: b, prefix: truncate(prefix, maxKeptPrefix)}}
	for len(stack) > 0 {
		if atCap() {
			return
		}
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur.blk == nil {
			continue
		}
		for _, line := range cur.blk.Lines {
			if atCap() {
				return
			}
			sec.keep("%s%s", cur.prefix, line)
		}
		for i := len(cur.blk.Blocks) - 1; i >= 0; i-- {
			c := cur.blk.Blocks[i]
			if c == nil {
				continue
			}
			nextPrefix := cur.prefix
			if len(nextPrefix) < maxKeptPrefix {
				nextPrefix = truncate(nextPrefix+c.Name+" / ", maxKeptPrefix)
			}
			stack = append(stack, frame{blk: c, prefix: nextPrefix})
		}
	}
}

// importMain is main: Description is the room's description (CGOptions.description, +0x218).
func importMain(settings jamcodec.Message, b *workshop.SettingsBlock, sec *importSection) {
	for _, line := range b.Lines {
		key, value, ok := workshop.SettingsOption(line)
		if ok && strings.EqualFold(key, "Description") {
			settings["+0x218"] = truncate(value, 512) // HYPOTHESIS: a server bound, no client limit read
			sec.applied++
			continue
		}
		sec.keep("%s", line) // Mode Name and the like: no field in 1.74's settings
	}
	countKept(&workshop.SettingsBlock{Blocks: b.Blocks}, sec, "")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// importLobby is lobby: the fields of lobbyFields, and the teams' sizes (Max Team 1 Players, Max Team 2 Players), which
// it returns for the mode entries (0: not set).
func importLobby(settings jamcodec.Message, b *workshop.SettingsBlock, sec *importSection) [2]int {
	var sizes [2]int
	for _, line := range b.Lines {
		key, value, ok := workshop.SettingsOption(line)
		lower := strings.ToLower(key)
		if team, found := strings.CutPrefix(lower, "max team "); ok && found && strings.HasSuffix(team, " players") {
			n, err := strconv.Atoi(value)
			i := strings.TrimSuffix(team, " players")
			if err == nil && n >= 0 && n <= 6 && (i == "1" || i == "2") {
				sizes[i[0]-'1'] = n
				sec.applied++
				continue
			}
		}
		if f, known := lobbyFields[lower]; ok && known && f.set(settings, value) {
			sec.applied++
			continue
		}
		sec.keep("%s", line) // Max FFA Players, Data Center Preference (the room is any data center), others
	}
	countKept(&workshop.SettingsBlock{Blocks: b.Blocks}, sec, "")
	return sizes
}

// setTeamSizes writes the lobby's team sizes into a mode entry's teams (+0xC0 +0x61).
func setTeamSizes(mode jamcodec.Message, sizes [2]int) {
	if mode == nil {
		return
	}
	fillModeTeams(mode)
	for i, raw := range jamcodec.ListAt(mode, "+0xC0") {
		if i == 1 && jamcodec.UintAt(mode, "+0xB0") == guidname.ModeRecorded {
			continue
		}
		if team, ok := raw.(jamcodec.Message); ok && i < 2 && sizes[i] > 0 {
			team["+0x61"] = uint8(sizes[i])
		}
	}
}

// importModes is modes: each mode block names a mode, on unless "disabled", with its settings and its map list
// ("enabled maps" or "disabled maps"); General's settings go to every mode. The room's modes become the ones listed
// (HYPOTHESIS: the export lists every mode that is on, as the boxing export lists only Elimination); a mode the server
// does not host is kept in the report. With none listed the room keeps its modes and maps.
func importModes(s *lobby.Server, settings jamcodec.Message, b *workshop.SettingsBlock, sec *importSection, choices []matchmaker.CustomChoice) {
	var general []any
	if g := b.Block("General"); g != nil {
		general = settingLines(g.Lines, 0, sec, "General")
		countKept(&workshop.SettingsBlock{Blocks: g.Blocks}, sec, "General / ")
	}
	modeBlocks := append([]*workshop.SettingsBlock(nil), b.Blocks...)
	for _, line := range b.Lines {
		if _, _, option := workshop.SettingsOption(line); option {
			sec.keep("%s", line)
		} else {
			modeBlocks = append(modeBlocks, &workshop.SettingsBlock{Name: line})
		}
	}
	var modes, maps []any
	seenMap := map[[2]uint64]bool{} // mapEntryKey's: a map has an entry for each mode it is played in
	for _, mb := range modeBlocks {
		if strings.EqualFold(mb.Name, "General") {
			continue
		}
		name, off := strings.CutPrefix(mb.Name, "disabled ")
		mode := modeChoices(choices, name)
		if len(mode) == 0 {
			sec.keep("mode %q: not one the server hosts", mb.Name)
			countKept(mb, sec, mb.Name+" / ")
			continue
		}
		entry := modeEntry(s, settings, mode[0].Rules)
		if entry == nil {
			sec.keep("mode %q: no entry", mb.Name)
			continue
		}
		flags := uint8(jamcodec.UintAt(entry, "+0x108")) &^ 1
		if !off {
			flags |= 1
		}
		entry["+0x108"] = flags
		list := putSettings(jamcodec.ListAt(entry, "+0xD8"), general)
		entry["+0xD8"] = putSettings(list, settingLines(mb.Lines, mode[0].Rules.Mode, sec, mb.Name))
		sec.applied++
		modes = append(modes, entry)
		if off {
			countKept(&workshop.SettingsBlock{Blocks: mb.Blocks}, sec, mb.Name+" / ")
			continue
		}
		for _, c := range modeMaps(mode, mb, sec) {
			key := [2]uint64{c.Map, c.Rules.Mode}
			if seenMap[key] {
				continue
			}
			seenMap[key] = true
			if m, err := defaultMapEntry(s, matchmaker.CustomDefault{Map: c.Map, Rules: c.Rules}); err == nil {
				markMapEnabled(m)
				maps = append(maps, m)
			}
		}
	}
	if len(maps) == 0 {
		if len(modes) > 0 {
			sec.keep("no map of the modes is hosted: the room keeps its modes and maps")
		}
		for _, raw := range jamcodec.ListAt(settings, roomModeList) { // General still holds for the room's modes
			if entry, ok := raw.(jamcodec.Message); ok {
				entry["+0xD8"] = putSettings(jamcodec.ListAt(entry, "+0xD8"), general)
			}
		}
		return
	}
	settings[roomModeList], settings[roomMapList] = modes, maps
}

// modeChoices are the hosted maps of the mode the export names so.
func modeChoices(choices []matchmaker.CustomChoice, name string) []matchmaker.CustomChoice {
	want := plainName(exportName(name))
	if alias, ok := modeAliases[want]; ok {
		want = alias
	}
	var out []matchmaker.CustomChoice
	for _, c := range choices {
		if plainName(c.ModeName) == want {
			out = append(out, c)
		}
	}
	return out
}

// modeEntry is the room's entry of the ruleset's mode (a copy), else a new one.
func modeEntry(s *lobby.Server, settings jamcodec.Message, rules matchmaker.Ruleset) jamcodec.Message {
	for _, raw := range jamcodec.ListAt(settings, roomModeList) {
		if entry, ok := raw.(jamcodec.Message); ok && jamcodec.UintAt(entry, "+0xB0") == rules.Mode {
			return jamcodec.Clone(entry).(jamcodec.Message)
		}
	}
	entry, err := defaultModeEntry(s, matchmaker.CustomDefault{Rules: rules})
	if err != nil {
		return nil
	}
	return entry
}

// modeMaps are the mode's maps the block's map list leaves: those of "enabled maps", or every hosted one but those of
// "disabled maps". A map the server does not host is kept in the report.
func modeMaps(hosted []matchmaker.CustomChoice, mb *workshop.SettingsBlock, sec *importSection) []matchmaker.CustomChoice {
	byName := map[string][]matchmaker.CustomChoice{} // one name can be several maps (a map's event variants)
	for _, c := range hosted {
		byName[plainName(c.MapName)] = append(byName[plainName(c.MapName)], c)
	}
	pick := func(list *workshop.SettingsBlock) map[uint64]bool {
		out := map[uint64]bool{}
		for _, line := range list.Lines {
			found := byName[plainName(exportName(line))]
			for _, c := range found {
				out[c.Map] = true
			}
			if len(found) > 0 {
				sec.applied++
			} else {
				sec.keep("%s map %q: not hosted", mb.Name, line)
			}
		}
		return out
	}
	var out []matchmaker.CustomChoice
	switch enabled, disabled := mb.Block("enabled maps"), mb.Block("disabled maps"); {
	case enabled != nil:
		on := pick(enabled)
		for _, c := range hosted {
			if on[c.Map] {
				out = append(out, c)
			}
		}
	case disabled != nil:
		off := pick(disabled)
		for _, c := range hosted {
			if !off[c.Map] {
				out = append(out, c)
			}
		}
	default:
		out = hosted
	}
	for _, c := range mb.Blocks {
		if n := strings.ToLower(c.Name); n != "enabled maps" && n != "disabled maps" {
			countKept(c, sec, mb.Name+" / "+c.Name+" / ")
		}
	}
	return out
}

// importHeroes is heroes: General for both teams, Team 1 and Team 2 for one, each with its settings for every hero,
// a block per hero, and its roster ("enabled heroes" or "disabled heroes"). They go to every mode entry's teams
// (+0xC0: +0x18 every hero's settings, +0x0 one hero's, +0x48 the roster with its kind at +0x62; heroSettings reads them).
func importHeroes(s *lobby.Server, modes []any, b *workshop.SettingsBlock, sec *importSection) {
	for _, line := range b.Lines {
		sec.keep("%s", line)
	}
	type teamPart struct {
		general []any
		heroes  map[uint64][]any
		roster  []any
		listed  bool // a roster was given
		enabled bool // it lists the heroes that are on
	}
	var teams [2]teamPart
	for i := range teams {
		teams[i].heroes = map[uint64][]any{}
	}
	for _, tb := range []string{"General", "Team 1", "Team 2"} {
		blk := b.Block(tb)
		if blk == nil {
			continue
		}
		which := []int{0, 1}
		if tb != "General" {
			which = []int{int(tb[5] - '1')}
		}
		general := settingLines(blk.Lines, 0, sec, tb)
		for _, i := range which {
			teams[i].general = putSettings(teams[i].general, general)
		}
		for _, hb := range blk.Blocks {
			switch n := strings.ToLower(hb.Name); n {
			case "enabled heroes", "disabled heroes":
				var roster []any
				for _, line := range hb.Lines {
					if hero, ok := s.GameHeroes.Find(line); ok {
						roster = append(roster, uint16(hero.GUID&^guidname.TypeHero))
						sec.applied++
					} else {
						sec.keep("%s %s %q: no such hero", tb, hb.Name, line)
					}
				}
				for _, i := range which {
					teams[i].roster, teams[i].listed, teams[i].enabled = roster, true, n == "enabled heroes"
				}
			default:
				hero, ok := s.GameHeroes.Find(hb.Name)
				if !ok {
					sec.keep("%s / %s: no such hero", tb, hb.Name)
					countKept(hb, sec, tb+" / "+hb.Name+" / ")
					continue
				}
				list := settingLines(hb.Lines, hero.GUID, sec, tb+" / "+hb.Name)
				for _, i := range which {
					teams[i].heroes[hero.GUID] = putSettings(teams[i].heroes[hero.GUID], list)
				}
			}
		}
	}
	// The team's own settings win over General's: General was put first above, then each team's over it.
	for _, raw := range modes {
		mode, ok := raw.(jamcodec.Message)
		if !ok {
			continue
		}
		fillModeTeams(mode)
		for i, rawTeam := range jamcodec.ListAt(mode, "+0xC0") {
			team, ok := rawTeam.(jamcodec.Message)
			if !ok || i >= 2 {
				continue
			}
			part := teams[i]
			team["+0x18"] = putSettings(jamcodec.ListAt(team, "+0x18"), part.general)
			items := jamcodec.ListAt(team, "+0x0")
			for hero, list := range part.heroes {
				items = putHeroSettings(items, uint16(hero&^guidname.TypeHero), list)
			}
			team["+0x0"] = items
			if part.listed {
				team["+0x48"], team["+0x62"] = part.roster, part.enabled
			}
		}
	}
}

// putHeroSettings puts a hero's settings into the team's per-hero items (one item per hero, maxHeroItems at most).
func putHeroSettings(items []any, index uint16, list []any) []any {
	for _, raw := range items {
		if item, ok := raw.(jamcodec.Message); ok && uint16(jamcodec.UintAt(item, "+0x18")) == index {
			item["+0x0"] = putSettings(jamcodec.ListAt(item, "+0x0"), list)
			return items
		}
	}
	if len(items) >= maxHeroItems || len(list) == 0 {
		return items
	}
	return append(items, jamcodec.Message{"+0x0": list, "+0x18": index})
}

// putSettings is list with each of more in place of the entry of its setting, or added.
func putSettings(list, more []any) []any {
	out := append([]any(nil), list...)
	for _, raw := range more {
		entry := raw.(jamcodec.Message)
		key := jamcodec.UintAt(entry, "+0x4")
		replaced := false
		for i, old := range out {
			if m, ok := old.(jamcodec.Message); ok && jamcodec.UintAt(m, "+0x4") == key {
				out[i], replaced = jamcodec.Clone(entry), true
				break
			}
		}
		if !replaced {
			out = append(out, jamcodec.Clone(entry))
		}
	}
	return out
}

// settingLines are the setting entries of a block's "Name: Value" lines, read for owner (a hero or mode GUID, 0 for
// the general settings); a line whose setting or value is not known is kept in the report.
func settingLines(lines []string, owner uint64, sec *importSection, where string) []any {
	var out []any
	for _, line := range lines {
		key, value, ok := workshop.SettingsOption(line)
		if !ok {
			sec.keep("%s: %s", where, line)
			continue
		}
		id, found := rulesets.KeyNamed(key, owner)
		if !found {
			sec.keep("%s: %s (no known setting)", where, line)
			continue
		}
		entry, ok := settingEntry(id, value)
		if !ok {
			sec.keep("%s: %s (value not taken by 0x%04X)", where, line, id)
			continue
		}
		out = append(out, entry)
		sec.applied++
	}
	return out
}

// settingEntry is a settings entry {+0x0 bits, +0x4 setting, +0x6 kind} of the setting's value as the export writes
// it: On/Off (Enabled/Disabled, Yes/No) for a flag, a number for an int, a number or a percentage for a float, the
// choice's name for an enum; false for a value the 1.74 schema does not allow (rulesets.LimitOf).
func settingEntry(key int, value string) (jamcodec.Message, bool) {
	limit, ok := rulesets.LimitOf(key)
	if !ok {
		return nil, false
	}
	v := strings.TrimSpace(value)
	var bits uint32
	var kind gamehost.SettingKind
	switch limit.Kind {
	case rulesets.Bool:
		lower := strings.ToLower(v)
		if !yesWords[lower] && !noWords[lower] {
			return nil, false
		}
		if yesWords[lower] {
			bits = 1
		}
		kind = gamehost.SettingBool
	case rulesets.Int:
		n, err := strconv.Atoi(strings.TrimSuffix(v, "%"))
		if err != nil || !limit.Within(float64(n)) {
			return nil, false
		}
		bits, kind = uint32(int32(n)), gamehost.SettingInt
	case rulesets.Float:
		pct := strings.HasSuffix(v, "%")
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if pct {
			f /= 100
		}
		if err != nil || !limit.Within(f) {
			return nil, false
		}
		bits, kind = math.Float32bits(float32(f)), gamehost.SettingFloat
	case rulesets.Enum:
		choice, ok := rulesets.ChoiceNamed(key, v)
		if !ok {
			return nil, false
		}
		bits, kind = uint32(choice), gamehost.SettingEnum
	default:
		return nil, false
	}
	return jamcodec.Message{"+0x0": bits, "+0x4": uint16(key), "+0x6": uint8(kind)}, true
}

// newRoomSettings are the settings of a room made now (createCustomRoom's), for an import outside a room.
func newRoomSettings(s *lobby.Server, mm *matchmaker.Matchmaker) (jamcodec.Message, error) {
	choice, err := mm.ChooseCustomDefault()
	if err != nil {
		return nil, err
	}
	packet, err := s.Schemas.Empty(jamgroups.CustomGames, roomCreatedID)
	if err != nil {
		return nil, err
	}
	settings := jamcodec.Clone(jamcodec.MessageAt(packet, "+0x140")).(jamcodec.Message)
	setValidationHeads(settings)
	if err := fillDefaultRoom(s, settings, choice, mm.CustomDefaults()); err != nil {
		return nil, err
	}
	return settings, nil
}

// fetchWait bounds a fetch of a retail code: two requests 3 s apart and their answers.
const (
	fetchWait                = 60 * time.Second
	maxRetailImportsInFlight = 16
)

// importRetailCode imports a code no player shared: its Workshop export, kept or fetched (lobby.Server.WorkshopCodes),
// becomes the importing player's settings (40901 of kind 2, as a shared code's) and the room's script. A fetch runs
// outside the state lock, which the rest of the import takes again; the player gets 40912 when it fails.
func (q *queueHandlers) importRetailCode(sess *lobby.Session, code string) {
	s := sess.Server
	f := s.WorkshopCodes
	if f == nil || !workshopcodes.Valid(code) {
		sess.Imports++
		sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
		sess.Logf("[custom] Import of code %q: no such code", code)
		return
	}
	if text, ok := f.Kept(code); ok {
		sess.Imports++
		q.finishRetailImport(sess, code, text, "kept")
		return
	}
	if sess.ImportInFlight || s.RetailImportsInFlight >= maxRetailImportsInFlight {
		// Do not increment sess.Imports when refusing so an already in-flight import for this session can still finish.
		sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
		sess.Logf("[custom] Import of code %s refused: another import is already in flight", code)
		return
	}
	sess.Imports++
	sess.Logf("[custom] Import of code %s: asking workshop.codes", code)
	sess.ImportInFlight = true
	s.RetailImportsInFlight++
	request, room := sess.Imports, importRoom(sess)
	var roomImports, roomVersion uint64
	if room != nil {
		roomImports, roomVersion = room.Imports, room.SettingsVersion
	}
	go func() {
		released := false
		releaseLocked := func() {
			if released {
				return
			}
			released = true
			sess.ImportInFlight = false
			if s.RetailImportsInFlight > 0 {
				s.RetailImportsInFlight--
			}
		}
		defer func() {
			if !released {
				s.LockState()
				releaseLocked()
				s.UnlockState()
			}
		}()

		ctx, cancel := context.WithTimeout(sess.Context(), fetchWait)
		stopSrv := context.AfterFunc(s.Context(), cancel)
		var text, from string
		fetchErr := tasks.Run(s.Log, "the Workshop code download", func() (err error) {
			text, from, err = f.Get(ctx, code)
			return err
		})
		stopSrv()
		cancel()

		var (
			base, workshopPart jamcodec.Message
			choices            []matchmaker.CustomChoice
			snapVersion        uint64
			snapshotOK         bool
		)
		panicked := tasks.Contain(sess, "the Workshop code snapshot", func() {
			s.LockState()
			defer s.UnlockState()
			if s.SessionOf(sess.Account().ID) != sess {
				releaseLocked()
				return // the player left meanwhile
			}
			if sess.Imports != request || importRoom(sess) != room || room != nil && (room.Imports != roomImports || room.SettingsVersion != roomVersion) {
				releaseLocked()
				if sess.Imports == request {
					sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
				}
				sess.Logf("[custom] Import of code %s dropped: room settings changed or another code was imported while it was fetched", code)
				return
			}
			if fetchErr != nil {
				releaseLocked()
				sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
				sess.Logf("[custom] Import of code %s failed: %v", code, fetchErr)
				return
			}
			if party := editableRoom(sess); party != nil {
				base = jamcodec.Clone(party.Custom.Settings).(jamcodec.Message)
				workshopPart = jamcodec.Clone(party.Custom.Workshop()).(jamcodec.Message)
				snapVersion = party.Custom.SettingsVersion
			} else {
				var snapshotErr error
				base, snapshotErr = newRoomSettings(s, q.mm)
				if snapshotErr != nil {
					releaseLocked()
					sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
					sess.Warnf("[custom] Import of code %s: no settings to start from: %v", code, snapshotErr)
					return
				}
			}
			choices = q.mm.CustomChoices()
			snapshotOK = true
		})
		if panicked || !snapshotOK {
			return
		}

		// Parse settings, compress/prepare Workshop text, and encode/decode the preset outside the global lobby lock.
		var prepared *preparedRetailImport
		var prepWhy string
		var prepErr error
		panicked = tasks.Contain(sess, "the Workshop code import", func() {
			prepared, prepWhy, prepErr = prepareRetailImport(s, base, workshopPart, code, text, choices)
		})
		if panicked {
			return
		}

		s.LockState()
		defer s.UnlockState()
		releaseLocked()
		if s.SessionOf(sess.Account().ID) != sess {
			return // the player left while parsing
		}
		if sess.Imports != request || importRoom(sess) != room || room != nil && (room.Imports != roomImports || room.SettingsVersion != snapVersion || room.SettingsVersion != roomVersion) {
			if sess.Imports == request {
				sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
			}
			sess.Logf("[custom] Import of code %s dropped: room settings changed or another code was imported while it was prepared", code)
			return
		}
		tasks.Contain(sess, "the Workshop code import", func() {
			if prepErr != nil {
				sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
				sess.Warnf("[custom] Import of code "+code+": "+prepWhy, prepErr)
				return
			}
			q.applyRetailImport(sess, code, from, prepared)
		})
	}()
}

// importRoom is the room an import edits: the player's editable room, nil outside one.
func importRoom(sess *lobby.Session) *services.CustomRoom {
	if party := editableRoom(sess); party != nil {
		return party.Custom
	}
	return nil
}

type preparedRetailImport struct {
	settings     jamcodec.Message
	workshopPart jamcodec.Message
	header       jamcodec.Message
	report       *importReport
	rules        int
	wsPrepared   bool
	wsKey        [2][32]byte
	wsData       json.RawMessage
	wsErr        error
}

func prepareRetailImport(s *lobby.Server, base, workshopPart jamcodec.Message, code, text string, choices []matchmaker.CustomChoice) (*preparedRetailImport, string, error) {
	// The editor shows the rules of its Workshop part's text (customrules.go), so the export goes there as well.
	var baseWS any
	if workshopPart != nil {
		baseWS = jamcodec.Clone(workshopPart["+0x0"])
	}
	ws := jamcodec.Message{"+0x0": baseWS, "+0xF0": encodeWorkshopText(text)}
	settings, report, err := importSettings(s, base, text, choices)
	if err != nil {
		return nil, "its settings do not parse: %v", err
	}
	data, err := s.Schemas.Encode(jamgroups.CustomPresets, presetID, jamcodec.Message{
		"+0x78": uint64(shareUpload), "+0x80": code, "+0xA8": int64(lastSettings), "+0xB8": settings, "+0x2F8": ws,
	})
	if err != nil {
		return nil, "cannot encode its settings: %v", err
	}
	header, err := s.Schemas.Decode(jamgroups.CustomPresets, presetID, data, true)
	if err != nil {
		return nil, "cannot read its settings: %v", err
	}
	out := &preparedRetailImport{
		settings:     settings,
		workshopPart: ws,
		header:       header,
		report:       report,
		rules:        workshop.CountTextRules(text),
	}
	if workshop.HasTextRules(text) {
		out.wsPrepared = true
		out.wsKey = workshopInputKey(nil, text)
		out.wsData, out.wsErr = prepareWorkshop(s, nil, text, true)
	}
	return out, "", nil
}

// finishRetailImport sends the export's settings over the player's room's (or a new room's) and gives the room its script.
func (q *queueHandlers) finishRetailImport(sess *lobby.Session, code, text, from string) {
	s := sess.Server
	fail := func(why string, args ...any) { // code is letters and digits (workshopcodes.Valid)
		sess.Send(jamgroups.CustomPresets, importFailID, jamcodec.Message{"+0x78": code})
		sess.Warnf("[custom] Import of code "+code+": "+why, args...)
	}
	var base, workshopPart jamcodec.Message
	party := editableRoom(sess)
	if party != nil {
		base, workshopPart = party.Custom.Settings, party.Custom.Workshop()
	} else {
		var err error
		if base, err = newRoomSettings(s, q.mm); err != nil {
			fail("no settings to start from: %v", err)
			return
		}
	}
	prepared, why, err := prepareRetailImport(s, base, workshopPart, code, text, q.mm.CustomChoices())
	if err != nil {
		fail(why, err)
		return
	}
	q.applyRetailImport(sess, code, from, prepared)
}

func (q *queueHandlers) applyRetailImport(sess *lobby.Session, code, from string, prepared *preparedRetailImport) {
	sendPreset(sess, prepared.header, nil)
	if party := editableRoom(sess); party != nil {
		var stored *accounts.SavedWorkshop
		useExport := true
		if prepared.wsPrepared {
			if prepared.wsErr == nil && len(prepared.wsData) > 0 && len(prepared.wsData) <= accounts.MaxSavedWorkshopBytes {
				stored = &accounts.SavedWorkshop{Input: prepared.wsKey, Prepared: prepared.wsData}
			} else if prepared.wsErr != nil {
				useExport = false
			}
		}
		importIntoRoom(sess, party, code, prepared.settings, prepared.workshopPart, nil, nil, useExport, stored)
		if prepared.wsPrepared && prepared.wsErr != nil {
			err := fmt.Errorf("cannot prepare Workshop rules: %w", prepared.wsErr)
			sess.Warnf("[custom] %v", err)
			party.Custom.SetPreparedWorkshop(prepared.wsKey, nil, err)
		}
	}
	playedCode(sess, code)
	sess.Logf("[custom] Imported retail code %s (%s): %d rules; settings: %s", code, from, prepared.rules, prepared.report)
	notice := services.ServerLine(fmt.Sprintf("Imported code %s: %d rules; settings %s", code, prepared.rules, prepared.report.Short()))
	sess.Send(jamgroups.ChatIn, 20400, notice)
}

// importIntoRoom makes an imported code's settings and rules the room's, since the editor sends nothing back after it loads
// them. The rules have the layout of the editor's rule parts (24012), so the room's snapshots carry them as the editor's
// own. The room keeps its identity (+0x128) and privacy, as for Start's upload (finishCustomLaunch); its link names the code.
func importIntoRoom(sess *lobby.Session, party *services.Party, code string, imported, workshopPart jamcodec.Message, rules []jamcodec.Message, nativeErr error, useExport bool, stored *accounts.SavedWorkshop) {
	room := party.Custom
	clearCustomLaunch(room)
	settings := jamcodec.Clone(imported).(jamcodec.Message)
	fillOptionEnums(settings)
	anyDataCenter(settings)
	settings["+0x128"] = jamcodec.Clone(room.Settings["+0x128"])
	if link := jamcodec.MessageAt(settings, "+0x128"); link != nil {
		link["+0x70"] = code // the browser's listing, Recent at Start and Upload to Existing Code name the code it plays
	}
	keepRoomPrivacy(settings, room.Settings)
	maskDescription(sess.Server, settings)
	was := room.Settings
	room.Settings = settings
	roomMatchVoiceOff(sess.Server, room, was)
	setRoomWorkshop(room, workshopPart)
	room.Rules, room.RulesDropped = rules, 0
	prepareRoomWorkshop(sess, room, rules, nativeErr, useExport, stored)
	room.Imports++
	sess.Logf("[custom] Code %s's settings are the room's: %d maps, modes %s", code, len(roomMaps(room)), modesText(roomModes(room)))
	s := sess.Server
	settingsChanged(s, party)
	// The client needs a new room header before it accepts a replacement map and mode list.
	if !roomPlaying(s, party) {
		if packet, err := s.Schemas.Empty(jamgroups.CustomGames, roomCreatedID); err == nil {
			sendRoom(s, party, jamgroups.CustomGames, roomCreatedID, roomCreatedMessage(party, packet), 0)
		}
	}
	if !sendSettingsSnapshot(s, party, roomMaps(room), roomModes(room), false) { // the other members' editors, as for an edit
		warnRulesWithheld(sess, room)
	}
	publishActiveRoom(s, party)
	publishRoom(s, party)
}

// clientRulesText is what the room's settings carry of the client's own Workshop rules, for the log: the rules of the
// settings' rule tree (+0x30, CGOptions.rootLogic) and the length of each mode entry's compact text (GameSetup +0x110).
func clientRulesText(room *services.CustomRoom) string {
	parts := []string{fmt.Sprintf("tree %d rules", len(jamcodec.ListAt(jamcodec.MessageAt(room.Settings, "+0x30"), "+0x0")))}
	for _, raw := range roomModes(room) {
		if m, ok := raw.(jamcodec.Message); ok {
			parts = append(parts, fmt.Sprintf("mode %X: %d rules, text %d bytes", jamcodec.UintAt(m, "+0xB0"),
				len(jamcodec.ListAt(jamcodec.MessageAt(m, "+0x0"), "+0x0")), len(jamcodec.StringAt(m, "+0x110"))))
		}
	}
	return strings.Join(parts, "; ")
}
