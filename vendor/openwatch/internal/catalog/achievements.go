// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// data/lobby_achievements_174.json: the game's achievements (STUAchievement, 068): each one's id, the unlock it gives
// (m_unlock) and its criterion (m_criteria), in GUID order, with no text of the game (D7). The 154 ids match 28001 +0x90.

package catalog

import (
	"fmt"
	"path/filepath"
	"slices"

	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

const achievementsFile = "lobby_achievements_174.json"

// The kinds of an achievement's criterion, by the criterion's class.
const (
	// AchieveStatescript is met when a graph's Criteria action names the identifier Criterion for the player
	// (STUCriteria_Statescript): the graphs count the feat themselves.
	AchieveStatescript = "statescript"
	// AchieveStat is met when Stat reaches Amount, in one game or over the career (STUCriteria_Stat).
	AchieveStat = "stat"
	// AchieveDistinct is met when Stat reached Amount for Count different owners: maps or heroes
	// (STUCriteria_StatForXHeroes).
	AchieveDistinct = "distinct"
	// AchieveLevel is met at player level Amount (STUCriteria_PlayerLevel).
	AchieveLevel = "level"
	// AchieveHeroUnlocks is met with Count unlocks of one hero (STUCriteria_HeroUnlockCount).
	AchieveHeroUnlocks = "hero_unlocks"
	// AchieveFriend is met by a game played in a group with a friend (STUCriteria_EnterGameWithFriend).
	AchieveFriend = "friend"
)

// The queue modes an achievement can be limited to (Achievement.Modes), as the career's categories name a match: Quick
// Play's two cards, a competitive season's, Play vs A.I. and the other arcade cards.
const (
	ModeQuickPlay   = "quick"
	ModeCompetitive = "competitive"
	ModeVersusAI    = "versus_ai"
	ModeArcade      = "arcade"
)

// Achievement is one achievement of the game data.
type Achievement struct {
	ID     uint64
	Reward uint64 // the unlock it gives; 0 none
	Kind   string
	// Criterion is a statescript identifier (AchieveStatescript).
	Criterion uint64
	// Stat and Owner are the stat and the career stat owner it counts (a hero, a map, or every hero or map: low word
	// 0xFFFFFFFx); Of is the stored stat that Stat adds up over the owners when Stat is a derived sum (the all-heroes
	// and all-maps totals, which the career does not keep), else 0. Amount is the value it needs, Count the owners it
	// needs (AchieveDistinct); Career: the stat counts over the career (m_lifespan 5), else in one game.
	Stat   uint64
	Of     uint64
	Owner  uint64
	Amount float64
	Count  int
	Career bool
	// Modes are the queue modes it counts in (Mode*): Quick Play and competitive for the 77 mode-restricted entries; none
	// means every mode (arcade or PvE mode achievements, plus level and unlock achievements).
	Modes []string
}

// CountsIn reports whether a match of a mode counts toward the achievement ("" is no queue mode: a custom game).
func (e *Achievement) CountsIn(mode string) bool {
	return len(e.Modes) == 0 || mode != "" && slices.Contains(e.Modes, mode)
}

// Achievements are the game's achievements.
type Achievements struct {
	List        []*Achievement // in GUID order
	byID        map[uint64]*Achievement
	byCriterion map[uint64][]*Achievement
}

// LoadAchievements reads the achievements. A missing file means none.
func LoadAchievements(dataDir string) (*Achievements, error) {
	var file struct {
		Achievements []struct {
			ID, Reward, Kind, Criterion, Stat, Of, Owner string
			Amount                                       float64
			Count                                        int
			Career                                       bool
			Modes                                        []string
		} `json:"achievements"`
	}
	a := &Achievements{byID: map[uint64]*Achievement{}, byCriterion: map[uint64][]*Achievement{}}
	found, err := jsonx.ReadFile(filepath.Join(dataDir, achievementsFile), &file)
	if err != nil || !found {
		return a, err
	}
	for _, row := range file.Achievements {
		e := &Achievement{Kind: row.Kind, Amount: row.Amount, Count: row.Count, Career: row.Career, Modes: row.Modes}
		for _, mode := range row.Modes {
			if !slices.Contains([]string{ModeQuickPlay, ModeCompetitive, ModeVersusAI, ModeArcade}, mode) {
				return nil, fmt.Errorf("catalog: achievement %q: mode %q", row.ID, mode)
			}
		}
		for _, f := range []struct {
			text string
			to   *uint64
		}{{row.ID, &e.ID}, {row.Reward, &e.Reward}, {row.Criterion, &e.Criterion}, {row.Stat, &e.Stat}, {row.Of, &e.Of}, {row.Owner, &e.Owner}} {
			if f.text == "" {
				continue
			}
			if *f.to, err = guid.Parse(f.text); err != nil {
				return nil, fmt.Errorf("catalog: achievement %q: %w", row.ID, err)
			}
		}
		if e.ID == 0 || a.byID[e.ID] != nil {
			return nil, fmt.Errorf("catalog: achievement %q: no id or listed twice", row.ID)
		}
		a.List = append(a.List, e)
		a.byID[e.ID] = e
		if e.Kind == AchieveStatescript {
			a.byCriterion[e.Criterion] = append(a.byCriterion[e.Criterion], e)
		}
	}
	return a, nil
}

// Get is an achievement by id, nil for none.
func (a *Achievements) Get(id uint64) *Achievement { return a.byID[id] }

// ForCriterion are the achievements a statescript identifier meets.
func (a *Achievements) ForCriterion(id uint64) []*Achievement { return a.byCriterion[id] }

// IsCriterion reports whether a statescript identifier meets an achievement. Safe on a nil table.
func (a *Achievements) IsCriterion(id uint64) bool { return a != nil && len(a.byCriterion[id]) > 0 }

// IDs are the achievements' ids, in GUID order.
func (a *Achievements) IDs() []uint64 {
	out := make([]uint64, len(a.List))
	for i, e := range a.List {
		out[i] = e.ID
	}
	return out
}

// AnyOwner reports whether a career stat owner stands for every hero or every map (low word 0xFFFFFFFE or 0xFFFFFFFF),
// as the career profile's own lists write it (data/lobby_career_stats_174.json).
func AnyOwner(owner uint64) bool { return owner == 0 || uint32(owner) >= 0xFFFFFFFE }
