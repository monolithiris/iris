// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/outbox"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// reelKeep is the ticks a match keeps per viewer for reels: the Play of the Game's 12 s, the longest reel (the kill cam is at
// most 10.5 s, reel.KillCamSeconds), plus a second of lead.
const reelKeep = 13 * 1000 / 16

// reelTap is a player's outbox that also records what goes out for the reels (reel.Views): every entity update queued, and the
// ordered combat-group messages (the kill feed). A body's movement is not queued (the frame loop builds it): RemoteMovements
// records the other bodies' and the viewer's own.
type reelTap struct {
	out outbox.Outbox
	p   *Player
}

func (t *reelTap) QueueReliable(id uint32, value jamcodec.Message) {
	t.out.QueueReliable(id, value)
	if reelMessage(id) {
		t.p.m.reels.Say(t.p.reelKey(), t.p.m.tick, reel.Said{ID: id, Value: value})
	}
}

func (t *reelTap) QueueEntities(u []*world.EntityUpdate) {
	t.queueEntities(u, u)
}

func (t *reelTap) queueEntities(live, recorded []*world.EntityUpdate) {
	t.out.QueueEntities(live)
	t.p.m.reels.Add(t.p.reelKey(), t.p.m.tick, t.p.reelRecords(recorded)...)
}

// queueHUDUpdate lets a live retry read current values while the reel keeps the values from the queued tick.
func (p *Player) queueHUDUpdate(entity uint32, current, recorded func() world.Component) {
	build := func(component func() world.Component) func(int) (*world.Record, error) {
		return func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{component()})
		}
	}
	u := world.NewEntityUpdate(entity)
	u.Op, u.Build = world.OpUpdate, build(current)
	live := []*world.EntityUpdate{u}
	if t, ok := p.out.(*reelTap); ok {
		replay := *u
		replay.Build = build(recorded)
		t.queueEntities(live, []*world.EntityUpdate{&replay})
		return
	}
	p.out.QueueEntities(live)
}

// reelRecords are the updates as a reel holds them: without the Statescript chunks of the entities whose frames go to this
// player as its owner frames (its player entity's controller stream, its body's BodyScript stream with CmFD deltas, the game
// mode entity's hand-written frames with the countdown's CmFD; the graph's frames of the mode entity are remote frames and stay,
// modeRemote.reelChunk). A replay world runs no commands and has no local owner, so it cannot play
// owner packets (kill-cam-and-highlights.md 17.1: a reel's hero Statescript is the remote packets a spectator gets;
// owner deltas end in the owner tail, script/decode chunk.go, which a remote reader does not read).
//
// The list and the records without a Build are written over by the next call: the reels keep of those their parts alone
// (reel.Views.Add).
func (p *Player) reelRecords(u []*world.EntityUpdate) []*world.EntityUpdate {
	var out []*world.EntityUpdate
	used := 0
	for i, item := range u {
		owned := item.Chunk != nil && item.Entity != 0 &&
			(item.Entity == p.entity || item.Entity == p.body || item.Entity == GameModeEntity && !p.modeRemote.reelChunk(item))
		if !owned {
			if out != nil {
				out = append(out, item)
			}
			continue
		}
		if out == nil {
			out = append(p.reelList[:0], u[:i]...)
		}
		var c *world.EntityUpdate
		if item.Build != nil || item.Op == world.OpCreate {
			c = new(world.EntityUpdate)
		} else {
			if used == len(p.reelMade) {
				p.reelMade = append(p.reelMade, new(world.EntityUpdate))
			}
			c = p.reelMade[used]
			used++
		}
		*c = *item
		c.Chunk, c.ChunkLast, c.Stream = nil, 0, nil
		out = append(out, c)
	}
	if out == nil {
		return u
	}
	p.reelList = out
	return out
}

// QueuePiece passes replay pieces through; pieces are not part of a reel.
func (t *reelTap) QueuePiece(body []byte, urgent bool) {
	if out, ok := t.out.(interface{ QueuePiece([]byte, bool) }); ok {
		out.QueuePiece(body, urgent)
	}
}

// reelMessage reports whether an ordered message goes into reels: the combat group's (wire index 2, 25000-25018: the kill feed
// 25004 / 25005), which channel 0's entity part delivers in the viewpoint's record,
// except the reel messages themselves, and the voice lines the viewer heard (27500, wire index 3: the research's recording
// format names voice lines among the receiving player's messages, ow174-replays-research 06-recording-format.md). MEASURED
// 2026-11-12: without them a Play of the Game and a replay played a communication wheel line's animation and not its voice.
func reelMessage(id uint32) bool {
	if id == messages.VoiceLineID {
		return true
	}
	if id >= reel.AnnouncementID && id <= reel.CandidateID {
		return false
	}
	loc, err := messages.Locate(id)
	return err == nil && loc.Index == 2
}

func (p *Player) reelKey() uint32 { return uint32(p.slot) }

var _ observers.ReelKeyer = (*Player)(nil)

// ReelKey is observers.ReelKeyer: the reels keep what this player's client holds of another body after each of its chunks, so
// a reel's first frame gives the replay world that body's statescript in full (reel.Views.Key).
func (p *Player) ReelKey(body uint32, last int, full interface{ Full() (*bits.Writer, error) }) {
	p.m.reels.Key(p.reelKey(), p.m.tick, body, last, full)
}

// ReelOwn is observers.OwnReeler: the player's own body's H = 0 frames, built for its reels only (its client gets owner
// frames), so a reel viewed from that body shows its weapon and animation states.
func (p *Player) ReelOwn(updates ...*world.EntityUpdate) {
	p.m.reels.Add(p.reelKey(), p.m.tick, updates...)
}

// QueueClient implements projectiles.Reeler: updates for the client alone, kept out of its reels (the records of its own
// predicted shots that only its client can play; its reels take the other clients' form, projectiles/reels.go).
func (p *Player) QueueClient(updates ...*world.EntityUpdate) {
	if t, ok := p.out.(*reelTap); ok {
		t.out.QueueEntities(updates)
		return
	}
	p.Queue(updates...)
}

// recordMovements records, for viewer's reels, the other bodies' movement records it is sent this tick and its own body's
// (a client predicts its own body and is never sent it, but the replay world views from it: 17.1).
func (m *Match) recordMovements(viewer *Player, remote []*world.EntityUpdate) {
	m.reels.Add(viewer.reelKey(), m.tick, remote...)
	m.reels.Add(viewer.reelKey(), m.tick, viewer.fog.kept...) // a kill cam shows its killer behind the wall too
	if viewer.body != 0 && viewer.mover != nil {
		u := viewer.remote.update(viewer.body, viewer.movement())
		m.reels.Add(viewer.reelKey(), m.tick, u)
	}
	m.potgCut(viewer, false)
	m.highlightCut(viewer) // the Top 5 and the captures, after the Play of the Game's cut (highlight.go)
}

// KillCam cuts the reel of viewer's last seconds as viewer saw them, viewed from view (the killer's player entity, 25011), with codec encoding
// the kill feed; nil when nothing was recorded.
func (m *Match) KillCam(viewer *Player, view uint32, seconds float64, codec *messages.Codec) ([]byte, error) {
	return m.cutReel(viewer, view, m.tick-int(seconds/reel.TickSeconds+0.5), m.tick, codec)
}

// reelNotice encodes a message a viewer was given as a reel's notice with codec (nil codec: none is kept).
func reelNotice(codec *messages.Codec) func(reel.Said) (reel.Notice, bool) {
	return func(s reel.Said) (reel.Notice, bool) {
		if codec == nil {
			return reel.Notice{}, false
		}
		b, err := codec.Encode(s.ID, s.Value)
		if err != nil {
			return reel.Notice{}, false
		}
		return reel.Notice{Bytes: b, TailBits: codec.TailBitsOf(b)}, true
	}
}

// cutReel cuts the reel of viewer's ticks from..to as viewer saw them, viewed from view; nil when nothing was recorded.
func (m *Match) cutReel(viewer *Player, view uint32, from, to int, codec *messages.Codec) ([]byte, error) {
	return m.cutReelWith(reel.Write, viewer, view, from, to, codec, nil)
}

// cutReelWith is cutReel with the file made by write (reel.Write, or reel.WriteCompressed for a kill cam).
func (m *Match) cutReelWith(write func(reel.World, []reel.Frame) ([]byte, error), viewer *Player, view uint32, from, to int,
	codec *messages.Codec, keys map[uint32]reel.ReadyKey) ([]byte, error) {
	w, _, frames := m.cutFrames(viewer, view, from, to, codec, keys)
	if len(frames) == 0 {
		return nil, nil
	}
	return write(w, frames)
}

// cutFrames is cutReelWith's world and frames, and the views whose messages they hold; keys are full key frames made before
// (reel.Views.PrepareKeys), or nil.
func (m *Match) cutFrames(viewer *Player, view uint32, from, to int, codec *messages.Codec, keys map[uint32]reel.ReadyKey) (reel.World, uint32, []reel.Frame) {
	// The reel is seen from view's player: its notices are his messages, even when its records are another viewer's (a bot's
	// kill cam is cut from its victim's views, a bot's Play of the Game from the first viewer with a game). They go in his
	// player entity's record and his body's: the client delivers them in one of the two (World doc). A view given as the body
	// (the Play of the Game's, a highlight's) names the same player. MEASURED 2026-11-12: a Play of the Game cut with the body
	// alone held its hit markers and kill notices on the body's record only, and its client drew none; a bot's kill cam showed
	// its victim's "eliminated by" and damage indicator.
	said, view, body := m.cutViews(viewer, view)
	frames := m.reels.CutSaid(viewer.reelKey(), said, from, to, reelNotice(codec), keys)
	return reel.World{Map: m.maps.MapGUID, Mode: m.maps.ModeGUID, Quanta: 16, View: view, ViewBody: body}, said, frames
}

// cutViews is whose messages a reel of viewer's views seen from view holds, and the player entity and body it is seen from
// (cutFrames).
func (m *Match) cutViews(viewer *Player, view uint32) (said, entity, body uint32) {
	said, entity = viewer.reelKey(), view
	for _, p := range m.players {
		if p.entity == entity || p.body == entity && p.body != 0 {
			entity, body, said = p.entity, p.body, p.reelKey()
		}
	}
	return said, entity, body
}

// keptCut is a kill cam written this tick, kept for the next victim of the same killer: a Deadeye's or a Pulse Bomb's victims
// are each cut the same window of the same views (live 2026-11-28: two cams of 610324 bytes 19 ms apart, a 41 ms tick). A cut
// gives the kept bytes only when it would write them: the same key and frames, and every record's Build making again what it
// made for the kept one (a board or a fire meter is built from the match's state at the cut, which another script of the same
// tick can change).
type keptCut struct {
	tick   int
	key    cutKey
	frames []reel.Frame
	built  [][]*world.Record // by frame and record: what the record's Build made in the write (nil: not built)
	origin [][]int           // and the origin it was given
	data   []byte
}

// cutKey is what a kill cam's bytes are made from besides its frames.
type cutKey struct {
	viewer, said uint32
	world        reel.World
	from, to     int
	zlib, fresh  bool
}

// keptCutFor is the kill cam of this tick that frames would write again, nil when none.
func (m *Match) keptCutFor(key cutKey, frames []reel.Frame) *keptCut {
	for i := range m.cuts {
		if k := &m.cuts[i]; k.tick == m.tick && k.key == key && k.writes(frames) {
			return k
		}
	}
	return nil
}

// writes reports whether frames are the kept frames as reel.Write reads them (framePayload, writeRecord): the ticks, notices
// and records, a record's movement by its state (one a tick, which nothing writes: Player.shownMovement), and its Build's
// record at the origin the kept write gave it, which is the same origin when all before it is the same.
func (k *keptCut) writes(frames []reel.Frame) bool {
	if len(frames) != len(k.frames) {
		return false
	}
	for i, f := range frames {
		was := k.frames[i]
		if f.Tick != was.Tick || len(f.Records) != len(was.Records) || !slices.EqualFunc(f.Notices, was.Notices, sameNotice) ||
			!slices.EqualFunc(f.Carried, was.Carried, func(a, b reel.Carried) bool {
				return a.Entity == b.Entity && a.Body == b.Body && slices.EqualFunc(a.Notices, b.Notices, sameNotice)
			}) {
			return false
		}
		for j, u := range f.Records {
			v := was.Records[j]
			if u.Entity != v.Entity || u.Op != v.Op || !u.Movement.Same(v.Movement) || !sameStream(u.Chunk, v.Chunk) ||
				!sameStream(u.Ch2, v.Ch2) || (u.Build == nil) != (v.Build == nil) {
				return false
			}
			if built := k.built[i]; built != nil && built[j] != nil {
				r, err := u.Build(k.origin[i][j])
				if err != nil || r == nil || !r.Writer.Equal(&built[j].Writer) {
					return false
				}
			}
		}
	}
	return true
}

func sameNotice(a, b reel.Notice) bool {
	return a.TailBits == b.TailBits && bytes.Equal(a.Bytes, b.Bytes)
}

func sameStream(a, b *bits.Writer) bool { return a == b || a != nil && b != nil && a.Equal(b) }

// writeKept writes frames with write and keeps the cut for this tick's later victims (keptCutFor): each record's Build is
// watched for what it makes.
func (m *Match) writeKept(write func(reel.World, []reel.Frame) ([]byte, error), key cutKey, frames []reel.Frame) ([]byte, error) {
	k := keptCut{tick: m.tick, key: key, frames: frames, built: make([][]*world.Record, len(frames)), origin: make([][]int, len(frames))}
	watched := slices.Clone(frames)
	for i, f := range frames {
		for j, u := range f.Records {
			if u.Build == nil {
				continue
			}
			if k.built[i] == nil {
				k.built[i], k.origin[i] = make([]*world.Record, len(f.Records)), make([]int, len(f.Records))
				watched[i].Records = slices.Clone(f.Records)
			}
			c := *u
			c.Build = func(origin int) (*world.Record, error) {
				r, err := u.Build(origin)
				k.built[i][j], k.origin[i][j] = r, origin
				return r, err
			}
			watched[i].Records[j] = &c
		}
	}
	data, err := write(key.world, watched)
	if err != nil || len(data) == 0 {
		return data, err
	}
	if len(m.cuts) > 0 && m.cuts[0].tick != m.tick {
		m.cuts = m.cuts[:0]
	}
	k.data = data
	m.cuts = append(m.cuts, k)
	return data, nil
}

// killCamReel is combat.Config.KillCamReel: the reel of the killer's own views when the killer is a player with a game (what
// that client got), else of the victim's, with the killer's player entity as the view (25011 names it too); replay ids count up per match. The
// client plays it (OpenWatchClient ow-world replay, docs/REPLAY.md s9). Nil without a message codec (the kill feed notices).
func (m *Match) killCamReel(codec *messages.Codec) func(killer, victim combat.Combatant, seconds float64) ([]byte, int32) {
	if codec == nil {
		return nil
	}
	return func(killer, victim combat.Combatant, seconds float64) ([]byte, int32) {
		// A bot (or a player whose game is gone) has no outbox, so its slot holds no views: the reel is then the victim's
		//
		viewer, _ := killer.(*Player)
		if viewer == nil || !viewer.HasClient() {
			viewer, _ = victim.(*Player)
		}
		if viewer == nil {
			return nil, 0
		}
		from := m.tick - int(seconds/reel.TickSeconds+0.5) // KillCam's window
		played := true
		if p, _ := victim.(*Player); p != nil && !p.HasClient() {
			// A victim with no game (a bot) plays no kill cam, and the cut of the killer's views ran on the tick (425-610 KB,
			// live 2026-11-28). A window with records cuts to a reel (CutSaid makes a frame of each of their ticks), so it is
			// counted and stood in for: combat's send takes the transfer id and answers the replay id, which the death script
			// writes into 0x55E and the bot's body frames carry to the other clients, as it did for the cut reel.
			// shortcut: a reel.Write or Split failure of the cut is not seen (none in the logs), so the id is answered where
			// the cut answered none; cut on the tick again if one is ever logged.
			played = false
			if ticks, _ := m.reels.Entities.Window(viewer.reelKey(), from, m.tick); len(ticks) > 0 {
				m.killCams++
				return unplayedReel, m.killCams
			}
		}
		write := reel.Write
		key := cutKey{viewer: viewer.reelKey(), from: from, to: m.tick} // KillCam's window
		if key.zlib = m.deps.Settings.Body.Get(bodyscript.EnvKillCamZlib, "") != "off"; key.zlib {
			write = reel.WriteCompressed // about a sixth of the pieces (reel.Compress)
		}
		if key.fresh = m.deps.Settings.Body.Get(bodyscript.EnvKillCamFresh, "") != "off"; key.fresh {
			packed := write
			write = func(w reel.World, frames []reel.Frame) ([]byte, error) { return packed(w, reel.ClearFirst(frames)) }
		}
		var frames []reel.Frame
		key.world, key.said, frames = m.cutFrames(viewer, killer.PlayerEntity(), from, m.tick, codec, nil)
		var data []byte
		var err error
		kept := m.keptCutFor(key, frames)
		switch {
		case kept != nil:
			data = kept.data
		case len(frames) > 0:
			data, err = m.writeKept(write, key, frames)
		}
		if err != nil {
			m.deps.Log.Warnf("[reel] kill cam of %s: %v", victim.Name(), err)
			return nil, 0
		}
		m.killCams++
		if len(data) > 0 && played {
			if kept == nil {
				m.dumpHistory("killcam", from, m.tick) // the reel's own ticks (KillCam); a kept cut's are dumped
			}
			if p, _ := victim.(*Player); p != nil {
				p.lastKillCam = keptReel{data: data, tick: m.tick, id: m.killCams, from: killer.Name()}
			}
		}
		return data, m.killCams
	}
}

// keptReel is a kill cam as it was sent, the tick it was cut at and whom it was seen from.
type keptReel struct {
	data []byte
	tick int
	id   int32
	from string
}

// leaveReelSeconds is how long after its kill cam was cut a player's leave saves the reel: the client's error leave comes
// about 0.1 s after the last piece arrives (8 of 8 live drops, 2026-11-27), its FIN 3 s later, a silent game's drop 10 s after.
const leaveReelSeconds = 15

// kick reports whether a leave at tick comes within leaveReelSeconds of this kill cam: maybe the client's error leave.
func (k keptReel) kick(tick int) bool {
	return k.data != nil && float64(tick-k.tick)*reel.TickSeconds <= leaveReelSeconds
}

// leaveReel saves the last kill cam of a player who leaves within leaveReelSeconds of it to the logs, off the tick: a live drop
// right after a kill cam is then a reel to play again on
// a game here. A probe reel with one create of a definition the install lacks reproduced that leave (autotest 2026-11-28).
func (m *Match) leaveReel(p *Player, reason string) {
	k := p.lastKillCam
	p.lastKillCam = keptReel{}
	if !k.kick(m.tick) || m.deps == nil || m.deps.InputsDir == "" {
		return
	}
	path := filepath.Join(m.deps.InputsDir, fmt.Sprintf("%s-killcam-leave-%08X-%d.prp", m.recordingName(), p.entity, k.id))
	m.deps.Log.Warnf("[reel] %s: %s %s %.1f s after kill cam %d (seen from %s, %d bytes): the reel goes to %s", m.Label(), p.name,
		reason, float64(m.tick-k.tick)*reel.TickSeconds, k.id, k.from, len(k.data), path)
	go func() {
		if err := os.WriteFile(path, k.data, 0o644); err != nil {
			m.deps.Log.Warnf("[reel] the reel of %s's leave: %v", p.name, err)
		}
	}()
}

// unplayedReel stands in for the kill cam of a victim with no game (killCamReel): combat sends it as one piece, and the
// victim's Player drops it with its 25010 and 25011 (QueueReliable, QueuePiece: no outbox).
var unplayedReel = []byte{0}
