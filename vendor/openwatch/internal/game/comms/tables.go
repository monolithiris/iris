// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/game/guidname"
	"openwatch/internal/settle"
)

// Line flags: what keeps a line from the server's draw.
const (
	LineCriteria     = 1 // criteria of its own
	LineConversation = 2 // a line of a conversation
	LineResourceKey  = 4 // it needs a content key
	LineInactive     = 8
)

// Option is an option of the wheel: its logical button and its categories.
type Option struct {
	Button     int
	Categories []uint64
}

// Line is one line of a voice set: its key (what 27500 names), the stimulus it answers, its weight and rank, its flags,
// its own criteria (nil for none) and its length in seconds (0: not known).
type Line struct {
	Key, Stimulus uint64
	Weight        float64
	Rank          int
	Flags         int
	Criteria      *Criterion
	Seconds       float64
}

// Stimulus is what a voice stimulus asset holds: the criteria identifiers that name it and its whole criteria (nil for
// none), its priority, the chance it speaks, the least and most seconds before it speaks again, and whether that wait
// is the team's.
type Stimulus struct {
	Criteria []uint64
	Tree     *Criterion
	Priority int
	Chance   float64
	Cooldown [2]float64
	PerTeam  bool
}

// The kinds of a criterion.
const (
	CriterionOther       = 0 // a kind the server cannot judge (the celebrations, the hero's own gender)
	CriterionAtLeast     = 1 // at least Amount of Children hold (STUCriteria_XOfY)
	CriterionStatescript = 2 // a statescript identifier (STUCriteria_Statescript)
	CriterionTeam        = 3 // the speaker's team (STUCriteria_Team)
	CriterionMap         = 4 // the map (STUCriteria_OnMap)
	CriterionSubject     = 5 // the subject's hero (STUCriteria_SubjectMatter)
	CriterionGender      = 6 // the subject's gender (STUCriteria_SubjectMatterIsGender)
)

// Criterion is one criterion of a stimulus or a line: its kind, its weight (m_requiredCount), whether m_notActive is set
// (Unread: its meaning is not read), and what its kind tests.
type Criterion struct {
	Kind, Weight int
	Unread       bool
	Amount       int
	Children     []*Criterion
	ID           uint64 // a statescript identifier
	Team         int    // a TeamIndex: 0 TeamBlue, 1 TeamRed, 4 FFA
	Map, Hero    uint64
	Gender       int // a STUVoiceDefinitionGender (m_gender)
}

type criterionFile struct {
	Kind     int              `json:"k"`
	Weight   int              `json:"w"`
	Unread   int              `json:"u"`
	Amount   int              `json:"n"`
	Children []*criterionFile `json:"c"`
	ID       string           `json:"id"`
	Team     int              `json:"team"`
	Map      string           `json:"map"`
	Hero     string           `json:"hero"`
	Gender   int              `json:"gender"`
}

// Tables are what the server's side of the communication wheel and the voices reads: the wheel's options, the emotes' animations, the
// stimuli of the voice-line unlocks, the voice sets of every definition that speaks (the playable bodies, the mode entity's announcer, the
// map objects with a voice) and the target tags. graphmap.Mapper.Comms takes them out of the install with the graphs, and Parse reads them.
type Tables struct {
	Options map[uint64]Option
	Emotes  map[uint64]uint64   // emote unlock -> its animation alias (m_emote)
	Blends  map[uint64]uint64   // emote unlock -> its blend-tree set (m_emoteBlendTreeSet)
	Unlocks map[uint64]uint64   // voice-line unlock -> the voice stimulus its effect plays
	Bodies  map[uint64]uint64   // speaker's entity definition -> its voice set
	Tags    map[uint64][]uint64 // entity definition -> its target tags (the bodies', the made entities' and the pets')
	// UnlockTags are the target tags (m_targetTags) of every unlock that lists any: what STUConfigVarDoesUnlockHaveTag tests.
	UnlockTags map[uint64][]uint64
	Sets       map[uint64][]Line
	// Genders: voice set -> its m_gender (1 to 3; graphmap Comms "genders"), what a subject's gender criterion is held against.
	Genders map[uint64]int
	Stimuli map[uint64]Stimulus
	// Overrides: skin theme -> a hero's voice set -> the set the theme speaks with instead (graphmap Comms "voice_overrides").
	Overrides map[uint64]map[uint64]uint64
	// Conversations: stimulus -> the conversations it starts (graphmap Comms "conversations").
	Conversations map[uint64][]Conversation
	named         map[uint64][]uint64
	owners        map[uint64][]keyOwner // line key -> the sets that hold it and their line, made at the first Converse
	ownersOnce    sync.Once             // one Tables is shared by every match of the process: build owners once
}

type tablesFile struct {
	Options map[string]struct {
		Button     int      `json:"button"`
		Categories []string `json:"categories"`
	} `json:"options"`
	Emotes     map[string]string            `json:"emotes"`
	Blends     map[string]string            `json:"blend_sets"`
	Unlocks    map[string]string            `json:"unlocks"`
	Bodies     map[string]string            `json:"bodies"`
	Tags       map[string][]string          `json:"tags"`
	UnlockTags map[string][]string          `json:"unlock_tags"`
	Sets       map[string][]json.RawMessage `json:"sets"`
	Genders    map[string]int               `json:"genders"`
	Overrides  map[string]map[string]string `json:"voice_overrides"`
	Convs      map[string][]struct {
		Weight float64        `json:"weight"`
		Tree   *criterionFile `json:"tree"`
		Lines  []string       `json:"lines"`
	} `json:"conversations"`
	Stimuli map[string]struct {
		Criteria []string       `json:"criteria"`
		Tree     *criterionFile `json:"tree"`
		Priority int            `json:"priority"`
		Chance   float64        `json:"chance"`
		Cooldown [2]float64     `json:"cooldown"`
		PerTeam  int            `json:"per_team"`
	} `json:"stimuli"`
}

// Parse reads the tables from the graph data's section "comms" (graph.Store.Comms).
func Parse(raw []byte) (*Tables, error) {
	if len(raw) == 0 {
		return nil, errors.New("comms: the graph data holds no communication tables")
	}
	var file tablesFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("comms: %w", err)
	}
	return build(file)
}

func build(raw tablesFile) (*Tables, error) {
	t := &Tables{Options: map[uint64]Option{}, Emotes: map[uint64]uint64{}, Blends: map[uint64]uint64{}, Unlocks: map[uint64]uint64{},
		Bodies: map[uint64]uint64{}, Tags: map[uint64][]uint64{}, UnlockTags: map[uint64][]uint64{}, Sets: map[uint64][]Line{}, Genders: map[uint64]int{},
		Stimuli: map[uint64]Stimulus{}}
	var bad error
	parse := func(text string) uint64 {
		n, err := guidOf(text)
		if err != nil && bad == nil {
			bad = err
		}
		return n
	}
	var criterion func(c *criterionFile) *Criterion
	criterion = func(c *criterionFile) *Criterion {
		if c == nil {
			return nil
		}
		out := &Criterion{Kind: c.Kind, Weight: c.Weight, Unread: c.Unread != 0, Amount: c.Amount, Team: c.Team, Gender: c.Gender}
		for _, child := range c.Children {
			out.Children = append(out.Children, criterion(child))
		}
		for _, field := range []struct {
			text string
			into *uint64
		}{{c.ID, &out.ID}, {c.Map, &out.Map}, {c.Hero, &out.Hero}} {
			if field.text != "" {
				*field.into = parse(field.text)
			}
		}
		return out
	}
	for key, o := range raw.Options {
		option := Option{Button: o.Button}
		for _, c := range o.Categories {
			option.Categories = append(option.Categories, parse(c))
		}
		t.Options[parse(key)] = option
	}
	for key, alias := range raw.Emotes {
		t.Emotes[parse(key)] = parse(alias)
	}
	for key, set := range raw.Blends {
		t.Blends[parse(key)] = parse(set)
	}
	for key, stimulus := range raw.Unlocks {
		t.Unlocks[parse(key)] = parse(stimulus)
	}
	for key, set := range raw.Bodies {
		t.Bodies[parse(key)] = parse(set)
	}
	for set, gender := range raw.Genders {
		t.Genders[parse(set)] = gender
	}
	t.Overrides = map[uint64]map[uint64]uint64{}
	for theme, by := range raw.Overrides {
		t.Overrides[parse(theme)] = map[uint64]uint64{}
		for from, to := range by {
			t.Overrides[parse(theme)][parse(from)] = parse(to)
		}
	}
	for key, tags := range raw.Tags {
		var list []uint64
		for _, tag := range tags {
			list = append(list, parse(tag))
		}
		t.Tags[parse(key)] = list
	}
	for key, tags := range raw.UnlockTags {
		var list []uint64
		for _, tag := range tags {
			list = append(list, parse(tag))
		}
		t.UnlockTags[parse(key)] = list
	}
	for key, rows := range raw.Sets {
		lines := make([]Line, 0, len(rows))
		for _, row := range rows {
			var cells [7]json.RawMessage // the seventh, the length in ms, is optional
			if err := json.Unmarshal(row, &cells); err != nil {
				return nil, fmt.Errorf("comms: a line of set %s: %w", key, err)
			}
			var line Line
			var keyText, stimulusText string
			var criteria *criterionFile
			for i, target := range []any{&keyText, &stimulusText, &line.Weight, &line.Rank, &line.Flags, &criteria} {
				if err := json.Unmarshal(cells[i], target); err != nil {
					return nil, fmt.Errorf("comms: a line of set %s: %w", key, err)
				}
			}
			line.Key, line.Stimulus, line.Criteria = parse(keyText), parse(stimulusText), criterion(criteria)
			if cells[6] != nil {
				var ms int
				if err := json.Unmarshal(cells[6], &ms); err != nil {
					return nil, fmt.Errorf("comms: a line of set %s: %w", key, err)
				}
				line.Seconds = float64(ms) / 1000
			}
			lines = append(lines, line)
		}
		t.Sets[parse(key)] = lines
	}
	t.Conversations = map[uint64][]Conversation{}
	for key, list := range raw.Convs {
		for _, c := range list {
			conv := Conversation{Weight: c.Weight, Tree: criterion(c.Tree)}
			for _, k := range c.Lines {
				conv.Lines = append(conv.Lines, parse(k))
			}
			t.Conversations[parse(key)] = append(t.Conversations[parse(key)], conv)
		}
	}
	for key, s := range raw.Stimuli {
		stimulus := Stimulus{Tree: criterion(s.Tree), Priority: s.Priority, Chance: s.Chance, Cooldown: s.Cooldown,
			PerTeam: s.PerTeam != 0}
		for _, c := range s.Criteria {
			stimulus.Criteria = append(stimulus.Criteria, parse(c))
		}
		t.Stimuli[parse(key)] = stimulus
	}
	if bad != nil {
		return nil, bad
	}
	t.index()
	t.Sets, t.Conversations, t.Stimuli = settle.Data(t.Sets), settle.Data(t.Conversations), settle.Data(t.Stimuli)
	return t, nil
}

// index fills named: the stimuli that name each criterion identifier, the highest priority first.
func (t *Tables) index() {
	t.named = map[uint64][]uint64{}
	for guid, stimulus := range t.Stimuli {
		for _, c := range stimulus.Criteria {
			t.named[c] = append(t.named[c], guid)
		}
	}
	for criterion, stimuli := range t.named {
		slices.SortFunc(stimuli, func(a, b uint64) int {
			if pa, pb := t.Stimuli[a].Priority, t.Stimuli[b].Priority; pa != pb {
				return pb - pa
			}
			return compare(a, b)
		})
		t.named[criterion] = stimuli
	}
}

func compare(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func guidOf(text string) (uint64, error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
	if err != nil {
		return 0, fmt.Errorf("comms: %q is not a GUID", text)
	}
	return n, nil
}

// HasCategory reports whether an option's asset lists a category (the client's: false for a GUID that is no
// option).
func (t *Tables) HasCategory(option, category uint64) bool {
	o, ok := t.Options[option]
	return ok && slices.Contains(o.Categories, category)
}

// IsOption reports whether a GUID is an option of the wheel.
func (t *Tables) IsOption(guid uint64) bool {
	_, ok := t.Options[guid]
	return ok
}

// Named are the stimuli a criterion identifier names, the highest priority first.
func (t *Tables) Named(criterion uint64) []uint64 { return t.named[criterion] }

// SetOf is the voice set of a body definition.
func (t *Tables) SetOf(body uint64) (uint64, bool) {
	set, ok := t.Bodies[body]
	return set, ok
}

// SetFor is the voice set of a body worn with a skin theme: the theme's replacement of the body's set (Overrides), else its
// set (theme 0x0A5...168B puts 0x07A...B6 in place of 0x07A...1, docs/RETRIBUTION.md): the client plays a line's
// key from the set its skin gives (INFERRED from the theme's override; a key of the base set is not in the theme's).
func (t *Tables) SetFor(body, theme uint64) (uint64, bool) {
	set, ok := t.Bodies[body]
	theme = guidname.TypeSkinTheme | theme&0xFFFFFFFF // a skin's theme as a player's skin holds it: the full GUID or its index
	if to, swapped := t.Overrides[theme][set]; ok && swapped {
		if _, known := t.Sets[to]; known {
			return to, true
		}
	}
	return set, ok
}

// GenderOf is the gender of the set a body speaks with, worn with a skin theme (SetFor); 0: not known.
func (t *Tables) GenderOf(body, theme uint64) int {
	set, ok := t.SetFor(body, theme)
	if !ok {
		return 0
	}
	return t.Genders[set]
}

// Answers reports whether a voice set has a line for a stimulus.
func (t *Tables) Answers(set, stimulus uint64) bool {
	for _, line := range t.Sets[set] {
		if line.Stimulus == stimulus {
			return true
		}
	}
	return false
}

// LineSeconds is the length in seconds of the line of a key in a body's voice set, 0 when the set or the line is not known.
func (t *Tables) LineSeconds(body, key uint64) float64 {
	if t == nil {
		return 0
	}
	for _, line := range t.Sets[t.Bodies[body]] {
		if line.Key == key {
			return line.Seconds
		}
	}
	return 0
}
