// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package matchmaker puts parties that search a queue into full matches, and sends their games to the game
// server.
//
// A queue card's rules (data/game_queues_174.json) give its teams, the players per team, the role slots of a role queue
// (two of each role per team), its maps and whether its matches offer the endorsements after them. A party always plays
// on one team. A match starts once the waiting parties fill every team exactly and, in a role queue, every player gets
// one of the roles they picked. Parties that waited longest go first. For tests, a minimum number of players
// starts a match early with whoever is waiting.
//
// What the client needs:
//
// - 44202 {queue key, reason} drops the client's queue entry and stops the search timer. Every reason does
// that; reason 1 (QueuePopped) only differs in telemetry. It goes first, or the menu keeps showing the
// search.
// - "Game Found!" is the client's play state 4 (text 046B.07C). A queue match gets it before the game: 53000
// puts the client in the match lobby of its popped queue (type 4, it answers 52903), and 53003 with reason 4
// takes it out again and sets play state 4 for 5 s. Both make the client redraw the search widget's status
// (event 36); 44202 does not. The client waits for nothing: 20600 follows after FoundSeconds, inside those
// 5 s. It cannot cancel then either: without a queue entry it sends no 44102.
// - 20600 then sends the game to the game server; its handler has no queue or menu check. +0x78 must be False:
// True means the struct is XOR-scrambled, and the address the client then reads is garbage (why our first try
// of 20600 never connected). The client dials the host text (+0x2E) and port (+0x2C), puts the connection id
// (+0x28) in every datagram header, and encrypts with the key at +0xAE; the server encrypts with the one at
// +0xCE. host2 (+0x6E) is only shown.
// - A game that is still in a match when it gets 20600 (the Practice Range while searching) closes the old link
// and dials the new match through the old world's link; the old link's close then deletes that world, the new
// link with it. So such a game goes to the menu first (20304, at the pop) and gets its 20600 after "Game
// Found!", like a game that searched from the menu.
package matchmaker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"openwatch/internal/content"
	"openwatch/internal/fileutil"
	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// Ruleset is one way a card is played: its game mode and the players each team takes.
type Ruleset struct {
	GUID       uint64 // the ruleset itself (type 0FD), 0 when the data has none: a custom game room names its modes by it
	Mode       uint64
	ModeName   string
	TeamSizes  []int // per team; free for all: one entry, the number of players
	FreeForAll bool
}

// DefaultRuleset is six against six.
func DefaultRuleset() Ruleset { return Ruleset{TeamSizes: []int{6, 6}} }

// MapRules is a map a card plays and the modes it plays it in (none: any).
type MapRules struct {
	Map   uint64
	Modes []uint64
}

// QueueRules are the rules of a queue card.
type QueueRules struct {
	Name        string
	Rulesets    []Ruleset
	Roles       map[int]int // role number to slots per team; empty = any roles
	Maps        []MapRules
	Competitive bool
	// Endorsements is the card's m_endorsementsEnabled (0C7); the data marks only the 14 cards where it is 0.
	Endorsements bool
	// AI lists teams assigned to AI bots (from data/game_queue_ai_174.json): Play vs AI cards assign team 1 at
	// difficulty 1, 2, or 3, and the match fills those seats automatically.
	AI []AITeam
}

// AITeam is a team the card gives to the AI and the difficulty level the card names (1 to 3: the client's EASY, MEDIUM and HARD).
type AITeam struct {
	Team  int `json:"team"`
	Level int `json:"level"`
}

// IsAI says whether the card gives the team to the AI.
func (r QueueRules) IsAI(team int) bool {
	for _, a := range r.AI {
		if a.Team == team && a.Level > 0 {
			return true
		}
	}
	return false
}

// HumanSizes are the ruleset's team sizes with the AI's teams taking no player: the roster of a match is built for these.
func (r QueueRules) HumanSizes(sizes []int, freeForAll bool) []int {
	out := slices.Clone(sizes)
	if freeForAll {
		return out
	}
	for i := range out {
		if r.IsAI(i) {
			out[i] = 0
		}
	}
	return out
}

// ModeSettings are a queue card's own matchmaking settings, set by an operator. FillBots (edited in matchmaking.json, no admin act
// yet) puts a bot on every seat the players leave empty, on both teams, when a match starts with fewer players than the card's
// teams hold: the hero select then shows full teams as the real queue's matches do. A player who joins takes a bot's place. The
// card's own AI teams (QueueRules.AI) are filled whatever this says, and a card with one fills the players' empty seats too (start.go).
type ModeSettings struct {
	PlayersToStart int           `json:"players_to_start"`    // 0: none of its own, the server-wide number counts
	FillRunning    bool          `json:"fill_running"`        // unranked: players who search join its matches that are on and have room
	Pairs          []PairSetting `json:"pairs,omitempty"`     // the maps and modes switched on or off; none: what the data lists
	FillBots       bool          `json:"fill_bots,omitempty"` // a bot on every seat the players leave empty (see fill.go of the match package)
}

type ruleFile struct {
	Cards jsonx.Object `json:"cards"`
}

type rawRuleset struct {
	GUID       string         `json:"ruleset"`
	Mode       string         `json:"mode"`
	ModeName   string         `json:"mode_name"`
	FreeForAll bool           `json:"free_for_all"`
	Players    int            `json:"players"`
	TeamSizes  map[string]int `json:"team_sizes"`
}

type rawCard struct {
	Name     string         `json:"name"`
	Rulesets []rawRuleset   `json:"rulesets"`
	Roles    map[string]int `json:"roles"`
	Maps     []struct {
		Map   string   `json:"map"`
		Modes []string `json:"modes"`
	} `json:"maps"`
	Competitive  bool  `json:"competitive"`
	Endorsements *bool `json:"endorsements"` // absent: on
}

// LoadRules reads the queue cards' rules. A missing file means no rules.
func LoadRules(path string) (map[uint64]QueueRules, error) {
	var file ruleFile
	found, err := jsonx.ReadFile(path, &file)
	if err != nil || !found {
		return map[uint64]QueueRules{}, err
	}
	rules := map[uint64]QueueRules{}
	for _, m := range file.Cards {
		var card rawCard
		if err := json.Unmarshal(m.Value, &card); err != nil {
			return nil, fmt.Errorf("matchmaker: card %s: %w", m.Key, err)
		}
		if len(card.Rulesets) == 0 {
			continue
		}
		key, err := guid.Parse(m.Key)
		if err != nil {
			return nil, fmt.Errorf("matchmaker: card %s: %w", m.Key, err)
		}
		r, err := cardRules(card)
		if err != nil {
			return nil, fmt.Errorf("matchmaker: card %s: %w", m.Key, err)
		}
		rules[key] = r
	}
	return withAI(rules, filepath.Join(filepath.Dir(path), AIFile))
}

// AIFile is the file beside the queue cards' rules that holds the teams the cards give to the AI. A missing file means no card
// gives a team to the AI.
const AIFile = "game_queue_ai_174.json"

// withAI sets each card's AI teams from the file.
func withAI(rules map[uint64]QueueRules, path string) (map[uint64]QueueRules, error) {
	var file struct {
		Cards map[string]struct {
			AI []AITeam `json:"ai"`
		} `json:"cards"`
	}
	found, err := jsonx.ReadFile(path, &file)
	if err != nil || !found {
		return rules, err
	}
	for text, card := range file.Cards {
		key, err := guid.Parse(text)
		if err != nil {
			return nil, fmt.Errorf("matchmaker: AI card %s: %w", text, err)
		}
		r, ok := rules[key]
		if !ok {
			continue
		}
		for _, a := range card.AI {
			if a.Team < 0 || a.Team > 1 || a.Level < 1 {
				return nil, fmt.Errorf("matchmaker: AI card %s: team %d level %d", text, a.Team, a.Level)
			}
		}
		r.AI = card.AI
		rules[key] = r
	}
	return rules, nil
}

func cardRules(card rawCard) (QueueRules, error) {
	roles := map[int]int{}
	for text, count := range card.Roles {
		g, err := guid.Parse(text)
		if err != nil {
			return QueueRules{}, err
		}
		if number, ok := content.RoleNumberOf(g); ok && count > 0 {
			roles[number] = count
		}
	}
	var maps []MapRules
	for _, item := range card.Maps {
		mapGUID, err := guid.Parse(item.Map)
		if err != nil {
			return QueueRules{}, err
		}
		var modes []uint64
		for _, mode := range item.Modes {
			m, err := guid.Parse(mode)
			if err != nil {
				return QueueRules{}, err
			}
			modes = append(modes, m)
		}
		maps = append(maps, MapRules{mapGUID, modes})
	}
	var rulesets []Ruleset
	for _, item := range card.Rulesets {
		mode, err := guid.Parse(item.Mode)
		if err != nil {
			return QueueRules{}, err
		}
		var ruleset uint64
		if item.GUID != "" {
			if ruleset, err = guid.Parse(item.GUID); err != nil {
				return QueueRules{}, fmt.Errorf("ruleset of mode %s: %w", item.Mode, err)
			}
		}
		sizes := []int{6, 6}
		if item.FreeForAll {
			players := item.Players
			if players == 0 {
				players = 8
			}
			sizes = []int{players}
		} else {
			var bySide []int
			for _, side := range []string{"blue", "red"} {
				if n, ok := item.TeamSizes[side]; ok {
					bySide = append(bySide, n)
				}
			}
			if len(bySide) > 0 {
				sizes = bySide
			}
		}
		rulesets = append(rulesets, Ruleset{GUID: ruleset, Mode: mode, ModeName: item.ModeName, TeamSizes: sizes, FreeForAll: item.FreeForAll})
	}
	endorsements := card.Endorsements == nil || *card.Endorsements
	return QueueRules{Name: card.Name, Rulesets: rulesets, Roles: roles, Maps: maps, Competitive: card.Competitive,
		Endorsements: endorsements}, nil
}

// Settle shared card settings before an absent flag becomes false.
type savedMode struct {
	ModeSettings
	FillRunning *bool `json:"fill_running"`
	FillBots    *bool `json:"fill_bots"`
}

// LoadModes reads the cards' own settings an operator saved. A file that cannot be read means no card has
// settings of its own.
func LoadModes(path string, warn func(format string, args ...any)) map[uint64]ModeSettings {
	modes := map[uint64]ModeSettings{}
	if path == "" {
		return modes
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) && warn != nil {
			warn("[MM] Could not read %s; no card has settings of its own", path)
		}
		return modes
	}
	var saved map[string]savedMode
	if err := json.Unmarshal(raw, &saved); err != nil {
		if warn != nil {
			warn("[MM] Could not read %s; no card has settings of its own", path)
		}
		return modes
	}
	byCard := map[uint64]savedMode{}
	for key, value := range saved {
		if card, err := guid.Parse(key); err == nil {
			byCard[card] = value
		}
	}
	shareYetiQueueSettings(byCard)
	for card, saved := range byCard {
		settings := saved.ModeSettings
		settings.FillRunning = saved.FillRunning != nil && *saved.FillRunning
		settings.FillBots = saved.FillBots != nil && *saved.FillBots
		modes[card] = settings
	}
	return modes
}

// saveModes writes the cards' settings, sorted by card.
func saveModes(path string, modes map[uint64]ModeSettings) error {
	keys := make([]uint64, 0, len(modes))
	for k := range modes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		entry, _ := json.MarshalIndent(modes[k], "  ", "  ")
		fmt.Fprintf(&b, "\n  \"0x%X\": %s", k, entry)
	}
	if len(keys) > 0 {
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return fileutil.WriteAtomic(path, []byte(b.String()), 0o644)
}
