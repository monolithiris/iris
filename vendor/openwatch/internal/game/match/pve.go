// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// missionCrew is what the match keeps of a PvE mission; every field is empty in any other mode.
type missionCrew struct {
	waves *waveRun      // a PvE mission's waves; nil in any other mode
	turns []pendingTurn // the conversations' lines still to be said (conversation.go)
}

// stage is the mode graph's stage, -1 without one.
func (m *Match) stage() int {
	if m.mode == nil {
		return -1
	}
	stage, ok := m.mode.Stage()
	if !ok {
		return -1
	}
	return stage
}

// playStage is the stage of the mode graph in which the mission plays (archives.Host.PlayStage: 0x100B's 3, its switch at pos 9 on
// variable 0x3B, 4 its end; 0xD28's 2); the stage before it is the hero select, the one after it the end. -1 outside a mission.
func (m *Match) playStage() int {
	if m.waves == nil {
		return -1
	}
	return m.waves.host.PlayStage
}

// modeMessage gives the mode's graph a message.
func (m *Match) modeMessage(message uint64, params *runtime.Params, sender uint32) {
	r := m.modePlay.mode
	if r != nil {
		m.inMode("a mission's message", func() { r.Receive(message, params, sender) })
	}
}

// heroAllowed reports whether the mission offers the hero: every hero, or the story's four.
func (m *Match) heroAllowed(team int, hero uint64) bool {
	if roster := m.missionRoster(team); roster != nil {
		return slices.Contains(roster, hero)
	}
	return true
}

// missionRoster reads the same authored restriction used by the controller's
// CanUseHero query. The mission's host is a fallback for old data packs.
// Nil is unrestricted; an explicitly empty inclusion list permits no hero.
func (m *Match) missionRoster(team int) []uint64 {
	if m.waves == nil || m.waves.mission.AllHeroes {
		return nil
	}
	if rule, ok := m.teamRules[team]; ok && rule.HeroClass == "STUGameModeAvailableHeroesSpecific" {
		return append([]uint64{}, rule.Heroes...)
	}
	if m.deps.Graphs != nil {
		if mode, ok := m.deps.Graphs.Mode(m.maps.ModeGUID); ok {
			for _, entry := range mode.Teams {
				if entry.Team == team && entry.Heroes.Class == "STUGameModeAvailableHeroesSpecific" {
					return append([]uint64{}, entry.Heroes.Heroes...)
				}
			}
		}
	}
	if team == 0 {
		return slices.Clone(m.waves.host.Heroes)
	}
	return nil
}

// waveRun is a mission as the match plays it.
type waveRun struct {
	mission archives.Mission
	host    archives.Host // the mission's mode: its team, stages and controller
	// told are the players whose pick the mode graph has been told (guidname.MessageTeamPick); started: the graph's start rule is set.
	told    map[*Player]bool
	started bool
	begun   bool // the objective graph was sent guidname.MessageMissionStart
	beginAt optionalFloat
	// survived is the last phase stepObjective completed (-1 none)
	survived int
	lineupAt optionalFloat // when the line-up's pick time began: the movie's end (stepPickTimer)
	skip     skipVote      // the opening movie's (lineup.go)
	outroAt  optionalFloat // when the line-up's outro began (lineupOutro)
	// spawning is the one spawn service every mission's graphs run (pve_spawning.go), legacy its old-form requests
	// (spawnlegacy.go); both are empty for a mission whose graphs hold no spawning state.
	spawning pveSpawning
	legacy   []*legacyJob
	// directors are the directors the encounter runtime runs by their graphs (encounter.go, directorGraph), started on the
	// mission's first tick after its begin (nil before)
	directors []*directorGraph
	// smartObjects are the smart objects drawn for the match, present or not (smartObjectPresent)
	smartObjects map[int]bool
	// movers are the vehicles' path states the server moves their entities for (retribution35.go, stepPathMovers)
	movers map[moverKey]*pathMover
}

// The mode graph's own start (0x100B pos 31 and 32): it leaves its setup once the team's picks have reached it as the
// controllers' broadcast 0x68E (the PvP controller 0xC90 holds it, n11; the mission's controller 0xF44 has no such node, so the
// server sends it for each player who has a hero) and either four players picked (#8449) or #8613 is set. The server sets #8613
// once every player of the team has picked, so a team of fewer than four plays (INFERRED: what set it in the game is not read;
// 0xC8C n99 sets it for its mode). The setup (stage 2, n216) is also where the opening movie plays (n291 -> n163, the movie
// graph archives.MovieGraph): the picks are told once it is over, so the hero select follows the movie as retail's did.
const (
	startAnyway = 8613
)

// optionalFloat is a time that may be unset.
type optionalFloat = optional[float64]

// npc reports whether the player plays a hero no player can pick (a mission unit, Deps.Spawnable). Such a body is shown as the
// training bots' are, alone: the player entity, card, team list entry and possession of a hero the hero select does not have
// failed on the clients, which drew none of the mission's units (live, 2026-10-28; which part failed is not read).
func (p *Player) npc() bool {
	_, playable := p.m.deps.Heroes.Get(p.hero.GUID)
	return p.bot != nil && !playable
}

// startWaves sets up the mission of a match of a mission's mode, from its queue card: its waves, and the heroes it offers (an
// All Heroes card offers every hero, the story the map's list for the mode).
func (m *Match) startWaves() {
	host, ok := archives.HostOf(m.maps.ModeGUID)
	if !ok {
		return
	}
	mission := host.Of(m.card)
	m.waves = &waveRun{mission: mission, host: host, told: map[*Player]bool{}, survived: -1}
	m.logf("mission %X: difficulty %d, all heroes %v", m.maps.ModeGUID, mission.Difficulty, mission.AllHeroes)
}

// stepWaves plays the mission's waves for the tick (the package comment of this file says how).
func (m *Match) stepWaves() {
	w := m.waves
	if w == nil {
		return
	}
	m.stepSkipVote(&w.skip) // the ending comic plays after the match is over: its vote counts then too
	m.stepLineupHide()
	if m.over() {
		m.stepDropship() // 0x105C sends the lift-off and the win at one time (n78, n98 -> n3): the ship flies after it
		return
	}
	if m.stage() == m.playStage()+1 { // the mode graph's last stage (0x100B's game over 0x71B, n295 and n98): it names no team (nameMissionWinner)
		m.endByRules(m.now)
		return
	}
	if !m.earlier() || m.worldSent || m.mode == nil {
		m.stepPickTimer(w)
		m.tellPicks(w) // in the hero select too: the picks end it
		m.spawnLineup()
	}
	if !m.playing() {
		return
	}
	m.stepDowned()
	players, alive := m.missionPlayers()
	if players > 0 && alive == 0 && m.mode == nil { // with its graph, the graph's own count ends it (0x100B n18, n19)
		m.endMission(1)
		return
	}
	if m.mode == nil && !w.begun {
		w.begun = true
	}
	if m.stage() >= m.playStage() && !w.begun {
		if !w.beginAt.IsSet() {
			w.beginAt.Set(m.now + 1) // after the objective graph's own entries (0x105C n4, n70 find its targets)
		} else if m.now >= w.beginAt.Get() {
			w.begun = true
			if w.host.StartMessage {
				m.modeMessage(guidname.MessageMissionStart, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
			}
		}
	}
	m.stepObjective(w)
	if players == 0 || !w.begun {
		return
	}
	m.stepDropship() // round 38
	m.stepDirectorGraphs(w)
	m.stepPathMovers(w)
	m.stepPvESpawning(w)
	m.stepLegacyJobs(w)
	// Older packs without 0x105C use the extraction point. With that graph, n98 -> n3 decides the result.
	if w.host.Encounter && (m.mode == nil || m.mode.Comp.Graphs().Graph(archives.ObjectiveGraph) == nil) &&
		m.livingPlayerNear(archives.Extraction, archives.Reach/3) {
		m.endMission(0)
	}
}

// combatFire is the On Fire rule table of the match's combat: a mission has no On Fire (round 26: retail's portraits never burn there).
func (m *Match) combatFire() *onfire.Rules {
	if m.waves != nil {
		return nil
	}
	return m.fire
}

// modeRules are the ruleset values the mode entity plays with: a mission's card's and the mode record's (archives.Mission.Rules)
// over the match's, on the mode entity alone (its objects' graphs do not read them).
func (m *Match) modeRules() map[int]expr.Value {
	if m.waves == nil {
		return m.rules
	}
	out := make(map[int]expr.Value, len(m.rules)+4)
	for k, v := range m.rules {
		out[k] = v
	}
	for _, key := range append(slices.Clone(m.waves.host.ModeValues), m.waves.mission.Rules...) {
		out[key] = true
	}
	return out
}

// missionHost is the mode's world's answers in a mission, nil in any other match.
func (m *Match) missionHost() modescript.Mission {
	if m.waves == nil {
		return nil
	}
	return missionFacts{m}
}

func (m *Match) junkensteinMode() bool {
	const endlessMode = guidname.TypeMode | 0x2A
	return m.maps.ModeGUID == guidname.ModeJunkensteinsRevenge || m.maps.ModeGUID == endlessMode
}

// The start of Junkenstein's Revenge: 0xC8C n6 counts the picks the players' controllers hold (0x68E) and starts its countdown
// and its opening narration (n259 -> n77) at the mode's team size, or once 0x6C2 set #8613 (n98, n99). No graph sends 0x6C2.
const startWithPicks = 0x02400000000006C2

// pickingDefenders is how many players the controllers' 0xCA2 n6 is told the team has. With four it boots the one who does not pick (n9
// 50 s, n10 10 s with a warning, n7). The server's own rule (the owner's, 2026-12-30): two and three count as four, so that one idle player
// does not hold the start. A player alone is never booted.
func (m *Match) pickingDefenders(team int) int {
	n := 0
	for _, p := range m.players {
		if p.bot == nil && !p.gone && !p.spectator() && (modeFacts{m}).teamOf(p) == team {
			n++
		}
	}
	if n > 1 {
		return max(n, 4)
	}
	return n
}

// stepDefenderPicks sends 0x6C2 once every player picked, so a team of fewer than four plays (INFERRED: the game had four players).
func (m *Match) stepDefenderPicks() {
	r := m.modePlay.mode
	if r == nil || !m.worldSent || !m.junkensteinMode() || !r.Raised(guidname.MessageAssembling) {
		return
	}
	if v := r.Inst.FindVar(expr.InstanceScope, startAnyway, false); v != nil && expr.Truthy(v.Value()) {
		return
	}
	picked := map[uint32]bool{}
	for _, d := range r.Held() {
		if d.Message == guidname.MessageTeamPick {
			picked[d.Sender] = true
		}
	}
	waiting := slices.ContainsFunc(m.players, func(p *Player) bool {
		return p.bot == nil && !p.gone && !p.spectator() && !picked[p.entity]
	})
	if len(picked) > 0 && !waiting {
		m.modeMessage(startWithPicks, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	}
}

func (h modeFacts) ModeDifficulty() (uint64, bool) {
	if !h.m.junkensteinMode() {
		return 0, false
	}
	if deps := h.m.deps; deps != nil && deps.Graphs != nil {
		if id, present := deps.Graphs.Premade().CardDifficulty(h.m.card); present {
			return id, id != 0
		}
	}
	// Older graph data did not store the card's m_difficultyID.
	switch h.m.card {
	case guidname.TypeCard | 0x3C, guidname.TypeCard | 0x43:
		return guidname.IdentifierDifficultyNormal, true
	case guidname.TypeCard | 0x3D, guidname.TypeCard | 0x44:
		return guidname.IdentifierDifficultyHard, true
	case guidname.TypeCard | 0x4A, guidname.TypeCard | 0x49,
		guidname.TypeCard | 0x16B, guidname.TypeCard | 0x16C, guidname.TypeCard | 0x16D,
		guidname.TypeCard | 0x16E, guidname.TypeCard | 0x16F, guidname.TypeCard | 0x170:
		return guidname.IdentifierDifficultyExpert, true
	case guidname.TypeCard | 0x3E, guidname.TypeCard | 0x45:
		return guidname.IdentifierDifficultyLegendary, true
	}
	return 0, false
}

// missionModeStarted sets up a mission's mode entity: its ruleset values (archives.Mission.Rules) and the launches it leaves out.
func (m *Match) missionModeStarted(r *modescript.Runner) {
	if m.waves == nil {
		return
	}
	if m.auditing() {
		r.Comp.Ran = m.auditLaunch
	}
	r.Comp.SkipLaunch = func(graph int) bool { return graph == summaryGraph }
}

// missionMovieGraph is the mission's opening movie.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
const missionMovieGraph = archives.MovieGraph

// missionFacts are the answers the mode's world asks of a mission (modescript.Mission).
type missionFacts struct{ m *Match }

var _ modescript.Mission = missionFacts{}

// Difficulty is the mission's difficulty identifier.
func (h missionFacts) Difficulty() (uint64, bool) {
	if h.m.waves == nil {
		return 0, false
	}
	return h.m.waves.mission.Identifier(), true
}

// StarThresholds are the mission's star thresholds (archives.StarThresholds), none outside a mission.
func (h missionFacts) StarThresholds(difficulty uint64) []float64 {
	if h.m.waves == nil {
		return nil
	}
	return archives.StarThresholds(difficulty)
}

// stepObjective completes the objective graph's "survive" phases where the mission's code did (INFERRED): the breach's once the
// graph's own charge is full and the terrace's once its director (the one 0x1297 disables with 0x9E5) begins its last entry,
// whose line is the pilot's landing call 0xA19 and whose message 0xA4A the players' 0xF43 takes (guidname.MessageSurvived, which
// 0x1427 takes). The rendezvous and the dropship are their graphs' own counts of the players in their zones' areas (the mode's
// STUConfigVarIsPointInArea on the map's boxes): 0x14DA completes when every living player is in the area of the entity tagged
// 0x55D (n0 -> n6 against #10088) or #14388 s after the first came in (n12 -> n1); 0x1457 the same for 0x53C (n20, n6).
func (m *Match) stepObjective(w *waveRun) {
	if m.mode == nil || !w.begun {
		return
	}
	inst := m.mode.Comp.Running(archives.ObjectiveGraph)
	if inst == nil {
		return
	}
	phase := m.objectivePhase(w)
	var message uint64
	switch phase {
	case archives.PhaseArming:
		if v := inst.FindVar(expr.InstanceScope, archives.ChargeVar, false); v != nil && expr.ToFloat(v.Value(), 0) >= archives.ChargeFull {
			message = guidname.MessageSurvived
		}
	}
	// archives.PhaseDropship: 0x1457 counts the players in its zone itself (n20, n6), sets #13988e and completes (n13, n14), so
	// that 0x105C's phase end sends the lift-off 0xA18 (n78, n79) and its own end wins (n98 -> n3).
	if message != 0 && w.survived != phase {
		w.survived = phase
		m.logf("mission phase %d done", phase)
		m.modeMessage(message, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	}
}

// objectivePhase is the objective graph's phase (#13601 of 0x105C), -1 before it runs.
func (m *Match) objectivePhase(w *waveRun) int {
	if m.mode == nil || !w.begun {
		return -1
	}
	inst := m.mode.Comp.Running(archives.ObjectiveGraph)
	if inst == nil {
		return -1
	}
	if v := inst.FindVar(expr.InstanceScope, archives.PhaseVar, false); v != nil && v.Value() != nil {
		return expr.Int(v.Value())
	}
	return -1
}

// livingPlayerNear reports whether a living player of team 0 stands within reach metres (across) of the point.
func (m *Match) livingPlayerNear(at [3]float64, reach float64) bool {
	for _, p := range m.players {
		if p.bot == nil && !p.gone && p.team == 0 && p.hasBody && !m.combat.IsDead(p) && across(p.feet(), at) <= reach {
			return true
		}
	}
	return false
}

// tellPicks tells the mode graph the start rule and each player's pick, once (the constants above).
func (m *Match) tellPicks(w *waveRun) {
	if m.mode == nil || m.stage() < m.playStage()-1 || m.mode.Comp.Running(archives.MovieGraph) != nil {
		return
	}
	if m.earlier() && m.stage() == m.playStage()-1 && !m.lineupAcceptsPicks() {
		return
	}
	waiting := 0
	for _, p := range m.players {
		if p.bot != nil || p.gone || p.spectator() || p.team != 0 || w.told[p] {
			continue
		}
		if m.earlier() && p.stepsDone < 4 || !p.hasBody && !p.picked.IsSet() {
			waiting++
			continue
		}
		w.told[p] = true
		m.modeMessage(guidname.MessageTeamPick, &runtime.Params{ByID: map[int]expr.Value{}}, p.entity)
	}
	if !w.started && waiting == 0 && len(w.told) > 0 {
		w.started = true
		inst := m.mode.StageInstance()
		v := inst.FindVar(expr.InstanceScope, startAnyway, true)
		before := v.Value()
		v.SetBase(true)
		inst.Changed(v, before)
	}
}

// missionPlayers counts the players of team 0 with a body and those of them alive.
func (m *Match) missionPlayers() (players, alive int) {
	for _, p := range m.players {
		if p.bot != nil || p.gone || p.team != 0 {
			continue
		}
		if !p.hasBody {
			continue // not in the mission yet
		}
		players++
		if !m.combat.IsDead(p) {
			alive++
		}
	}
	return players, alive
}

// playersCentre is the centre of the living players of team 0; the fallback when there is none.
func (m *Match) playersCentre(fallback [3]float64) [3]float64 {
	var centre [3]float64
	n := 0.0
	for _, p := range m.players {
		if p.bot == nil && !p.gone && p.team == 0 && p.hasBody {
			f := p.feet()
			centre[0], centre[1], centre[2] = centre[0]+f[0], centre[1]+f[1], centre[2]+f[2]
			n++
		}
	}
	if n == 0 {
		return fallback
	}
	return [3]float64{centre[0] / n, centre[1] / n, centre[2] / n}
}

func across(a, b [3]float64) float64 { return math.Hypot(a[0]-b[0], a[2]-b[2]) }

// nameMissionWinner names the winner of a mission whose mode graph ended it: the mode graph's #8617, which its 0x71B entry takes
// from the message's success parameter 0x3AE (0x100B n95; 0x105C n3 sends it true as the players leave in the dropship, n100
// false), true for the players (team 0), false for the Talon side. DATA for the flow; a mission's graph names no team itself.
func (m *Match) nameMissionWinner() {
	if m.waves == nil || m.winner.IsSet() {
		return
	}
	// the instance that keeps the stage keeps the result too: 0x100B's own, Storm Rising's common script 0x197B (its 0x71B entry
	// n73 into #8617, read by n99 and n193)
	inst := m.mode.StageInstance()
	if v := inst.FindVar(expr.InstanceScope, archives.SuccessVar, false); v != nil && v.Value() != nil {
		m.winner.Set(map[bool]int{true: 0, false: 1}[expr.Truthy(v.Value())])
	}
}

// endMission ends the match with the team as the winner, as a mode graph's game over does.
func (m *Match) endMission(winner int) {
	if m.over() {
		return
	}
	m.winner.Set(winner)
	m.logf("the mission is over: %s", teamOrDraw(winner))
	m.endByRules(m.now)
}

// missionDamage counts the mission's board stats of a hit the combat does not (guidname.StatDamageToTalonSpecials, guidname.StatDamageToSpecials): the damage a
// player deals to a special unit. The damage a player takes is the combat's Damage Taken event (6), which adds to both
// guidname.StatDamageTaken and its copy guidname.StatDamageTaken61C (MEASURED, stat assets: event 6's counter and the total over it).
func (m *Match) missionDamage(shooter combat.Combatant, target combat.Target, dealt float64) {
	if m.waves == nil {
		return
	}
	if p, ok := shooter.(*Player); ok && p.bot == nil && m.madeUnit(target) != nil && archives.Special(m.madeUnit(target).Hero) {
		p.Stats().Add(guidname.StatDamageToTalonSpecials, dealt)
		p.Stats().Add(guidname.StatDamageToSpecials, dealt)
	}
}

// madeUnit is the made body a hit lands on when it is a unit's (a body of team 1, a made controller's pawn: nodes.Making with
// a roster entry or an AI hero); nil for any other target.
func (m *Match) madeUnit(target combat.Target) *entities.Entity {
	if !target.Pet || m.made == nil {
		return nil
	}
	e := m.made.Get(target.Entity)
	if e == nil || !e.Body || m.madeTeam(e) != 1 {
		return nil
	}
	if _, controlled := m.made.ControllerOf(e.ID); !controlled {
		return nil
	}
	return e
}

// missionScale is the mission's rule on a hit: a made unit's shot on a player through its DPS family. The challenges are the graphs': Surgical Strike's filter on a volley's hit (combat.onlyCriticalsCode, from
// the units' 0x2535 n9), Close Quarters' invincibility of a unit no player's or pet's 4 m search finds (0xF45 n168 -> n167,
// n171 play 0x254B, whose n6 stacks the unit's #28869; 0x2535 n5 holds it invincible without it, n20), Sympathy Gains' heal
// (0x2535 n82 broadcasts 0x1801, n59 -> n62 heals the others).
func (m *Match) missionScale(shooter combat.Combatant, target combat.Target, amount float64, critical bool) float64 {
	if m.waves == nil {
		return amount
	}
	unit, _ := target.Player.(*Player)
	if gun, made := shooter.(*madeGun); made && unit != nil && gun.Team() != unit.team {
		// a made unit's shot on a player passes through its DPS family (AIJoinDPSFamily, AIScaleDesiredDPS, AIDPSFalloffCurve)
		if family := m.unitDPSFamily(gun.e.ID); family != 0 {
			return m.unitDPSDamage(gun.e.ID, unit, family, amount)
		}
	}
	return amount
}
