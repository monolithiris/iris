// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package comms

import (
	"maps"
	"slices"

	"openwatch/internal/game/script/expr"
)

// guidIndex is the part of a GUID that says which asset it is, without the bits of its type.
const guidIndex = 1<<48 - 1

// Ask is a wish for a voice line: the entity that speaks, the definition of its body and its team (below 0: none), the stimulus to
// answer (Say; SayCriterion finds it), the match's time in seconds and its map. Subject is the hero of
// the line's subject (0: not known). Held are the Statescript identifiers that hold for the speaker (nodes.CriterionHolder: a
// state of its graphs holds them), which a line's statescript criterion asks.
type Ask struct {
	Speaker  uint32
	Body     uint64
	Team     int
	Stimulus uint64
	Now      float64
	Map      uint64
	Subject  uint64
	// SubjectGender is the gender of the subject's voice set (Tables.Genders); 0: not known.
	SubjectGender int
	Skin          uint64
	Held          []uint64
	Theme         uint64 // the speaker's skin theme, which may give it another voice set (Tables.SetFor)
	Set           uint64 // a voice set a graph put on the speaker (STUStatescriptStateOverrideVoiceDef), which comes before the body's; 0: none
}

// setOf is the voice set an ask speaks with.
func (v *Voice) setOf(a Ask) (uint64, bool) {
	if a.Set != 0 {
		return a.Set, true
	}
	return v.tables.SetFor(a.Body, a.Theme)
}

// Said is a line drawn: its stimulus, its key and its length in seconds (0: not known).
type Said struct {
	Stimulus, Key uint64
	Seconds       float64
}

// Voice draws the lines of one match and remembers what was said in it. The match's lock guards it; the tables are shared by every
// match of the process, so nothing here writes to them.
//
// How the game draws its lines was not read in the client: the rules of Say, SayCriterion and Score are a HYPOTHESIS.
type Voice struct {
	tables  *Tables
	rand    expr.Rand
	history map[uint64]*history // by stimulus
}

// history is what a match remembers of a stimulus: the keys of its last two lines, and until when a speaker and a team are to wait
// for the next.
type history struct {
	last, previous uint64
	speakerUntil   map[uint32]float64
	teamUntil      map[int]float64
}

// wait holds the speaker's next line of the stimulus until then. A wait that has run out by now reads as none (Say and Converse
// test until > now, and the match's now only grows), so those go: the map holds the speakers still waiting, not every body that
// ever spoke.
func (h *history) wait(speaker uint32, now, until float64) {
	maps.DeleteFunc(h.speakerUntil, func(_ uint32, u float64) bool { return u <= now })
	h.speakerUntil[speaker] = until
}

// NewVoice is the voice of a new match, which draws from r (nil: a stream of its own).
func NewVoice(t *Tables, r expr.Rand) *Voice {
	if r == nil {
		r = expr.NewRand(1)
	}
	return &Voice{tables: t, rand: r, history: map[uint64]*history{}}
}

// SayCriterion says a line for a criterion identifier: of the stimuli it names, the one of the highest priority whose criteria hold
// and which the speaker has a line for. That one alone is asked, also when its wait or its chance then refuses it.
func (v *Voice) SayCriterion(a Ask, criterion uint64) (Said, bool) {
	set, ok := v.setOf(a)
	if !ok {
		return Said{}, false
	}
	for _, stimulus := range v.tables.Named(criterion) {
		if Holds(v.tables.Stimuli[stimulus].Tree, criterion, a) && v.tables.Answers(set, stimulus) {
			a.Stimulus = stimulus
			return v.Say(a)
		}
	}
	return Said{}, false
}

// Score is what a line's criteria add to its rank and whether they hold:
// false when they do not hold, or hold on what the server cannot judge (a statescript identifier that no state of the
// speaker's graphs holds, Ask.Held; a criterion other than a statescript identifier whose m_notActive is set; any other
// kind): such a line is never drawn. A statescript
// identifier with m_notActive set holds and adds nothing: when it added its weight, the flagged hurt lines of criterion 0608
// ranked above the plain ones, which were then never said.
func Score(c *Criterion, a Ask) (int, bool) {
	if c == nil {
		return 0, true
	}
	if c.Kind == CriterionAtLeast {
		return c.Weight, enough(c, func(child *Criterion) bool {
			_, ok := Score(child, a)
			return ok
		})
	}
	if c.Unread {
		return 0, c.Kind == CriterionStatescript
	}
	switch c.Kind {
	case CriterionSubject:
		return c.Weight, c.Hero != 0 && a.Subject == c.Hero
	case CriterionMap:
		return c.Weight, c.Map&guidIndex != 0 && a.Map&guidIndex == c.Map&guidIndex
	case CriterionTeam:
		return c.Weight, a.Team >= 0 && a.Team == c.Team
	case CriterionGender:
		return c.Weight, a.SubjectGender != 0 && a.SubjectGender == c.Gender
	case CriterionStatescript:
		if a.Skin != 0 && (c.ID == a.Skin || c.ID&guidIndex == a.Skin&guidIndex) {
			return c.Weight, true
		}
		if slices.Contains(a.Held, c.ID) {
			return c.Weight, true
		}
		return 0, false
	}
	return 0, false
}

// Holds reports whether a stimulus's criteria let it answer a criterion identifier. Only what the server
// judges and finds false (the team, the map, the subject's hero or gender) rules it out; a statescript identifier holds when it is
// the one asked for, the speaker's skin or one held for the speaker, or when its m_notActive is set.
func Holds(c *Criterion, criterion uint64, a Ask) bool {
	if c == nil {
		return true
	}
	switch c.Kind {
	case CriterionAtLeast:
		return enough(c, func(child *Criterion) bool { return Holds(child, criterion, a) })
	case CriterionStatescript:
		return c.Unread || c.ID == criterion || slices.Contains(a.Held, c.ID) ||
			(a.Skin != 0 && (c.ID == a.Skin || c.ID&guidIndex == a.Skin&guidIndex))
	case CriterionTeam, CriterionMap, CriterionSubject, CriterionGender:
		_, ok := Score(c, a)
		return ok
	}
	return true
}

// enough reports whether as many children as a CriterionAtLeast asks for hold.
func enough(c *Criterion, holds func(*Criterion) bool) bool {
	n := 0
	for _, child := range c.Children {
		if holds(child) {
			n++
		}
	}
	return n >= c.Amount
}

// candidate is a line that may be drawn, with its rank for this ask.
type candidate struct {
	line Line
	rank int
}

// Say draws a line for the ask's stimulus; false when nothing is said: a wait runs, the chance is lost, or the speaker has no line
// that fits.
//
// A match plays again from a recording with the same random stream, so how many numbers are drawn here and in which order must not
// change: one for a chance below 1, one for each fitting line of a weight below 1, one for the pick (also from a single line), one
// for the wait.
func (v *Voice) Say(a Ask) (Said, bool) {
	set, ok := v.setOf(a)
	if !ok {
		return Said{}, false
	}
	stimulus, known := v.tables.Stimuli[a.Stimulus]
	if !known {
		stimulus.Chance = 1
	}
	h := v.history[a.Stimulus]
	if h == nil {
		h = &history{speakerUntil: map[uint32]float64{}, teamUntil: map[int]float64{}}
		v.history[a.Stimulus] = h
	}
	if a.Team >= 0 && h.teamUntil[a.Team] > a.Now || h.speakerUntil[a.Speaker] > a.Now {
		return Said{}, false
	}
	if !v.lucky(stimulus.Chance) {
		return Said{}, false
	}
	best := topRanked(h.fresh(v.candidates(set, a)))
	if len(best) == 0 {
		return Said{}, false
	}
	line := best[v.rand.IntRange(0, len(best)-1)].line
	h.previous, h.last = h.last, line.Key
	if shortest, longest := stimulus.Cooldown[0], stimulus.Cooldown[1]; longest > 0 {
		wait := v.rand.FloatRange(shortest, longest)
		if stimulus.PerTeam && a.Team >= 0 {
			h.teamUntil[a.Team] = a.Now + wait
		} else {
			h.wait(a.Speaker, a.Now, a.Now+wait)
		}
	}
	return Said{Stimulus: a.Stimulus, Key: line.Key, Seconds: line.Seconds}, true
}

// lucky rolls for a chance; a chance of 1 or more takes no number from the stream.
func (v *Voice) lucky(chance float64) bool {
	return chance >= 1 || v.rand.FloatRange(0, 1) <= chance
}

// candidates are the set's lines for the ask, in the set's order. A weight below 1 is rolled for only once the line's criteria hold.
func (v *Voice) candidates(set uint64, a Ask) []candidate {
	var out []candidate
	for _, line := range v.tables.Sets[set] {
		if line.Stimulus != a.Stimulus || line.Flags&^LineCriteria != 0 || line.Weight <= 0 {
			continue
		}
		if score, ok := Score(line.Criteria, a); ok && v.lucky(line.Weight) {
			out = append(out, candidate{line, line.Rank + score})
		}
	}
	return out
}

// fresh takes the lines said last out of the candidates, as far as enough others are there: the last one when there are two
// different lines, the one before it too when there are four.
func (h *history) fresh(from []candidate) []candidate {
	var keys []uint64 // the different ones, no more than are asked about
	for _, c := range from {
		if len(keys) < 4 && !slices.Contains(keys, c.line.Key) {
			keys = append(keys, c.line.Key)
		}
	}
	return slices.DeleteFunc(from, func(c candidate) bool {
		return len(keys) >= 2 && c.line.Key == h.last || len(keys) >= 4 && c.line.Key == h.previous
	})
}

// topRanked are the candidates of the highest rank, in their order.
func topRanked(from []candidate) []candidate {
	if len(from) == 0 {
		return nil
	}
	top := slices.MaxFunc(from, func(a, b candidate) int { return a.rank - b.rank }).rank
	return slices.DeleteFunc(from, func(c candidate) bool { return c.rank != top })
}
