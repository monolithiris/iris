// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/onfire"
	"slices"
	"strings"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/pools"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/vec"
)

// wireStatuses gives a statescript the reach the statuses take: its PlayScript launches, its auras and its target
// searches (the settings can turn each off), the On Fire points of its scored events, and combat's holds for its
// StateInvincible and StateUnkillable states.
func (m *Match) wireStatuses(script *driver.BodyScript) {
	if script == nil {
		return
	}
	s := m.deps.Settings
	if !s.NoPlayScript {
		script.World.Launches = m.launchTarget
	}
	if !s.NoAuras {
		script.World.Auras = m.componentOf
	}
	if !s.NoTargetSearch {
		script.World.Search, script.World.Distances = m.searchTargets, m.measureTargets
		script.World.Wave = m.waveFrame
	}
	script.World.FilteredRay = m.rayEntities
	script.World.Areas = m.inArea
	script.World.Blasts, script.World.PropShots = m.blastProps, m.shootProps // the physics states (props.go)
	script.World.Strikes = m.strikeProps
	script.World.Scored = m.scoreFire
	script.World.TeleportOther = m.teleportOther
	script.World.MarkerPlace = m.markerPlace
	script.World.Broadcasts = func(message uint64, params *runtime.Params, sender uint32) {
		objectHost{m}.Broadcast(nil, message, params, sender) // the map's objects and the mode's run
		m.broadcastToBodies(message, params, sender)
	}
	script.World.Others, script.World.Extra = m.othersOf, m.otherVar
	script.World.BodyPools = m.bodyPools
	script.World.Invincible = m.combat.SetInvincible
	script.World.Unkillable = m.combat.SetUnkillable
	script.World.Pushed, script.World.Linked = m.combat.RecordPush, m.combat.EffectLink
	script.World.Stat = m.trackStat
	script.World.StatEvent = m.statEvent
	script.World.TeamIndex = m.setTeamIndex
	script.World.Orders = m.takeOrder
	script.World.Criterion = m.criteria.hold
	script.World.AFK = afkWorld{m}
}

// broadcastToBodies gives a body's ActionBroadcastGameMessage to the statescripts of the match's bodies too (the sender's own
// among them, as the mode's broadcast reaches its sender: modescript.World.Broadcast), and to the made entities': the action
// sends to every entity (nodes.broadcastMessage). It reached only the map's objects and the mode before, so the challenge
// Sympathy Gains never healed: a struck unit's 0x2535 broadcasts 0x1801 (n81 on 0x11 -> n83 #34923 -> n85 -> n84 -> n82) and
// every other unit's 0x2535 heals itself from it (n59 -> n64 sender is not the owner -> n86 -> n61 -> n62). DATA, a census of
// the graph cache: of the messages a body's graphs broadcast, two are heard by a body's graphs, 0x1801 (0x2535 to 0x2535) and
// 0x307 (the communication 0x686 n21 to the hero graph 0x5AD n18).
func (m *Match) broadcastToBodies(message uint64, params *runtime.Params, sender uint32) {
	for _, entity := range m.listeners() {
		if entity == GameModeEntity {
			continue // the mode has had it (objectHost.Broadcast)
		}
		if script := m.scriptOf(entity); script != nil {
			m.bodyTold(script, func() { script.Comp.SendMessage(message, params, sender) })
		}
	}
	if m.made == nil {
		return
	}
	for _, e := range m.made.Entities() {
		if script := e.Script(); script != nil {
			m.bodyTold(script, func() { script.Comp.SendMessage(message, params, sender) })
		}
	}
}

// statEvent is a stat event a graph raised for a player's entity, primary body or controlled body. Its
// amount goes on the player's On Fire by the game's table (onfire.Table: the capture point's 17 and 18, the payload's 22 to 24,
// an objective's defense 42) and is raised on the player's record (stats.Record.Event: every stat that counts the event, the
// counter, its bests and the board's total, 44 the Objective Time and 46 the Objective Kills; the time on a point or by a
// payload, 17, 22, 41 and 42, also as the Objective Time once a tick, which marks the player on the objective for an
// objective kill: stats.Record.ObjectiveTime). False for any other entity.
func (m *Match) statEvent(entity uint32, event int, amount float64) bool {
	for _, p := range m.players {
		if p.gone || (p.entity != entity && (!p.hasBody || p.body != entity && !p.Drives(entity))) {
			continue
		}
		m.combat.Award(p, onfire.Earned{Event: event, Amount: amount})
		if p.stats != nil {
			p.stats.Event(event, amount)
			if stats.ObjectiveEvent(event) {
				p.stats.ObjectiveTime(m.tick, amount)
				if amount > 0 {
					m.afkCombatActivity(p)
				}
			}
		}
		return true
	}
	return false
}

// trackStat adds to a stat of the player whose body or own entity the entity is, or whose made entity it is (a graph's TrackStat);
// false for any other. A made entity's stat is its master's (the maker's player, entities.Set.MakeEntity), as its scored
// events are (scoreFire) and its packages' credit (combat.creditOf). MEASURED (d36 graph cache): the barriers' and the turret's
// graphs 0x96, 0xFC, 0xBD8, 0x1A2A, 0xEE4, 0x156C and 0x18E and the mine's 0x57, which run on the made entity, hold 13 TrackStat nodes, for variable 27
// (the player that played the graph on it) and 392 (the attacker of the damage message, 0x188), which may be a made entity
// itself. HYPOTHESIS (gap-graph-damage): the client's board counts a made entity's stat on its master's (no client reader of TrackStat is read);
// refuted by a board where a turret's kills count on no one.
func (m *Match) trackStat(entity uint32, stat uint64, amount float64, secondary bool) bool {
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Master != 0 {
			entity = e.Master
		}
	}
	for _, p := range m.players {
		if !p.gone && p.stats != nil && (p.entity == entity || (p.hasBody && p.body == entity)) {
			if secondary {
				p.stats.AddSecondary(stat, amount)
			} else {
				p.stats.Add(stat, amount)
			}
			return true
		}
	}
	return false
}

// scoreFire puts a graph's scored event's points on the On Fire of the player the target is: their body or their own
// entity, or a made entity whose master they are.
func (m *Match) scoreFire(target uint32, event uint64, points float64) {
	if m.made != nil {
		if e := m.made.Get(target); e != nil && e.Master != 0 {
			target = e.Master
		}
	}
	for _, p := range m.players {
		if !p.gone && (p.entity == target || (p.hasBody && p.body == target)) {
			m.combat.Score(p, event, points)
			m.chargeUltimate(p, points)
			return
		}
	}
}

// chargeUltimate tells the player's body a scored event's points as the ultimate charge graph's own message (message.ult_charge
// with its amount), which 0x0B8B n20 takes into v499 and n19 adds times the rule 9532 while no ultimate runs (n11) and the
// charging is on (n18), within the cost, as it adds what other graphs send it the same way (0B9E, 006B, 1688, 157F among
// others). After commit 051b82d5 (match/ledger.go, its progress record). HYPOTHESIS
// (gap-ultimate-charge): every identifier of the scored event is charge besides its On Fire points (the identifier asset's
// meaning is not read, and the engine's turn of the event into the message is server-only); refuted by a scored event whose
// charge a retail recording does not show.
//
// The charge goes to the body the player's controls drive (Player.steered), as FillUltimate's does: a pet they pilot (Echo's
// Duplicate copy, whose 0x1544 n185 multiplies every rise of its own #342e and whose meter her HUD shows) charges, as it does
// from its own damage (0x0B8B's damage-dealt entry, message 0x12, on the copy's script); the parked body, whose ultimate runs, would drop it (0x0B8B n243, #842e).
func (m *Match) chargeUltimate(p *Player, points float64) {
	if !(points > 0) {
		return
	}
	_, script := p.steered()
	if script == nil {
		return
	}
	message, amount := m.deps.Names.UltCharge()
	script.Comp.SendMessage(message, &runtime.Params{ByID: map[int]expr.Value{amount: expr.F32(points)}}, script.Comp.Entity)
}

// statusesOf is the made entities' share of the same reach.
func (m *Match) statusesOf(cfg *entities.Config) {
	s := m.deps.Settings
	if !s.NoPlayScript {
		cfg.Launches = m.launchTarget
	}
	if !s.NoAuras {
		cfg.Auras = m.componentOf
	}
	if !s.NoTargetSearch {
		cfg.Search, cfg.Distances = m.searchTargets, m.measureTargets
	}
	cfg.Scored = m.scoreFire
	cfg.Stat = m.trackStat
	cfg.TeamIndex = m.setTeamIndex
	cfg.Orders = m.takeOrder
	cfg.Modify = m.combat.Modify
	cfg.Invincible, cfg.Unkillable = m.combat.SetInvincible, m.combat.SetUnkillable
	cfg.Pushed, cfg.Linked = m.combat.RecordPush, m.combat.EffectLink
	cfg.Blasts, cfg.PropShots = m.blastProps, m.shootProps // the physics states (props.go)
	cfg.Strikes = m.strikeProps
	cfg.AFK = afkWorld{m}.ResetAFKTimer
}

// wireDamage gives a hero's body the combat's Modify: what its ModifyHealth states give.
func (m *Match) wireDamage(script *driver.BodyScript) {
	if script != nil {
		script.World.Modify = m.combat.Modify
		script.World.SkipsKillCam = m.combat.SkipsKillCam
		script.World.KillCamReplay = m.combat.KillCamReplay
		// The pools of a HealthPool state outside graph 0033, an ability's or a form's, lie on top of the others while the state is
		// on. Graph 0033 has the hero's normal pools, which combat keeps already.
		script.World.PoolBegin = func(s *runtime.State, pool nodes.Pool) {
			if s.Inst.Graph.Index != pools.BodyGraph {
				m.combat.BeginPool(s.Inst.Comp.Entity, s, pool)
			}
		}
		script.World.PoolEnd = func(s *runtime.State) { m.combat.EndPool(s.Inst.Comp.Entity, s) }
		script.World.PoolLeft = func(s *runtime.State) (float64, uint64, bool) {
			return m.combat.PoolLeft(s.Inst.Comp.Entity, s, data.Int(s.Node.Fields[stuname.M_healthType]))
		}
	}
}

// componentOf is the statescript component the match runs for an entity (scriptOf), a training bot's for its statuses
// (statusHost), a running map object's (0x0B31 pos 8 plays a graph of the EMP's effect on a pad it found); nil for an
// entity without one.
// othersOf is the component whose variables a body's graphs read for another entity (driver.BodyWorld.Others): componentOf's,
// and the mode entity's statescript for the game mode's settings (STUConfigVarGetMasterEntity answers the mode entity): from main
// (driver.BodyWorld.ModeVar, match.modeVar), the tutorial's ability graphs read the mode's locks 0x171C.. there (0x255 n34).
func (m *Match) othersOf(entity uint32) *runtime.Component {
	if m.mode != nil && entity == m.modeSettings() {
		return m.mode.Comp
	}
	return m.componentOf(entity)
}

func (m *Match) componentOf(entity uint32) *runtime.Component {
	if s := m.scriptOf(entity); s != nil && !s.Retired() {
		return s.Comp
	}
	for _, b := range m.bots {
		if b.Entity == entity {
			if g := m.statusHost(b); g != nil {
				return g.script.Comp
			}
		}
	}
	if m.objects != nil {
		if r := m.objects.Runner(entity); r != nil && !r.Gone {
			return r.Comp
		}
	}
	return m.revivedComponent(entity)
}

// inArea implements nodes.AreaWorld: whether a body is inside the boxes of a placed entity's area, by the point zoneHeight
// above its feet. Not known without facts of the body, or for an area without boxes.
func (m *Match) inArea(entity, area uint32) (in, known bool) {
	w := searchWorld{m}
	facts, ok := w.Facts(entity)
	boxes := w.Volume(area)
	if !ok || len(boxes) == 0 {
		return false, false
	}
	point := facts.Position
	point[1] += zoneHeight
	return graph.ContainedIn(boxes, point), true
}

// searchTargets is a TrackTargets state's search in the match. A search a player's own body runs in one of his commands is run on
// his client's view (searchView). CODE: the client's scan builds its shape and then opens the rewind scope the
// mover's step opens (the time object beside the step's, into the scope, closed
// by) before its query, so it finds the others where it drew them for the command, not where they are now.
func (m *Match) searchTargets(s *runtime.State) (found []uint32) {
	run := func() { found = query.SearchOf(searchWorld{m}, s) }
	if p, tick, ok := m.searchView(s); ok {
		m.logSearch(p, s, tick, func() { p.EvaluateAsSeen(tick, run) })
		if len(found) == 0 {
			m.noteSeenMiss(p, s, tick)
		}
		return found
	}
	run()
	return found
}

// searchNotes are the verdicts of one search's candidates for the search log (logSearch).
type searchNotes struct {
	self   uint32
	centre [3]float64
	radius float64
	lines  []string
}

// searchNoteReach is how far (m) beyond a search's radius a candidate is still logged.
const searchNoteReach = 3.0

// SearchNotes implements query.SearchNoter: the verdicts go to the search log's notes while it runs one (logSearch).
func (w searchWorld) SearchNotes(centre [3]float64, radius float64) func(query.Facts, float64, string) {
	n := w.m.searchNotes
	if n == nil {
		return nil
	}
	n.centre, n.radius = centre, radius
	return func(c query.Facts, distance float64, verdict string) {
		if c.Entity == n.self || distance > radius+searchNoteReach {
			return
		}
		n.lines = append(n.lines, fmt.Sprintf("%08X at (%.3f, %.3f, %.3f) radius %.3f height %.3f gap %.3f: %s",
			c.Entity, c.Position[0], c.Position[1], c.Position[2], c.Radius, c.Height, distance, verdict))
	}
}

// logSearch runs a search a player's own command runs (run) and, with the shot log on (OW174_SHOT_LOG), logs one line for a
// TrackTargets state: its command frame, the view tick, the shape's centre and radius, and each candidate within
// searchNoteReach of it with its place, size, gap and verdict (query.SearchNoter). It is how a catch the client made and the
// server did not (Roadhog's hook, 0x1C8 n17 around the head #431) is held against the client's drawing.
func (m *Match) logSearch(p *Player, s *runtime.State, viewTick float64, run func()) {
	if s.Node == nil || s.Node.Class != "STUStatescriptStateTrackTargets" || m.deps.Settings.Body.Get(bodyscript.EnvShotLog, "off") != "on" {
		run()
		return
	}
	notes := &searchNotes{self: p.body}
	saved := m.searchNotes
	m.searchNotes = notes
	run()
	m.searchNotes = saved
	frame := int64(-1)
	if p.lastCommand != nil {
		frame = int64(p.lastCommand.Frame)
	}
	graph := 0
	if s.Inst != nil && s.Inst.Graph != nil {
		graph = s.Inst.Graph.Index
	}
	m.logf("%s's search (graph %X n%d) command frame %d, match tick %d, seen tick %.2f: centre (%.3f, %.3f, %.3f) radius %.3f; %s",
		p.name, graph, s.Node.Pos, frame, m.tick, viewTick, notes.centre[0], notes.centre[1], notes.centre[2], notes.radius,
		strings.Join(append(notes.lines, fmt.Sprintf("%d near", len(notes.lines))), "; "))
}

// seenMissEvery is the fewest match ticks between two of a player's seen-miss lines (noteSeenMiss): about 2 s.
const seenMissEvery = 125

// noteSeenMiss logs a search a player's own command ran that found nothing where its client drew the others but finds someone
// where they stand now: the rewind (seenTime, combat.SeenShift) is the only difference, so the line says what the server
// rewound to. Diagnostic for s32 (Echo's Duplicate finding nobody on the server while her client found Ashe); at most one line
// per player every seenMissEvery ticks, and the second search runs only when a line may go out.
func (m *Match) noteSeenMiss(p *Player, s *runtime.State, viewTick float64) {
	if p.seenMissAt != 0 && m.tick-p.seenMissAt < seenMissEvery {
		return
	}
	now := query.SearchOf(searchWorld{m}, s)
	if len(now) == 0 {
		return
	}
	p.seenMissAt = m.tick
	w := searchWorld{m}
	target := now[0]
	current, _ := w.entityFacts(target)
	var seen query.Facts
	p.EvaluateAsSeen(viewTick, func() { seen, _ = w.Facts(target) })
	shift, shifted := m.combat.SeenShift(p, target, viewTick)
	frame := int64(-1)
	if p.lastCommand != nil {
		frame = int64(p.lastCommand.Frame)
	}
	graph, node := 0, 0
	if s.Inst != nil && s.Inst.Graph != nil {
		graph = s.Inst.Graph.Index
	}
	if s.Node != nil {
		node = s.Node.Pos
	}
	m.logf("%s's search (graph %X n%d) found nobody where the client drew them but finds %08X now: command frame %d, match tick %d, seen tick %.2f, seen shift %v (known %v), as seen at %.3f, now at %.3f, %d found now",
		p.name, graph, node, target, frame, m.tick, viewTick, shift, shifted, seen.Position, current.Position, len(now))
}

// searchView is the player whose client runs the state's search in the command the server runs now (his body's script, inside
// the command) and the tick his client drew the others at for it (seenTime); false for a search of anything else (a bot's, a made
// entity's, the mode's) or outside a command. A TrackTargets state whose m_rewindTargetsIfPlayerControlled (m_rewindTargetsIfPlayerControlled, config
// +0x21F) is 0 searches the present (rewindsTargets).
func (m *Match) searchView(s *runtime.State) (*Player, float64, bool) {
	if s == nil || s.Inst == nil || s.Inst.Comp == nil || !rewindsTargets(s) {
		return nil, 0, false
	}
	return m.cappedCommandView(s.Inst.Comp.Entity)
}

// rewindTargetsField is TrackTargets' m_rewindTargetsIfPlayerControlled (+0x21F).
const rewindTargetsField = "m_rewindTargetsIfPlayerControlled"

// rewindsTargets says whether a state's search runs on its player's view. CODE, the scan: the flag at the time
// context's r8 is 1, the present time alone (falls through to
// 's one time), unless the controlling player's entity resolved AND +0x21F is set
// , when it is 0 and takes the lag-compensated view times. So a 0 never
// rewinds. 69 nodes hold 0, most of them client-only highlights, some run by both sides (the charge 0x7D n33/n107/n117/n122/
// n155, Mercy's 0xCA n46/n90, ...): the server rewound them all (s157b). Only an explicit 0 counts: an absent field keeps the
// rewind (its default is not read). A Shockwave reads its own flag (+0x1B5) the same way: CODE, its scan sets the
// present-time flag it hands unless the player controller resolved and +0x1B5 is set; all 36
// Shockwave nodes hold 0 (Seismic Slam's 0xB27 n95 among them), so the client never rewinds a wave's search, and the server
// rewound them all. A TrackRay reads its own flag (+0x15A) too: CODE, its cast asks slot 58 (: the flag and
// a player check) and hands the answer to the query slot 59, which takes the player's view query
// only when it is set, else the present one (its casts with a filter asset: runtime.RayQuery.Present). 198 of its 522
// nodes hold 0; the server runs four of them, and only Moira's 0x1007 n81 (server-only, into the impulse n82) meets bodies.
// The other states keep the rewind.
func rewindsTargets(s *runtime.State) bool {
	if s.Node == nil || !rewindFlagged(s.Node.Class) {
		return true
	}
	v := s.Field(rewindTargetsField)
	return v == nil || data.Truthy(v)
}

// rewindFlagged says whether a state class reads its own m_rewindTargetsIfPlayerControlled (rewindsTargets).
func rewindFlagged(class string) bool {
	switch class {
	case "STUStatescriptStateTrackTargets", "STUStatescriptStateShockwave", "STUStatescriptStateTrackRay":
		return true
	}
	return false
}

// inCommandView runs f on the view of the client that runs the entity's script in the command the server runs now, no further back
// than the rewind cap (cappedCommandView: f is a cast's or a ray's hit test), else on the present.
func (m *Match) inCommandView(entity uint32, f func()) {
	if p, tick, ok := m.cappedCommandView(entity); ok {
		p.EvaluateAsSeen(tick, f)
		return
	}
	f()
}

// commandView is the player whose body, or the pet he drives, is the entity and whose command the server runs now, and the tick his
// client drew the others at for it (seenTime): the whole claim, what the graph's own place reads use (seenFacts), so a flight
// aimed from them (Mercy's Guardian Angel, 0x6E n118) stays on the one her client predicted.
func (m *Match) commandView(entity uint32) (*Player, float64, bool) {
	for _, p := range m.players {
		if p.bot == nil && !p.gone && p.hasBody && (p.body == entity || p.Drives(entity)) && p.inCommand && p.lastCommand != nil {
			return p, seenTime(*p.lastCommand, p.quanta), true
		}
	}
	return nil, 0, false
}

// cappedCommandView is commandView no further back than the rewind cap (cappedSeenTime): what the command's searches, rays and
// casts test the others at, as they hit or pick. The place reads keep the whole claim (review of #415: capped, Mercy's Guardian
// Angel destination #431 went 0.35 to 0.83 m off her client's at a 300 ms claim).
func (m *Match) cappedCommandView(entity uint32) (*Player, float64, bool) {
	p, _, ok := m.commandView(entity)
	if !ok {
		return nil, 0, false
	}
	return p, m.cappedSeenTime(*p.lastCommand, p.quanta), true
}

// waveFrame is where a ticked Shockwave runs in the match.
func (m *Match) waveFrame(s *runtime.State) (nodes.WaveFrame, bool) {
	world := searchWorld{m}
	origin, axis, cone, ok := query.WaveFrameOf(world, s)
	if !ok {
		return nodes.WaveFrame{}, false
	}
	return nodes.WaveFrame{Origin: origin, Axis: axis, Cone: cone, Ground: world.Ground}, true
}

// measureTargets are the distances of the entities a TrackTargets state has listed.
func (m *Match) measureTargets(s *runtime.State, targets []uint32) (out []float64) {
	run := func() { out = query.DistancesOf(searchWorld{m}, s, targets) }
	if p, tick, ok := m.searchView(s); ok {
		p.EvaluateAsSeen(tick, run)
		return out
	}
	run()
	return out
}

// searchWorld is what the target searches see of the match: the players' bodies, the training bots, the made entities, and
// the map objects whose kind bits are known.
type searchWorld struct{ m *Match }

var (
	_ query.World   = searchWorld{}
	_ query.Volumes = searchWorld{}
)

// Volume are the boxes of the area a placed entity names (graph.Store.Volume), which STUConfigVarIsPointInArea asks for.
// The searches themselves find no placed entity yet.
func (w searchWorld) Volume(entity uint32) []graph.Box {
	if w.m.deps.Graphs == nil {
		return nil
	}
	return w.m.deps.Graphs.Volume(w.m.maps.MapGUID, entity)
}

// knownTags marks a body's tags as known in full (query.Facts.Tags non-nil): its definition's (Comms.Tags) and those its
// graphs hold on it now (heldTags) are all a body carries, so a filter's tag lists test it as the client's tag test does
// . fx16: with the body's tags unknown, Death Blossom's barrier list (0x44 n78, kinds 0x40 with any of tag
// 0x3A) took the enemy heroes too, and its 170/s barrier damage (n79, on #1184) ran beside the 5/s volley of 34 (aura 0x45
// n0) that is the heroes' share: 343/s instead of 170.
func knownTags(tags []uint64) []uint64 {
	if tags == nil {
		return []uint64{}
	}
	return tags
}

// Facts are an entity's facts for a search: a body's, a made entity's, a map object's, and a map point's (pointFacts: a search
// may be around a marker) or any running map object's place (objectPlace). Only the first three are candidates (entityFacts).
func (w searchWorld) Facts(entity uint32) (query.Facts, bool) {
	if f, ok := w.entityFacts(entity); ok {
		return w.asSeen(f), true
	}
	if f, ok := w.teamObjectFacts(entity); ok {
		return f, true
	}
	if f, ok := w.objectPlace(entity); ok {
		return f, true
	}
	if entity == GameModeEntity {
		return modeEntityFacts, true
	}
	return w.pointFacts(entity)
}

// modeEntityFacts are the game mode entity's facts for a search around it: Retribution's rendezvous count 0x14DA n0 searches
// 10000 m round its owner, the mode entity, for the living players in the zone's area. Unanswered, the search had no centre
// and found no one, so the phase never ended by its graph. INFERRED: the mode entity is placed nowhere, so it stands at the
// world's origin, of no team; the 10000 m reach takes the whole map from any place in it.
var modeEntityFacts = query.Facts{Entity: GameModeEntity, Team: query.NoTeam}

// objectPlace is where a running map object stands now (its route's pose for one that moves), for a search around it: Storm Rising's
// arming task 0x1971 searches 4 m round the truck (n7, m_posEntity #13628, the payload tagged 0x70D) for the players to prompt. A map
// object that is no pickup is no candidate (objectFacts), but a search may be around it.
func (w searchWorld) objectPlace(entity uint32) (query.Facts, bool) {
	if w.m.objects == nil {
		return query.Facts{}, false
	}
	r := w.m.objects.Runner(entity)
	if r == nil {
		return query.Facts{}, false
	}
	at, _, _ := r.Pose()
	f := query.Facts{Entity: entity, Position: at, Team: query.NoTeam}
	f.Yaw, f.Pitch = pointAim(r.Turned()) // turned as a map point is (pointFacts)
	return f, true
}

// teamObjectFacts are a running map object a graph gave a team index (setTeamIndex) as an asker and a team sees it, where
// objectFacts knows nothing of it (its kind bits are not known: any object but a pad): its place, that team, and its word with the
// team's bit (objectTeamOf's), which the relation masks of its own searches read. Never a candidate (Candidates asks entityFacts):
// the word holds no kind bits the filters' kind masks could be read against. Without it a Capture the Flag flag (0xCDE n28 gives
// it its team v1777) was an unknown asker and so everyone's enemy: its tracker of the other team (n6, m_requiresRelativeBitmask 2)
// took its own team's heroes for the pickup aura 0x27D, and the dropped state's of its own team (n18, bit 1) none for the return
// aura 0x27F; touching your own dropped flag picked it up and, beside your base, captured it (Captured 481E for Cleanup Duty 24AC,
// live 2026-11-21 17:34:16).
func (w searchWorld) teamObjectFacts(entity uint32) (query.Facts, bool) {
	m := w.m
	if m.objects == nil {
		return query.Facts{}, false
	}
	team, given := m.objectTeam(entity)
	r := m.objects.Runner(entity)
	if !given || r == nil || r.Gone {
		return query.Facts{}, false
	}
	word, known := (madeHost{m}).TeamWord(team)
	if !known {
		return query.Facts{}, false
	}
	at, _, _ := r.Pose()
	yaw, pitch := pointAim(r.Turned())
	return query.Facts{Entity: entity, Position: at, Yaw: yaw, Pitch: pitch, Team: team, Word: m.objectWord(r.Object) | word, WordKnown: true}, true
}

// asSeen is an entity's facts where the client of the view the match evaluates in (Match.seenAt) drew it: shifted by the hit test's
// rewind (combat.SeenShift); unchanged outside such a view and for the viewer's own body.
func (w searchWorld) asSeen(f query.Facts) query.Facts {
	if s := w.m.seenAt; s != nil && f.Entity != s.self {
		if shift, ok := w.m.combat.SeenShift(s.viewer, f.Entity, s.tick); ok {
			f.Position = [3]float64{f.Position[0] + shift[0], f.Position[1] + shift[1], f.Position[2] + shift[2]}
		}
	}
	return f
}

// HealthOf is an entity's restorable health now and its most: what the ranking's STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth reads through the health
// component's slots +0x48 and +0x58. CODE: the component's holds at +0x48 and
// at +0x58, the flagged sums of the three lists (health, armour, shields) now and at most: the parts that are not
// temporary (driver.Pools.FlaggedNow/FlaggedMost, the same slots STUConfigVarGetEntityCombinedRestorableHealth and STUConfigVarGetEntityCombinedMaxRestorableHealth read). A body's come from its
// vitals (bodyPools), a made entity's from its pools (it holds no temporary part: driver.WholePools); false for anything else.
func (w searchWorld) HealthOf(entity uint32) (now, most float64, ok bool) {
	if w.m.combat != nil {
		if p, known := w.m.bodyPools(entity); known {
			now, most = restorable(p)
			return now, most, true
		}
	}
	if made := w.m.made; made != nil { // not madeSet: a ranking makes no set
		if n, m, known := made.Pools(entity); known {
			return n[0] + n[1] + n[2], m[0] + m[1] + m[2], true
		}
	}
	return 0, 0, false
}

// restorable is the health component's slots +0x48 and +0x58 of these pools: the flagged parts of the three lists summed, now
// and at most.
func restorable(p driver.Pools) (now, most float64) {
	return p.FlaggedNow[0] + p.FlaggedNow[1] + p.FlaggedNow[2], p.FlaggedMost[0] + p.FlaggedMost[1] + p.FlaggedMost[2]
}

var _ query.Healths = searchWorld{}

// entityFacts are the facts of an entity a search may find: a body, a made entity or a map object, never a map point.
//
// stanceOf: a body's radius and height are its mover's live stance (mover.StanceHeight), not the definition's numbers. CODE:
// TrackTargets' candidate record takes them from the mover (the stance by the
// crouch flag 2 of +0xD40), whose block the loader raised to fit (mover.rules.loaded): Roadhog's crouch is 1.72 m there,
// 1.25 in his definition. With 1.25 a crouched Roadhog was a 0.7 m ball 0.7 m over his feet, and the hook's head (0x1C8 n17, 0.5 m
// round #431) flying at eye height passed over him where the client caught him (hookmiss).
func (w searchWorld) entityFacts(entity uint32) (query.Facts, bool) {
	if f, ok := w.heroFacts(entity); ok {
		return f, true
	}
	return w.otherFacts(entity)
}

// otherFacts are entityFacts' made entities and map objects, for an entity that is none of heroFacts'.
func (w searchWorld) otherFacts(entity uint32) (query.Facts, bool) {
	if m := w.m; m.made != nil {
		if e := m.made.Get(entity); e != nil {
			return w.madeFacts(e), true
		}
	}
	return w.objectFacts(entity)
}

// heroFacts are entityFacts' hero bodies (query.Facts.Hero): a player's body, the pet he drives, a bot's; false for anything else.
func (w searchWorld) heroFacts(entity uint32) (query.Facts, bool) {
	m := w.m
	for _, p := range m.players {
		if p.driving != nil { // most drive nothing, and drivenFacts' answer is a large value to give back for every player
			if f, ok := w.drivenFacts(p, entity); ok {
				return f, true
			}
		}
		if p.gone || !p.hasBody || (entity != p.body && entity != p.entity) {
			continue
		}
		data, ok := m.deps.Movers.Find(p.ownBodyGUID(), m.deps.Log)
		if !ok {
			continue
		}
		eye := data.Eye
		phased, fromAllies := w.phased(p)
		if p.mover.Crouched() {
			eye = data.EyeCrouched
		}
		// the live stance as the mover holds it (stanceOf), not the definition's raw numbers
		radius, height := p.mover.StanceHeight()
		return m.withCapsuleOverride(p.ownBodyGUID(), query.Facts{Entity: p.body, Position: p.mover.Position, Yaw: float64(p.mover.Yaw), Pitch: float64(p.mover.Pitch),
			Eye: eye, Lift: p.mover.BodyLift(), Height: height, Radius: radius, Team: p.team, Hero: true, Word: p.teamBit() | p.kindBits() | w.deadBit(p) | uint64(speakerFlag),
			Tags: knownTags(m.withHeld(p.body, m.tagsOf(p.ownBodyGUID()))), Phased: phased, PhasedFromAllies: fromAllies}), true
	}
	for _, b := range m.bots {
		if b.Entity != entity {
			continue
		}
		if data, known := m.deps.Movers.Find(b.Body, m.deps.Log); known {
			// a bot's body stands as a player's at rest: its stand pogo over the feet (no crouch, scale 1, the spring at 0)
			return m.withCapsuleOverride(b.Body, query.Facts{Entity: b.Entity, Position: b.Position, Yaw: b.Yaw, Eye: data.Eye, Lift: data.StandPogo, Height: data.StandHeight,
				Radius: data.StandRadius, Team: b.Team, Hero: true, Word: uint64(teamBit)<<uint(b.Team) | BodyKind | uint64(speakerFlag),
				Tags: knownTags(m.withHeld(b.Entity, m.tagsOf(b.Body)))}), true
		}
	}
	return query.Facts{}, false
}

// madeFacts are a made entity's facts where it stands (entityFacts), not as a view sees it; also of one gone from the set.
func (w searchWorld) madeFacts(e *entities.Entity) query.Facts {
	m := w.m
	team := m.madeTeam(e)
	at, height, radius := m.madeSize(e) // its model's bounding sphere
	eye, lift := 0.0, 0.0
	if body, ok := m.madeMover(e); ok {
		// a made body (a body pet: its definition has a character mover) is the mover's stance capsule, as a player's
		// body is. CODE (tu8): TrackTargets' candidate record (called, tested by with
		// radius +0x10, height +0x14) takes, for an entity with the character mover component 31, the
		// mover's height (+0x430, crouched +0x43C) and radius (+0x434, crouched +0x440), each times
		// the scale +0xD5C; only an entity without a mover falls to its model's bounding sphere (component 4) or 0.5 x
		// 1.0. A made pet never crouches and keeps scale 1, so its stand pair. tu7: the tutorial's guide 003:350B has
		// no model shapes, so she was a point at her feet that the player's look cone 0xB40 n24 never held.
		height, radius, eye, lift = body.StandHeight, body.StandRadius, body.Eye, body.StandPogo
		at = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
	}
	// its filter word (component 26, as its create gives it), after commit 71dc61a4: without one
	// the masks were never asked of it, and a search of any kinds but heroes alone took it whatever its team (the kinds
	// 0x80 of the Jump Jet's 0x27 n6 hurt an enemy barrier)
	word := e.FilterWord()
	if e.Body {
		word = madeHost(w).BodyWord(e)
	}
	if e.Died() {
		word |= query.DeadBit
	}
	if comp := e.Component(); comp != nil {
		phased, fromAllies := nodes.PhasedOut(comp, m.deps.Names)
		if phased {
			word |= PhasedKind
		}
		if fromAllies {
			word |= PhasedFromAlliesKind
		}
	}
	place := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
	// its capsule override is asked before the mover and the model (withCapsuleOverride)
	return m.withCapsuleOverride(e.Definition, query.Facts{Entity: e.ID, Position: place, Shape: [3]float64{at[0] - place[0], at[1] - place[1], at[2] - place[2]},
		Yaw: e.Yaw * 65536 / (2 * math.Pi), Eye: eye, Lift: lift, Height: height, Radius: radius, Team: team, Word: word, WordKnown: true,
		Ungated: e.Ungated(), Tags: m.withHeld(e.ID, m.tagsOf(e.Definition))})
}

// madeMover is the mover data of a made entity whose definition has a character mover (a body pet); false for any other.
func (m *Match) madeMover(e *entities.Entity) (mover.MoverData, bool) {
	if m.deps.Movers == nil || m.moverless[e.Definition] {
		return mover.MoverData{}, false
	}
	d, ok := m.deps.Movers.Of(e.Definition)
	if !ok {
		// the graph data does not change, so nor does the answer, and each search asks it of every made entity
		if m.moverless == nil {
			m.moverless = map[uint64]bool{}
		}
		m.moverless[e.Definition] = true
	}
	return d, ok
}

// pointFacts is a map point (a marker) as a search sees it: its place alone, of no team, and never a candidate (Candidates):
// a marker has no filter word (component 26) for the filter test to read, so with no team it fell
// to the legacy reading as an enemy, and a scene's map point (0x80000089) was found by Echo's Duplicate search (0x19EB n27)
// in place of the enemy hero (rg1, w105). A TrackTargets around a marker searches round its place: the tutorial's highlighted
// area 0xB5E n0 searches 12 m (#1648) round the marker its #38 names (0x2AC in the last step, 0xB59 n472), so the step sees the player there (0x19F6). Before, the marker was unknown and the search centred on
// the mode entity, finding nobody.
func (w searchWorld) pointFacts(entity uint32) (query.Facts, bool) {
	if w.m.mode == nil {
		return query.Facts{}, false
	}
	at, ok := w.m.mode.Point(entity)
	if !ok {
		return query.Facts{}, false
	}
	turn, _ := w.m.mode.PointRotation(entity)
	if w.m.objects != nil {
		if r := w.m.objects.Runner(entity); r != nil && !r.Gone && r.Routed() {
			// Tagged payloads keep their original point in the mode directory.
			// Searches centred on them follow the live route pose.
			position, _, _ := r.Pose()
			at = expr.Vec3{X: position[0], Y: position[1], Z: position[2]}
			turn = r.Turned()
		}
	}
	// its word is known to be 0 (no component 26), so a filter asked of it (STUConfigVarGetEntityPassesFilter, passesClass) tests its masks on 0 as the
	// client does, and a point that asks a search is of no team (p110_word)
	f := query.Facts{Entity: entity, Position: [3]float64{at.X, at.Y, at.Z}, Team: query.NoTeam, Tags: []uint64{}, WordKnown: true,
		Ungated: w.pointUngated(entity)}
	// A cone round a point looks the way the point is turned: the client's shape takes the frame of the entity it searches
	// round from that entity's transform. Retribution's breach blast 0x105C n191 searches a 70
	// degree cone 20 m round the point tagged 0x560, which faces the players at the device; with no turn it looked along +z.
	f.Yaw, f.Pitch = pointAim(turn)
	return f, true
}

// pointAim is the aim of a placed frame (a quaternion x y z w; zero for none) in the search's s16 units: the heading and the
// downward pitch of the forward axis +z it turns.
func pointAim(q [4]float64) (yaw, pitch float64) {
	if q == ([4]float64{}) {
		return 0, 0
	}
	x, y, z, s := q[0], q[1], q[2], q[3]
	up := 2 * (y*z - s*x)
	return quatYaw(q) * 65536 / (2 * math.Pi), -math.Asin(max(-1, min(1, up))) * 65536 / (2 * math.Pi)
}

// pointUngated says the client builds a map point without component 97 (clientcomp.FilterGate) from its definition: every filter
// with a mask set but any kind refuses it. false for a point whose definition the data does not hold.
func (w searchWorld) pointUngated(entity uint32) bool {
	guid, ok := w.m.mode.PointDefinition(entity)
	if !ok || w.m.deps.Graphs == nil {
		return false
	}
	def, ok := w.m.deps.Graphs.Definition(guid)
	return ok && !clientcomp.Has(def.Components, clientcomp.FilterGate)
}

// drivenFacts are the facts of the pet a player's controls drive (D.Va's mech), asked by the pet's entity: the body the
// player is hit as (combat.targets puts the driven body first), so a search sees it as the player's hero body, its place,
// facing and size from the pet's own mover and definition (mover.MoverData), the player's team and kind bits. Without this
// the pet was a made entity with no filter word and no shapes (word 0, radius 0): every search (Zarya's beam, the Tesla
// Cannon) passed it and found only the parked pilot inside it, whose hits never reach the pet's pools.
func (w searchWorld) drivenFacts(p *Player, entity uint32) (query.Facts, bool) {
	if p.gone || !p.hasBody {
		return query.Facts{}, false
	}
	d := p.driven()
	if d == nil || d.pet.ID != entity {
		return query.Facts{}, false
	}
	m := w.m
	data, known := m.deps.Movers.Find(d.definition, m.deps.Log)
	if !known {
		return query.Facts{}, false
	}
	eye := data.Eye
	if d.mover.Crouched() {
		eye = data.EyeCrouched
	}
	radius, height := d.mover.StanceHeight() // the live stance (stanceOf)
	// The pet's kinds are those of the word its create tells the clients (madeHost.BodyWord), which their filters read: PlayerKind
	// only on a driven hero body (petKind; D.Va's mech, not the RIP-Tire). INFERRED from that one-word rule, not a retail capture.
	// A pilot is phased while she rides, her mech is not.
	word := p.teamBit() | p.kindBits()&^(PlayerKind|phasedKinds) | m.petKind(d.pet) | w.deadBit(p)
	return m.withCapsuleOverride(d.definition, query.Facts{Entity: entity, Position: d.mover.Position, Yaw: float64(d.mover.Yaw), Pitch: float64(d.mover.Pitch),
		Eye: eye, Height: height, Radius: radius, Team: p.team, Hero: true, Word: word,
		Tags: knownTags(m.withHeld(entity, m.tagsOf(d.definition)))}), true
}

// objectFacts are a map object's facts as a target, for an object whose filter facts the match has (Match.objectFacts: a pad, an
// object with health): the sphere of its pickup volume (mapobjs.Runner.Pickup), else its model's bounding sphere where it stands
// (objectSphere), its word, all of its tags, and no team. False for any other object, and for one with neither.
func (w searchWorld) objectFacts(entity uint32) (query.Facts, bool) {
	facts, ok := w.m.objectFacts(entity)
	if !ok {
		return query.Facts{}, false
	}
	centre, radius, ok := w.m.objects.Runner(entity).Pickup()
	if !ok {
		if centre, radius, ok = w.m.objectSphere(entity); !ok {
			return query.Facts{}, false
		}
	}
	team, given := w.m.objectTeam(entity)
	if !given {
		team = query.NoTeam
	}
	return query.Facts{Entity: entity, Position: [3]float64{centre[0], centre[1] - radius, centre[2]}, Height: 2 * radius,
		Radius: radius, Team: team, Word: facts.Word, WordKnown: true, Tags: facts.Tags}, true
}

// objectSphere is a map object's model's bounding sphere where the object stands now: the TrackTargets candidate record of an
// entity with a model (component 4) and neither a target capsule override (STUTargetCapsuleOverrideComponent) nor a character
// mover. CODE, PC: the capsule override, the mover, else the model: the model
// resource's (+0x1B8) centre +0x20 times the scale, turned and moved by the entity's transform, the radius
// +0x30 times the largest scale component, the record's height 2r and its base the centre less r
// in y; props.ModelSphere reads that sphere. The place is the object's frame now (objectFrame: a payload rides its
// route), else its map place. Before, it was the box round the shapes its graphs' clip poses, which a clip that moves the root
// node lifts off the object: Uprising's payload 0x17B4 waits on the clip 0x0A00...4488, whose root node 2 lies 44.4 m up, so
// the box stood 4.5 to 44 m over the cart and no Detonator's 4 m search (0x0DA4 n48, the payload's tag 0x2A0) found it. False
// for an object whose model has no sphere.
func (m *Match) objectSphere(entity uint32) (centre [3]float64, radius float64, ok bool) {
	r := m.objects.Runner(entity)
	if r == nil || r.Gone || m.deps.Collision == nil {
		return centre, 0, false
	}
	sphere := m.deps.Collision.EntityRig(r.Definition).Sphere
	if sphere == nil {
		return centre, 0, false
	}
	frame, framed := m.objectFrame(entity)
	if !framed {
		frame = expr.Frame{Origin: expr.Vec3{X: r.Position[0], Y: r.Position[1], Z: r.Position[2]}, Rotation: r.Rotation}
	}
	scale := r.Scale
	if scale == ([3]float64{}) {
		scale = [3]float64{1, 1, 1}
	}
	local := expr.Vec3{X: float64(sphere.Centre[0]) * scale[0], Y: float64(sphere.Centre[1]) * scale[1], Z: float64(sphere.Centre[2]) * scale[2]}
	at := frame.ToWorld(local)
	largest := max(math.Abs(scale[0]), math.Abs(scale[1]), math.Abs(scale[2]))
	return [3]float64{at.X, at.Y, at.Z}, float64(sphere.Radius) * largest, true
}

// OwnerEntity is a made entity's master's body (the master itself when it has none), else the entity.
func (w searchWorld) OwnerEntity(entity uint32) uint32 {
	if w.m.made == nil {
		return entity
	}
	e := w.m.made.Get(entity)
	if e == nil {
		return entity
	}
	for _, p := range w.m.players {
		if p.entity == e.Master && p.hasBody && !p.gone {
			return p.body
		}
	}
	return e.Master
}

func (w searchWorld) FreeForAll() bool { return w.m.maps.FreeForAll }

// deadBit is the dead bit of a player's body word: the client sets bit 4 itself whenever it syncs the word (CODE:
// clears 0x10 from the component 26 value at +0x90 and ors it back when answers the body dead).
// phased is a player's body script phased out (nodes.PhasedOut: a Phase Out state or IsPhased #530): an enemy's search leaves
// the body out (query.Facts.Phased), an ally's too under a type 1 state (query.Facts.PhasedFromAllies).
func (w searchWorld) phased(p *Player) (phased, fromAllies bool) {
	if p.bodyScript == nil {
		return false, false
	}
	return nodes.PhasedOut(p.bodyScript.Comp, w.m.deps.Names)
}

// phasedBody is phased's first answer: the body is phased out from its enemies.
func phasedBody(w searchWorld, p *Player) bool { phased, _ := w.phased(p); return phased }

func (w searchWorld) deadBit(p *Player) uint64 {
	if w.m.combat.IsDead(p) {
		return query.DeadBit
	}
	return 0
}

// Candidates are the bodies of the players in the world (a dead one too: its body lies where it fell and carries the dead
// bit, query.DeadBit), the standing bots, the made entities and the map objects whose kind bits the match knows (a pad:
// searchWorld.objectFacts). A player's body hidden from every viewer (hiddenFromAll) is none.
func (w searchWorld) Candidates() []query.Facts {
	return w.appendCandidates(nil)
}

func (w searchWorld) BorrowCandidates() []query.Facts {
	room := w.m.candidateRoom
	w.m.candidateRoom = nil
	return w.appendCandidates(room)
}

func (w searchWorld) ReturnCandidates(facts []query.Facts) {
	if cap(facts) >= cap(w.m.candidateRoom) {
		clear(facts)
		w.m.candidateRoom = facts[:0]
	}
}

func (w searchWorld) appendCandidates(out []query.Facts) []query.Facts {
	m := w.m
	n := len(m.players) + len(m.bots) // a Facts is large, and growing the list copied it often; the objects with facts are few
	if m.made != nil {
		n += m.made.Len()
	}
	if out == nil || cap(out) < max(n, m.lastCandidates) {
		out = make([]query.Facts, 0, max(n, m.lastCandidates))
	}
	defer func() { m.lastCandidates = len(out) }()
	heroes := w.heroIDs(make([]uint32, 0, 40)) // on the stack up to 40
	add := func(entity uint32) {
		var f query.Facts
		var ok bool
		if slices.Contains(heroes, entity) {
			f, ok = w.entityFacts(entity)
		} else {
			f, ok = w.otherFacts(entity) // heroFacts walks every player and bot to answer none
		}
		if ok {
			out = append(out, w.asSeen(f))
		}
	}
	for _, p := range m.players {
		if p.inWorld() && p.hasBody && !w.m.hiddenFromAll(p) {
			add(p.body)
		}
	}
	for _, b := range m.bots {
		if !b.Dead {
			add(b.Entity)
		}
	}
	if m.made != nil {
		for e := range m.made.Each() {
			if !e.Died() {
				add(e.ID)
			}
		}
	}
	if m.objects != nil {
		objects := m.objects.AppendAll(m.objectRoom[:0])
		m.objectRoom = nil // a list asked for while this one is walked is made in a room of its own
		for _, entity := range objects {
			add(entity)
		}
		m.objectRoom = objects
	}
	return out
}

// heroIDs appends every entity heroFacts can answer (and some it cannot) to ids.
func (w searchWorld) heroIDs(ids []uint32) []uint32 {
	for _, p := range w.m.players {
		if p.driving != nil { // drivenFacts' pet
			ids = append(ids, p.driving.ID)
		}
		ids = append(ids, p.body, p.entity)
	}
	for _, b := range w.m.bots {
		ids = append(ids, b.Entity)
	}
	return ids
}

// heroCandidates are the hero bodies of Candidates (heroFacts) in its order: all of them a cast can meet (bodyHit), with no facts
// made of the others. Of an object it still asks what objectFacts asks beyond pure reads: an object with facts and no pickup
// volume asks its sphere, which refreshes its solid (objectFrame).
func (w searchWorld) heroCandidates() []query.Facts {
	m := w.m
	out := make([]query.Facts, 0, len(m.players)+len(m.bots))
	heroes := w.heroIDs(nil) // a made entity or an object is asked only when it is one of them
	add := func(entity uint32) bool {
		if !slices.Contains(heroes, entity) {
			return false
		}
		f, ok := w.heroFacts(entity)
		if ok {
			out = append(out, w.asSeen(f))
		}
		return ok
	}
	for _, p := range m.players {
		if p.inWorld() && p.hasBody && !m.hiddenFromAll(p) {
			add(p.body)
		}
	}
	for _, b := range m.bots {
		if !b.Dead {
			add(b.Entity)
		}
	}
	if m.made != nil {
		for e := range m.made.Each() {
			if !e.Died() {
				add(e.ID)
			}
		}
	}
	if m.objects != nil {
		for _, entity := range m.objects.All() {
			if add(entity) || m.made != nil && m.made.Get(entity) != nil {
				continue
			}
			if r := m.factsObject(entity); r != nil {
				if _, _, pickup := r.Pickup(); !pickup {
					m.objectSphere(entity)
				}
			}
		}
	}
	return out
}

// sightSkin is how far along a sight ray the map's collision is first looked for: two steps of the record grid
// (world.PositionUnits). A body where its client draws it (asSeen: its records, onRecordGrid) can stand that far under the
// floor its mover stands on, and a search around it (Breached, 0x0CD4 n150 around the caster #27741, line of sight from that
// centre) cast its ray from under the floor, which stopped it: live 2026-11-22 05:52, the bot at 6.8916 drawn at 6.8906, "not
// in sight" in every rewound search while the search at its own place found it. HYPOTHESIS that the client's rays (from its own
// exact places) never meet that floor; the skin is the server's allowance for the grid, too short to pass a wall.
const sightSkin = 2.0 / world.PositionUnits

// sightStart is where a sight ray's map test begins: sightSkin along it from its start, its end for a shorter ray.
func sightStart(from, to [3]float64) [3]float64 {
	gap := vec.Sub(to, from)
	size := vec.Length(gap)
	if size <= sightSkin {
		return to
	}
	k := sightSkin / size
	return [3]float64{from[0] + gap[0]*k, from[1] + gap[1]*k, from[2] + gap[2]*k}
}

// Clear reports whether nothing of the map's collision lies between a sight ray's two points, in the category of its filter
// asset, and no
// hero body or made entity the asset counts. A ray that hits the target map object checks for other blockers only
// up to that hit.
func (w searchWorld) Clear(r query.SightRay) bool {
	filter := r.Filter
	if filter == 0 {
		filter = w.m.deps.Names.SightFilter()
	}
	category := w.m.deps.castCategory(filter)
	gap := vec.Sub(r.To, r.From)
	size := vec.Length(gap)
	if size <= 1e-9 {
		return true
	}
	direction := [3]float64{gap[0] / size, gap[1] / size, gap[2] / size}
	if size > sightSkin {
		start := sightStart(r.From, r.To)
		if distance, face, hit := w.m.raysWorld().RayHit(start, direction, size-sightSkin, category, nil); hit {
			if face.Object == 0 || face.Object != r.Target {
				return false
			}
			size = sightSkin + distance
		}
	}
	from, known := w.Facts(r.Caster)
	if !known {
		from.Team = query.NoTeam
	}
	skip := func(e uint32) bool {
		if e == r.Target || e == r.Caster {
			return true
		}
		if len(r.Tags[0])+len(r.Tags[1])+len(r.Tags[2]) == 0 {
			return false
		}
		f, ok := w.Facts(e) // the ray's filter refuses an entity by its tags (query.SightRay.Tags: Blizzard through a barrier)
		return ok && f.Tags != nil && !driver.TagsPass(r.Tags, f.Tags)
	}
	if _, met := w.m.bodyHit(r.From, direction, size, 0, category, filter, r.Caster, from, true, skip); met {
		return false
	}
	_, _, met := w.m.madeHit(r.From, direction, size, category, filter, from, skip)
	return !met
}

// Ground is the height of the first map collision in the sight filter's category the segment meets (query.Grounder: a
// Shockwave's ground walk).
func (w searchWorld) Ground(from, to [3]float64) (float64, bool, bool) {
	coll := w.m.combatCollision()
	if coll == nil {
		return 0, false, false
	}
	gap := vec.Sub(to, from)
	size := vec.Length(gap)
	if size <= 1e-9 {
		return 0, false, true
	}
	dir := [3]float64{gap[0] / size, gap[1] / size, gap[2] / size}
	dist, hit := combat.RayWorldIn(coll, from, dir, size, w.m.deps.castCategory(w.m.deps.Names.SightFilter()))
	if !hit {
		return 0, false, true
	}
	return from[1] + dir[1]*dist, true, true
}

// lineClear reports whether nothing of the map's collision of the category lies between two points.
func (m *Match) lineClear(from, to [3]float64, category int) bool {
	gap := vec.Sub(to, from)
	size := vec.Length(gap)
	if size <= 1e-9 {
		return true
	}
	_, hit := combat.RayWorldIn(m.combatCollision(), from, [3]float64{gap[0] / size, gap[1] / size, gap[2] / size}, size, category)
	return !hit
}

// bodyPools is the shared lookup installed in a body's script world: a player,
// bot, made entity, or hosted objective with authored health pools.
func (m *Match) bodyPools(entity uint32) (driver.Pools, bool) {
	return m.scriptPools(entity)
}
