// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// A line's statescript criterion holds for a speaker while a state of its graphs holds the identifier (the held criterion
// STUStatescriptStateCriteria: the common body graph 0x004B holds 0x202F), and not otherwise.
func TestAStatescriptCriterionHoldsWhileTheSpeakerHoldsIt(t *testing.T) {
	t.Parallel()
	c := &Criterion{Kind: CriterionStatescript, ID: guidname.IdentifierCriterionFiring, Weight: 3}
	if _, ok := Score(c, Ask{}); ok {
		t.Errorf("the criterion holds with nothing held")
	}
	if weight, ok := Score(c, Ask{Held: []uint64{guidname.IdentifierCriterionFiring}}); !ok || weight != 3 {
		t.Errorf("held: %d, %v; want its weight 3", weight, ok)
	}
	if !Holds(c, 0x0D80000000000001, Ask{Held: []uint64{guidname.IdentifierCriterionFiring}}) {
		t.Errorf("a stimulus asked by another criterion is ruled out while the identifier is held")
	}
}

func TestAConversationKeepsItsTeamsStimulusCooldown(t *testing.T) {
	const stimulus = 0x0EE0000000000799
	v := NewVoice(&Tables{
		Stimuli: map[uint64]Stimulus{stimulus: {Chance: 1, Cooldown: [2]float64{60, 90}, PerTeam: true}},
		Sets: map[uint64][]Line{
			1: {{Key: 11, Stimulus: stimulus, Seconds: 3}},
			2: {{Key: 12, Stimulus: stimulus, Seconds: 3}},
		},
		Conversations: map[uint64][]Conversation{stimulus: {{Weight: 1, Lines: []uint64{11}}, {Weight: 1, Lines: []uint64{12}}}},
	}, nil)
	if _, ok := v.Converse([]Voiced{{Entity: 21, Set: 1}}, nil, stimulus, Ask{Team: -1}); !ok {
		t.Fatal("the first mission conversation should play")
	}
	if _, ok := v.Converse([]Voiced{{Entity: 22, Set: 2}}, nil, stimulus, Ask{Team: -1, Now: 59}); ok {
		t.Fatal("another speaker repeated the mission conversation before the cooldown")
	}
	if _, ok := v.Converse([]Voiced{{Entity: 22, Set: 2}}, nil, stimulus, Ask{Team: -1, Now: 90}); !ok {
		t.Fatal("the mission conversation did not play after the cooldown")
	}
}

// A speaker's wait on a stimulus refuses its lines until it runs out, and one that has run out is let go of: a match whose units
// come and go (a new body each) kept a wait for every body that ever spoke.
func TestASpeakersWaitThatRanOutIsLetGo(t *testing.T) {
	const stimulus = 0x0EE0000000000799
	v := NewVoice(&Tables{
		Stimuli: map[uint64]Stimulus{stimulus: {Chance: 1, Cooldown: [2]float64{10, 10}}},
		Sets:    map[uint64][]Line{1: {{Key: 11, Stimulus: stimulus, Seconds: 3, Weight: 1}}},
	}, nil)
	for i := range 100 {
		if _, ok := v.Say(Ask{Speaker: uint32(100 + i), Team: -1, Stimulus: stimulus, Set: 1, Now: float64(i)}); !ok {
			t.Fatalf("speaker %d was refused its first line", 100+i)
		}
	}
	if n := len(v.history[stimulus].speakerUntil); n > 11 {
		t.Errorf("%d speakers' waits are kept, want only the 10 or 11 still running", n)
	}
	if _, ok := v.Say(Ask{Speaker: 199, Team: -1, Stimulus: stimulus, Set: 1, Now: 108.5}); ok {
		t.Error("a speaker whose wait runs till 109 spoke at 108.5")
	}
	if _, ok := v.Say(Ask{Speaker: 150, Team: -1, Stimulus: stimulus, Set: 1, Now: 108.5}); !ok {
		t.Error("a speaker whose wait ran out at 60 was refused")
	}
}

// Catches: an enemy Nano Boost that no enemy hears. Ana's Nano Boost line for the enemies (stimulus 0x5F7, "Sprchrg-Enmy",
// asked by 0x0B9E n23 about the boosted ally) has a line for a boosted man (STUCriteria_SubjectMatterIsGender 2) and one for a
// woman (3, or the hero 0x15 by name); the server could not judge a gender, so it drew neither and said nothing (the user,
// 2026-12-07: "cant hear enemy nano").
func TestALineForTheSubjectsGenderIsDrawnByTheSubjectsVoiceSet(t *testing.T) {
	t.Parallel()
	const stimulus, ana, man, woman = 0x0EE00000000005F7, 0x07A000000000012A, 0x07A0000000000001, 0x07A0000000000002
	tables, err := Parse([]byte(`{"bodies": {"0x0400000000000001": "0x07A0000000000001", "0x0400000000000002": "0x07A0000000000002"},
		"genders": {"0x07A0000000000001": 2, "0x07A0000000000002": 3},
		"sets": {"0x07A000000000012A": [
			["0x0760000000008594", "0x0EE00000000005F7", 1, 0, 1, {"k": 6, "gender": 2, "w": 1}, 1534],
			["0x07600000000087FE", "0x0EE00000000005F7", 1, 0, 1, {"k": 1, "n": 1, "w": 1, "c": [
				{"k": 5, "hero": "0x02E0000000000015", "w": 1}, {"k": 6, "gender": 3, "w": 1}]}, 1632]]},
		"stimuli": {"0x0EE00000000005F7": {"chance": 1, "priority": 80}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		subject uint64
		want    uint64
	}{{0x0400000000000001, 0x0760000000008594}, {0x0400000000000002, 0x07600000000087FE}, {0x0400000000000003, 0}} {
		ask := Ask{Speaker: 1, Team: 0, Stimulus: stimulus, Set: ana, SubjectGender: tables.GenderOf(c.subject, 0)}
		said, ok := NewVoice(tables, nil).Say(ask)
		if c.want == 0 {
			if ok {
				t.Errorf("a subject of no known gender drew line %X", said.Key)
			}
			continue
		}
		if !ok || said.Key != c.want {
			t.Errorf("subject %X (gender %d): line %X %v, want %X", c.subject, ask.SubjectGender, said.Key, ok, c.want)
		}
	}
}
