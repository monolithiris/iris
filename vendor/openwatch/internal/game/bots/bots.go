// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package bots is the training bots: what a map's AI spawners make (data/ai_spawners_174.json).
//
// The Practice Range has 15 spawners: 11 Training Bots on the red team and 4 Friendly Bots on the blue one
// (retail's OW2 Practice Range showed 15 bots too, each with a movement record in every frame, idle or not). A
// spawner names a hero, a team, the graphs its bot's AI runs and the variables it sets on them (the patrol 0B8E's route
// list #6947 and route index #39). The graphs are the AI's own (the match runs them for the bot's controller,
// match/botai.go, and driver.AIEngine reads their states): when to walk and where to (the patrol's waits and route, the
// shooter's way home), when to fire (the shooter's bursts) and where to aim. A spawner with no graph makes a bot that
// stands.
//
// A bot is a hero body without a player: the hero's m_gameplayEntity, its health (the body's override of the
// common body graph 0033's variable 199: Training Bots 200, Friendly Bots 225), the team and the hero, as a
// player's body. The server moves it itself and sends its state as another player's body's. The client's code
// for the AI's move-to, face-to and fire states is a stub (one shared class, vtable client routine): they ran on
// the server only.
//
// How it walks was measured on the retail OW2 Practice Range (its live traffic), whose four walking bots walk the
// far routes of these spawners (MEASURED unless marked):
//
//   - It sets off when its AI's move names a new point, whichever way it faces (backward or sideways at first), its keys held all
//     the way (throttles of 127), and turns toward the way it walks until 0.5 s after it lets go of the keys
//     (TurnAfter): at 60 degrees a second in OW2's; the server turns it twice as fast (TurnRate), as 1.74's live
//     bots turned round (a play-tester's account of the live game).
//   - It speeds up at its body's ground acceleration times run speed to its run speed, and lets go of the keys
//     where its ground friction (base times run speed) stops it on its point: 4.5 m/s^2, 4.5 m/s and 67.5 m/s^2,
//     the numbers of the Training Bot body's STUCharacterMoverComponent (1403); on a ramp the speed counts along the
//     floor.
//   - It stops on its point, or within the move's arrival distance (m_overrideArrivalRadius) when the move names one; unverified:
//     retail stopped 0.05-0.45 m short of the 1.74 points, but its own points may be as far from them. The move's
//     arrived event (3) is raised when it lets go of its keys for the point, its failed event (1) when the walls hold it
//     off it (Outcome).
//   - The far runners (hero 016E) walk with their own body 14ED's values (DATA, 1.74): 6 m/s, up at 66 m/s^2
//     (ground acceleration 11), down at 39 m/s^2 (friction base 6.5), the fast targets 1.74 made them. OW2 put
//     ordinary Training Bots on these routes (4.5 m/s); the server keeps 1.74's. The routes are 1.74's (DATA); OW2
//     changed three of them.
//
// It stands on the floor under it: each tick on the highest surface of the map's collision from StepUp above its
// feet down (ramps and steps), or, while the collision loads or where there is none, at the height between its
// last point and the next one in step with the way it went. It keeps its middle Clearance off the walls that stop a
// mover (clearOf); its walk ends where they hold it off its point.
package bots

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/game/world"
)

// Numbers of the walk.
const (
	arrived = Arrived // metres from the point at which a walk needs no keys, when its move names no distance (INFERRED)
	// StepUp is the metres above its feet the floor under a walking bot may be (a step, a ramp).
	StepUp = 0.6
	// Drop is the metres below its feet the floor may be.
	Drop     = 4.0
	maxSlope = 1.0 // rise per metre up to which the speed is along the floor (the bodies' max_slope, 45 deg)
	// Entity is the id of bot 0: bot n is Entity + n, entity id type 2 like the game mode entity.
	Entity uint32 = 0xC0001000
	// NoticeEntity is the id of bot 0's name-bearing controller (Bot.NoticeEntity): bot n's is NoticeEntity + n.
	NoticeEntity uint32 = 0xC0100000
	// HintEntity is the handle of the map's hint point n (by identifier order) in the AI's world: the server's own.
	HintEntity uint32 = 0xC0200000
	forward           = 127          // the throttle byte of a key held all the way
	yawUnits          = 65536        // s16 angle units per turn
	TurnRate          = yawUnits / 3 // 120 degrees a second
	TurnAfter         = 0.5          // seconds it turns on after it lets go of the keys (28 to 33 ticks)
	catchUp           = 4            // ticks a late step walks at most (driver.ServerCatchUp: the time of the ticks the server skipped is dropped)
	epsilon           = 1e-9
	// SettleTicks: a walking bot's state goes in every frame, as retail sent them. A standing one changes nothing,
	// so its record goes once a second (staggered by bot), and in every frame for a second after it stopped.
	SettleTicks = 63 // about a second of 16 ms ticks
	// Dead is the movement state's dead flag: the 3P animation's dead pose.
	Dead = 0x2000
)

// HeroData is a bot hero's entry in the spawner table.
type HeroData struct {
	Name   string  `json:"name"`
	Body   string  `json:"body"`
	Health float64 `json:"health"`
}

// Spawner is one AI spawner of a map.
type Spawner struct {
	Hero       string                     `json:"hero"`
	Team       int                        `json:"team"`
	Identifier *json.RawMessage           `json:"identifier"`
	Position   [3]float64                 `json:"position"`
	Rotation   [4]float64                 `json:"rotation"`
	Graphs     []string                   `json:"graphs"`
	Vars       map[string]json.RawMessage `json:"vars"`
}

type mapEntry struct {
	Spawners []Spawner             `json:"spawners"`
	Hints    map[string][3]float64 `json:"hints"`
}

// Table is data/ai_spawners_174.json.
type Table struct {
	Heroes map[string]HeroData `json:"heroes"`
	Maps   map[string]mapEntry `json:"maps"`
}

// LoadTable reads the spawner table; a missing file means no bots.
func LoadTable(dataDir string) (*Table, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "ai_spawners_174.json"))
	if os.IsNotExist(err) {
		return &Table{}, nil
	}
	if err != nil {
		return nil, err
	}
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("bots: %w", err)
	}
	return &t, nil
}

// Speeds are a bot body's walking numbers.
type Speeds struct {
	Run   float64 // m/s
	Accel float64 // m/s^2 up to full speed
	Brake float64 // m/s^2 down to a stop
}

// Floor is the map's collision as the bots use it.
type Floor interface {
	// Ground is the highest surface at (x, z) between bottom and top.
	Ground(x, z, top, bottom float64) (y float64, ok bool)
}

// Walls is a floor that also answers where the walls stand: the distance from (x, y, z) along the level way (dx, dz)
// to the first wall within reach.
type Walls interface {
	Wall(x, y, z, dx, dz, reach float64) (float64, bool)
}

// WallsNear is Walls that can also say at once that no wall stands in a box, so that a walk out in the open casts no rays.
type WallsNear interface {
	WallsNear(low, high [3]float64) bool
}

// Obstacles is a floor that also answers what stands only now, which a way over the map's navigation does not go round (a made
// entity, a wall of Mei's): the distance along the level way (dx, dz) to the first within reach.
type Obstacles interface {
	Obstacle(x, y, z, dx, dz, reach float64) (float64, bool)
}

// Wayfinder is a floor that also gives a walk's way round the walls from where its leg starts (the point its last walk was
// for, its spawner's place at first) to its point (the navigation's way, nav.Grid.Path, the point last); false while it has none for the leg
// (the walk then goes straight).
type Wayfinder interface {
	Way(from, to [3]float64) ([][3]float64, bool)
}

// Pacer is a Wayfinder that spares only so many way searches a tick (Spare): a bot whose leg it has none for now goes without keys at
// that tick, as one with no move does, and asks again at its next. Its walk then begins a tick or a few later. from and to are the leg
// Way is asked for once the bot is spared: a Pacer may search it over several ticks and then give the way it found.
type Pacer interface {
	Spare(b *Bot, from, to [3]float64) bool
}

// Hint is a hint point of a map: its identifier, its place and its handle in the AI's world.
type Hint struct {
	Identifier uint64
	Place      [3]float64
	Entity     uint32
}

// Hints are a map's AI hint points, by identifier (the handle of the n-th in identifier order is HintEntity + n).
func (t *Table) Hints(mapGUID uint64) []Hint {
	entry, ok := t.Maps[fmt.Sprintf("0x%016X", mapGUID)]
	if !ok {
		return nil
	}
	out := make([]Hint, 0, len(entry.Hints))
	for key, place := range entry.Hints {
		out = append(out, Hint{Identifier: parseHex(key), Place: place})
	}
	slices.SortFunc(out, func(a, b Hint) int { return cmp.Compare(a.Identifier, b.Identifier) })
	for i := range out {
		out[i].Entity = HintEntity + uint32(i)
	}
	return out
}

// Throttles are the (right, forward) throttle bytes the bot holds, as its movement state sends them.
func (b *Bot) Throttles() [2]int { return b.held }

// Summoned reports whether a mode's graph had the bot's spawner make it (Spawn; from main). Such a bot runs its spawner's graphs
// (Graphs) and is not made again when it dies: its own graphs take it away (the Tutorial's 0x0A5B and 0x0B4E). The Practice
// Range's spawners make theirs at the start and again after a death and name no identifier.
func (b *Bot) Summoned() bool {
	return b.spawner.Identifier != nil && string(*b.spawner.Identifier) != "null"
}

// Graphs are the graph indexes the spawner gives the bot's AI (none: the bot stands), in its order.
func (b *Bot) Graphs() []int {
	out := make([]int, 0, len(b.spawner.Graphs))
	for _, g := range b.spawner.Graphs {
		out = append(out, int(parseHex(g)&0xFFFFFFFFFFFF))
	}
	return out
}

// GraphVars are the variables the spawner sets on its graphs, by the identifier that names each, as the table writes them:
// a list of identifiers ("0x..." strings) or an int.
func (b *Bot) GraphVars() map[uint64]json.RawMessage {
	out := make(map[uint64]json.RawMessage, len(b.spawner.Vars))
	for key, raw := range b.spawner.Vars {
		out[parseHex(key)] = raw
	}
	return out
}

// Outcome is how a walk to the AI's point ended.
type Outcome int

// The outcomes of a walk.
const (
	Walking Outcome = iota // no walk ended since the last asked
	Reached                // it let go of its keys on (or within the move's arrival distance of) its point
	Blocked                // the walls held it off its point: it stands where they did
)

// Clearance is how far a walking bot keeps its middle from the walls: its body's radius (INFERRED from its capsule).
// The routes' straight lines between their points run through door posts and along walls closer than that (the
// bridge's walker passes a post and then a wall 0.31 m to its left for 7 m); the live game's walk keeps its body off
// them, so a walk here is pushed off every wall nearer than Clearance at the bot's knees and chest.
const Clearance = 0.5

// clearOf is (x, z) pushed off the walls nearer than Clearance: from the nearest of sixteen level ways at a time (eight
// miss a door post's corner between them), three times at most (a corner, a doorway's two sides).
func clearOf(x, y, z float64, walls Walls) (float64, float64) {
	near, canTell := walls.(WallsNear)
	for range 3 {
		// The rays below stay inside this box; the margin is above any rounding of theirs.
		const margin = 1e-6
		if canTell && !near.WallsNear([3]float64{x - Clearance - margin, y + 0.7 - margin, z - Clearance - margin}, [3]float64{x + Clearance + margin, y + 1.4 + margin, z + Clearance + margin}) {
			break
		}
		nearest, way := Clearance, [2]float64{}
		for i := range 16 {
			a := float64(i) * math.Pi / 8
			dx, dz := math.Sin(a), math.Cos(a)
			for _, h := range []float64{0.7, 1.4} {
				if d, hit := walls.Wall(x, y+h, z, dx, dz, Clearance); hit && d < nearest {
					nearest, way = d, [2]float64{dx, dz}
				}
			}
		}
		if nearest >= Clearance {
			break
		}
		x, z = x-way[0]*(Clearance-nearest), z-way[1]*(Clearance-nearest)
	}
	return x, z
}

func s16(units int) int {
	m := (units + 0x8000) % yawUnits
	if m < 0 {
		m += yawUnits
	}
	return m - 0x8000
}

// s16f is s16 for a fractional angle, as Python's % on floats.
func s16f(units float64) float64 {
	m := math.Mod(units+0x8000, yawUnits)
	if m < 0 {
		m += yawUnits
	}
	return m - 0x8000
}

func round(x float64) int { return int(math.RoundToEven(x)) }

// yawOf is a rotation about +Y (x, y, z, w) as the commands' yaw units.
func yawOf(rotation [4]float64) int {
	return s16(round(math.Atan2(rotation[1], rotation[3]) * yawUnits / math.Pi))
}

// heading is the yaw that faces (dx, dz): the mover's forward is (sin, cos) of the yaw (x, z).
func heading(dx, dz float64) int { return s16(round(math.Atan2(dx, dz) * yawUnits / (2 * math.Pi))) }

// turned is yaw turned toward by at most units, the short way.
func turned(yaw float64, toward int, units float64) float64 {
	left := s16f(float64(toward) - yaw)
	return s16f(yaw + math.Max(-units, math.Min(units, left)))
}

// throttles are the (right, forward) bytes of a walk along direction (x, z) by a body facing yaw: forward is (sin,
// cos) of the yaw, right (-cos, sin), as in the mover.
func throttles(yaw float64, direction [2]float64) [2]int {
	angle := yaw * 2 * math.Pi / yawUnits
	dx, dz := direction[0], direction[1]
	fwd := dx*math.Sin(angle) + dz*math.Cos(angle)
	right := -dx*math.Cos(angle) + dz*math.Sin(angle)
	return [2]int{round(right * forward), round(fwd * forward)}
}

// Bot is one training bot.
type Bot struct {
	Entity uint32
	// NoticeEntity is the stable, name-bearing controller used only by the HUD's
	// elimination/assist text. The body's Entity changes on respawn, but this
	// identity remains. Zero means use Entity (for stand-alone test bots).
	NoticeEntity uint32
	Hero         uint64
	Name         string
	Body         uint64
	Team         int
	Health       float64
	// Dead: killed, it stands still with the dead flag until it is made again.
	Dead bool
	// HurtBy is the entity whose hit hurt it last (0: none yet); PlayerHitAt the match's time of a player's last hit
	// (0: none yet).
	HurtBy      uint32
	PlayerHitAt float64
	// RecordsFrom is a respawned bot's first record tick (after its create); nil: from the start.
	RecordsFrom *int
	Position    [3]float64
	Yaw         float64
	Velocity    [3]float64

	spawner Spawner
	dropped bool // its AI let go of its walk before the walk ended (tick)
	hero    HeroData
	hints   map[string][3]float64
	speeds  Speeds

	speed, accel, brake float64
	pace                float64
	direction           [2]float64
	// goal is the point the AI's move names (nil: none), arrive its arrival distance; reached the point its last walk
	// ended at (a walk is begun for a point it has not ended at), outcome how that walk ended, until asked (Outcome).
	goal           *[3]float64
	arrive         float64
	reached        *[3]float64
	outcome        Outcome
	faceYaw        *int // the yaw its AI's aim asks it to face while it does not walk (nil: none)
	target         *[3]float64
	way            [][3]float64 // the points of its walk's way it has still to pass before its target
	aside          float64      // the side it last went round an obstacle (roundObstacle)
	asideBest      float64      // how near its point it has been while an obstacle stood ahead
	asideFor       float64      // the seconds since it last came nearer
	scale          float64      // SetWalkScale's, while scaled
	scaled         bool
	legFrom        [3]float64 // where its walk's leg starts: its last point, its spawner's place at first
	start          [3]float64
	keys           bool
	turning        float64
	held, lastHeld [2]int
	inputTick      *int
	movedTick      *int
	lastTick       *int
	// carried: a physics body outside this package moves it (Place); flightFlags are that body's movement flags.
	carried     bool
	flightFlags uint32
}

func parseHex(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
	return n
}

// New makes a bot from its spawner. speeds are the walking numbers of the hero's body.
func New(entity uint32, spawner Spawner, hero HeroData, hints map[string][3]float64, speeds Speeds) *Bot {
	b := &Bot{
		Entity: entity, Hero: parseHex(spawner.Hero), Name: hero.Name, Body: parseHex(hero.Body), Team: spawner.Team,
		Health:  hero.Health,
		spawner: spawner, hero: hero, hints: hints, speeds: speeds,
		speed: speeds.Run, accel: speeds.Accel, brake: speeds.Brake, direction: [2]float64{0, 1},
	}
	b.PlaceAtSpawn(spawner.Position, float64(yawOf(spawner.Rotation)))
	return b
}

// PlaceAtSpawn puts a fresh bot at its spawn pose.
func (b *Bot) PlaceAtSpawn(position [3]float64, yaw float64) {
	b.Position, b.Yaw = position, yaw
	b.start, b.legFrom = position, position
}

// Goal gives the bot its AI's move now: the point it goes to and the distance from it within which it has arrived (0: it
// walks onto the point); nil: no move. A new point begins a walk to it (from a standing start or on from the walk under way);
// a point its last walk ended at begins none; no point lets a walk under way go, its friction stopping it.
func (b *Bot) Goal(to *[3]float64, arrive float64) {
	if to == nil {
		b.goal = nil
		return
	}
	p := *to
	b.goal, b.arrive = &p, arrive
}

// Face is the yaw its AI's aim asks it to face while it does not walk (nil: none); it turns to it at its turn rate.
func (b *Bot) Face(yaw *int) { b.faceYaw = yaw }

// Outcome is how its last walk ended, once: Walking when none ended since the last asked.
func (b *Bot) Outcome() Outcome {
	o := b.outcome
	b.outcome = Walking
	return o
}

// Step walks the bot to its AI's point up to tick, a tick being seconds long, on the map's floor if loaded (nil: none).
func (b *Bot) Step(tick int, seconds float64, floor Floor) {
	if b.Dead {
		return
	}
	ticks := 1
	if b.lastTick != nil {
		ticks = tick - *b.lastTick
	}
	if ticks <= 0 {
		return
	}
	b.lastTick = &tick
	for at := tick - min(ticks, catchUp) + 1; at <= tick; at++ {
		b.tick(at, seconds, floor)
	}
}

// SetWalkScale is the share of its run speed the movement mods its statuses have on leave it (mover.WalkScaleOf).
func (b *Bot) SetWalkScale(scale float64) { b.scale, b.scaled = scale, true }

func (b *Bot) walkScale() float64 {
	if !b.scaled {
		return 1
	}
	return b.scale
}

func (b *Bot) tick(tick int, dt float64, floor Floor) {
	beforePos, beforeYaw := b.Position, round(b.Yaw)
	b.held = [2]int{}
	waits := false // its leg's way search waits for a later tick (Pacer)
	switch {
	case b.goal == nil:
		if b.keys { // the move went: it lets go, its friction stops it
			b.keys = false
			b.turning = TurnAfter
			b.dropped = b.reached == nil
		}
	case b.reached != nil && *b.reached == *b.goal:
		// it ended its walk at this point: it stands until its AI names another
	case b.target == nil || *b.target != *b.goal || b.dropped:
		// a walk its AI let go of before it ended (dropped) sets off again when the move comes back for the same point:
		// else it stood by the point with no end of its walk, and the move state that asked waited for ever (tutorial
		// 0xBF1 n6, the third training bot of the weapon step)
		if pacer, ok := floor.(Pacer); ok && !pacer.Spare(b, b.legFrom, *b.goal) {
			waits = true
			break
		}
		b.begin(*b.goal, floor)
	}
	if b.keys && !waits {
		b.walk(tick, dt, floor)
	} else {
		if b.target != nil && (b.pace > 0 || b.Velocity != [3]float64{}) {
			b.slide(dt, floor)
		}
		switch {
		case b.turning > epsilon:
			b.turning -= dt
			b.turn(dt)
		case b.faceYaw != nil:
			b.Yaw = turned(b.Yaw, *b.faceYaw, TurnRate*dt)
		}
	}
	if b.Position != beforePos || round(b.Yaw) != beforeYaw {
		b.movedTick = &tick
	}
}

// begin sets off toward the point (from where it stands, or on from the walk under way), on its way round the walls when the
// map's collision has one for the leg from the point its last walk was for.
func (b *Bot) begin(to [3]float64, floor Floor) {
	t := to
	b.target, b.reached, b.dropped = &t, nil, false
	b.start = b.Position
	b.keys = true
	b.turning = 0
	b.way = nil
	b.aside, b.asideBest, b.asideFor = 0, 0, 0
	if finder, ok := floor.(Wayfinder); ok {
		if way, found := finder.Way(b.legFrom, t); found && len(way) > 1 {
			b.way = append([][3]float64(nil), way[:len(way)-1]...)
		}
	}
	b.legFrom = t
}

// end ends the walk with an outcome: it stands on (Reached) or by (Blocked) its point until its AI names another.
func (b *Bot) end(o Outcome) {
	b.keys = false
	b.reached, b.outcome = b.target, o
}

func (b *Bot) walk(tick int, dt float64, floor Floor) {
	x, z := b.Position[0], b.Position[2]
	for len(b.way) > 0 && math.Hypot(b.way[0][0]-x, b.way[0][2]-z) <= wayPass {
		b.way = b.way[1:]
	}
	goal := *b.target
	if len(b.way) > 0 {
		goal = b.way[0]
	}
	toGoal := math.Hypot(goal[0]-x, goal[2]-z)
	distance := toGoal + b.wayLeft() // to its target, along its way
	if distance <= max(arrived, b.arrive) {
		b.end(Reached)
		b.stand()
		return
	}
	b.direction = [2]float64{(goal[0] - x) / toGoal, (goal[2] - z) / toGoal}
	if b.roundObstacle(tick, dt, distance, floor) {
		return
	}
	b.turn(dt)
	b.pace = math.Min(b.speed*b.walkScale(), b.pace+b.accel*dt)
	b.held = throttles(b.Yaw, b.direction)
	b.lastHeld = b.held
	b.inputTick = &tick
	stride, slide := b.pace*dt, b.slideLength(dt)
	if distance-stride <= slide+b.arrive {
		// its last tick with keys: from here its friction slides it onto the point (or within the move's distance of it)
		stride = max(0, distance-slide-b.arrive)
		b.end(Reached)
		b.turning = TurnAfter
	}
	gone := b.advance(stride, toGoal, goal, dt, floor)
	if gone >= toGoal-epsilon && math.Hypot(goal[0]-b.Position[0], goal[2]-b.Position[2]) > arrived {
		if len(b.way) > 0 {
			b.way = b.way[1:] // the walls hold it off a point of its way: on to the next
			return
		}
		if b.keys {
			// the walls hold it off its point: its walk ends where it stands
			b.end(Blocked)
			b.turning = TurnAfter
			b.stand()
		}
	}
}

// A walk meets an obstacle its way does not know of (Obstacles). HYPOTHESIS, the stock server's AI is not in the client: it heads
// along the obstacle by the least turn that clears obstacleLook, keeping to the side it took for the walk, and gives its walk up as Blocked
// when it has come no nearer its point for obstacleGiveUp seconds.
const (
	obstacleLook   = 1.0 // metres ahead it looks; more than Clearance, which holds it off
	obstacleGiveUp = 6.0 // seconds: longer than a wall of Mei's stands
	obstacleTurns  = 7   // tries each way, in steps of pi/8
)

// roundObstacle turns its heading off an obstacle ahead; true when it gave its walk up.
func (b *Bot) roundObstacle(tick int, dt, distance float64, floor Floor) bool {
	obstacles, ok := floor.(Obstacles)
	if !ok {
		return false
	}
	clear := func(dx, dz float64) bool {
		for _, h := range []float64{0.7, 1.4} {
			if _, hit := obstacles.Obstacle(b.Position[0], b.Position[1]+h, b.Position[2], dx, dz, obstacleLook); hit {
				return false
			}
		}
		return true
	}
	if clear(b.direction[0], b.direction[1]) {
		b.asideBest, b.asideFor = 0, 0
		return false
	}
	if b.asideBest == 0 || distance < b.asideBest-0.1 {
		b.asideBest, b.asideFor = distance, 0
	}
	b.asideFor += dt
	if b.asideFor >= obstacleGiveUp {
		b.asideBest, b.asideFor = 0, 0
		b.end(Blocked)
		b.turning = TurnAfter
		b.stand()
		return true
	}
	sides := []float64{1, -1}
	if b.aside < 0 {
		sides = []float64{-1, 1}
	}
	if b.aside == 0 {
		// no side yet: the least turn either way
		for turn := 1; turn <= obstacleTurns; turn++ {
			for _, side := range sides {
				if dx, dz := turned2(b.direction, side*float64(turn)); clear(dx, dz) {
					b.direction, b.aside = [2]float64{dx, dz}, side
					return false
				}
			}
		}
		return false
	}
	for _, side := range sides {
		for turn := 1; turn <= obstacleTurns; turn++ {
			if dx, dz := turned2(b.direction, side*float64(turn)); clear(dx, dz) {
				b.direction, b.aside = [2]float64{dx, dz}, side
				return false
			}
		}
	}
	return false
}

// turned2 is a level direction turned by steps of pi/8.
func turned2(d [2]float64, steps float64) (dx, dz float64) {
	sin, cos := math.Sincos(steps * math.Pi / 8)
	return d[0]*cos + d[1]*sin, d[1]*cos - d[0]*sin
}

// wayPass is how near a point of its way a walk comes before it heads for the next.
const wayPass = 0.2

// wayLeft is the length of its way from its next point on to its target (0 with no point left).
func (b *Bot) wayLeft() float64 {
	if len(b.way) == 0 {
		return 0
	}
	left := 0.0
	for i := 1; i < len(b.way); i++ {
		left += math.Hypot(b.way[i][0]-b.way[i-1][0], b.way[i][2]-b.way[i-1][2])
	}
	last := b.way[len(b.way)-1]
	return left + math.Hypot(b.target[0]-last[0], b.target[2]-last[2])
}

// slide: no keys, its friction stops it, never past its point.
func (b *Bot) slide(dt float64, floor Floor) {
	b.pace = max(0, b.pace-b.brake*dt)
	x, z := b.Position[0], b.Position[2]
	distance := math.Hypot(b.target[0]-x, b.target[2]-z)
	moving := b.pace > 0 && distance > epsilon
	if moving && b.advance(b.pace*dt, distance, *b.target, dt, floor) < distance-epsilon {
		return
	}
	b.stand()
}

func (b *Bot) stand() {
	b.pace = 0
	b.Velocity = [3]float64{}
	b.way = nil
}

// slideLength is how far its friction slides it from its speed now, tick by tick.
func (b *Bot) slideLength(dt float64) float64 {
	slow := b.brake * dt
	length, pace := 0.0, b.pace-slow
	for pace > 0 {
		length += pace * dt
		pace -= slow
	}
	return length
}

func (b *Bot) turn(dt float64) {
	b.Yaw = turned(b.Yaw, heading(b.direction[0], b.direction[1]), TurnRate*dt)
}

// advance moves stride along the floor the way it walks, not past the point it heads for (goal, distance away); it
// returns the ground distance gone.
func (b *Bot) advance(stride, distance float64, goal [3]float64, dt float64, floor Floor) float64 {
	x, y, z := b.Position[0], b.Position[1], b.Position[2]
	dx, dz := b.direction[0], b.direction[1]
	probe := math.Min(stride, distance)
	rise := b.floor(x+dx*probe, y, z+dz*probe, floor) - y
	if 0 < math.Abs(rise) && math.Abs(rise) <= maxSlope*probe {
		stride *= probe / math.Hypot(probe, rise)
	}
	var nx, nz float64
	if stride >= distance {
		stride = distance
		nx, nz = goal[0], goal[2]
	} else {
		nx, nz = x+dx*stride, z+dz*stride
	}
	if walls, ok := floor.(Walls); ok {
		nx, nz = clearOf(nx, y, nz, walls)
		if b.asideBest == 0 && math.Hypot(goal[0]-nx, goal[2]-nz) >= distance-epsilon {
			stride = distance // the walls hold it off the point: it is there
		}
	}
	ny := b.floor(nx, y, nz, floor)
	b.Position = [3]float64{nx, ny, nz}
	b.Velocity = [3]float64{(nx - x) / dt, (ny - y) / dt, (nz - z) / dt}
	return stride
}

// floor is the height its feet take at (x, z): the floor of the collision, else the height between the walk's
// start and its target at the share of the way it has gone.
func (b *Bot) floor(x, y, z float64, floor Floor) float64 {
	if floor != nil {
		if ground, ok := floor.Ground(x, z, y+StepUp, y-Drop); ok {
			return ground
		}
	}
	sx, sy, sz := b.start[0], b.start[1], b.start[2]
	tx, ty, tz := b.target[0], b.target[1], b.target[2]
	whole := math.Hypot(tx-sx, tz-sz)
	gone := 1.0
	if whole > 0 {
		gone = min(1, math.Hypot(x-sx, z-sz)/whole)
	}
	return sy + (ty-sy)*gone
}

// Hold keeps it standing through tick while something holds it (a stun, a sleep, a knock-down): no keys and no speed,
// its AI's point kept for when it walks on, and its ticks counted so that it does not catch them up after.
func (b *Bot) Hold(tick int) {
	if b.lastTick != nil && tick <= *b.lastTick {
		return
	}
	b.lastTick = &tick
	if b.held != [2]int{} || b.pace != 0 || b.Velocity != [3]float64{} {
		b.movedTick = &tick
	}
	b.held = [2]int{}
	b.pace = 0
	b.Velocity = [3]float64{}
}

// Carry holds it standing at a place through tick, as Hold does, for something that carries it there (an Attach of its
// statescript); a move is a move of its record.
func (b *Bot) Carry(tick int, at [3]float64) {
	b.Hold(tick)
	if b.Position != at {
		b.Position = at
		b.movedTick = &tick
	}
}

// Walking reports whether it walks: its keys held, or its friction still sliding it.
func (b *Bot) Walking() bool { return b.keys || b.pace > 0 }

// Died: killed, it stops where it is, and its records carry the dead flag (every frame for a while).
func (b *Bot) Died(tick int) {
	b.Dead = true
	b.keys = false
	b.held = [2]int{}
	b.stand()
	b.movedTick = &tick
}

// RecordDue reports whether this frame carries its state: each frame while it walks and SettleTicks after, else
// about once a second. every is the ticks between the frames sent, so that a resting bot's turn falls on a tick
// that sends.
func (b *Bot) RecordDue(tick, every int) bool {
	if b.RecordsFrom != nil && tick < *b.RecordsFrom {
		return false
	}
	if b.Walking() || b.carried || (b.movedTick != nil && tick-*b.movedTick < SettleTicks) {
		return true
	}
	period := max(1, SettleTicks/every)
	return (tick/every)%period == int(b.Entity)%period
}

// Movement is its state for the clients, as a player body's. The 3P animation takes the throttles as the input
// direction against the body's yaw and its speed from the velocity: while it walks they point the way it walks,
// seen from its yaw, at full throttle (retail sent 126-127 from the first tick of a walk to its last); after, they
// are 0 and +36 (InputFrame) names the last tick with keys held, its throttles in +34/+35.
func (b *Bot) Movement(tick int, gravity float64) *world.Movement {
	var inputFrame *int
	switch {
	case b.held != [2]int{}:
		// keys held now: the state's own frame
	case b.inputTick == nil:
		inputFrame = world.FramePtr(world.NoInput)
	case *b.inputTick >= tick:
		// +36 must go as the state's own frame (one 0 bit): the client reads +34/+35 only when the decoded +36
		// differs from +8, and the same frame written out would leave them in the bits, the rest of the record
		// read out of step (the bot jumped away and back; the client crashed in the movement reader).
	default:
		inputFrame = world.FramePtr(*b.inputTick)
	}
	flags := b.flightFlags
	if b.Dead {
		flags |= Dead
	}
	return &world.Movement{
		Position: b.Position, Yaw: s16(round(b.Yaw)), Velocity: b.Velocity, Flags: flags, Throttles: b.held,
		InputFrame: inputFrame, InputThrottles: b.lastHeld, Gravity: gravity,
	}
}

// Respawned is the bot made again at its spawner under a new entity id, its records from recordsFrom on.
func Respawned(b *Bot, entity uint32, recordsFrom int) *Bot {
	fresh := New(entity, b.spawner, b.hero, b.hints, b.speeds)
	fresh.NoticeEntity = b.NoticeEntity
	fresh.RecordsFrom = &recordsFrom
	return fresh
}

// Planted is an AI spawner of a map, for a reader that only shows the map.
type Planted struct {
	Hero uint64
	Name string // the table's name of the hero (Training Bot)
	Team int
	// Identifier is 0 for a spawner of every mode; one with a number stands only in the modes that list it.
	Identifier uint64
	Position   [3]float64
	Rotation   [4]float64 // x y z w
}

// Planted is every AI spawner of the map, whatever the mode, in the table's order; nil for a map the table lacks.
func (t *Table) Planted(mapGUID uint64) []Planted {
	var out []Planted
	for _, sp := range t.Maps[fmt.Sprintf("0x%016X", mapGUID)].Spawners {
		var identifier string
		if sp.Identifier != nil {
			_ = json.Unmarshal(*sp.Identifier, &identifier) // anything but a string leaves it empty, which counts as 0
		}
		out = append(out, Planted{Hero: parseHex(sp.Hero), Name: t.Heroes[sp.Hero].Name, Team: sp.Team, Identifier: parseHex(identifier),
			Position: sp.Position, Rotation: sp.Rotation})
	}
	return out
}

// Make is the bots of a map: one per AI spawner that needs no mode identifier (the Practice Range's need none; the
// Tutorial's do). speedsOf gives a body's walking numbers.
func (t *Table) Make(mapGUID uint64, speedsOf func(body uint64) Speeds) []*Bot {
	entry, ok := t.Maps[fmt.Sprintf("0x%016X", mapGUID)]
	if !ok {
		return nil
	}
	var out []*Bot
	for _, sp := range entry.Spawners {
		hero, ok := t.Heroes[sp.Hero]
		if !ok || (sp.Identifier != nil && string(*sp.Identifier) != "null") {
			continue
		}
		bot := New(Entity+uint32(len(out)), sp, hero, entry.Hints, speedsOf(parseHex(hero.Body)))
		// A distinct named controller allows client graph 1FC0's CD7F3617
		// to format ELIMINATED: <name>. The 1403 bot body cannot accept
		// component 29 (BattleTag); retain its normal combat entity.
		bot.NoticeEntity = NoticeEntity + uint32(len(out))
		out = append(out, bot)
	}
	return out
}

// Spawn makes the bot of the map's AI spawner of the identifier (a mode graph's STUStatescriptActionStrobeAISpawners: the Tutorial's 0xB57 and 0xB58
// name theirs), its records from recordsFrom; false when the map has no such spawner (from main, bots.Table.Spawn).
func (t *Table) Spawn(mapGUID, identifier uint64, entity uint32, recordsFrom int, speedsOf func(body uint64) Speeds) (*Bot, bool) {
	if t == nil {
		return nil, false
	}
	entry, ok := t.Maps[fmt.Sprintf("0x%016X", mapGUID)]
	if !ok {
		return nil, false
	}
	for _, sp := range entry.Spawners {
		hero, known := t.Heroes[sp.Hero]
		if !known || sp.Identifier == nil || parseHex(strings.Trim(string(*sp.Identifier), `"`)) != identifier {
			continue
		}
		b := New(entity, sp, hero, entry.Hints, speedsOf(parseHex(hero.Body)))
		b.RecordsFrom = &recordsFrom
		return b, true
	}
	return nil, false
}

// Arrived is the metres from its point at which a walk needs no keys, when its move names no distance (INFERRED; the hero
// bots' walk, match.heroCommand, takes the same).
const Arrived = 0.05
