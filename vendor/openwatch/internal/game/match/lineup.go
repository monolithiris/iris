// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/catalog"
	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
)

// The mission's line-up (docs/RETRIBUTION.md, "Round 7"; the live run of main's graph-run controller, November 2026: no actors, no
// working buttons, no pick). A mission's controller is the hand-written frame (controllerFromGraph false, heroselect.Mission). The mode record's controller 0xF44 shows the line-up only while the
// player has no pawn (n0: the pawn's validity, false -> n1 -> n28 on the pick, #2114e -> n17 holds 0xA12 to the line-up actors
// 0x1465, DATA), and 288A's 0x297B starts the staged camera 0x14A0 while the hero select is open (heroselect.Mission). So a
// mission player has no body in the mode graph's hero select (stage 2): a pick is kept (p.picked) and told to the mode graph
// (tellPicks), and every player's body comes as the graph plays (stage 3), as the pick, else a hero no teammate has.

// lineup reports whether a pick of the player goes to the line-up rather than to a body.
func (m *Match) lineup(p *Player) bool {
	return m.waves != nil && m.lineUps() && m.mode != nil && p.bot == nil && p.team == 0 && !p.hasBody && m.stage() < m.playStage()
}

// lineUps reports whether the mission's players pick in the line-up (their bodies come as the mode graph plays): a mission whose
// controller holds the story's line-up (archives.Host.LineUp), and every mission the earlier restoration plays (Uprising and
// Storm Rising, the join's record).
func (m *Match) lineUps() bool {
	return m.waves != nil && (m.waves.host.LineUp || m.earlier())
}

// lineupSteps is how many of a player's spawn steps are done before the line-up gives him a pick or a body: the controller's
// frame too (4) as the earlier restoration plays a mission, the world's (3) as the mission branches do.
func (m *Match) lineupSteps() int {
	if m.earlier() {
		return 4
	}
	return 3
}

// earlier reports whether the match's mission is played by the earlier of the two restorations that were joined (the join's
// record): every mission but Retribution, the mission of the encounter file, which is the mission branches'. False outside a
// mission.
func (m *Match) earlier() bool {
	return m.waves != nil && !m.waves.host.Encounter
}

func (m *Match) lineupAcceptsPicks() bool {
	if m.mode == nil || m.stage() != m.playStage()-1 || m.mode.Comp.Running(archives.MovieGraph) != nil {
		return false
	}
	if m.waves != nil && m.maps.ModeGUID == archives.StormRisingMode {
		// PC and 197B n212 sets local #7747 during setup. n242 waits
		// before starting the movie; n276 -> n277 then clears this gate.
		// Absence of a movie alone also includes that pre-movie wait.
		inst := m.mode.StageInstance()
		if inst == nil {
			return false
		}
		if pending := inst.FindVar(expr.InstanceScope, 7747, false); pending == nil || expr.Truthy(pending.Value()) {
			return false
		}
	}
	return true
}

// The line-up's outro (retail: as the hero select ends the camera closes in on the second actor, low, looking up, then the screen fades into
// play). 0x100B holds 0xA47 to everyone for the select's last 1.8 s (n237 -> n215, state 76: DATA); 0x1465 n28 takes it into the
// actors' outro pose (n29: 2, their 0x3780 clip; live round 13: the actors played it). The push-in is the staged camera's own
// (round 23, DATA): 0x297B's listener n3 (state 2) takes 0xA47 and begins n4 (state 3), which holds 0xA30 to everyone; the
// camera's client-only n6 takes it (state 5 -> n8: #14135 = 2, which n5 maps; INFERRED that 2 picks its schema slot 0x3735, 0x5283, 3 s,
// the push-in clip). n3/n4 are not client-only, so the client runs them as the server's controller frame says: the
// frame turns them on (heroselect.FrameOptions.Outro, lineupPushIn). Rounds 13-22 moved the server's own view entity instead;
// that move stays only for the OW174_LINEUP_SERVER_VIEW fallback, whose view the client's camera does not drive. For the
// fallback: 0x5283's last key, the bone at (0.254, 0.910, 1.838) in the rig's frame with rotation (0.028, 0.968, 0.125,
// -0.217), whose forward turns -154.7 degrees in the rig's frame and 14.7 up (DATA).
const (
	lineupOutroNode    = 215 // 0x100B's hold of 0xA47
	lineupOutroSeconds = 1.8
)

// lineupOutro is how far the outro is (0 to 1); false while 0x100B does not hold 0xA47.
func (m *Match) lineupOutro() (float64, bool) {
	if m.mode == nil || m.waves == nil {
		return 0, false
	}
	inst := m.mode.Comp.Running(0x100B)
	if inst == nil {
		return 0, false
	}
	n := inst.Graph.Node(lineupOutroNode)
	if n == nil || inst.NodeState(n) == nil || !inst.NodeState(n).Active {
		m.waves.outroAt.Clear()
		return 0, false
	}
	if !m.waves.outroAt.IsSet() {
		m.waves.outroAt.Set(m.now)
	}
	return min((m.now-m.waves.outroAt.Get())/lineupOutroSeconds, 1), true
}

// lineupPushIn reports whether the player's controller frame turns on the staged camera's push-in (0x297B n4's hold of 0xA30):
// a line-up player while the mode graph holds 0xA47.
func (m *Match) lineupPushIn(p *Player) bool {
	if m.waves == nil || !m.lineup(p) {
		return false
	}
	_, on := m.lineupOutro()
	return on
}

// summaryGraph is the end sequence's summary 0x17CA (in the mission's own last step too, 0x1272's list: 0x14CD, 0x17CA ...).
// Its client part picks the PvP summary or another view by the step's parameter map #13784, which in the mission's step holds
// 0x2822 = true (0x1272's list, DATA); the server cannot send a map (statescript.ValueSendable), so the client drew the PvP
// summary over the mission's progression (live round 8). A mission leaves it out. INFERRED that the map selects the view.
const summaryGraph = 0x17CA

// storyTaken reports whether a teammate plays or picked the hero on a story card, where each hero is one player's (the
// story's line-up has one actor per hero, 0x1465 x4; INFERRED from it and retail's play: no ruleset value says so). An ally
// bot is a teammate; a mission's unit is none.
func (m *Match) storyTaken(p *Player, hero uint64) bool {
	return m.storyHeldBy(p.team, hero, p)
}

// storyHeld reports whether a player of the team plays or picked the hero on a story card (storyTaken, for a player to come).
func (m *Match) storyHeld(team int, hero uint64) bool { return m.storyHeldBy(team, hero, nil) }

func (m *Match) storyHeldBy(team int, hero uint64, but *Player) bool {
	if m.waves == nil || m.waves.mission.AllHeroes {
		return false
	}
	for _, o := range m.players {
		if o == but || o.gone || o.npc() || o.team != team {
			continue
		}
		if next, ok := o.nextHero(); ok && next == hero {
			return true
		}
	}
	return false
}

// spawnLineup gives the mission's players their bodies once the mode graph plays: the hero picked in the line-up, else the
// first the mission offers that no teammate has.
func (m *Match) spawnLineup() {
	if m.waves == nil || !m.lineUps() || m.stage() < m.playStage() {
		return
	}
	for _, p := range m.players {
		if p.bot != nil || p.gone || p.spectator() || p.hasBody || p.stepsDone < m.lineupSteps() || p.team != 0 {
			continue
		}
		hero, ok := m.deps.Heroes.Get(p.hero.GUID)
		if p.picked.IsSet() {
			hero, ok = m.deps.Heroes.Get(p.picked.Get())
		}
		if !ok || !m.heroAllowed(p.team, hero.GUID) || m.storyTaken(p, hero.GUID) {
			hero, ok = m.freeHero(p)
		}
		if !ok {
			continue
		}
		p.picked.Clear()
		p.lineupPickPending = false
		p.selectOpen, p.choosing = false, false
		m.sendController(p)
		at := p.spawn
		m.switchHeroAt(p, hero, &at) // a new mover at the place, with the hero's own values, as the controller's StateHero asks
		m.logf("%s comes in as %s", p.name, hero.Name)
	}
}

// freeHero is the first hero the mission offers the player that no teammate has.
func (m *Match) freeHero(p *Player) (catalog.GameHero, bool) {
	for _, hero := range m.deps.Heroes.All() {
		if m.heroAllowed(p.team, hero.GUID) && !m.storyTaken(p, hero.GUID) {
			return hero, true
		}
	}
	return catalog.GameHero{}, false
}

// The opening movie's skip vote: each controller's 0x1194 (0xF44 state 6) counts a
// player who holds logical button 11 (command bit 0x40, driver edgeBits) for #9830 = 1 s while the movie holds 0x6AF (13A6 n12)
// as voted (n40 -> n39 chases #154 to 1, n38 sets #9831; letting go resets #154, n41) and holds 0x79C to everyone; the mode's
// 0x1195 (0x100B n164) waits until every player holds it (n2: count(#9472) == count(#12161)). Its wait n1 sends 0xA58 on
// begin (n9, 0x13A6 n20 sets the client's fade variable #14229) and 0x8CA after 1 s (n6, 0x100B n162 ends the movie's
// switch). The server counts the holds for the hand-built controllers and sends the two messages at those edges.
const (
	skipButton = 0x40
	skipHold   = 1.0
	skipWait   = 1.0
)

// skipVote is the movie's vote as the match counts it.
type skipVote struct {
	holds          map[*Player]skipPress
	voted          map[*Player]bool
	complete       map[*Player]bool // clients that finished the intro
	cameraDeadline optionalFloat
	at             optionalFloat // when the movie ends: every player voted
	done           bool
	movie          *runtime.Instance // round 47: the movie's 0x13A6 the vote is for (the intro's, then the ending's)
}

type skipPress struct {
	at    optionalFloat // the current press's match time, unset when the button is up
	frame int           // the last press's command frame, zero before the first press
}

func (p *Player) canVoteSkip() bool { return p.bot == nil && !p.gone && !p.spectator() && p.team == 0 }

func (m *Match) lineupCameraPlayer(p *Player) bool {
	return m.controller.Mission && p.controller == nil && !p.controllerSent && p.canVoteSkip() && m.lineup(p) && m.stage() == m.playStage()-1
}

func (m *Match) prearmedLineupCamera(p *Player) bool {
	return m.lineupCameraPlayer(p) && (p.movieSkip.cameraChunk != 0 || m.waves.skip.cameraDeadline.IsSet() || m.waves.skip.complete[p])
}

func (m *Match) MovieComplete(sp server.Player, owner uint32, movie uint64) {
	if m.waves == nil || m.mode == nil {
		return
	}
	p := m.playerOf(sp)
	if p == nil || p.entity != owner || !p.canVoteSkip() || !m.lineup(p) {
		return
	}
	v := &m.waves.skip
	if v.done || v.complete[p] || v.movie == nil || v.movie != m.mode.Comp.Running(archives.MovieGraph) {
		return
	}
	asset := v.movie.FindVar(expr.InstanceScope, 13252, false) // 0x13A6 n19 reports this movie.
	if movie == 0 || asset == nil || asset.Value() != (expr.Asset{GUID: movie}) {
		return
	}
	if v.complete == nil {
		v.complete = map[*Player]bool{}
	}
	v.complete[p] = true
	if m.lineupCameraPlayer(p) && p.movieSkip.cameraChunk == 0 {
		m.sendController(p)
	}
}

func (m *Match) movieCompleted(v *skipVote) bool {
	if len(v.complete) == 0 {
		return false
	}
	for _, p := range m.players {
		if p.canVoteSkip() && !v.complete[p] {
			return false
		}
	}
	return true
}

// stepSkipVote counts the votes while a movie plays and ends it when every player of the team voted.
func (m *Match) stepSkipVote(v *skipVote) {
	var movie *runtime.Instance
	if m.mode != nil {
		movie = m.mode.Comp.Running(archives.MovieGraph)
	}
	if movie != v.movie { // round 47: each movie its own vote (0x100B n169 plays the ending comic in 0x13A6 again)
		*v = skipVote{movie: movie}
	}
	if v.done || movie == nil {
		return
	}
	if v.holds == nil {
		v.holds, v.voted = map[*Player]skipPress{}, map[*Player]bool{}
	}
	if finished := m.movieCompleted(v); finished || v.at.IsSet() {
		if !v.at.IsSet() && m.waitingForLineupCameras(v) {
			return
		}
		if finished || m.now >= v.at.Get() {
			v.done = true
			if v.at.IsSet() {
				m.logf("every player voted to skip the movie: it ends")
			} else {
				m.logf("every player finished the opening movie")
			}
			m.modeMessage(guidname.MessageMovieSwitchEnds, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
		}
		return
	}
	players, voted := 0, 0
	for _, p := range m.players {
		if !p.canVoteSkip() {
			continue
		}
		players++
		holding := p.lastCommand != nil && p.lastCommand.Buttons&skipButton != 0
		press := v.holds[p]
		switch {
		case v.voted[p]:
		case !holding && press.at.IsSet():
			press.at.Clear()
			v.holds[p] = press
		case holding && !press.at.IsSet():
			press.at.Set(m.now)
			press.frame = int(p.lastCommand.Frame)
			v.holds[p] = press
		case holding && m.now-press.at.Get() >= skipHold:
			v.voted[p] = true
			m.logf("%s votes to skip the movie", p.name)
		}
		if v.voted[p] {
			voted++
		}
	}
	if players == 0 || voted != players {
		v.cameraDeadline.Clear()
		return
	}
	if !m.waitingForLineupCameras(v) {
		m.startMovieFade(v)
	}
}

// An opening movie can release rendering before the camera reaches the client (0x13A6, 0x297B).
func (m *Match) waitingForLineupCameras(v *skipVote) bool {
	if v.cameraDeadline.IsSet() && m.now >= v.cameraDeadline.Get() {
		return false
	}
	for _, p := range m.players {
		if m.lineupCameraPlayer(p) && (p.movieSkip.cameraChunk == 0 || p.script.Delivered() < p.movieSkip.cameraChunk) {
			if !v.cameraDeadline.IsSet() {
				v.cameraDeadline.Set(m.now + maxMovieReadyWait)
			}
			return true
		}
	}
	return false
}

func (m *Match) startMovieFade(v *skipVote) {
	v.at.Set(m.now + skipWait)
	m.modeMessage(guidname.MessageMovieEnds, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
}

// pickSeconds is the line-up's pick time: 0xF44 n24 sets its timer #9102 to 90 at its entry and n19 runs it down while the player
// has neither a pick nor a pawn; its end (n15, STUStatescriptActionBootPlayer on the player) is read here as a pick the game makes for the player
// (INFERRED: the class is not modelled). Without it a player who never picks holds the mission in its hero select.
const pickSeconds = 90.0

// stepPickTimer picks a free hero for the players who have none pickSeconds after the opening movie.
func (m *Match) stepPickTimer(w *waveRun) {
	if !m.lineUps() || !m.lineupAcceptsPicks() {
		return
	}
	if !w.lineupAt.IsSet() {
		w.lineupAt.Set(m.now)
	}
	if m.now-w.lineupAt.Get() < pickSeconds {
		return
	}
	for _, p := range m.players {
		if p.stepsDone >= m.lineupSteps() && m.lineup(p) && !p.picked.IsSet() && !p.spectator() {
			if hero, ok := m.freeHero(p); ok {
				p.picked.Set(hero.GUID)
				p.choosing = false
				m.logf("%s's pick time is over: %s", p.name, hero.Name)
				m.sendControllers()
			}
		}
	}
}

// lineupCameraGraph is the staged camera's graph.
const lineupCameraGraph = 0x14A0

// The HUD's hide while a mission's line-up lasts (INFERRED, the server's own step; docs/KNOWN-GAPS.md, "the HUD's hide at a
// mission's line-up"). The original's frames show Storm Rising's line-up without the TEAM SCORE panel twice and Retribution's
// without it in one recording and with it in another, while the client's data on the panel's path is the same bytes in every
// build read: so the hide was the original server's doing, and nothing in the data holds it at a line-up.
//
// DATA: message 0x717 held hides the whole HUD, the panel with it: #1844 false at priority 0x15 (0x0CC9 n7 on the client's UX
// entity, 0x106B n20, 0x12B8 n5), which IsHUDEnabled reads for HUD_Root, and the panel's own gate (0x1462 n41,
// 0x1951 n36: the presenter only while 0x717 is idle). The line-up's own screen (0x288B n162, HeroSelection2: the title, STRIKE
// TEAM, the rows, READY, the countdown) stays: while the line-up camera 0x297B holds 0xAA2 (n7), 0x288B n123 -> n125 holds its
// visibility #1962 true, whatever 0x717 makes of #7265. A client holds a message only by running a send state (
// one caller), so the server holds it as the data's own server-side hold does: the mode's stage graph's remote send of 0x717
// with nothing under it (0x100B n224, 0x197B n167: uid 674, broadcast to the game and the global admin as the movie's 0x13A6 n3
// is), which the data begins only at the end, after play. It is on from the moment the mode holds the line-up message 0xA0F
// (0x100B n188, 0x194D n19) until the mode graph's play stage; a mission whose mode holds no 0xA0F (Uprising, the ordinary hero
// select, where 0x717 would hide the select's own screen: 0x288B n124) gets none.
const (
	lineupMessage = 0x0240000000000A0F
	hideHUD       = 0x0240000000000717
)

// stepLineupHide holds the HUD's hide while the mission's line-up lasts and lets it go at the first tick of play.
func (m *Match) stepLineupHide() {
	if m.waves == nil || m.mode == nil || m.stage() > m.playStage() {
		return
	}
	hide := lineupHide(m.mode.StageInstance())
	if hide == nil {
		return
	}
	want := m.stage() < m.playStage() && m.mode.Raised(lineupMessage)
	switch {
	case want && !hide.Active:
		m.inMode("the line-up's hide", func() { hide.Begin(0) })
	case !want && hide.Active: // before or at the play stage: the data's own begin of it comes only after (stage 4)
		m.inMode("the line-up's hide", func() { hide.End(false) })
	}
}

// lineupHide is the stage graph's remote hold of 0x717 with nothing under it, the first by position; nil for none.
func lineupHide(inst *runtime.Instance) *runtime.State {
	if inst == nil {
		return nil
	}
	for _, n := range inst.Graph.Nodes {
		if n.Class != "STUStatescriptStateSendGameMessage" || n.ClientOnly || n.ServerOnly || n.Remote < 0 ||
			data.GUID(data.Obj(n.Fields["m_gameMessage"])["m_gameMessage"]) != hideHUD || len(n.Links("m_subgraphPlug")) > 0 {
			continue
		}
		return inst.NodeState(n)
	}
	return nil
}

// nextHero is the hero the player plays, or the one picked; false before a first pick.
func (p *Player) nextHero() (uint64, bool) {
	if p.picked.IsSet() {
		return p.picked.Get(), true
	}
	return p.hero.GUID, p.hasBody
}

// sendControllers sends every player in the world its controller again (a pick shows in the others' team lists and line-up).
func (m *Match) sendControllers() {
	for _, o := range m.players {
		if o.out != nil && o.stepsDone >= 4 {
			m.sendController(o)
		}
	}
}
