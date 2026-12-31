// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// A VoiceLine state with a speaker pool asks for a conversation (nodes.Speech.Pool): the match draws one of the stimulus's
// conversations among the pool's speakers (comms.Voice.Converse) and says its lines in turn, each as the 27500 of the entity
// whose voice set holds it, one after the other by their lengths. The state lasts the whole conversation.

// pendingTurn is a line of a conversation still to be said, at the match's time at.
type pendingTurn struct {
	at      float64
	speaker uint32
	subject uint32
	said    comms.Said
}

// graphVoice is the voice set an active original graph state puts on this body;
// zero leaves its skin's voice set in place. The graph owns the story and tag
// conditions, so a stopped state cannot leave a mission-specific override behind.
// STUStatescriptStateOverrideVoiceDef fields are m_target and m_override (1.74 schema).
func (m *Match) graphVoice(p *Player) uint64 {
	if p == nil || !p.hasBody {
		return 0
	}
	if m.waves != nil && !m.earlier() {
		// A mission the mission branches play (Retribution in every match) runs no team body script on its bodies, so no
		// override state is on them: the story's voice set is the mission's own table, as main has it (archives.VoiceSet).
		if m.deps.Comms == nil {
			return 0
		}
		set, _ := m.waves.mission.VoiceSet(m.deps.Comms.Tags[p.bodyGUID()])
		return set
	}
	if p.bodyScript == nil {
		return 0
	}
	return activeVoiceSet(p.bodyScript.Comp, p.body)
}

func activeVoiceSet(comp *runtime.Component, target uint32) uint64 {
	var set uint64
	for _, inst := range comp.Instances() {
		if inst.Stopped {
			continue
		}
		for _, state := range inst.States() {
			if !state.Active || state.Node.Class != "STUStatescriptStateOverrideVoiceDef" {
				continue
			}
			if expr.ToEntity(inst.Evaluate(state.Node.Field("m_target"), nil)) != target {
				continue
			}
			if voice, ok := inst.Evaluate(state.Node.Field("m_override"), nil).(expr.Asset); ok {
				set = voice.GUID
			}
		}
	}
	return set
}

// voicedOf is the voice an entity of the match speaks with: a player's body's (its skin's, or the set a graph gave it), a
// training bot's or mission unit's body's, a made entity's or a map object's definition's. False for none.
func (m *Match) voicedOf(entity uint32) (comms.Voiced, bool) {
	t := m.deps.Comms
	if p := m.bodyOwner(entity); p != nil {
		if set := m.graphVoice(p); set != 0 {
			return comms.Voiced{Entity: entity, Set: set}, true
		}
		set, ok := t.SetFor(p.bodyGUID(), uint64(p.skin.Theme))
		return comms.Voiced{Entity: entity, Set: set}, ok
	}
	definition := uint64(0)
	if b := m.botAt(entity); b != nil {
		definition = b.Body
	} else if o, ok := m.byID[entity]; ok {
		definition = o.Definition
	} else if m.made != nil {
		if e := m.made.Get(entity); e != nil {
			if e.Component() != nil {
				if set := activeVoiceSet(e.Component(), entity); set != 0 {
					return comms.Voiced{Entity: entity, Set: set}, true
				}
			}
			theme := uint64(e.SkinTheme())
			if theme == 0 {
				if master := m.masterOf(e.Master); master != nil {
					theme = uint64(master.skin.Theme)
				}
			}
			set, ok := t.SetFor(e.Definition, theme)
			return comms.Voiced{Entity: entity, Set: set}, ok && e.Definition != 0
		}
	}
	set, ok := t.Bodies[definition]
	return comms.Voiced{Entity: entity, Set: set}, ok && definition != 0
}

// converse draws a conversation for a pool's ask and queues its lines; its length in seconds.
func (m *Match) converse(s nodes.Speech) (float64, bool) {
	if m.voice == nil {
		return 0, false
	}
	var speakers []comms.Voiced
	// shortcut: 0x105C n137 lists the pilot's speaker from the mode's #14756e, which main's filter list leaves out; the mission's
	// speakers are added here. Read why n137 drops it to do without.
	for _, e := range append(s.Pool[:len(s.Pool):len(s.Pool)], m.missionSpeakers()...) {
		if slices.ContainsFunc(speakers, func(v comms.Voiced) bool { return v.Entity == e }) {
			continue
		}
		if v, ok := m.voicedOf(e); ok {
			speakers = append(speakers, v)
		}
	}
	ask := comms.Ask{Team: -1, Stimulus: s.Stimulus, Now: m.now, Map: m.maps.MapGUID, Subject: m.heroOf(s.Subject)}
	turns, ok := m.voice.Converse(speakers, s.Openers, s.Stimulus, ask)
	if !ok {
		m.logf("no conversation of stimulus %s among %d speakers", hex(s.Stimulus), len(speakers))
		return 0, false
	}
	length := 0.0
	for _, turn := range turns {
		m.turns = append(m.turns, pendingTurn{at: m.now + turn.At, speaker: turn.Speaker, subject: s.Subject, said: turn.Said})
		length = turn.At + turn.Seconds
	}
	m.logf("conversation of stimulus %s among %d speakers %X: %d lines, %.1f s", hex(s.Stimulus), len(speakers), s.Pool, len(turns), length)
	m.stepTurns()
	return length, true
}

// stepTurns says the conversations' lines whose time has come.
func (m *Match) stepTurns() {
	kept := m.turns[:0]
	for _, turn := range m.turns {
		if turn.at > m.now {
			kept = append(kept, turn)
			continue
		}
		message := comms.VoiceMessage(turn.speaker, turn.subject, 0, turn.said.Stimulus, turn.said.Key)
		owner := m.bodyOwner(turn.speaker)
		made := owner == nil && m.made != nil && m.made.Get(turn.speaker) != nil
		sent := 0
		for _, viewer := range m.players {
			if viewer.out == nil || viewer.gone || owner != nil && !m.clientHasBody(viewer, owner) || made && !viewer.seen.has(turn.speaker) {
				continue
			}
			viewer.out.QueueReliable(messages.VoiceLineID, message)
			sent++
		}
		m.logf("%08X says line %s of stimulus %s, to %d clients", turn.speaker, hex(turn.said.Key), hex(turn.said.Stimulus), sent)
	}
	m.turns = kept
}
