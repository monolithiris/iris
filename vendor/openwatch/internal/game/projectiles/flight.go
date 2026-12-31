// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"openwatch/internal/bits"
	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// Turn tells every client that has the shot's projectile entity where it now is and how fast and which way it flies (a
// deflection turned it). Seen working on the deflecting hero's own client; other clients are not tested yet.
func (p *Projectiles) Turn(shot *Shot, position, velocity Vec, tick int) {
	for _, id := range slices.Concat(shot.SeenIDs, shot.BoundIDs) {
		for _, viewer := range p.viewers(shot.Player) {
			if viewer.Slot() != int(id[0]) || !viewer.Connected() {
				continue
			}
			update := world.NewEntityUpdate(id[1])
			update.Ch2 = Turn(uint32(tick+p.t.TurnAhead), position, velocity)
			p.sendFlight(shot, viewer, update)
		}
	}
}

// Stuck tells every client that has the shot's projectile entity that it stuck (StuckRecord): where, to which body at
// which offset in the body's frame, which way it faces there (direction: the hit's normal in that frame, Stuck.Direction),
// and for how many seconds at most (hold; the let-go frame is counted from the state's), and how many times it has stuck now
// (sticks, Stuck.Sticks).
func (p *Projectiles) Stuck(shot *Shot, position Vec, carrier uint32, offset, direction Vec, hold float64, sticks, tick int) {
	frame := uint32(tick + p.t.TurnAhead)
	frames := math.Max(0, math.Min(math.Round(hold/world.TickSeconds), math.MaxUint32))
	st := Stuck{Sticks: uint32(max(sticks, 0)), Until: uint32(min(uint64(frame)+uint64(frames), math.MaxUint32)), Carrier: carrier, Offset: offset, Direction: direction}
	holds := p.holdsHit(shot.Definition, carrier != 0)
	if holds && carrier != 0 {
		st.Struck = []uint32{carrier}
	}
	shot.stick, shot.stickAt, shot.hasStick = st, position, true
	p.tellStick(shot, frame, position, st)
	// The owner's own copy holds its hit, on a wall as on a body, and plays the hit's look only on a state: a body's when the
	// state names the body, a wall's on any state within 0.4 s of the hit, or it is dropped. A
	// copy confirmed later is told at its confirmation.
	if !holds {
		return
	}
	shot.stuck = &stuckState{position: position, st: st}
	p.tellStuck(shot, shot.Created, tick)
}

// Rests keeps the shot's copies where the server's projectile came down, as the kept entity's look (combat.keepStopped): a flight with no
// stick block rests on the client by itself and goes only with the entity, and a state in every tick it is off that point holds it at
// the entity's place (holdCopy). RUN 20261102-235931-d_ult_on_bot: without it the copy went 0.06 s after the landing (Flown), and the
// made entity stood at the throw's place on the client, as component 50 places it, so nothing stood where the drone is. RUN
// 20261103-003842-own_ult: a stuck record instead (StuckRecord, a mine's) took the copy off the screen with no stick block: not used.
func (p *Projectiles) Rests(shot *Shot, position Vec) {
	shot.rests, shot.stickAt = true, position
}

// holdCopy tells the copies of a resting shot where its entity stands: an alive state with no speed, in each tick, as the client flies a copy on
// under its volley's fall from a state (INFERRED; origin/Mei-Jessica's recording of 2026-10-21 20:01 has them rise and hover this way).
func (p *Projectiles) holdCopy(shot *Shot, position Vec, tick int) {
	shot.stickAt = position
	if math.Abs(position[0]-shot.Hit[0])+math.Abs(position[1]-shot.Hit[1])+math.Abs(position[2]-shot.Hit[2]) < 0.01 {
		return
	}
	frame := uint32(tick + p.t.TurnAhead)
	for _, id := range shot.Created {
		update := world.NewEntityUpdate(id)
		update.Ch2 = Turn(frame, position, Vec{})
		owner(shot.Player).Queue(update)
	}
	for _, id := range shot.SeenIDs {
		for _, viewer := range p.viewers(shot.Player) {
			if viewer.Slot() == int(id[0]) && viewer.Connected() {
				update := world.NewEntityUpdate(id[1])
				update.Ch2 = Turn(frame, position, Vec{})
				to(viewer, shot.Player).Queue(update)
			}
		}
	}
}

func (p *Projectiles) tellStick(shot *Shot, frame uint32, position Vec, st Stuck) {
	for _, id := range slices.Concat(shot.SeenIDs, shot.BoundIDs) {
		for _, viewer := range p.viewers(shot.Player) {
			if viewer.Slot() != int(id[0]) || !viewer.Connected() {
				continue
			}
			update := world.NewEntityUpdate(id[1])
			update.Ch2 = Stick(frame, position, st)
			p.sendFlight(shot, viewer, update)
		}
	}
}

func (p *Projectiles) sendFlight(shot *Shot, viewer Player, update *world.EntityUpdate) {
	out := to(viewer, shot.Player)
	if shot.ownerLease == update.Entity && viewer.Slot() == shot.Player.Slot() &&
		(!shot.HasCreated || shot.CreatedTick >= p.tick) {
		p.held = append(p.held, heldRecord{viewer: out, update: update, tick: p.tick, confirm: shot})
		return
	}
	out.Queue(update)
}

// StuckMoved tells the clients that a shot stuck on a wall stands somewhere else now, when its kept entity's graph moved it. CODE: the place the
// client draws a projectile entity from is component 50's flight state and the state record fills that
// block, so a kept entity's movement records do not move it (run 20261102-154009: the mines' y stayed at 0.23 with the server's 1 m
// higher). HYPOTHESIS: a later state record is taken after the client's own stop; refuted by a mine that does not rise.
func (p *Projectiles) StuckMoved(shot *Shot, position Vec, tick int) {
	if shot.rests {
		p.holdCopy(shot, position, tick)
		return
	}
	if !shot.hasStick || shot.stick.Carrier != 0 || shot.stickAt == position {
		return
	}
	shot.stickAt, shot.stick.Offset = position, position
	p.tellStick(shot, uint32(tick+p.t.TurnAhead), position, shot.stick)
}

// HoldsHits says whether the definition's copies hold the hits they find until a state names the body: its visual's
// m_delayCollisionEffectsBasedOnLatency. plays a held hit for an id in the state's list +176 and drops it on any other state.
func (p *Projectiles) HoldsHits(definition uint64) bool {
	if p.cfg.Graphs == nil {
		return false
	}
	e, ok := p.cfg.Graphs.Definition(definition)
	return ok && data.Truthy(e.ComponentFields["STUProjectileVisualComponent"][stuname.M_delayCollisionEffectsBasedOnLatency])
}

// holdsHit says whether the definition's copies hold a hit of this kind until a state comes: Projectile_DeferEndEvent
// holds an end event when the visual's m_delayCollisionEffectsBasedOnLatency (+0xFD) is set or its kind's own flag, an entity
// hit's m_delayTargetEffectBasedOnLatency (+0xFF; Junkrat's frag 0x385 and Sigma's spheres hold only that one) and a wall's
// m_delayNonTargetEffectBasedOnLatency (+0x100). A held entity hit plays only for a state whose list +176 names the body
// , so such a finish must name it.
func (p *Projectiles) holdsHit(definition uint64, onBody bool) bool {
	if p.HoldsHits(definition) {
		return true
	}
	if p.cfg.Graphs == nil {
		return false
	}
	e, ok := p.cfg.Graphs.Definition(definition)
	if !ok {
		return false
	}
	own := "m_delayNonTargetEffectBasedOnLatency"
	if onBody {
		own = "m_delayTargetEffectBasedOnLatency"
	}
	return data.Truthy(e.ComponentFields["STUProjectileVisualComponent"][own])
}

// Expired is told the shot's flight ran out (its lifetime or range) at position: the stock expiry
// sets the state's expiry byte and finishes it, and the copies' held expire plays on that state (FlightState_PlayExpire
// plays a held expire on any state, and the expire from a finished state with the expiry byte when the copy played
// none). A shot that ends with no release (one that rests as its entity's look) finishes so; before, its destroy carried no
// state and the owner's held expire (Sigma's spheres) never played.
func (p *Projectiles) Expired(shot *Shot, position Vec) {
	shot.expired, shot.expiredAt = true, position
}

// stuckState is what a shot that stuck tells its owner's copies.
type stuckState struct {
	position Vec
	st       Stuck
}

// tellStuck sends the shot's stick to the owner's confirmed copies entities.
func (p *Projectiles) tellStuck(shot *Shot, entities []uint32, tick int) {
	if shot.stuck == nil || shot.Player == nil || !shot.Player.Connected() {
		return
	}
	for _, entity := range entities {
		update := world.NewEntityUpdate(entity)
		update.Ch2 = Stick(uint32(tick+p.t.TurnAhead), shot.stuck.position, shot.stuck.st)
		owner(shot.Player).Queue(update)
	}
}

// Landed is told where the server's projectile hit a body or a wall, and the body (0: a wall): the client's copies are
// finished there (a finished state in their destroy), not left to fly on to the release.
// It comes before Flown. explosive: the projectile holds an explosion (the release), which the client's copy still plays.
func (p *Projectiles) Landed(shot *Shot, at Vec, explosive bool, struck uint32) {
	shot.Hit, shot.HasHit, shot.Plain, shot.Struck = at, true, !explosive, struck
}

// FinishedItself is told the client's copy ended on its own, at the let-go frame the stuck record gave it: its destroy carries no
// state. A finished state there plays the copy's impact again where it stuck, a release one more explosion.
func (p *Projectiles) FinishedItself(shot *Shot) {
	shot.Plain, shot.SelfEnded = true, true
}

// finishing is the ch2 of a copy's destroy: for a projectile that hit something the finished state at the hit (with the release's
// count when it holds an explosion, so the client's copy stops and explodes there, not where it would have met the map), else the
// release alone for a rocket that exploded, else nothing. A server shot's (a training bot's) also names the body it struck, so
// that the watching clients play its hit there, with a release count of one when it holds an explosion; its end at a wall is a
// player's. A plain server shot (no explosion) gets no count, as a player's plain shot: the count is one impact more than the
// copy played, so every hero bot's Orb of Destruction (0x0236) that met a body burst a
// second time there for every client (s154, user: a Zenyatta bot's orbs explode where they hit). A player's shot names the
// body when its copies hold their hits (HoldsHits), or they drop the hit unplayed; others' copies play their hits themselves,
// and it names none.
func (p *Projectiles) finishing(shot *Shot, tick int, explode bool) *bits.Writer {
	explode = explode && !shot.Plain // a hit that holds no explosion has no release: its count played an impact the copy had played
	var struck []uint32
	count := uint32(0)
	if shot.Server && shot.Struck != 0 {
		struck = []uint32{shot.Struck}
		if !shot.Plain {
			count = 1
		}
	} else if shot.Struck != 0 && p.holdsHit(shot.Definition, true) {
		struck = []uint32{shot.Struck}
	}
	switch {
	case shot.HasHit && explode:
		return Finish(uint32(tick+ReleaseAhead), shot.Hit, 1, p.flags(), struck)
	case explode:
		return Release(uint32(tick+ReleaseAhead), 1)
	case shot.HasHit:
		return Finish(uint32(tick+p.t.TurnAhead), shot.Hit, count, p.flags(), struck)
	case shot.expired:
		at := shot.expiredAt
		if shot.rests {
			at = shot.stickAt // its entity's graphs may have moved it after the stop (holdCopy): it finishes where it stands
		}
		flags := p.flags()
		return Finish(uint32(tick+p.t.TurnAhead), at, 0, [2]bool{true, flags[1]}, nil)
	}
	return nil
}

// Flown is told the server's rocket ended after seconds: the release goes a little after the client's would.
func (p *Projectiles) Flown(shot *Shot, seconds float64) {
	if shot.Spawn == guidname.EntityField || shot.HasRelease || shot.rests {
		return
	}
	start := shot.Frame
	if len(shot.Reports) > 0 {
		start = max(start, shot.Reports[0][0])
	}
	margin := p.t.ReleaseMargin
	if shot.Server || shot.Plain || shot.Local {
		margin = p.t.ServerMargin // nothing of the client's flies ahead of it: the copy ends where the server's did
	}
	shot.ReleaseAt, shot.HasRelease = start+int(math.Ceil(seconds*1000/FrameMS))+margin, true
}

// Update steps every shot to this tick and forgets the leased definitions of the scripts no player has now.
func (p *Projectiles) Update(tick int) {
	p.tick = tick
	for _, shot := range slices.Clone(p.shots) {
		if err := p.step(shot, tick); err != nil {
			p.cfg.Log.Warnf("[game] %s: projectile %X failed: %v", p.cfg.Arena.Label(), shot.Definition&0xFFFF, err)
			p.remove(shot)
		}
	}
	if len(p.defsCache) == 0 {
		return
	}
	players := p.cfg.Arena.Players()
	for script := range p.defsCache {
		if !slices.ContainsFunc(players, func(pl Player) bool { return pl.Script() == script }) {
			delete(p.defsCache, script)
		}
	}
}

func (p *Projectiles) remove(shot *Shot) {
	p.shots = slices.DeleteFunc(p.shots, func(s *Shot) bool { return s == shot })
	shot.Ended = true
}

// shooterHere reports whether a player's shot still has its shooter: connected, and the body that fired it is their own or the
// pet they drive now (shooterOf). A shot of their own body flies on while they drive a pet: a frag in flight vanished when
// Junkrat cast the RIP-Tire.
func (s *Shot) shooterHere() bool {
	p := s.Player
	if !p.Connected() || !p.HasBody() {
		return false
	}
	body, _ := shooterOf(p)
	return body == s.Body || p.Body() == s.Body
}

// script is the statescript of the body that fired the shot: Script, or the player's own for a shot made without it.
func (s *Shot) script() *driver.BodyScript {
	if s.Script != nil {
		return s.Script
	}
	return s.Player.Script()
}

// Orphaned reports whether a player's shot has lost its shooter (they left, or have another body or no script): it
// ends at its next step.
func (s *Shot) Orphaned() bool {
	return !s.Server && (!s.shooterHere() || s.script() == nil)
}

// Drop ends a shot at once with no release: its server projectile ended without landing.
func (p *Projectiles) Drop(shot *Shot, tick int) {
	if shot.rests {
		shot.HasHit = false // it goes where it stands, with its entity: no impact; one that ran out finishes there with the expiry byte
	}
	if !shot.Ended {
		_ = p.end(shot, tick, false)
	}
}

func (p *Projectiles) step(shot *Shot, tick int) error {
	if shot.Server || shot.Watched {
		if shot.rests {
			return nil // its end is the kept entity's (combat.endStood)
		}
		// no owner frames and no confirmation: it ends where the server's projectile did (Flown), else at its bound
		due, haveDue := shot.ReleaseAt, shot.HasRelease
		if !haveDue {
			due = shot.Frame + shot.Bound + p.t.ReleaseMargin
		}
		if tick >= due || shot.Orphaned() {
			return p.end(shot, tick, shot.Watched && !shot.Orphaned())
		}
		return nil
	}
	script := shot.script()
	alive := shot.shooterHere()
	if !alive || script == nil {
		return p.end(shot, tick, alive && !shot.Hitscan)
	}
	p.takeReport(shot, script.Reports(), script.ReportCount())
	p.confirm(shot, script, tick)
	if shot.Spawn == guidname.EntityField {
		return p.field(shot, tick)
	}
	if shot.rests {
		return nil // its end is the kept entity's (combat.endStood)
	}
	p.finishOwnerAtHit(shot, tick)
	due, haveDue := shot.ReleaseAt, shot.HasRelease
	switch {
	case shot.Hitscan && shot.HasCreated:
		due, haveDue = shot.CreatedTick+shot.Bound, true // nothing flies: the entity is there to be seen for a time (H6)
	case !haveDue && shot.HasCreated:
		due, haveDue = shot.CreatedTick+shot.Bound+p.t.ReleaseMargin, true // no flight from the server: the bound
	case !haveDue && shot.Local && tick >= shot.Frame+shot.Bound+p.t.ReleaseMargin:
		due, haveDue = tick, true // a copy the server flew no projectile for (a hitscan's): it lives its bound
	}
	if haveDue && tick >= due && (len(shot.Created) > 0 || shot.Local) {
		return p.end(shot, tick, !shot.Hitscan)
	}
	return nil
}

// laterShot reports whether the body's same volley state fired again since the shot, at most at k. The owner's frame with the CmFD
// k then belongs to that newer shot. Were it taken for this one, both would confirm the lease id k
// (a weapon that fires again inside the report window, a frag launcher every 41 frames), the owner's client would be
// told to create an entity it has, and to destroy it at the end of each.
func (p *Projectiles) laterShot(shot *Shot, k int) bool {
	for _, other := range p.shots {
		if other != shot && !other.Server && other.Player.Slot() == shot.Player.Slot() && other.Body == shot.Body &&
			other.Instance == shot.Instance && other.State == shot.State && other.Frame > shot.Frame && other.Frame <= k {
			return true
		}
	}
	return false
}

// takeReport keeps the first owner frame after the shot that carries its volley state: the frame that told the client of it.
// An owner delta is made from the base the client acknowledged, so every owner frame until that acknowledgement carries the
// state's key again (driver.Stream.Touched), and a held state's key changes in many frames: those later frames report the
// same shot, not one more. LIVE 2026-11-03 (match A253, Boi, ~100 ms): taking each of them confirmed Blizzard 0x0946 under the
// lease id of every frame (A013080D, 0E, 0F...), each a copy its owner's client was then told to stand (holdCopy) every tick,
// until 2049 entity records waited and the server dropped the game; a stuck Pulse Bomb or a mine was told to stick for each.
func (p *Projectiles) takeReport(shot *Shot, reports []driver.Report, count int) {
	if len(shot.Reports) == 0 {
		for _, r := range reports {
			if r.Number <= shot.SeenReports {
				continue
			}
			if r.Keys[driver.Key{Kind: driver.KindState, A: shot.Instance, B: shot.State}] && shot.Frame <= r.CMFD && r.CMFD <= shot.Frame+p.t.ReportWindow && !p.laterShot(shot, r.CMFD) {
				shot.Reports = append(shot.Reports, [2]int{r.CMFD, r.Last})
				break
			}
		}
	}
	shot.SeenReports = count
}

// confirmFrames are the frames whose lease ids confirm the shot once its report's chunk is acknowledged (acked): its press
// frame alone, the frame the owner's client fired it in and its allocator named it by (one id for each projectile of the
// shot). The report only says when: a create of an id before the client fired it would make an unflown entity and refuse the
// client's own shot. Unreported, the press frame after Unreported frames. The report's CmFD K is not an id of its
// own: K differs from f only when the server stepped more than one command frame before the owner frame went (live 2026-11-03:
// 7% of the shots, K = f+1 or f+2), and a create of id(K) then made a second, unflown copy that a stick or a rest put on screen
// (Junkrat's mine twice, Tracer's Pulse Bomb twice). HYPOTHESIS, not yet verified in client runs: a shot its client did not predict and
// fires when the owner frame corrects it is named by K; it would now go unconfirmed (the client collects it).
func (p *Projectiles) confirmFrames(shot *Shot, acked, tick int) []int {
	switch {
	case len(shot.Reports) > 0:
		if shot.Reports[0][1] > acked || len(shot.Created) > 0 {
			return nil
		}
	case tick < shot.Frame+p.t.Unreported || len(shot.Created) > 0:
		return nil
	}
	return []int{shot.Frame}
}

// ownerGroupUpdates give the owner's own copies of a thrown pet (Junkrat's Concussion Mine, Hanzo's Sonic Arrow, Mei's
// Blizzard drone) their owner's group in a free-for-all, as a made pet's create does (entities.Entity.Create), so the
// owner's client counts its own copy as its own. None in a match of teams, and none for a definition the client builds
// without the group, which it would refuse.
func (p *Projectiles) ownerGroupUpdates(shot *Shot, copies []uint32) []*world.EntityUpdate {
	if p.cfg.PetMaster == nil || p.cfg.Graphs == nil {
		return nil
	}
	word, master, ok := p.cfg.PetMaster(shot.Player)
	if !ok || runtime.TeamOf(word) != runtime.FreeForAllTeam {
		return nil
	}
	if def, ok := p.cfg.Graphs.Definition(shot.Definition); !ok || !clientcomp.Created(def.Components, world.GroupComponent) {
		return nil
	}
	updates := make([]*world.EntityUpdate, len(copies))
	for i, entity := range copies {
		updates[i] = world.NewEntityUpdate(entity)
		updates[i].Op = world.OpUpdate
		updates[i].Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: world.GroupComponent, Values: []any{master}}})
		}
	}
	return updates
}

// confirmCreates are the owner's records that confirm its own copies of a shot: a create of each, then the owner's group on
// them in a free-for-all (ownerGroupUpdates).
func (p *Projectiles) confirmCreates(shot *Shot, copies []uint32) []*world.EntityUpdate {
	theme, golden := skinOf(shot.Player)
	build := ConfirmRecord(shot.Definition, theme, golden)
	updates := make([]*world.EntityUpdate, len(copies))
	for i, entity := range copies {
		updates[i] = world.NewEntityUpdate(entity)
		updates[i].Op, updates[i].Build = world.OpCreate, build
	}
	return append(updates, p.ownerGroupUpdates(shot, copies)...)
}

func (p *Projectiles) confirm(shot *Shot, script *driver.BodyScript, tick int) {
	if shot.Local {
		return // no prediction to confirm: the client made no entity of this shot
	}
	frames := p.confirmFrames(shot, script.Stream.BaseLast(), tick)
	var fresh []uint32
	for _, frame := range frames {
		for _, entity := range p.LeaseIDs(shot.Player, shot.Definition, frame, shot.Count) {
			if !slices.Contains(shot.Created, entity) && !slices.Contains(fresh, entity) {
				fresh = append(fresh, entity)
			}
		}
	}
	if len(fresh) == 0 {
		return
	}
	shot.Created = append(shot.Created, fresh...)
	if !shot.HasCreated {
		shot.CreatedTick, shot.HasCreated = tick, true
	}
	if shot.ownerLease != 0 {
		return // the made entity's create confirms this ID
	}
	owner(shot.Player).Queue(p.confirmCreates(shot, fresh)...)
	p.tellStuck(shot, fresh, tick)
	var reported []int
	for _, r := range shot.Reports {
		reported = append(reported, r[0])
	}
	ids := make([]string, len(fresh))
	for i, e := range fresh {
		ids[i] = fmt.Sprintf("%08X", e)
	}
	p.cfg.Log.Infof("[game] %s: %s's projectile %04X (frame %d, reported at %v) confirmed as %s",
		p.cfg.Arena.Label(), shot.Player.Name(), shot.Definition&0xFFFF, shot.Frame, reported, strings.Join(ids, " "))
}

// end destroys the projectile's ids on its owner's client (with the release when it holds an explosion) and its field
// entities on every client.
func (p *Projectiles) end(shot *Shot, tick int, explode bool) error {
	p.remove(shot)
	if shot.Kept {
		return nil // the made entity is its graphs' to end (FiredAs)
	}
	explode = explode && !shot.SelfEnded
	seen := map[[2]uint32]bool{}
	for _, id := range shot.SeenIDs {
		seen[id] = true
	}
	for _, id := range append(slices.Clone(shot.FieldIDs), shot.SeenIDs...) {
		slot, entity := int(id[0]), id[1]
		for _, viewer := range p.viewers(shot.Player) {
			if viewer.Slot() != slot || !viewer.Connected() {
				continue
			}
			update := world.NewEntityUpdate(entity)
			update.Op = world.OpDestroy
			if seen[id] {
				update.Ch2 = p.finishing(shot, tick, explode)
			}
			to(viewer, shot.Player).Queue(update)
		}
	}
	if explode && shot.FinishBound {
		p.finishBound(shot, tick)
	}
	if shot.ownerFinished {
		return nil // finished at the hit (finishOwnerAtHit)
	}
	p.endOwner(shot, tick, explode)
	return nil
}

// finishBound sends an exploded shot's finish to the made entity its records name (BoundIDs) on an update, not a destroy, for a shot
// marked FinishBound (no mover, an explosion: Sigma's rock; Moira's orbs and Halt get none, as before): the entity
// outlives the shot and its graphs end it, and a client plays a projectile's explosion from its finish state (Sigma's Accretion 0x18B7:
// 1EB9 n0 takes the flight's end, waits 3 s and destroys it). HYPOTHESIS that the client plays the explosion from a finish on an entity
// it keeps; refuted by an Accretion with no explosion on a client.
func (p *Projectiles) finishBound(shot *Shot, tick int) {
	for _, id := range shot.BoundIDs {
		for _, viewer := range p.viewers(shot.Player) {
			if viewer.Slot() != int(id[0]) || !viewer.Connected() {
				continue
			}
			update := world.NewEntityUpdate(id[1])
			update.Ch2 = p.finishing(shot, tick, true)
			to(viewer, shot.Player).Queue(update)
		}
	}
}

// finishOwnerAtHit finishes the owner's copies of a shot whose flight ended on a hit in the tick the server's projectile hit, when the
// copies hold their hits (HoldsHits): such a copy plays its hit's look (a Helix rocket's explosion) only on the server's state
// , so the state is the look's time. The release margin
// (Flown, projectiles.release_margin) waits for a copy still flying on to its release; a copy that holds a hit stopped there when it
// met it, in the same command frame the server's met it in (the owner's commands fly both, combat.StepShots), before the server got
// that command. Before (s159, user: Helix explodes later than it should), the finish went release_margin (6) ticks after the hit,
// counted from the shot's report frame when that was later. The others' copies play their hits themselves: they keep the end.
func (p *Projectiles) finishOwnerAtHit(shot *Shot, tick int) {
	if shot.ownerFinished || !shot.HasHit || !shot.HasRelease || shot.Local || shot.Kept || shot.rests || shot.hasStick ||
		shot.Spawn == guidname.EntityField || len(shot.Created) == 0 || !p.holdsHit(shot.Definition, shot.Struck != 0) {
		return
	}
	shot.ownerFinished = true
	p.endOwner(shot, tick, !shot.Hitscan && !shot.SelfEnded)
}

// endOwner destroys the owner's copies of the shot, with the finish (finishing).
func (p *Projectiles) endOwner(shot *Shot, tick int, explode bool) {
	if !shot.Player.Connected() || len(shot.Created) == 0 {
		return
	}
	updates := make([]*world.EntityUpdate, len(shot.Created))
	for i, entity := range shot.Created {
		updates[i] = world.NewEntityUpdate(entity)
		updates[i].Op = world.OpDestroy
		if shot.Spawn != guidname.EntityField {
			updates[i].Ch2 = p.finishing(shot, tick, explode)
		}
	}
	owner(shot.Player).Queue(updates...)
}

// flags are the two bits a finished state reads after its +260 bit: the client-constants table's projectiles.finish_flags
// word (bit 0 the first, bit 1 the second), the state's bytes +2 and +3 (written by
// the record reader alone). Either takes the finish's own impact away, and a finish here is a hit, no
// expiry: both clear. With both set, a copy the finish reached before its own landing played no contact sound at all (s165,
// user: Junkrat's Steel Trap lands without a sound).
func (p *Projectiles) flags() [2]bool {
	return [2]bool{p.t.FinishFlags&1 != 0, p.t.FinishFlags&2 != 0}
}

// Stuck reports whether the shot's copies were told they stand (Stuck, Rests).
func (s *Shot) Stuck() bool { return s.hasStick || s.rests }

// RestsAt is where the shot's copies are told they stand.
func (s *Shot) RestsAt() Vec { return s.stickAt }
