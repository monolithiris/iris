// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"cmp"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
)

// The mission's encounter script (docs/RETRIBUTION.md, round 23), as Rialto's entity chunk and the spawn table 0D6
// 0x0AB0000000000002 hold it (DATA; data/retribution_encounter_174.json, tools/extract_retribution_encounter.py):
// - 11 directors: placeables of definition 0x2012 whose STUECAIEncounterInstanceData names two areas of the map's area chunk (a start
// volume, m_triggerArea, and the fight's, m_encounterArea), the graphs 0x1289 (the director: on 0xA57, which 0x14D5 holds to
// everyone, it runs its entries in the order of its 0x3383 override) and 0x128A (one entry: its overrides are the
// entry's numbers), and the graph that disables it once a phase message of the objective graph 0x105C ends (0x129C:
// 0x9E4, the rendezvous; 0x1295: 0x9E3, the breach; 0x1297: 0x9E5, the hold; 0x1452: 0xA07, the dropship);
// - an entry's sources: spawners (placeables with STUAIPvESpawnComponentInstanceData: the doors 0x23ED, side doors 0x2314, boats 0x22E8, dropships
// 0x22EF, zipline points 0x23D7; each slot names a spawn group of the table) and spawn-point groups (definition 0x20D8,
// STUAISmartObjectInstanceData: tags, and spots, placeables of 0x20DC/0x20DD/0x20F4 ... which run 0x121D) named by tag;
// - the table's 40 groups: unit kinds (0D7: Trooper, Sniper, Heavy Assault, Assassin, Enforcer) with delays.
//
// What 0x128A's native nodes do with the numbers (STUStatescriptStateRegisterSpawnRequest, the spawn, and its waits) is the client, not the
// data: Entry's methods read them as INFERRED from where 0x128A puts them (named by the override identifiers).
type Encounter struct {
	Groups    map[string][]GroupUnit `json:"groups"`
	Spawners  []Spawner              `json:"spawners"`
	Points    []Point                `json:"points"`
	Directors []Director             `json:"directors"`
	// Arrivals are the clips the units and the arrival props play when they come with a spawn group: owner (a unit's hero, a
	// prop's definition) -> group -> the selectors of the owner's blend set for it (round 24, DATA: m_metadataItems).
	Arrivals map[string]map[string][]ArrivalClip `json:"arrivals"`
	// Roots are the arrival clips' root tracks by blend set and alias (RootsFile); not in the encounter file itself.
	Roots map[string]map[string]*RootTrack `json:"-"`
}

// ArrivalClip is a blend set's selector of an arrival clip: the slot value its identifier 0x2994 must have, and the alias.
type ArrivalClip struct {
	Slot  int    `json:"slot"`
	Alias string `json:"alias"`
}

// GroupUnit is a unit of a spawn group: its hero, its delay after the group's first, and whether it drops from a dropship
// (the table's per-unit graph 0x13B4: a ray down, a fall loop 0x553 and a landing 0x554).
type GroupUnit struct {
	Hero  string  `json:"hero"`
	Delay float64 `json:"delay"`
	Drop  bool    `json:"drop"`
}

// Spawner is an arrival prop: where it stands, its facing (degrees), the difficulties it serves and its slots' groups.
type Spawner struct {
	Index int        `json:"index"`
	At    [3]float64 `json:"at"`
	Yaw   float64    `json:"yaw"`
	// Definition is the prop's entity definition: the doors 0x23ED, side doors 0x2314, boats 0x22E8, dropships 0x22EF ...
	Definition string   `json:"definition"`
	Min        int      `json:"min"` // difficulties, Normal 1 to Legendary 4
	Max        int      `json:"max"`
	Groups     []string `json:"groups"`
	// Stay and Hold are the door's keep-open flag and alarm hold in seconds (round 27, DATA: STUAIPvESpawnComponentInstanceData m_restrictToAISpawnRequests, set on the
	// breach's five balcony doors, and m_suppressOpenAndUnitSpawnsBotCountLimit, 5, 7 and 11 on 261, 493 and 1458, -1 elsewhere). The unit's spawn graph 0xF68
	// passes its 0x817's .470/.471 on to the prop in 0x7C8 (n7), whose 0xF65 reads them as #10738 (n22: the door stays open) and
	// #10739 (n15: the alarm light #1926 held that long after the clip). INFERRED: that the native spawn node fills .470/.471 with
	// these two fields (their kinds and the doors they are set on fit; no other field of the spawner is a bool and a time).
	Stay bool    `json:"stay"`
	Hold float64 `json:"hold"`
}

// Spot is a spawn spot of a point group (round 25, DATA). Its unit is its definition's spawn group (STUAISmartObjectSpawnLocationComponent: 0x20D9 the
// trooper's 0x3157, 0x20DF the enforcer's 0x31FC, 0x20DD the sniper's 0x31FB, 0x20DB the assassin's 0x31FD, 0x20DC the heavy
// assault's 0x31FE, 0x20F4 the gunship's 0x320F, 0x2493 the boat's 0x3759); Intro: its unit graphs (STUAISmartObjectSpawnLocationInstanceData) hold 0x13FB,
// the specials' cut-scene graph (the clip alias 0x13C, 0x9DB to the players): three spots of the map, the sniper's 334, the
// assassin's 1818, the heavy assault's 89; Puppet: its 0x13FB's 0x3690 (#13968) is set, so n29 destroys the unit when the clip
// ends (the sniper's 334 alone); Story: its 0x1433's 0x36CE (#14030e), which the specials' graphs read only without All Heroes
// (89, 334, 1818 and the balcony sniper's 993). A vehicle's spot (its graph 0x1412, the gunship's, or 0x13A8, the boat's) names
// its passengers by difficulty (0x36D9..0x36DC; 0x3730) and the waypoint they get off at (0x35D2, its flight's end; 0x33C7).
type Spot struct {
	Index      int         `json:"index"`
	At         [3]float64  `json:"at"`
	Yaw        float64     `json:"yaw"`
	Group      string      `json:"group"`
	Intro      bool        `json:"intro"`
	Puppet     bool        `json:"puppet"`
	Story      bool        `json:"story"`
	Passengers [][]string  `json:"passengers"`
	Unload     *[3]float64 `json:"unload"`
	// Round 35, DATA: a vehicle's way (the map's 0x122 waypoints its graph names: the gunship's flight in from 0x35D1 and out
	// from 0x35D2, the boat's run from 0x33C7 to the quay) and its speed (#1002, the spot's 0x3EA).
	Path  []Segment `json:"path"`
	Leave []Segment `json:"leave"`
	Speed float64   `json:"speed"`
}

// Segment is a stretch of a vehicle's way from one waypoint to the next (STUWaypointInstanceData): P(t) = At + B t + A t^2 +
// C t^3 for t from 0 to 1 (P(1) is the next waypoint), Length metres long. Round 42 (live: the ships "freak out going back
// and forth" and look too fast): the stretches were read as At + C t + B t^2 + A t^3, which meets the same ends but whose
// curve is up to twice Length and doubles back; read so, every stretch's curve is its Length within 6% (DATA: all 99).
type Segment struct {
	At     [3]float64 `json:"at"`
	C      [3]float64 `json:"c"`
	B      [3]float64 `json:"b"`
	A      [3]float64 `json:"a"`
	Length float64    `json:"length"`
}

// WayLength is how long a way is, in metres.
func WayLength(way []Segment) float64 {
	sum := 0.0
	for _, s := range way {
		sum += s.arc()
	}
	return sum
}

// arcSteps is how many chords a segment's length is measured by.
const arcSteps = 256

// point is the segment's place at t.
func (s Segment) point(t float64) (at [3]float64) {
	for k := range 3 {
		at[k] = s.At[k] + t*(s.B[k]+t*(s.A[k]+t*s.C[k]))
	}
	return at
}

// arc is the segment's length along its curve (round 40: its Length field is up to half of it, and its t runs up to 4.5
// times faster in places than in others, so a vehicle paced by Length and t raced and jerked; live round 38).
func (s Segment) arc() float64 {
	sum, last := 0.0, s.At
	for i := 1; i <= arcSteps; i++ {
		p := s.point(float64(i) / arcSteps)
		sum += math.Sqrt((p[0]-last[0])*(p[0]-last[0]) + (p[1]-last[1])*(p[1]-last[1]) + (p[2]-last[2])*(p[2]-last[2]))
		last = p
	}
	return sum
}

// tAt is the t at which the segment's curve has run the distance (clamped to the segment).
func (s Segment) tAt(along float64) float64 {
	sum, last := 0.0, s.At
	for i := 1; i <= arcSteps; i++ {
		p := s.point(float64(i) / arcSteps)
		chord := math.Sqrt((p[0]-last[0])*(p[0]-last[0]) + (p[1]-last[1])*(p[1]-last[1]) + (p[2]-last[2])*(p[2]-last[2]))
		if sum+chord >= along && chord > 0 {
			return (float64(i-1) + (along-sum)/chord) / arcSteps
		}
		sum, last = sum+chord, p
	}
	return 1
}

// WayAt is the place a distance along the way (clamped to it), measured along its curve, and the way's direction there (not
// of unit length).
func WayAt(way []Segment, along float64) (at, dir [3]float64) {
	if len(way) == 0 {
		return at, dir
	}
	along = max(along, 0)
	for i, s := range way {
		length := s.arc()
		if along <= length || i == len(way)-1 {
			t := s.tAt(along)
			at = s.point(t)
			for k := range 3 {
				dir[k] = s.B[k] + t*(2*s.A[k]+3*t*s.C[k])
			}
			return at, dir
		}
		along -= length
	}
	return at, dir
}

// Vehicle reports whether the spot is a vehicle's with a way to fly or sail.
func (s Spot) Vehicle() bool {
	return len(s.Path) > 0 && (s.Group == GunshipGroup || s.Group == BoatGroup)
}

// The vehicles' spawn groups (their units are the spot's passengers), and the sniper spots' (0x20DD), as the encounter's
// file writes them.
var (
	GunshipGroup = guid.Format(guidname.IdentifierStaticSpawnGunship)
	BoatGroup    = guid.Format(guidname.IdentifierStaticSpawnBoat)
	SniperSpot   = guid.Format(guidname.IdentifierStaticSpawnSniper)
	AssassinSpot = guid.Format(guidname.IdentifierStaticSpawnAssassin)
	HeavySpot    = guid.Format(guidname.IdentifierHeavySpot)
)

// Units are the units the spot brings at the difficulty: a vehicle's passengers (a gunship's drop on ropes from its hover, as
// the dropships' 0x13B4 units: INFERRED), else its group's.
func (e *Encounter) Units(s Spot, difficulty int) []GroupUnit {
	if len(s.Passengers) == 0 {
		return e.Groups[s.Group]
	}
	var out []GroupUnit
	for _, h := range s.Passengers[min(max(difficulty, Normal), len(s.Passengers))-1] {
		out = append(out, GroupUnit{Hero: h, Drop: s.Group == GunshipGroup})
	}
	return out
}

// Mates are the spots that come with the spot: its point group's other spots under the tag, as the group is what a tag source
// counts (m_num: DATA, the groups are clusters, 1425's six units in two threes on the street, 891's two boats; the video has
// the street's squads and two boats at 10:02-10:12; INFERRED: that one count takes the whole group). A special's spot comes alone:
// a group's specials are the story's and All Heroes' ones for one place (719: 89 and 165).
func (e *Encounter) Mates(s Spot, tag string, difficulty int) []Spot {
	if s.special() {
		return []Spot{s}
	}
	for _, p := range e.Points {
		if slices.Contains(p.Tags, tag) && Serves(difficulty, p.Min, p.Max) &&
			slices.ContainsFunc(p.Spots, func(o Spot) bool { return o.Index == s.Index }) {
			return slices.DeleteFunc(slices.Clone(p.Spots), Spot.special)
		}
	}
	return []Spot{s}
}

// special reports whether the spot's unit is a sniper, an assassin or a heavy assault.
func (s Spot) special() bool {
	return s.Group == SniperSpot || s.Group == AssassinSpot || s.Group == HeavySpot
}

// Place is where the spot's units come: a vehicle's at its passengers' waypoint (round 35: a boat's at the end of its run, the
// quay; its 0x33C7 is where the run begins), else the spot.
func (s Spot) Place() [3]float64 {
	if s.Group == BoatGroup && len(s.Path) > 0 {
		at, _ := WayAt(s.Path, WayLength(s.Path))
		return at
	}
	if s.Unload != nil {
		return *s.Unload
	}
	return s.At
}

// Point is a spawn-point group: its tags, the difficulties it serves and its spots.
type Point struct {
	Index int      `json:"index"`
	Tags  []string `json:"tags"`
	Min   int      `json:"min"`
	Max   int      `json:"max"`
	Spots []Spot   `json:"spots"`
}

// Box is an oriented box of an area: rotation x y z w, centre, half extents.
type Box struct {
	Rotation [4]float64 `json:"Rotation"`
	Centre   [3]float64 `json:"Centre"`
	Half     [3]float64 `json:"Half"`
}

// Director is an encounter director: its start and fight areas, its entries' order, its first delay, the message it sends
// the objective graph when done (0x9FC ...: 0x105C's area-clear lines), the phase message whose end disables it.
type Director struct {
	Index      int      `json:"index"`
	Start      []Box    `json:"start"`
	Area       []Box    `json:"area"`
	Order      []string `json:"order"`
	Delay      *float64 `json:"delay"`
	Done       *string  `json:"done"`
	DisabledBy *string  `json:"disabled_by"`
	Entries    []Entry  `json:"entries"`
}

// Entry is one of a director's entries: its identifier, 0x128A's overrides (by the low hex digits of their identifiers),
// its spawners, the groups it allows at them (none: any), its tag sources, and the rule it runs under (nil: always).
type Entry struct {
	ID       string         `json:"id"`
	Params   map[string]any `json:"params"`
	Spawners []int          `json:"spawners"`
	Groups   []string       `json:"groups"`
	Tags     []TagSource    `json:"tags"`
	Rule     *EntryRule     `json:"rule"`
	// Weight (m_fightWeight: 0.5 on one entry, 1 on all others, left out) and Alternate (m_useOnlyOnce), DATA; what they do is the
	// native director's, INFERRED (Director.Pick).
	Weight    float64 `json:"weight"`
	Alternate bool    `json:"alternate"`
}

// EntryRule is when an entry runs (round 25, DATA): its STUAIFightConstraint_GameRuleSet source names flags the mode graph sets (0x100B n196 ->
// n197 on #10186e: n198 STUStatescriptActionAddAISpawningPvERulesetIdentifier 0x294C without the All Heroes rule, n199 0x27CA with it; n200 0x35F8 always), its
// STUAIFightConstraint_Difficulty source a difficulty window. E.g. the street director 1422's 0x3242: the story's (tag 0x4A3: the sniper's
// cut-scene spot 334) and three All Heroes' ones.
type EntryRule struct {
	Flags []string `json:"flags"`
	Min   int      `json:"min"`
	Max   int      `json:"max"`
}

// The flags 0x100B sets for the encounter (n198, n199), as the encounter's file writes them.
var (
	FlagStory     = guid.Format(guidname.IdentifierFlagStory)
	FlagAllHeroes = guid.Format(guidname.IdentifierFlagAllHeroes)
)

// Runs reports whether the entry runs in the mission.
func (e Entry) Runs(m Mission) bool {
	if e.Rule == nil {
		return true
	}
	for _, f := range e.Rule.Flags {
		if f == FlagStory && m.AllHeroes || f == FlagAllHeroes && !m.AllHeroes {
			return false
		}
	}
	return Serves(m.Difficulty, e.Rule.Min, e.Rule.Max)
}

// TagSource names the spawn-point groups of a tag, how many spots of them, and the difficulties it serves.
type TagSource struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
}

// EncounterFile is the encounter data's file in the data folder.
const EncounterFile = "retribution_encounter_174.json"

// LoadEncounter reads the encounter data; nil when the data folder has none.
func LoadEncounter(dataDir string) (*Encounter, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, EncounterFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e Encounter
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile(filepath.Join(dataDir, RootsFile)); err == nil {
		if err := json.Unmarshal(raw, &e.Roots); err != nil {
			return nil, err
		}
	}
	return &e, nil
}

// RootsFile holds the arrival clips' root tracks: blend set alias track.
const RootsFile = "retribution_arrival_roots_174.json"

// RootTrack is an arrival clip's root bone (bone 1) track (DATA: the clip's 006 animation): its length, and each position key's
// time and place in the unit's frame (x left, y up, z ahead, metres).
type RootTrack struct {
	Duration float64      `json:"d"`
	Times    []float64    `json:"t"`
	Places   [][3]float64 `json:"p"`
}

// At is the track's place t seconds into the clip, between its keys.
func (r *RootTrack) At(t float64) [3]float64 {
	n := len(r.Times)
	if n == 0 {
		return [3]float64{}
	}
	if t <= r.Times[0] {
		return r.Places[0]
	}
	for k := 1; k < n; k++ {
		if t <= r.Times[k] {
			f := 1.0
			if span := r.Times[k] - r.Times[k-1]; span > 0 {
				f = (t - r.Times[k-1]) / span
			}
			a, b := r.Places[k-1], r.Places[k]
			return [3]float64{a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f, a[2] + (b[2]-a[2])*f}
		}
	}
	return r.Places[n-1]
}

// Root is the unit's clip's root track; nil for none, or a clip whose root does not move.
func (e *Encounter) Root(unit, alias uint64) *RootTrack {
	t := e.Roots[GUIDText(BlendSet(unit))][GUIDText(alias)]
	if t == nil || len(t.Times) < 2 {
		return nil
	}
	return t
}

// GUID reads a hex GUID of the data ("0x02E0..."); 0 for none.
func GUID(text string) uint64 {
	n, _ := strconv.ParseUint(text, 0, 64)
	return n
}

// Num is an override's number; 0x128A's schema default when the entry has none (round 25: rounds 23-24 read 0). An
// override is one of the identifiers 0x128A reads, such as
// guidname.IdentifierMaxFightDuration; each row's note says which node reads it.
func (e Entry) Num(id uint64) float64 {
	if f, ok := e.Params[paramKey(id)].(float64); ok {
		return f
	}
	return defaults[id]
}

// Flag is a bool override (or its default).
func (e Entry) Flag(id uint64) bool { return e.Num(id) != 0 }

// paramKey is an override's key in the data: its identifier's index in hex, "3247".
func paramKey(id uint64) string { return strings.ToUpper(strconv.FormatUint(id&0xFFFFFFFF, 16)) }

// defaults are 0x128A's public schema (DATA, the graph's m_publicSchema): the values of the overrides an entry leaves out.
var defaults = map[uint64]float64{
	guidname.IdentifierStartDelay: 0, guidname.IdentifierMinFightDuration: 4, guidname.IdentifierMaxFightDuration: 30,
	guidname.IdentifierFewUnits: 10, guidname.IdentifierSpawnEvery: 5, guidname.IdentifierSpawnTotal: 0,
	guidname.IdentifierSpawnAlive: 0, guidname.IdentifierStopDead: 0, guidname.IdentifierStopLongest: 0,
	guidname.IdentifierSpawnNearest: 25, guidname.IdentifierSpawnFarthest: 70, guidname.IdentifierWaitDead: 0,
	guidname.IdentifierCountAlive: 0, guidname.IdentifierEndAlive: 0, guidname.IdentifierUseEnforcer: 1,
	guidname.IdentifierEndHoldoutSpawning: 0, guidname.IdentifierFinalEscapeSpawning: 0,
	// the schema's entries no name source names and the server does not read
	guidname.IdentifierUseEncounterCostTowardBudget: 0, guidname.IdentifierSpawnPostFillDelayMin: 0.25, guidname.IdentifierSpawnPostFillDelayMax: 0.5, guidname.IdentifierEncounter350B: 1, guidname.IdentifierVoicePreWait: 2,
}

// Text is an override's identifier or message; "" when none.
func (e Entry) Text(id uint64) string {
	s, _ := e.Params[paramKey(id)].(string)
	return s
}

// Endless is a budget the director never spends (9999, 99999 in the data): its entry ends only by its longest wait or the
// director's end.
const Endless = 9999

// Scores are the unit kinds' scores (0D7 m_spawnCost, DATA round 22), which the budgets count.
var Scores = map[uint64]float64{guidname.HeroTrooper: 100, guidname.HeroSniper: 200, guidname.HeroHeavyAssault: 300, guidname.HeroAssassin: 200, guidname.HeroEnforcer: 100}

// Serves reports whether a difficulty is in the window.
func Serves(d, lo, hi int) bool { return (lo == 0 || d >= lo) && (hi == 0 || d <= hi) }

// Phase is the objective phase whose message's end disables the director (DATA: 0x105C's states 113-116 hold 0x9E3, 0x9E4,
// 0x9E5 and 0x9E6, under which n49 holds 0xA07); -1 for none.
func (d Director) Phase() int {
	if d.DisabledBy == nil {
		return -1
	}
	switch GUID(*d.DisabledBy) {
	case guidname.MessagePhaseSurviveUntilBreach:
		return PhaseArming
	case guidname.MessagePhaseHeadToExtraction:
		return PhaseRendezvous
	case guidname.MessagePhaseSurviveUntilExtraction:
		return PhaseHold
	case guidname.MessagePhaseDropship:
		return PhaseDropship
	}
	return -1
}

// Steps are the director's entries in the order it runs them in the mission: each step of 0x3383 is a pick among the entries of
// its identifier (Pick); no order, every entry in turn. rng nil: the first that is left, for a reader of the data.
func (d Director) Steps(m Mission, rng *rand.Rand) []int {
	if len(d.Order) == 0 {
		var out []int
		for i, e := range d.Entries {
			if e.Runs(m) {
				out = append(out, i)
			}
		}
		return out
	}
	ran := map[int]bool{}
	var out []int
	for _, id := range d.Order {
		if i := d.Pick(id, m, ran, rng); i >= 0 {
			ran[i] = true
			out = append(out, i)
		}
	}
	return out
}

// Pick is the entry a step or a chain naming the identifier begins; -1 for none. DATA: several entries share an identifier and
// a director's order names it fewer times than it has entries (2195: 0x36B7 twice for five, each its own chain of gunships, boats
// and snipers; 1105: 0x31ED once for two) and m_fightWeight is a weight on one of them. INFERRED (the node is native): a weighted
// draw among those not begun, as the retail video's terrace plays chains in another order than the data lists them. Entries
// marked Alternate whose identifier nothing names (2195's two 0x3652: spawners 1171, 1504, 1983, 729) join the draw of the marked
// entries: no order or chain could reach them otherwise. An identifier with all its entries begun runs its first again.
func (d Director) Pick(id string, m Mission, ran map[int]bool, rng *rand.Rand) int {
	first := -1
	var left []int
	total := 0.0
	marked := false
	for i, e := range d.Entries {
		if e.ID != id || !e.Runs(m) {
			continue
		}
		marked = marked || e.Alternate
		if first < 0 {
			first = i
		}
		if !ran[i] {
			left = append(left, i)
			total += e.weight()
		}
	}
	if marked {
		for i, e := range d.Entries {
			if e.Alternate && e.Runs(m) && !ran[i] && !d.named(e.ID) {
				left = append(left, i)
				total += e.weight()
			}
		}
	}
	if len(left) == 0 {
		return first
	}
	if rng == nil {
		return left[0]
	}
	draw := rng.Float64() * total
	for _, i := range left {
		if draw -= d.Entries[i].weight(); draw < 0 {
			return i
		}
	}
	return left[len(left)-1]
}

// named reports whether an order step or a chain names the identifier.
func (d Director) named(id string) bool {
	if slices.Contains(d.Order, id) {
		return true
	}
	return slices.ContainsFunc(d.Entries, func(e Entry) bool { return e.Text(guidname.IdentifierNextEntry) == id })
}

// weight is the entry's weight in a draw (Pick): 1 when the data leaves it out.
func (e Entry) weight() float64 {
	if e.Weight > 0 {
		return e.Weight
	}
	return 1
}

// reserveMargin is how far outside a director's box a door counts as its room's: 162 and 1949 stand in the wall 2.1 m past 618's.
const reserveMargin = 3.0

// Reserve are the spawners of the map no entry names that fall to the director, highest first. DATA: 13 of the 39 spawners are
// named by no director, graph or other placeable of the map (their UUIDs occur only in their own records), the breach's upper
// floor doors among them; each has a slot group and a difficulty window like the named ones. INFERRED (no data gives a rule; the
// user's account of the old videos asks for one): each falls to the director whose fight or start area holds it, the one with the
// nearest first area when several do, and comes once a mission (match.stepReserve).
func (e *Encounter) Reserve(d *Director) []*Spawner {
	named := map[int]bool{}
	for _, x := range e.Directors {
		for _, entry := range x.Entries {
			for _, s := range entry.Spawners {
				named[s] = true
			}
		}
	}
	var out []*Spawner
	for i := range e.Spawners {
		s := &e.Spawners[i]
		if !named[s.Index] && e.reserveOf(s) == d.Index {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b *Spawner) int { return cmp.Compare(b.At[1], a.At[1]) })
	return out
}

// reserveOf is the index of the director a spawner no entry names falls to; -1 for none.
func (e *Encounter) reserveOf(s *Spawner) int {
	best, far := -1, math.Inf(1)
	for _, d := range e.Directors {
		if len(d.Area) == 0 || !insideBy(d.Area, s.At, reserveMargin) && !insideBy(d.Start, s.At, reserveMargin) {
			continue
		}
		c := d.Area[0].Centre
		if at := math.Hypot(math.Hypot(s.At[0]-c[0], s.At[1]-c[1]), s.At[2]-c[2]); at < far {
			best, far = d.Index, at
		}
	}
	return best
}

// Inside reports whether the point is in one of the boxes.
func Inside(boxes []Box, p [3]float64) bool { return insideBy(boxes, p, 0) }

// insideBy is Inside with the boxes grown by the margin on every side.
func insideBy(boxes []Box, p [3]float64, margin float64) bool {
	for _, b := range boxes {
		d := [3]float64{p[0] - b.Centre[0], p[1] - b.Centre[1], p[2] - b.Centre[2]}
		l := unrotate(b.Rotation, d)
		if math.Abs(l[0]) <= b.Half[0]+margin && math.Abs(l[1]) <= b.Half[1]+margin && math.Abs(l[2]) <= b.Half[2]+margin {
			return true
		}
	}
	return false
}

// unrotate turns v by the inverse of the unit quaternion q (x y z w).
func unrotate(q [4]float64, v [3]float64) [3]float64 {
	x, y, z, w := -q[0], -q[1], -q[2], q[3]
	// t = 2 * cross(q.xyz, v); v' = v + w t + cross(q.xyz, t)
	tx, ty, tz := 2*(y*v[2]-z*v[1]), 2*(z*v[0]-x*v[2]), 2*(x*v[1]-y*v[0])
	return [3]float64{v[0] + w*tx + (y*tz - z*ty), v[1] + w*ty + (z*tx - x*tz), v[2] + w*tz + (x*ty - y*tx)}
}

// Clip is the alias the owner (a unit's hero, a prop's definition) plays when it arrives with the group, as its blend set's
// selectors give it: the n-th unit of the group takes the n-th selector (INFERRED: the selectors' slot values 535..550 are
// identifiers whose meaning is not read; a prop's are all 536, one each). 0 when the set selects none for the group.
func (e *Encounter) Clip(owner uint64, group string, n int) uint64 {
	if e == nil {
		return 0
	}
	clips := e.Arrivals[GUIDText(owner)][group]
	if len(clips) == 0 {
		return 0
	}
	return GUID(clips[n%len(clips)].Alias)
}

// Spawner is the spawner placeable of the index; nil for none.
func (e *Encounter) Spawner(index int) *Spawner {
	for i := range e.Spawners {
		if e.Spawners[i].Index == index {
			return &e.Spawners[i]
		}
	}
	return nil
}
