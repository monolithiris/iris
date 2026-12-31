// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package stats is a player's match stats, as the Tab board shows them.
//
// What the board reads:
//
// - The client opens it itself: its HUD makes a local entity and starts graph 041C on it
// , whose SubScript 01BE holds the board (presenter STUStatescriptStateUXMatchStatus, screen 0403.05A) while the
// Scoreboard key (logical button 77, or 78 to toggle) is down.
// - Its rows are every player entity with a slot (component 74) and a team (component 25 from 26), split by the
// relation to the local player: the name, level and rank come from their card (20308), the hero
// from component 75 (the match sends both).
// - Its own numbers are the local player's component 64: fields 5-12 name 8
// stats (062 GUIDs) with their values in 21-28 and a medal each in 37-44, fields 13-18 name 6 more with values
// in 29-34. A GUID of 0 is no entry. The client prints a stat's name and its value the way the stat's display
// type says: a count rounded ("n0"), a fraction as a percentage ("p0"), seconds as a time. A
// medal (the stat item's Rank, 005A.05E) is 1 gold, 2 silver, 3 bronze, 0 none. Fields 5-34 and 37-44 are
// owner-only (field flag 0x10), so only the player's own client gets them.
// - Which stats: the game data's lists (data/game_stats_174.json): the player stats
// of 0051.054 (eliminations, objective kills, objective time, hero damage, healing, deaths; some modes list
// others) in the medal slots, the hero's own stats (075) in the other six. Which list goes in which slots is
// unverified: the medals and the slot counts fit (8 >= the 6 player stats, every hero list has 5 or 6 entries).
// - Medals are server rules, not read from the client (unverified): among teammates, the best of each stat gets gold,
// the second silver, the third bronze, for a value above 0 and a stat the data does not flag (Deaths).
//
// The combat code raises the stat events of what a player did on the player's record (Record.Event, Kill, Died, Shot), which
// add to every stat the install's stat assets count them in (Table), the board's and the career's; the match sends the
// component when the numbers change and gives the career its stored stats at the game over (Record.Career).
package stats

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/onfire"
)

// Layout of component 64's board fields.
const (
	MedalSlots, OtherSlots = 8, 6
	MedalStat, OtherStat   = 5, 13  // the first field of each list's stat GUIDs
	MedalValue, OtherValue = 21, 29 // and of their values
	Medal                  = 37     // the first medal field
	Gold, Silver, Bronze   = 1, 2, 3
)

const statsFileName = "game_stats_174.json"

// Entry is a scoreboard stat and its career comparisons.
type Entry struct {
	Stat        uint64
	NoMedal     bool
	Average     uint64
	HeroAverage uint64
}

type listFile struct {
	Default [][4]json.RawMessage            `json:"default"`
	Modes   map[string][][4]json.RawMessage `json:"modes"`
}

type lists struct {
	def   []Entry
	modes map[uint64][]Entry
}

func (l listFile) decode() lists {
	out := lists{def: entriesOf(l.Default), modes: make(map[uint64][]Entry, len(l.Modes))}
	for key, raw := range l.Modes {
		if mode, err := statKey(key); err == nil {
			out.modes[mode] = entriesOf(raw)
		}
	}
	return out
}

func (l lists) pick(mode uint64) []Entry {
	if list, ok := l.modes[mode]; ok {
		return list
	}
	return l.def
}

func statKey(text string) (uint64, error) {
	return strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
}

// entriesOf reads each stat, its medal flag and optional average GUIDs.
func entriesOf(raw [][4]json.RawMessage) []Entry {
	guid := func(item json.RawMessage) uint64 {
		var text string
		_ = json.Unmarshal(item, &text)
		n, _ := statKey(text)
		return n
	}
	out := make([]Entry, 0, len(raw))
	for _, row := range raw {
		flag := strings.TrimSpace(string(row[1]))
		out = append(out, Entry{
			Stat: guid(row[0]), NoMedal: flag != "0" && flag != "false",
			Average: guid(row[2]), HeroAverage: guid(row[3]),
		})
	}
	return out
}

type file struct {
	Player listFile            `json:"player"`
	Heroes map[string]listFile `json:"heroes"`
	Stats  map[string]int      `json:"stats"`
}

// Data is the board's stat schema indexed by game GUID.
type Data struct {
	player  lists
	heroes  map[uint64]lists
	display map[uint64]int
}

// Load reads game_stats_174.json from the data folder.
func Load(dataDir string) (*Data, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, statsFileName))
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}
	d := &Data{
		player: f.Player.decode(), heroes: make(map[uint64]lists, len(f.Heroes)),
		display: make(map[uint64]int, len(f.Stats)),
	}
	for key, l := range f.Heroes {
		if hero, err := statKey(key); err == nil {
			d.heroes[hero] = l.decode()
		}
	}
	for key, kind := range f.Stats {
		if stat, err := statKey(key); err == nil {
			d.display[stat] = kind
		}
	}
	return d, nil
}

func copyEntries(entries []Entry) []Entry {
	return append(make([]Entry, 0, len(entries)), entries...)
}

// PlayerStats are the stats the board lists as the player stats in a game mode.
func (d *Data) PlayerStats(mode uint64) []Entry { return copyEntries(d.player.pick(mode)) }

// HeroStats are the stats the board lists for a hero in a game mode; none for an unknown hero.
func (d *Data) HeroStats(hero, mode uint64) []Entry {
	l, ok := d.heroes[hero]
	if !ok {
		return nil
	}
	return copyEntries(l.pick(mode))
}

// DisplayType is how the client prints the stat's value (STUStatDisplayType): 0 a count, 2 a fraction, 8 seconds.
func (d *Data) DisplayType(stat uint64) (int, bool) {
	t, ok := d.display[stat]
	return t, ok
}

// The stat events (STUStatEvent) the engine raises, by their numbers in the game's data. Each one's meaning is read from the
// names of the counters whose m_primaryEvent it is (the install's stat assets, build 104319, with the stat names of the kb):
// VERIFIED where the event's every counter names it (0 Final Blows 0x...2B; 1 Eliminations 0x...1F, their bests and Kill
// Streak - Best 0x...223; 2 Solo Kills; 3 Deaths 0x...2A; 5 All Damage Done 0x...1BF; 6 Damage Taken 0x...191; 7 Healing Done
// 0x...1C1; 8 Healing Received; 9 Shots Fired; 10 Shots Hit; 12 Critical Hits; 14 Time Played 0x...21 and its "Since" copies;
// 21 Critical Hit Kills; 25 Games Played; 26 Games Won; 30 Assists; 37, 38, 39 the gold, silver and bronze Medals; 40 Time Spent
// on Fire; 47 Offensive Assists; 49 Environmental Kills; 50 Environmental Deaths; 51 Medals; 52 Cards; 61 Games Tied; 62 Hero
// Damage Done 0x...4B7; 63 Shots Missed; 48 Defensive Assists 0x...3DA, its best 0x...3DC and the career's 0x...317). INFERRED: one hero's own counter shares an event with the common one (event 7 also
// counts a hero's Biotic Field Healing Done 0x...35D, event 47 Amplification Matrix Assists 0x...68F), so it gets the whole.
const (
	EventFinalBlow, EventElimination, EventSoloKill, EventDeath    = 0, 1, 2, 3
	EventDamage, EventDamageTaken, EventHealing, EventHealed       = 5, 6, 7, 8
	EventShotFired, EventShotHit, EventCriticalHit                 = 9, 10, 12
	EventTimePlayed, EventCriticalHitKill                          = 14, 21
	EventGamePlayed, EventGameWon, EventGameTied                   = 25, 26, 61
	EventAssist, EventOffensiveAssist, EventDefensiveAssist        = 30, 47, 48
	EventGoldMedal, EventSilverMedal, EventBronzeMedal, EventMedal = 37, 38, 39, 51
	EventOnFire, EventCard                                         = 40, 52
	EventEnvironmentalKill, EventEnvironmentalDeath                = 49, 50
	EventHeroDamage, EventShotMissed                               = 62, 63
)

// The objective's stat events. 44 and 46 by their counters (VERIFIED as above: 44 Objective Time 0x...31D and its bests, 46
// Objective Kills 0x...31C and its bests). The others by the graphs that raise them, the only ones (MEASURED, gdump of the d104
// graph data), timed states over the bodies on an objective:
// - the capture point's 0x0E8E: 10400 are the bodies of the team taking it and 10401 the owners' (count #9865). Takers and
// no owners: 17 over 10400 (pos 73, under n19's false branch, n90 and n39 setting 9876). Takers and owners: 9872 (the
// contest, n34) and 42 over 10401 (pos 75) with 41 over 10400 (pos 76). Owners alone: none.
// - the payload's 0x1225: pushers 12622 (in 6815) and defenders 12623 (in 6816). Pushers: 22 over 12622 (pos 207, 9876 =
// count(#6815) > 0), contested or not. Both: also 41 over 12622 and 42 over 12623 (pos 214, 215, 9872). Defenders alone:
// none.
//
// So 41 and 42 run only while the objective is contested (a match alone on Eichenwalde's point A and payload, 2026-11-16:
// 17, 18 and 22, never 41 or 42), 17 and 41 never at once, and a pusher's 22 and 41 at once. No stat asset counts any of
// them (tools/statdump --list).
const (
	EventPointCaptureTime, EventPayloadPushTime = 17, 22
	EventObjectiveAttack, EventObjectiveDefense = 41, 42
	EventObjectiveTime, EventObjectiveKill      = 44, 46
)

// ObjectiveEvent reports whether a stat event is time on an objective: 17, 22, 41 or 42.
func ObjectiveEvent(event int) bool {
	switch event {
	case EventPointCaptureTime, EventPayloadPushTime, EventObjectiveAttack, EventObjectiveDefense:
		return true
	}
	return false
}

// objectiveGrace is how many ticks after it was last marked on an objective (OnTheObjective) a player still counts as on it
// for an objective kill (OnObjective): the objective's lists are read every tick and a body that dies leaves them.
// HYPOTHESIS: a quarter of a second is wide enough for the order of the graphs and the combat in a tick and narrow enough to
// count no kill made off the objective; refuted by a retail board whose objective kills count a kill just off the point.
const objectiveGrace = 16

// How the career keeps a stored stat: its update type (STUStat m_updateType) and time frame (m_timeframe). MEASURED
// (tools/statdump --list, build 104319): update 0 a sum, 1 the highest, 2 the lowest; frame 3 the lifetime, 2 one game, 1 one
// life, 6 one run. A run is what one TrackStat names: all 33 stats of frame 6 are of event 67 (only a graph's TrackStat
// raises them), and the graphs give each a whole run at once. Transcendence Healing - Best 0x...23B: Zenyatta's 0x017B adds
// each heal of the ultimate to v1951 (pos 19) and, at the end of the ultimate's state (0x017B pos 8 m_onEndPlug), tracks
// v1951 (pos 36) and sets it to 0 (pos 37), so one TrackStat is one use; Multikill - Best 0x...346 and 0x...348 are one
// TrackStat of the multikill's count (0x0215 pos 31, v2023); the PvE modes' best scores and Cassidy's Fastest Gun (the lowest)
// are the same kind.
const (
	updateSum, updateHighest, updateLowest = 0, 1, 2
	frameLife, frameLifetime, frameRun     = 1, 3, 6
)

// Source is the install's stat assets as the career reads them (graph.Store): the stats each stat event adds to, and the
// update type and time frame of each stored stat (false for a derived one, which the client computes).
type Source interface {
	StatsOf(event int) []uint64
	StatKind(stat uint64) (update, frame int, ok bool)
}

// maxEvent bounds the stat events a Table reads from its source (MEASURED: the install's highest is 68).
const maxEvent = 256

// Table is what each stat event adds to and how each stat is kept, read once (a match's, from its graph data).
type Table struct {
	src        Source
	events     map[int][]entry
	ratioBests map[uint64]uint64
}

type ratioSource interface {
	DerivedSource
	StatRatioBests() map[uint64]uint64
}

// entry is a stat an event adds to and how.
type entry struct {
	stat uint64
	keep keep
}

// keep is how a record keeps a stat it is given an amount of: a sum (a lifetime total, the best of one game, which is the
// match's sum, and every derived total of the board), the highest sum of one life, the highest amount (the best of one run:
// each amount is a run), or the lowest amount.
type keep uint8

const (
	sum keep = iota
	lifeBest
	runBest
	lowest
)

func keepOf(update, frame int, ok bool) keep {
	switch {
	case ok && update == updateHighest && frame == frameLife:
		return lifeBest
	case ok && update == updateHighest && frame == frameRun:
		return runBest
	case ok && update == updateLowest:
		return lowest
	}
	return sum
}

// NewTable reads the stat events of the install's stat assets; a source that has none (nil, or graph data without its stats)
// gives the board's own (NewRecord).
func NewTable(src Source) *Table {
	if src == nil {
		return boardTable
	}
	if t := newTable(src); len(t.events) > 0 {
		return t
	}
	return boardTable
}

func newTable(src Source) *Table {
	t := &Table{src: src, events: map[int][]entry{}}
	if ratios, ok := src.(ratioSource); ok {
		t.ratioBests = ratios.StatRatioBests()
	}
	for event := 0; event < maxEvent; event++ {
		for _, stat := range src.StatsOf(event) {
			t.events[event] = append(t.events[event], entry{stat, keepOf(src.StatKind(stat))})
		}
	}
	return t
}

// boardSource is the stat assets of a record made without the install's (NewRecord: a test's): the board's numbers of the
// events the combat raises, as the install has them (MEASURED, stat assets: Eliminations 0x...25 the total over 0x...1F, Deaths
// 0x...29 over 0x...2A, Hero Damage Done 0x...4B8 over 0x...4B7, Healing Done 0x...1D1 over 0x...1C1).
type boardSource struct{}

var boardEvents = map[int][]uint64{
	EventFinalBlow:   {guidname.StatFinalBlows},
	EventElimination: {guidname.StatHeroEliminations, guidname.StatEliminations, guidname.StatKillstreakBest},
	EventDeath:       {guidname.StatDeaths},
	EventHealing:     {guidname.StatHeroHealing, guidname.StatHealing},
	EventHeroDamage:  {guidname.StatHeroDamage},
	EventTimePlayed:  {guidname.StatTimePlayed},
}

var boardTable = newTable(boardSource{})

func (boardSource) StatsOf(event int) []uint64 { return boardEvents[event] }

func (boardSource) StatKind(stat uint64) (update, frame int, ok bool) {
	switch stat {
	case guidname.StatFinalBlows, guidname.StatHeroEliminations, guidname.StatHeroHealing, guidname.StatTimePlayed:
		return updateSum, frameLifetime, true
	case guidname.StatKillstreakBest:
		return updateHighest, frameLife, true
	}
	return 0, 0, false
}

// Record is one player's numbers in this match, by stat GUID.
type Record struct {
	values map[uint64]float64
	writes uint64                // Writes
	ratios map[uint64][2]float64 // primary and secondary samples of a best ratio
	// life is this life's sums of the stats kept as the best of one life (Eliminations - Most in Life, Kill Streak - Best): a
	// death and a switch to another hero end the life (Died, PlayAs).
	life map[uint64]float64
	// What the weapon accuracy is made from: the shots fired and the ones that hit; seconds is the time played (event 14).
	fired, hit int
	seconds    float64
	// The same numbers per hero played (a page each on the summary): every change also goes into the record of the hero being
	// played (PlayAs). Hero records keep no heroes of their own.
	heroes map[uint64]*Record
	played []uint64
	hero   uint64
	table  *Table
	// objective is the tick the player was last on an objective (OnTheObjective), onObjective whether it ever was, and
	// counted the seconds of objective time already counted at that tick (ObjectiveTime).
	objective   int
	onObjective bool
	counted     float64
}

// PlayAs makes the hero the one this record's next changes also count for (0: none). A switch to another hero ends the life of
// the hero left (its bests of one life).
func (r *Record) PlayAs(hero uint64) {
	if old := r.current(); old != nil && hero != r.hero {
		clear(old.life)
	}
	r.hero = hero
	if hero == 0 {
		return
	}
	if r.heroes == nil {
		r.heroes = map[uint64]*Record{}
	}
	if r.heroes[hero] == nil {
		r.heroes[hero] = NewRecordOf(r.table)
		r.played = append(r.played, hero)
	}
}

// Played is the heroes played, in the order they were first played.
func (r *Record) Played() []uint64 { return slices.Clone(r.played) }

// OfHero is the numbers the record counted while the hero was played (nil: never played).
func (r *Record) OfHero(hero uint64) *Record { return r.heroes[hero] }

// Longest is the hero played the most seconds (event 14), the first played of equals; 0 for none.
func (r *Record) Longest() uint64 {
	var best uint64
	most := -1.0
	for _, h := range r.played {
		if s := r.heroes[h].seconds; s > most {
			best, most = h, s
		}
	}
	return best
}

// current is the record of the hero being played, nil when none.
func (r *Record) current() *Record {
	if r.hero == 0 {
		return nil
	}
	return r.heroes[r.hero]
}

// NewRecord starts an empty record that counts the board's own stats (no install's stat assets).
func NewRecord() *Record { return NewRecordOf(boardTable) }

// NewRecordOf starts an empty record whose events add to the table's stats (nil: the board's own).
func NewRecordOf(t *Table) *Record {
	if t == nil {
		t = boardTable
	}
	return &Record{values: map[uint64]float64{}, table: t}
}

// Without is a copy of the record with some stats left out.
func (r *Record) Without(left ...uint64) *Record {
	out := NewRecord()
	for k, v := range r.values {
		if !slices.Contains(left, k) {
			out.values[k] = v
		}
	}
	return out
}

// Reset empties the record, its hero pages and its life, as at the match's start: what was counted before (the setup's
// fights) is dropped. The hero being played stays the one played, with an empty page.
func (r *Record) Reset() {
	hero := r.hero
	*r = Record{values: map[uint64]float64{}, table: r.table, writes: r.writes + 1}
	r.PlayAs(hero)
}

// Event raises a stat event of the amount: it goes to every stat the table's event adds to, each kept its way, in the record
// and the hero being played's.
func (r *Record) Event(event int, amount float64) {
	r.event(event, amount)
	if h := r.current(); h != nil {
		h.event(event, amount)
	}
}

// EventOn raises a stat event for one hero played (the game played and its medals, on the hero played longest): in the record
// and that hero's (none when it was not played).
func (r *Record) EventOn(hero uint64, event int, amount float64) {
	r.event(event, amount)
	if h := r.heroes[hero]; h != nil {
		h.event(event, amount)
	}
}

func (r *Record) event(event int, amount float64) {
	if event == EventTimePlayed {
		r.seconds += amount
	}
	for _, e := range r.table.events[event] {
		r.keep(e.stat, amount, e.keep)
	}
}

// ObjectiveTime counts the seconds of a report of objective time at the tick (an ObjectiveEvent) as Objective Time (event
// 44), once a tick however many reports name the player then: a tick's time is the most of its reports. Only Capture the
// Flag's own body script raises 44 (0x0DAA pos 9, a timed state over its owner while it holds the flag, which the mode's
// 0x0CDE n152 and n153 tell it with 0x762; MEASURED: the mode 0x0230000000000007 is the only asset that names 0x0DAA,
// tools/refs.py), so on Escort, Hybrid, Assault and Control no graph raises it, and a match there filed none (2026-11-16,
// Eichenwalde). There the time on the objective is the engine's: INFERRED that it is the time of 17, 22, 41 and 42, the
// events of a body taking a point, pushing a payload or on a contested one, counted once; refuted by a retail board whose
// objective time moves at another rate, or moves for a defender alone on a point or by a payload, which no graph names.
func (r *Record) ObjectiveTime(tick int, amount float64) {
	r.OnTheObjective(tick)
	if amount > r.counted {
		r.Event(EventObjectiveTime, amount-r.counted)
		r.counted = amount
	}
}

// OnTheObjective marks the player on an objective at the tick: a report of objective time (ObjectiveTime), or the objective's
// own list of the bodies on it naming the player's body that tick (the match's objective presence: a control point's bodies in
// its zone, a cart's attackers and defenders in its reach), contested or not. So a defender alone on a point is on it, though
// no graph raises it time there.
func (r *Record) OnTheObjective(tick int) {
	if r != nil && (!r.onObjective || tick != r.objective) {
		r.objective, r.onObjective, r.counted = tick, true, 0
	}
}

// OnObjective reports whether the player was on an objective within objectiveGrace ticks before the tick. An objective
// kill (event 46) is an elimination of an enemy while the player or the enemy is on an objective, after Capture the Flag's
// own: 0x0DAA pos 5 to 8 raise 46 for the owner on each Eliminated (0093, sent for every elimination credit) of an enemy
// (relative filter 2) while the owner holds the flag (#9460) or the victim does (#393.id(9460)). INFERRED that a point's
// and a payload's objective kill is the same rule with being on it for holding the flag; refuted by a retail board whose
// objective kills count only final blows, or only the killer's place.
func (r *Record) OnObjective(tick int) bool {
	return r != nil && r.onObjective && tick >= r.objective && tick-r.objective <= objectiveGrace
}

func (r *Record) keep(stat uint64, amount float64, k keep) {
	r.writes++
	switch k {
	case lifeBest:
		if r.life == nil {
			r.life = map[uint64]float64{}
		}
		r.life[stat] += amount
		if r.life[stat] > r.values[stat] {
			r.values[stat] = r.life[stat]
		}
	case runBest:
		r.values[stat] = max(r.values[stat], amount)
	case lowest:
		if v, ok := r.values[stat]; !ok || amount < v {
			r.values[stat] = amount
		}
	default:
		r.values[stat] += amount
	}
}

// Add adds to a stat (a graph's TrackStat, a mode's own stat), kept its way: the best of one life from this life's sum, the
// best of one run the highest amount, the lowest the lowest amount, any other summed.
func (r *Record) Add(stat uint64, amount float64) {
	if _, ratio := r.table.ratioBests[stat]; ratio {
		r.addRatio(stat, amount, 0)
		return
	}
	k := keepOf(r.table.src.StatKind(stat))
	r.keep(stat, amount, k)
	if h := r.current(); h != nil {
		h.keep(stat, amount, k)
	}
}

// AddSecondary counts the denominator of a graph's best ratio.
func (r *Record) AddSecondary(stat uint64, amount float64) {
	if _, ratio := r.table.ratioBests[stat]; ratio {
		r.addRatio(stat, amount, 1)
	}
}

// addRatio also keeps the sample on the hero played when the graph reports it.
func (r *Record) addRatio(stat uint64, amount float64, operand int) {
	if r.ratios == nil {
		r.ratios = map[uint64][2]float64{}
	}
	sample := r.ratios[stat]
	sample[operand] += amount
	r.ratios[stat] = sample
	if h := r.current(); h != nil {
		h.addRatio(stat, amount, operand)
	}
}

// Eliminate counts an elimination credit (damage within the credit window of a death): event 1, which the killstreak counts.
func (r *Record) Eliminate() { r.Event(EventElimination, 1) }

// Kill counts a kill: the elimination, and the final blow that only the killer gets.
func (r *Record) Kill() {
	r.Event(EventElimination, 1)
	r.Event(EventFinalBlow, 1)
}

// Died counts a death and ends the life (the killstreak and every best of one life).
func (r *Record) Died() {
	if h := r.current(); h != nil {
		h.died()
	}
	r.died()
}

func (r *Record) died() {
	r.event(EventDeath, 1)
	clear(r.life)
}

// Shot counts a weapon shot, and whether it hit (events 9 and 10, or 63 the miss): the weapon accuracy is the share of shots
// that hit.
func (r *Record) Shot(hit bool) {
	if h := r.current(); h != nil {
		h.shot(hit)
	}
	r.shot(hit)
}

func (r *Record) shot(hit bool) {
	r.fired++
	r.event(EventShotFired, 1)
	if hit {
		r.hit++
		r.event(EventShotHit, 1)
	} else {
		r.event(EventShotMissed, 1)
	}
	r.accuracy()
}

// Hit makes a shot already counted a hit (a rocket, which lands after it was fired): a miss less; never more hits than shots.
func (r *Record) Hit() {
	if h := r.current(); h != nil {
		h.landed()
	}
	r.landed()
}

func (r *Record) landed() {
	if r.hit < r.fired {
		r.hit++
		r.event(EventShotHit, 1)
		r.event(EventShotMissed, -1)
		r.accuracy()
	}
}

func (r *Record) accuracy() {
	if r.fired > 0 {
		r.writes++
		r.values[guidname.StatWeaponAccuracy] = float64(r.hit) / float64(r.fired)
	}
}

// Set sets a stat.
func (r *Record) Set(stat uint64, value float64) {
	r.writes++
	r.values[stat] = value
	if h := r.current(); h != nil {
		h.Set(stat, value)
	}
}

// Writes counts what may have changed a value of the record: the same count, the same values.
func (r *Record) Writes() uint64 {
	if r == nil {
		return 0
	}
	return r.writes
}

// Value is a stat's value, 0 when it has none.
func (r *Record) Value(stat uint64) float64 { return r.values[stat] }

// Lookup returns a stat's value and whether the record keeps it.
func (r *Record) Lookup(stat uint64) (float64, bool) {
	value, ok := r.values[stat]
	return value, ok
}

// Values is a copy of every stat the record holds.
func (r *Record) Values() map[uint64]float64 { return maps.Clone(r.values) }

// Shots are the weapon shots counted and the ones of them that hit (the weapon accuracy's parts).
func (r *Record) Shots() (fired, hit int) { return r.fired, r.hit }

// Career is the record's numbers as the career keeps them, by each stored stat's update type and time frame
// (Source.StatKind): totals the lifetime sums (update 0, frame 3), bests the highest of one life, one game or one run (update 1;
// one game's is the match's sum, one run's the highest amount one TrackStat gave), lowest the lowest (update 2).
// Best ratios use the match's inputs. A derived stat (the board's totals, every ratio, the all-heroes numbers) and a stored total of one game
// (update 0, frame 2: an input the client derives from) are in none. Zero totals and bests are left out.
func (r *Record) Career() (totals, bests, lowest map[uint64]float64) {
	put := func(m *map[uint64]float64, stat uint64, v float64) {
		if *m == nil {
			*m = map[uint64]float64{}
		}
		(*m)[stat] = v
	}
	for stat, v := range r.values {
		update, frame, ok := r.table.src.StatKind(stat)
		switch {
		case !ok:
		case update == updateSum && frame == frameLifetime && v != 0:
			put(&totals, stat, v)
		case update == updateHighest && v != 0:
			put(&bests, stat, v)
		case update == updateLowest:
			put(&lowest, stat, v)
		}
	}
	if r.fired > 0 {
		put(&bests, guidname.StatWeaponAccuracyBest, float64(r.hit)/float64(r.fired))
	}
	for best, total := range r.table.ratioBests {
		if best == guidname.StatWeaponAccuracyBest {
			continue
		}
		if value, ok := r.matchRatio(best, total); ok && value >= 0 && value <= 1 {
			put(&bests, best, value)
		}
	}
	return totals, bests, lowest
}

func (r *Record) matchRatio(best, total uint64) (float64, bool) {
	if sample, found := r.ratios[best]; found {
		if sample[1] > 0 {
			return sample[0] / sample[1], true
		}
		return 0, false
	}
	if source, ok := r.table.src.(ratioSource); ok && total != 0 {
		return ResolveValue(source, r.Lookup, total)
	}
	return 0, false
}

// MedalsOf gives the record of one team at index the medal of each player stat: gold, silver and bronze for the three best
// values above 0 of the team (unverified; ties keep the team's order).
func (d *Data) MedalsOf(teamSize int, mode uint64, index int, value func(int, uint64) float64) map[uint64]int {
	out := map[uint64]int{}
	type score struct {
		index int
		value float64
	}
	var room [12]score
	for _, e := range d.player.pick(mode) {
		if e.NoMedal {
			continue
		}
		scored := room[:0]
		for k := range teamSize {
			if v := value(k, e.Stat); v > 0 {
				scored = append(scored, score{k, v})
			}
		}
		slices.SortStableFunc(scored, func(a, b score) int { return cmp.Compare(b.value, a.value) })
		for place, s := range scored[:min(3, len(scored))] {
			if s.index == index {
				out[e.Stat] = Gold + place
			}
		}
	}
	return out
}

// Component fills the board's player and hero slots. Empty slots clear stats from the previous hero.
func (d *Data) Component(mode, hero uint64, medal map[uint64]int, playerValue, heroValue func(uint64) float64) []any {
	values := make([]any, onfire.Fields())
	var heroList []Entry
	if hero != 0 {
		heroList = d.heroes[hero].pick(mode)
	}
	for _, l := range []struct {
		entries              []Entry
		slots, statF, valueF int
		value                func(uint64) float64
	}{
		{d.player.pick(mode), MedalSlots, MedalStat, MedalValue, playerValue},
		{heroList, OtherSlots, OtherStat, OtherValue, heroValue},
	} {
		for k := 0; k < l.slots; k++ {
			var stat uint64
			if k < len(l.entries) {
				stat = l.entries[k].Stat
			}
			values[l.statF+k] = stat
			if stat != 0 {
				values[l.valueF+k] = float32(l.value(stat))
			} else {
				values[l.valueF+k] = float32(0)
			}
		}
	}
	for k := 0; k < MedalSlots; k++ {
		stat := values[MedalStat+k].(uint64)
		if stat != 0 {
			values[Medal+k] = medal[stat]
		} else {
			values[Medal+k] = 0
		}
	}
	return values
}
