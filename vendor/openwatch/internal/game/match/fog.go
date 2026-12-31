// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"time"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
	"openwatch/internal/vec"
)

// The fog of war (bodyscript.EnvFog) keeps from a client the movement records of the enemies its player can neither see nor hear: a
// cheat that reads the game's memory then has no place to draw for them. The client holds a body at its newest record (bots_seen.go), so
// a hidden enemy stands where it was last shown, and a record goes again the moment it can be seen.
//
// An enemy counts as seen when a line from one of the viewer's eyes to one of its points meets no face of the map that stops both the
// sight and the shots (collision.Hiding). The eyes are the viewer's own, where it will be in fogLead, and a camera behind the
// body; the points are over its height, at its middle, at both its sides and beside it, further the faster it goes. A tick looks along
// fogLook of these lines, so all are looked along in fogEyes * fogPoints / fogLook ticks. The map's objects (doors, the payload, a
// player's wall) hide nobody. The place where the client still has the hidden body is looked at the same way: a viewer that
// comes to see it is told where the body is, else it saw one that is not there.
//
// Everyone is shown to a player with no living body, and to one that looks down from above (Meteor Strike). The distances and times here are chosen, not read from the client.
//
// What is kept back still goes to the reels, as a kill cam shows its killer behind the wall, and to the ring the hit tests draw the body
// back by, as what flies round a corner has to meet it where it is.
const (
	fogHear    = 25.0 // metres in which a body is heard
	fogMargin  = 0.75 // metres beside its radius that a body is looked for
	fogReach   = 4.0  // metres beside it at most, for one that goes fast
	fogLead    = 0.4  // seconds the look is ahead: the way of the record to the client, and the client's own body ahead of the server's
	fogBehind  = 3.0  // metres the third person camera is behind the eye
	fogAbove   = 1.0  // metres it is over it
	fogHold    = 31   // ticks a body stays shown after it was last seen or heard (0.5 s)
	fogAgain   = 8    // ticks until a body in sight is looked at again
	fogAboard  = 1.0  // metres from the body a player steers in which its own rides inside it (D.Va's pilot, Echo in a copy)
	fogLoud    = 62   // ticks a shot or an ability is heard everywhere (1 s)
	fogLoudUlt = 250  // ticks an ultimate is (4 s)

	fogEyes, fogPoints = 3, 5 * 5 // five heights, five places across
	fogLook            = 10       // lines a tick looks along
	fogRecent          = 4        // walls tried before the map is searched for one: mostly the same few hide a whole body

	// fogRevealed is the variable that an ability which shows an enemy through walls sets on it (Infra-Sight's aura 0x6A n14, Sonic
	// Arrow's 0x10E n9 and six more graphs): 0xC9B n85 names it isRevealed.
	fogRevealed = 7982
	// fogTracker is the target tag of a body whose client outlines the hurt enemies behind walls by itself, without that variable
	// (0x1CF n117: Sombra's Opportunist), and fogHurt the share of its health an enemy is hurt at (n51).
	fogTracker = 0x0D600000000002F4
	fogHurt    = 0.5

	fogReportEvery = 60 * 62 // ticks between a match's lines in the log
)

// fogButtons are the buttons whose use is heard: all but jumping and crouching.
const fogButtons = commands.Fire | commands.Secondary | abilityOne | abilityTwo | ultimateButton | meleeButton

// fogView is what the fog keeps for one viewer.
type fogView struct {
	pairs map[uint32]*fogPair   // by the body each enemy steers
	kept  []*world.EntityUpdate // the records the client does not get this tick
}

// fogPair is a viewer and one enemy's body.
type fogPair struct {
	shown  int  // the tick it was last seen or heard
	looked int  // the tick it was last seen in a look
	hidden bool // the client gets no record of it this tick
	at     fogBody
	// lines are the walls that last stopped the lines to the body, and to where the client has it.
	lines, stale fogLines
}

// fogLines are the lines from the eyes to a body's points: the wall that last stopped each, the last few walls that stopped any of
// them, the line that last met none, and the one the next tick begins with.
type fogLines struct {
	walls      [fogEyes * fogPoints]collision.Wall
	recent     [fogRecent]collision.Wall
	found      int // the walls put in recent so far
	open, next int
}

// fogBody is where a body is looked for.
type fogBody struct {
	feet, velocity [3]float64
	eye, radius    float64
}

// fogCount is the match's part: what its line in the log says, and its view of the map.
type fogCount struct {
	pairs, hidden, reveals, stale int
	spent                         time.Duration
	reported                      int
	of, world                     *collision.World // the map, and the match's own view of it (collision.World.Pinned)
}

// fogStep works out which enemies the viewer's client gets no record of this tick.
func (m *Match) fogStep(viewer *Player) {
	f := &viewer.fog
	clear(f.kept)
	f.kept = f.kept[:0]
	if m.deps.Settings.Body.Get(bodyscript.EnvFog, "off") != "on" {
		f.pairs = nil
		return
	}
	base := m.baseWorld()
	if base == nil || !viewer.hasBody || viewer.spectator() || m.combat.IsDead(viewer) {
		f.pairs = nil
		return
	}
	began := time.Now()
	if f.pairs == nil {
		f.pairs = map[uint32]*fogPair{}
	}
	if m.fogs.of != base {
		m.fogs.of, m.fogs.world = base, base.Pinned()
	}
	eye := m.combat.EyeOf(viewer)
	var eyes *[fogEyes][3]float64
	sees := func(l *fogLines, b fogBody) bool {
		if eyes == nil {
			eyes = fogEyesOf(m.fogs.world, viewer, eye)
		}
		return l.sees(m.fogs.world, eyes, b)
	}
	tracks := slices.Contains(m.tagsOf(viewer.bodyGUID()), fogTracker)
	own, _ := viewer.steered()
	above := own != nil && own.TopDown()
	for _, other := range m.players {
		if other == viewer || other.gone || !other.hasBody {
			continue
		}
		body := other.steeredBody()
		mv, _ := other.steered()
		if body != other.body {
			delete(f.pairs, other.body) // left standing while it steers another: always told
		}
		if mv == nil || !viewer.hostileTo(other) {
			delete(f.pairs, body)
			continue
		}
		pair := f.pairs[body]
		if pair == nil {
			pair = &fogPair{shown: m.tick}
			f.pairs[body] = pair
		}
		if body != other.body && vec.Length(vec.Sub(other.mover.Position, mv.Position)) <= fogAboard {
			f.pairs[other.body] = pair // its record would tell where the hidden one is
		}
		now := fogBodyOf(mv)
		was := pair.hidden
		switch {
		case above || m.fogTold(other) || nearFog(eye, now.feet) || tracks && m.bodyHealth(body) <= fogHurt:
			pair.shown = m.tick
		case !was && m.tick-pair.looked < fogAgain:
			pair.shown = m.tick
		case sees(&pair.lines, now):
			pair.shown, pair.looked = m.tick, m.tick
		case was && (nearFog(eye, pair.at.feet) || (m.tick+int(body))%2 == 0 && sees(&pair.stale, pair.at)):
			pair.shown = m.tick
			m.fogs.stale++
		}
		pair.hidden = m.tick-pair.shown > fogHold
		if !pair.hidden {
			pair.at = now
		}
		m.fogs.pairs++
		if pair.hidden {
			m.fogs.hidden++
		} else if was {
			m.fogs.reveals++
		}
	}
	m.fogs.spent += time.Since(began)
	m.fogReport()
}

// keepsBack reports whether the client does not get this record of an enemy's body or the pet it drives, and keeps it for the reels.
func (f *fogView) keepsBack(u *world.EntityUpdate) bool {
	if pair := f.pairs[u.Entity]; pair == nil || !pair.hidden {
		return false
	}
	f.kept = append(f.kept, u)
	return true
}

// fogTold reports whether everyone may know where the player is: a dead one, one an ability reveals, one that is heard everywhere, and
// one that holds another body, whose record says its place by the holder's.
func (m *Match) fogTold(p *Player) bool {
	if m.combat.IsDead(p) || m.tick < p.loudUntil {
		return true
	}
	if at, ok := m.combat.LastVolleyTick(p.entity); ok && m.tick-at < fogLoud {
		return true
	}
	if _, script := p.steered(); fogReveals(p.bodyScript) || fogReveals(script) {
		return true
	}
	body := p.steeredBody()
	for _, o := range m.players {
		if o == p || o.gone || !o.hasBody {
			continue
		}
		if held := o.shownMovement().Parent; held != nil && held.Entity == body {
			return true
		}
	}
	return false
}

func fogReveals(script *driver.BodyScript) bool {
	if script == nil {
		return false
	}
	v := script.Comp.EntityVar(fogRevealed, false)
	return v != nil && expr.Truthy(v.Value())
}

// fogHeard keeps that the player's command used a weapon or an ability, for as long as it is heard everywhere.
func (m *Match) fogHeard(p *Player, buttons int) {
	switch {
	case buttons&ultimateButton != 0:
		p.loudUntil = max(p.loudUntil, m.tick+fogLoudUlt)
	case buttons&fogButtons != 0:
		p.loudUntil = max(p.loudUntil, m.tick+fogLoud)
	}
}

// fogEyesOf are the places the viewer may look from.
func fogEyesOf(w *collision.World, viewer *Player, eye [3]float64) *[fogEyes][3]float64 {
	eyes := &[fogEyes][3]float64{eye, eye, eye}
	mv, _ := viewer.steered()
	if mv == nil {
		return eyes
	}
	eyes[1] = fogStepFrom(w, eye, combat.Along([3]float64{}, mv.Velocity, fogLead))
	aim := combat.Aim(mv.Yaw, mv.Pitch)
	eyes[2] = fogStepFrom(w, eye, [3]float64{-aim[0] * fogBehind, -aim[1]*fogBehind + fogAbove, -aim[2] * fogBehind})
	return eyes
}

// fogStepFrom is the place a step away from the eye, short of what is in the way.
func fogStepFrom(w *collision.World, eye, step [3]float64) [3]float64 {
	length := vec.Length(step)
	if length < 1e-6 {
		return eye
	}
	way := vec.Normalize(step)
	if hit, _, ok := w.RayHit(eye, way, length, collision.Hiding, nil); ok {
		length = max(0, hit-fogMargin)
	}
	return combat.Along(eye, way, length)
}

func fogBodyOf(mv *mover.Mover) fogBody {
	return fogBody{feet: mv.Position, velocity: mv.Velocity, eye: mv.EyeHeight(), radius: mv.Data().StandRadius}
}

func nearFog(eye, feet [3]float64) bool { return vec.Length(vec.Sub(feet, eye)) <= fogHear }

// fogStride is the step from a line to the next one looked along, so that a tick's lines are spread over the eyes and the points. It
// shares no factor with their number, so every line has its turn.
const fogStride = 32

// sees reports whether a line from one of the eyes reaches one of the body's points, of the lines that have their turn this tick. The
// one that did last is tried first.
func (l *fogLines) sees(w *collision.World, eyes *[fogEyes][3]float64, b fogBody) bool {
	if l.reaches(w, eyes, b, l.open) {
		return true
	}
	for range fogLook {
		n := l.next
		l.next = (n + fogStride) % len(l.walls)
		if (n < fogPoints || eyes[n/fogPoints] != eyes[0]) && l.reaches(w, eyes, b, n) {
			l.open = n
			return true
		}
	}
	return false
}

func (l *fogLines) reaches(w *collision.World, eyes *[fogEyes][3]float64, b fogBody, n int) bool {
	eye, height, across := eyes[n/fogPoints], n%fogPoints/5, n%5-2
	to := vec.Sub(b.feet, eye)
	flat := math.Hypot(to[0], to[2])
	to[1] += b.eye * [5]float64{0.1, 0.35, 0.6, 0.85, 1.1}[height]
	if across != 0 && flat > 1e-6 {
		side := [3]float64{-to[2] / flat, 0, to[0] / flat} // level, at right angles to the line
		way := math.Copysign(b.radius, float64(across))
		if across == -2 || across == 2 {
			way = math.Copysign(b.radius+fogMargin, float64(across))
			if ahead := (side[0]*b.velocity[0] + side[2]*b.velocity[2]) * fogLead; ahead*way > 0 {
				way = max(-fogReach, min(fogReach, way+ahead))
			}
		}
		to = combat.Along(to, side, way)
	}
	length := vec.Length(to)
	if length < 1e-6 {
		return true
	}
	way, own := vec.Normalize(to), &l.walls[n]
	if w.StoppedBy(eye, way, length, own) {
		return false
	}
	for i := range l.recent {
		if w.StoppedBy(eye, way, length, &l.recent[i]) {
			*own = l.recent[i]
			return false
		}
	}
	if !w.Blocked(eye, way, length, collision.Hiding, own) {
		return true
	}
	l.recent[l.found%fogRecent] = *own
	l.found++
	return false
}

// fogReport says once a minute how much the fog hides and what it costs.
func (m *Match) fogReport() {
	c := &m.fogs
	if m.tick-c.reported < fogReportEvery {
		return
	}
	if c.reported != 0 && c.pairs != 0 {
		m.logf("fog: hid %.0f%% of the enemies, showed one again %d times (%d for the place it was last shown at), %.1f ms of work a second",
			100*float64(c.hidden)/float64(c.pairs), c.reveals, c.stale, 1000*c.spent.Seconds()/(float64(m.tick-c.reported)*world.TickSeconds))
	}
	*c = fogCount{reported: m.tick, of: c.of, world: c.world}
}
