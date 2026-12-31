// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms

import "slices"

// Conversation is a voice conversation (0D0, STUVoiceConversation): the line keys said in turn, each by the speaker whose
// voice set holds the key, its weight and its own criteria (nil for none). A stimulus that starts one names its lines with
// the conversation flag (LineConversation), which Say leaves out.
type Conversation struct {
	Weight float64
	Tree   *Criterion
	Lines  []uint64
}

type keyOwner struct {
	set  uint64
	line Line
}

// Voiced is a speaker a conversation may give a line to: its entity and the voice set it speaks with.
type Voiced struct {
	Entity uint32
	Set    uint64
}

// Turn is one line of a conversation: who says it, the line (its key, stimulus and length) and when, in seconds after the
// first line begins.
type Turn struct {
	Speaker uint32
	Said
	At float64
}

// TurnGap is the pause between two lines of a conversation (INFERRED: the conversation record's own timing map,
// m_lineGuidToConversationLineHashMap, is not read).
const TurnGap = 0.25

// Converse draws a conversation the stimulus starts among the speakers: one whose every line a speaker's set holds (a
// conversation of fewer lines than another is not preferred), the first speaker one of first when any of those can open
// one (the VoiceLine state's m_targets), evenly among the candidates of the highest weight; with none whose lines are all
// held, the one with the most held lines, its other lines left out (INFERRED: what the game does without a speaker for a
// line is not read). The stimulus sets the cooldown. The last conversation is not drawn again while another is left.
func (v *Voice) Converse(speakers []Voiced, first []uint32, stimulus uint64, a Ask) ([]Turn, bool) {
	t := v.tables
	spec := t.Stimuli[stimulus]
	h := v.history[stimulus]
	// A mission-wide conversation uses the team slot for an unassigned team.
	if h != nil && spec.PerTeam && h.teamUntil[a.Team] > a.Now {
		return nil, false
	}
	t.ownersOnce.Do(func() {
		owners := map[uint64][]keyOwner{}
		for set, lines := range t.Sets {
			for _, l := range lines {
				owners[l.Key] = append(owners[l.Key], keyOwner{set, l})
			}
		}
		t.owners = owners
	})
	whoSays := func(key uint64) (uint32, Line, bool) {
		for _, s := range speakers {
			for _, o := range t.owners[key] {
				if s.Set == o.set {
					return s.Entity, o.line, true
				}
			}
		}
		return 0, Line{}, false
	}
	type option struct {
		turns []Turn
		whole bool
		opens bool
		index int
	}
	var options []option
	for i, c := range t.Conversations[stimulus] {
		if c.Weight <= 0 || !Holds(c.Tree, 0, a) {
			continue
		}
		o := option{whole: true, index: i}
		at := 0.0
		for _, key := range c.Lines {
			who, line, ok := whoSays(key)
			if !ok {
				o.whole = false
				continue
			}
			if len(o.turns) == 0 {
				o.opens = len(first) == 0 || slices.Contains(first, who)
			}
			o.turns = append(o.turns, Turn{Speaker: who, Said: Said{Stimulus: line.Stimulus, Key: key, Seconds: line.Seconds}, At: at})
			at += line.Seconds + TurnGap
		}
		if len(o.turns) > 0 && (h == nil || spec.PerTeam || h.speakerUntil[o.turns[0].Speaker] <= a.Now) {
			options = append(options, o)
		}
	}
	if len(options) == 0 {
		return nil, false
	}
	better := func(a, b option) bool { // a ranks above b
		if a.whole != b.whole {
			return a.whole
		}
		if a.opens != b.opens {
			return a.opens
		}
		if !a.whole && len(a.turns) != len(b.turns) {
			return len(a.turns) > len(b.turns)
		}
		return false
	}
	var best []option
	for _, o := range options {
		switch {
		case len(best) == 0 || better(o, best[0]):
			best = []option{o}
		case !better(best[0], o):
			best = append(best, o)
		}
	}
	if h == nil {
		h = &history{speakerUntil: map[uint32]float64{}, teamUntil: map[int]float64{}}
		v.history[stimulus] = h
	}
	if len(best) > 1 {
		best = slices.DeleteFunc(best, func(o option) bool { return uint64(o.index)+1 == h.last })
	}
	pick := best[v.rand.IntRange(0, len(best)-1)]
	h.last = uint64(pick.index) + 1
	if low, high := spec.Cooldown[0], spec.Cooldown[1]; high > 0 {
		until := a.Now + v.rand.FloatRange(low, high)
		if spec.PerTeam {
			h.teamUntil[a.Team] = until
		} else {
			h.wait(pick.turns[0].Speaker, a.Now, until)
		}
	}
	return pick.turns, true
}
