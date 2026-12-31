// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/jamcodec"
)

// countedRand answers every draw with the same roll and the first pick, and keeps what was asked of it.
type countedRand struct {
	roll  float64
	asked []string
}

func (r *countedRand) IntRange(lo, hi int) int {
	r.asked = append(r.asked, fmt.Sprintf("int %d %d", lo, hi))
	return lo
}

func (r *countedRand) FloatRange(a, b float64) float64 {
	r.asked = append(r.asked, fmt.Sprintf("float %g %g", a, b))
	return a + r.roll*(b-a)
}

const sayStimulus = 0x0EE0000000000799

// Catches: a random number more or less in a draw, after which the recording of a match plays on differently.
func TestALineTakesTheSameNumbersFromTheStreamEachTime(t *testing.T) {
	t.Parallel()
	never := &Criterion{Kind: CriterionOther}
	line := func(key uint64, weight float64, c *Criterion) Line {
		return Line{Key: key, Stimulus: sayStimulus, Weight: weight, Criteria: c}
	}
	for _, c := range []struct {
		name     string
		stimulus *Stimulus
		lines    []Line
		roll     float64
		said     bool
		asked    []string
		team     bool // the wait is the team's
	}{
		{"one line, no wait", &Stimulus{Chance: 1}, []Line{line(1, 1, nil)}, 0.5, true, []string{"int 0 0"}, false},
		{"a stimulus the tables lack", nil, []Line{line(1, 1, nil)}, 0.5, true, []string{"int 0 0"}, false},
		{"a chance won", &Stimulus{Chance: 0.5}, []Line{line(1, 1, nil)}, 0.5, true, []string{"float 0 1", "int 0 0"}, false},
		{"a chance lost", &Stimulus{Chance: 0.4}, []Line{line(1, 1, nil)}, 0.5, false, []string{"float 0 1"}, false},
		{"a weight lost, one won, one of a line that does not fit", &Stimulus{Chance: 1},
			[]Line{line(1, 0.4, nil), line(2, 0.6, nil), line(3, 0.6, never), line(4, 0, nil)}, 0.5, true,
			[]string{"float 0 1", "float 0 1", "int 0 0"}, false},
		{"a speaker's wait", &Stimulus{Chance: 1, Cooldown: [2]float64{2, 4}}, []Line{line(1, 1, nil), line(2, 1, nil)}, 0.5, true,
			[]string{"int 0 1", "float 2 4"}, false},
		{"a team's wait", &Stimulus{Chance: 1, Cooldown: [2]float64{2, 4}, PerTeam: true}, []Line{line(1, 1, nil)}, 0.5, true,
			[]string{"int 0 0", "float 2 4"}, true},
		{"no line", &Stimulus{Chance: 1, Cooldown: [2]float64{2, 4}}, nil, 0.5, false, nil, false},
	} {
		tables := &Tables{Stimuli: map[uint64]Stimulus{}, Sets: map[uint64][]Line{1: c.lines}}
		if c.stimulus != nil {
			tables.Stimuli[sayStimulus] = *c.stimulus
		}
		r := &countedRand{roll: c.roll}
		v := NewVoice(tables, r)
		ask := Ask{Speaker: 7, Team: 1, Stimulus: sayStimulus, Set: 1, Now: 10}
		if _, said := v.Say(ask); said != c.said {
			t.Errorf("%s: said %v, want %v", c.name, said, c.said)
		}
		if !slices.Equal(r.asked, c.asked) {
			t.Errorf("%s: drew %q, want %q", c.name, r.asked, c.asked)
		}
		if c.stimulus == nil || c.stimulus.Cooldown[1] == 0 || !c.said {
			continue
		}
		r.asked = nil
		ask.Now = 12.9
		if _, said := v.Say(ask); said || r.asked != nil {
			t.Errorf("%s: said %v with draws %q while the wait to 13 runs", c.name, said, r.asked)
		}
		other := ask
		other.Speaker = 8
		if _, said := v.Say(other); said == c.team {
			t.Errorf("%s: another speaker of the team said a line: %v", c.name, said)
		}
	}
}

func TestTheLastLinesAreLeftOutWhenEnoughOthersAreThere(t *testing.T) {
	t.Parallel()
	for distinct, want := range map[int][]uint64{1: {1}, 2: {2}, 3: {2, 3}, 4: {3, 4}, 5: {3, 4, 5}} {
		var from []candidate
		var all []uint64
		for key := 1; key <= distinct; key++ {
			from = append(from, candidate{line: Line{Key: uint64(key)}}, candidate{line: Line{Key: uint64(key)}})
			all = append(all, uint64(key))
		}
		keys := func(list []candidate) (out []uint64) {
			for _, c := range list {
				out = append(out, c.line.Key)
			}
			return slices.Compact(out)
		}
		if got := keys((&history{last: 1, previous: 2}).fresh(slices.Clone(from))); !slices.Equal(got, want) {
			t.Errorf("%d different lines, 1 said last and 2 before it: %v are left, want %v", distinct, got, want)
		}
		if got := keys((&history{last: 9, previous: 9}).fresh(slices.Clone(from))); !slices.Equal(got, all) {
			t.Errorf("%d different lines, none said last: %v are left, want %v", distinct, got, all)
		}
	}
}

func TestTheHighestRankIsDrawn(t *testing.T) {
	t.Parallel()
	r := &countedRand{}
	v := NewVoice(&Tables{Sets: map[uint64][]Line{1: {
		{Key: 1, Stimulus: sayStimulus, Weight: 1, Rank: 2},
		{Key: 2, Stimulus: sayStimulus, Weight: 1, Rank: 1, Flags: LineCriteria, Criteria: &Criterion{Kind: CriterionTeam, Team: 1, Weight: 2}},
		{Key: 3, Stimulus: sayStimulus, Weight: 1, Rank: 9, Flags: LineConversation},
		{Key: 4, Stimulus: sayStimulus + 1, Weight: 1, Rank: 9},
	}}}, r)
	if said, ok := v.Say(Ask{Team: 1, Stimulus: sayStimulus, Set: 1}); !ok || said.Key != 2 {
		t.Errorf("drew line %d (%v), want 2", said.Key, ok)
	}
}

func TestACriterionAsksOnlyItsFirstFittingStimulus(t *testing.T) {
	t.Parallel()
	const low, high, criterion = sayStimulus, sayStimulus + 1, 0x0D80000000000608
	tables := &Tables{
		Stimuli: map[uint64]Stimulus{
			low:  {Criteria: []uint64{criterion}, Priority: 1, Chance: 1},
			high: {Criteria: []uint64{criterion}, Priority: 2, Chance: 1, Cooldown: [2]float64{5, 5}},
		},
		Sets: map[uint64][]Line{1: {{Key: 1, Stimulus: low, Weight: 1}, {Key: 2, Stimulus: high, Weight: 1}}, 2: {{Key: 3, Stimulus: low, Weight: 1}}},
	}
	tables.index()
	v := NewVoice(tables, nil)
	if said, ok := v.SayCriterion(Ask{Speaker: 1, Set: 1}, criterion); !ok || said.Key != 2 || said.Stimulus != high {
		t.Errorf("said %+v (%v), want line 2 of the stimulus of the higher priority", said, ok)
	}
	if said, ok := v.SayCriterion(Ask{Speaker: 1, Set: 1}, criterion); ok {
		t.Errorf("said %+v while the first stimulus waits, want nothing", said)
	}
	if said, ok := v.SayCriterion(Ask{Speaker: 1, Set: 2}, criterion); !ok || said.Key != 3 {
		t.Errorf("a speaker with a line for the other stimulus alone said %+v (%v), want line 3", said, ok)
	}
	if _, ok := v.SayCriterion(Ask{Speaker: 1}, criterion); ok {
		t.Error("a speaker with no voice set said a line")
	}
}

func TestWhatEachCriterionAddsAndWhetherItHolds(t *testing.T) {
	t.Parallel()
	const id = 0x0D80000000000777
	team := &Criterion{Kind: CriterionTeam, Team: 1, Weight: 2}
	hero := &Criterion{Kind: CriterionSubject, Hero: 5, Weight: 3}
	ask := Ask{Team: 1, Map: 0x0790000000000012, Subject: 6, SubjectGender: 2}
	for _, c := range []struct {
		name   string
		c      *Criterion
		ask    Ask
		score  int
		fits   bool // Score
		allows bool // Holds
	}{
		{"none", nil, ask, 0, true, true},
		{"the team", team, ask, 2, true, true},
		{"the other team", &Criterion{Kind: CriterionTeam, Weight: 2}, ask, 2, false, false},
		{"a team, of a speaker with none", &Criterion{Kind: CriterionTeam, Team: -1, Weight: 2}, Ask{Team: -1}, 2, false, false},
		{"the map, by its index", &Criterion{Kind: CriterionMap, Map: 0x12, Weight: 4}, ask, 4, true, true},
		{"no map", &Criterion{Kind: CriterionMap, Weight: 4}, Ask{}, 4, false, false},
		{"another subject", hero, ask, 3, false, false},
		{"no subject", &Criterion{Kind: CriterionSubject, Weight: 3}, Ask{}, 3, false, false},
		{"the gender", &Criterion{Kind: CriterionGender, Gender: 2, Weight: 1}, ask, 1, true, true},
		{"one of two", &Criterion{Kind: CriterionAtLeast, Amount: 1, Children: []*Criterion{team, hero}, Weight: 7}, ask, 7, true, true},
		{"two of two", &Criterion{Kind: CriterionAtLeast, Amount: 2, Children: []*Criterion{team, hero}, Weight: 7}, ask, 7, false, false},
		{"an identifier nothing holds", &Criterion{Kind: CriterionStatescript, ID: id, Weight: 5}, ask, 0, false, false},
		{"an identifier held", &Criterion{Kind: CriterionStatescript, ID: id, Weight: 5}, Ask{Held: []uint64{id}}, 5, true, true},
		{"the skin", &Criterion{Kind: CriterionStatescript, ID: id, Weight: 5}, Ask{Skin: id & guidIndex}, 5, true, true},
		{"an unread identifier", &Criterion{Kind: CriterionStatescript, ID: id, Weight: 5, Unread: true}, ask, 0, true, true},
		{"an unread team", &Criterion{Kind: CriterionTeam, Team: 1, Weight: 2, Unread: true}, ask, 0, false, false},
		{"a kind the server cannot judge", &Criterion{Kind: CriterionOther, Weight: 5}, ask, 0, false, true},
	} {
		if score, fits := Score(c.c, c.ask); score != c.score || fits != c.fits {
			t.Errorf("%s: Score %d, %v; want %d, %v", c.name, score, fits, c.score, c.fits)
		}
		if allows := Holds(c.c, 1, c.ask); allows != c.allows {
			t.Errorf("%s: Holds %v, want %v", c.name, allows, c.allows)
		}
	}
	if !Holds(&Criterion{Kind: CriterionStatescript, ID: id}, id, ask) {
		t.Error("the identifier asked for rules its own stimulus out")
	}
}

// Catches: an empty slot left out of component 65, where the client keeps the last hero's item.
func TestAnEmptyLoadoutClearsEverySlot(t *testing.T) {
	t.Parallel()
	c := Loadout{}.Component()
	if c.Index != 65 || len(c.Values) != 14 {
		t.Fatalf("component %d of %d values, want 65 of 14", c.Index, len(c.Values))
	}
	for i, v := range c.Values {
		if unread := i == 4 || i == 13; unread && v != nil || !unread && v != uint64(0) {
			t.Errorf("value %d is %#v", i, v)
		}
	}
	full := LoadoutOf([]uint64{1}, []uint64{2, 3, 4, 5, 6}, []uint64{0, 7}).Component().Values
	if want := []any{uint64(1), uint64(0), uint64(0), uint64(0), nil, uint64(2), uint64(3), uint64(4), uint64(5), uint64(0), uint64(7), uint64(0),
		uint64(0), nil}; !slices.Equal(full, want) {
		t.Errorf("the values are %v, want %v", full, want)
	}
}

func TestAWheelChoiceIsReadWithWhatItLacks(t *testing.T) {
	t.Parallel()
	whole := jamcodec.Message{"+0x78": SprayRing[3], "+0x80": true, "+0x84": jamcodec.Message{"+0x0": uint32(9)}}
	if got, want := ChoiceOf(whole), (Choice{SprayRing[3], true, 9}); got != want {
		t.Errorf("read %+v, want %+v", got, want)
	}
	if got := ChoiceOf(jamcodec.Message{}); got != (Choice{}) {
		t.Errorf("an empty message reads as %+v", got)
	}
	if RingSlot(SprayRing, SprayRing[3]) != 3 || RingSlot(EmoteRing, SprayRing[3]) != -1 {
		t.Error("the left spray is not slot 3 of its own ring alone")
	}
}
