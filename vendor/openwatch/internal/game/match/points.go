// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/world"
)

// zoneHeight is how far above the feet lies the point of a body that is tested against a zone: its middle. The aura that
// graph 0xF00 puts on bodies asks it for a control point's zone (STUStatescriptStateTrackCharacterMoverInArea,
// Match.inArea), and the spawn rooms here ask it too. HYPOTHESIS: taken over from the C++ server, with no look at the
// client's code; refuted by a recording in which a body is counted otherwise.
const zoneHeight = 1.0

// spawnRoom is a spawn room (graph map.spawn_room, 0xD62) with its zone and the names its team is read by.
type spawnRoom struct {
	area   mapobjs.Object
	runner *mapobjs.Runner
	names  expr.SpawnRoomNames
}

// team is the team the room serves now, after LeSqueed's vm-casc-parser commit c6a7e5c6 (match/points.go spawnRoom.team): its team
// variable (map.spawn_room_team, 1777) while the mode holds the room's message.spawn_room (0x724) up, -1 while it is down or holds
// no team. MEASURED graph 0xD62: n2, the message's entry, writes the message's param.spawn_room_team into 1777 (the attack modes'
// 0xF4A n36 the attackers, n305 the defenders) and runs the room's scan, heal and intruders' damage (n0, n1, n4, n5) only while it
// is up; the senders that give no team (Control 0xEC2 n254, Elimination 0xD0B n105, Capture the Flag 0xCE8 n71, the Practice
// Range 0x13C0 n14) leave the team the room is placed with. 1777 keeps its last team when the message goes down (n2 writes it on
// the way up only), so the old room of an attack map holds its team after the objective moved on and serves no one.
func (r spawnRoom) team() int {
	if r.runner == nil || r.runner.Comp == nil || !r.runner.Comp.Holds(r.names.Message) {
		return -1
	}
	if inst := r.runner.Instance(r.names.Graph); inst != nil {
		if v := inst.FindVar(expr.InstanceScope, r.names.TeamVar, false); v != nil && v.Value() != nil {
			return expr.ToInt(v.Value(), -1)
		}
	}
	return -1
}

// startSpawnRooms finds the spawn rooms of the map: the objects that run the spawn room's graph, each with the boxes of its area
// and, for one whose placeable names no area the data holds (map 0x705's room 91, gap-spawn-room-volumes), a box of the
// constants' match.room.box_width and box_height around its placeable (HYPOTHESIS, gap-spawn-room-volumes, after LeSqueed's vm-casc-parser commit
// c6a7e5c6 startSpawnRooms). The heal is the team body script's (roomHeal).
func (m *Match) startSpawnRooms(runners map[uint32]*mapobjs.Runner) {
	m.rooms, m.roomServed = nil, [2]bool{}
	names := m.deps.Names.SpawnRoom()
	m.roomHeal = roomHeal(m.deps.Graphs, names)
	for _, o := range m.deps.Objects.Objects(m.maps.MapGUID, m.maps.ModeGUID) {
		if runners[o.Entity()] == nil || !hasGraph(o, names.Graph) {
			continue
		}
		if len(o.Area) == 0 {
			o.Area = []mapobjs.Box{{Rotation: [4]float64{0, 0, 0, 1}, Centre: o.Position,
				Half: [3]float64{names.BoxWidth / 2, names.BoxHeight / 2, names.BoxWidth / 2}}}
		}
		m.rooms = append(m.rooms, spawnRoom{o, runners[o.Entity()], names})
	}
}

// roomHeal is what a spawn room gives the bodies of its team inside it each second: the amount of the team body script's heal on
// the room's message (spawn_room.heal, a ModifyHealth node of spawn_room.heal_graph: m_modifyHealth.m_amount, a constant config
// var; MEASURED d34, 0xC8E n35: 400), after LeSqueed's vm-casc-parser commit c6a7e5c6 (match/points.go spawnRoomHeal); 0 when the
// node holds no constant. HYPOTHESIS (gap-spawn-room-volumes) for the rate: the amount a second (menkai docs/match/PRACTICE-RANGE.md).
func roomHeal(store *graph.Store, names expr.SpawnRoomNames) float64 {
	g := store.Graph(names.HealGraph)
	if g == nil {
		return 0
	}
	node := g.Node(names.HealNode)
	if node == nil {
		return 0
	}
	return data.Float(data.Obj(data.Obj(node.Fields["m_modifyHealth"])["m_amount"])["m_value"])
}

// hasRoom reports whether the mode gives a team spawn rooms on this map: it has held a room's message up for the team, now or
// earlier in the match (between an objective's old room going down and the new one coming up the team still has rooms). A team
// with none (a free-for-all, the Practice Range's second team) has no room to be in.
func (m *Match) hasRoom(team int) bool {
	if team < 0 || team >= len(m.roomServed) {
		return false
	}
	if !m.roomServed[team] {
		for _, room := range m.rooms {
			if room.team() == team {
				m.roomServed[team] = true
				break
			}
		}
	}
	return m.roomServed[team]
}

// inServedRoom reports whether a body's feet are in the zone of a room that serves the team now, tested at zoneHeight over them.
func (m *Match) inServedRoom(team int, feet [3]float64) bool {
	at := [3]float64{feet[0], feet[1] + zoneHeight, feet[2]}
	for _, room := range m.rooms {
		if room.team() == team && room.area.Inside(at) {
			return true
		}
	}
	return false
}

// inHostileRoom reports whether a body of the team standing at feet is in the zone of a room that serves another team now:
// the room's intruder scan (0xD62 n4: the candidates whose team is not the room's team variable while that is set) takes it,
// and the team body script's damage (0xC8E n91, on the room's message 0xB7B) hurts it by 400 a second until it leaves.
func (m *Match) inHostileRoom(team int, feet [3]float64) bool {
	at := [3]float64{feet[0], feet[1] + zoneHeight, feet[2]}
	for _, room := range m.rooms {
		if t := room.team(); t >= 0 && t != team && room.area.Inside(at) {
			return true
		}
	}
	return false
}

// markObjectivePresence marks on the objective (stats.Record.OnTheObjective) every player whose body an objective's own list of
// the bodies on it names this tick (expr.ObjectiveNames): a control point's living bodies in its zone by team, which its aura
// 0xF00 keeps on every body (n16 the zone test, n18 the health) and the point keeps only while the mode holds it unlocked, and a
// cart's attackers and defenders within its reach while its phase runs. They are the lists the objective's contest reads, so a
// player counts as on it whether or not a graph raises time that tick: a defender alone on a point (no time event, the
// point's 41 and 42 run only contested) and a body on it through the tick the last enemy dies (the contest ends at once).
// An objective kill (combat objectiveKill) reads the mark. MEASURED 2026-11-17 on Eichenwalde A: with four bots placed where the
// live match CF63 placed them only the first stood in the zone (the other three 0.1 to 1.5 m past the box's side), so the
// point's lists held one attacker, the contest ended with its death, and the defender's three later kills were off the point
// by time alone while he stood on it all along; the lists empty at the point's capture. INFERRED that retail's Objective Kills
// count by these lists; refuted by a retail board whose objective kills leave out a defender's kill from an uncontested point.
func (m *Match) markObjectivePresence() {
	names := m.deps.Names.Objective()
	for _, r := range m.objects.Runners {
		if r.Gone || r.Comp == nil {
			continue
		}
		for _, inst := range r.Comp.Instances() {
			switch inst.Graph.Index {
			case names.PointGraph:
				for _, id := range names.PointBodies {
					if v := r.Comp.EntityVar(id, false); v != nil {
						m.markOnObjective(v.Value())
					}
				}
			case names.PayloadGraph:
				for _, id := range names.PayloadBodies {
					if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
						m.markOnObjective(v.Value())
					}
				}
			}
		}
	}
}

// markOnObjective marks on the objective the players whose bodies a list names.
func (m *Match) markOnObjective(list expr.Value) {
	bodies, _ := list.(expr.Array)
	for _, b := range bodies {
		body := expr.ToEntity(b)
		if body == 0 {
			continue
		}
		for _, p := range m.players {
			if !p.gone && p.hasBody && p.stats != nil && (p.body == body || p.Drives(body)) {
				p.stats.OnTheObjective(m.tick)
				break
			}
		}
	}
}

func hasGraph(o mapobjs.Object, index int) bool {
	_, ok := o.Runs(index)
	return ok
}

// stepSpawnRooms heals a body in its team's room when it lacks the script that would: on the Practice Range, where all of
// it is done by hand, for the hero bots, which have no controller, and for a body made by hand before its controller
// started. The room's graph tells the bodies inside it 0x723, and 0xC8E answers at pos 30 with a lasting ModifyHealth of
// 400 a second. A body that runs that script (modeBody) is left to it: it would be healed twice.
// 0xC8E n30 (on 0x723) runs n40 -> n33, the PhaseOut (m_type ENEMY) that keeps enemies' strikes off a body that runs it, n34
// Stack 0x204F = true (read by scoring, bot behaviour and Capture the Flag's 0xDAA n38 speed change, never by a damage path),
// n39 -> n35 the heal, and n66 -> n41 -> n42 message 0x68A; 0xD62 holds no status. The rest of the shelter (a body's own
// strikes, a body that does not run the script) is the engine's (combat.sheltered on inServedRoom, INFERRED from the user's
// description of the live game).
func (m *Match) stepSpawnRooms() {
	if len(m.rooms) == 0 {
		return
	}
	for _, p := range m.players {
		if p.gone || !p.hasBody || m.combat.IsDead(p) {
			continue
		}
		if !p.modeBody && m.inServedRoom(p.team, p.mover.Position) { // a body that runs the script is healed by it alone
			m.combat.HealEntity(p.body, m.roomHeal*world.TickSeconds)
		}
	}
}
