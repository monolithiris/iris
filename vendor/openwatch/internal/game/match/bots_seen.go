// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
)

// A remote body is not where the server has it for the player's own move: the client poses the other characters for each
// predicted step from the movement records it received of them (after commit c6a7e5c6
// internal/game/match/bots_seen.go; CODE, research botview 2026-10-18). The mover's step opens a rewind scope over
// the entities near the mover,
// whose time is the stepped command's frame less its view delay: the stored command's Extra plus the rounded rest of its
// frame, (1 - Subframe/255) * quantum ms (commands.Command.ViewDelay, reached through the provider's
// +0x20), in record ticks. A record-driven body is then posed by its movement component (
// +0x40, MoveRing_sample_at_time) from its ring of the last match.record_ring records
// received: the two entries around the time, blended only when their break counters (+12) are equal, else the
// earlier one whole; before the oldest entry the oldest, past the newest the newest (no extrapolation); and a blend copies the
// earlier record whole within match.record_whole_share of it and the later within that share of the later, and otherwise takes
// the discrete words and the flag byte (the dead flag among them) from the earlier one. MEASURED in 's session
// S65 (frame 3833): the bot posed by this rule from the records the session's server sent is 0.50 cm off the client's ball,
// where the fitted two ticks of match.bots_seen_lag left 0.49 m.

// RecordNumbers are the client's numbers of a remote body's movement records (the client-constants table): how many it keeps to
// pose the body from, and the share of the time between two within which its blend takes one whole.
type RecordNumbers struct {
	Ring  int
	Whole float64
	// Interpolation is the client's interpolation delay in seconds: the view lag
	// the objects are posed by before a command tells the client's own (Match.viewLag).
	Interpolation float64
}

// ReadRecordNumbers reads them from the client-constants table.
func ReadRecordNumbers(t *clientconst.Table) RecordNumbers {
	return RecordNumbers{Ring: t.Count("match.record_ring"), Whole: t.Number("match.record_whole_share"),
		Interpolation: t.Seconds("match.interpolation_delay")}
}

// seenRecord is one movement record of a bot as a viewer's client keeps it: the tick of the frame that carried it, the place on
// the record's grid, the break counter (+12) and the dead flag.
type seenRecord struct {
	tick   int
	at     [3]float64
	breaks int
	dead   bool
}

// botView is what one viewer's client has of one training bot: the records it was queued since the bot's create, oldest first,
// the newest RecordNumbers.Ring of them; and the pose the create put the body at, where the body stands until a record comes
type botView struct {
	created seenRecord
	ring    []seenRecord
}

// seenPose is a bot as the client's sampler posed it: the place and the dead flag, and the ticks of the records it took them from
// with the later's share (from == to: one whole; combat.SeenRecorder).
type seenPose struct {
	at       [3]float64
	dead     bool
	from, to int
	share    float64
}

// onRecordGrid is a place as a movement record carries it: on the 1/1024 m grid (world.PositionUnits).
func onRecordGrid(at [3]float64) [3]float64 {
	for i := range at {
		at[i] = math.RoundToEven(at[i]*world.PositionUnits) / world.PositionUnits
	}
	return at
}

// sawCreate notes the bot's create queued for the viewer at the tick: a new entity on its client, with an empty ring.
func (m *Match) sawCreate(viewer *Player, b *bots.Bot) {
	if viewer == nil {
		return
	}
	if viewer.botViews == nil {
		viewer.botViews = map[*bots.Bot]*botView{}
	}
	viewer.botViews[b] = &botView{created: seenRecord{tick: m.tick, at: onRecordGrid(b.Position), dead: b.Dead}}
}

// sawRecord notes a movement record of the bot queued for the viewer at the tick, as it was encoded.
func (m *Match) sawRecord(viewer *Player, b *bots.Bot, state *world.Movement) {
	v := viewer.botViews[b]
	if v == nil {
		return // no create of it went to this client
	}
	m.keepRecord(v, state)
}

// keepRecord puts a movement record in the view's ring.
func (m *Match) keepRecord(v *botView, state *world.Movement) {
	r := seenRecord{tick: m.tick, at: onRecordGrid(state.Position), breaks: state.Break, dead: state.Flags&bots.Dead != 0}
	if n := len(v.ring); n > 0 && v.ring[n-1].tick == r.tick {
		v.ring[n-1] = r
		return
	}
	v.ring = append(v.ring, r)
	if over := len(v.ring) - m.deps.Records.Ring; over > 0 {
		v.ring = append(v.ring[:0], v.ring[over:]...)
	}
}

// sawBodyRecord keeps the movement of a remote body until the viewer untracks it.
func (m *Match) sawBodyRecord(viewer *Player, body uint32, state *world.Movement) {
	if viewer.bodyViews == nil {
		viewer.bodyViews = map[uint32]*botView{}
	}
	v := viewer.bodyViews[body]
	if v == nil {
		v = &botView{}
		viewer.bodyViews[body] = v
	}
	m.keepRecord(v, state)
}

// bodyAsSeen is another player's body as the viewer's client has it for the command it steps; false when the viewer has no client
// or got no record of the body yet (the server's own place is the nearest it has).
func (m *Match) bodyAsSeen(viewer *Player, body uint32, command commands.Command) (seenPose, bool) {
	if viewer.bot != nil || viewer.bodyViews[body] == nil {
		return seenPose{}, false
	}
	return sampleRing(arrived(viewer.bodyViews[body].ring, m.heldBefore(viewer)), seenTime(command, viewer.quanta), m.deps.Records.Whole)
}

// SeenFeet implements combat.SeenPlacer: a body or a bot where the viewer's client drew it at the view tick, from the records that
// reached it (the rule above, FrameLost). A hero bot has no client, and a body it got no record of is not known.
func (a arena) SeenFeet(viewer combat.Combatant, entity uint32, viewTick float64) (combat.Vec, bool) {
	pose, known := a.seenPose(viewer, entity, viewTick)
	return pose.at, known
}

// SeenRecords implements combat.SeenRecorder: the records of SeenFeet's pose, whose turn and stance the client posed the body in.
func (a arena) SeenRecords(viewer combat.Combatant, entity uint32, viewTick float64) (from, to int, share float64, ok bool) {
	pose, known := a.seenPose(viewer, entity, viewTick)
	return pose.from, pose.to, pose.share, known
}

func (a arena) seenPose(viewer combat.Combatant, entity uint32, viewTick float64) (seenPose, bool) {
	m := a.m
	player, ok := viewer.(*Player)
	if !ok || player == nil || player.bot != nil {
		return seenPose{}, false
	}
	v := player.bodyViews[entity]
	if v == nil {
		for b, view := range player.botViews {
			if b.Entity == entity {
				v = view
				break
			}
		}
	}
	if v == nil {
		return seenPose{}, false
	}
	return sampleRing(arrived(v.ring, m.heldBefore(player)), viewTick, m.deps.Records.Whole)
}

// FrameArrived implements server.FrameArriver: the player's client had the frame of the tick when it sent the commands that come next.
// It counts from that player's next datagram with commands (recordDatagram), whose "dg" line records it: a datagram with none (the
// client's ping probe) leaves no line, so a rewind between datagrams would see a newer frame live than in a replay.
func (m *Match) FrameArrived(sp server.Player, tick uint32) {
	if p := m.playerOf(sp); p != nil {
		p.ackedNext = max(p.ackedNext, int(tick))
	}
}

// heldBefore is the tick before which the records the viewer's client had were queued, for the command it steps now: up to the newest
// frame it acknowledged (FrameArrived), as the frames queued since are still on their way to it; the match's tick for a client that
// acknowledged none. CODE: the client's view time runs only its interpolation behind the newest frame it received (the lead
// = its frame less the frame tick stores at clock +0x8C; Extra = that lead, smoothed, plus the interpolation
// least 20 ms), and its sampler holds the newest record past it, so a frame later than that leaves it a body standing
// where the server's ring of every frame sent blends toward the next one.
func (m *Match) heldBefore(viewer *Player) int {
	if viewer.ackedFrame > 0 {
		return min(m.tick, viewer.ackedFrame+1)
	}
	return m.tick
}

// FrameLost implements server.FrameLoser: the records of the tick's frame never reached the player's client, so they are not in its
// rings, and it draws a straight line over the gap (sampleRing).
func (m *Match) FrameLost(sp server.Player, tick uint32) {
	if p := m.playerOf(sp); p != nil {
		m.record(map[string]any{"t": "lost", "p": p.name, "k": m.tick, "f": tick})
		m.frameLost(p, tick)
	}
}

func (m *Match) frameLost(p *Player, tick uint32) {
	lost := func(r seenRecord) bool { return r.tick == int(tick) }
	for _, v := range p.botViews {
		v.ring = slices.DeleteFunc(v.ring, lost)
	}
	for _, v := range p.bodyViews {
		v.ring = slices.DeleteFunc(v.ring, lost)
	}
}

// forgetGoneBots drops the viewer's views of bots the match no longer has (a respawned bot is a new one).
func (m *Match) forgetGoneBots(viewer *Player) {
	if len(viewer.botViews) <= len(m.bots) {
		return
	}
	have := make(map[*bots.Bot]bool, len(m.bots))
	for _, b := range m.bots {
		have[b] = true
	}
	for b := range viewer.botViews {
		if !have[b] {
			delete(viewer.botViews, b)
		}
	}
}

// sampleRing is the pose of a ring of records (oldest first) at the time t in record ticks, as MoveRing_sample_at_time
// poses it; whole is the share within which a blend takes one record whole. False
// for an empty ring.
func sampleRing(ring []seenRecord, t, whole float64) (seenPose, bool) {
	if len(ring) == 0 {
		return seenPose{}, false
	}
	one := func(r seenRecord) seenPose {
		return seenPose{at: stepGrid(r.at), dead: r.dead, from: r.tick, to: r.tick}
	}
	later := 0
	for later < len(ring) && float64(ring[later].tick) <= t {
		later++
	}
	switch {
	case later == 0:
		return one(ring[0]), true // before the oldest
	case later == len(ring):
		return one(ring[len(ring)-1]), true // past the newest: no extrapolation
	}
	a, b := ring[later-1], ring[later]
	if a.breaks != b.breaks {
		return one(a), true // a break between them: the earlier whole
	}
	share := min(1, max(0, float32((t-float64(a.tick))/float64(b.tick-a.tick))))
	pose := seenPose{dead: a.dead, from: a.tick, to: b.tick, share: float64(share)}
	from, to := stepGrid(a.at), stepGrid(b.at)
	switch {
	case float64(share) <= whole:
		pose.at, pose.to, pose.share = from, a.tick, 0
	case float64(share) >= 1-whole:
		pose.at, pose.dead, pose.from, pose.share = to, b.dead, b.tick, 0
	default:
		for i := range pose.at {
			pose.at[i] = float64(float32((float32(to[i])-float32(from[i]))*share) + float32(from[i])) // float32, unfused
		}
	}
	return pose, true
}

// stepGrid is a record's place as the step's sample takes it: MoveRing_sample_at_time's flag (r9b, set for the step's rewind,
// ) puts each record through, whose rounds the place to the 1/256 m grid in float32,
// floor(x*256 + 0.5)/256, before the blend (MEASURED 2026-11-07 seen probe: the flagged sample of a walking unit 1-2 mm ahead of
// the plain one, which matched the server's 1/1024 records exactly).
func stepGrid(at [3]float64) [3]float64 {
	for i, x := range at {
		at[i] = float64(float32(math.Floor(float64(float32(x)*256+0.5))) * 0.00390625)
	}
	return at
}

// seenTime is the time in record ticks the client poses the others at for the command it steps: its frame less its view delay
// over the quantum.
func seenTime(command commands.Command, quanta int) float64 {
	if quanta <= 0 {
		return float64(command.Frame)
	}
	return float64(command.Frame) - command.ViewDelay(quanta)*1e6/float64(quanta)
}

// cappedSeenTime is seenTime with the view delay held to the rewind cap (bodyscript.EnvRewindCap), for a command's hit tests,
// searches and rays (cappedCommandView); a move and the graph's place reads keep seenTime.
func (m *Match) cappedSeenTime(command commands.Command, quanta int) float64 {
	seen := seenTime(command, quanta)
	if quanta <= 0 {
		return seen
	}
	most := m.rewindCap()
	if most <= 0 {
		return seen
	}
	return max(seen, float64(command.Frame)-most*1e6/float64(quanta))
}

// rewindCap is the most a hit test draws the others back, in seconds (bodyscript.EnvRewindCap; 0: no cap). The setting is read
// once a tick: every shot, search, ray and cast asks it (review of #415).
func (m *Match) rewindCap() float64 {
	if c := m.capRead; c.ok && c.tick == m.tick {
		return c.seconds
	}
	m.capRead = capRead{tick: m.tick, seconds: bodyscript.RewindCapSeconds(m.deps.Settings.Body.Get(bodyscript.EnvRewindCap, "")), ok: true}
	return m.capRead.seconds
}

// capRead is a tick's read of the rewind cap (Match.rewindCap).
type capRead struct {
	tick    int
	seconds float64
	ok      bool
}

// arrived are the records of the ring (oldest first) queued before the tick: those of the tick itself go out in its datagram,
// after the client predicted any command the server runs in it.
func arrived(ring []seenRecord, tick int) []seenRecord {
	n := len(ring)
	for n > 0 && ring[n-1].tick >= tick {
		n--
	}
	return ring[:n]
}

// botAsSeen is the bot as the viewer's client has it for the command it steps, which the server runs in the tick m.tick: the
// client has only what arrived before it predicted the command, the create and records queued in a tick before (arrived), so
// a bot created in that tick is no body there yet (MEASURED in 's session S67: a bot created at 9701 with command
// 9703 run in 9701, that server pushed the ball at 9703 and the client at 9704). Sampled from the records (sampleRing), at the
// create's pose before the first. False when the client has no create of it. A hero bot has no client: its move meets the bot
// as it stands.
func (m *Match) botAsSeen(viewer *Player, b *bots.Bot, command commands.Command) (seenPose, bool) {
	if viewer.bot != nil {
		return seenPose{at: b.Position, dead: b.Dead}, true
	}
	v := viewer.botViews[b]
	if v == nil || v.created.tick >= m.tick {
		return seenPose{}, false
	}
	if pose, ok := sampleRing(arrived(v.ring, m.heldBefore(viewer)), seenTime(command, viewer.quanta), m.deps.Records.Whole); ok {
		return pose, true
	}
	return seenPose{at: v.created.at, dead: v.created.dead}, true
}
