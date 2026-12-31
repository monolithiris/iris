// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/binary"
	"fmt"
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
)

var _ server.WheelTaker = (*Match)(nil)

// How many messages of a player are taken in any window (seconds). The wheel's graph locks at the fourth press within four seconds,
// so a hand never comes near these: they are for a client that floods.
const (
	wheelBurst  = 20
	usageBurst  = 10
	wheelWindow = 1.0
)

// bound limits how many messages of a kind each player gets through.
type bound struct {
	taken map[uint32][]float64 // the times of a player's last messages taken, by the player's entity
	lines logx.Limiter
}

// take reports whether the player may have one more message now: fewer than burst were taken in the window that ends now. A message
// that is refused does not count against the next.
func (b *bound) take(player uint32, now float64, burst int, window float64) bool {
	recent := slices.DeleteFunc(b.taken[player], func(at float64) bool { return now-at >= window })
	free := len(recent) < burst
	if free {
		recent = append(recent, now)
	}
	if b.taken == nil {
		b.taken = map[uint32][]float64{}
	}
	b.taken[player] = recent
	return free
}

// wheelLog writes a line about a player's wheel messages when the count of its kind has one due, so that a client that repeats
// itself cannot fill the log.
func (m *Match) wheelLog(p *Player, kind, format string, args ...any) {
	if count := m.wheel.lines.Hit(kind + " of " + p.name); count != 0 {
		m.logf("%s (%s, number %d)", fmt.Sprintf(format, args...), kind, count)
	}
}

// commsBody is the body a player speaks, emotes, and sprays from: a driven playable body pet when active,
// else the player's primary body.
func (m *Match) commsBody(p *Player) (*mover.Mover, *driver.BodyScript, uint32) {
	if d := p.driven(); d != nil && d.script != nil && !d.script.Retired() && m.petHasHeroComponent(d.definition) {
		return d.mover, d.script, d.pet.ID
	}
	return p.mover, p.bodyScript, p.body
}

// WheelChoice implements server.WheelTaker: a choice on the communication wheel or a hotkey of it (21608). It becomes a game message
// to the player's hero, whose graphs decide what is said, played or sprayed. The client expects no answer.
func (m *Match) WheelChoice(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil || m.deps.Comms == nil || m.deps.Settings.NoComms {
		return
	}
	m.recordMessage(p, recordedWheel, value)
	choice := comms.ChoiceOf(value)
	mv, script, speaker := m.commsBody(p)
	switch { // the bound is first, so that the choices refused below it count too
	case !m.wheel.take(p.entity, m.now, wheelBurst, wheelWindow):
		m.wheelLog(p, "wheel over the bound", "%s made more than %d wheel choices in %g s: dropped", p.name, wheelBurst, wheelWindow)
		return
	case !m.deps.Comms.IsOption(choice.Option):
		m.wheelLog(p, "wheel without an option", "%s chose %s on the wheel, which is no option", p.name, hex(choice.Option))
		return
	case !p.hasBody || script == nil || script.Retired():
		m.wheelLog(p, "wheel without a body", "%s chose %s on the wheel with no body to take it", p.name, hex(choice.Option))
		return
	case m.combat.IsDead(p):
		m.wheelLog(p, "wheel while dead", "%s chose %s on the wheel while dead", p.name, hex(choice.Option))
		return
	}
	var about expr.Entity
	if expr.ValidEntity(choice.Entity) {
		about.ID = choice.Entity
	}
	if mv != nil && script != nil && script.World != nil {
		pos := expr.Vec3{X: expr.F32(mv.Position[0]), Y: expr.F32(mv.Position[1]), Z: expr.F32(mv.Position[2])}
		script.World.Origin = &pos
		script.World.Facing = &[2]int{mv.Yaw, mv.Pitch}
		script.World.Look = &[2]int{mv.Yaw, mv.Pitch}
		v := driver.ViewVector(mv.Yaw, mv.Pitch)
		script.World.View = &v
		script.World.Eye = eyeHeightOf(mv)
	}
	params := &runtime.Params{ByID: map[int]expr.Value{
		comms.OptionParam:   expr.Asset{GUID: choice.Option},
		comms.TargetedParam: choice.Targeted,
		comms.EntityParam:   about,
	}}
	taken := script.Comp.SendMessage(guidname.MessageChoice, params, speaker)
	m.noteCommunication(p, choice.Option)
	m.wheelLog(p, "wheel choice", "%s chose %s on the wheel: %d nodes of the hero take it", p.name, hex(choice.Option), taken)
	if slot := comms.RingSlot(comms.VoiceRing, choice.Option); slot >= 0 {
		if m.worn == nil {
			m.worn = map[uint32]int{}
		}
		m.worn[p.entity] = slot
	}
}

// usageNotice hands a client's usage notice to the player's hero: the client sends one after a spray or a worn voice line, and the
// graphs of the sprays and callouts wait for it.
func (m *Match) usageNotice(p *Player, parameters []byte) {
	if m.deps.Comms == nil || m.deps.Settings.NoComms {
		return
	}
	worn := p.loadout()
	item := wornItemIn(parameters, slices.Concat(worn.Sprays[:], worn.VoiceLines[:]))
	_, script, speaker := m.commsBody(p)
	switch {
	case !m.usage.take(p.entity, m.now, usageBurst, wheelWindow):
		m.wheelLog(p, "usage over the bound", "%s sent more than %d usage notices in %g s: dropped", p.name, usageBurst, wheelWindow)
	case item == 0:
		m.wheelLog(p, "usage without an item", "%s sent a usage notice (%d bytes) that names none of the hero's items", p.name, len(parameters))
	case !p.hasBody || script == nil || script.Retired() || m.combat.IsDead(p):
		m.wheelLog(p, "usage without a hero", "%s sent a usage notice of %s with no living hero", p.name, hex(item))
	default:
		params := &runtime.Params{ByID: map[int]expr.Value{comms.ItemParam: expr.Asset{GUID: item}}}
		taken := script.Comp.SendMessage(guidname.MessageUsage, params, speaker)
		m.wheelLog(p, "usage notice", "%s used %s: %d nodes of the hero take it", p.name, hex(item), taken)
	}
}

// wornItemIn is the first of the items to stand in a notice's bytes as a little-endian u64, 0 for none. The blob is searched at every
// offset and not parsed.
func wornItemIn(blob []byte, items []uint64) uint64 {
	for ; len(blob) >= 8; blob = blob[1:] {
		if guid := binary.LittleEndian.Uint64(blob); guid != 0 && slices.Contains(items, guid) { // 0 is an empty slot, not an item
			return guid
		}
	}
	return 0
}

// bodyFilter is the filter word (component 26) of the player's bodies. With the communication off it is 0, and a filter a graph puts
// on the body itself stays unanswered.
func (m *Match) bodyFilter(p *Player) uint64 {
	if m.deps.Settings.NoComms {
		return 0
	}
	return p.teamBit() | p.kindBits()
}

// wireComms gives a player's body script what the wheel's graphs need: the answers about options and loadout, a voice, and an ear on
// the wheel's graph, which alone knows whether a press counted.
func (m *Match) wireComms(script *driver.BodyScript, p *Player) {
	if script == nil || m.deps.Comms == nil || m.deps.Settings.NoComms {
		return
	}
	script.World.Comms = commsAnswers{m}
	script.World.Speech = m.speakFor
	before := script.Comp.Ran
	script.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if before != nil {
			before(inst, node)
		}
		if inst.Graph.Index != comms.WheelGraph { // every node of every body comes by here
			return
		}
		switch node.RID {
		case comms.CountedPress:
			m.sayWorn(p, inst.Comp.Entity)
		case comms.RefusedPress:
			delete(m.worn, p.entity)
		}
	}
}

// sayWorn says the voice line of the slot the player pressed last, once.
func (m *Match) sayWorn(p *Player, speaker uint32) {
	slot, pressed := m.worn[p.entity]
	if !pressed {
		return
	}
	delete(m.worn, p.entity)
	if speaker == 0 {
		speaker = p.body
	}
	if stimulus := m.deps.Comms.Unlocks[p.loadout().VoiceLines[slot]]; stimulus != 0 && p.hasBody {
		m.speak(nodes.Speech{Speaker: speaker, Stimulus: stimulus})
	}
}

// commsAnswers answers a script's config vars about the wheel and the loadout (driver.Answerer).
type commsAnswers struct{ m *Match }

func (a commsAnswers) Native(cfg expr.Config, inst *runtime.Instance) (expr.Value, bool) {
	if inst == nil {
		return nil, false
	}
	eval := func(v any) expr.Value { return inst.Evaluate(v, nil) }
	return a.m.deps.Comms.Native(commsWorld(a), cfg, eval, inst.Comp.Entity)
}

// commsWorld is the match as the communication's evaluators see it (comms.World).
type commsWorld struct{ m *Match }

// A made entity is its master's (entities.Entity.Master), as achiever and a TrackStat's stat take it: Symmetra's teleporter 0x1647
// n2 tracks Players Teleported (0x...288, Huge Success) on STUConfigVarGetPlayerResponsible(#8117), and #8117 is the entrance pad
// (0x26F2), so with the pad no player's the stat never moved however often a teleport ran (round 18c).
func (w commsWorld) PlayerOf(entity uint32) (uint32, bool) {
	if w.m.made != nil {
		for range 8 { // a made entity's maker can itself be made (a turret's shot): follow to the player, a few links at most
			e := w.m.made.Get(entity)
			if e == nil || e.Master == 0 || e.Master == entity {
				break
			}
			entity = e.Master
		}
	}
	for _, p := range w.m.players {
		if !p.gone && (p.entity == entity || p.hasBody && p.body == entity) {
			return p.entity, true
		}
	}
	return 0, false
}

// Loadout is what the player of a player entity carries.
func (w commsWorld) Loadout(player uint32) (comms.Loadout, bool) {
	for _, p := range w.m.players {
		if !p.gone && p.entity == player {
			if w.m.deps.Settings.NoComms {
				return comms.Loadout{}, true // no component 65 is sent (loadoutComponents): the client's slots are empty
			}
			return p.loadout(), true
		}
	}
	return comms.Loadout{}, false
}

// loadout is what the player has equipped for the hero they play.
func (p *Player) loadout() comms.Loadout {
	equipped := p.cosmetics[p.heroGUID()]
	return comms.LoadoutOf(equipped.Sprays, equipped.Emotes, equipped.VoiceLines)
}

// loadoutComponents is the loadout as a component of the player's entity. It is there also when nothing is equipped, so that the
// client lets go of the last hero's items; with the communication off there is none.
func (p *Player) loadoutComponents() world.Components {
	if p.m.deps.Settings.NoComms {
		return nil
	}
	return world.Components{p.loadout().Component()}
}

// announcerKey returns the voice line key (076 asset) for an announcer stimulus (078/0EE asset),
// or 0 if not a known announcer line.
func announcerKey(stimulus uint64) uint64 {
	id := stimulus & 0xFFFF
	switch id {
	// 5-second countdown before attack/defense
	case 0x57:
		return guidname.VoiceLineCountdownFive // Five
	case 0x58:
		return guidname.VoiceLineCountdownFour // Four
	case 0x59:
		return guidname.VoiceLineCountdownThree // Three
	case 0x5B:
		return guidname.VoiceLineCountdownTwo // Two
	case 0x5C:
		return guidname.VoiceLineCountdownOne // One

	// Match time remaining
	case 0x19D:
		return guidname.VoiceLineSixtySecondsRemaining // Sixty seconds remaining
	case 0x067:
		return guidname.VoiceLineThirtySecondsRemaining // Thirty seconds remaining
	case 0x068:
		return guidname.VoiceLineTenSecondsRemaining // Ten seconds remaining
	case 0x066:
		return guidname.VoiceLineOvertime // Overtime

	// Score intros
	case 0x63B:
		return guidname.VoiceLineScore // Score:
	case 0x63C:
		return guidname.VoiceLineFinalScore // Final score:

	// Score numbers (winner/first score)
	case 0x61B:
		return guidname.VoiceLineScoreZero // Zero
	case 0x5FD:
		return guidname.VoiceLineScoreOne // One
	case 0x5FE:
		return guidname.VoiceLineScoreTwo // Two
	case 0x5FF:
		return guidname.VoiceLineScoreThree // Three
	case 0x600:
		return guidname.VoiceLineScoreFour // Four
	case 0x601:
		return guidname.VoiceLineScoreFive // Five
	case 0x602:
		return guidname.VoiceLineScoreSix // Six
	case 0x603:
		return guidname.VoiceLineScoreSeven // Seven
	case 0x604:
		return guidname.VoiceLineScoreEight // Eight
	case 0x605:
		return guidname.VoiceLineScoreNine // Nine
	case 0x606:
		return guidname.VoiceLineScoreTen // Ten

	// Secondary numbers (0xF8E..0xF97)
	case 0xF8E:
		return guidname.VoiceLineNumberOne // One
	case 0xF8F:
		return guidname.VoiceLineNumberTwo // Two
	case 0xF90:
		return guidname.VoiceLineNumberThree // Three
	case 0xF91:
		return guidname.VoiceLineNumberFour // Four
	case 0xF92:
		return guidname.VoiceLineNumberFive // Five
	case 0xF93:
		return guidname.VoiceLineNumberSix // Six
	case 0xF94:
		return guidname.VoiceLineNumberSeven // Seven
	case 0xF95:
		return guidname.VoiceLineNumberEight // Eight
	case 0xF96:
		return guidname.VoiceLineNumberNine // Nine
	case 0xF97:
		return guidname.VoiceLineNumberTen // Ten

	// "to X" score numbers (second score)
	case 0x61C:
		return guidname.VoiceLineScoreToZero // to zero
	case 0x61D:
		return guidname.VoiceLineScoreToOne // to one
	case 0x61E:
		return guidname.VoiceLineScoreToTwo // to two
	case 0x61F:
		return guidname.VoiceLineScoreToThree // to three
	case 0x620:
		return guidname.VoiceLineScoreToFour // to four
	case 0x621:
		return guidname.VoiceLineScoreToFive // to five

	// Round won / lost
	case 0x469:
		return guidname.VoiceLineFirstRoundWon // First round won
	case 0x46A:
		return guidname.VoiceLineFirstRoundLost // First round lost
	case 0x47A:
		return guidname.VoiceLineRound2Won // Round 2 won
	case 0x47C:
		return guidname.VoiceLineRound2Lost // Round 2 lost
	case 0x5C7:
		return guidname.VoiceLineRound3Won // Round 3 won
	case 0x5C4:
		return guidname.VoiceLineRound3Lost // Round 3 lost

	// Objective and round instructions
	case 0x4FA:
		return guidname.VoiceLineRound1CaptureTheObjective // Round 1. Capture the objective.
	case 0x4FB:
		return guidname.VoiceLineRound2CaptureTheObjective // Round 2. Capture the objective.
	case 0x4FC:
		return guidname.VoiceLineRound3CaptureTheObjective // Round 3. Capture the objective.
	case 0x464:
		return guidname.VoiceLineObjectiveActive // The objective is now active.
	case 0x167:
		return guidname.VoiceLinePrepareToAttack // Prepare to attack.
	case 0x168:
		return guidname.VoiceLinePrepareYourDefenses // Prepare your defenses.
	case 0x06B:
		return guidname.VoiceLineAttackCommencing // Attack commencing.
	case 0x05D:
		return guidname.VoiceLineAttackersIncoming // Attackers incoming.
	case 0x177:
		return guidname.VoiceLineCaptureTheObjective // Capture the objective.
	case 0x176:
		return guidname.VoiceLineDefendTheObjective // Defend the objective.
	case 0x664:
		return guidname.VoiceLineAttacking // Attacking.
	case 0x665:
		return guidname.VoiceLineDefending // Defending.
	}
	// Deathmatch kill/lead announcements: 0x8XX -> 0xA0XX
	if id >= 0x860 && id <= 0x8C0 {
		return guidname.TypeVoiceLine | uint64(id+0x9800)
	}
	return 0
}

// speak says a line for an entity that asks for one, by a stimulus or a criterion. Who the entity is decides which voice set gives
// the line: a player's hero speaks from the set of its body and skin. A training bot speaks from its own
// body's set (botSpeak), the game mode's entity from its definition's (modeSpeak).
func (m *Match) speak(s nodes.Speech) { m.speakFor(s) }

// speakFor is speak answering the line's length in seconds (the install's, comms.Line.Seconds; 0 for the fixed table's) and
// whether a line was said: a VoiceLine state lasts that long (nodes.TimedSpeaker).
func (m *Match) speakFor(s nodes.Speech) (float64, bool) {
	m.noteCriterion(s) // every graph's ask comes here: the bodies', the made entities', the mode's and the objects'
	if len(s.Pool) > 0 {
		return m.converse(s)
	}
	key := announcerKey(s.Stimulus)
	// The announcer's calls by the fixed table: only without the mode's graph, whose own calls the announcer's voice set answers (modeSpeak).
	if !m.modeFromGraph() && (s.Speaker == GameModeEntity || s.Speaker == 0 || key != 0) {
		stimID := s.Stimulus & 0xFFFF
		if m.announcer != nil && m.announcer[stimID] > 0 && m.now-m.announcer[stimID] < 1.0 {
			return 0, false
		}
		if m.announcer == nil {
			m.announcer = map[uint64]float64{}
		}
		m.announcer[stimID] = m.now

		fullStim := s.Stimulus
		if fullStim&0xFFFFFFFF00000000 == 0 {
			fullStim = 0x0EE0000000000000 | s.Stimulus
		}
		// from main (comms.go speakFor): a stimulus with no fixed key is asked of the announcer's set, which gives the line and its
		// length; with no line of it nothing is said (a 27500 with no key is nothing the client can play: the tutorial's 0xB56
		// pos 84 asks the mode entity for 0x4C9, which only the guide's set holds).
		seconds := 0.0
		if key != 0 {
			seconds = m.deps.Comms.LineSeconds(guidname.EntityGameMode, key)
		} else if m.voice != nil {
			ask := comms.Ask{Speaker: GameModeEntity, Body: guidname.EntityGameMode, Team: -1, Stimulus: fullStim, Now: m.now,
				Map: m.maps.MapGUID, Subject: m.heroOf(s.Subject)}
			if said, ok := m.voice.Say(ask); ok {
				key, seconds = said.Key, said.Seconds
			}
		}
		if key == 0 {
			m.logf("announcer has no line of stimulus %s", hex(fullStim))
			return 0, false
		}
		sent := 0
		for _, viewer := range m.players {
			if viewer.out == nil || viewer.gone {
				continue
			}
			message := comms.VoiceMessage(GameModeEntity, s.Subject, 0, fullStim, key)
			viewer.out.QueueReliable(messages.VoiceLineID, message)
			sent++
		}
		m.logf("announcer says line %s of stimulus %s, to %d clients", hex(key), hex(fullStim), sent)
		return seconds, true
	}
	if m.voice == nil {
		return 0, false
	}
	speaker := m.bodyOwner(s.Speaker)
	if p := m.masterOf(s.Speaker); p != nil && p.hero.NPC && p.hasBody {
		speaker, s.Speaker = p, p.body // an NPC's controller has no voice either (madeSpeak)
	}
	if speaker == nil {
		if b := m.botAt(s.Speaker); b != nil {
			return m.botSpeak(b, s)
		} else if s.Speaker == GameModeEntity {
			return m.modeSpeak(s)
		} else if m.made != nil {
			if e := m.made.Get(s.Speaker); e != nil {
				return m.madeSpeak(e, s)
			}
		}
		if owner := m.masterOf(s.Speaker); owner != nil && owner.hasBody && !owner.gone {
			if d := owner.driven(); d != nil && m.petHasHeroComponent(d.definition) {
				s.Speaker = d.pet.ID
				return m.madeSpeak(d.pet, s)
			}
			s.Speaker = owner.body
			speaker = owner
		} else if team, object := m.objectTeamOf(s.Speaker); object { // Junkenstein over the castle (0x36DA), whom each Shock-Tire's 0xC93 n3 asks
			return m.entitySpeak(s.Speaker, m.objects.Runner(s.Speaker).Definition, team, "object "+hex(uint64(s.Speaker)), s)
		} else {
			return 0, false
		}
	}
	ask := m.voiceAsk(s, speaker)
	said, ok := m.drawLine(ask, s)
	if !ok {
		return 0, false
	}
	sent := m.sendLine(s, said, func(viewer *Player) bool { return m.clientHasBody(viewer, speaker) })
	m.logf("%s says line %s of stimulus %s, to %d clients", speaker.name, hex(said.Key), hex(said.Stimulus), sent)
	return said.Seconds, true
}

// drawLine draws the line a speech asks for: of its stimulus, or of the stimulus its criterion finds when it names none.
func (m *Match) drawLine(ask comms.Ask, s nodes.Speech) (comms.Said, bool) {
	if s.Stimulus == 0 {
		return m.voice.SayCriterion(ask, s.Criterion)
	}
	return m.voice.Say(ask)
}

// sendLine sends a line to the players whose client has the speaker, and returns how many those are. A client looks the line up in
// the voice of the speaker it has, so one without it can do nothing with the message.
func (m *Match) sendLine(s nodes.Speech, said comms.Said, has func(viewer *Player) bool) int {
	message := comms.VoiceMessage(s.Speaker, s.Subject, 0, said.Stimulus, said.Key)
	sent := 0
	for _, viewer := range m.players {
		if viewer.out != nil && !viewer.gone && has(viewer) {
			viewer.out.QueueReliable(messages.VoiceLineID, message)
			sent++
		}
	}
	return sent
}

// voiceTeam is the team a speaker of a team speaks for: in a free-for-all everyone's is the one team of that mode.
func (m *Match) voiceTeam(team int) int {
	if m.maps.FreeForAll {
		return freeForAllTeam
	}
	return team
}

// hurtCriteria are the criteria a body's voice graph asks when it is hit.
var hurtCriteria = [...]uint64{guidname.IdentifierHurtHeavy, guidname.IdentifierHurtLight, guidname.IdentifierHurtPastTwentieth}

// botSpeak says a training bot's line, from the voice set of its body. A bot that a bot hurt last does not cry out: a player of the
// live game reports that the bots the range's shooters hit all day are quiet.
func (m *Match) botSpeak(b *bots.Bot, s nodes.Speech) (float64, bool) {
	if slices.Contains(hurtCriteria[:], s.Criterion) && m.botAt(b.HurtBy) != nil {
		return 0, false
	}
	team := m.voiceTeam(b.Team)
	ask := comms.Ask{Speaker: b.Entity, Body: b.Body, Team: team, Stimulus: s.Stimulus, Now: m.now, Map: m.maps.MapGUID,
		Subject: m.heroOf(s.Subject), SubjectGender: m.genderOf(s.Subject), Held: m.criteria.of(b.Entity)}
	said, ok := m.drawLine(ask, s)
	if !ok {
		return 0, false
	}
	sent := m.sendLine(s, said, func(viewer *Player) bool { return m.combat.Observers().Has(viewer, b.Entity) })
	m.logf("bot %s says line %s of stimulus %s, to %d clients", b.Name, hex(said.Key), hex(said.Stimulus), sent)
	return said.Seconds, true
}

// modeSpeak is a line of the game mode's entity, the announcer: its graph 0x3F2 has the calls for the setup's countdown, the time
// remaining, overtime and the Play of the Game, and the server speaks those of its VoiceLine states that are neither client-only nor
// synchronized. The voice set of the entity's definition gives the line (0x07A000000000001D for guidname.EntityGameMode, from the
// install), for no team, as the entity has none. It goes as 27500 with the mode's entity as the speaker, whose own component the client
// takes the voice from, so only to the clients that have the entity: those that get the mode from its graph. To all of them: each
// client decides by the stimulus's audience whether it plays the line.
func (m *Match) modeSpeak(s nodes.Speech) (float64, bool) {
	ask := comms.Ask{Speaker: s.Speaker, Body: m.modeVoiceBody(), Team: -1, Stimulus: s.Stimulus, Now: m.now,
		Map: m.maps.MapGUID, Subject: m.heroOf(s.Subject)}
	if mode := m.modePlay.mode; mode != nil {
		ask.Set = activeVoiceSet(mode.Comp, s.Speaker)
	}
	said, ok := m.drawLine(ask, s)
	if !ok {
		return 0, false
	}
	message := comms.VoiceMessage(s.Speaker, s.Subject, 0, said.Stimulus, said.Key)
	sent := 0
	for _, viewer := range m.players {
		// from main (speakFor: every client with an outbox): a client the mode entity's create was sent to; the line goes
		// reliable after that create, so its client has the entity by then (no wait for the create's ack)
		if viewer.out == nil || viewer.gone || viewer.modeRemote == nil {
			continue
		}
		viewer.out.QueueReliable(messages.VoiceLineID, message)
		sent++
	}
	m.logf("the game mode says line %s of stimulus %s, to %d clients", hex(said.Key), hex(said.Stimulus), sent)
	return said.Seconds, true
}

// modeVoiceBody is the definition whose STUVoiceSetComponent voices the game mode entity: the entity's own definition
// (modeDefinition: the map's +0xF0 on the 22 maps that name one, gm2), as the client takes the line's voice from the speaker
// entity's own component (sounds.md 13.3): a definition with no voice set says nothing, as on the client. On Lijiang (12E0) and
// Numbani (F4A) the set is guidname.EntityGameMode's 0x07A000000000001D too (TestTheAnnouncerSpeaksWithTheModeEntitysOwnVoiceSet).
// The client's entity is built from the create's definition (modeDefinition), so that is the one whose set voices it.
func (m *Match) modeVoiceBody() uint64 { return m.modeDefinition() }

// botAt is the training bot with the entity, nil for none.
func (m *Match) botAt(entity uint32) *bots.Bot {
	for _, b := range m.bots {
		if b.Entity == entity {
			return b
		}
	}
	return nil
}

// voiceAsk is a player's speech as the voice draws it: who speaks, for which team and about whom.
func (m *Match) voiceAsk(s nodes.Speech, speaker *Player) comms.Ask {
	team := m.voiceTeam(speaker.team)
	return comms.Ask{Speaker: s.Speaker, Body: speaker.ownBodyGUID(), Team: team, Stimulus: s.Stimulus, Now: m.now,
		Map: m.maps.MapGUID, Subject: m.heroOf(s.Subject), SubjectGender: m.genderOf(s.Subject), Held: m.criteria.of(s.Speaker, speaker.entity),
		Theme: uint64(speaker.skin.Theme), Set: m.graphVoice(speaker)}
}

// genderOf is the gender of the voice a player's body, a bot or a made entity speaks with (comms.Tables.GenderOf), 0 for none.
// A line's STUCriteria_SubjectMatterIsGender asks it of the line's subject: Ana's Nano Boost line for the enemies (0x0B9E n23,
// stimulus 0x5F7, "Sprchrg-Enmy") has one line for a boosted man and one for a woman, so with no gender it said none.
func (m *Match) genderOf(entity uint32) int {
	if m.deps.Comms == nil {
		return 0
	}
	if p := m.bodyOwner(entity); p != nil {
		return m.deps.Comms.GenderOf(p.ownBodyGUID(), uint64(p.skin.Theme))
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			return m.deps.Comms.GenderOf(b.Body, 0)
		}
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil { // D.Va in her mech, Echo's copy: the body the player drives is an entity of its own
			var theme uint64
			if p := m.driverOf(e); p != nil {
				theme = uint64(p.skin.Theme)
			}
			return m.deps.Comms.GenderOf(e.Definition, theme)
		}
	}
	return 0
}

// heroOf finds which hero an entity shows: a player's, a bot's, or a made body's (a mission's unit or a hero pet). Other entities give 0.
func (m *Match) heroOf(entity uint32) uint64 {
	if p := m.bodyOwner(entity); p != nil {
		return p.heroGUID()
	}
	if b := m.botAt(entity); b != nil {
		return b.Hero
	}
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Hero != 0 {
			return e.Hero
		}
	}
	return 0
}

// bodyOwner is the player whose body the entity is, nil for none.
func (m *Match) bodyOwner(entity uint32) *Player {
	for _, p := range m.players {
		if p.hasBody && p.body == entity && !p.gone {
			return p
		}
	}
	return nil
}

// clientHasBody reports whether the viewer's client has the owner's body. Its own body's create is acknowledged to the script that
// runs it, another's to the observers.
func (m *Match) clientHasBody(viewer, owner *Player) bool {
	if viewer != owner {
		return m.combat.Observers().Has(viewer, owner.body)
	}
	return owner.bodyScript != nil && owner.bodyScript.CreateArrived()
}
