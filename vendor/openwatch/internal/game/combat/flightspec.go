// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/vec"
)

// Flight is how a volley's projectile flies, sticks and explodes, read once when the volley fires, as the client fills its volley
// context (Volley_context_fill, RVA 0xD87AF0): a graph variable counts with the value it has at the throw, so a speed or a gravity
// a SetVar gives before the throw is seen. Every field is the volley's own, none goes by hero, graph or map. A field that is null
// takes the client's default, from the evaluator calls there, which its comment names.
type Flight struct {
	// Speed is m_projectileSpeed in m/s; 0 for a hitscan volley.
	Speed float64
	// Lifetime is m_projectileLifetime in seconds; 0 when null (Seconds: no end by time).
	Lifetime float64
	// Range is m_projectileRange, the metres of path the projectile ends after; 0 for no end by distance.
	Range float64
	// Instant is a volley with a speed whose lifetime is under instantLifetime (Rocket.plan).
	Instant bool
	// Gravity are the volley's gravity motions (STUStatescriptWeaponProjectileMotionGravity); those that act add up (Flight.G).
	Gravity []Gravity
	// Wobble are the volley's wobble motions (STUStatescriptWeaponProjectileMotionWave, wobble.go); each moves the projectile sideways (Rocket.plan).
	Wobble []Wobble
	// Low and High are the hit-category thresholds on the hit normal's y (m_ceilingContactYOverride and m_floorContactYOverride; -/+categorySlope when
	// null or when they evaluate to nothing): see Flight.Category.
	Low, High float64
	// Stick is the stick block (m_projectileSticky); nil for a volley that never sticks.
	Stick *Stick
	// Explosion is the explosion block (m_projectileExplosion); nil for a volley that never explodes.
	Explosion *Explosion
	// Bounce is the bounce block (m_projectileRicochet); nil for a volley that never bounces.
	Bounce *Bounce
	// Settle is the settle block (m_projectileSettle); nil for a volley without one.
	Settle *Settle
}

// Settle is a volley's settle block (STUStatescriptWeaponProjectileSettle) as the client copies it (spawn builder 0xD8BB4B..0xD8BC11 into the spawn
// record's +0xA0): the plain bytes +0x20..+0x24 as they are, then m_settleSpeedThreshold -> +0x28, m_settleMaxTimeRemaining -> +0x2C, m_settleMinTotalTime -> +0x30.
// Its reader 0xD73CB0 runs on a world hit when the hit category's byte is set (0xD75110: category 0 -> +0x21, 1 -> +0x22, 2 ->
// +0x23, gate r14b, call 0xD75448) and on an entity hit when +0x24 is (0xD7A3E5..0xD7A400): a projectile not settled (+0xD1)
// nor finished (+0xD4) whose velocity (+0xF0) is at most Slow settles; its fuse frame is the spawn frame (+0x48) plus Fuse
// seconds in ticks (truncated, 0xD73D2A); when the hit is past that frame the armed frame (+0x1D4) is the hit's (+0xD8) and,
// with Delay <= 0, it finishes there with its explosion (0xD73D86..: 0xD72FD0, +0xD4 = 1, vcall +0xB0); else the armed frame
// is the fuse frame. The byte +0x20 (m_autoSettleAtMaxTimeRemaining) has no reader found (rizin scan of 0xD40000..0xDB0000).
type Settle struct {
	// World are the category bytes m_considerSettlingOnCeiling, m_considerSettlingOnWall, m_considerSettlingOnFloor (+0x21..+0x23; schema default 0, 0, 1); Entity is
	// m_considerSettlingOnTarget (+0x24, default 0).
	World  [3]bool
	Entity bool
	// Slow is m_settleSpeedThreshold in m/s, Delay m_settleMaxTimeRemaining and Fuse m_settleMinTotalTime in seconds (null 0).
	Slow, Delay, Fuse float64
}

// fuseTicks is the client's Fuse in ticks (0xD73D06..0xD73D2A): float32 seconds over the tick's seconds (1 / (1e6 / 16000)),
// truncated.
func (s *Settle) fuseTicks() int {
	return int(float32(s.Fuse) / float32(1/(1e6/16000.0)))
}

// settleOf reads a settle block; a byte the block leaves out takes the schema's default.
func settleOf(block data.Object, num func(any, float64) float64) *Settle {
	b := func(key string, def bool) bool {
		if block[key] == nil {
			return def
		}
		return data.Int(block[key]) != 0
	}
	return &Settle{
		World:  [3]bool{b(stuname.M_considerSettlingOnCeiling, false), b(stuname.M_considerSettlingOnWall, false), b(stuname.M_considerSettlingOnFloor, true)},
		Entity: b(stuname.M_considerSettlingOnTarget, false), Slow: num(block[stuname.M_settleSpeedThreshold], 0), Delay: num(block[stuname.M_settleMaxTimeRemaining], 0),
		Fuse: num(block[stuname.M_settleMinTotalTime], 0),
	}
}

// Gravity is one gravity motion of a volley, G in m/s squared. One that is AfterStick (m_onlyAfterStickRelease) acts only on a
// projectile that has stuck before.
type Gravity struct {
	G          float64
	AfterStick bool
}

// Bounce is a volley's bounce block as the client copies it (AllocBounceRecord, RVA 0xD849B0; builder 0xD8A35C..0xD8AE62:
// the block's +0x8 goes to the record's +0x20, its flags +0x10..+0x60 to the bytes +0x24..+0x2E, its numbers +0x68..+0xA8 to
// the floats +0x30..+0x50): the projectile bounces, instead of finishing, on a world hit of a category or on an entity. A
// null flag is false. The client's bounce response 0xD77B80 reads the record (spawn record +0x88).
type Bounce struct {
	// World are m_allowCeilingRicochets, m_allowWallRicochets and m_allowFloorRicochets, by category; Entity is m_allowTargetRicochets.
	World  [3]bool
	Entity bool
	// Max is m_numRicochetsWithoutDestroyingSelf (record +0x20): the bounces a projectile makes; the one after ends it (0xD78A82: the count at
	// projectile +0x128 goes up, above Max the end calls run: vcall +0xB8, then the finish vcall +0xB0 that Projectile_Expire
	// 0xD74EC0 ends with, without the expiry's explosion vcall +0x80). A null count is 0.
	Max int
	// Straight is m_overrideNewDirectionWithNormal (record +0x2E): the projectile leaves along the wall's normal at its speed times Restitution
	// (0xD77CB9..0xD77CE2).
	Straight bool
	// Restitution is m_restitution (record +0x30; null 1, 0xD8A9D3): the share of the speed into the wall it leaves with, out
	// of it (0xD787CD: v' = vt' - k*vn).
	Restitution float64
	// The along-the-wall velocity vt then loses speed (each term max(0, |x| - k*0.016), null 0, 0xD8AA55..0xD8ABDE) and is
	// scaled (null 1, 0xD8AC63..0xD8ADFB; a scale within 0.004 of 1 is skipped). x is split by h, the world up (0,1,0)
	// projected on the wall: uphill = h*(h.vt), across = vt - uphill. Up/Down terms act when vt's first direction goes up
	// (or down) the wall; across terms when vt is not along the up axis (||vt.up| - |vt|| > 0.004).
	Friction   float64 // m_tangentialDecel (record +0x34, 0xD77DE7): all of vt
	Across     float64 // m_tangentialDecelHorizontalOnly (+0x38, 0xD77E6D)
	Up         float64 // m_tangentialDecelUpwardOnly (+0x3C, 0xD7804C)
	Down       float64 // m_tangentialDecelDownwardOnly (+0x40, 0xD7820C)
	Scale      float64 // m_tangentialRestitution (+0x44, 0xD783BC): all of vt
	AcrossKeep float64 // m_tangentialRestitutionHorizontalOnly (+0x48, 0xD783F4)
	UpKeep     float64 // m_tangentialRestitutionUpwardOnly (+0x4C, 0xD7854B)
	DownKeep   float64 // m_tangentialRestitutionDownwardOnly (+0x50, 0xD78686)
}

// bounceOf reads a bounce block with num evaluating a config field (def when null) and flag a config flag.
func bounceOf(block data.Object, num func(any, float64) float64, flag func(any) bool) *Bounce {
	return &Bounce{
		World:  [3]bool{flag(block[stuname.M_allowCeilingRicochets]), flag(block[stuname.M_allowWallRicochets]), flag(block[stuname.M_allowFloorRicochets])},
		Entity: flag(block[stuname.M_allowTargetRicochets]), Max: int(num(block[stuname.M_numRicochetsWithoutDestroyingSelf], 0)), Straight: flag(block[stuname.M_overrideNewDirectionWithNormal]),
		Restitution: num(block[stuname.M_restitution], 1), Friction: num(block[stuname.M_tangentialDecel], 0),
		Across: num(block[stuname.M_tangentialDecelHorizontalOnly], 0), Up: num(block[stuname.M_tangentialDecelUpwardOnly], 0), Down: num(block[stuname.M_tangentialDecelDownwardOnly], 0),
		Scale: num(block[stuname.M_tangentialRestitution], 1), AcrossKeep: num(block[stuname.M_tangentialRestitutionHorizontalOnly], 1), UpKeep: num(block[stuname.M_tangentialRestitutionUpwardOnly], 1),
		DownKeep: num(block[stuname.M_tangentialRestitutionDownwardOnly], 1),
	}
}

// response is the velocity a wall bounce of normal n leaves with (0xD77B80; the record +0x28 branch, m_treatSlipperyFloorsAsWalls, is not
// modelled: it needs the hit's +0x3E flag and +0x84 value). A velocity not going into the wall is kept (0xD77CEB).
func (b *Bounce) response(v, n Vec) Vec {
	d := vec.Dot(v, n)
	if d >= 0 {
		return v
	}
	if b.Straight {
		return scaled(n, vec.Length(v)*b.Restitution)
	}
	vn := scaled(n, d)
	vt := vec.Sub(v, vn)
	up := Vec{0, 1, 0}
	first := Vec{1, 0, 0} // vt's direction before the terms (0xD77DBF: x when vt is too short)
	if vec.Dot(vt, vt) >= tinyFloat {
		first = vec.Normalize(vt)
	}
	h := vec.Sub(up, scaled(n, vec.Dot(n, up)))
	if vec.Dot(h, h) >= tinyFloat {
		h = vec.Normalize(h)
	} else {
		h = up
	}
	climbs := vec.Dot(first, up)
	split := func() (uphill, across Vec) { uphill = scaled(h, vec.Dot(h, vt)); return uphill, vec.Sub(vt, uphill) }
	alongUp := func() bool { return math.Abs(math.Abs(vec.Dot(vt, up))-vec.Length(vt)) <= bounceAligned }
	if b.Friction > 0 {
		vt = slow(vt, b.Friction)
	}
	if b.Across > 0 && !alongUp() {
		uphill, across := split()
		vt = plus(slow(across, b.Across), uphill)
	}
	if b.Up > 0 && climbs > 0 {
		uphill, across := split()
		vt = plus(slow(uphill, b.Up), across)
	}
	if b.Down > 0 && climbs < 0 {
		uphill, across := split()
		vt = plus(slow(uphill, b.Down), across)
	}
	if math.Abs(b.Scale-1) > bounceAligned {
		vt = scaled(vt, b.Scale)
	}
	if math.Abs(b.AcrossKeep-1) > bounceAligned && !alongUp() {
		uphill, across := split()
		vt = plus(scaled(across, b.AcrossKeep), uphill)
	}
	if math.Abs(b.UpKeep-1) > bounceAligned && climbs > 0 {
		uphill, across := split()
		vt = plus(scaled(uphill, b.UpKeep), across)
	}
	if math.Abs(b.DownKeep-1) > bounceAligned && climbs < 0 {
		uphill, across := split()
		vt = plus(scaled(uphill, b.DownKeep), across)
	}
	return vec.Sub(vt, scaled(vn, b.Restitution))
}

// slow takes k*bounceStep off x's length, not below zero (0xD77E40..0xD77E65).
func slow(x Vec, k float64) Vec {
	l := vec.Length(x)
	if l*l < tinyFloat {
		return Vec{}
	}
	return scaled(x, max(0, l-k*bounceStep)/l)
}

func plus(a, b Vec) Vec { return Vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

const (
	// bounceStep is the seconds 0xD77B80 scales a speed loss by: 0x3E80 (16000) times 1e-6 (0xD77DCB, 0x2612478).
	bounceStep = 16000 * 1e-6
	// bounceAligned is 0xD77B80's 0.004 (0x25F9D70): the tolerance of its along-the-up-axis and scale-is-one tests.
	bounceAligned = 0.004
	// tinyFloat is the smallest normal float32 (0x25E1860), its least squared length.
	tinyFloat = 1.1754943508222875e-38
)

// Stick is a volley's stick block, as the client's stick record has it (AllocStickRecord, RVA 0xD84BC0).
type Stick struct {
	// Max is m_numSticksAllowed, the sticks a projectile may make; null 1.
	Max int
	// DetachMax is m_numReleasesWithoutDestroyingSelf: a projectile that lets go after more sticks than this is finished; null 0.
	DetachMax int
	// World are m_stickToCeiling, m_stickToWall and m_stickToFloor, by category; Entity is m_stickToTarget.
	World  [3]bool
	Entity bool
	// Character is the plain int m_stickToBreakables (the record's +0x30): the rule for a breakable entity (component 0x39), 0 by
	// Entity, 2 always, any other never (entitySticks).
	Character int
	// Characters is m_detachFromDeadEntities (STU +0x80, the record's +0x51, filled at 0xD8BACF..0xD8BAF7): the projectile may stay stuck on
	// an entity whose flags carry bit 0x10. CODE, the attached step at 0xD7FEB7..0xD7FF1B: a carrier with that bit and a
	// block with +0x51 clear is let go at once (Projectile_Detach 0xD79180, r9b 0). Census (d63 graphs): set only on
	// Tracer's Pulse Bomb (0x0034 n1) and Echo's Sticky Bombs (0x1C36 n1); clear on the 21 other stick blocks, Symmetra's
	// Sentry Turret (0x157E n30) among them. HYPOTHESIS (gap-projectile-flight): bit 0x10 of the carrier's flags (+0x58 of
	// the resolved handle) is a hero body; refuted by a stock turret that stays on an enemy.
	Characters bool
	// Fuse is m_maxLifetimeOnceStuck, the seconds the projectile lives after its stick: 0 ends it where it stuck, more than 0 cuts
	// its lifetime to that, and null is -1, which changes nothing.
	Fuse float64
	// Hold is m_stickDuration, the seconds it stays stuck at most before it lets go; null 1.
	Hold float64
	// Pause is m_pauseLifetimeWhileStuck: the lifetime does not run while the projectile is stuck; true when null. CODE, after LeSqueed's
	// vm-casc-parser commit c6a7e5c6 (combat/sticky.go, the client-constants entry combat.stick.pause_default): the spawn-record
	// builder 0xD87AF0 evaluates it into the stick record's +0x34 with the default 1 (0xD8B961..0xD8B975), and the attached step
	// 0xD7EEB0 takes one tick off the projectile's elapsed count (+0x254, the count a fuse advances at 0xD79109) at each step
	// while it is set (0xD7EF06..0xD7EF1F). MEASURED (graph cache d31): 23 stick blocks, 9 set it, 5 clear it (0x0034 n1,
	// 0x1517 n8, n20 and n33, 0x1C36 n1), 9 leave it.
	Pause bool
	// EntityOffset and WorldOffset are how far off a body's and a wall's surface it sticks (m_offsetAlongCollisionNormal, null 0.01;
	// m_offsetAlongCollisionNormal_Environment, null 0), Along how far on along its flight (m_offsetAlongTravelDir, null 0).
	EntityOffset, WorldOffset, Along float64
}

// Explosion is when a volley's explosion block makes it explode, as the client's explosion record has it
// (SpawnRecord_AllocExplosion, RVA 0xD84490). A null flag is false.
type Explosion struct {
	// World are m_explodeOnCeilingContact, m_explodeOnWallContact and m_explodeOnFloorContact, by category; Entity is
	// m_explodeOnTargetContact.
	World  [3]bool
	Entity bool
	// Expiry is m_explodeOnMiss: at the end of its lifetime or its range. Detach is m_explodeAfterSticking: when it lets go.
	Expiry, Detach bool
	// Max is how many explosions the projectile flies on after: CODE, the entity explosion 0xD74E10 counts each at the
	// projectile's +0x1D0 and finishes it only once the count exceeds the explosion record's (spawn record +0xB8) int +0x20
	// (0xD74E5B..0xD74E64; the expiry 0xD74EC0 the same at 0xD75008..0xD75018), and the entity hit handler 0xD79F00 does not
	// finish it for the explosion. That the int is m_numExplosionsWithoutDestroyingSelf (absent: 0) is HYPOTHESIS (the record's fill is not read; the
	// field is the explosion block's only plain count: 999 or 99999 on 5 blocks, Fire Strike's 0x3D n2 among them); refuted
	// by a rocket of an absent m_numExplosionsWithoutDestroyingSelf that flies on after an entity explosion in a run.
	Max int
}

// ReadFlight evaluates the flight fields of a volley's state.
func ReadFlight(state *runtime.State) Flight {
	f := Flight{
		Speed: field(state, "m_projectileSpeed", 0), Lifetime: field(state, "m_projectileLifetime", 0),
		Range: field(state, stuname.M_projectileRange, 0), Low: field(state, stuname.M_ceilingContactYOverride, -categorySlope), High: field(state, stuname.M_floorContactYOverride, categorySlope),
	}
	f.Instant = f.Speed != 0 && f.Lifetime < instantLifetime
	f.Speed *= projectileSpeedScale(state)
	if block, ok := state.Node.Field(stuname.M_projectileRicochet).(data.Object); ok {
		f.Bounce = bounceOf(block, func(cfg any, def float64) float64 { return valueOf(state, cfg, def) },
			func(cfg any) bool { return boolOf(state, cfg) })
	}
	if block, ok := state.Node.Field(stuname.M_projectileSettle).(data.Object); ok && block != nil {
		f.Settle = settleOf(block, func(cfg any, def float64) float64 { return valueOf(state, cfg, def) })
	}
	motions, _ := state.Node.Field("m_projectileMotions").(data.List)
	gravityScale := 1.0
	if len(motions) > 0 {
		if value := state.Inst.Comp.EntityVar(projectileGravitySetting, false); value != nil {
			gravityScale = number(value.Value(), 1)
		}
	}
	for _, item := range motions {
		motion, ok := item.(data.Object)
		if ok && motion["$"] == stuname.STUStatescriptWeaponProjectileMotionWave {
			f.Wobble = append(f.Wobble, wobbleOf(state, motion))
			continue
		}
		if !ok || motion["$"] != stuname.STUStatescriptWeaponProjectileMotionGravity {
			continue // another motion kind is not read
		}
		f.Gravity = append(f.Gravity, Gravity{G: gravityScale * valueOf(state, motion[stuname.M_gravity], 0), AfterStick: boolOf(state, motion[stuname.M_onlyAfterStickRelease])})
	}
	if block, ok := stickBlock(state.Node); ok {
		f.Stick = &Stick{
			Max:          int(valueOf(state, block[stuname.M_numSticksAllowed], 1)),
			DetachMax:    int(valueOf(state, block[stuname.M_numReleasesWithoutDestroyingSelf], 0)),
			World:        [3]bool{boolOf(state, block[stuname.M_stickToCeiling]), boolOf(state, block[stuname.M_stickToWall]), boolOf(state, block[stuname.M_stickToFloor])},
			Entity:       boolOf(state, block[stuname.M_stickToTarget]),
			Character:    data.Int(block[stuname.M_stickToBreakables]),
			Characters:   boolOf(state, block[stuname.M_detachFromDeadEntities]),
			Fuse:         valueOf(state, block[stuname.M_maxLifetimeOnceStuck], -1),
			Hold:         valueOf(state, block[stuname.M_stickDuration], 1),
			Pause:        block[stuname.M_pauseLifetimeWhileStuck] == nil || boolOf(state, block[stuname.M_pauseLifetimeWhileStuck]),
			EntityOffset: valueOf(state, block[stuname.M_offsetAlongCollisionNormal], 0.01),
			WorldOffset:  valueOf(state, block[stuname.M_offsetAlongCollisionNormal_Environment], 0),
			Along:        valueOf(state, block[stuname.M_offsetAlongTravelDir], 0),
		}
	}
	if block, ok := state.Node.Field(stuname.M_projectileExplosion).(data.Object); ok {
		f.Explosion = &Explosion{
			World:  [3]bool{boolOf(state, block[stuname.M_explodeOnCeilingContact]), boolOf(state, block[stuname.M_explodeOnWallContact]), boolOf(state, block[stuname.M_explodeOnFloorContact])},
			Entity: boolOf(state, block[stuname.M_explodeOnTargetContact]),
			Expiry: boolOf(state, block[stuname.M_explodeOnMiss]),
			Detach: boolOf(state, block[stuname.M_explodeAfterSticking]),
			Max:    int(valueOf(state, block[stuname.M_numExplosionsWithoutDestroyingSelf], 0)),
		}
	}
	return f
}

// stickBlock is the volley's stick block (m_projectileSticky), the only data that lets a projectile stick: the client's spawn
// record keeps it at +0x98 and both stick tests read it first, a null record never sticking (CODE: world hit 0xD75110 loads
// it at 0xD75175 and tests it before every category flag, +0x28/+0x29/+0x2A, each also gated by bit 2 of the hit's flags,
// 0xD7515D; entity hit 0xD79F75 tests its +0x2B). A volley whose block is null (Soldier's Helix, graph 0x254 n38) never sticks.
func stickBlock(n *graph.Node) (data.Object, bool) {
	block, ok := n.Field(stuname.M_projectileSticky).(data.Object)
	return block, ok && block != nil
}

// Category is which of the client's three kinds a world hit is, from the y of its normal (the refined normal of
// Projectile_SweepWorld, RVA 0xD75500): 0 when y is at most Low, 2 when it is at least High, else 1 (CODE, world hit 0xD75110:
// hit +0x84 against spawn record +0x58 at 0xD75169, then +0x54 at 0xD751FE). The spawn record's fill (0xD88060..0xD880F2) puts
// +0x54 = High and +0x58 = Low, each the float at 0x2675190 / 0x2675198 (+-0.70710677, cos 45 degrees) when the field is null
// or does not evaluate: so with no thresholds 0 is a ceiling (facing down past 45 degrees), 2 a floor (a slope of at most 45
// degrees) and 1 a wall or steeper slope. The stick, bounce and explosion flags are one per category in this order. Not
// modelled: on a category-2 hit the client takes the wall flag when the stick record's +0x2C is set and the hit's +0x3E bit 0
// is (0xD75270..0xD752BD).
func (f Flight) Category(normalY float64) int {
	switch {
	case normalY <= f.Low:
		return 0
	case normalY >= f.High:
		return 2
	}
	return 1
}

// categorySlope is the client's default hit-category threshold (0x2675190 = 0.70710677, 0x2675198 its negative; Category).
const categorySlope = float64(float32(0.70710677))

// valueOf is a config value as a number, def when it is null or evaluates to nothing.
func valueOf(state *runtime.State, cfg any, def float64) float64 {
	if cfg == nil {
		return def
	}
	return number(state.Evaluate(cfg, false), def)
}

// boolOf is a config value as a flag, false when it is null.
func boolOf(state *runtime.State, cfg any) bool {
	return cfg != nil && expr.Truthy(state.Evaluate(cfg, false))
}

// projectileSpeedSetting is the hero's Projectile Speed setting, the entity variable 0x2536 (a ruleset key that names
// itself; schema default 1.0, limits 0.1..5). The common graph 0015 (33 heroes) makes it the value or 1.0 (n72: has #9526e ?
// #9526e : 1.0) and hands it, with Projectile Gravity 0x2565, to the engine's code (n73, STUStatescriptStateForCodeSynced m_values). The client's
// spawn record multiplies its +0x48 by the owner's 0x2536 (0xd881ba: lookup 0x1ba36a0, read with default 1 0xf64c80, mulss
// 0xd881f2; gravity 0x2565 the same at 0xd88f6e on +0x20). INFERRED: +0x48 is the record's m_projectileSpeed.
const projectileSpeedSetting = 0x2536
const projectileGravitySetting = 0x2565

// projectileSpeedScale is the volley owner's Projectile Speed (projectileSpeedSetting); 1 when the entity has none or it is no
// positive number.
func projectileSpeedScale(state *runtime.State) float64 {
	v := state.Evaluate(data.Object{"$": "STUConfigVarDynamic", stuname.M_global: 1, "m_identifier": projectileSpeedSetting}, false)
	if s := number(v, 1); s > 0 {
		return s
	}
	return 1
}

// minLifetime is the least lifetime the client cuts a projectile's flight by: Projectile_ClampLifetimeRange (RVA 0xD72C80)
// takes the lifetime (+0x4C) into the step's cut only when it is 1.1920929e-07 or more, so a lifetime of 0 never ends the
// flight by time.
const minLifetime = 1.1920929e-07

// instantLifetime is the lifetime under which the client's projectile update takes one step of the whole range and ends the projectile there
// (CODE: 0xD70310 against the float at 0x25FB054, the step at 0xD70440, the expiry at 0xD70845). The Detonator's blast 0x0DA4 n41 is one:
// speed 1, lifetime 0, range 0, so it explodes where it is made.
const instantLifetime = 1.1920929e-05

// Seconds is how long the projectile flies at most by time: its lifetime, or no end (+Inf) when it has none (minLifetime):
// it ends by a hit, its range, its stick or its graphs. Before, a 0 lifetime was taken as a hand 5 s.
func (f Flight) Seconds() float64 {
	if f.Lifetime < minLifetime {
		return math.Inf(1)
	}
	return f.Lifetime
}
