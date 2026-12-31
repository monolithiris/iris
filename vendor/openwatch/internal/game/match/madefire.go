// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"

	"openwatch/internal/bits"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
	"openwatch/internal/vec"
)

// The volleys of made entities (Torbjörn's turret 1689 n3/n6, a pet's weapon) report their shots on their own statescript
// (nodes.WeaponVolley.Report -> Comp.Shots) as a player's and a training bot's do; nothing consumed them, so a turret pressed
// its fire control, ran its volley and hit nobody (lv5). madeShots hands them to combat as the shots of a madeGun: the shot
// leaves from the hard point the volley's muzzle names on the entity's model (ShotLine) toward what its controller aims it
// at, and its credit and team are its master's. A driven pet's shots are its driver's commands' (combat.Driver), not here.

// madeSlotBase is the slot of the first made shooter: past every player's and bot's.
const madeSlotBase = 2000

// madeShots resolves the shots the made entities' volleys reported this tick.
func (m *Match) madeShots(tick int) {
	if m.made == nil {
		return
	}
	for _, e := range m.made.Entities() {
		s := e.Script()
		if e.Driven || e.Died() || s == nil || len(s.Comp.Shots) == 0 {
			continue
		}
		g := &madeGun{m: m, e: e, master: m.playerByEntity(e.Master)}
		yaw, pitch := g.view()
		m.combat.Command(g, commands.Command{Frame: uint32(tick), Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe})
	}
}

// playerByEntity is the player whose own entity or body the entity is; nil for none.
func (m *Match) playerByEntity(entity uint32) *Player {
	for _, p := range m.players {
		if !p.gone && (p.entity == entity || (p.hasBody && p.body == entity)) {
			return p
		}
	}
	return nil
}

// madeGun is a made entity as a shooter combat sees: a body with no viewer, whose shots are its master's.
type madeGun struct {
	m      *Match
	e      *entities.Entity
	master *Player // nil when its master is no player (a bot's pet): it fires for its own team
}

var (
	_ combat.Combatant = (*madeGun)(nil)
	_ combat.ShotLiner = (*madeGun)(nil)
	_ combat.Mastered  = (*madeGun)(nil)
)

// aim is the unit direction from the point at which the shooter aims: the way it wants (wantAim), behind by as much as its head
// has not turned yet (madeHead), so that its shots and the head the clients draw (madeAimPose) agree.
func (g *madeGun) aim(from combat.Vec) combat.Vec {
	return g.m.madeHeads[g.e.ID].behind(g.wantAim(from))
}

// weaponAim is the direction for one fire-control entry. Its AimLead uses
// the request for that weapon and that entry's actual aim origin. Keep the
// chassis turn's angular lag so firing still follows the visible turn.
func (g *madeGun) weaponAim(from combat.Vec, aimID int) combat.Vec {
	weapon := g.m.made.FireControlWeapon(g.e.ID, aimID)
	if weapon == 0 {
		return g.aim(from)
	}
	return g.m.madeHeads[g.e.ID].behind(g.wantWeaponAim(from, weapon))
}

// wantAim is the unit direction from the point at which the shooter wants to aim: toward the aim point its engage state's lead
// solved this frame (madeHead.point), else its controller's engaged target (aimPoint), else along its controller's aim-along
// state, else the way its body walked this tick, else its facing.
func (g *madeGun) wantAim(from combat.Vec) combat.Vec {
	return g.wantWeaponAim(from, 0)
}

func (g *madeGun) wantWeaponAim(from combat.Vec, weapon uint64) combat.Vec {
	target, along, hasAlong, _ := g.m.made.ShooterAim(g.e.ID)
	if target != 0 {
		h := g.m.madeHeads[g.e.ID]
		var at combat.Vec
		var ok bool
		if weapon == 0 && h != nil && h.pointTick == g.m.tick {
			at, ok = h.point, true
		} else {
			at, ok = g.m.aimPoint(g.e.ID, target)
		}
		if ok && weapon != 0 {
			if lead, leads := g.m.made.AimLead(g.e.ID, weapon); leads {
				if point, solved := g.m.leadTo(g.e, target, from, at, lead); solved {
					at = point
				} else if h != nil {
					held := headAim(h.yaw-h.lateYaw, h.pitch-h.latePitch)
					return combat.Vec{float64(held[0]), float64(held[1]), float64(held[2])}
				}
			}
		}
		if d, toward := unit(combat.Vec{at[0] - from[0], at[1] - from[1], at[2] - from[2]}); ok && toward {
			return d
		}
	}
	if hasAlong {
		if d, ok := unit(combat.Vec{float64(along.X), float64(along.Y), float64(along.Z)}); ok {
			return d
		}
	}
	yaw := g.e.Yaw
	if h := g.m.madeHeads[g.e.ID]; h != nil && h.walkTick == g.m.tick {
		yaw = h.walk
	}
	s, c := math.Sin(yaw), math.Cos(yaw)
	return combat.Vec{s, 0, c}
}

// aimPoint is the point a made shooter aims at on its target, as the client's aim updates take it from the shooter's
// perception record of the target (AimLead, AimBallistic, AimRotate; the PC build
// lacks them): the first of the record's hard points the shooter saw (perceivedHardPoint), else the target's place plus 1 m
// up ((0, 1, 0)); false when the target has no place.
func (m *Match) aimPoint(shooter, target uint32) (combat.Vec, bool) {
	if p, ok := m.perceivedHardPoint(shooter, target); ok {
		return p, true
	}
	if place, _, ok := (madeHost{m}).Place(target); ok {
		return combat.Vec{float64(place.X), float64(place.Y) + 1, float64(place.Z)}, true
	}
	return combat.Vec{}, false
}

// perceivedHardPoints are the hard points a perception record holds in its five slots, in order (record +0x98 + 16i): the
// record's constructor writes 0x0DC0000000000001 and that plus 0x11, 0x13,
// 0x1E and 0x1F, each with kind 0.
var perceivedHardPoints = [...]uint64{
	guidname.HardPointTarget, 0x0DC0000000000012, 0x0DC0000000000014, 0x0DC000000000001F, 0x0DC0000000000020,
}

// perceptionSightFilter is the cast filter of the perception's line to a hard point.
const perceptionSightFilter = 0x0690000000000017

// perceivedHardPoint is the first of the target's perceivedHardPoints with a clear line from the shooter's eye: the slot whose
// kind is 1. The client's perception update tests the slots in order with, which gives
// false when the target's model has no such hard point and otherwise casts from the perceiver's eye (its
// component 70 +0x70, set from the eye hard point by) to the point with filter 0x0690000000000017, the perceiver
// alone left out: the slot is 1 when nothing is met, 2 when something is, the target itself too; it stops at the
// first 1 and leaves the slots after it 0. The aim takes the first slot of kind 1. So a
// payload whose hard point 0x01 hangs under its hovering hull is not aimed at there: the line meets the hull.
// aimSight holds the last slot result for a visible target. The console rechecks slots (record +0xE8).
type aimSight struct {
	shooter *entities.Entity
	target  uint32
	point   uint64
	tick    int
	next    float64
	world   combat.Collision
}

// Reuse one slot selection per tick. Keep it for up to 0.2 seconds while the target stays visible.
// Read the slot's current pose for each aim.
func (m *Match) perceivedHardPoint(shooter, target uint32) (combat.Vec, bool) {
	if m.made == nil {
		return combat.Vec{}, false
	}
	pawn := m.made.Get(shooter)
	if pawn == nil {
		return combat.Vec{}, false
	}
	engine, _, _ := m.made.AIOf(shooter)
	visible := engine != nil && engine.Sees(target)
	collision := m.combatCollision()
	w := searchWorld{m}
	if previous, ok := m.madeAimSight[shooter]; ok && previous.shooter == pawn &&
		previous.target == target && previous.world == collision &&
		(previous.tick == m.tick || visible && m.now < previous.next) {
		if previous.point == 0 {
			return combat.Vec{}, false
		}
		if at, placed := w.HardPoint(target, previous.point); placed {
			return combat.Vec(at), true
		}
	}
	eye, _ := m.made.Eye(shooter)
	from := [3]float64{eye.X, eye.Y, eye.Z}
	category := int(m.deps.RayFilters.SweepCategory(perceptionSightFilter))
	sample := aimSight{shooter: pawn, target: target, tick: m.tick, world: collision}
	if visible {
		sample.next = m.now + 0.2
	}
	if m.madeAimSight == nil {
		m.madeAimSight = make(map[uint32]aimSight)
	}
	m.madeAimSight[shooter] = sample
	for _, point := range perceivedHardPoints {
		at, has := w.HardPoint(target, point)
		if !has {
			continue
		}
		gap := vec.Sub(at, from)
		size := vec.Length(gap)
		if size > 1e-9 {
			way := [3]float64{gap[0] / size, gap[1] / size, gap[2] / size}
			if _, met := combat.RayWorldIn(collision, from, way, size, category); met {
				continue
			}
		}
		sample.point = point
		m.madeAimSight[shooter] = sample
		return combat.Vec(at), true
	}
	return combat.Vec{}, false
}

func unit(v combat.Vec) (combat.Vec, bool) {
	n := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	if n < 1e-4 {
		return combat.Vec{}, false
	}
	return combat.Vec{v[0] / n, v[1] / n, v[2] / n}, true
}

// view is the aim from the eye in command yaw and pitch units. When a volley
// has no placed muzzle, combat starts the shot at this same eye position.
func (g *madeGun) view() (yaw, pitch int) {
	d := g.aim(g.m.combat.EyeOf(g))
	yaw = int(math.RoundToEven(math.Atan2(d[0], d[2]) * 65536 / (2 * math.Pi)))
	pitch = int(math.RoundToEven(-math.Asin(math.Max(-1, math.Min(1, d[1]))) * 65536 / (2 * math.Pi)))
	return yaw, pitch
}

// ShotLine implements combat.ShotLiner: the shot leaves from the muzzle's hard point on the entity's model toward the aim.
func (g *madeGun) ShotLine(muzzle uint64, aimID int, from combat.Vec) (combat.Vec, combat.Vec, bool) {
	if muzzle != 0 {
		if at, placed := (searchWorld{g.m}).HardPoint(g.e.ID, muzzle); placed {
			from = combat.Vec(at)
			dir := g.weaponAim(from, aimID)
			if cone, ok := g.m.made.AccuracyCone(g.e.ID, muzzle); ok {
				dir = spreadInCone(dir, cone, g.m.random)
			}
			return from, dir, true
		}
	}
	return from, g.weaponAim(from, aimID), true
}

// FireControlPoint implements combat.FireControlled, for a pawn whose controller has a fire control.
func (g *madeGun) FireControlPoint(i int) uint64 {
	return pointAt(g.m.made.FireControlPoints(g.e.ID), i)
}

// pointAt is hard point i of a fire control's list; 0 for none.
func pointAt(points []uint64, i int) uint64 {
	if i < 0 || i >= len(points) {
		return 0
	}
	return points[i]
}

func (g *madeGun) Slot() int {
	return madeSlotBase + int(g.e.ID&0xFFFF)
}
func (g *madeGun) Name() string                           { return g.String() }
func (g *madeGun) Ready() bool                            { return false }
func (g *madeGun) Seen(uint32) bool                       { return false }
func (g *madeGun) Tracks(uint32) bool                     { return false }
func (g *madeGun) SeenBodies() []uint32                   { return nil }
func (g *madeGun) Queue(...*world.EntityUpdate)           {}
func (g *madeGun) Connected() bool                        { return false }
func (g *madeGun) Spawned() bool                          { return true }
func (g *madeGun) Body() uint32                           { return g.e.ID }
func (g *madeGun) HasBody() bool                          { return true }
func (g *madeGun) Script() *driver.BodyScript             { return g.e.Script() }
func (g *madeGun) NewestFrame() int                       { return g.m.tick }
func (g *madeGun) Entity() uint32                         { return g.e.ID }
func (g *madeGun) PlayerSlot() int                        { return -1 }
func (g *madeGun) Gone() bool                             { return g.m.made == nil || g.m.made.Get(g.e.ID) != g.e }
func (g *madeGun) Crouched() bool                         { return false }
func (g *madeGun) BodyGUID() uint64                       { return g.e.Definition }
func (g *madeGun) Quanta() int                            { return retailQuanta }
func (g *madeGun) Pools() [3]float64                      { return g.e.Pools }
func (g *madeGun) QueueReliable(uint32, jamcodec.Message) {}
func (g *madeGun) QueueModeFrame(*bits.Writer)            {}
func (g *madeGun) ModeCMFD() int                          { return 1 }
func (g *madeGun) ServerShooter() bool                    { return true }
func (g *madeGun) HoldVolleys() bool                      { return true }

func (g *madeGun) Feet() [3]float64 {
	p := g.e.Position
	return [3]float64{float64(p.X), float64(p.Y), float64(p.Z)}
}

// Team is its master's team, else the team its graphs gave it.
func (g *madeGun) Team() int {
	if g.master != nil {
		return g.master.Team()
	}
	if t, ok := g.e.TeamIndex(); ok {
		return t
	}
	return -1
}

// Stats is its master's: what the turret deals is his.
func (g *madeGun) Stats() *stats.Record {
	if g.master != nil {
		return g.master.Stats()
	}
	return stats.NewRecord()
}

func (g *madeGun) Fire() *onfire.Tracker {
	if g.master != nil {
		return g.master.Fire()
	}
	return nil
}

// MasterCombatant implements combat.Mastered: its master player, who is told its eliminations.
func (g *madeGun) MasterCombatant() (combat.Combatant, bool) {
	if g.master == nil {
		return nil, false
	}
	return g.master, true
}

// PlayerEntity is its master's entity: the credit of its hits.
func (g *madeGun) PlayerEntity() uint32 {
	if g.master != nil {
		return g.master.PlayerEntity()
	}
	return 0
}

func (g *madeGun) String() string { return fmt.Sprintf("made %08X", g.e.ID) }

// spreadInCone is a direction within degrees of a unit direction, drawn evenly over the cone's spherical cap. RECONSTRUCTION: the
// AI accuracy mods (STUStatescriptStateAIAccuracyMod) only give the cone's angle; the client has no code for them and the data does
// not say how a shot is spread inside it.
func spreadInCone(dir combat.Vec, degrees float64, random expr.Rand) combat.Vec {
	if degrees <= 0 {
		return dir
	}
	radians := degrees * math.Pi / 180
	cosAngle := 1 + random.FloatRange(0, 1)*(math.Cos(radians)-1)
	sinAngle := math.Sqrt(max(0, 1-cosAngle*cosAngle))
	around := random.FloatRange(0, 2*math.Pi)
	right := combat.Vec{dir[2], 0, -dir[0]}
	if size := math.Hypot(right[0], right[2]); size > 1e-6 {
		right = combat.Vec{right[0] / size, 0, right[2] / size}
	} else {
		right = combat.Vec{1, 0, 0}
	}
	up := combat.Vec{dir[1]*right[2] - dir[2]*right[1], dir[2]*right[0] - dir[0]*right[2], dir[0]*right[1] - dir[1]*right[0]}
	sideways, upward := math.Cos(around)*sinAngle, math.Sin(around)*sinAngle
	return combat.Vec{
		dir[0]*cosAngle + right[0]*sideways + up[0]*upward,
		dir[1]*cosAngle + right[1]*sideways + up[1]*upward,
		dir[2]*cosAngle + right[2]*sideways + up[2]*upward,
	}
}
