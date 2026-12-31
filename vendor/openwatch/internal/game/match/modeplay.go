// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

// modePlay is the mode's own graph as the match runs it. The graph is stepped and its stage logged; its frames go to the
// clients (modesend.go) in place of combat.ModeFrame's and the countdown's; it says when the assembly ends (assemblyOver),
// where assembleEnds would; messages go both ways between it and the players' scripts and controllers (modemsg.go,
// controllergraph.go); and .set.RemainingTime sets the timer of its phase (SetRemainingTime).
//
// The hand-written frames stay wherever modeFromGraph is false: on the Practice Range, after the graph panicked, and for a
// mode whose record has no graph.
type modePlay struct {
	// mode is the runner: nil after a panic and for a record without a graph. The Range has one (0x13C0), though its clients
	// stay on ModeFrame.
	mode *modescript.Runner
	// replica makes remote frames of the state of the runner's component.
	replica *observers.Replica
	// heldPlays are the plays taken on the ticks that sent no datagram, for the next frame (sendModeFrames).
	heldPlays []runtime.Play
	// frame counts the command frames of the match, one an Update whether anyone is connected or not: the graph's timers, at 16
	// ms a frame, run from the making of the match.
	frame int
	// stage is the stage logged last; stageSeen says that there was one.
	stage     int
	stageSeen bool
	// lines limits the graph's lines in the log (modeLog).
	lines logx.Limiter
	// assembleSeen: guidname.MessageAssembling was up at some time in this assembly, so the graph ends it and assembleEnds does
	// not.
	assembleSeen bool
	// scripts are the live scripts of bodies and controllers, which the mode's signals to the world are held on.
	scripts []*driver.BodyScript
	// spawnAnswered: a graph in the closure of the mode's takes 0x685 (graph.Store.ModeTakes), so a controller that asks for a
	// spawn is answered (controllerFromGraph).
	spawnAnswered bool
	// points are the tagged map entities that the mode's graphs find, the spawn points, by entity: a body is placed by them
	// (spawnflow.go).
	points map[uint32]modescript.Point
	// aiHints maps authored AI hint identifiers to their placed entities.
	aiHints map[uint64]uint32
	// pointList are the same in the map's chunk order (waitPoint).
	pointList []modescript.Point
	// writesTags says that the mode's graph writes a spawn tag for a team in its first phase (modescript.SpawnTags, read from the
	// data when the mode starts): the bots of a fill wait for it (tagsWritten).
	writesTags bool
	// trace is the state trace of the mode entity (modeTrace).
	trace *driver.StateTrace
	// playing is whether the graph held the playing message (guidname.MessagePlaying, 0x694) at its last step: the players have
	// control (noteControl).
	playing bool
}

// modeGraph reports whether the mode has a graph the match can run. A map loaded by .map (catalog.GameMaps.Loose) lacks
// what the graph needs. The Practice Range's graph runs as well, for its objects (doors, room, volumes) and for what it
// sends itself, though the clients there keep the hand-written frame.
func (m *Match) modeGraph() bool {
	if m.deps.Graphs == nil || m.maps.Loose {
		return false
	}
	record, ok := m.deps.Graphs.Mode(m.maps.ModeGUID)
	return ok && record.Graph != graph.NoGraph
}

// startMode makes the runner of a mode that has a graph. The entities of the map join it (modescript.MapObjects); they are
// found by the map's first entity, which the install gives, and without that the mode runs alone. No entity runs in two
// places: the ones the match hosts (doors, walls, carts, lifts: objects.go) are left out here, and the run reaches them by
// Hosted, Deliver and Signal. If the graph does not start, the match goes on without the objects that wait for the mode's
// orders (withoutMode).
func (m *Match) startMode() {
	d := m.deps
	if !m.modeGraph() {
		return
	}
	defer m.modeStartContained()
	record, _ := d.Graphs.Mode(m.maps.ModeGUID)
	var objects []modescript.Object
	var points []modescript.Point
	if first, ok := d.Graphs.FirstEntity(m.maps.MapGUID); ok {
		objects = slices.DeleteFunc(modescript.MapObjects(d.Graphs, d.Names, record, m.maps.MapGUID, first), func(o modescript.Object) bool {
			_, matchs := m.byID[o.Entity]
			return matchs
		})
		points = modescript.MapPoints(d.Graphs, record, m.maps.MapGUID, first)
		_, _, m.modePlay.writesTags = modescript.SpawnTags(d.Graphs, d.Names, record, m.maps.MapGUID, first)
	}
	// the hosted objects, and the players' controllers and bodies whose variables the mode reads (modeHosted.Var)
	hosted := modeHosted{m}
	// the match's one script stream (scriptRand): the picks of a match (the place a Control match begins on, 0xEC2 pos 105,
	// 107 and 269) are not the same in every match, and the same for one seed
	random := m.random
	// a wave's points: the map's navigation, or in a mission the mission branches play (Retribution: not earlier) the ground
	// under a drawn point (nodes.pointFinder)
	var ground func(expr.Vec3) (expr.Vec3, bool)
	walkable := m.walkableAround
	if m.waves != nil && !m.earlier() {
		ground, walkable = m.standAt, nil
	}
	var auraOn func(uint32) *runtime.Component
	if m.maps.ModeGUID == guidname.ModeLucioball && !d.Settings.NoAuras {
		auraOn = m.componentOf // 0xF9D n121 applies the kickoff movement lock.
	}
	facts := modeFacts{m}
	var controllers runtime.Controlled
	if m.junkensteinMode() {
		controllers = facts // CBA n9 plays 0xC95 on the new body's AI controller.
	}
	runner, err := modescript.Start(modescript.Config{
		Graphs: d.Graphs, Names: d.Names, Mode: m.maps.ModeGUID, Map: m.maps.MapGUID, Entity: GameModeEntity, Objects: objects, Points: points, Log: m.modeLog,
		Deliver: m.deliverFromMode, Signal: m.modeSignal, Pawn: madeHost{m}.Pawn, Team: m.teamOf, Facts: facts, Controllers: controllers, Roster: objectHost{m}, Rand: random,
		Picks: m.deps.Settings.ModePicks, OnPick: m.modePick,
		Entities: m.searchableEntities, EntityFacts: func(entity uint32) (driver.EntityFacts, bool) { return m.filterFacts(nil, entity) }, EntityTags: m.filterTags, HostTags: tagRouter{m},
		Clear: func(from, to expr.Vec3) bool {
			return m.lineClear([3]float64{from.X, from.Y, from.Z}, [3]float64{to.X, to.Y, to.Z}, collision.Shots)
		},
		Ground: ground, Walkable: walkable, EveryCard: m.earlier(), Volumes: func() driver.Volumes { return driver.Volumes{Grid: m.navigation()} },
		Hosted: hosted, AuraOn: auraOn, Destroy: m.destroyModeEntity, End: modeEnder{m}, Speak: m.speakFor, Launch: m.componentOf, DummyBots: modeDummyBots{m}, StatEvent: m.statEvent, Stat: m.trackStat, Rules: m.modeRules(), OverrideGraphs: m.graphSwaps.set,
		TeamIndex: m.setTeamIndex, Orders: m.takeOrder, MakeReplay: m.makeModeReplay, PlayOfTheGame: m.potgWindow, CustomGame: m.IsCustom, Search: m.searchTargets, SpawnAI: m.spawnAI,
		ModifyHealth: func(target, instigator uint32, amount float64, lethal bool) {
			m.scriptHealthFrom(target, instigator, amount, lethal)
		},
		SetHealth: m.scriptSetHealth,
		Push:      m.combat.PushPackage, // the server-only push and blast states (Retribution's breach)
		Blasts:    m.blastProps,
		Pools:     m.scriptPools, // from main (modeHost.Pools)
		Maker:     m.modeMaker(), Trained: m.trained, Instance: m.instanceKind, Mission: m.missionHost(), AFK: afkWorld{m},
		HeroSwitchTrainingComplete: m.completeHeroSwitchTraining,
		PlayersLoaded:              m.modePlayersLoaded,
	})
	if err != nil {
		m.warnf("the mode's graph does not run: %v", err)
		m.withoutMode()
		return
	}
	// The mode entity's Play-effect actions (and client messages, Show a text) are kept for the RM items sendModeFrames gives
	// every client, as a wrapped entity's are (driver.Wrap): Control's meter tick 0xEC2 n316 / n317 at each whole percent, the
	// 100th the sound of the point reaching 100 %, the unlock countdown n233. The mode entity's driver.Wrap (b7d62f5b), which set
	// it, was lost in a merge, and no RM item of a mode graph reached a client since (p110_capsound).
	runner.Comp.RecordPlays = true
	m.missionModeStarted(runner)
	m.modePlay.mode = runner
	m.modePlay.spawnAnswered = d.Graphs.ModeTakes(record, guidname.MessageSpawnRequest)
	m.modePlay.pointList = points
	m.modePlay.points = make(map[uint32]modescript.Point, len(points))
	for _, point := range points {
		m.modePlay.points[point.Entity] = point
	}
	if m.junkensteinMode() {
		m.addModeAIHints()
	}
	m.modePlay.replica = observers.NewReplica(d.Graphs, d.Encoder)
}

// modeStartContained is deferred by startMode: a panic in the making of the mode's runner leaves the match without its mode graph
// (and without the objects that take their orders from it, withoutMode), as a graph that is not in the data does, where it left
// the lobby without the match. After LeSqueed's vm-casc-parser commit 0a4130e5 (match/mode.go modeStartContained).
func (m *Match) modeStartContained() {
	if r := recover(); r != nil {
		m.modePlay.mode = nil
		failure := recovered(r)
		m.warnf("the mode's graph does not run: its start failed: %v", failure)
		m.noteCrash("mode", nil, nil, failure, "the match runs without its mode graph")
		m.withoutMode()
	}
}

// The round-based mode graphs use stage 4 (variable 0x3B) between rounds.
const stageRoundEnd = 4

// deliverFromMode is how the mode and its directory hand a message to something of the match: a hosted object or the script
// of a player. An object always takes it, being part of the mode's world. A script takes it only while the mode's graph
// runs (modeRuns), as the controllers' graphs do.
//
// 0x5D1, come back, is a message like any other: graph 0x1CB of the body asks the mode for a point, and the controller's
// Respawn takes the body there (controllerRespawn). Control sends it to its list of bodies (modeFacts.PlayerBodies), and
// the spawn managers 0xC8F, 0xF63 and 0xF72 to the pawn of the one who asked. HYPOTHESIS: a hero bot is not told; refuted
// by a bot seen to get 0x5D1 at the end of a round. The body of a player whose controller did not start stays where it is.
//
// A Play vs AI filler is a player of the match (it holds a slot, so the list has its body, PlayerBodies) but has no controller to
// ask the spawn manager (0x685): told 0x5D1 living, it comes back at a point of its team's live candidate list, the list the
// manager answers from (fillerComeBack). Without it Control's living fillers stayed in the last round's rooms, 250-550 m from the
// next round's point on Ilios (ai9 cm9 Control: rounds 2 and 3, only the fillers that had died moved).
func (m *Match) deliverFromMode(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	m.routeMessageNote("the mode's", target, message, sender)
	if m.objects != nil && m.objects.Deliver(target, message, params, sender) {
		return true // it obeys the mode at all times, as with signals
	}
	if !m.modeRuns() {
		return false
	}
	if message&0xFFFFFFFF == guidname.MessageComeBack&0xFFFFFFFF {
		m.logf("the mode orders %08X back (0x5D1) from %08X", target, sender)
		if m.onComeBack != nil {
			m.onComeBack(target, sender)
		}
		// Control's round end (0xEC2 n151, n143) orders each primary body back. Its 0x1CB requests a spawn
		// before ResetScripts (n163 -> n76 -> n71). We replace the body at respawn, so start its scripts fresh.
		if sender == GameModeEntity && m.maps.ModeGUID == guidname.ModeControl && m.stage() == stageRoundEnd {
			m.markFreshRound(target)
		}
	}
	if message&0xFFFFFFFF == guidname.MessageRoundReset&0xFFFFFFFF && sender == GameModeEntity {
		m.markFreshRound(target) // the side swap's reset takes the pawns (dropPawn): the next bodies are first spawns too
		if m.resetFillerPawn(target) {
			return true
		}
	}
	return m.deliver(target, message, params, sender)
}

// fillerComeBack brings the living filler whose body is target back at a point of its team's live candidate list (the spawn
// manager's pick, fillerRespawnPoint); false for any other entity, a dead filler (its respawn timer asks the list) or one with
// a controller run from its graph (that controller asks the manager itself).
func (m *Match) fillerComeBack(target uint32) bool {
	for _, p := range m.players {
		if p.gone || p.bot == nil || !p.bot.fill || !p.hasBody || p.body != target || p.RespawnFromGraph() || m.combat.IsDead(p) {
			continue
		}
		m.fillerRespawnPoint(p)
		at := p.spawn
		m.logf("%s comes back at %v (the mode's 0x5D1)", p.name, at.position)
		hero, moved := m.fillerHeroAt(p, p.hero) // chosen before the body, as any pick is (fillerHeroAt)
		m.switchHeroAt(p, hero, &at)
		if moved {
			renameFiller(p)
		}
		m.tellSpawned(p)
		return true
	}
	return false
}

// modeLog writes a line of the mode's graph: the 1st, 2nd, 4th, 8th and so on of each format, with the count.
func (m *Match) modeLog(format string, args ...any) {
	if n := m.modePlay.lines.Hit(format); n > 0 {
		m.logf("mode graph: "+format+" (%d so far)", append(slices.Clone(args), n)...)
	}
}

// stepMode runs the mode's graph for one command frame and logs a stage it has newly reached.
func (m *Match) stepMode() {
	r := m.modePlay.mode
	if r == nil {
		return
	}
	// Archives starts once the assigned players have entered the world and
	// queued their controllers. Before that, keep the authored startup clock
	// stopped so its fallback timers cannot run through the intro or lineup.
	archivesStarting := m.earlier() && !m.worldSent
	if archivesStarting && !m.archivesTeamReady() {
		return
	}
	m.modePlay.frame++
	r.ClockOffset = m.tick - m.modePlay.frame // the clients run on the server's ticks, the graph from the match's making
	yetiStarting := !m.worldSent && m.yetiQueue() && m.assembleEnds.IsSet() && !m.yetiLoading()
	if archivesStarting || yetiStarting {
		m.modeWorldSent()
		if m.modePlay.mode == nil {
			return
		}
	}
	if !m.inMode("its step", func() { r.Step(m.modePlay.frame) }) {
		return
	}
	if stage := m.stage(); stage >= 0 && (!m.modePlay.stageSeen || stage != m.modePlay.stage) {
		m.modePlay.stage, m.modePlay.stageSeen = stage, true
		if stage == modescript.StageAssemble && m.assembled {
			m.assembleAgain()
		}
		if n := m.modePlay.lines.Hit("stage"); n > 0 {
			m.logf("mode graph: stage %d after %.1f s (change %d)", stage, float64(m.modePlay.frame)*world.TickSeconds, n)
		}
	}
	m.noteControl()
	m.startSnowballRoom()
}

func (m *Match) archivesTeamReady() bool {
	ready := false
	for _, p := range m.players {
		if p.bot != nil || p.gone || p.team != 0 || p.spectator() {
			continue
		}
		if p.stepsDone < 4 {
			return false
		}
		ready = true
	}
	return ready
}

func (m *Match) modePlayersLoaded() bool {
	for _, p := range m.players {
		if !p.gone && p.bot == nil && !p.spectator() && p.stepsDone < 4 {
			return false
		}
	}
	return true
}

func (m *Match) yetiQueue() bool {
	return !m.custom.On && m.maps.ModeGUID == guidname.ModeYetiHunter
}

func (m *Match) yetiLoading() bool {
	for _, p := range m.players {
		if !p.gone && p.bot == nil && p.team == 0 && p.stepsDone < 4 {
			return true
		}
	}
	return false
}

func (m *Match) eliminationDuel() bool {
	return m.maps.ModeGUID == guidname.ModeElimination && m.maps.TeamSizes == [2]int{1, 1}
}

// noteControl logs when the mode hands the players control and when it takes it back. The signal is the playing message 0x694:
// the PvP graphs raise it only in their playing stage (stage 3: the round of Elimination 0xF4A-skeleton graphs, the match of
// Deathmatch 0xF60/0xF73; after Elimination's stage 2 round intro, 0xD42 camera director and 0xD3A hero showcase), the
// Tutorial's 0x13A3 from its first frame (modePlaysFromStart); the C++ server's docs/ game/modes/elimination.md and deathmatch.md stage
// tables. The client takes the same held message through the mode entity's frames (its 0xCBB turns the stage messages into the
// client's match phase). A match with no graph frames (the Practice Range, modeFromGraph false) gives control at the spawn
// (switchHero). The line "NAME has control" is what tools/autotest.py waits for before a scenario's first step.
func (m *Match) noteControl() {
	playing := m.modePlay.mode.Raised(guidname.MessagePlaying)
	if playing == m.modePlay.playing {
		return
	}
	m.modePlay.playing = playing
	if !playing {
		m.logf("mode graph: the playing message 0x694 is down (stage %d): the players wait", m.modePlay.stage)
		return
	}
	m.logf("mode graph: the playing message 0x694 is up (stage %d): the players have control", m.modePlay.stage)
	m.beginMatchStats()
	for _, p := range m.players {
		if !p.gone && p.bot == nil && p.hasBody {
			m.logf("%s has control", p.name)
		}
	}
}

// controlReleased says whether a player with a body has control now: always in a match with no graph frames (the Practice
// Range), else while the graph holds the playing message (noteControl).
func (m *Match) controlReleased() bool {
	return !m.modeFromGraph() || m.modePlay.playing
}

// assembleAgain is a round's start that goes back to the assemble stage (an attack map's second round): the teams assemble
// again, so the match counts it as assembling (the screen stays open on a pick, the skins are shown) until the graph takes its
// assemble message down again, with the match's own countdown as the fallback until the graph raises it (assemblyOver).
// After LeSqueed's vm-casc-parser commit 53c435bd (mode.go stepMode).
func (m *Match) assembleAgain() {
	seconds := m.deps.Settings.AssembleSeconds
	if seconds == 0 {
		seconds = assembleSeconds
	}
	m.assembled = false
	m.modePlay.assembleSeen = false
	m.assembleEnds.Set(m.now + seconds)
	m.logf("assemble your team again, %.0f s", seconds)
}

// modeWorldSent gives the graph the engine's 0x691 when the first player to enter the world starts the assembly.
// HYPOTHESIS, after the chapter on the mode's own script in the C++ server's game-mode-and-controller.md: the script begins
// there; refuted by a retail recording whose first stage begins anywhere else.
//
// A custom game does not send it: 0x691 moves the stage on by itself (0xF4A n1 -> n51 -> n74 -> n385 -> n148: #59 + 1),
// past the waiting stage 0 (n0 case 0 -> n11) whose transition applies the room's Game Mode Start (0x25C8: n77 Immediately,
// n79 Manual -> n80 #9677 from 0x789, n78 All Slots -> n14) and sets #59 = 1 itself (n12). Escort and Control the same.
//
// It is sent only while the graph is still in its waiting stage (modescript.Runner.Waiting): it stands in for the way out of
// that stage that a LAN match never meets ("All Slots Filled"), and 0x691 is a "next stage" from any stage (0xF4A n1; 0x100B
// n1074 -> n1078: #59 + 1). A graph that left the waiting stage by its own rule before the first player entered the world
// needs no such start, and one more stage then skipped the stage it was in. Live (Retribution, match A677, 2026-11-09): the
// match was made 10 s before its one player connected; 0x100B's own fallback (n1194 state 26: n1184 STUStatescriptCondition_Timeout, 10 s in the
// stage, -> n1190 #59 = 1, n42 #59 = 2) had begun the setup with the opening movie (n196) at 10.0 s, and the 0x691 of the
// player's world entry at 13.0 s moved it on to stage 3: the movie and the line-up's hero select were skipped and the player
// came in with a hero the server picked.
func (m *Match) modeWorldSent() {
	// The duel graph's own waiting stage ensures both opponents are ready.
	if r := m.modePlay.mode; r != nil && !m.custom.On && !m.eliminationDuel() {
		if r.Waiting() {
			m.inMode("the message that the world was sent", r.WorldSent)
		} else {
			stage, _ := r.Stage()
			m.logf("mode graph: no world-entry 0x691: the graph is not in a waiting stage (stage %d)", stage)
		}
	}
	m.worldSent = true
	if m.gameModeStarted {
		m.sendGameModeStart() // the owner started it before the world went to anyone
	}
}

// inMode runs one call into the mode's graph, which doing names for the log, and reports whether the match still has the
// graph after it. A panic in the graph is not the match's: it is logged once with the place it came from, and the runner
// ends. The objects that waited for its orders go (withoutMode), dropControllers ends the controllers and puts the
// hand-written spawn back, and the match goes on by its own countdown, as does whoever sent the message.
func (m *Match) inMode(doing string, f func()) bool {
	r := m.modePlay.mode
	if r == nil {
		return false
	}
	index := -1
	if record, ok := m.deps.Graphs.Mode(m.maps.ModeGUID); ok {
		index = record.Graph
	}
	if p, _ := tasks.Run(nil, "", func() error { f(); return nil }).(*tasks.Panic); p != nil {
		m.modePlay.mode = nil
		m.warnf("the mode's graph %04X panicked in %s and stops: %v\n%s", index, doing, p, p.Stack)
		m.noteCrash("mode", nil, r.Comp, p, "the mode graph stops; the hand-written mode and spawn take over")
		m.withoutMode()
		m.dropControllers()
		m.holdGates()
		if m.controller.IsPractice() {
			// The stopped runner cannot withdraw its playing signal.
			for _, d := range r.Held() {
				if d.Message == guidname.MessagePlaying {
					m.signalScripts(nodes.SignalDown, d)
				}
			}
		}
		return false
	}
	return m.modePlay.mode != nil // the call itself can have ended it
}

// assemblyOver reports whether the assembly ends now. Under modeFromGraph that is when the graph takes its assemble message
// down after it was up: the attack modes and Control do it at the end of stage 1, by the stage's timer 0x517 or whatever
// else the graph asks for, so Runner.SetSeconds moves the end.
// The match's countdown covers a mode without an assembly signal or a running graph.
func (m *Match) assemblyOver(now float64) bool {
	if m.waves != nil { // the mission's hero select has no clock of the match's: it lasts until the graph plays
		return m.stage() >= m.playStage()
	}
	if m.modeFromGraph() {
		r := m.modePlay.mode
		if r.Raised(guidname.MessageAssembling) {
			m.modePlay.assembleSeen = true
			return false
		}
		if m.modePlay.assembleSeen {
			return true
		}
		// The mode holds 0x700 until the custom start rule passes.
		if m.custom.On && r.Raised(guidname.MessageWaiting) {
			return false
		}
	}
	return now >= m.assembleEnds.Get()
}

// searchableEntities are what the searches of the mode's graph choose from (modescript.Config.Entities): the players' own
// entities, the living bodies and bots and the body pets, which is what filterFacts knows less the dead. A graph that lists
// players asks by its mask for "not dead" (16), a bit no word has here, so the dead bodies are left out by hand.
// HYPOTHESIS: the client's list has none either; refuted by a retail list of the hostile heroes at a spawn with a corpse in
// it.
func (m *Match) searchableEntities() []uint32 {
	var out []uint32
	for _, p := range m.players {
		if p.gone {
			continue
		}
		// a mission's own searches count the players' living bodies (0x100B n18, 0x1457 n20, 0xC8C n231): a dead one's entity would never leave the list
		if m.waves == nil && !m.junkensteinMode() || m.waves != nil && p.bot != nil {
			out = append(out, p.entity)
		}
		if p.hasBody && !m.combat.IsDead(p) {
			out = append(out, p.body)
		}
	}
	for _, b := range m.bots {
		if !b.Dead {
			out = append(out, b.Entity)
		}
		if br := m.brains[b.NoticeEntity]; br != nil && br.pawn == b && b.NoticeEntity != 0 {
			out = append(out, b.NoticeEntity) // its AI controller, which the tags of its graphs name (filterFacts)
		}
	}
	if m.made != nil {
		ballMode := m.maps.ModeGUID == guidname.ModeLucioball
		for e := range m.made.Each() {
			// and a mission's vehicle, a plain made entity, which the zone 0x14D4's n6 finds by its body's tag 0x550 (DATA:
			// 0x1FDA's and 0x22D7's STUTargetTagComponent) to destroy it outside its area in the hold
			// Lúcioball's 0xF9D counts and clears its balls by their tags.
			ball := ballMode && isLucioball(e.Definition) && !e.Gone()
			if (e.Body || m.isVehicle(e.ID) || ball) && !e.Died() {
				out = append(out, e.ID)
			}
		}
	}
	return out
}

// modeFacts answers the mode's graph for the match on players and teams (modescript.Facts), for the config var classes that
// ask who plays, where they stand and how full the teams are. A hero bot is not a player for the questions about one player
// (players), as it is not for FreePlaces: it takes no place and is no one the lobby counted; the stock client's tab screen does
// not list the Practice Range training partner either (user, live 2026-10-29). A team's body list and player count take the
// bots the clients draw in the team (participant).
type modeFacts struct{ m *Match }

var _ modescript.Facts = modeFacts{}

// players are the players of the match in the order of their slots, without the hero bots and those who left.
func (f modeFacts) players() []*Player {
	var out []*Player
	for _, p := range f.m.players {
		if !p.gone && p.bot == nil {
			out = append(out, p)
		}
	}
	return out
}

// participant reports whether the mode graph counts p as a participant of its team: STUConfigVarGameParticipantsBodyList takes
// its body and STUConfigVarGetNumPlayersOnTeam counts it. A player is one, and so is every hero bot the clients are shown as a
// player of a team: its player entity carries the team bits and the hero select participant (playerCreate, component 74), so
// the team list draws it. That is a Play vs AI filler or a custom game's AI player (both hold a seat, fill) and a test
// command's bot (testcommands.go SpawnBot: owner set). A mission unit (npc), a Workshop dummy and a training bot are none.
// Freezethaw (0x1A59) keeps each team's bodies from this list (s0 n5, s1 n6: #2075, #2076) and shares them with the clients
// (s151 n381); a team's elimination ends the round only while that team has players (s9 n29), and the waiting stage leaves
// only with a player on each team (n228). With one human and test bots on the other team, the bots' list and count stayed
// empty on the server and the client while the team list drew them, freezing every bot could not end the round (bench), and
// the live round HUD read "WAITING FOR PLAYERS" over a capture clock that did not count (2026-11-22 07:02, 78DF..F333).
func (f modeFacts) participant(p *Player) bool {
	if p.gone {
		return false
	}
	b := p.bot
	return b == nil || b.fill || (b.owner != nil && !b.dummy && !p.npc())
}

// PlayerBodies reads component 44's controlled slot or its primary slot, as CE2E40 reads it.
func (f modeFacts) PlayerBodies(primary bool) []uint32 {
	var out []uint32
	for _, p := range f.m.players {
		if f.participant(p) && p.hasBody {
			out = append(out, f.participantBody(p, primary))
		}
	}
	return out
}

func (f modeFacts) participantBody(p *Player, primary bool) uint32 {
	if primary {
		return f.m.pawnOf(p)
	}
	return f.m.controlledOf(p)
}

// seatedBodies is the body list a map object's or a made entity's graph gets: the players' and the seat holders' (fill)
// bodies, without the test command's bots. Those stand where the command put them, often outside their spawn room in the
// setup, and the map's setup guard (0xBF9, 0x5D1) would send them back (f941492e4); the mode graph counts them
// (participant), a map object does not.
func (f modeFacts) seatedBodies(primary bool) []uint32 {
	var out []uint32
	for _, p := range f.m.players {
		if !p.gone && (p.bot == nil || p.bot.fill) && p.hasBody {
			out = append(out, f.participantBody(p, primary))
		}
	}
	return out
}

// Position is where an entity stands: a player's body at its feet.
func (f modeFacts) Position(entity uint32) (expr.Vec3, bool) {
	for _, p := range f.players() {
		if p.hasBody && p.body == entity {
			at := p.mover.Position
			return expr.Vec3{X: expr.F32(at[0]), Y: expr.F32(at[1]), Z: expr.F32(at[2])}, true
		}
	}
	// any other entity the match places (a map object as it is now, a mode point, a static, a made entity): the client's
	// 0xccc750 writes the place of every entity it holds; 0F4A/29A6 ask it of map objects (8000049E, 80000332), null before nl6
	if at, ok := (objectHost(f)).PlaceOf(entity); ok {
		return expr.Vec3{X: expr.F32(at[0]), Y: expr.F32(at[1]), Z: expr.F32(at[2])}, true
	}
	return expr.Vec3{}, false
}

// DefinitionOf implements modescript.DefinitionFacts: the definition a player's body or a made entity was made from
// (Match.definitionOf, as a body's world has it).
func (f modeFacts) DefinitionOf(entity uint32) (uint64, bool) { return f.m.definitionOf(entity) }

// Rotation implements modescript.RotationFacts for hosted and placed objects.
func (f modeFacts) Rotation(entity uint32) ([4]float64, bool) {
	return objectHost(f).FacingOf(entity)
}

// HardPoint implements modescript.HardPointFacts: a hard point of any entity's model the match places (searchWorld.HardPoint).
func (f modeFacts) HardPoint(entity uint32, node uint64) (expr.Vec3, bool) {
	at, ok := searchWorld(f).HardPoint(entity, node)
	return expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, ok
}

// teamOf is the player's team by the number the client's team list has for it.
func (f modeFacts) teamOf(p *Player) int {
	if f.m.maps.FreeForAll {
		return freeForAllTeam
	}
	return p.team
}

// TeamSlots is the size of a team as the lobby's list gives it to the clients (lifecycle.go). A free-for-all has one team,
// of the first size.
func (f modeFacts) TeamSlots(team int) (int, bool) {
	sizes := f.m.maps.TeamSizes
	switch {
	case f.m.maps.FreeForAll:
		return sizes[0], team == freeForAllTeam
	case team >= 0 && team < len(sizes):
		return sizes[team], true
	}
	return 0, false
}

// ParticipantAt is the entity of the player whose team (the filter word's, component 26: 0x5D9570) is team and whose slot
// (component 74 field 2, the s8 at +0xF2 that STUConfigVarGetEntitySlot reads) is slot: the walk 0xDA26D0 over the participants
// (STUConfigVarGetPlayerAtSlot, expr.ParticipantAtClass). None: the null entity, known.
func (f modeFacts) ParticipantAt(team, slot int) (uint32, bool) {
	for _, p := range f.m.players {
		if p.gone {
			continue
		}
		if runtime.TeamOf(p.teamBit()) == team && int(int8(f.m.participantSlot(p))) == slot {
			return p.entity, true
		}
	}
	return 0, true
}

// TeamPlayers counts participants, including room AI. Queue fillers are excluded for the Play vs AI graphs.
func (f modeFacts) TeamPlayers(team int) int {
	n := 0
	for _, p := range f.m.players {
		if f.participant(p) && (p.bot == nil || !p.bot.fill || p.bot.customAI != 0) && f.teamOf(p) == team {
			n++
		}
	}
	return n
}

// ControllerOf implements modescript.Facts: the player entity of a player's own entity or body (STUConfigVarGetPrimaryPossessorEntity), after LeSqueed's
// vm-casc-parser commit 7d35ad25 (match/mode.go modeHost.ControllerOf).
func (f modeFacts) ControllerOf(entity uint32) (uint32, bool) {
	if entity == 0 {
		return 0, false
	}
	for _, p := range f.m.players {
		if !p.gone && (p.entity == entity || (p.hasBody && p.body == entity)) {
			return p.entity, true
		}
	}
	return f.m.controlOf(entity)
}

func (f modeFacts) PlayerOf(entity uint32) (uint32, bool) {
	return commsWorld(f).PlayerOf(entity)
}

// Players implements modescript.Facts: the players and participating hero bots, in join order.
func (f modeFacts) Players() []uint32 {
	var out []uint32
	for _, p := range f.m.players {
		if !p.gone && !p.isPracticePartner() && !(f.m.waves != nil && p.bot != nil) {
			out = append(out, p.entity)
		}
	}
	return out
}

// MapListsMode implements modescript.Facts: the client's list plays the match's map in the mode (catalog.GameMap.Modes), after
// LeSqueed's vm-casc-parser commit 7d35ad25 (match/mode.go modeHost.MapListsMode).
func (f modeFacts) MapListsMode(mode uint64) bool { return slices.Contains(f.m.maps.Modes, mode) }

// teamOf is the mode graph's team evaluator (STUConfigVarGetTeam, modescript.Config.Team): of a player's entity or body the team bits of
// its filter word (Player.teamBit: free-for-all's team 4, -1 for a spectator), not the lobby team p.team, which the spawn
// lists keep using; the team index a graph gave a made entity or a map object (teamindex.go); else the team of the word the
// match knows.
func (m *Match) teamOf(entity uint32) (int, bool) {
	for _, p := range m.players {
		if !p.gone && (p.entity == entity || p.hasBody && p.body == entity) {
			// the client's 0xCEEDC0 -> 0xD25400 -> 0x5D9570: the first of bits 23 to 27 of component 26, as its clients have it
			return runtime.TeamOf(p.teamBit()), true
		}
	}
	if m.made != nil { // a team index a graph gave a made entity or an object (teamindex.go)
		if e := m.made.Get(entity); e != nil {
			if team, given := e.TeamIndex(); given {
				return team, true
			}
		}
	}
	if team, given := m.objectTeam(entity); given {
		return team, true
	}
	// any other entity the match knows: a bot's body, a made entity, an object with no team index (STUConfigVarGetTeam asks the
	// team bits of its word whatever the entity, 0xCEEDC0 -> 0xD25400: -1 for a word with none)
	if facts, known := m.filterFacts(nil, entity); known {
		return runtime.TeamOf(facts.Word), true
	}
	return m.objectTeamOf(entity)
}

// EntityVarOf implements modescript.EntityVars: a Workshop player variable (0xFF7F + i of a player's entity) from the rule
// set's store, for the action graphs that run on the settings entity (stepWorkshop); and a dummy bot's mark dummyBotVar on its
// own entity, the participant (STUConfigVarGameParticipantsList) Destroy All Dummy Bots 0x2115 n1 reads it on, which holds no
// component of its own.
func (f modeFacts) EntityVarOf(entity uint32, id int) (expr.Value, bool) {
	if id == dummyBotVar {
		if p := f.m.playerByEntity(entity); p != nil && p.entity == entity && p.bot != nil && p.bot.dummy {
			return true, true
		}
	}
	w := f.m.workshop
	if w == nil || entity == GameModeEntity || id < expr.EntityVarKey(0) {
		return nil, false
	}
	return w.globals.PlayerVar(entity, id)
}

// WriteEntityVar implements modescript.EntityVars: Set Player Variable from an action graph on the settings entity writes the
// rule set's store (match.writeEntityVar).
func (f modeFacts) WriteEntityVar(entity uint32, id int, value expr.Value) bool {
	if f.m.workshop == nil || entity == GameModeEntity || id < expr.EntityVarKey(0) {
		return false
	}
	return f.m.writeEntityVar(entity, id, value)
}

// modeMaker is the made entities as the mode graphs' maker (modescript.Config.Maker): the entities the mode entity's creating
// nodes make (the tutorial's guide, 0xB55 n5) join the heroes' made entities and are shown and stepped with them. Nil when the
// match makes none (Settings.NoMadeEntities).
func (m *Match) modeMaker() nodes.EntityMaker {
	if m.deps.Settings.NoMadeEntities {
		return nil
	}
	return modeMaker{m}
}

type modeMaker struct{ m *Match }

// MakeEntity implements nodes.EntityMaker. A hero a mode graph names (Uprising's 0xD1C n13, Storm Rising's 0x197B n158,
// Retribution's 0x100B n207: the Assassin of a lost mission) is the made body of the hero on the controller the node names, else
// the hero's own (Making.Definition and Controller, entities.Set.MakeEntity), in every mission alike. A roster entry of the
// active ecology is the made body of its unit on its controller (rostermaker.go).
func (k modeMaker) MakeEntity(mk nodes.Making) (uint32, bool) {
	if mk.Definition == 0 && mk.RosterEntry == 0 {
		return 0, false
	}
	if k.m.maps.ModeGUID == guidname.ModeLucioball && isLucioball(mk.Definition) {
		mk.Held = true // 0xF9D removes balls at its round transitions.
	}
	id, ok := k.m.madeSet().MakeEntity(mk)
	if ok {
		k.m.auditScriptMade(id, mk, true)
		if e := k.m.made.Get(id); e != nil && isLucioball(e.Definition) {
			k.m.startRigidBody(id) // the Lucioball's body, as on main; a mode makes no other rigid body
		}
	}
	return id, ok
}

func (k modeMaker) ReleaseEntity(maker, entity uint32) {
	if k.m.made != nil {
		k.m.made.ReleaseEntity(maker, entity)
	}
}

var _ server.TickRater = (*Match)(nil)

// TickRate implements server.TickRater: the game speed at the latest tick, over every game speed entry of the match (the
// client's list is its world's, +0x188: the mode entity's, its objects' and the bodies' states together), reduced as the
// client does (nodes.SpeedOf). The match's ticks are the clients' command frames, which run at it (nodes/gamespeed.go).
func (m *Match) TickRate() float64 {
	var entries []*runtime.SpeedEntry
	if r := m.modePlay.mode; r != nil {
		entries = r.Speeds(entries)
	}
	for _, p := range m.players {
		if p.bodyScript != nil && p.bodyScript.Comp != nil {
			entries = append(entries, p.bodyScript.Comp.Speeds...)
		}
	}
	if m.made != nil { // a boss slows the game as it comes (Junkenstein's Revenge, 0x0CE0 n3)
		for e := range m.made.Each() {
			if c := e.Component(); c != nil {
				entries = append(entries, c.Speeds...)
			}
		}
	}
	if len(entries) == 0 {
		return 1
	}
	return float64(nodes.SpeedOf(entries, m.tick))
}
