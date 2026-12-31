// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Speech is one ask for a voice line: the entity that speaks, the stimulus (a VoiceLine state's) or the criterion
// identifier (a Criteria action's), and the entity the line is about (0: none). A VoiceLine state with a speaker pool
// (m_conversationParticipants) asks once for the whole pool: Pool are its entities and Openers the ones m_targets names (nil: any), and
// the speaker is 0; the world draws a conversation of the stimulus among them (comms.Voice.Converse).
type Speech struct {
	Speaker   uint32
	Stimulus  uint64
	Criterion uint64
	Subject   uint32
	Pool      []uint32
	Openers   []uint32
}

// Speaker is a world that takes asks for voice lines. A world that is no Speaker takes none.
type Speaker interface {
	Speak(s Speech)
}

func registerSpeech(r *runtime.Registry) {
	r.Handler(criteria, "STUStatescriptActionCriteria")
	r.State(func(s *runtime.State) runtime.Hooks { return &voiceLine{Base: runtime.Base{State: s}} }, "STUStatescriptStateVoiceStimulus")
	r.Handler(criterionEvent, "STUStatescriptActionStrobeAISpawners")
	r.Handler(aiSayChat, "STUStatescriptActionAISayChat") // aichat.go
}

// criteria is the Criteria action: each entity of m_targets (else this one) asks for a line of the criterion
// m_identifier, about m_subjectMatter; then m_outPlug. The client's own class for it does nothing (unverified), so the
// server's ask is the only one.
func criteria(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if speaker, ok := inst.Comp.World.(Speaker); ok {
		if criterion := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_identifier", nil, false)); criterion != 0 {
			for _, who := range speakers(inst, node.Fields) {
				speaker.Speak(Speech{Speaker: who, Criterion: criterion, Subject: subjectOf(inst, node.Fields)})
			}
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// TimedSpeaker is a Speaker that says whether a line was said and how long it lasts, in seconds (the line's length the
// install gives, comms.Line.Seconds): its VoiceLine states end as the client's own do (voiceLine). From main.
type TimedSpeaker interface {
	SpeakFor(s Speech) (seconds float64, said bool)
}

// voiceSaid is the VoiceLine state's timer 1: a line was said.
const voiceSaid = 1

// voiceLine is the VoiceLine state (STUStatescriptStateVoiceStimulus, SsStateTimedCue in the client image): each entity of m_targets (else this
// one) asks for a line of its stimulus m_stimulus. The client speaks a client-only one itself and leaves the others to the
// server (unverified); the server never begins a client-only one.
//
// It runs as the client's class does (: its begin, its late update and its timer
// ; glorp-doom's reading, which main's and (effects 13.3) agree with on the ends). The begin reads the
// delay m_preWait and the tail m_wait once and joins the late pass, which asks once the delay has gone by. A line said
// posts timer 1 at 0 ms, which writes round(length*1000) + round(tail*1000) ms, in seconds, to m_out_TotalDuration
// and follows m_onStartVoicePlug, and the state finishes once the length and the tail have gone by since the ask; none said
// finishes it once more than the delay and the tail have gone by since the begin. The class reads the game's clock, not
// the statescript's: the double at, which only sets, once a loop, from the performance
// counter; so a begin and the late pass of its frame read the same time, here the frame's start (clock). MEASURED, the
// client ends a VoiceLine with no delay, no wait and no line a tick after it begins (key-012f-1 P 2336 +49, 2337 -49).
// CODE: an absent field is 0 s (the update reads m_preWait +0x110 and m_wait +0x118 through with the
// default 0). A line's length is 0 in a world that is no TimedSpeaker or for a set the install gives none.
//
// The schema puts these fields 8 bytes short of the class's from m_out_TotalDuration on (its record is 376 bytes, the class's 384),
// and the sibling STUStatescriptStateVoiceConversationLine's timer 1 writes its m_out_TotalDuration and follows its m_onStartVoicePlug as this one's
// writes +0x150 and follows +0x160 (INFERRED from the offsets). Doomfist's kill line (0D06 n110) runs n109 off it.
//
// shortcut: a line's later parts (the voice system's vt+168, timer 2), the retries of a length not loaded yet and the
// client's gate (state +192, instance flag 8) are not modelled; upgrade when a line the server says has parts.
//
// A state whose m_stimulus is a literal STUConfigVarVoiceStimulus naming no stimulus stays on until its parent ends it.
// MEASURED: Sigma's 0x1D02 n79 (st33, no delay, wait 0) is begun in 44 of the 62 keys and neither the recording server
// (P) nor the client (C) ends it in any of them, while n77 (st31) of the same graph, with a stimulus, ends 1 to 3 ticks
// after its begin in the keys whose voice states end at all (key-023b-10, 44, 50..62). CODE does not settle it yet: the
// late update reads +0xE8 through and takes the finish path on a null answer, so what that evaluator
// gives for a null asset is the open part (HYPOTHESIS: a handle, not null). Five nodes of the install have such a
// literal (0x1D02 n79, 0x0D4A n58 and n119, 0x13C3 n50 and n102); a dynamic stimulus that comes out null is not this case.
type voiceLine struct {
	runtime.Base
	begin, delay, tail int // ms on the clock
	lasts, end         int // a line said: its length and the tail, and when they are over (ms)
	asked, said        bool
	held               bool // the stimulus is a literal naming none: the state stays on
}

func (v *voiceLine) OnBegin() {
	v.begin, v.asked, v.said = v.clock(), false, false
	v.delay, v.tail = v.ms("m_preWait"), v.ms("m_wait")
	v.held = noStimulus(v.Field("m_stimulus"))
	if v.held {
		return
	}
	v.LateTicks()
}

// noStimulus reports whether a stimulus field is a literal STUConfigVarVoiceStimulus whose m_voiceStimulus names none.
func noStimulus(cfg any) bool {
	o, ok := cfg.(data.Object)
	return ok && data.Str(o["$"]) == "STUConfigVarVoiceStimulus" && data.GUID(o["m_voiceStimulus"]) == 0
}

// clock is the class's time in ms: the start of the frame.
func (v *voiceLine) clock() int { return v.Inst.Comp.Frame * v.Inst.Comp.FrameMS }

func (v *voiceLine) Late() {
	now := v.clock()
	if !v.asked {
		if now-v.begin < v.delay {
			return
		}
		v.asked = true
		if length, said := v.ask(); said && length > 0 {
			v.said, v.lasts = true, expr.RoundHalfAway(expr.F32(length*1000))+v.tail
			v.end = now + v.lasts
			v.TimerAt(0, voiceSaid, false)
			return
		}
	}
	if v.said && v.end <= now || !v.said && now-v.begin > v.delay+v.tail {
		v.RequestFinish(0)
	}
}

func (v *voiceLine) Timer(param int) {
	if param != voiceSaid {
		return
	}
	if target, ok := expr.Lvalue(v.Field("m_out_TotalDuration")); ok {
		v.Inst.Write(target, true, expr.F32(float64(v.lasts)*0.001))
	}
	v.Inst.Follow(v.Node, "m_onStartVoicePlug", v.State)
}

// ms is a field of seconds of the node in ms, 0 when it has none or a negative one.
func (v *voiceLine) ms(name string) int {
	if field := v.Field(name); field != nil {
		return max(0, secondsToMS(v.Evaluate(field, false)))
	}
	return 0
}

// ask asks for the line, for each speaker: the longest line said, and whether one was.
func (v *voiceLine) ask() (float64, bool) {
	speaker, ok := v.Inst.Comp.World.(Speaker)
	if !ok {
		return 0, false
	}
	stimulus := assetOf(v.EvalField("m_stimulus", false))
	if stimulus == 0 {
		return 0, false
	}
	subject := subjectOf(v.Inst, v.Node.Fields)
	timed, _ := speaker.(TimedSpeaker)
	// The pool (m_conversationParticipants, the entities of filter flag 0x80000 wherever a graph gives one: match.speakerFlag): Retribution's
	// objective graph 0x105C sets it at its start (n119 -> #14247e: the match's bodies and the entities
	// tagged 0x554, the pilot's speaker 0x24BF, filtered by flag 0x80000) and names it on all its 19 VoiceLine states, whose
	// stimuli start conversations across the heroes' and the pilot's sets (DATA). INFERRED that the pool is who may speak the
	// conversation's lines.
	if pool := v.Field("m_conversationParticipants"); pool != nil && timed != nil {
		entities := entitiesOf(v.Evaluate(pool, false))
		if spec, ok := pool.(data.Object); ok && data.Str(spec["$"]) == tagSpecClass {
			// a tag spec (0x100B's PA line 0x94F: no tag, the filter flag 0x80000): its members
			entities, _ = tagSpecEntities(v.Inst, spec)
		}
		if len(entities) > 0 {
			var openers []uint32
			if v.Node.Fields["m_targets"] != nil {
				openers = speakers(v.Inst, v.Node.Fields)
			}
			// a stimulus that starts no conversation the pool can say is asked as a plain line (a hero's voice graph 0xE05 names a pool too)
			if length, said := timed.SpeakFor(Speech{Stimulus: stimulus, Subject: subject, Pool: entities, Openers: openers}); said {
				return length, said
			}
		}
	}
	longest, said := 0.0, false
	for _, who := range speakers(v.Inst, v.Node.Fields) {
		s := Speech{Speaker: who, Stimulus: stimulus, Subject: subject}
		if timed == nil {
			speaker.Speak(s)
			continue
		}
		if length, ok := timed.SpeakFor(s); ok {
			longest, said = max(longest, length), true
		}
	}
	return longest, said
}

// speakers are the entities m_targets names, this instance's entity when it names none.
func speakers(inst *runtime.Instance, fields data.Object) []uint32 {
	if fields["m_targets"] == nil {
		return []uint32{inst.Comp.Entity}
	}
	return entitiesOf(inst.EvaluateRef(fields["m_targets"], nil))
}

func subjectOf(inst *runtime.Instance, fields data.Object) uint32 {
	if cfg := fields["m_subjectMatter"]; cfg != nil {
		if who := expr.ToEntity(inst.Evaluate(cfg, nil)); expr.ValidEntity(who) {
			return who
		}
	}
	return 0
}

func assetOf(v expr.Value) uint64 {
	if a, ok := v.(expr.Asset); ok {
		return a.GUID
	}
	return 0
}

// AISpawner is a world that has the map's AI spawners make their bots (from main): the mode's.
type AISpawner interface {
	SpawnAI(identifier uint64)
}

// criterionEvent is STUStatescriptActionStrobeAISpawners (generic action): the identifier m_spawnerID (a 0D8 key, the id space of the Criteria
// action's m_identifier) as a criterion the entity's voice raises, then m_outPlug. It has no targets and no subject, so
// the speaker is the entity of the graph. It appears 13 times in the conversation graphs 0xB57 and 0xB58, each after a
// VoiceLine begins or a message branch and before a wait of server frames. HYPOTHESIS (medium) that it is the Criteria
// action without its fields: nothing reads a value back.
func criterionEvent(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if spawner, ok := inst.Comp.World.(AISpawner); ok {
		// from main (nodes.spawnAI): the map's AI spawner m_spawnerID names makes its bot (0xB57 n237 0x1CC8 ...: the
		// identifiers of data/ai_spawners_174.json), which the step graph finds two frames later
		if identifier := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_spawnerID", nil, false)); identifier != 0 {
			spawner.SpawnAI(identifier)
		}
		return noOp(inst, node, caller)
	}
	if speaker, ok := inst.Comp.World.(Speaker); ok {
		if criterion := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_spawnerID", nil, false)); criterion != 0 {
			speaker.Speak(Speech{Speaker: inst.Comp.Entity, Criterion: criterion})
		}
	}
	return noOp(inst, node, caller)
}
