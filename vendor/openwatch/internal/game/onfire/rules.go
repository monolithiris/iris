// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package onfire

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

// The stat events the server raises, by their numbers in the game's STUStatEvent, which the table weighs.
const (
	// Elimination is an elimination, 1 each (its career stat: Eliminations).
	Elimination = 1
	// HealingDone is health given, by the point (its career stat: Healing Done).
	HealingDone = 7
	// KillShare is the killer's share of the damage the victim took, 0 to 1: no career stat has it (Fractional Kills is
	// event 60), but measured kills earn 11 for 1% of the damage and 100 for all of it, 10 and 90 times the share.
	KillShare = 19
	// OffensiveAssist is an assist, 1 each (its career stat: Offensive Assists).
	OffensiveAssist = 47
	// Assist is an assist's share of the damage the victim took, 0 to 1: measured assists earn 5 and up to 20 more by it,
	// or by the hero's own weight (10, 30 or 55). Which of 54 and 55 an assist raises is not read; one hero alone (0x79)
	// weighs them apart.
	Assist = 54
	// PetElimination is an enemy's pet destroyed, 1 each, and PetKillShare the destroyer's share of the damage the pet took,
	// 0 to 1: the table's PET ELIMINATION notice (003F.054 m_statEventScoreToasts, text 0x0DE0000000001C58) groups 33, 28, 27 and 34,
	// and weighs 27 at 10 and 28 at 90, as ELIMINATION's 1 and 19 (10 and 90). Which of the two is the count is read from
	// the weights' parallel to 1 and 19 and Marblr's destroyed supercharger and mech (10 to 100); the enum names are hashes.
	PetElimination = 27
	PetKillShare   = 28
)

// TableFile is the data file of the game's On Fire table (tools/extract_game_onfire.py).
const TableFile = "game_onfire_174.json"

// Table is the game's On Fire scoring: what one unit of a stat event's amount earns (003F.054), and the heroes' own
// weights (their 075 records' StatEventScoreScaler list m_overrideStatEventScoreScalers: event m_event, weight m_scaler; read by
// tools/extract_game_onfire.py), which replace the table's for them.
type Table struct {
	Events       map[int]float32
	Heroes       map[uint64]map[int]float32
	eventToasts  map[int]Toast
	actionToasts map[uint64]Toast
}

// Weight is what one unit of a stat event earns the hero: the hero's own weight, else the table's; 0 for none.
func (t *Table) Weight(hero uint64, event int) float32 {
	if t == nil {
		return 0
	}
	if own, ok := t.Heroes[hero][event]; ok {
		return own
	}
	return t.Events[event]
}

// LoadTable reads the table from the data folder.
func LoadTable(dir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dir, TableFile))
	if err != nil {
		return nil, err
	}
	var file struct {
		Version int                           `json:"version"`
		Events  map[string]float32            `json:"events"`
		Heroes  map[string]map[string]float32 `json:"heroes"`
		Toasts  []toastRow                    `json:"toasts"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("onfire: %w", err)
	}
	if file.Version != 1 {
		return nil, fmt.Errorf("onfire: version %d of %s", file.Version, TableFile)
	}
	t := &Table{Heroes: map[uint64]map[int]float32{}}
	if t.Events, err = weights(file.Events); err != nil {
		return nil, err
	}
	for key, own := range file.Heroes {
		hero, err := strconv.ParseUint(key, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("onfire: hero %q", key)
		}
		if t.Heroes[hero], err = weights(own); err != nil {
			return nil, err
		}
	}
	if err := t.loadToasts(file.Toasts); err != nil {
		return nil, err
	}
	return t, nil
}

func weights(in map[string]float32) (map[int]float32, error) {
	out := make(map[int]float32, len(in))
	for key, weight := range in {
		event, err := strconv.Atoi(key)
		if err != nil {
			return nil, fmt.Errorf("onfire: stat event %q", key)
		}
		out[event] = weight
	}
	return out, nil
}

// Rules is how a player's fire is scored: the tracker's numbers (rules.json) and the game's table.
type Rules struct {
	Config Config `json:"config"`
	Table  *Table `json:"-"`
}

//go:embed rules.json
var defaultRules []byte

// Default is the tracker's built-in numbers with no table: the stat events earn nothing, the graphs' scored events their
// own points.
func Default() *Rules {
	r, err := Parse(defaultRules)
	if err != nil {
		panic(err)
	}
	return r
}

// Load is the tracker's built-in numbers with the game's table from the data folder.
func Load(dir string) (*Rules, error) {
	t, err := LoadTable(dir)
	if err != nil {
		return nil, err
	}
	r := Default()
	r.Table = t
	return r, nil
}

// Parse reads the tracker's numbers from JSON.
func Parse(raw []byte) (*Rules, error) {
	var r Rules
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("onfire rules: %w", err)
	}
	if r.Config.Threshold <= 0 {
		return nil, errors.New("onfire rules: no threshold")
	}
	if r.Config.Decay < 0 || r.Config.MinBurn < 0 {
		return nil, errors.New("onfire rules: a negative decay or minimum burn")
	}
	return &r, nil
}

// NewTracker starts a player's fire under these rules.
func (r *Rules) NewTracker() *Tracker { return NewTracker(r.Config) }

// Earned is an amount of a stat event.
type Earned struct {
	Event  int
	Amount float64
}

// Award puts what the stat events earn the tracker's hero on its fire and returns them in whole points, for the
// notices: 0 with no table.
func (r *Rules) Award(t *Tracker, earned ...Earned) int {
	if r == nil || t == nil {
		return 0
	}
	var points float32
	for _, e := range earned {
		points += float32(e.Amount) * r.Table.Weight(t.Hero(), e.Event)
	}
	return Gained(t, points)
}

// Gained puts points on the tracker's fire and returns the whole points gained.
func Gained(t *Tracker, points float32) int {
	if t == nil {
		return 0
	}
	return int(math.Round(float64(t.Add(points))))
}
