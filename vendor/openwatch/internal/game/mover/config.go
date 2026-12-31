// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/world"
)

// Config is what the mover package runs by besides the bodies' values: the version tables it reads. The composition root
// (match.LoadDeps) hands it to NewMovers; every Mover the Movers make runs by it.
type Config struct {
	// Constants are the client's numbers (data/client_constants_174.json): the step's, the probe's, the shape's, the view's,
	// the knockback's, the rewind's, the parent's, the ledge grab's and the wall climb's.
	Constants *clientconst.Table
	// Roles names the fields of the mover component (mover_component) and of the first-person component
	// (first_person_component) as the graph data keeps them.
	Roles *roles.Table
}

// rules are the numbers a Mover runs by, read once from a Config: every mover of a Movers shares them (after
// commit c6a7e5c6, mover/config.go). The types are the ones the client computes in (float32 where it keeps
// a float).
type rules struct {
	// the step
	gravity     float64 // m/s^2, times the body's gravity scale
	crouchAgain float64 // s
	rounds      int     // the physics move's outer rounds
	landLimit   float64 // m/s
	abyss       float64 // m under the map's lowest point
	history     int     // snapshots kept
	wallNormal  float64 // a surface whose normal's up part is under this is a wall
	springRest  float64 // m
	liftSpeed   float64 // m/s: a rise of the vertical speed by the velocity entries past this lifts the body off
	timeScale   float64 // the most the time scale mod (index 27) scales the move's step by
	thrustLift  float64 // m/s: the same for the thrust phase
	inAir       int     // the flags of a body off the ground
	// the probe and the shape
	probeFactor, circleScale                                                        float64
	discRadius, rayDiscSpread, rayNudge, rayBelow, faceReach, faceSlack, planeSteep float32
	shapeSmall, segmentPart, slopeLimit                                             float32
	fitRadii                                                                        float32 // a stance's height is at least this many radii over its pogo
	categories                                                                      int     // the characters' bodies' physics categories
	// the view
	pitchLimit  float32 // rad
	viewNoLimit float64 // deg
	axisDead    float32
	// the knockback: its mod's command frames (its seconds over the tick's) and the ground deceleration's scalar it hangs
	knockTicks    int
	knockFriction float64
	// the rewind
	standSlack float64 // m
	// the parent
	parentInAir         bool
	attachTicks, detach int
	ledge               ledgeRules
	climb               climbRules
	// the MoveTo destination cast (cast.go) and the pulls that ended kept for a correction (pull.go)
	castSlices, castRounds int
	castStep               float32
	pullPrune              int // ticks
	// the wall test's trial move (wallahead.go)
	wall wallRules
	// the roll's contact step (roll.go)
	roll rollRules
	// the rope's hold and count (rope.go)
	rope ropeRules
	// the blink search (blink.go)
	blink blinkRules
	// eyeDefault is the eye height of a body with no first-person component (mover.eye_default: EyeHeight, dataOf)
	eyeDefault float64
	// the AI host's capsule caps (mover.ai_shape: capped)
	aiHeight, aiRadius float64
	// the components' fields by name, as the graph data keeps them
	mover map[string]func(d *MoverData, number float64)
	eye   map[string]func(d *MoverData, number float64)
	// initial are the schema initializers of the two components' fields that have one, by field name (Movers.Default)
	initial map[string]float64
}

// ledgeRules are the ledge grab's constants: the target-move mod's rays, the floor of its speed and the finder's (ledge.go); the
// mod's other fields are its configuration from the graphs (LedgeConfig).
type ledgeRules struct {
	rays                                               int
	speedMin, minRadius, hitFacing, throttle, backSlow float64
}

// wallRules are the wall test's trial move's numbers (wallahead.go): the shortest reach, the trial's time, the share of the
// reach a slid velocity must be longer than, and the up part past which a slid way is kept as it is.
type wallRules struct {
	reachMin, time, slideMin, steep float64
}

// climbRules are the wall climb modifier's numbers (wallclimb.go, climbsearch.go, climbwall.go).
type climbRules struct {
	angleCeiling, small, pullRate, stuckAfter, radiusMin, rampMin, sideHint, castShrink, rise float64
}

// newRules reads the numbers of a Config's tables; a table without one of them is a broken build and panics.
func newRules(cfg Config) *rules {
	c := cfg.Constants
	r := &rules{
		gravity: c.Number("mover.world_gravity"), crouchAgain: c.Seconds("mover.crouch_again"), rounds: c.Count("mover.physics_rounds"),
		landLimit: c.Number("mover.land_limit"), abyss: c.Metres("mover.abyss"), history: c.Count("mover.history"),
		wallNormal: c.Number("mover.wall_normal"), springRest: c.Metres("mover.spring_rest"),
		liftSpeed: c.Number("mover.lift_speed"), thrustLift: c.Number("mover.thrust.lift"), inAir: int(c.Word("mover.flags.in_air")),
		timeScale: c.Number("mover.time_scale_most"),

		probeFactor: c.Number("mover.probe_factor"), circleScale: c.Number("mover.circle_scale"),
		discRadius: float32(c.Metres("mover.disc_radius")), rayDiscSpread: float32(c.Metres("mover.ray_disc_spread")),
		rayNudge: float32(c.Metres("mover.ray_nudge")), rayBelow: float32(c.Metres("mover.ray_below")),
		faceReach: float32(c.Metres("mover.face_reach")), faceSlack: float32(c.Number("mover.face_slack")),
		planeSteep: float32(c.Number("mover.plane_steep")), shapeSmall: float32(c.Metres("mover.shape_small")),
		segmentPart: float32(c.Number("mover.segment_part")), slopeLimit: float32(c.Number("mover.slope_limit")),
		fitRadii:   float32(c.Number("mover.fit_radii")),
		categories: int(c.Word("mover.body.categories")),

		pitchLimit: float32(c.Number("mover.view.pitch_limit")), viewNoLimit: c.Number("mover.view.no_limit"),
		axisDead: float32(c.Number("mover.view.axis_dead")),

		// The client times the windows in seconds and rounds their command frames half away from zero
		//); the mover counts them in command frames.
		knockTicks:    int(math.Round(c.Seconds("mover.knockback_time") / world.TickSeconds)),
		knockFriction: c.Number("mover.knockback_decel"),

		standSlack: c.Metres("mover.rewind.stand_slack"),

		parentInAir: c.Flag("mover.parent.in_air"),
		attachTicks: c.Ticks("mover.parent.attach"), detach: c.Ticks("mover.parent.detach"),

		castSlices: c.Count("mover.cast.slices"), castRounds: c.Count("mover.cast.rounds"), castStep: float32(c.Number("mover.cast.step")),
		pullPrune:  c.Ticks("mover.held.prune_window"),
		eyeDefault: f32(c.Metres("mover.eye_default")),
		aiHeight:   f32(c.Metres("mover.ai_shape.height")), aiRadius: f32(c.Metres("mover.ai_shape.radius")),
		rope: ropeRules{breakMin: f32(c.Seconds("mover.rope.break_min")), slack: f32(c.Metres("mover.rope.slack"))},
		roll: rollRules{wallNormalY: f32(c.Number("mover.roll.wall_normal_y")), changeMin: f32(c.Number("mover.roll.change_min"))},
		blink: blinkRules{
			skin: float32(c.Metres("mover.blink.skin")), minDistance: float32(c.Metres("mover.blink.min_distance")),
			travelMin: float32(c.Metres("mover.blink.travel_min")), incomplete: float32(c.Number("mover.blink.incomplete")),
			side: float32(c.Number("mover.blink.side")), attempts: c.Count("mover.blink.last_attempt") + 1,
			stepRate:      c.Count("mover.blink.step_rate"),
			groundDivisor: float32(c.Number("mover.blink.ground_divisor")), navReach: float32(c.Metres("mover.blink.nav_reach")),
			navDiagonal: float32(c.Number("mover.blink.nav_diagonal")), navSample: float32(c.Number("mover.blink.nav_sample")),
			navWalks: c.Count("mover.blink.nav_walks"),
		},

		wall: wallRules{
			reachMin: f32(c.Metres("mover.wall_test.reach_min")), time: f32(c.Seconds("mover.wall_test.time")),
			slideMin: f32(c.Number("mover.wall_test.slide_min")), steep: f32(c.Number("mover.wall_test.steep")),
		},

		ledge: ledgeRules{
			rays: c.Count("mover.ledge.rays"), speedMin: f32(c.Number("mover.ledge.speed_min")),
			minRadius: f32(c.Metres("mover.ledge.min_radius")), hitFacing: c.Number("mover.ledge.hit_facing"),
			throttle: c.Number("mover.ledge.throttle"), backSlow: c.Number("mover.ledge.back_slow"),
		},
		climb: climbRules{
			angleCeiling: c.Number("mover.climb.angle_ceiling"), small: c.Number("mover.climb.small"),
			pullRate: c.Number("mover.climb.pull_rate"), stuckAfter: c.Seconds("mover.climb.stuck_after"),
			radiusMin: c.Metres("mover.climb.radius_min"), rampMin: c.Number("mover.climb.ramp_min"),
			sideHint: c.Seconds("mover.climb.side_hint"), castShrink: c.Number("mover.climb.cast_shrink"),
			rise: c.Metres("mover.climb.rise"),
		},
	}
	r.mover = make(map[string]func(d *MoverData, number float64), len(moverSetters))
	for role, set := range moverSetters {
		r.mover[cfg.Roles.Field("mover_component", role)] = set
	}
	r.eye = make(map[string]func(d *MoverData, number float64), len(eyeSetters))
	for role, set := range eyeSetters {
		r.eye[cfg.Roles.Field("first_person_component", role)] = set
	}
	r.initial = initializers(cfg.Roles.Class("mover_component"), cfg.Roles.Class("first_person_component"))
	return r
}

// initializers are the numeric schema initializers of the named classes' fields, by field name: what a component that sets
// the field does not hold instead (the shipped schema, package schema). A schema that does not load is a broken build and
// panics.
func initializers(classes ...string) map[string]float64 {
	reg, err := schema.Builtin()
	if err != nil {
		panic("mover: " + err.Error())
	}
	out := map[string]float64{}
	for _, name := range classes {
		c, ok := reg.ByName(name)
		if !ok {
			panic("mover: the schema has no class " + name)
		}
		for _, f := range reg.Fields(c) {
			if v, ok := f.Default.(float64); ok {
				out[f.Name] = v
			}
		}
	}
	return out
}

// moverSetters set a MoverData field from a STUCharacterMoverComponent's field, by the field's role in the role table
// (mover_component; the client's mover reads them at offset 0x18 = mover +0x430 ... 0xB1 = +0x4C9). The component has 42
// fields in this build; these 35 are read. The other seven are in the component and not read by this mover: m_lerpToUpAxisPower,
// m_flightMaxSpeed, m_flightAcceleration, m_flightDeceleration (floats, schema defaults in every asset; no stock read of mover +0x4B4..+0x4C0 found in
// ), m_collisionPriority, and
// the bytes m_pusherCollision and
// m_forceSceneCollisionForAIMove.
var moverSetters = map[string]func(d *MoverData, number float64){
	"stand_height":            func(d *MoverData, n float64) { d.StandHeight = n },
	"stand_radius":            func(d *MoverData, n float64) { d.StandRadius = n },
	"stand_pogo":              func(d *MoverData, n float64) { d.StandPogo = n },
	"crouch_height":           func(d *MoverData, n float64) { d.CrouchHeight = n },
	"crouch_radius":           func(d *MoverData, n float64) { d.CrouchRadius = n },
	"crouch_pogo":             func(d *MoverData, n float64) { d.CrouchPogo = n },
	"ground_circle_radius":    func(d *MoverData, n float64) { d.GroundCircleRadius = n },
	"ground_circle_rays":      func(d *MoverData, n float64) { d.GroundCircleRays = int(n) },
	"pogo_frequency":          func(d *MoverData, n float64) { d.PogoFrequency = n },
	"pogo_damping":            func(d *MoverData, n float64) { d.PogoDamping = n },
	"max_slope":               func(d *MoverData, n float64) { d.MaxSlope = n },
	"step_down":               func(d *MoverData, n float64) { d.StepDown = n },
	"run_forward":             func(d *MoverData, n float64) { d.RunForward = n },
	"run_backward":            func(d *MoverData, n float64) { d.RunBackward = n },
	"run_strafe":              func(d *MoverData, n float64) { d.RunStrafe = n },
	"crouch_forward":          func(d *MoverData, n float64) { d.CrouchForward = n },
	"crouch_backward":         func(d *MoverData, n float64) { d.CrouchBackward = n },
	"crouch_strafe":           func(d *MoverData, n float64) { d.CrouchStrafe = n },
	"accel_ground":            func(d *MoverData, n float64) { d.AccelGround = n },
	"accel_air":               func(d *MoverData, n float64) { d.AccelAir = n },
	"accel_air_touching":      func(d *MoverData, n float64) { d.AccelAirTouching = n },
	"decel_ground_base":       func(d *MoverData, n float64) { d.DecelGroundBase = n },
	"decel_ground_base_speed": func(d *MoverData, n float64) { d.DecelGroundBaseSpeed = n },
	"decel_ground_per_speed":  func(d *MoverData, n float64) { d.DecelGroundPerSpeed = n },
	"decel_air_base":          func(d *MoverData, n float64) { d.DecelAirBase = n },
	"decel_air_base_speed":    func(d *MoverData, n float64) { d.DecelAirBaseSpeed = n },
	"decel_air_per_speed":     func(d *MoverData, n float64) { d.DecelAirPerSpeed = n },
	"jump_speed":              func(d *MoverData, n float64) { d.JumpSpeed = n },
	"gravity_scale":           func(d *MoverData, n float64) { d.GravityScale = n },
	"terminal_velocity":       func(d *MoverData, n float64) { d.TerminalVelocity = n },
	"terminal_velocity_up":    func(d *MoverData, n float64) { d.TerminalVelocityUp = n },
	"ground_gravity_accel":    func(d *MoverData, n float64) { d.GroundGravityAccel = n },
	"ground_gravity_decel":    func(d *MoverData, n float64) { d.GroundGravityDecel = n },
	"character_collision":     func(d *MoverData, n float64) { d.CharacterCollision = int(n) },
	"ai_shape_cap":            func(d *MoverData, n float64) { d.AIShapeCap = int(n) },
}

// eyeSetters set the eye heights from a STUFirstPersonComponent's fields, by their roles (first_person_component).
var eyeSetters = map[string]func(d *MoverData, number float64){
	"eye":          func(d *MoverData, n float64) { d.Eye = n },
	"eye_crouched": func(d *MoverData, n float64) { d.EyeCrouched = n },
}

// Gravity is the world's gravity, in m/s^2, that a body's gravity scale multiplies (mover.world_gravity).
func (ms *Movers) Gravity() float64 { return ms.rules.gravity }

// PitchLimit is the most the view's pitch may be either way, in radians as the client's float32 holds it
// (mover.view.pitch_limit).
func (m *Mover) PitchLimit() float64 { return float64(m.r.pitchLimit) }
