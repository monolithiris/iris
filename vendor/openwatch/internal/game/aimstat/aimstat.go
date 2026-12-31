// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package aimstat is a per-player, per-match collector of aim statistics: signals that separate assisted aim (an aimbot's
// snap, a triggerbot's instant fire) from a hand on a mouse. It only observes: a summary says "review" when a signal is past
// its threshold, nothing kicks a player or changes the game. Memory protection cannot stop aim assistance; these numbers can
// flag it for a person to read.
//
// The server needs no new client data: a command frame carries the aim (yaw, pitch in 65536ths of a turn) and the buttons, and
// combat knows where the enemies are (their hit shapes, as the shooter's client saw them) and whether the map lies between.
// The caller (combat.probeAim) turns that into one Frame per command: for each enemy, the angle from the crosshair to its
// nearest aim point (hit-shape centres and head), whether the aim ray is inside its hit shape, and whether it is in view
// (inside the screen's half angle and with no wall between).
//
// Measures (all counted per match, per player):
//
//   - Snap: a flick (angular speed past SnapSpeed, at least SnapTravel of path) that ends on an enemy. Humans decelerate over
//     several frames and land within about a degree of a hit shape's centre; a snap stops within a frame, its speed at the
//     frame before still past StopRatio of the peak, with the crosshair within SnapTol of an aim point and inside the hit
//     shape. SnapFires are those followed by a fire press within FireWindow frames. Of the flicks that end near an enemy,
//     the share that snapped.
//   - Reaction: the time from an enemy coming into view (not by the player's own turn: the aim moving faster than EndSpeed), with the crosshair more than AppearMin away, to the crosshair on its
//     hit shape. A hand needs 150 ms or more of sight and motor time; Fast counts those under FastReaction.
//   - Trigger: fire presses with the crosshair inside a hit shape, and of them the ones in the first TriggerRun frames the
//     crosshair was on that enemy. A person aims, settles and then clicks; a triggerbot clicks the frame the crosshair crosses.
//   - Smoothness: the log of the angular jerk (third derivative of the aim) while engaged (an enemy within EngageAngle, or
//     firing) against the same player's jerk while not engaged. The player is their own baseline: aim help that smooths or
//     jerks the aim on a target shows as a gap of many standard deviations. Supporting evidence; it flags only far out.
//   - Mouse steps: the share of small turns that are whole counts of a mouse (steps.go). Supporting evidence, for Book alone.
//
// The collector is O(1) per frame (a bounded loop over at most MaxTargets enemies), allocates nothing and is not safe for
// concurrent use: a match runs on one goroutine.
package aimstat

import (
	"math"
)

// MaxTargets is how many enemies a Frame can name (a match has at most 12 players; 16 covers every mode).
const MaxTargets = 16

// Seen is one enemy as the aim sees it in a frame.
type Seen struct {
	ID uint32
	// Offset is the angle from the crosshair to the enemy's nearest aim point, radians.
	Offset float32
	// On: the aim ray is inside the enemy's hit shape (the shot would hit it).
	On bool
	// InView: the enemy is inside the screen and no wall lies between the eye and it.
	InView bool
}

// Frame is one command frame of a player with what the aim sees.
type Frame struct {
	Number     uint32
	Yaw, Pitch int // 65536 to a turn; effective aim (sub-frame click aim when HasClick is true)
	Fire       bool
	Scoped     bool // the view turns by a zoomed step
	// HasClick is true when the command carried a sub-frame click aim in Yaw/Pitch,
	// while ViewYaw/ViewPitch carry the tick's camera view angles.
	HasClick  bool
	ViewYaw   int
	ViewPitch int
	N         int
	Targets   [MaxTargets]Seen
}

// Config is the collector's constants. Zero fields take the defaults of DefaultConfig.
type Config struct {
	// Dt is the length of a command frame, seconds.
	Dt float64
	// SnapSpeed (rad/s) is the angular speed that starts a flick; EndSpeed (rad/s) the speed under which it has ended.
	SnapSpeed, EndSpeed float64
	// SnapTravel (rad) is the path a flick covers at least; NearEnemy (rad) how close to an enemy it ends to count as one
	// toward an enemy; SnapTol (rad) how close to an aim point a snap lands.
	SnapTravel, NearEnemy, SnapTol float64
	// StopRatio: the speed one frame before the end was at least this share of the peak (an abrupt stop).
	StopRatio float64
	// FireWindow is how many frames after a snap a fire press still belongs to it.
	FireWindow int
	// AppearMin (rad) is the least distance from the crosshair an enemy has when it comes into view for the reaction to count;
	// ReactionMax (s) the longest wait counted; FastReaction (s) a reaction no hand makes.
	AppearMin, ReactionMax, FastReaction float64
	// TriggerRun is the run of frames on a target that a press within counts as first-frame.
	TriggerRun int
	// EngageAngle (rad) is how near an enemy the aim is while engaged; MoveSpeed (rad/s) the speed under which the aim is at rest
	// (jerk is only taken while moving).
	EngageAngle, MoveSpeed float64
	// PSilentAngle (rad) is the angular divergence from both the previous and current tick's view
	// (and the geodesic arc between them) past which a sub-frame click shot counts as silent aim.
	PSilentAngle float64
	Thresholds   Thresholds
}

// Thresholds are the values past which a summary says "review". They are starting values from how people play, not
// measured on this server's players (see the package comment and Summary.Flags): tune them with real matches.
type Thresholds struct {
	// MinFlicks and SnapShare: flag when at least MinSnapFires snaps were followed by a fire press and the snaps are at least
	// SnapShare of the flicks that ended near an enemy (with at least MinFlicks of those).
	MinFlicks, MinSnapFires int
	SnapShare               float64
	// MinReactions and FastShare: flag when at least MinFast reactions were under FastReaction and at least FastShare of the
	// MinReactions or more counted.
	MinReactions, MinFast int
	FastShare             float64
	// MinPresses and TriggerShare: flag when at least MinPresses presses landed on a target and at least TriggerShare of them in
	// the first TriggerRun frames.
	MinPresses   int
	TriggerShare float64
	// MinJerkFrames and JerkZ: flag when both distributions have this many frames and the engaged mean is JerkZ or more
	// of the baseline's standard deviations away from the baseline's mean, in either direction.
	MinJerkFrames int
	JerkZ         float64
	// MinPSilent: flag when at least this many sub-frame click shots diverged sharply from the player's view.
	MinPSilent int
	// MinOffWay and OffWayShare: flag when at least MinOffWay clicks lay off the crosshair's way (Collector.Click) and they are at
	// least OffWayShare of the clicks.
	MinOffWay   int
	OffWayShare float64
}

// DefaultConfig is the collector's starting configuration, a 60 Hz command frame.
func DefaultConfig() Config {
	return Config{
		Dt: 1.0 / 60, SnapSpeed: 8, EndSpeed: 2, SnapTravel: 5 * math.Pi / 180, NearEnemy: 10 * math.Pi / 180,
		SnapTol: 0.35 * math.Pi / 180, StopRatio: 0.6, FireWindow: 2, AppearMin: 3 * math.Pi / 180, ReactionMax: 1.5,
		FastReaction: 0.10, TriggerRun: 2, EngageAngle: 10 * math.Pi / 180, MoveSpeed: 0.2,
		PSilentAngle: 60 * math.Pi / 180,
		Thresholds: Thresholds{MinFlicks: 6, MinSnapFires: 4, SnapShare: 0.5, MinReactions: 8, MinFast: 4, FastShare: 0.3,
			MinPresses: 8, TriggerShare: 0.6, MinJerkFrames: 600, JerkZ: 8, MinPSilent: 3, MinOffWay: 5, OffWayShare: 0.01},
	}
}

// welford is a running mean and variance.
type welford struct {
	n        int
	mean, m2 float64
}

func (w *welford) add(x float64) {
	w.n++
	d := x - w.mean
	w.mean += d / float64(w.n)
	w.m2 += d * (x - w.mean)
}

func (w *welford) std() float64 {
	if w.n < 2 {
		return 0
	}
	return math.Sqrt(w.m2 / float64(w.n-1))
}

// slot is what the collector keeps of one enemy between frames.
type slot struct {
	id      uint32
	used    bool
	epoch   uint32 // the frame count it was last named in
	inView  bool
	onRun   int // consecutive frames the aim was on it
	armed   bool
	armedAt uint32
}

// Collector gathers one player's aim statistics.
type Collector struct {
	cfg Config

	started            bool
	last               uint32
	yaw, pitch         int
	viewYaw, viewPitch int
	epoch              uint32
	hist               int        // how many derivative steps are valid: 1 speed, 2 acceleration, 3 jerk
	vel, acc           [2]float64 // rad/s, rad/s^2
	speed              float64
	prevSpeed          float64
	prevFire           bool
	scoped             bool
	inFlick            bool
	peak               float64
	travel             float64
	snapEnd            uint32
	snapPending        bool

	slots [MaxTargets]slot

	// counts
	frames, flicks, flicksNear, snaps, snapFires int
	reactions, fast, preaimed                    int
	reactMin, reactSum                           float64
	reactHist                                    [len(reactEdges) + 1]int
	presses, pressesOn, pressesFirst             int
	psilent                                      int
	engaged, rest                                welford
	turns                                        turns
	clicks, offWay                               int
	offWayMost                                   float64
}

// reactEdges are the upper edges of the reaction histogram's bins, seconds; the last bin is everything above.
var reactEdges = [...]float64{0.10, 0.15, 0.20, 0.30, 0.50, 1.00}

// New returns a collector; zero fields of cfg take the defaults.
func New(cfg Config) *Collector {
	d := DefaultConfig()
	if cfg.Dt <= 0 {
		cfg.Dt = d.Dt
	}
	if cfg.SnapSpeed <= 0 {
		cfg.SnapSpeed = d.SnapSpeed
	}
	if cfg.EndSpeed <= 0 {
		cfg.EndSpeed = d.EndSpeed
	}
	if cfg.SnapTravel <= 0 {
		cfg.SnapTravel = d.SnapTravel
	}
	if cfg.NearEnemy <= 0 {
		cfg.NearEnemy = d.NearEnemy
	}
	if cfg.SnapTol <= 0 {
		cfg.SnapTol = d.SnapTol
	}
	if cfg.StopRatio <= 0 {
		cfg.StopRatio = d.StopRatio
	}
	if cfg.FireWindow <= 0 {
		cfg.FireWindow = d.FireWindow
	}
	if cfg.AppearMin <= 0 {
		cfg.AppearMin = d.AppearMin
	}
	if cfg.ReactionMax <= 0 {
		cfg.ReactionMax = d.ReactionMax
	}
	if cfg.FastReaction <= 0 {
		cfg.FastReaction = d.FastReaction
	}
	if cfg.TriggerRun <= 0 {
		cfg.TriggerRun = d.TriggerRun
	}
	if cfg.EngageAngle <= 0 {
		cfg.EngageAngle = d.EngageAngle
	}
	if cfg.MoveSpeed <= 0 {
		cfg.MoveSpeed = d.MoveSpeed
	}
	if cfg.PSilentAngle <= 0 {
		cfg.PSilentAngle = d.PSilentAngle
	}
	if cfg.Thresholds == (Thresholds{}) {
		cfg.Thresholds = d.Thresholds
	} else if cfg.Thresholds.MinPSilent <= 0 {
		cfg.Thresholds.MinPSilent = d.Thresholds.MinPSilent
	}
	return &Collector{cfg: cfg, reactMin: math.Inf(1)}
}

// Break forgets the aim history: after a death, a respawn, a teleport or a gap in the command clock the next frame's aim
// is not a continuation of the last.
func (c *Collector) Break() {
	c.started = false
	c.hist = 0
	c.inFlick = false
	c.snapPending = false
	c.prevFire = false
	for i := range c.slots {
		c.slots[i] = slot{}
	}
}

// Click takes one click: how many degrees its aim lay off the crosshair's way through the frame, and whether that is further than an
// honest client's (commands.Command.HoldClick).
func (c *Collector) Click(off float64, far bool) {
	c.clicks++
	c.offWayMost = max(c.offWayMost, off)
	if far {
		c.offWay++
	}
}

const turn = 2 * math.Pi / 65536

// wrap is a difference of two 16-bit angles, the short way round.
func wrap(d int) int { return (d+32768)&0xFFFF - 32768 }

// Add takes one command frame.
func (c *Collector) Add(f *Frame) {
	cfg := &c.cfg
	if c.started && (f.Number <= c.last || f.Number-c.last > 2) {
		c.Break() // a repeat, or frames the client never ran: not a continuation
	}
	c.frames++
	press := f.Fire && !c.prevFire
	c.prevFire = f.Fire
	c.epoch++

	currViewYaw, currViewPitch := f.Yaw, f.Pitch
	if f.HasClick {
		currViewYaw, currViewPitch = f.ViewYaw, f.ViewPitch
	}
	var v [2]float64
	if c.started {
		if f.HasClick {
			clickDir := aimDir(f.Yaw, f.Pitch)
			prevDir := aimDir(c.viewYaw, c.viewPitch)
			currDir := aimDir(currViewYaw, currViewPitch)
			if angleBetween(clickDir, prevDir) > cfg.PSilentAngle &&
				angleBetween(clickDir, currDir) > cfg.PSilentAngle &&
				angleToArc(clickDir, prevDir, currDir) > cfg.PSilentAngle {
				c.psilent++
			}
		}
		dt := float64(f.Number-c.last) * cfg.Dt
		dy := float64(wrap(f.Yaw-c.yaw)) * turn
		dp := float64(wrap(f.Pitch-c.pitch)) * turn
		if f.Number-c.last == 1 && !f.Scoped && !c.scoped {
			c.turns.add(wrap(currViewYaw - c.viewYaw))
		}
		v = [2]float64{dy * math.Cos(float64(f.Pitch)*turn) / dt, dp / dt}
		var a [2]float64
		if c.hist >= 1 {
			a = [2]float64{(v[0] - c.vel[0]) / dt, (v[1] - c.vel[1]) / dt}
		}
		engagedNow := f.Fire || nearest(f) <= cfg.EngageAngle
		speed := math.Hypot(v[0], v[1])
		if c.hist >= 2 {
			jerk := math.Hypot(a[0]-c.acc[0], a[1]-c.acc[1]) / dt
			if speed >= cfg.MoveSpeed {
				x := math.Log2(1 + jerk)
				if engagedNow {
					c.engaged.add(x)
				} else {
					c.rest.add(x)
				}
			}
		}
		c.prevSpeed, c.speed = c.speed, speed
		c.acc, c.vel = a, v
		if c.hist < 3 {
			c.hist++
		}
		c.flick(f, speed, dt)
	}
	c.started, c.last, c.yaw, c.pitch, c.scoped = true, f.Number, f.Yaw, f.Pitch, f.Scoped
	c.viewYaw, c.viewPitch = currViewYaw, currViewPitch

	c.targets(f, press)
	if press && c.snapPending && f.Number-c.snapEnd <= uint32(cfg.FireWindow) {
		c.snapFires++
		c.snapPending = false
	}
	if c.snapPending && f.Number-c.snapEnd >= uint32(cfg.FireWindow) {
		c.snapPending = false
	}
}

// nearest is the angle to the nearest enemy in view, +Inf when none.
func nearest(f *Frame) float64 {
	best := math.Inf(1)
	for i := 0; i < f.N; i++ {
		if t := &f.Targets[i]; t.InView && float64(t.Offset) < best {
			best = float64(t.Offset)
		}
	}
	return best
}

// flick follows the aim's speed: a flick starts past SnapSpeed and ends under EndSpeed; where it ended says whether it snapped.
func (c *Collector) flick(f *Frame, speed, dt float64) {
	cfg := &c.cfg
	switch {
	case !c.inFlick && speed >= cfg.SnapSpeed:
		c.inFlick, c.peak, c.travel = true, speed, speed*dt
	case c.inFlick && speed >= cfg.EndSpeed:
		c.peak = math.Max(c.peak, speed)
		c.travel += speed * dt
	case c.inFlick:
		c.inFlick = false
		if c.travel < cfg.SnapTravel {
			return
		}
		near := nearest(f)
		if near > cfg.NearEnemy {
			return // not toward an enemy
		}
		c.flicks++
		c.flicksNear++
		if c.prevSpeed >= cfg.StopRatio*c.peak && near <= cfg.SnapTol && onAny(f) {
			c.snaps++
			c.snapEnd, c.snapPending = f.Number, true
		}
	}
}

func onAny(f *Frame) bool {
	for i := 0; i < f.N; i++ {
		if f.Targets[i].On {
			return true
		}
	}
	return false
}

// targets updates the per-enemy state: appearances and reactions, runs on target, fire presses.
func (c *Collector) targets(f *Frame, press bool) {
	cfg := &c.cfg
	minRun := math.MaxInt
	for i := 0; i < f.N; i++ {
		t := &f.Targets[i]
		s := c.slotOf(t.ID)
		if s == nil {
			continue
		}
		s.epoch = c.epoch
		if t.InView && !s.inView {
			if c.speed >= cfg.EndSpeed {
				s.armed = false // the player's own turn brought it into view: no appearance to react to
			} else if float64(t.Offset) > cfg.AppearMin {
				s.armed, s.armedAt = true, f.Number
			} else if !t.On {
				s.armed = false
			} else {
				c.preaimed++
				s.armed = false
			}
		}
		if !t.InView {
			s.armed = false
		}
		s.inView = t.InView
		if t.On {
			s.onRun++
			if s.armed {
				c.reaction(float64(f.Number-s.armedAt) * cfg.Dt)
				s.armed = false
			}
			minRun = min(minRun, s.onRun)
		} else {
			s.onRun = 0
		}
		if s.armed && float64(f.Number-s.armedAt)*cfg.Dt > cfg.ReactionMax {
			s.armed = false
		}
	}
	// a slot the frame did not name is a dead or gone enemy
	for i := range c.slots {
		if s := &c.slots[i]; s.used && s.epoch != c.epoch {
			*s = slot{}
		}
	}
	if press {
		c.presses++
		if minRun != math.MaxInt {
			c.pressesOn++
			if minRun <= cfg.TriggerRun {
				c.pressesFirst++
			}
		}
	}
}

func (c *Collector) reaction(seconds float64) {
	c.reactions++
	c.reactSum += seconds
	c.reactMin = math.Min(c.reactMin, seconds)
	if seconds < c.cfg.FastReaction {
		c.fast++
	}
	bin := len(reactEdges)
	for i, e := range reactEdges {
		if seconds < e {
			bin = i
			break
		}
	}
	c.reactHist[bin]++
}

// slotOf finds the enemy's slot or takes a free one (nil when all are taken).
func (c *Collector) slotOf(id uint32) *slot {
	var free *slot
	for i := range c.slots {
		s := &c.slots[i]
		if s.used && s.id == id {
			return s
		}
		if !s.used && free == nil {
			free = s
		}
	}
	if free != nil {
		*free = slot{id: id, used: true}
	}
	return free
}

// aimDir is the unit vector for 16-bit command angles (yaw, pitch).
func aimDir(yaw, pitch int) [3]float64 {
	y := float64(int16(yaw)) * turn
	p := float64(int16(pitch)) * turn
	cp := math.Cos(p)
	return [3]float64{math.Sin(y) * cp, -math.Sin(p), math.Cos(y) * cp}
}

func dot3(a, b [3]float64) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

func cross3(a, b [3]float64) [3]float64 {
	return [3]float64{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}

func angleBetween(a, b [3]float64) float64 {
	return math.Acos(math.Max(-1, math.Min(1, dot3(a, b))))
}

// angleToArc is the spherical angular distance from unit vector p to the shortest
// great-circle arc connecting unit vectors a and b.
func angleToArc(p, a, b [3]float64) float64 {
	n := cross3(a, b)
	nLen := math.Sqrt(dot3(n, n))
	if nLen < 1e-6 {
		return math.Min(angleBetween(p, a), angleBetween(p, b))
	}
	n = [3]float64{n[0] / nLen, n[1] / nLen, n[2] / nLen}
	pn := dot3(p, n)
	q := [3]float64{p[0] - pn*n[0], p[1] - pn*n[1], p[2] - pn*n[2]}
	if dot3(cross3(a, q), n) >= 0 && dot3(cross3(q, b), n) >= 0 {
		return math.Asin(math.Max(0, math.Min(1, math.Abs(pn))))
	}
	return math.Min(angleBetween(p, a), angleBetween(p, b))
}
