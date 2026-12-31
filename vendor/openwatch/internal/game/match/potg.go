// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// The Play of the Game:
// - scoring: the 37 STUStatescriptActionScorePOTG actions of the hero and mode graphs hand the match ledger records "potg" (nodes/ledger.go:
// category, value, target, as takeOrder gets them, at the match tick);
// - a moment (from the data, hl12): the records of one target and category with the same m_id in one tick are one moment,
// its value the sum of its m_operation = 0 records times the product of its m_operation = 1 records. m_id is an event id:
// 0x1D8's (var 7407) and 0xCB's come from the kill message's parameter 0x0A4000000000035F (0x1D8 n31 params[0]). Flag 1
// values are factors: 0x1D8 n96 scores var 176 (n82 1.2, n83/n84/n89/n92/n95 +0.3, n85 +0.4) after n49/n50/n51/n52/n79/n97
// score 25..30 points of the same id, n61 scores 0.5 when n37's facing test (dot > 0.63) fails; the field of the same name
// in STUStatescriptStateCombatModFilter is its factor flag (combat/mods.go: 1 multiplies, else adds; data 0.5 with 1). The
// client holds no class or implementation for any of it (STUStatescriptActionScorePOTG, STUConfigVarGetServerTime, STUConfigVarPlayOfTheGameTime are SERVER-ONLY,
// descriptor only), so the factor reading is the data's;
// - the pick: a play is a moment with the moments of the same target
// and category in the 8 s up to it (the four STUPlayOfTheGameCategory category assets carry m_windowTime = 8.0 and m_scalar = 1.0, the
// same for every category, so no category weighs more), its score their sum; the best play is the highest score, the
// earliest of equal ones;
// - the window: 0xD94 n3/n5 read the play's end and start (STUConfigVarGetServerTime / STUConfigVarPlayOfTheGameTime, both answered as the anchor's time),
// n5/n4/n2 make the replay start 10 s before the end, n8 STUStatescriptActionGenerateReplayReel makes 12 s from there: [anchor - 10 s, anchor + 2 s].
// The views a match keeps are 13 s (reelKeep), so the reel is cut 2 s after each new best play (potgLead), from the star's
// own views when the star has a game, else from the first viewer with one;
// - the send: 0xD94 n7 STUStatescriptActionTransferReplayReel (m_transferType = 2, m_reelID = the made id) -> every player with a game gets 25010 kind 2,
// the pieces and 25012 index 0 (reel.SendPOTG): +0x10 the star's hero,
// +0x74 the star's player entity,
// +0x84 the replay id the intro graph 0x282 n1 requests (STUStatescriptStateSpoolReel kind 2, id -1: the candidate's).

const (
	potgWindowTicks = 8 * 1000 / 16  // m_windowTime = 8.0 s of a category asset, read as the play's window (HYPOTHESIS)
	potgLead        = 2 * 1000 / 16  // the reel runs 2 s past the play's anchor
	potgBefore      = 10 * 1000 / 16 // and starts 10 s before it (0xD94 n4/n2)
	potgKindSend    = 2              // STUStatescriptActionTransferReplayReel m_transferType of the Play of the Game
	sendReplayClass = stuname.STUStatescriptActionTransferReplayReel
)

// potgRecord is one "potg" ledger record at a match tick.
type potgRecord struct {
	tick   int
	target uint32
	key    uint64
	amount float64
	id     string // m_id evaluated: the event the record belongs to (one moment per tick and id)
	factor bool   // m_operation = 1: the amount multiplies its moment
}

// potgAnchor is a play: the moments of target and key up to tick, its score, and the player it stars.
type potgAnchor struct {
	rec   potgRecord
	score float64
	star  *Player
}

// potgState is the match's Play of the Game: the records, the best play, its star and its reel.
type potgState struct {
	records []potgRecord // in tick order, those a play's window may still reach (potgTrim)
	anchors []potgAnchor // one per tick, target and key, in the order first scored, those a pick may still read (potgTrim)
	folded  int          // the anchors of the ticks before this one that potgPick has gone over
	settled potgAnchor   // the best of those, kept by value as the anchors go (no star: none has one)
	best    potgRecord
	score   float64
	has     bool
	// star is the player whose body (or entity) the best play scored for, hero its hero then, entity its player entity.
	star   *Player
	hero   uint64
	skin   uint64 // the star's skin theme for hero (25012 +0x18, the intro model's look)
	intro  uint64 // the star's highlight intro for hero (25012 +0x38; 0: none known, a hero bot)
	entity uint32
	view   uint32     // the body the reel is seen from
	pose   *reel.Pose // the star's transform at the play: the intro poses the hero there (25012 +0x50/+0x5C/+0x68)
	cutAt  int        // the tick the best play's reel is cut at (0: cut)
	reel   []byte
	id     int32 // the replay id 0xD94 made (0: none)
	sent   bool
	// ready are the payloads of the best play's frames made before its cut (potgPrepare), by tick; readyFor is the viewer whose
	// views they are made from, readyNext the next tick to make.
	ready     map[uint32]reel.Ready
	readyFor  *Player
	readyNext int
	// keys are the full key frames the cut's first frame asks, made before it (potgPrepare): readyFirst is that frame's tick (0:
	// not found yet), keysDone that keys holds them all.
	keys       map[uint32]reel.ReadyKey
	readyFirst int
	keysDone   bool
}

// potgScore takes the "potg" records of a ledger order and moves the best play when one beats it.
func (m *Match) potgScore(o nodes.Order) {
	scored := len(m.potg.records)
	for _, e := range o.Ledger {
		if e.Kind != nodes.LedgerPOTG || !expr.ValidEntity(e.Target) {
			continue
		}
		r := potgRecord{tick: m.tick, target: m.potgCredit(e.Target), key: e.Key, amount: e.Amount, id: fmt.Sprint(e.ID), factor: e.Flag}
		m.potg.records = append(m.potg.records, r)
		m.potgAnchorAt(r)
	}
	if len(m.potg.records) > scored { // with no record the anchors are as the last pick left them
		m.potgPick()
		m.potgTrim()
	}
}

// potgTrimAt is how many records or anchors no reckoning reads any more potgTrim lets gather, and then only once they are half
// the slice, so a drop's move costs each one once.
const potgTrimAt = 256

// potgTrim drops the records before the window of a play of this tick (potgPlayScore reads none of them again: the ticks only
// go on) and the anchors both picks have folded (potgPick's and highlightPick's settled bests are kept by value). Kept, they
// grew by about 8 a kill for the match's whole life, and their stars kept removed hero bots.
func (m *Match) potgTrim() {
	s, h := &m.potg, &m.top
	old := sort.Search(len(s.records), func(i int) bool { return s.records[i].tick > m.tick-potgWindowTicks })
	if old >= potgTrimAt && 2*old >= len(s.records) {
		s.records = slices.Delete(s.records, 0, old)
	}
	if n := min(s.folded, h.folded); n >= potgTrimAt && 2*n >= len(s.anchors) {
		s.anchors = slices.Delete(s.anchors, 0, n)
		s.folded -= n
		h.folded -= n
	}
}

// potgAnchorAt scores the play of r's target and key at r's tick again (a later record of the same tick can be a factor).
func (m *Match) potgAnchorAt(r potgRecord) {
	score := m.potgPlayScore(r.target, r.key, r.tick)
	for i := len(m.potg.anchors) - 1; i >= 0 && m.potg.anchors[i].rec.tick == r.tick; i-- {
		if a := &m.potg.anchors[i]; a.rec.target == r.target && a.rec.key == r.key {
			a.score = score
			return
		}
	}
	m.potg.anchors = append(m.potg.anchors, potgAnchor{rec: r, score: score, star: m.potgStar(r.target)})
}

// potgPlayScore is the play of target and key at tick: the sum of its moments in the window up to tick, each moment the sum
// of its points times the product of its factors.
func (m *Match) potgPlayScore(target uint32, key uint64, tick int) float64 {
	type moment struct {
		tick int
		id   string
	}
	points, factors := map[moment]float64{}, map[moment]float64{}
	var order []moment
	records := m.potg.records // in tick order: each is taken at the match's tick
	first := sort.Search(len(records), func(i int) bool { return records[i].tick > tick-potgWindowTicks })
	for _, q := range records[first:] {
		if q.target != target || q.key != key || q.tick <= tick-potgWindowTicks || q.tick > tick {
			continue
		}
		k := moment{q.tick, q.id}
		if _, seen := factors[k]; !seen {
			factors[k] = 1
			order = append(order, k)
		}
		if q.factor {
			factors[k] *= q.amount
		} else {
			points[k] += q.amount
		}
	}
	score := 0.0
	for _, k := range order {
		score += points[k] * factors[k]
	}
	return score
}

// potgPick makes the highest scored play with a star the best play (the earliest of equal ones); a new best is cut again.
// Only the anchors of this tick can change (potgAnchorAt), so those of the ticks before are folded into settled once, in
// order, and a pick goes on from there over this tick's.
func (m *Match) potgPick() {
	s := &m.potg
	var best *potgAnchor
	if s.settled.star != nil {
		best = &s.settled
	}
	better := func(a *potgAnchor) {
		if a.star != nil && (best == nil || a.score > best.score) {
			best = a
		}
	}
	for ; s.folded < len(s.anchors) && s.anchors[s.folded].rec.tick < m.tick; s.folded++ {
		better(&s.anchors[s.folded])
	}
	if best != nil {
		s.settled = *best
	}
	for i := s.folded; i < len(s.anchors); i++ {
		better(&s.anchors[i])
	}
	if best == nil {
		return
	}
	r := best.rec
	if s.has && s.best.tick == r.tick && s.best.target == r.target && s.best.key == r.key {
		s.score = best.score
		return
	}
	star := best.star
	s.best, s.score, s.has = r, best.score, true
	s.star, s.hero, s.entity, s.view = star, star.heroGUID(), star.entity, star.body
	s.intro = star.intros[s.hero]
	s.skin = uint64(star.skinFor(s.hero).Theme)
	s.pose = m.potgPose(star)
	s.cutAt, s.reel = r.tick+potgLead, nil
	s.ready, s.readyFor, s.keys, s.readyFirst, s.keysDone = nil, nil, nil, 0, false
}

// potgPose is the transform 25012 +0x50/+0x5C/+0x68 gives the intro's posing hero (reel.Candidate.Pose): the map's intro marker
// (potgMarker) where the map has one, else the star's body (else player entity) transform at the best play's tick.
// DATA (0x3B6): the intro poses the hero and aims its camera at #1359 (n1 CameraLookAt focus #1359 + (0,1.2,0), eye that plus
// #433 * 4.5 turned about Y by STUConfigVarRotateVectorByDegrees; #433 = the entity's visual forward, n8). n12 sets #1359 to the first entity tagged
// #2797 = 0x0D6000000000007D (0x3CA n6 init[1]); only when no such entity exists and the client plays a highlight (n21
// STUConfigVarIsModeHighlight, client mode 9) does n17 make the CosmeticEntity 0x14DF that this pose places (STUConfigVarHighlightGetPosition position,
// STUConfigVarHighlightGetFacing forward, STUConfigVarHighlightGetUp up, the evaluators // reading candidate 0 +0x50/+0x5C/+0x68, their
// only readers besides the store), and #1359 = it. So the pose stands in for the marker: given the marker's frame, that path
// stages the hero where the live intro does; given the play spot it stood the hero (and the camera 4.5 m off it) wherever the
// star was, in a wall or in the air. Nil when neither is known.
func (m *Match) potgPose(star *Player) *reel.Pose {
	if p, ok := m.potgMarker(); ok {
		return markerPose(p.Position, p.Rotation)
	}
	f, ok := expr.Frame{}, false
	if star.hasBody {
		f, ok = m.scriptFrame(star.body)
	}
	if !ok {
		f, ok = m.scriptFrame(star.entity)
	}
	if !ok {
		return nil
	}
	x, y, z, w := f.Rotation[0], f.Rotation[1], f.Rotation[2], f.Rotation[3]
	fwd := [3]float64{2 * (x*z + w*y), 2 * (y*z - w*x), 1 - 2*(x*x+y*y)} // q (0,0,1) q*
	return &reel.Pose{At: [3]float64{f.Origin.X, f.Origin.Y, f.Origin.Z}, Forward: fwd, Up: [3]float64{0, 1, 0}}
}

// potgMarker is the map's intro marker as the client finds it: of the placeables the entry creates (maps.Placeables, made in
// index order, so first in the client's tag list: walks the tag's entities in their list order and returns the
// first that passes), the first that carries guidname.TagPotgIntro (its definition's target tags, else its placement's: graph.Store.Points).
// King's Row's two (0x07A4 at placeable 6 and a 0x0176 one at 787) give placeable 6. false on a map with none.
func (m *Match) potgMarker() (graph.Point, bool) {
	return introMarker(m.deps.Graphs, m.maps.MapGUID, m.maps.Placeables)
}

// introMarker is potgMarker for a map and the flat indices of the placeables its entry creates.
func introMarker(store *graph.Store, mapGUID uint64, entered []int) (graph.Point, bool) {
	if store == nil {
		return graph.Point{}, false
	}
	first, ok := store.FirstEntity(mapGUID)
	if !ok {
		return graph.Point{}, false
	}
	var best graph.Point
	found := false
	for _, p := range store.Points(mapGUID) {
		if !slices.Contains(p.Tags, guidname.TagPotgIntro) || !slices.Contains(entered, p.Index+first) {
			continue
		}
		if !found || p.Index < best.Index {
			best, found = p, true
		}
	}
	return best, found
}

// markerPose is a placement's frame as the cosmetic's three vectors: its position, its rotation (x y z w) applied to +Z
// (forward, as the body's in potgPose) and to +Y (up).
func markerPose(at [3]float64, q [4]float64) *reel.Pose {
	x, y, z, w := q[0], q[1], q[2], q[3]
	if x == 0 && y == 0 && z == 0 && w == 0 {
		w = 1
	}
	fwd := [3]float64{2 * (x*z + w*y), 2 * (y*z - w*x), 1 - 2*(x*x+y*y)}
	up := [3]float64{2 * (x*y - w*z), 1 - 2*(x*x+z*z), 2 * (y*z + w*x)}
	return &reel.Pose{At: at, Forward: fwd, Up: up}
}

// potgCredit is whom a record of target scores for: a made entity's player master (his body, else his player entity), as
// the kill's credit, stats and elimination go to him (madeGun); else target. The victim's 0x1D8 scores the killer it is told
// (0x3E param 0x12 into #392, n49..n97), the killer is the pet itself for a pet's kill (combat.died: killer.Body()), and
// a pet stars no one (U-0042; the master's own scoring of the kill is his Eliminated: combat.Mastered). Every made
// entity inherits its maker's master (entities.Set.masterOf), so a pet's pet (Echo's copy's turret) credits the player too.
// The score server is not in the client (STUStatescriptActionScorePOTG is SERVER-ONLY); the master's credit is the rule the
// stock game shows (a turret's kills play as Torbjorn's).
func (m *Match) potgCredit(target uint32) uint32 {
	if m.made == nil {
		return target
	}
	e := m.made.Get(target)
	if e == nil {
		return target
	}
	p := m.masterOf(e.Master)
	if p == nil {
		return target
	}
	if p.hasBody {
		return p.body
	}
	return p.entity
}

// potgStar is the player whose body or player entity target is.
func (m *Match) potgStar(target uint32) *Player {
	for _, p := range m.players {
		if !p.gone && (p.entity == target || (p.hasBody && p.body == target)) {
			return p
		}
	}
	return nil
}

// potgCut cuts the best play's reel once its tick has come: viewer's views (the star's own, else the first viewer with a game).
func (m *Match) potgCut(viewer *Player, force bool) {
	s := &m.potg
	if !s.has || s.cutAt == 0 || viewer != s.star && s.star.HasClient() {
		return
	}
	if !force && m.tick < s.cutAt {
		m.potgPrepare(viewer)
		return
	}
	write := func(w reel.World, frames []reel.Frame) ([]byte, error) { return reel.WriteReady(w, frames, s.ready) }
	data, err := m.cutReelWith(write, viewer, s.view, s.best.tick-potgBefore, min(m.tick, s.best.tick+potgLead), m.deps.Messages, s.keys)
	if err != nil {
		m.warnf("[reel] play of the game: %v", err)
	}
	if len(data) > 0 {
		s.reel, s.cutAt, s.ready, s.readyFor, s.keys, s.readyFirst, s.keysDone = data, 0, nil, nil, nil, 0, false
		m.dumpHistory("potg", s.best.tick-potgBefore, min(m.tick, s.best.tick+potgLead))
	}
}

// potgPrepareKeys is how many of the full key frames the cut's first frame asks potgPrepare makes a tick: a cut of 12 players
// asked them in 1.2 to 1.8 ms of its tick, on 8 goroutines (2026-12-19).
const potgPrepareKeys = 8

// potgPrepareTicks is how many ticks of the best play's frames potgPrepare makes a tick: the 625 ticks of the window before the
// play in 13 ticks, about 0.3 ms each, then the tick that came, well before the cut 2 s after the play.
const potgPrepareTicks = 48

// potgPrepare makes, before the best play's cut, the payloads of some of its frames each tick, from the views the cut will
// read (the star's, else the first viewer's with a game to ask): the cut then writes only the frames that build a record (from
// the match's state at the cut), the snapshot frame and those of the last ticks, and any frame that is not the one made before
// (reel.WriteReady). A cut of 750 ticks of 12 players was 8 to 12 ms of its tick, and with a heavy tick under it went past a
// tick's 16 ms (2026-12-19). Its frames are made two ticks after their tick, when the views hold all of it.
func (m *Match) potgPrepare(viewer *Player) {
	s := &m.potg
	if s.readyFor == nil {
		s.readyFor, s.readyNext, s.ready, s.keys = viewer, s.best.tick-potgBefore, map[uint32]reel.Ready{}, map[uint32]reel.ReadyKey{}
	}
	if viewer != s.readyFor {
		return
	}
	if s.readyFirst != 0 && !s.keysDone {
		s.keysDone = m.reels.PrepareKeys(viewer.reelKey(), s.readyFirst, potgPrepareKeys, s.keys)
	}
	to := min(m.tick-2, s.best.tick+potgLead, s.readyNext+potgPrepareTicks-1)
	if to < s.readyNext {
		return
	}
	said, view, body := m.cutViews(viewer, s.view)
	for _, f := range m.reels.Frames(viewer.reelKey(), said, s.readyNext, to, reelNotice(m.deps.Messages)) {
		if s.readyFirst == 0 {
			s.readyFirst = int(f.Tick) // the cut's first frame (reel.Views.CutSaid): no frame of the window comes before it
		}
		if r, ok := reel.PrepareFrame(f, view, body); ok {
			s.ready[f.Tick] = r
		}
	}
	s.readyNext = to + 1
}

// potgWindow answers STUConfigVarGetServerTime and STUConfigVarPlayOfTheGameTime (modescript.Config.PlayOfTheGame): both the best play's anchor in match
// seconds; false with no play.
func (m *Match) potgWindow() (start, end float64, ok bool) {
	if !m.potg.has {
		return 0, 0, false
	}
	t := float64(m.potg.best.tick) * reel.TickSeconds
	return t, t, true
}

// potgMake answers 0xD94 n8's make replay (modescript.Config.MakeReplay): the id the best play's reel is filed under.
func (m *Match) potgMake(o nodes.Order) (int, bool) {
	s := &m.potg
	if !s.has {
		return 0, false
	}
	// 0xD94's start m_desiredStartTime (0x1FFD) is max(0, anchor - 10 s) from potgWindow's answers (n5, n4, n2); another make of the
	// mode's graphs (Lucioball's goal replay 0xF9D n157) is not the Play of the Game's
	t := float64(s.best.tick) * reel.TickSeconds
	if start, given := o.Fields[stuname.M_desiredStartTime]; !given || math.Abs(expr.Float(start)-max(0, t-potgBefore*reel.TickSeconds)) > 0.05 {
		return 0, false
	}
	if s.reel == nil {
		for _, p := range m.players {
			if p.HasClient() && (p == s.star || !s.star.HasClient()) {
				m.potgCut(p, true)
				break
			}
		}
	}
	if s.reel == nil {
		return 0, false
	}
	if s.id == 0 {
		m.killCams++ // the match's replay ids (killCamReel)
		s.id = m.killCams
	}
	m.logf("play of the game: replay %d made, %d bytes, star %s (entity %08X, hero %X) at tick %d, score %g",
		s.id, len(s.reel), s.star.Name(), s.entity, s.hero, s.best.tick, s.score)
	return int(s.id), true
}

// potgSend is 0xD94 n7's send replay (STUStatescriptActionTransferReplayReel, kind 2): every player with a game gets the reel and the candidate.
func (m *Match) potgSend(o nodes.Order) {
	s := &m.potg
	if o.Class != sendReplayClass || expr.ToInt(o.Fields[stuname.M_transferType], -1) != potgKindSend || s.id == 0 || s.sent ||
		expr.ToInt(o.Fields[stuname.M_reelID], -1) != int(s.id) {
		return
	}
	s.sent = true
	c := reel.Candidate{Index: 0, Hero: s.hero, Skin: s.skin, Intro: s.intro, Name: s.star.Name(), POTG: true, Entity: s.entity, ReplayID: s.id, Pose: s.pose}
	for _, p := range m.players {
		if p.gone || !p.HasClient() {
			continue
		}
		if _, err := reel.SendPOTG(p, m.combat.ReelIDs(), c, s.reel); err != nil {
			m.warnf("[reel] play of the game to %s: %v", p.Name(), err)
			continue
		}
		p.potgCandidateSent = true
		m.logf("play of the game: replay %d to %s (%d bytes)", s.id, p.Name(), len(s.reel))
	}
}
