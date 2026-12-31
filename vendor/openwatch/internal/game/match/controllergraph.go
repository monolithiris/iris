// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/content"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroes"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/jamcodec"
	"openwatch/internal/tasks"
)

// The hero select controller of a player that runs from its graph (controllerFromGraph). In a match without a mode runner,
// or whose mode graph failed, nothing here acts and the hand-written frame of select.go stays.
//
// The graph is the one the mode's record names as the controller of the team (0C90 for the attack modes and Control; the
// others have their own). It runs on the player's own entity with its children 288A, 288B and 288D, as a driver.BodyScript
// with no body (driver.Config.Initial), and moves with the player's command frames as the client's copy does.
//
// Around it:
//   - Messages: those to the mode's settings reach the runner, those to an entity of the match go by deliver. It hears the
//     signals the mode holds up for the world; 0x692, assembling, is the one that delays the spawn (modemsg.go).
//   - Questions: wireFilters answers for filters and teams, the settings entity for the mode, and heroselect.Answers over
//     controllerFacts for the hero, the spawn room and the heroes allowed.
//   - Frames: BodyScript.Frames, the owner's way, sent by controllerFrames where sendController's stream would have been.
//   - The engine's work, StateHero and Respawn (driver.BodyWorld.Spawn and Respawn, nodes.EngineSpawner), is in
//     spawnflow.go. The graph says when and where a body appears: a pick makes none, and combat's timer brings none back.
//   - Variable 0x986 of 288B says whether the screen is open. The graph's Stacks alone set it for these players, and
//     p.selectOpen is not written (fromGraph).
//   - Variable v940, the hero, is the graph's. controllerHeroChanged writes it only for a body made without the graph: by
//     the lobby's hero command or for a new skin. The notice of a hero switch is written by controllerNotice.
//
// A first spawn goes: the pick is stored, the teams are assembled, 0x685 asks the mode, 0x687 answers with a point
// (nodes/pick.go), and StateHero asks for the hero there. Until that made a body, expr.PawnClass has no pawn of the owner
// to give the graph. See KNOWN-GAPS.md, gap-match-rules.

// controllerFromGraph reports whether the players' controllers run from their graph. The graph needs two things: the mode's
// own graph running, and in its closure something that takes the spawn request (spawnAnswered). Without them no one would
// hand out a body, so the players keep the hand-written way.
func (m *Match) controllerFromGraph() bool {
	// A mission whose controller holds the story's line-up (Retribution's 0xF44) keeps the hand frame (lineup.go): run from 0xF44
	// no client drew it or sent a pick (live). The other missions' controllers run from their graphs, as the earlier restoration
	// plays them (earlier).
	if m.waves != nil && !m.earlier() {
		return false
	}
	return m.modeRuns() && m.modePlay.spawnAnswered
}

// modeTeamOf is the entry of the mode's record for the player's team, or the first entry when none is for it; false when
// the mode has no record or its record no teams.
func (m *Match) modeTeamOf(p *Player) (graph.ModeTeam, bool) {
	record, ok := m.deps.Graphs.Mode(m.maps.ModeGUID)
	if !ok || len(record.Teams) == 0 {
		return graph.ModeTeam{}, false
	}
	entry, team := record.Teams[0], modeFacts{m}.teamOf(p)
	for _, t := range record.Teams {
		if t.Team == team {
			entry = t
		}
	}
	return entry, true
}

// controllerGraphOf is the graph the mode gives the player's controller; false for none.
func (m *Match) controllerGraphOf(p *Player) (int, bool) {
	entry, ok := m.modeTeamOf(p)
	return entry.Controller, ok && entry.Controller != graph.NoGraph
}

// startController makes the script of the player's controller, at the frame of the last command. The entity was sent just
// before, so its create counts as arrived. When the graph does not start, the player keeps the hand-written frame.
//
// A spectator runs none: it is on no team, and the mode's team controller it would get (modeTeamOf: the first team's; 0C90 for
// Control and Escort) opens hero select at its state 1, which a spectator got live (2026-11-22). It gets no hand-written frame
// either (sendController). Retail's controller of a spectator is not known: INFERRED that it runs no team's graph. A spectator
// joins no team while the match runs (changeTeam).
func (m *Match) startController(p *Player) {
	if !m.controllerFromGraph() || p.controller != nil || p.bot != nil && !p.bot.ctlTried || p.spectator() {
		return
	}
	index, ok := m.controllerGraphOf(p)
	if !ok {
		return
	}
	initial := []int{index}
	if m.maps.ModeGUID == guidname.ModePracticeRange && index == 0x13C1 && p.bot == nil {
		// The Range controller omits the multikill graph that 0C90 launches.
		initial = append(initial, 0x0215)
	}
	cfg := driver.Config{
		Entity: p.entity, StartFrame: m.newestFrame(p), Quanta: p.quanta, Mode: m.maps.ModeGUID, Initial: initial,
		Graphs: m.deps.Graphs, RayFilters: m.deps.RayFilters, Names: m.deps.Names, Encoder: m.deps.Encoder, Rand: m.random, Log: m.controllerLog,
		Registry: m.deps.nodes(), StateTrace: m.deps.Settings.StateTrace, NoAsked: m.deps.Settings.NoAskedClasses, Controller: p.entity,
		Filter: playerFilter | p.teamBit(), Rules: m.rulesFor(p),
		Wire: func(script *driver.BodyScript) {
			p.controller = script
			// the owner's client holds the controller: 288B n200's 1399 (a pick IsHeroPlayable refuses) lifts its lock (n201 -> n205)
			script.Comp.OwnClient = p.bot == nil
			script.World.Deliver, script.World.Hold = m.deliver, m.hold
			script.World.Refresh = m.refreshHold
			script.World.Settings = m.modeSettings()
			script.World.DummyBots = matchDummyBots{m} // a section child of an object's graph on the player's entity
			script.World.Roster = objectHost{m}        // the computer's gallery child (0x265F n28's filter STUConfigVarGetAllPlaytestReadyHeroes / STUConfigVarGetHeroGameplayEntityDef)
			script.World.BodyPools = m.bodyPools       // 0x13C1 n529's STUConfigVarGetEntityCombinedHealth of the controller's pawn: the locked pick follows the living body
			script.World.Trained = func() bool { return m.controllerTrained(p) }
			script.World.WriteVar = m.writeEntityVar
			// 0x215's multikill count (n14 Eliminated -> n17 v2023++ -> n33 v2023 >= 3 -> n31/n30) tracks its stats on its owner, the
			// controller: without the hook driver.World.TrackStat answered false and the multikill was filed nowhere.
			script.World.Stat, script.World.StatEvent = m.trackStat, m.statEvent
			// 0x215's team-kill check (0x722 -> n46 StateFilterArray of STUConfigVarGameParticipantsBodyList -> n45 -> n40 -> n41 -> n51 0x646) lists the bodies as a
			// body's graph does (stock 0xce2e40 answers the class in every script): without it the class read null on every
			// player entity (night log 2026-11-28, 176 reads) and no team kill was ever announced
			script.World.PlayerBodies = modeFacts{m}.PlayerBodies
			// 0xF74's bounty criteria (n59 Pay Up, n61 Quick on the Draw, n68 Not So Fast, Outlaw) and 0xFC3's Lucioball ones are
			// Criteria actions of the controller: without the hook driver.World.SpeakFor answered nothing and noteCriterion never ran.
			// No controller graph of any mode holds a VoiceStimulus or conversation state, so the hook adds criteria, no voice lines.
			script.World.Speech = m.speakFor
			script.World.TeamIndex, script.World.Orders = m.setTeamIndex, m.takeOrder // teamindex.go, orders.go
			script.World.AFK = afkWorld{m}
			script.World.Launches = m.controllerLaunches
			script.World.Spawn = func(r nodes.HeroRequest) { m.controllerSpawn(p, r) }
			script.World.Respawn = func(r nodes.RespawnRequest) { m.controllerRespawn(p, r) }
			script.World.Drop = func(uint32) { m.dropPawn(p) }
			answers := heroselect.Answers{Facts: controllerFacts{m}}
			if m.junkensteinMode() { // its start waits for the picks (stepDefenderPicks)
				answers.TeamPlayers = m.pickingDefenders
			}
			script.World.Select = answers
			script.World.HeroFilter = controllerFacts{m}.SetHeroFilter
			script.World.RotationOf = objectHost{m}.FacingOf // the spawn point's yaw the StateHero faces (0xC90 n0)
			// 0x0C90 n183 takes a forced hero (0xCBC, Start Forcing Player To Be Hero) only when the roster (STUConfigVarGetAllPlaytestReadyHeroes) holds it
			script.World.Roster = objectHost{m}
			script.World.Others, script.World.Extra = func(entity uint32) *runtime.Component { return m.controllerOther(p, entity) }, m.otherVar
			m.holdModeSignals(script)
			m.wireFilters(script, p)
		},
	}
	resume := p.controllerResume
	if resume != nil {
		cfg.Restore = resume.restore
	}
	script, err := driver.New(cfg)
	if err != nil {
		p.controller = nil
		m.warnf("%s's controller graph does not start, the hand-written frame stays in use: %v", p.Describe(), err)
		return
	}
	script.AssumeCreated()
	m.logf("%s's controller runs from its graph %04X", p.name, index)
	if resume != nil {
		return // the old controller took the pick already: its states and variables are the new one's
	}
	if p.left.IsSet() && !p.hasBody { // a pick made before the graph ran (controllerPending) is the graph's to make
		pick := clientPick(p, p.left.Get())
		m.controllerMessage(p, pick, guidname.MessagePickHero, jamcodec.BytesAt(pick, "+0x80"))
	}
}

// controllerPending says whether the player's controller is to run from its graph but has not started yet (its entity is out,
// the controller comes sendController later, lifecycle.go). A pick in that window is held for the graph (p.left): a body the
// server made itself is one the graph never asked for, and the graph then stored every later pick without making its body
// (live 2026-10-31 04:07:29, a relaunched autotest client: "plays Brigitte" before "controller runs from its graph 0C90", later
// picks acknowledged and the body stayed Brigitte; TestAnAdminPickBeforeTheControllerRunsIsTheGraphs).
func (m *Match) controllerPending(p *Player) bool {
	if p.controller != nil || p.bot != nil || p.gone || p.stepsDone >= 4 || !m.controllerFromGraph() || p.spectator() {
		return false
	}
	_, ok := m.controllerGraphOf(p)
	return ok
}

// controllerLaunches is where a PlayScript of a controller's graph runs. One that names the mode entity runs on the mode's
// component (Lucioball's 0xFC3 pos 42 plays 0x1012, its spawn manager, on the settings), any other on the component of the
// entity it names, as in the graphs of a body.
func (m *Match) controllerLaunches(entity uint32) *runtime.Component {
	if entity == GameModeEntity && m.modeRuns() {
		return m.modePlay.mode.Comp
	}
	return m.componentOf(entity)
}

// controllerOther is the component whose variables a controller's graphs read for another entity (driver.BodyWorld.Others): the
// mode entity's (the stage Deathmatch's kill entry waits for, 0xF74 n9 -> n33, reads the settings' 0x3B and 0x2DBE), another
// player's controller for that player's entity, else the component the match runs for the entity; nil for the controller's own
// entity, whose variables are its own. After LeSqueed's vm-casc-parser commit f6a9bd90 (match/controller.go
// controllerWorld.EntityVar over route.comp).
func (m *Match) controllerOther(p *Player, entity uint32) *runtime.Component {
	if entity == p.entity {
		return nil
	}
	if entity == GameModeEntity {
		if m.modeRuns() {
			return m.modePlay.mode.Comp
		}
		return nil
	}
	for _, q := range m.players {
		if !q.gone && q.entity == entity && q.controller != nil && !q.controller.Retired() {
			return q.controller.Comp
		}
	}
	return m.componentOf(entity)
}

// controllerLog writes a controller's line, marked so that it is not taken for a body's.
func (m *Match) controllerLog(format string, args ...any) {
	m.deps.Log.Infof("[controller] "+format, args...)
}

// stopController ends the controller's script. A client that was sent its frames keeps the last of them: the hand-written
// ones count from 1 on another stream, and it could not follow them (controllerSent).
func (m *Match) stopController(p *Player) {
	if p.controller == nil {
		return
	}
	p.controllerSent = p.controllerSent || p.controller.Stream.Last() > 0
	p.controller.Retire()
	p.controller = nil
}

// dropControllers ends every controller when the mode's graph has failed, for they need it to answer 0x685 with 0x687. With
// them gone RespawnFromGraph is false, so a body that has died is given combat's timer here, and a pick still waiting for
// its body gets one at the player's spawn point.
func (m *Match) dropControllers() {
	for _, p := range m.players {
		if p.controller == nil {
			continue
		}
		m.stopController(p)
		switch {
		case p.gone:
		case p.hasBody:
			m.combat.TakeOverRespawn(p)
		case p.left.IsSet():
			if hero, ok := m.pickable(p, p.left.Get()); ok {
				m.switchHero(p, hero)
			}
		}
	}
	m.logf("the mode graph failed: the controllers stop and the hand-written spawn takes over")
}

// controllerFrames sends the controller's frames of this tick: the plain full one once the create counts as arrived, then
// the owner's frames, made from the commands with everything that changed. If they cannot be made, the controller is turned
// off with a line in the log.
func (m *Match) controllerFrames(p *Player) {
	if p.out == nil {
		return
	}
	frames, err := p.controller.Frames()
	if err != nil {
		m.warnf("%s's controller statescript failed: %v", p.name, err)
		m.controllerFailed(p, err)
		return
	}
	if len(frames) == 0 {
		return
	}
	p.out.QueueEntities(frames)
	if p.noticePending {
		p.noticePending = false
		p.noticeChunk = p.controller.Stream.Last()
	}
	if !p.controllerSent {
		p.controllerSent = true
		m.logf("%s is sent the first frame of the controller's graph, %d bits", p.name, frames[0].Chunk.Len())
	}
}

// controllerNotice writes the notice of a hero switch (the old hero, the new one and the player) into the variables of the
// controller's graph; the next frame carries it as a change. A delta sends a variable once, so there is nothing to clear
// afterwards, as there is with the full frames (notices.go).
func (m *Match) controllerNotice(p *Player) {
	if p.controller == nil {
		return
	}
	values := m.notices.Presence(noticePlayer{p})
	if values == nil {
		return
	}
	root := p.controller.Comp.Instances()[0]
	vars := root.Graph.PresenceVars()
	for bit, value := range values {
		if bit < 0 || bit >= len(vars) {
			continue
		}
		ref := expr.VarRef{Scope: expr.InstanceScope, ID: vars[bit].Var}
		switch v := value.(type) {
		case statescript.Asset:
			root.Write(ref, true, expr.Asset{GUID: uint64(v)})
		case statescript.Entity:
			root.Write(ref, true, expr.Entity{ID: uint32(v)})
		}
	}
	p.noticePending = true
}

// controllerHero is the entity variable with the hero a player plays. The team list and the hero info read it on the
// player's entity; the graph writes it as its owner's variable 0x3AC.
const controllerHero = 940

// controllerHeroChanged tells the controller of a hero whose body was made without its graph.
func (m *Match) controllerHeroChanged(p *Player) {
	if p.controller != nil {
		p.controller.Comp.Set(controllerHero, expr.Asset{GUID: p.hero.GUID})
	}
}

// refreshSelectionSkin runs 288B's appearance update when equipment changes without a new pick.
func (m *Match) refreshSelectionSkin(p *Player, hero uint64) {
	if p.controller == nil {
		return
	}
	comp := p.controller.Comp
	pick := comp.EntityVar(heroselect.PickedHero, false)
	if pick == nil || !expr.Same(pick.Value(), expr.Asset{GUID: hero}) {
		return
	}
	if inst := comp.Running(statescript.HeroSelect.Index); inst != nil {
		const previewWatch = 295 // 288B watches the picked hero and follows this plug to resolve its skin.
		if node := inst.Graph.Node(previewWatch); node != nil {
			if watch := inst.NodeState(node); watch != nil && watch.Active {
				inst.Follow(node, "m_onChangedPlug", watch)
			}
		}
	}
}

// controllerCommand runs one new command frame on the player's controller. A failure turns that controller off, with a line
// in the log.
func (m *Match) controllerCommand(p *Player, command commands.Command) {
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			m.warnf("%s's controller statescript failed: %v\n%s", p.name, failure, failure.Stack)
			m.controllerFailed(p, failure)
		}
	}()
	m.noteSkipped(p, p.controller.Run(driver.Command{Frame: int(command.Frame), Follows: int(command.Follows),
		Buttons: command.Buttons, Action: command.Action, Forward: command.Forward, Right: command.Right,
		View: &driver.View{Yaw: command.Yaw, Pitch: command.Pitch}}))
	m.noteScriptRun(p)
	m.checkLineupPick(p)
	m.confirmSnowballHero(p)
}

// The selection graph can clear the held pick as the screen opens on the same
// frame as the pick. Give the accepted pick to the initialized screen once.
func (m *Match) checkLineupPick(p *Player) {
	if !p.lineupPickPending {
		return
	}
	p.lineupPickPending = false
	if !m.lineup(p) || !p.picked.IsSet() || screenInstance(p) == 0 {
		return
	}
	held := p.controller.Comp.EntityVar(heroselect.Picked, false)
	if held != nil && expr.Truthy(held.Value()) {
		return
	}
	pick := clientPick(p, p.picked.Get())
	m.controllerMessage(p, pick, guidname.MessagePickHero, jamcodec.BytesAt(pick, "+0x80"))
}

// controllerOf is the controller that runs on a player's entity, nil for none.
func (m *Match) controllerOf(entity uint32) *driver.BodyScript {
	for _, p := range m.players {
		if !p.gone && p.entity == entity && p.controller != nil {
			return p.controller
		}
	}
	return nil
}

// controllerMessage gives the controller a game message of the client (21616: entity, parameters, message, instance). It is
// for the instance the message names; if that one does not take it, the instances are tried one after another until one
// does, as in the C++ server. A bag of parameters that cannot be read counts as an empty one.
func (m *Match) controllerMessage(p *Player, value jamcodec.Message, message uint64, parameters []byte) {
	params, err := driver.ReadBag(parameters)
	if err != nil {
		m.selectLog(p, "unreadable bag", "%s's game message %X has parameters that cannot be read: %v", p.name, message&0xFFFFFFFF, err)
		params = &runtime.Params{ByID: map[int]expr.Value{}}
	}
	defer func() {
		if r := recover(); r != nil {
			failure := recovered(r)
			m.warnf("%s's controller statescript failed on a message: %v\n%s", p.name, failure, failure.Stack)
			m.controllerFailed(p, failure)
		}
	}()
	unsetEmptyPick(message, params)
	comp := p.controller.Comp
	delivery := runtime.Delivery{Message: message, Params: params, Sender: p.entity}
	if inst := comp.Instance(int(jamcodec.UintAt(value, "+0xB0"))); inst != nil && comp.SendMessageTo(inst, delivery) > 0 {
		return
	}
	for _, inst := range comp.Instances() {
		if comp.SendMessageTo(inst, delivery) > 0 {
			return
		}
	}
}

// unsetEmptyPick gives the screen's hero-less pick (its take-back of the held pick) or the pointer leaving the hero, both an empty
// list at the pick's parameter, as the unset hero, which overwrites the one the graph kept from the last pick (0x288B n31 writes it
// to v13161). HYPOTHESIS, after LeSqueed's vm-casc-parser commit 488cc6c1 (controller.go controllerMessage); refuted by a client
// whose graph keeps the pick on such a message. A message that carries no such parameter leaves the variable as it is (the entry's
// binding writes only what the message carries, runtime/instance.go, CODE 0x1b955f0), where vm-casc-parser writes the unset hero
// for it too.
func unsetEmptyPick(message uint64, params *runtime.Params) {
	if message != guidname.MessagePickHero && message != guidname.MessageHoverHero {
		return
	}
	if list, isList := params.ByID[heroselect.PickParam].(expr.Array); isList && len(list) == 0 {
		params.ByID[heroselect.PickParam] = expr.Asset{}
	}
}

// controllerFacts is what hero select asks of the match (heroselect.Facts).
type controllerFacts struct{ m *Match }

// playerOf is the player an entity stands for, by the player's own entity or by the body; nil for none.
func (f controllerFacts) playerOf(entity uint32) *Player {
	for _, p := range f.m.players {
		if !p.gone && (p.entity == entity || p.hasBody && p.body == entity) {
			return p
		}
	}
	return nil
}

// HeroOf is the hero a player plays, the one the possession update names (component 75); none before the first pick. With no pawn
// (a round's reset dropped it: dropPawn) it is still the last body's hero: stock HeroOf (STUConfigVarGetEntityHero, 0xcdf220) reads the hero
// record at +0xd0 of the entity's component 75 and asks nothing of a pawn, and the possession leaves 75 in place until the next
// body. Answered none there, the hero select's begin (0x288B n237/n238) wrote HeroSelectHero (0x3369) := none and the next
// round's StateHero made another hero than the re-pick (TestAnEliminationRePickKeepsTheNewHeroNextRound).
//
// The controller's own entity answers a pick made while dead (pickedWhileDead), the hero it comes back as; the dead body keeps
// the hero that died. 0C90 n21 broadcasts GetEntityHero(owner) to the teammates' hero limit (0x8BE into #8429, n112 -> #10476)
// while the pawn is dead (its #478): answered the dead hero, a teammate could take the pick and both came back as it.
func (f controllerFacts) HeroOf(entity uint32) uint64 {
	p := f.playerOf(entity)
	if p == nil || !p.hasBody && !p.possessed {
		return 0
	}
	if entity == p.entity && p.picked.IsSet() && (!p.hasBody || f.m.combat.IsDead(p)) { // no body: a round's reset took the dead one (dropPawn)
		return p.picked.Get()
	}
	return p.hero.GUID
}

// Shown reports whether the entity is a player's: the match hides none of what it has.
func (f controllerFacts) Shown(entity uint32) bool { return f.playerOf(entity) != nil }

// InSpawnRoom is component 74 field 6 for the controller's graph. With no living pawn it is set, whatever the byte the player's
// client is sent (Match.inSpawnRoom): the graph's spawn request rides on it: 0xC90 pos 263 begins on "in a spawn room, not assembling, a hero
// picked". With no living pawn (pos 259) pos 256 asks the mode by 0x685, and its 0x687 brings the body. Answered with the
// byte as it is, a death outside the rooms went wrong in one of two ways: the body was back at once when the byte rose
// (seen offline in the yard, request, answer and body within 0.1 s), or never when it stayed down (two players). What makes
// the request of the real game wait until the respawn is due is not modelled
// (KNOWN-GAPS.md, the hero change).
//
// During the result sequence the answer is false, as on the client (Match.heroSelectEnded). This lets 288B n183 close
// hero select over Play of the Game. A living body of a team no
// room serves, once the players have control, is answered false too while its screen is up with no lock (Match.roomlessInPlay,
// unlockedScreen): n183 closes it.
//
// A living body of a team a room serves is answered the byte its client gets, in a served room or not (0xcf1f40 reads the one
// byte for both): out of every room 0x288B refuses its pick (n214, n31 -> n41) and n183 closes the screen. The spawn request
// (0xC90 pos 259) asks only with no living pawn, where the answer stays true.
//
// Any other living body of a team no spawn room serves is answered the byte its client gets (controllerAllowsSelect, the
// running hero select state's m_allowHeroSelect): the missions' controllers allow the select only while the owner has no pawn
// (0x0D2A, 0x0F44, 0x194E n0 -> n1 hold 0x68A; 0xC90 n9 sets #8419, n6's m_allowHeroSelect), so a pick a client sends after
// the spawn is refused by 0x288B n187 as the client's own screen refuses it. The spawn request is not touched: it asks for a
// body only with no living pawn (0xC90 pos 259), where the answer stays true.
func (f controllerFacts) InSpawnRoom(entity uint32) bool {
	p := f.playerOf(entity)
	if p == nil || f.m.heroSelectEnded() {
		return false
	}
	if f.m.roomlessInPlay(p) && unlockedScreen(p) {
		return false
	}
	if p.hasBody && !f.m.combat.IsDead(p) {
		if !f.m.hasRoom(p.team) {
			return controllerAllowsSelect(p)
		}
		return f.m.inServedRoom(p.team, p.mover.Position)
	}
	return true
}

// unlockedScreen reports whether the player's hero select screen is up (288B v2438) with no pick locked (v2114, heroselect.Picked), both the
// controller entity's variables: the screen n183 closes when the player is in no room. Only then is the controller's graph told
// so (Match.roomlessInPlay): told always, it refused every later pick of a living body (n255 asks the byte), so a hero change by
// SwitchHero mid-round made no body (TestTheScriptOfAGoneBodyIsLetGo).
func unlockedScreen(p *Player) bool {
	if p.controller == nil {
		return false
	}
	on := func(id int) bool {
		v := p.controller.Comp.EntityVar(id, false)
		return v != nil && expr.Truthy(v.Value())
	}
	return on(heroselect.OpenSelect) && !on(heroselect.Picked)
}

// CanUse reports whether a hero is open to the player: the match has it, a role queue's player has its role (as GameMessage
// asks of a
// pick), then what the "Filter categories" states on the player's list say (heroselect.Filters.Decide: CanUseHero 0xda0c70
// asks them after the role test, and one that allows returns at once), and one the mode's team lets it play (graph.HeroList.Allows
// over the team entry's m_availableHeroes, as CanUseHero asks 0xda0b10 for the entry of the entity's team). The client's other
// refusals (two lists of the entity's record, bits of the controller's component 74) are not modelled; the queue card's ruleset's list for the team
// (STUGameRulesetTeam m_availableHeroes, read at 0xd9c0e0 / 0xda1250) is tested as the mode team's is (teamRuleOf).
func (f controllerFacts) CanUse(controller uint32, hero uint64) bool {
	return f.canUse(controller, hero, true)
}

// CanPlayCopy is CanUse without the role test: what a body's graphs ask STUConfigVarIsHeroPlayable of (Echo's Duplicate 0x19EB
// n127, m_controller #2815 and m_hero #940 the copied hero) is whether the match plays the hero for the player, and a copy is
// of any role (a tank copied on a damage player's role queue). The false branch (n128) sends 0x80D with 0x32F4 in place of the
// hero (n51): the copy is made either way, the message is the HUD's. HYPOTHESIS: the client's CanUseHero (0x7f4750) asked
// from a body's graph keeps its role test; refuted by a retail Duplicate of another role's hero that takes the n128 message.
func (f controllerFacts) CanPlayCopy(controller uint32, hero uint64) bool {
	return f.canUse(controller, hero, false)
}

// canUse is CanUse, with the queued role's test or without it.
func (f controllerFacts) canUse(controller uint32, hero uint64, roles bool) bool {
	p := f.playerOf(controller)
	h, ok := f.m.deps.Heroes.Get(hero)
	if !ok && roles { // .hero gives a player an NPC; a copy's hero is none
		h, ok = f.m.pickable(p, hero)
	}
	if p == nil || !ok {
		return false
	}
	if roles && p.role != 0 && heroes.RoleNumber(h.Role) != p.role {
		return false
	}
	if f.m.storyTaken(p, h.GUID) { // a story mission's heroes are one each
		return false
	}
	if allowed, decided := p.heroFilters.Decide(h.GUID, f.RoleOf(h.GUID)); decided {
		return allowed
	}
	// a custom game's hero roster (Settings > Heroes): the lobby sends it (heroSettings), nothing applied it, so a room of one
	// hero (the Doomfist parkour's) offered every hero (live 2026-11-10). After the filter, as CanUseHero (0xDA0C70) reads the
	// game setup's roster (0xDA1250) only when component 74's list says nothing of the hero.
	if !f.m.rosterAllows(p.team, h.GUID) {
		return false
	}
	if team, ok := f.m.modeTeamOf(p); ok && !team.Heroes.Allows(h.GUID) {
		return false
	}
	if rule, ok := f.m.teamRuleOf(p); ok && !(graph.HeroList{Class: rule.HeroClass, Heroes: rule.Heroes}).Allows(h.GUID) {
		return false
	}
	return true
}

// SetHeroFilter keeps a "Filter categories" state of the player's graphs on the player's list (nodes.HeroFilterWorld): the
// client's component 74 list of the state's entity, which CanUseHero asks (heroselect.Filters).
func (f controllerFacts) SetHeroFilter(entity uint32, key *runtime.State, filter *heroselect.Filter) {
	if p := f.playerOf(entity); p != nil {
		p.heroFilters.Set(key, filter)
	}
}

// UsableHeroes are the heroes CanUse lets the player have, in the hero table's order: the client's list of playable heroes
// (STUConfigVarGetPlayableHeroes) is that table less what CanUseHero refuses.
func (f controllerFacts) UsableHeroes(controller uint32) []uint64 {
	var out []uint64
	for _, h := range f.m.deps.Heroes.All() {
		if f.CanUse(controller, h.GUID) {
			out = append(out, h.GUID)
		}
	}
	return out
}

// AppearanceOf gives 288B the theme and weapon for the picked hero.
func (f controllerFacts) AppearanceOf(entity uint32, hero uint64) (theme, weapon uint64) {
	if p := f.playerOf(entity); p != nil {
		look := p.previewOf(hero)
		return look.theme, look.weapon
	}
	return 0, 0
}

// RoleOf is the hero's role category, the 01C id its STUHero record carries at +0x58 (0x84E damage, 0x850 tank, 0x851
// support): the hero table's role (catalog.GameHero.Role) as its role number names it; 0 for a hero the table does not hold.
func (f controllerFacts) RoleOf(hero uint64) uint64 {
	h, ok := f.m.deps.Heroes.Get(hero)
	if !ok {
		return 0
	}
	role, _ := content.RoleGUID(heroes.RoleNumber(h.Role))
	return role
}

var _ heroselect.Facts = controllerFacts{}

// controllerFailed stops a player's failed controller script and has it made again at the next update (restartController), with
// what its entity's variables hold now. Where it used to stay stopped, the player was left without the hero select, the respawns
// and the notices the controller's graph runs.
func (m *Match) controllerFailed(p *Player, failure any) {
	script := p.controller
	if script == nil {
		return
	}
	if _, isPanic := failure.(*tasks.Panic); isPanic {
		recent := p.controllerFaults[:0]
		for _, tick := range p.controllerFaults {
			if m.tick-tick < restartWindow {
				recent = append(recent, tick)
			}
		}
		p.controllerFaults = recent
		if len(recent) < controllerContained {
			// the step that faulted ended there; the graph goes on in the states it is in, with what it holds (a remade one
			// starts from its entry and does not come back to the states a living body's hero select needs, s104)
			p.controllerFaults = append(p.controllerFaults, m.tick)
			m.noteCrash("controller", p, script.Comp, failure, "contained: the controller goes on with its state")
			return
		}
		p.controllerFaults = nil
	}
	kept := map[int]expr.Value{}
	func() {
		defer func() { _ = recover() }() // a component the panic left half-written: what was read so far is kept
		for _, v := range script.Comp.EntityVars() {
			if value := v.Value(); value != nil {
				kept[v.ID] = value
			}
		}
	}()
	last := script.Stream.Last()
	m.stopController(p)
	p.controllerDown, p.controllerKept, p.controllerLast = true, kept, max(p.controllerLast, last)
	p.controllerWas = script.Comp
	m.noteCrash("controller", p, script.Comp, failure, "controller stopped; made again with its variables")
}

// controllerContained is how many panics of a controller in restartWindow ticks are contained with the controller going on
// (controllerFailed); the next one remakes it. A server's bound, not a rule of the game.
const controllerContained = 2

// restartController makes the controller of a player whose controller failed again: the same graph from its start, its entity's
// variables written back, its frames numbered past the old script's (driver.BodyScript.ContinueAfter), so the client takes the
// new full frame in place of what the old one left. A controller that fails at every start is made again at most
// restartsPerWindow times in restartWindow ticks, then again once the window has passed (the hand-written frame stands meanwhile).
func (m *Match) restartController(p *Player) {
	if !p.controllerDown {
		return
	}
	if p.gone || p.controller != nil {
		p.controllerDown, p.controllerKept, p.controllerWas = false, nil, nil
		return
	}
	recent := p.controllerRetry[:0]
	for _, tick := range p.controllerRetry {
		if m.tick-tick < restartWindow {
			recent = append(recent, tick)
		}
	}
	p.controllerRetry = recent
	if len(recent) >= restartsPerWindow {
		return // the back-off: again when the oldest restart leaves the window
	}
	p.controllerRetry = append(p.controllerRetry, m.tick)
	resume := &controllerResume{kept: p.controllerKept, was: p.controllerWas}
	p.controllerDown, p.controllerKept, p.controllerWas = false, nil, nil
	p.controllerResume = resume
	m.startController(p)
	p.controllerResume = nil
	if p.controller == nil {
		m.warnf("%s's controller statescript could not be made again: the hand-written frame stays", p.name)
		return
	}
	p.controller.ContinueAfter(p.controllerLast)
	m.logf("%s's controller statescript was made again after a failure (%d variables kept, %d states resumed)", p.name, len(resume.kept), resume.states)
}

// controllerResume is what a remade controller starts from (restartController): the failed one's entity variables and component.
type controllerResume struct {
	kept   map[int]expr.Value
	was    *runtime.Component
	states int // the states it began again
}

// restore is the new controller's start (driver.Config.Restore): its entity's variables written back, then the failed one's
// states resumed (runtime.Component.Resume) before the new one's first frame, in place of its graphs' entries. The new full
// frame carries those states to the client, which runs the same graph and so is in them again; where the remade controller
// used to start at 0xC90's entry, its next pick made no body (s104/s106).
func (r *controllerResume) restore(c *runtime.Component) {
	for id, value := range r.kept {
		c.Set(id, value)
	}
	if r.was != nil {
		r.states = c.Resume(r.was)
	}
}
