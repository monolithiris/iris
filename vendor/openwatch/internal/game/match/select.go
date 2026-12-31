// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/catalog"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroes"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// sendController sends a full frame of the controller's statescript, with hero select open or closed. The skin selector
// shows in the PvP modes while the heroes are assembled, and on the Range whenever the screen is open. Of a controller that
// its graph runs (controllergraph.go) the frames come every tick from there: what is left to do here is the notice of a
// hero switch, and p.selectOpen is not written (fromGraph), as the graph's variable 0x986 is the screen.
func (m *Match) sendController(p *Player) {
	if p.out == nil {
		return
	}
	if p.spectator() {
		// no controller frame: both team controllers (0C90 n215, 13C1 n114) start 20E4, whose n24 (LocalPlayer == Owner) shows
		// the own hero HUD, a disabled ultimate icon for a spectator in game (2026-11-22); retail shows only the watched
		// player's HUD (user). INFERRED that retail's spectator runs no controller graph.
		return
	}
	if p.controller != nil || p.controllerSent {
		m.controllerNotice(p)
		return
	}
	cmfd := p.script.NextCMFD(m.newestFrame(p))
	practice := m.controller.IsPractice()
	lineup := m.lineup(p)
	selectOpen := p.selectOpen && (!lineup || !m.earlier() || m.lineupAcceptsPicks())
	prearmed := m.prearmedLineupCamera(p)
	if prearmed && !m.lineupAcceptsPicks() {
		selectOpen = false
	}
	skins := selectOpen && (practice || m.selectAssembling())
	presence := m.notices.Presence(noticePlayer{p}) // the last hero switch for the chat line
	p.controllerHero = m.controllerHeroOf(p)
	var hero uint64
	if p.controllerHero.IsSet() {
		hero = p.controllerHero.Get()
	}
	var extra []statescript.Variable
	if m.waves != nil {
		extra = append(extra, statescript.Variable{ID: heroselect.SelectShown, Value: statescript.Bool(selectOpen)})
		// the line-up: #2114 (F44 n28's #2114e) is whether the pick is in, and #13161 the pick (as 288B sets both); with a body,
		// whether the screen waits for another pick
		if lineup {
			extra = append(extra, statescript.Variable{ID: heroselect.Picked, Value: statescript.Bool(p.picked.IsSet())})
			if p.picked.IsSet() {
				extra = append(extra, statescript.Variable{ID: heroselect.PickedHero, Value: statescript.Asset(p.picked.Get())})
			}
		} else {
			extra = append(extra, statescript.Variable{ID: heroselect.Picked, Value: statescript.Bool(!p.choosing)})
		}
		p.missionSig = controllerSig(p)
	}
	skip := m.skipPanel(p)
	frame, err := heroselect.ControllerFrame(m.controller, heroselect.FrameOptions{
		CMFD: cmfd, SelectOpen: selectOpen, Skins: skins, HideAssemble: practice, Presence: presence, Hero: hero, Extra: extra,
		NoPawn: m.waves != nil && !p.hasBody, Picked: p.picked.IsSet(), Pick: p.picked.Get(), Outro: m.lineupPushIn(p), LineupPrearm: prearmed, Skip: skip,
	})
	if err != nil {
		m.warnf("%s's controller frame failed: %v", p.name, err)
		return
	}
	update := p.script.FullFrame(frame)
	if skip != nil {
		listener := p.movieSkipListener(m.waves.skip.movie)
		if listener.chunk == 0 {
			listener.chunk = update.ChunkLast
		}
	}
	if selectOpen || !lineup {
		p.movieSkip.cameraChunk = 0
	} else if prearmed && p.movieSkip.cameraChunk == 0 {
		p.movieSkip.cameraChunk = update.ChunkLast
	}
	p.out.QueueEntities([]*world.EntityUpdate{update})
	state := "closed"
	if selectOpen {
		state = "open"
	}
	m.logf("%s's controller sent (hero select %s)", p.name, state)
}

// The messages of the hero select's "assembling" gate besides 0x692 (0x288B n296, n66).
const (
	messageSelectEnds = 0x0240000000000DEA // n296: sent by 0x0C90 n229 (client-only) and 0x197B n273
	messageMovieHolds = 0x02400000000006AF // n66: held by the movie graph 0x13A6 n12 (server-only) for its whole life
)

// selectAssembling is the hero select's "assembling" variable #25377 for a hand frame, as 0x288B's own nodes set it: n63
// (entry) -> n64 (state on 0x692, its receiving subgraph) -> n296 (idle while no 0xDEA) -> n66 (idle while no 0x6AF) -> n65
// (idle while no 0x2DF) -> n68, Stack #25377 = true (DATA, graph 0x288B). The mode's run holds 0x692 (0x100B n33 among its 12
// senders) and 0x6AF (0x13A6 n12) as world signals, so on a mission the variable is down through the opening movie and comes up
// once its graph ends or is skipped; the client's 0x288B n72 (client-only, on #25377) then sends 0x22B, the "hero select is
// open" the music and voice graphs wait for (0x0F43 n54, 0x0E6B n3 and n40). 0x2DF is the round results' one-off message to the
// player's entity (0x0C35 n43), which no mission sends; a hand frame keeps no record of it and leaves n65 idle. A match whose
// mode does not run from its graph has no signals to read: the hand-written assemble phase stands for 0x692 there.
func (m *Match) selectAssembling() bool {
	if !m.modeRuns() {
		return m.assembling()
	}
	r := m.modePlay.mode
	return r.Raised(guidname.MessageAssembling) && !r.Raised(messageSelectEnds) && !r.Raised(messageMovieHolds)
}

// controllerHeroOf is the hero the player's controller frame names: the one played, or the pick of a mission's line-up (0xF44 n29
// sets #940 to it, DATA).
func (m *Match) controllerHeroOf(p *Player) optional[uint64] {
	var hero optional[uint64]
	if p.hasBody {
		hero.Set(p.hero.GUID)
	} else if p.picked.IsSet() && m.lineup(p) {
		hero.Set(p.picked.Get())
	}
	return hero
}

// controllerSig names what a mission's controller frame shows besides the hero (the push-in, the skip panel): a new frame when it changes.
func controllerSig(p *Player) string {
	sig := ""
	if p.m.prearmedLineupCamera(p) {
		sig += "camera,"
	}
	if p.m.earlier() && p.m.lineup(p) && p.m.lineupAcceptsPicks() {
		sig += "lineup,"
	}
	if p.m.selectAssembling() {
		sig += "assembling,"
	}
	if p.m.lineupPushIn(p) {
		sig = "outro,"
	}
	if s := p.m.skipPanel(p); s != nil {
		sig += fmt.Sprintf("skip %p %t %t %t %v,", p.m.waves.skip.movie, s.Voted, s.Holding, s.Pressed, s.Votes)
	}
	return sig
}

// changeHero is a pick that names no hero: 288B's Change Hero (UI event 65D3, pos 167 -> 39 sends 1361 with a hero of none). In a
// mission's line-up the pick goes, and the hero is free for the team again.
func (m *Match) changeHero(p *Player) {
	m.selectLog(p, "change hero", "%s chose to change hero", p.name)
	p.choosing = true
	if m.lineup(p) {
		p.picked.Clear()
		p.lineupPickPending = false
		m.sendControllers()
		return
	}
	m.sendController(p)
}

// sendCountdown sends the seconds left, as the game mode entity's v1303. The client shows them rounded up.
func (m *Match) sendCountdown(p *Player, now float64) {
	p.nextCountdown = now + countdownEvery
	// The graph's own frames do the counting down for this client.
	if !p.handWrittenMode() {
		return
	}
	var seconds float64
	switch m.phase {
	case combat.PhaseAssemble:
		seconds = max(0, m.assembleEnds.Get()-now)
	case combat.PhaseSetup:
		seconds = max(0, m.setupEnds.Get()-now)
	}
	phaseState := combat.PhaseState(m.maps.ModeGUID, m.phase)
	frame, err := combat.ModeFrame(m.deps.Encoder, m.deps.Graphs, m.maps.ModeGUID, map[int]float64{countdownVar: seconds}, p.ModeCMFD(), phaseState) // with the mode's UI graph
	if err != nil {
		m.warnf("the countdown frame failed: %v", err)
		return
	}
	p.out.QueueEntities([]*world.EntityUpdate{p.modeScript.FullFrame(frame)})
}

// endAssemble ends the assembly. When the mode's graph runs, the setup, the timers and the announcer are the graph's: the
// match counts as playing, and the gates are opened for the bodies the graph does not reach. Without it the hand-written
// setup comes next (Settings.SetupSeconds, or setupSeconds) and then the play (endSetup); the screen is closed for the
// players who have a hero, and the skin selector goes.
func (m *Match) endAssemble(now float64) {
	m.assembled = true
	if m.modeFromGraph() {
		m.phase = combat.PhasePlaying
		m.logf("heroes assembled")
	} else {
		seconds := m.deps.Settings.SetupSeconds
		if seconds == 0 {
			seconds = setupSeconds
		}
		m.phase = combat.PhaseSetup
		m.setupEnds.Set(now + seconds)
		m.logf("heroes assembled: setup begins, %.0f s", seconds)
	}
	m.holdGates()
	for _, p := range m.players {
		if p.out == nil || p.stepsDone < 4 {
			continue
		}
		if p.hasBody && !m.fromGraph(p) {
			p.selectOpen = false
		}
		m.sendController(p)
		m.sendCountdown(p, now)
	}
}

// endSetup ends the hand-written setup countdown, which only a match without a mode graph has: the match begins, the gates
// open, and the clients' UI graph of the mode goes to its playing state.
func (m *Match) endSetup(now float64) {
	m.phase = combat.PhasePlaying
	m.holdGates()
	m.logf("match begins, attack commencing")
	m.beginMatchStats()
	phaseState := combat.PhaseState(m.maps.ModeGUID, combat.PhasePlaying)
	for _, p := range m.players {
		if p.out == nil || p.stepsDone < 4 || !p.handWrittenMode() {
			continue
		}
		frame, err := combat.ModeFrame(m.deps.Encoder, m.deps.Graphs, m.maps.ModeGUID, nil, p.ModeCMFD(), phaseState)
		if err == nil {
			p.out.QueueEntities([]*world.EntityUpdate{p.modeScript.FullFrame(frame)})
		}
	}
}

// setupReminders are Athena's calls of the last five seconds of the setup, each due when no more than left seconds remain.
var setupReminders = [...]struct {
	left     float64
	stimulus uint64
}{{5, 0x57}, {4, 0x58}, {3, 0x59}, {2, 0x5B}, {1, 0x5C}}

// stepSetupReminders has the announcer count down the end of the hand-written setup, each call once. Under modeFromGraph
// the announcer 0x3F2 hears the mode's own broadcasts.
func (m *Match) stepSetupReminders() {
	if m.modeFromGraph() || !m.settingUp() || !m.setupEnds.IsSet() {
		return
	}
	left := m.setupEnds.Get() - m.now
	for i, r := range setupReminders {
		if bit := uint32(1) << i; left <= r.left && left > r.left-1 && m.setupReminded&bit == 0 {
			m.setupReminded |= bit
			m.announcerSpeak(r.stimulus)
		}
	}
}

// announcerSpeak speaks a line of the announcer, unless it was spoken less than two seconds ago.
func (m *Match) announcerSpeak(stimulus uint64) {
	if at := m.announcer[stimulus&0xFFFF]; at > 0 && m.now-at < 2 {
		return
	}
	m.speak(nodes.Speech{Speaker: GameModeEntity, Stimulus: stimulus})
}

// boardKey is all a board is made from (Match.board) but the fire, which sends none, and the time of the hero played now.
type boardKey struct {
	mode, hero uint64
	fire       *onfire.Tracker
	own        *stats.Record // the hero's page
	ownWrites  uint64
	sent       *any // the board last sent, which the one built is compared with
	index      int
	team       [12]struct {
		record *stats.Record
		writes uint64
	}
}

// boardKeyOf is the player's boardKey, false when the board is made from more than it holds.
func (m *Match) boardKeyOf(p *Player) (boardKey, bool) {
	if m.waves != nil || len(p.statsSent) == 0 || p.stats == nil {
		return boardKey{}, false
	}
	key := boardKey{mode: m.maps.ModeGUID, fire: p.fire, sent: &p.statsSent[0], index: -1}
	if p.hasBody {
		key.hero = p.hero.GUID
	}
	key.own = p.stats.OfHero(key.hero)
	key.ownWrites = key.own.Writes()
	n := 0
	for _, o := range m.players {
		if m.onBoardOf(p, o) {
			if n == len(key.team) {
				return boardKey{}, false
			}
			if o == p {
				key.index = n
			}
			key.team[n].record, key.team[n].writes = o.stats, o.stats.Writes()
			n++
		}
	}
	return key, key.index >= 0
}

// sendBoard sends the board numbers again when they changed, at most every statsEvery seconds. The fire is sendFire's: a
// change of it alone does not send the board. A board carries the numbers as they are when it is built, so one sent
// again after a loss is not stale.
func (m *Match) sendBoard(p *Player, now float64) {
	if now < p.nextStats {
		return
	}
	key, keyed := m.boardKeyOf(p)
	if keyed && p.boardKept && key == p.boardKey {
		return // the board that equalled the one sent, or that one itself
	}
	values, timed := m.boardTimed(p)
	p.boardKey, p.boardKept = key, keyed && !timed
	if equalBoards(values, p.statsSent) {
		return
	}
	p.statsSent = values
	p.nextStats = now + statsEvery
	if p.fire != nil {
		p.fireSent, p.fireOnSent = p.fire.Score(), p.fire.OnFire()
	}
	p.queueHUDUpdate(p.entity, func() world.Component {
		return world.Component{Index: onfire.GMPStats, Values: m.board(p)}
	}, func() world.Component {
		return world.Component{Index: onfire.GMPStats, Values: values}
	})
}

// sendFire sends the player's own fire meter, its score and flag, between the board's turns: at once when they catch fire,
// go out or earn fireStep or more, and every fireEvery seconds while the score falls or creeps up, so the meter moves
// smoothly. An update carries the fire as it is when it is built, so one sent again after a loss is not stale.
func (m *Match) sendFire(p *Player, now float64) {
	if p.fire == nil {
		return
	}
	score, on := p.fire.Score(), p.fire.OnFire()
	if score == p.fireSent && on == p.fireOnSent {
		return
	}
	if on == p.fireOnSent && score < p.fireSent+fireStep && now < p.nextFire {
		return
	}
	p.fireSent, p.fireOnSent, p.nextFire = score, on, now+fireEvery
	p.queueHUDUpdate(p.entity, func() world.Component {
		currentScore, currentOn := score, on
		if p.fire != nil {
			currentScore, currentOn = p.fire.Score(), p.fire.OnFire()
		}
		return onfire.Stats(&currentScore, nil, &currentOn)
	}, func() world.Component {
		return onfire.Stats(&score, nil, &on)
	})
}

// equalBoards reports whether two boards hold the same numbers, the fire left out (sendFire keeps it).
func equalBoards(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if i != onfire.Score && i != onfire.OnFire && a[i] != b[i] {
			return false
		}
	}
	return true
}

// skinFor is the skin the player has equipped for a hero, from the lobby.
func (p *Player) skinFor(hero uint64) gamehost.Skin {
	if rule, ok := p.m.teamRuleOf(p); ok {
		if theme := rule.Skins[hero]; theme != 0 {
			return gamehost.Skin{Theme: int(theme)}
		}
	}
	if p.m.waves != nil {
		if theme, forced := p.m.waves.host.Skin(p.m.waves.mission, hero); forced {
			return gamehost.Skin{Theme: int(theme)} // the mission's ruleset dresses the hero whatever the player owns
		}
	}
	return p.skins[hero]
}

func (p *Player) previewOf(hero uint64) heroAppearance {
	h, _ := p.m.deps.Heroes.Get(hero)
	return p.appearanceOf(h, p.skinFor(hero))
}

func (p *Player) appearanceOf(hero catalog.GameHero, skin gamehost.Skin) heroAppearance {
	theme := uint64(skin.Theme)
	if theme == 0 {
		theme = hero.DefaultTheme
	}
	return heroAppearance{hero: hero.GUID, theme: theme, weapon: p.m.deps.Graphs.SkinWeapon(theme, skin.Golden)}
}

// The bound of a player's hero select messages, the wheel's (comms.go): the client sends one for each pick and each open
// or close of the screen, as its hero select graph's controls go (0x288B n30, n27, no wait between them), so the bound
// sits far above a hand's rate and only a peer that floods meets it.
const selectBurst, selectWindow = 20, 1.0

// hoverBurst is the bound of the screen's pointer messages (the hero the pointer is on, its flag, the close request), which a
// hand sends more of than picks: one for each hero the pointer crosses. After commit 488cc6c1
// (select.go hoverBurst).
const hoverBurst = 60

// gameMessageBurst / gameMessageRefill bound generic or unhandled 21616 game messages per player.
const (
	gameMessageBurst  = 60
	gameMessageRefill = 30.0
)

// selectLog logs a line of a player's game messages the first time and then at each power of two of its kind.
func (m *Match) selectLog(p *Player, kind, format string, args ...any) {
	if n := m.selects.lines.Hit(p.name + " " + kind); n > 0 {
		m.logf("%s (%s, %d so far)", fmt.Sprintf(format, args...), kind, n)
	}
}

// messageIDs is how many ids of a player's game messages have a count of their own, so that the first message of each is
// logged; the ids after them share their kind's, so that a peer that sends every id cannot fill the log.
const messageIDs = 16

// messageKind is what the line of a player's game message of the id is counted by: its kind and id for the first
// messageIDs ids the player sent, its kind alone after them.
func (p *Player) messageKind(kind string, id uint64) string {
	if !p.messageIDs[id] && len(p.messageIDs) < messageIDs {
		if p.messageIDs == nil {
			p.messageIDs = map[uint64]bool{}
		}
		p.messageIDs[id] = true
	}
	if !p.messageIDs[id] {
		return kind
	}
	return fmt.Sprintf("%s %X", kind, id&0xFFFFFFFF)
}

// GameMessage implements server.Match: 21616, a game message a statescript action sends to the server, such as a hero
// pick. The hero select's messages past the player's bound (selectBurst) are dropped, and so is a message no stock client sends
// (refusedReason: one addressed to an entity not the sender's, one no graph on its entity takes from a client, an oversize bag).
func (m *Match) GameMessage(sp server.Player, value jamcodec.Message, now float64) {
	p := m.playerOf(sp)
	if p == nil {
		return
	}
	message := jamcodec.UintAt(value, "+0xA8")
	parameters := jamcodec.BytesAt(value, "+0x80")
	kind := "game messages"
	switch message {
	case guidname.MessagePickHero, guidname.MessageOpenOrClose:
		kind = "hero select messages"
		if !m.selects.take(p.entity, now, selectBurst, selectWindow) {
			m.selectLog(p, "hero select over the bound", "%s's game message %X: more than %d hero select messages in %g s, dropped",
				p.name, message&0xFFFFFFFF, selectBurst, selectWindow)
			return
		}
	case guidname.MessageHoverHero, guidname.MessageHoverFlag, guidname.MessageAskClose:
		kind = "hero select pointer messages"
		if !m.hovers.take(p.entity, now, hoverBurst, selectWindow) {
			m.selectLog(p, "hero select pointer over the bound", "%s's game message %X: more than %d pointer messages in %g s, dropped",
				p.name, message&0xFFFFFFFF, hoverBurst, selectWindow)
			return
		}
	case guidname.MessageUsage:
		kind = "usage notices"
		if !p.refused.gameMsgRate.allow(now, gameMessageBurst, gameMessageRefill) {
			m.selectLog(p, "game message over the bound", "%s's game message %X: rate limit exceeded, dropped",
				p.name, message&0xFFFFFFFF)
			return
		}
	default:
		if !p.refused.gameMsgRate.allow(now, gameMessageBurst, gameMessageRefill) {
			m.selectLog(p, "game message over the bound", "%s's game message %X: rate limit exceeded, dropped",
				p.name, message&0xFFFFFFFF)
			return
		}
	}
	m.recordMessage(p, recordedGame, value)
	target := uint32(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"))
	if why := m.refusedReason(p, target, message, parameters); why != "" {
		m.refuse(p, now, target, message, why)
		return
	}
	if (message == guidname.MessagePickHero || message == guidname.MessageOpenOrClose) && m.earlier() && m.lineup(p) && !m.lineupAcceptsPicks() {
		return // keep the loading screen and movie from submitting a default lineup pick
	}
	if message == guidname.MessagePickHero && m.holdPick(p, value, target, parameters) {
		return
	}
	m.takeMessage(p, value, target, message, parameters, kind)
}

// takeMessage gives a client's game message that passed GameMessage's tests to the graphs and the match.
func (m *Match) takeMessage(p *Player, value jamcodec.Message, target uint32, message uint64, parameters []byte, kind string) {
	m.selectLog(p, p.messageKind(kind, message), "%s sent game message %X (instance %v, %d bytes of parameters)", p.name,
		message&0xFFFFFFFF, value["+0xB0"], len(parameters))
	if m.sectionClientMessage(p, value, message, parameters) {
		return
	}
	if p.controller != nil && (target == p.entity ||
		message == guidname.MessagePickHero || message == guidname.MessageOpenOrClose) {
		m.controllerMessage(p, value, message, parameters)
	}
	if m.refusedOutsideRoom(p, message, parameters) {
		return
	}
	switch message {
	case guidname.MessagePickHero:
		guid := m.pickedHero(p, parameters)
		hero, ok := m.pickable(p, guid)
		if (guid == 0 || !ok) && m.waves != nil {
			m.changeHero(p) // seen in game: dropped
			return
		}
		if guid == 0 {
			// an empty pick is the hero select's un-pick: 288B n39 sends 1361 with a hero-less STUConfigVarHero on the screen's
			// command 0x0D800000000065D3 while a hero is picked (global #2114), and the controller's graph, which had the
			// message above, clears #2114 (n31, n41 false, n42). Live 2026-11-28: trende 5 times, some 140 ms after a pick.
			m.selectLog(p, "empty pick", "%s sent a pick with no hero the server knows", p.name)
			return
		}
		if !ok {
			m.warnf("no hero found in the pick")
			return
		}
		if p.role != 0 && heroes.RoleNumber(hero.Role) != p.role {
			m.warnf("%s picked %s, not of the queued role", p.name, hero.Name)
			return
		}
		if m.waves != nil && (!m.heroAllowed(p.team, hero.GUID) || m.storyTaken(p, hero.GUID)) {
			m.selectLog(p, "refused pick", "%s picked %s, which the mission does not give him", p.name, hero.Name)
			return
		}
		// the hand-written controller's part of IsHeroPlayable (a controller run from its graph refuses at 288B n36 and sends
		// 1399, n200): a hero the custom game's roster leaves out. The hand frame carries no RM item, so the answer is a new
		// frame (INFERRED to lift the screen's lock, #17598, which 288B n208 set on the client).
		if !m.fromGraph(p) && !m.controllerPending(p) && !m.rosterAllows(p.team, hero.GUID) {
			m.selectLog(p, "refused pick", "%s picked %s, which the room's hero roster leaves out", p.name, hero.Name)
			m.sendController(p)
			return
		}
		p.choosing = false
		if m.lineup(p) {
			p.picked.Set(hero.GUID) // the body comes when the mission plays (spawnLineup)
			p.lineupPickPending = p.controller != nil
			m.selectLog(p, "line-up picks", "%s picked %s in the line-up", p.name, hero.Name)
			m.sendControllers()
			return
		}
		skin := p.skinFor(hero.GUID)
		// a graph's controller refused the pick above (288B n36, 1399: CanUse, the team's hero limit), which a dead player's pick,
		// kept here for the respawn, must follow too: taken, two teammates came back as one hero
		if m.fromGraph(p) && p.hasBody && m.combat.IsDead(p) && hero.GUID != p.hero.GUID && !(controllerFacts{m}).CanUse(p.entity, hero.GUID) {
			m.selectLog(p, "refused pick", "%s picked %s while dead, which the controller's graph refuses", p.name, hero.Name)
			m.sendController(p)
			return
		}
		if m.pickedWhileDead(p, hero) {
			m.selectLog(p, "picks while dead", "%s picked %s while dead: the hero comes with the respawn", p.name, hero.Name)
		} else if m.controllerPending(p) {
			m.selectLog(p, "pick held for the graph", "%s picked %s before its controller's graph runs: the graph is given the pick when it starts", p.name, hero.Name)
			p.left.Set(hero.GUID)
			return
		} else if m.fromGraph(p) {
			m.selectLog(p, "pick left to the graph", "%s picked %s: the graph stores the pick and its StateHero makes the body", p.name, hero.Name)
			if !p.hasBody {
				p.left.Set(hero.GUID)
				p.picked.Clear() // one made while dead, before a round's reset took the body: this one is newer
			}
		} else if hero.GUID != p.hero.GUID || skin != p.skin || !p.hasBody {
			m.switchHero(p, hero)
		}
		if m.assembling() {
			return // the screen stays open until the heroes are assembled, as in retail
		}
		if !m.fromGraph(p) {
			p.selectOpen = false
		}
		m.sendController(p)
	case guidname.MessageOpenOrClose:
		if !m.fromGraph(p) {
			open, found := heroselect.WantedOpen(parameters)
			if !found {
				p.selectOpen = !p.selectOpen
			} else {
				p.selectOpen = open
			}
			if !p.hasBody {
				p.selectOpen = true // no hero yet: nothing to go back to
			}
		}
		m.sendController(p)
	case guidname.MessageUsage:
		m.usageNotice(p, parameters)
	default:
		if m.objectClientMessage(p, value, message, parameters) {
			return
		}
		if p.hasBody && target == p.body && p.bodyScript != nil && !p.bodyScript.Retired() {
			m.scriptClientMessage(p.bodyScript.Comp, p.body, value, message, parameters)
		} else if d := p.driven(); d != nil && target == d.pet.ID && d.script != nil && !d.script.Retired() {
			m.scriptClientMessage(d.script.Comp, d.pet.ID, value, message, parameters)
		}
		if p.cameraScript != nil && target == p.camera {
			m.scriptClientMessage(p.cameraScript.Comp, p.camera, value, message, parameters) // a spectator's camera (camerascript.go)
		}
	}
}

// pickedHero is the hero the bag of a pick names, 0 for none the player may pick.
func (m *Match) pickedHero(p *Player, parameters []byte) uint64 {
	return heroselect.PickedHeroIn(parameters, heroselect.HeroesFunc(func(guid uint64) bool { _, ok := m.pickable(p, guid); return ok }))
}

// The team's hero limit counts a pick in a teammate's list only after both players' scripts ran: the picker's 0C90 n21 watches the hero
// and broadcasts it (n167, n168), the teammates' n112 makes the list and n6 filters by it. A script runs once for each command of its
// player, so the wait counts commands: a player whose commands come late has a script that stands still.
const (
	// pickSettle is how many runs of the picker's script broadcast his pick. MEASURED
	// (TestTwoTeammatesWhoPickAHeroTogetherDoNotBothGetIt): one is enough, and one is spare.
	pickSettle = 2
	// pickWait is how many updates a pick is held at most: a player whose connection is gone sends no commands.
	pickWait = 62
)

// heroPick is the last pick of a hero, and heldPick a pick that waits for it to settle.
type (
	heroPick struct {
		by   *Player
		told int // the match's count of script runs (Match.scriptRuns) when by's script had run pickSettle times; 0: not yet
	}
	heldPick struct {
		p          *Player
		value      jamcodec.Message
		target     uint32
		parameters []byte
		hero       uint64
		waited     int // updates; the match's ticks jump at the end of a pause
	}
)

// noteScriptRun counts a run of the player's controller script for the picks that wait for it.
func (m *Match) noteScriptRun(p *Player) {
	m.scriptRuns++
	p.scriptRun = m.scriptRuns
	if p.pickUntold == 0 {
		return
	}
	if p.pickUntold--; p.pickUntold > 0 {
		return
	}
	for hero, pick := range m.heroPicks {
		if pick.by == p && pick.told == 0 {
			m.heroPicks[hero] = heroPick{p, m.scriptRuns}
		}
	}
}

// notePick makes a pick the last one of its hero.
func (m *Match) notePick(p *Player, hero uint64) {
	m.heroPicks[hero] = heroPick{by: p}
	p.pickUntold = pickSettle
}

// pickCounts reports whether p's script has the last pick of the hero in its list, or need not wait for it.
func (m *Match) pickCounts(p *Player, hero uint64) bool {
	last, picked := m.heroPicks[hero]
	if !picked || last.by == p || last.by.gone || last.by.controller == nil || p.controller == nil {
		return true
	}
	return last.told != 0 && p.scriptRun > last.told
}

// holdPick keeps a pick of a hero whose last pick, another player's, is not in this player's list yet, for stepHeldPicks, and reports
// whether it did. Taken at once it is tested against the old list, and both players got the hero. A player's newer pick takes the
// place of the one held.
func (m *Match) holdPick(p *Player, value jamcodec.Message, target uint32, parameters []byte) bool {
	m.heldPicks = slices.DeleteFunc(m.heldPicks, func(h heldPick) bool { return h.p == p })
	hero := m.pickedHero(p, parameters)
	if hero == 0 {
		return false
	}
	if !m.pickCounts(p, hero) {
		m.heldPicks = append(m.heldPicks, heldPick{p: p, value: value, target: target, parameters: parameters, hero: hero})
		return true
	}
	m.notePick(p, hero)
	return false
}

// stepHeldPicks takes the held picks whose hero's last pick has settled, the first come first: one taken holds the next of its hero.
func (m *Match) stepHeldPicks() {
	held := m.heldPicks
	m.heldPicks = nil
	for _, h := range held {
		h.waited++
		switch {
		case h.p.gone:
		case h.waited < pickWait && !m.pickCounts(h.p, h.hero):
			m.heldPicks = append(m.heldPicks, h)
		default:
			m.notePick(h.p, h.hero)
			m.takeMessage(h.p, h.value, h.target, guidname.MessagePickHero, h.parameters, "hero select messages")
		}
	}
}

// sectionClientMessage gives a client's game message addressed to its own entity or body (21616 +0x78) to the per-target section
// child there that takes it: a section child (runtime.CreateSection: the child a per-target state, STUStatescriptStateForEachTarget, made on that
// entity) whose graph whitelists the message (m_validClientToServerGameMessages) and whose section has an entry for it (runtime.takesEntry), the one the
// message names (+0xB0) first. The id is the client's own child's: REWatch numbers its children itself (vm.rs spawn_section), so
// a named id the server's children do not take goes to the child of the section whose entry takes the message. The Practice Range
// computer's gallery runs in its section-126 child on the player's entity (0x265F n25 over every player) and sends 0x1213 from it;
// n28 takes it there and relays 0x1214 to the player's body (STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner}, component 44), whose section-12 child (n2,
// the players at the computer) remakes the partner. The bag is read as the controller's (driver.ReadBag). 0x265F is the only graph of
// the data with such children (TestOnlyTheComputersSectionsTakeClientMessages).
func (m *Match) sectionClientMessage(p *Player, value jamcodec.Message, message uint64, parameters []byte) bool {
	target := uint32(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"))
	if target != p.entity && (!p.hasBody || target != p.body) {
		return false
	}
	comps := []*runtime.Component{objectHost{m}.LaunchOn(nil, target)}
	if p.hasBody && target == p.body && p.bodyScript != nil && !p.bodyScript.Retired() && comps[0] != p.bodyScript.Comp {
		comps = append(comps, p.bodyScript.Comp)
	}
	takes := func(inst *runtime.Instance) bool {
		return inst != nil && inst.Section != 0 && inst.Graph != nil && inst.Graph.TakesClientMessage(message)
	}
	var params *runtime.Params
	deliver := func(comp *runtime.Component, inst *runtime.Instance) bool {
		if params == nil {
			read, err := driver.ReadBag(parameters)
			if err != nil {
				m.selectLog(p, "unreadable bag", "%s's game message %X to section %d of graph %04X has a parameter bag the server cannot read: %v",
					p.name, message&0xFFFFFFFF, inst.Section, inst.Graph.Index, err)
				read = &runtime.Params{ByID: map[int]expr.Value{}}
			}
			params = read
		}
		return comp.SendMessageTo(inst, runtime.Delivery{Message: message, Params: params, Sender: p.entity}) > 0
	}
	id := int(jamcodec.UintAt(value, "+0xB0"))
	for _, comp := range comps {
		if comp != nil && id != 0 {
			if inst := comp.Instance(id); takes(inst) && deliver(comp, inst) {
				return true
			}
		}
	}
	for _, comp := range comps {
		if comp == nil {
			continue
		}
		for _, inst := range comp.Instances() {
			if takes(inst) && deliver(comp, inst) {
				return true
			}
		}
	}
	return false
}

// scriptClientMessage gives a client's game message to the script of the player's own entity it is addressed to (its body, a
// spectator's camera), from that entity, with the bag's parameters (driver.ReadBag, as the controller's and the objects' messages
// are read): to the instance the message names (21616 +0xB0) when the script runs it and that instance takes it, else to the
// component's instances. An instance a map object's per-target state made on the player
// (the Practice Range computer's gallery, 0x265F n2) reads the hero and the confirm from these parameters (n22's filter
// param(0x8E6)); the bag was dropped before (nil parameters), so such an entry's filter never passed.
func (m *Match) scriptClientMessage(comp *runtime.Component, sender uint32, value jamcodec.Message, message uint64, parameters []byte) {
	params, err := driver.ReadBag(parameters)
	if err != nil {
		params = nil // a bag the server cannot read: the message alone, as before
	}
	if id := int(jamcodec.UintAt(value, "+0xB0")); id != 0 && params != nil {
		if inst := comp.Instance(id); inst != nil && comp.SendMessageTo(inst, runtime.Delivery{Message: message, Params: params, Sender: sender}) > 0 {
			return
		}
	}
	comp.SendMessage(message, params, sender)
}

// objectClientMessage gives a client's game message addressed to a map object (21616 +0x78 names its entity) to the object's
// graphs when one of its running graphs whitelists the message (graph.TakesClientMessage, m_validClientToServerGameMessages); the bag is read as the
// controller's messages are (driver.ReadBag). Generic: any map object graph waiting on a client message.
func (m *Match) objectClientMessage(p *Player, value jamcodec.Message, message uint64, parameters []byte) bool {
	target := uint32(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"))
	if m.objects == nil {
		return false
	}
	r := m.objects.Runner(target)
	if r == nil || r.Gone || r.Comp == nil {
		return false
	}
	listed := false
	for _, inst := range r.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.TakesClientMessage(message) {
			listed = true
			break
		}
	}
	if !listed {
		return false
	}
	params, err := driver.ReadBag(parameters)
	if err != nil {
		m.selectLog(p, "unreadable bag", "%s's game message %X to object %d has a parameter bag the server cannot read: %v", p.name, message&0xFFFFFFFF, target, err)
		params = &runtime.Params{ByID: map[int]expr.Value{}}
	}
	return m.objects.Deliver(target, message, params, p.entity)
}

// SwitchHero implements server.Match: the lobby's chat command and the admin's hero act pick a hero for the player. Wherever the
// client's own pick would be taken (a controller that runs from its graph, or a dead player, or one in a spawn room of its team)
// the pick is the hero select's, game message 1361 given to GameMessage exactly as the client's screen sends it, so the wire is
// the one a real pick makes (TestAnAdminPickSendsWhatAClientPickSends): for a graph's controller the graph stores the pick
// (variable 0x3369) and its StateHero makes the body, where the graph says (the spawn room's point: controllerSpawn). A body
// made here instead leaves the graph's stored pick the old hero, and its StateHero puts that hero back within the frame (live
// 2026-10-17 07:47, Volskaya: "plays <hero A>", then "controller asks for <hero B>" 3 ms later). Elsewhere the client's pick is
// refused (refusedOutsideRoom, or the graph's 0x288B n214/n187 on controllerFacts.InSpawnRoom: a living body out of its team's
// room, or of a team no room serves, such as an Elimination round's) and the command switches the body itself. A graph's
// controller is then given the pick as stored (storePick), or 0xC90 n255 would find it unlike the hero played (#940) at the
// next death or room and n261 would bring the old hero back. The hero can be an NPC, as a pick's cannot (pickable), with the stats of a
// difficulty: another one for the NPC played needs a new body, which no pick of the same hero makes.
func (m *Match) SwitchHero(sp server.Player, guid uint64, difficulty ...gamehost.Difficulty) {
	p := m.playerOf(sp)
	hero, ok := m.spawnable().Get(guid)
	if p == nil || !ok || hero.NoMover {
		return
	}
	rec := map[string]any{"t": "switchhero", "p": p.name, "k": m.tick, "guid": "0x" + hex(guid)}
	retuned := false
	if hero.NPC {
		asked := gamehost.Difficulty(0)
		if len(difficulty) > 0 && difficulty[0] != 0 {
			asked = difficulty[0]
			rec["difficulty"] = asked
		}
		retuned = asked != p.difficulties[guid] && guid == p.hero.GUID && p.hasBody && !m.combat.IsDead(p)
		if p.difficulties == nil {
			p.difficulties = map[uint64]gamehost.Difficulty{}
		}
		p.given, p.difficulties[guid] = guid, asked
	}
	m.record(rec)
	if retuned {
		m.switchHero(p, hero)
		return
	}
	if (m.fromGraph(p) && (controllerFacts{m}).InSpawnRoom(p.entity)) || m.controllerPending(p) || m.combat.IsDead(p) || m.inSpawnRoom(p) {
		m.GameMessage(sp, clientPick(p, hero.GUID), m.now)
		return
	}
	if !m.pickedWhileDead(p, hero) {
		m.switchHero(p, hero)
		m.storePick(p, hero.GUID)
	}
}

// storePick writes a pick into the player's controller as 0x288B stores the screen's: #2114 (a hero is picked) and #13161 (the
// hero) on the player's entity, which 0xC90 reads into its own #2114 (n253) and compares with the hero played (n255). Only for a
// controller that runs from its graph.
func (m *Match) storePick(p *Player, hero uint64) {
	if !m.fromGraph(p) {
		return
	}
	p.controller.Comp.Set(heroselect.Picked, true)
	p.controller.Comp.Set(heroselect.PickedHero, expr.Asset{GUID: hero})
}

// clientPick is the game message the client's hero select screen sends for a pick of hero: 1361 to the player's own entity
// with the pick's bag, from the screen's instance.
func clientPick(p *Player, hero uint64) jamcodec.Message {
	return jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": uint32(p.entity)}, "+0x80": heroselect.PickBag(hero),
		"+0xA8": uint64(guidname.MessagePickHero), "+0xB0": screenInstance(p)}
}

// screenInstance is the instance of 288B in the player's controller, which a client names in the messages of that screen; 0
// for none, and controllerMessage then tries the instances in turn.
func screenInstance(p *Player) int {
	if p.controller == nil {
		return 0
	}
	for _, inst := range p.controller.Comp.Instances() {
		if inst.Graph.Index == 0x288B {
			return inst.ID
		}
	}
	return 0
}

// pickedWhileDead keeps a hero picked while the player's body is dead for the respawn, and reports whether it did: the
// controller takes the hero chosen at the respawn order when it is not the one it has (0x13C1 n75, n74, n76; the PvP
// modes' 0x0C90 n2, n3, n1), so the new hero comes when the wait ends.
func (m *Match) pickedWhileDead(p *Player, hero catalog.GameHero) bool {
	if !p.hasBody || !m.combat.IsDead(p) {
		return false
	}
	if hero.GUID == p.hero.GUID {
		p.picked.Clear()
	} else {
		p.picked.Set(hero.GUID)
	}
	return true
}

// SkinChanged implements server.Match: a skin equipped in the lobby for the hero the player plays gives a new body with
// it, as a pick of the same hero with another skin gets (switchHero). Other heroes' skins wait for their pick, and a
// dead body's skin for the respawn.
func (m *Match) SkinChanged(sp server.Player, hero uint64, skin gamehost.Skin) bool {
	p := m.playerOf(sp)
	if p == nil {
		return false
	}
	m.record(map[string]any{"t": "skin", "p": p.name, "k": m.tick, "hero": "0x" + hex(hero), "theme": skin.Theme, "golden": skin.Golden})
	if p.skins == nil {
		p.skins = map[uint64]gamehost.Skin{}
	}
	previous := p.skinFor(hero)
	p.skins[hero] = skin
	equipped := p.skinFor(hero)
	if equipped != previous {
		m.refreshSelectionSkin(p, hero)
	}
	if !p.hasBody || p.hero.GUID != hero || m.combat.IsDead(p) {
		return false
	}
	if equipped == p.skin {
		return false
	}
	m.switchHero(p, p.hero)
	return true
}

// switchHero makes the body of a picked hero. The first one, and one after a death, comes at the spawn point. A living body
// is replaced in place, by a new entity that stands and looks as the old one did: a pick in the spawn room, the lobby's
// hero command and a change of skin all work so (C++ server: hero_change_in_place, session 5). Components 44 and 75 go over
// to the new body, which destroys the old
// body in the same frame: retail drops the old one at once too (OW2 traffic); kept 0.5 s longer it shows when the hero select
// screen closes.
func (m *Match) switchHero(p *Player, hero catalog.GameHero) { m.switchHeroAt(p, hero, nil) }

// switchHeroAt is switchHero at a place a graph named (its StateHero or Respawn, spawnflow.go): the place becomes the
// player's spawn point, the mover is made there with the hero's values, and the graph writes the hero's variable itself. at
// is nil for a pick, the lobby's command, a skin and combat's respawn: in place for a living body, else at the player's
// spawn point.
func (m *Match) switchHeroAt(p *Player, hero catalog.GameHero, at *spawnPoint) {
	if p.spectator() {
		// its camera has its first body's id (newPlayer): a body's create there is a camera update to its client, which leaves
		// (TestASpectatorGetsNoHeroBody)
		m.warnf("%s is a spectator: no %s body", p.name, hero.Name)
		return
	}
	if at != nil {
		p.spawn = *at
	}
	if !hero.NPC {
		p.given = 0
	}
	if p.bot == nil {
		m.record(map[string]any{"t": "hero", "p": p.name, "hero": hero.Name, "guid": "0x" + hex(hero.GUID), "k": m.tick})
		p.inputPosed = true
	}
	if m.maps.ModeGUID == guidname.ModeTutorial {
		p.selectOpen = false // the tutorial has no hero select: its controller plays the hero it is given (from main, takeOnlyHero)
	}
	hadBody := p.hasBody
	old := p.body
	if hadBody && p.out != nil && p.spawned && m.combat.IsDead(p) {
		m.beginDeathKillCamExit(p)
	}
	// stays is the mover of a living body, whose place and facing the new one takes over.
	var stays *mover.Mover
	if at == nil && hadBody && !m.combat.IsDead(p) {
		stays = p.mover
	}
	var oldHero uint64
	var petVars []retainedBodyVar
	dead := hadBody && m.combat.IsDead(p)
	if hadBody {
		oldHero = p.hero.GUID
		m.keepUltimate(p, hero.GUID)
		if p.freshRound {
			p.ultKept = ultKept{}
		}
		p.NewBody()
		if m.made != nil && dead && oldHero == hero.GUID { // a respawn: retail keeps the body (0xC90 RespawnInPlace)
			petVars = m.retainPetState(p, old)
			m.made.Rebody(p.entity, old, p.body)
		}
	}
	p.freshRound = false
	m.heroTime(p) // the seconds of the hero played until now
	if p.bot != nil && p.hero.GUID != hero.GUID {
		if mi := p.bot.mind; mi != nil {
			mi.pressUntil, mi.pressAim, mi.combo = 0, nil, nil // the old hero's press
		}
		m.retireBrain(p) // each hero's body names its own AI: the next think makes the new hero's (heroBrainOf)
		p.bot.mind.heroChanged()
	}
	p.hero = hero
	if p.stats != nil {
		p.stats.PlayAs(hero.GUID) // the summary's page of this hero counts from here
	}
	if p.fire != nil {
		p.fire.SetHero(hero.GUID)
	}
	if at != nil {
		p.mover = p.newMover()
	} else if stays != nil {
		// p.spawn stays as it is, for a later respawn
		if mv := p.MoverFor(p.keyedBodyGUID(), stays.Position, stays.Yaw); mv != nil {
			p.mover = mv
		}
	}
	if p.bot != nil {
		m.assignBotSkin(p, hero.GUID)
	}
	p.skin = p.skinFor(hero.GUID)
	p.hasBody = true
	p.bodyTick = m.tick
	p.possessed = true
	p.left.Clear()
	// a pick kept for the respawn (pickedWhileDead) is settled by any new body: the hero select's StateHero can make it first, and the
	// pick left standing made a later respawn that hero again (live 2026-12-23)
	p.picked.Clear()
	if at == nil {
		m.controllerHeroChanged(p)
	}
	if p.out != nil && p.spawned {
		// The client's new body takes as its last input the first frame it predicts: the frame after the create's state, which sits
		// at the tick (ownBodyCreate). The newest command queued is that frame only while the client leads by one: LIVE 2026-11-30
		// (pf1 autotest), picks at ticks 2923 and 1613 stamped 2924 and 1614 on the client, with 2924 and 1615 queued (lead 1, 2).
		if p.queue.LastFrame() != 0 { // 0: no command yet
			p.mover.SetInputFrame(m.tick + 1)
		}
		updates := m.ownBodyUpdates(p)
		possession := m.possessionUpdate(p)
		exit := p.killCamExit
		if exit != nil {
			exit.possession = possession
		} else {
			updates = append(updates, possession)
		}
		if hadBody {
			destroy := world.NewEntityUpdate(old)
			destroy.Op = world.OpDestroy
			if exit != nil && exit.stop.Entity == old {
				exit.destroy = destroy
			} else {
				updates = append(updates, destroy)
			}
		}
		p.out.QueueEntities(updates)
		if eventlog.On {
			eventlog.OwnBody(int(p.queue.LastFrame()), p.possessionSlots()[0])
		}
		if stays == nil {
			// every body placed at a point turns the view, the graph's place and the spawn point of a first body or of a dead
			// one's respawn alike: the client's view turns by no other way (its only setters are the 25008 and 25009 handlers,
			// and, and the kept turn's take); a living body changed in place keeps it
			p.QueueReliable(messages.ViewTurnID, viewTurn(p.body, p.mover.Yaw))
		}
	} else if p.bot != nil {
		m.guarded(p, func() { m.botScript(p) }) // a bot has no client to send the create to: its script starts here
	}
	if hadBody {
		restoreBodyState(p, petVars)
		m.destroyForOthers(p, old)
	}
	m.notices.HeroSwitched(noticePlayer{p}, oldHero)
	look := ""
	if p.skin.Theme != 0 {
		look = ", skin theme " + hex(uint64(p.skin.Theme))
		if p.skin.Golden {
			look += " + golden weapon"
		}
	}
	m.logf("%s plays %s%s", p.name, hero.Name, look)
	if p.bot == nil {
		m.balanceFillers(p.team) // the team's bots take the roles the pick leaves open
	} else if p.bot.fill && (dead || at != nil) {
		// a filler back at a spawn point (its respawn, a round's new body, the mode's come back) stands in its room again: the
		// team's other fillers balance around it. Its own hero was chosen before its body (fillerHeroAt, the callers), so this
		// balance leaves it as it is and makes no second body of it.
		m.balanceFillers(p.team)
	}
	if p.bot == nil && m.controlReleased() {
		m.logf("%s has control", p.name) // the spawn of a player whose mode already plays (noteControl)
	}
}

// viewTurn is the ClientInCombat message 25009 that turns the owner's view to a placed body's facing, after
// commit c6a7e5c6 (switchHero's turn of a body placed at a spawn point). The view's angles are the client's own
// (component 59: the yaw and pitch words its commands carry), and neither the create's rotation nor the possession's move to the
// new body changes them: MEASURED, session 2026-10-15 21:25 (a respawn at the spawn point 0x234, whose facing is -31010, kept
// the client's command yaws 26289 and -6299), and the live session of 2026-10-20 16:41 on Ilios (the bodies made at their
// points facing 65 and 157 degrees, the views kept where they looked). CODE: the client's handler (the JAM's +0x78
// a quaternion x y z w, +0x88 an entity) sets the view at once through when the entity is the one its component
// 44 follows, and otherwise keeps it in a list by entity (+0x70, 32-byte entries) for
// when it does, so the message may come before or after the possession. HYPOTHESIS (gap-match-rules): the quaternion is the
// body's own rotation of the yaw (entities.go rotation), the view level; refuted by a spawn that faces another way than its
// point or looks up or down.
func viewTurn(body uint32, yaw int) jamcodec.Message {
	q := rotation(yaw)
	return jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": q[0], "+0x4": q[1], "+0x8": q[2], "+0xC": q[3]},
		"+0x88": jamcodec.Message{"+0x0": uint64(body)},
	}
}

// viewLook is viewTurn with a pitch: the rotation is the yaw's turn about the vertical, then the pitch's about the body's right
// (x), as the client's own rotation of its angles (driver clientQuat: forward (cos p sin y, -sin p, cos p cos y), the pitch
// positive down as in a command), so the view looks along it. With pitch 0 it is viewTurn's quaternion. HYPOTHESIS that the
// handler's view set takes the pitch from it; the match logs whether the owner's commands came to it (watchFacing).
func viewLook(body uint32, yaw, pitch int) jamcodec.Message {
	if pitch == 0 {
		return viewTurn(body, yaw)
	}
	q := lookRotation(yaw, pitch)
	return jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": q[0], "+0x4": q[1], "+0x8": q[2], "+0xC": q[3]},
		"+0x88": jamcodec.Message{"+0x0": uint64(body)},
	}
}

// lookRotation is the quaternion (x, y, z, w) of the yaw about +Y composed with the pitch about +X (units of 1/65536 turn):
// q(yaw) * q(pitch).
func lookRotation(yaw, pitch int) [4]float32 {
	a, b := float64(yaw)*math.Pi/65536, float64(pitch)*math.Pi/65536 // half angles
	sy, cy, sx, cx := math.Sin(a), math.Cos(a), math.Sin(b), math.Cos(b)
	return [4]float32{float32(cy * sx), float32(cx * sy), float32(-sy * sx), float32(cy * cx)}
}

// possessionUpdate is the player entity's update that moves its components 44 and 75 to the current body.
func (m *Match) possessionUpdate(p *Player) *world.EntityUpdate {
	if m.waves != nil { // as a teammate's (missionCardAgain): his own card's portrait, picked after the card came
		p.cardAgain.Set(m.tick + cardAgainTicks)
	}
	components := possessionOf(p)
	update := world.NewEntityUpdate(p.entity)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) { return world.Update(origin, components) }
	return update
}

func hex(n uint64) string {
	const digits = "0123456789ABCDEF"
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n >>= 4 {
		b = append([]byte{digits[n&15]}, b...)
	}
	return string(b)
}

// refusedOutsideRoom enforces the spawn-room rule for the hand-written controller. The graph handles its own refusal.
func (m *Match) refusedOutsideRoom(p *Player, message uint64, parameters []byte) bool {
	fromGraph := m.fromGraph(p)
	practice := m.maps.ModeGUID == guidname.ModePracticeRange
	if fromGraph && !practice {
		return false
	}
	var action string
	switch message {
	case guidname.MessagePickHero:
		action = "pick a hero"
	case guidname.MessageOpenOrClose:
		open, found := heroselect.WantedOpen(parameters)
		if !found {
			open = !fromGraph && !p.selectOpen
		}
		if !open {
			return false
		}
		action = "open hero select"
	default:
		return false
	}
	if m.combat.IsDead(p) || m.inSpawnRoom(p) {
		return false
	}
	if practice {
		const changeHeroRequiresSpawn = uint64(0x0DE000000000043F)
		p.QueueReliable(messages.SystemNoticeID, jamcodec.Message{"+0x78": changeHeroRequiresSpawn})
	}
	if fromGraph {
		return false
	}
	m.selectLog(p, action+" outside a spawn room", "%s could not %s outside a spawn room of its team", p.name, action)
	return true
}
