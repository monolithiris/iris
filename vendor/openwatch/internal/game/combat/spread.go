// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A volley's muzzle (m_projectileLaunch) names the spread model the client lays the projectiles of a shot, or the rays of a hitscan
// shot, by (the role table's spread_rings, spread_random; the fan STUStatescriptWeaponVolleyLaunchUniformSpread is fan's). After commit
// c6a7e5c6 (combat/spread.go, sfmt.go), adapted: the classes and fields through expr.Names.Spread. MEASURED (graph cache d31):
// of the 106 volleys' muzzles 85 are random models (62 of projectile volleys), 19 ring models (4 hitscan: 0x0019 n10, 0x01C6
// n33, 0x050A n6, 0x1513 n41) and 2 fans.

// muzzleOf is the volley's muzzle object when it is of the class; nil else.
func muzzleOf(state *runtime.State, class string) data.Object {
	muzzle, _ := state.Node.Field(stuname.M_projectileLaunch).(data.Object)
	if muzzle == nil || data.Str(muzzle["$"]) != class {
		return nil
	}
	return muzzle
}

// randomSpread is a random spread muzzle evaluated for one shot: the shots its spread takes to grow from its minimum to its
// maximum (0: none, it is at its maximum from the first), its minimum and maximum in degrees, its aspect (the share of the
// spread taken up and down against across: 1 a round cone) and its vertical offset (the parent's m_verticalOffset, the model
// object's +0x08, added to a direction's height), and its m_spreadProgressOverride (+0x58) as the progress it makes of the
// shots' progress, nil when the muzzle has none.
type randomSpread struct {
	shots, min, max, aspect, offset float32
	override                        func(progress float32) float32
}

// SpreadStarter is a volley state that tells the progress of its spread when it began (nodes.WeaponVolley).
type SpreadStarter interface {
	SpreadAtStart() float64
}

// randomSpreadOf is the volley's muzzle as a random spread; false when the muzzle is of another model.
func randomSpreadOf(state *runtime.State, n expr.SpreadNames) (randomSpread, bool) {
	muzzle := muzzleOf(state, n.Random)
	if muzzle == nil {
		return randomSpread{}, false
	}
	value := func(name string, def float64) float32 { return float32(valueOf(state, muzzle[name], def)) }
	s := randomSpread{shots: value(n.RandomShots, 0), min: value(n.RandomMin, 0), max: value(n.RandomMax, 0),
		aspect: value(n.RandomAspect, 1), offset: ringFloat(state, muzzle[launchYOffset], 0)}
	if cfg := muzzle[n.RandomOverride]; cfg != nil {
		s.override = func(progress float32) float32 { return progressOverride(state, cfg, progress) }
	}
	return s, true
}

// progressOverride is the progress a shot's cone takes from a random model's m_spreadProgressOverride, a port of CODE
// : the override evaluated with the progress
// pushed as a float on the evaluation's stack under the key 0x0A4000000000033F, which its expression reads as the parameter
// volley.spread.progress_param (clientconst; DATA: graph 0x254 n25, the one override of the install, param(831) ^ 3). Only the
// shot's cone takes it: the progress the volley writes to m_out_SpreadProgress is the model's slot 5 (calls it, not
// ), which nodes.WeaponVolley.spreadAt keeps.
func progressOverride(state *runtime.State, cfg any, progress float32) float32 {
	param := int(clientconst.Default().Word("volley.spread.progress_param"))
	v := expr.Evaluate(cfg, expr.WithParams(state.Inst.Context(nil), map[int]expr.Value{param: float64(progress)}))
	if v == nil {
		return progress
	}
	return float32(expr.ToFloat(v, float64(progress)))
}

// cone is the spread in radians of the shot that fires after fired shots of its volley (CODE): the progress is the model's
// slot 5:
// min(1, fired / shots + start), 1 when shots is below 1e-7, then the override's value of it when the muzzle has one
// ; the spread is 's min + (max - min) * progress, in degrees turned to radians; all in
// float32 as the client's, each step converted so that no multiply and add are fused (tableRand).
func (s randomSpread) cone(fired int, start float64) float32 {
	progress := float32(1)
	if s.shots >= 1e-7 {
		progress = min(1, float32(max(0, fired))/s.shots+float32(start))
	}
	if s.override != nil {
		progress = s.override(progress)
	}
	return float32(float32(float32(float32(s.max-s.min)*progress)+s.min) * 0.017453292)
}

// direction is the direction of the projectile at place of a shot along aim, as the client's spawn context lays it for the random
// model (with the arguments of the volley's shot: its seed, its spread in radians, the shot's number in the volley
// and the projectile's place): the aim quantized to 16-bit yaw and pitch and rebuilt, laid by the
// model's slot 6 (sample), the model's vertical offset added to the height and the direction normalized (: one
// with no length is straight down, (-0, -1, -0)). All in the client's float32 steps.
func (s randomSpread) direction(aim Vec, cone float32, seed uint16, number, place int) Vec {
	d := s.sample(ringAim(aim), cone, seed, uint32(number), uint32(place))
	d[1] = float32(s.offset + d[1])
	out, ok := norm32(d)
	if !ok {
		negZero := float32(math.Copysign(0, -1))
		out = vec32{negZero, -1, negZero}
	}
	return Vec{float64(out[0]), float64(out[1]), float64(out[2])}
}

// sample is the random model's slot 6, a port of, in float32 with every step the client rounds
// rounded here: the index is clientRandomIndex(seed, shot, place); the angle about the
// aim is the table's draw there between 0 and 2 pi, and the angle off it is the next index's draw between 0 and the cone.
// The client's other radius, the float table's value times the cone over 3, is
// taken only when the context's byte +0x50 is set, and every caller writes 0 there, so the float table changes
// no direction and is not read here. An aspect other than 1 and above 0 squeezes the
// point x = cosf(about) * off, y = sinf(about) * off: x divided by an aspect above 1, else y times it; about is then
// atan2f(y, x) and off the client's root of y*y + x*x (clientSqrt, not the
// correctly rounded root). The aim crossed with the world's up, normalized inline as norm32 does ((1, 0, 0) when that has no
// length), is turned about by about the aim, and the aim off by off about it (both via
// rotate32). The roots start from rsqrt; a processor's hardware estimate can differ in the last bit.
func (s randomSpread) sample(a vec32, cone float32, seed uint16, shot, place uint32) vec32 {
	n := clientRandomIndex(seed, int(shot), int(place))
	about := tableRand(n, 0, ringTwoPi)
	off := tableRand(n+1, 0, cone)
	aspect := s.aspect
	if ringAspectFloor > aspect {
		aspect = ringAspectFloor
	}
	if aspect != 1 && aspect > 0 {
		x := float32(cosf(about) * off)
		y := float32(sinf(about) * off)
		if aspect > 1 {
			x = float32(x / aspect)
		} else {
			y = float32(aspect * y)
		}
		about = 0
		if x < 0 || x > 0 || y < 0 || y > 0 {
			about = atan2f(y, x)
		}
		off = clientSqrt(float32(float32(y*y) + float32(x*x)))
	}
	axis, ok := norm32(cross32(a, vec32{0, 1, 0}))
	if !ok {
		axis = vec32{1, 0, 0}
	}
	axis = rotate32(axis, a, sinf(about), cosf(about))
	return rotate32(a, axis, sinf(off), cosf(off))
}

// shotSeed is the 16-bit seed a volley's shots draw their spread by: the client's volley takes it when it begins
// , into its +0x2A4) as the state's activation counter's low 6 bits + 7 times its index in the graph's states + 23
// times its instance's id + a fourth word, the weapon component's mirrored m_fixedRNGIndex (+0x98, volleySeed). CODE: the
// component's constructor zeroes it and no other client code stores a word at a weapon component's +0x98,
// so only the mirror changes it; this server sends no value for it, and the client's word stays 0. The client counts the
// activation before it applies the frame's payload, so the counter it seeds
// with is the last one synced plus one: this state's Counter, which counts each activation once and goes out with the begin.
func shotSeed(state *runtime.State) uint16 {
	return volleySeed(state.Counter, state.Index, state.Inst.ID, 0)
}

// volleySeed is the seed the volley's begin stores at its +0x2A4, a port of: the words of the state's
// activation counter (+0x44) masked to its low 6 bits, the state's index in the graph's states (+0x70) times 7, its instance's id
// ([+0x78] +0x18) times 23 and the weapon component's m_fixedRNGIndex, added in 16
// bits.
func volleySeed(counter, index, instance int, fixedRNGIndex uint16) uint16 {
	return uint16(counter&0x3F+7*index+23*instance) + fixedRNGIndex
}

// spreadStart is the progress of the volley's spread when it began (SpreadStarter), 0 for a state that tells none.
func spreadStart(state *runtime.State) float64 {
	if st, ok := state.H.(SpreadStarter); ok {
		return st.SpreadAtStart()
	}
	return 0
}

// rays are the directions of count projectiles (or rays) of the shot fired after fired shots of the volley, along aim.
func (s randomSpread) rays(state *runtime.State, aim Vec, count, fired int) []Vec {
	cone := s.cone(fired, spreadStart(state))
	seed := shotSeed(state)
	out := make([]Vec, max(1, count))
	for k := range out {
		out[k] = s.direction(aim, cone, seed, fired, k)
	}
	return out
}

// shotRays are the directions of count projectiles (or a hitscan shot's rays) of the shot number of its volley along aim, as
// the volley's muzzle lays them: a ring spread, a random spread, else a fan (m_spread, m_angleToRotateInDegrees). A random model turns a single
// ray too, by the same draw as the client's: dll/probes/hitprobe.h, tools/hitagree.py hold the entity hits the stock client finds against
// these (MEASURED, Soldier: 76 at 25 m, run 20261102-160657: along the aim the server dealt 12 hits to the client's 10).
func (c *Combat) shotRays(state *runtime.State, aim Vec, count, number int) []Vec {
	if c.cfg.Names != nil {
		names := c.cfg.Names.Spread()
		if s, ok := randomSpreadOf(state, names); ok {
			return s.rays(state, aim, count, number)
		}
	}
	if c.cfg.Names != nil && count > 1 {
		names := c.cfg.Names.Spread()
		// A ring model is laid by the client's evaluator (ringvolley.go: with its aspect m_spreadRatio, jitter and
		// start), seeded as the client seeds the state (shotSeed), about the aim the command gave (the context quantizes it).
		// fx17: the flat evaluator this replaced left the aspect out, so Whole Hog's (0x01C6 n33, aspect 0.1) 20-degree
		// fan was a round cone that lost most of its 16 pellets above and below a body at 6 m.
		if muzzle := muzzleOf(state, names.Rings); muzzle != nil {
			if p, ok := newRingPattern(state, names, muzzle); ok && len(p.rings) > 0 {
				return p.directions(aim, shotSeed(state), uint32(number), count)
			}
		}
	}
	return lifted(state, fan(aim, count, muzzleSpread(state), muzzleRotation(state)))
}

// launchRays are the directions of a projectile volley's count projectiles of the shot number: shotRays, but a random model
// turns a single projectile too. The client's spawn context calls the model's slot 6 for every projectile
// it makes, whatever the volley's count (the role table's spread_random evidence: the record builder makes the model
// for every muzzle of the class), so a volley of one projectile a shot fired several times (Echo's Sticky Bombs 0x1C36 n1:
// m_numProjectilesPerShot 1, six shots, spread from variables 229/230) lays each shot at its own draw (shot number, place 0),
// as its owner's client predicts it. sk4: the server flew all six along the aim and stuck them at one point (sk2's run
// 20261101-143401: six bombs at 9.793,1.700,-1.109 in Zarya's head).
func (c *Combat) launchRays(state *runtime.State, aim Vec, count, number int) []Vec {
	if c.cfg.Names != nil && count <= 1 {
		if s, ok := randomSpreadOf(state, c.cfg.Names.Spread()); ok {
			return s.rays(state, aim, 1, number)
		}
	}
	return c.shotRays(state, aim, count, number)
}

// recordCone is the spread the shot records of a volley's shot carry (projectiles.ShotRecord.Cone): for a random model the cone the
// server lays the shot with, the one the client's slot 58 hands its own spawner, so the other
// clients spread the shot as the shooter's client and the server do; for a fan its m_spread (the model's slot 4), as the
// fan's slot 6 takes its angle from the context, not from the model: with none the other clients flew the Eradicator's
// three (0x0D9E n14) as one. 0 for any other muzzle (the ring model draws no cone from the context).
func (c *Combat) recordCone(state *runtime.State, number int) float32 {
	if c.cfg.Names == nil {
		return 0
	}
	s, ok := randomSpreadOf(state, c.cfg.Names.Spread())
	if !ok {
		return float32(muzzleSpread(state)) * ringDegree
	}
	return s.cone(number, spreadStart(state))
}

// lifted are the rays of a shot as the client's spawn context leaves them for every launch model, not only the ring's: after
// the model's slot 6 the context adds the model object's +0x08 (the parent STUStatescriptWeaponVolleyLaunch's m_verticalOffset, launchYOffset;
// 0 when absent) to the direction's height and normalizes it (a direction with no length is straight
// down). A volley with no muzzle block has no model object and keeps its aim. The ring and
// the random models add it in their own directions (ringPattern.direction, randomSpread.direction). Sombra's Translocator (0x0C19 n7, 0.1 * min(1, #9573 or 1)) leaves
// 5.7 degrees above the aim: without it the server's beacon flew 2.5 m/s lower and landed 0.9 m under the client's copy.
func lifted(state *runtime.State, rays []Vec) []Vec {
	muzzle, _ := state.Node.Field(stuname.M_projectileLaunch).(data.Object)
	if muzzle == nil {
		return rays
	}
	lift := ringFloat(state, muzzle[launchYOffset], 0)
	if lift == 0 {
		return rays
	}
	for i, r := range rays {
		d := vec32{float32(r[0]), float32(lift + float32(r[1])), float32(r[2])}
		out, ok := norm32(d)
		if !ok {
			out = vec32{float32(math.Copysign(0, -1)), -1, float32(math.Copysign(0, -1))}
		}
		rays[i] = Vec{float64(out[0]), float64(out[1]), float64(out[2])}
	}
	return rays
}

// serverRays are the directions of a server shooter's ring volley (a bot, which has no client of its own): laid as the other
// clients lay them from its shot record (ringvolley.go), seeded as each client seeds the state at its begin (shotSeed), the
// shot numbered from 0 in the activation, about the aim the record carries (recordAim). false for any other shooter or muzzle:
// a player's ring volley is laid by its owner's client from its own input, so shotRays lays it about the command's aim (after
// upstream's pull request #79, Xref's `volleyRays`).
func (c *Combat) serverRays(p Combatant, state *runtime.State, direction Vec, count, number int) ([]Vec, bool) {
	if c.cfg.Names == nil || !isServerShooter(p) {
		return nil, false
	}
	muzzle := muzzleOf(state, c.cfg.Names.Spread().Rings)
	if muzzle == nil {
		return nil, false
	}
	pattern, ok := newRingPattern(state, c.cfg.Names.Spread(), muzzle)
	if !ok {
		return nil, false
	}
	return pattern.directions(recordAim(direction), shotSeed(state), uint32(number), max(1, count)), true
}

// isServerShooter is whether the server shoots for p (projectiles.ServerShooter).
func isServerShooter(p any) bool {
	s, ok := p.(projectiles.ServerShooter)
	return ok && s.ServerShooter()
}
