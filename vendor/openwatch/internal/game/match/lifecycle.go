// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
	"slices"

	"openwatch/internal/game/guidname"
)

func newStream(entity uint32) *statescript.Stream { return statescript.NewStream(entity) }

// collisionWorld is the map's collision with the objects over it, nil while it loads.
func (m *Match) collisionWorld() *collision.World { return m.collisionView() }

// baseWorld is the map's collision alone, nil while it loads. The match holds it once it has it: the library keeps only the last few
// maps, and with more maps than that in play each lookup would push another match's map out and load this one again.
func (m *Match) baseWorld() *collision.World {
	if m.base == nil {
		mode := m.maps.ModeGUID
		m.base = m.deps.Collision.WorldWhenReady(m.maps.MapGUID, m.maps.Name, &mode)
	}
	return m.base
}

// mapLoading says whether the map's collision still loads (baseWorld is nil until then). A hero bot's body does not step
// meanwhile (TakeCommands). Its mover has a flat floor and no walls until the map comes (mover.New), so a step walks through the
// walls. A player's commands are taken: dropping them lost the presses of every test that plays at once (25 match tests).
// Live 2026-11-24, King's Row VS AI (match D0DE): the bots were made 0.9 s before the map's collision, and two of them fell under
// the map's barred height 3.7 s after the match began, 15 m from their spawn room. INFERRED: they walked out through its walls on
// the flat floor (TestFillersDoNotWalkWhileTheMapsCollisionLoads shows that the fillers walk during the load).
// Only the first load holds them: a failed load's miss can leave the library's few kept maps, and the next ask loads it again.
func (m *Match) mapLoading() bool {
	if m.baseTried || m.deps.Collision == nil || m.baseWorld() != nil {
		return false
	}
	mode := m.maps.ModeGUID
	if m.deps.Collision.Loading(m.maps.MapGUID, &mode) {
		return true
	}
	m.baseTried = true
	return false
}

// navigation is the map's navigation, which the blink's fallback walks (mover.SetNavigation): nil while it loads, as its
// collision does, and for a map with none.
func (m *Match) navigation() *nav.Grid {
	if m.deps.Collision == nil {
		return nil
	}
	if m.grid == nil {
		m.grid = m.deps.Collision.Navigation(m.maps.MapGUID)
	}
	return m.grid
}

// floor is the map's collision as the bots stand on it, and its navigation, over which their walks find their ways (nil: the
// map has none, or it is still loading).
type floor struct {
	w      *collision.World
	nav    *nav.Grid
	radius float64 // the walkers' radius: what a way keeps from the walkable set's edge where it can
	// doors are what the walkable set has taken out of it now (Match.pathCuts): shut doors, standing breakables, marked statics.
	doors []nav.Box
	// mapOnly says the world is the map's alone, with nothing that stands only for a time: what its bridges answer is kept for the map's
	// every search (nav.Grid.MapBridge).
	mapOnly bool
	// jumps says the way may jump up a ledge (jumpUp); the walker then has to press jump there (Match.hop).
	jumps    bool
	category int // zero uses both character teams
	// voxels keeps the way to the walkable voxels and their bridges alone (nav.Grid.TowardJumping), as before the search was
	// checked against the collision (pathGeometry). The command-driven Retribution run plans its hands so: the checked search
	// anchors a start on the atrium's upper floor to the floor under it and the hands stood there for good. The two searches
	// are doubled until one serves both (the join's record).
	voxels bool
	// made is the match's made entities' parts along a level ray (Match.madeWallRay); nil on a floor a search off the tick uses.
	made func(origin, direction [3]float64, reach float64) (float64, bool)
	// madeNear says whether any of those parts stands in a box (nil: it cannot tell, they may).
	madeNear func(low, high [3]float64) bool
	// rules are what the walker's own data asks of the way (nav.Grid.TowardRuled); nil: the search's stand-ins.
	rules *nav.Rules
	// ends are where the match's ways that fell short ended (nav.Rules.Ends); nil: the grid's, which other matches share.
	ends *nav.Ends
	// answersOnly says whether the world's rays now do nothing but answer (nil: they may do more), so that the search need not
	// ask a step it drops whatever the answer (nav.Grid.TowardClear's pure). Match.raysOnlyAnswer: no ray evaluates a made
	// entity's script, and every object a ray refreshes the walk anchors' ground rays have refreshed at this tick already
	// (solid.refresh's stamp) with the view lag the search keeps.
	answersOnly func() bool
	// freeze keeps what the rays of a search that only answers ask again of the world's solids and made entities while the search
	// runs, and its result lets it go (Match.freezeRays; nil: each ray asks).
	freeze func() (thaw func())
	// pinned is w for one way search at a time on the match's goroutine (Match.wayView), which a search that freezes asks.
	pinned *collision.World
	// frozen says the search runs with its rays frozen (freeze): they only answer.
	frozen bool
	// kept are the map's parts of the frozen passages of the searches on pinned's map (keptPassage; nil: none kept).
	kept map[passageKey]passageMap
	// limit is the most voxels a search against the collision looks at (nav.Grid.TowardClearWithin; 0: nav.PathLimit). The training
	// bots' floor sets nav.ClearLimit: its searches run on the tick, and one toward a goal it could not reach held a tick 687 ms.
	limit int
	// spare says whether a training bot's leg gets its way search at this tick (Match.spareWay); nil: every leg does.
	spare func(*bots.Bot) bool
	// part runs a part of a spared leg's way search (Match.wayPart) and says whether it has ended; found gives the way it ended with
	// to Way (Match.foundWay). nil: Way searches the whole leg.
	part  func(f floor, b *bots.Bot, from, to [3]float64) bool
	found func(from, to [3]float64) (way [][3]float64, ok, have bool)
}

// Spare implements bots.Pacer: a leg is spared once its turn has come (spare) and, on a floor that searches in parts, its search has
// ended (part).
func (f floor) Spare(b *bots.Bot, from, to [3]float64) bool {
	if f.nav == nil || f.spare == nil {
		return true
	}
	if !f.spare(b) {
		return false
	}
	return f.part == nil || f.part(f, b, from, to)
}

// Way is a walk's way over the map's walkable voxels (nav.Grid.Toward: Path between the nearest walkable voxels, else as near
// to the goal as the set joins; after commit 67a72b2d); false with no navigation or no way (the walk
// then goes straight).
func (f floor) Way(from, to [3]float64) ([][3]float64, bool) {
	if f.nav == nil {
		return nil, false
	}
	if f.found != nil {
		if way, ok, have := f.found(from, to); have {
			return way, ok
		}
	}
	if !f.voxels {
		from, to = f.walkAnchor(from), f.walkAnchor(to)
	}
	bridge := nav.Bridge(f.gap)
	if f.mapOnly {
		bridge = f.nav.MapBridge(bridge)
	}
	var jump nav.Bridge
	if f.jumps {
		jump = f.nav.MapBridge(f.jumpUp)
	}
	var way [][3]float32
	var ok bool
	if f.clearSearch() {
		start := f32x3(from)
		clear, clearFrom, pure, thaw := f.clearAsks(start)
		defer thaw()
		way, ok = f.nav.TowardClearWithin(start, f32x3(to), float32(f.radius), clear, clearFrom, pure, f.limit)
	} else {
		rules := nav.Rules{Leaps: nav.StandInLeaps}
		if f.rules != nil {
			rules = *f.rules
		}
		rules.Ends = f.ends
		way, ok = f.nav.TowardRuled(f32x3(from), f32x3(to), float32(f.radius), bridge, jump, f.doors, f.reach, rules)
	}
	if !ok {
		return nil, false
	}
	out := make([][3]float64, len(way))
	for i, p := range way {
		out[i] = [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}
	}
	return out, true
}

// clearSearch says whether Way searches against the match's geometry (nav.Grid.TowardClearWithin; pathGeometry is nil without f.w).
func (f floor) clearSearch() bool { return f.w != nil && !f.mapOnly && !f.voxels }

// clearAsks are a search's asks of the geometry from start: clear for its steps (pathGeometry), clearFrom for those from start itself,
// and pure, whether the rays only answer; with pure the rays stay frozen (freeze) until thaw.
func (f floor) clearAsks(start [3]float32) (clear, clearFrom nav.Bridge, pure bool, thaw func()) {
	thaw = func() {}
	pure = f.answersOnly != nil && f.answersOnly()
	if pure && f.freeze != nil {
		thaw = f.freeze()
		if f.pinned != nil {
			f.w = f.pinned
		}
		f.frozen = true
	}
	clear = f.pathGeometry()
	// The mover can stand with its capsule on a ledge while the ray
	// under its centre hits a steep face. Check access from its actual
	// feet to the first voxel, whose own floor must still be walkable.
	clearFrom = clear
	if !clear(start, start) {
		clearFrom = func(a, b [3]float32) bool {
			if a == start {
				return clear(b, b) && f.reach(a, b) && f.passage(a, b)
			}
			return clear(a, b)
		}
	}
	return clear, clearFrom, pure, thaw
}

func (f floor) movementCategory() int {
	if f.category != 0 {
		return f.category
	}
	return collision.Mover
}

// passage checks ordinary voxel steps and smoothing against physical geometry,
// as bridge already does for missing navigation columns.
func (f floor) passage(a, b [3]float32) bool {
	if f.frozen {
		return f.keptPassage(a, b)
	}
	dx, dz := float64(b[0]-a[0]), float64(b[2]-a[2])
	d := math.Hypot(dx, dz)
	if d == 0 {
		return true
	}
	if !f.bridge(a, b) {
		return false
	}
	// The six clearance rays below stay inside this box. If neither the map
	// nor the frozen object layer can meet it, retain the bridge's ground
	// support checks and avoid repeating exact shape casts in empty space.
	low, high := f.passageBox(a, b, dx, dz, d)
	if !f.w.NearBox(low, high, f.movementCategory()) && (f.made == nil || (f.madeNear != nil && !f.madeNear(low, high))) {
		return true
	}
	// A centre ray can pass between door posts that the walker's capsule
	// cannot. Keep both sides, and its front at the end, out of geometry.
	for _, side := range []float64{0, -f.radius, f.radius} {
		x, z := float64(a[0])-dz/d*side, float64(a[2])+dx/d*side
		// The horizontal section is circular. Its front extends by a radius
		// at the centre, and by zero at either tangent, rather than forming
		// square corners that can reject a body beside a wall.
		front := math.Sqrt(max(0, f.radius*f.radius-side*side))
		for _, height := range []float64{bridgeKnee, 1.2} {
			if _, hit := f.Wall(x, float64(max(a[1], b[1]))+height, z, dx/d, dz/d, d+front); hit {
				return false
			}
		}
	}
	return true
}

// passageBox is the box passage's six clearance rays stay inside.
func (f floor) passageBox(a, b [3]float32, dx, dz, d float64) (low, high [3]float64) {
	low = [3]float64{math.Inf(1), float64(max(a[1], b[1])) + bridgeKnee, math.Inf(1)}
	high = [3]float64{math.Inf(-1), float64(max(a[1], b[1])) + 1.2, math.Inf(-1)}
	for _, side := range []float64{-f.radius, f.radius} {
		x, z := float64(a[0])-dz/d*side, float64(a[2])+dx/d*side
		for _, reach := range []float64{0, d + f.radius} {
			endX, endZ := x+dx/d*reach, z+dz/d*reach
			low[0], low[2] = min(low[0], endX), min(low[2], endZ)
			high[0], high[2] = max(high[0], endX), max(high[2], endZ)
		}
	}
	for k := range low {
		low[k], high[k] = math.Nextafter(low[k], math.Inf(-1)), math.Nextafter(high[k], math.Inf(1))
	}
	return low, high
}

// passageKey is a frozen passage's ends by their bits, with the floor's radius by its bits and its category: what its rays and its
// box are worked out of (keptPassage).
type passageKey struct {
	ends     [6]uint32
	radius   uint64
	category int
}

// passageMap is the map's part of a frozen passage's rays and box (keptPassage): known has a bit for each asked, hits for each
// the map meets. Bits 0 to 5 are the clearance rays by side and height, then the bridge's knee ray and kerb ray, then the box.
type passageMap struct{ known, hits uint16 }

const (
	keptKnee = 6
	keptKerb = 7
	keptBox  = 8
	keptMost = 1 << 14 // the most passages a match keeps (Match.wayView): about 1 MB
)

// keptPassage is passage in a frozen search, with the map's part of its rays and its box kept by its ends (floor.kept) for the
// searches after: the map's answer reads only the map's triangles, which nothing changes after it loads, and the rays and the
// box are worked out of the key alone. The objects' and the made entities' parts are asked at each search (frozenPassage).
func (f floor) keptPassage(a, b [3]float32) bool {
	bits := math.Float32bits
	key := passageKey{[6]uint32{bits(a[0]), bits(a[1]), bits(a[2]), bits(b[0]), bits(b[1]), bits(b[2])}, math.Float64bits(f.radius), f.movementCategory()}
	e, had := f.kept[key]
	was := e
	ok := f.frozenPassage(a, b, &e)
	if f.kept != nil && e != was {
		if !had && len(f.kept) >= keptMost {
			clear(f.kept)
		}
		f.kept[key] = e
	}
	return ok
}

// frozenPassage is passage's answer for a frozen search, with the map's part of each ray and of the box from e when it is known
// (keptWall): the same rays and box, asked in another order, which a frozen search's answers do not depend on (freezeRays). Its
// bridge comes after its clearance rays, and without its knee ray when the centre ray at the knee starts as it does and reaches
// at least as far (kneeAhead): a wall within the shorter reach is within the longer one, so that ray answers for it. Each passage
// still asks a wall ray, so the frozen lists fill at the same passage (frozenRays).
func (f floor) frozenPassage(a, b [3]float32, e *passageMap) bool {
	dx, dz := float64(b[0]-a[0]), float64(b[2]-a[2])
	d := math.Hypot(dx, dz)
	if d == 0 {
		return true
	}
	low, high := f.passageBox(a, b, dx, dz, d)
	category := f.movementCategory()
	if e.known&(1<<keptBox) == 0 {
		e.known |= 1 << keptBox
		if f.w.MapNearBox(low, high, category) {
			e.hits |= 1 << keptBox
		}
	}
	near := e.hits&(1<<keptBox) != 0 || f.w.OverlayNearBox(low, high, category) // NearBox
	if !near && (f.made == nil || (f.madeNear != nil && !f.madeNear(low, high))) {
		return f.keptBridge(a, b, e, true)
	}
	knee := false // whether a clearance ray answers for the bridge's knee ray
	n := uint(0)
	for _, side := range []float64{0, -f.radius, f.radius} {
		x, z := float64(a[0])-dz/d*side, float64(a[2])+dx/d*side
		front := math.Sqrt(max(0, f.radius*f.radius-side*side))
		for _, height := range []float64{bridgeKnee, 1.2} {
			y, ux, uz, reach := float64(max(a[1], b[1]))+height, dx/d, dz/d, d+front
			knee = knee || kneeAhead(a, b, [3]float64{x, y, z}, ux, uz, reach)
			if f.keptWall(e, n, x, y, z, ux, uz, reach) {
				return false
			}
			n++
		}
	}
	return f.keptBridge(a, b, e, !knee)
}

// kneeAhead says whether a level ray starts where the bridge's knee ray does, bit for bit, the same way, and reaches at least as
// far. Then floor.Wall meets a wall along it if it meets one along the knee ray: each part keeps a hit within a longer reach
// (mapRayHit walks the same columns in the same order, and a level ray's heights there do not depend on its reach; the objects'
// mayHit and ObjectBody.Ray, its tree's bounds included, and madeWallRay's box widen with the reach and nothing else).
func kneeAhead(a, b [3]float32, o [3]float64, ux, uz, reach float64) bool {
	from, to := [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}, [3]float64{float64(b[0]), float64(b[1]), float64(b[2])}
	dx, dz := to[0]-from[0], to[2]-from[2]
	d := math.Hypot(dx, dz)
	same := func(p, q float64) bool { return math.Float64bits(p) == math.Float64bits(q) }
	return same(o[0], from[0]) && same(o[1], max(from[1], to[1])+bridgeKnee) && same(o[2], from[2]) && same(ux, dx/d) && same(uz, dz/d) &&
		d <= reach
}

// keptBridge is bridge for frozenPassage, with its knee ray only when withKnee and the map's part of its rays from e (keptWall).
func (f floor) keptBridge(a, b [3]float32, e *passageMap, withKnee bool) bool {
	if f.w == nil {
		return false
	}
	from, to := [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}, [3]float64{float64(b[0]), float64(b[1]), float64(b[2])}
	dx, dz := to[0]-from[0], to[2]-from[2]
	d := math.Hypot(dx, dz)
	if d == 0 {
		return false
	}
	top := max(from[1], to[1]) + bridgeKnee
	if withKnee && f.keptWall(e, keptKnee, from[0], top, from[2], dx/d, dz/d, d) {
		return false
	}
	if to[1] > from[1] { // a way up: a kerb under the knee's height stops a walker too (MEASURED, Gibraltar)
		if f.keptWall(e, keptKerb, from[0], from[1]+bridgeShin, from[2], dx/d, dz/d, d) {
			return false
		}
	}
	for s := 1.0; s < d; s++ {
		if _, ok := f.Ground(from[0]+dx/d*s, from[2]+dz/d*s, top, to[1]-1); !ok {
			return false
		}
	}
	return true
}

// keptWall is Wall's hit for frozenPassage's ray n, its map part from e when known (RayHit with no ignore meets something when its
// map part or its overlay part does). The made entities' part is asked at each ray, as Wall asks it: their frozen list fills at
// the first (frozenRays).
func (f floor) keptWall(e *passageMap, n uint, x, y, z, dx, dz, reach float64) bool {
	o, way, category := [3]float64{x, y, z}, [3]float64{dx, 0, dz}, f.movementCategory()
	if e.known&(1<<n) == 0 {
		e.known |= 1 << n
		if f.w.MapRayMeets(o, way, reach, category) {
			e.hits |= 1 << n
		}
	}
	_, made := f.Obstacle(x, y, z, dx, dz, reach)
	return made || e.hits&(1<<n) != 0 || f.w.OverlayRayMeets(o, way, reach, category)
}

// bridge reports whether a walker crosses a gap in the walkable set from one voxel's point to a lower or level one (nav.Bridge):
// nothing stops a mover along the level way at knee height (bridgeKnee over the higher end), and the collision has ground at
// every metre between, no lower than a metre under the landing (no pit on the way).
func (f floor) bridge(a, b [3]float32) bool {
	if f.w == nil {
		return false
	}
	from, to := [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}, [3]float64{float64(b[0]), float64(b[1]), float64(b[2])}
	dx, dz := to[0]-from[0], to[2]-from[2]
	d := math.Hypot(dx, dz)
	if d == 0 {
		return false
	}
	top := max(from[1], to[1]) + bridgeKnee
	if _, hit := f.Wall(from[0], top, from[2], dx/d, dz/d, d); hit {
		return false
	}
	if to[1] > from[1] { // a way up: a kerb under the knee's height stops a walker too (MEASURED, Gibraltar)
		if _, hit := f.Wall(from[0], from[1]+bridgeShin, from[2], dx/d, dz/d, d); hit {
			return false
		}
	}
	for s := 1.0; s < d; s++ {
		if _, ok := f.Ground(from[0]+dx/d*s, from[2]+dz/d*s, top, to[1]-1); !ok {
			return false
		}
	}
	return true
}

// gap is bridge for a step across a gap in the walkable set, whose landing may lie under the floor the walker is on: that floor, followed
// from the walker's feet to over the landing, must end before it. (Ilios's and Hanamura's spawn rooms: a way went through their floor.)
func (f floor) gap(a, b [3]float32) bool {
	if !f.bridge(a, b) {
		return false
	}
	y, to := float64(a[1]), float64(b[1])
	if to >= y-reachDrop {
		return true
	}
	x, z := float64(a[0]), float64(a[2])
	dx, dz := float64(b[0])-x, float64(b[2])-z
	steps := math.Ceil(math.Hypot(dx, dz) / float64(nav.VoxelXZ))
	for i := 1.0; i <= steps; i++ {
		ground, ok := f.Ground(x+dx*i/steps, z+dz*i/steps, y+bridgeKnee, to-1)
		if !ok {
			return false
		}
		y = ground
	}
	return y <= to+reachDrop
}

// jumpUp reports whether a walker jumps from one voxel's point up to another's: nothing over its head where it stands, and nothing in the way over
// the ledge at the top of its feet, its middle and its head when it comes down on it. The server's choice of heights.
func (f floor) jumpUp(a, b [3]float32) bool {
	if f.w == nil {
		return false
	}
	from, to := [3]float64{float64(a[0]), float64(a[1]), float64(a[2])}, [3]float64{float64(b[0]), float64(b[1]), float64(b[2])}
	dx, dz := to[0]-from[0], to[2]-from[2]
	d := math.Hypot(dx, dz)
	if d < 0.01 {
		return false
	}
	if _, _, hit := f.w.RayHit(from, [3]float64{0, 1, 0}, to[1]-from[1]+jumpHead, collision.Mover, nil); hit {
		return false
	}
	for _, over := range []float64{jumpFeet, jumpHead / 2, jumpHead} {
		if _, hit := f.Wall(from[0], to[1]+over, from[2], dx/d, dz/d, d); hit {
			return false
		}
	}
	return true
}

const (
	jumpFeet = 0.2 // metres over a ledge's top its walker's feet clear
	jumpHead = 1.8 // metres from a walker's feet to the top of its head
)

// reach reports whether a walker at a place gets to a voxel's point: no wall on the level way at its knee, and nothing solid between
// its feet's height and the point, so that the point is not on a floor under the one it stands on.
func (f floor) reach(from, point [3]float32) bool {
	if f.w == nil {
		return true
	}
	a, b := [3]float64{float64(from[0]), float64(from[1]), float64(from[2])}, [3]float64{float64(point[0]), float64(point[1]), float64(point[2])}
	dx, dz := b[0]-a[0], b[2]-a[2]
	if d := math.Hypot(dx, dz); d > 0.01 {
		if _, hit := f.Wall(a[0], a[1]+bridgeShin, a[2], dx/d, dz/d, d); hit {
			return false
		}
	}
	if b[1] >= a[1]-reachDrop {
		return true
	}
	ground, ok := f.Ground(b[0], b[2], a[1]+bridgeKnee, b[1]-reachDrop)
	return !ok || ground <= b[1]+reachDrop
}

// reachDrop is how far under a walker's feet a voxel may be with nothing asked (a step), and how far over a voxel's point the ground may be
// and still be its own (the point stands a voxel over the ground). The server's choice.
const reachDrop = 0.6

// bridgeShin is the height over a walker's feet its way up is looked along: over the steps its mover takes, under a kerb's top. The
// server's choice (HYPOTHESIS: Gibraltar's kerb at (-7.2, -148.3) stops a ray at 0.3 m and passes one at 0.7 m).
const bridgeShin = 0.3

// bridgeKnee is the height over a bridged step's higher end its wall ray runs at (the server's choice, HYPOTHESIS: over a
// stair's rise, under a railing's top).
const bridgeKnee = 0.5

func f32x3(p [3]float64) [3]float32 { return [3]float32{float32(p[0]), float32(p[1]), float32(p[2])} }

// botRadius is the widest of the training bots' bodies' stand radius (their mover values'): what a way keeps off an edge.
func (m *Match) botRadius() float64 {
	r := 0.0
	if m.deps.Movers == nil {
		return r
	}
	for _, b := range m.bots {
		if d, ok := m.deps.Movers.Find(b.Body, m.deps.Log); ok {
			r = max(r, d.StandRadius)
		}
	}
	return r
}

func (f floor) Ground(x, z, top, bottom float64) (float64, bool) {
	g, ok := f.w.Ground(x, z, top, bottom, f.movementCategory())
	return g.Y, ok
}

// Wall is the first wall that stops a mover along the level way (dx, dz) from (x, y, z), within reach.
func (f floor) Wall(x, y, z, dx, dz, reach float64) (float64, bool) {
	d, _, ok := f.w.RayHit([3]float64{x, y, z}, [3]float64{dx, 0, dz}, reach, f.movementCategory(), nil)
	if o, hit := f.Obstacle(x, y, z, dx, dz, reach); hit && (!ok || o < d) {
		return o, true
	}
	return d, ok
}

// WallsNear implements bots.WallsNear: false when no ray of Wall that stays in the box can hit.
func (f floor) WallsNear(low, high [3]float64) bool {
	if f.made != nil && (f.madeNear == nil || f.madeNear(low, high)) {
		return true
	}
	return f.w.NearBox(low, high, collision.Mover)
}

// Obstacle is Wall for what stands only now and the map's navigation does not know of: a made entity's parts (bots.Obstacles).
func (f floor) Obstacle(x, y, z, dx, dz, reach float64) (float64, bool) {
	if f.made == nil {
		return 0, false
	}
	return f.made([3]float64{x, y, z}, [3]float64{dx, 0, dz}, reach)
}

// sends reports whether this tick sends the clients a datagram.
func (m *Match) sends() bool { return m.tick%max(m.every, 1) == 0 }

// paceSends takes the runner's ticks between datagrams from this tick on, and records a change at the tick that ended: the
// replay hands it over there, before it steps this one.
func (m *Match) paceSends(every int) {
	if every = max(every, 1); every != m.every {
		m.every = every
		m.record(map[string]any{"t": "every", "k": m.tick, "n": every})
	}
}

// newestFrame is the newest command frame we have from the client, or our tick before the first.
func (m *Match) newestFrame(p *Player) int {
	if last := int(p.queue.LastFrame()); last != 0 {
		return last
	}
	return m.tick
}

// Update implements server.Match: it runs the spawn steps of players who loaded, keeps their statescript acked, walks
// the training bots, and shows new players and bodies to the others. every is the ticks between the datagrams from this
// tick on (0: 1).
func (m *Match) Update(now float64, tick, every int) {
	defer m.inputs.flush() // the input recording's lines of this tick and of the commands since the last
	m.frameRound++         // also while paused: commands and calls since the last frames may have moved what they share
	m.recordTick(now, tick)
	m.stepReplay() // the frame of the tick that ended, before this one changes anything
	m.paceSends(every)
	m.pause.wall, m.pause.wallTick = now, tick
	if m.stepPause(now, tick) {
		return // nothing of the match moves while it is paused (Pause); the mode graph's frames stand too
	}
	// The match's time leaves the pauses out; its ticks stay the server's, which are the frames the clients run on.
	now -= m.pause.seconds
	m.tick = tick
	m.now = now
	clear(m.madeWireAim)
	m.stepHeldPicks()
	m.stepMode()
	m.stepWorkshop()
	m.followWaitPoints()
	m.stepSetupReminders()
	m.applySides()
	m.sendModeFrames()
	m.promoteMade()
	m.stepBots(tick)
	m.fillSeats()
	m.syncCustomAI()
	m.stepBobs()
	m.stepHeroBots(tick)
	m.applyBodyRespawns()
	m.revived = m.revived[:0] // the old bodies of last tick's resurrections are gone for good (revivedComponent)
	m.stepWaves()
	m.stepDefenderPicks()
	m.stepTurns()
	m.stepObjects(tick)
	m.stepMade(tick)
	m.combat.Observers().Parallel = m.deps.Settings.Body.Get(bodyscript.EnvParallelSnapshot, "") != "off"
	m.combat.Update(now, tick, m.sends())
	m.noteUltimates()
	m.popupBench()
	m.carryOutDestroys() // the frame's graphs ran: what they destroyed goes now (destroys.go)
	if m.assembling() && m.assemblyOver(now) {
		m.endAssemble(now)
	} else if m.settingUp() && m.setupEnds.IsSet() && now >= m.setupEnds.Get() {
		m.endSetup(now)
	}
	// The frames below may name a pet, so its create has to be queued ahead of them.
	m.showBodyPets()
	for _, p := range m.players {
		if p.out == nil {
			continue
		}
		m.updatePlayer(p, now, tick)
	}
	m.stepAFK(now)
	m.endWithoutTeam()
	m.stepStrides()
	m.combat.Projectiles().Release(tick) // the shot records after the frames of the statescript that fired them
	m.notices.Update(now)
	m.showNewcomers()
	for _, viewer := range m.players {
		m.showSpawned(viewer)
		m.showStatics(viewer)
		if viewer.spawned && viewer.out != nil {
			m.showBotNames(viewer)
		}
	}
	m.forgetRemoved()
	m.showMade()
	m.settlePossessions()
	m.tellOwnWords()
	m.logBreaks()
}

// stepBots runs the training bots' AI (botai.go), walks them where it sends them and lets them fire; a bot something holds
// stands (botHeld). A leg's way goes over the map's walkable voxels (floor.Way); with no navigation the walk goes straight.
func (m *Match) stepBots(tick int) {
	if len(m.bots) == 0 {
		return
	}
	var f bots.Floor // a nil interface while the collision loads
	if w := m.collisionWorld(); w != nil {
		pinned, kept := m.wayView()
		m.queueWays(tick)
		f = floor{w: w, nav: m.navigation(), radius: m.botRadius(), made: m.madeWallRay, madeNear: m.madeNearBox, answersOnly: m.raysOnlyAnswer, freeze: m.freezeRays, pinned: pinned, kept: kept, limit: nav.ClearLimit,
			spare: m.spareWay, part: m.wayPart, found: m.foundWay}
	}
	for _, b := range m.bots {
		if g := m.guns[b]; g != nil && !b.Dead {
			g.startLaunched() // what was launched on it begins before this tick moves it (botGun.startLaunched)
		}
		br := m.brainOf(b)
		if br != nil {
			br.think(m, tick)
			br.steer(b)
		}
		if m.holdAttachedBot(b, tick) {
			continue
		}
		if b.Carried() {
			continue // its flight moves it
		}
		if m.botHeld(b) {
			b.Hold(tick)
			continue
		}
		b.SetWalkScale(m.botWalkScale(b))
		b.Step(tick, retailQuanta/1e6, f)
		if o := b.Outcome(); o != bots.Walking && br != nil {
			br.heard(o)
		}
	}
	m.botsFire(tick)
	// The bots a push carries move after their statescripts ran (botknock.go): a hit's push and the movement actions of the
	// status graph it begins (0xE7D n5, the stun's velocity cap at its entry) hang on the same mover frame, as the client
	// hangs both at the hit's frame + 1, where the cap
	// folds before the push's entry (mover/pushes.go). Stepped before the scripts, the push took a frame of its own and
	// the cap stopped the body the frame after (a Rising Uppercut lifted a bot 0.2 m).
	m.stepFlights(tick)
	m.sweepBots()
}

// botWayWait is a training bot that waits for its leg's way search (spareWay): the tick it first asked, and the last.
type botWayWait struct{ since, asked int }

// queueWays opens the tick's one way search of the training bots (spareWay) and keeps it for the bot whose search is under way (wayPart),
// else for the one that has waited longest; a bot that did not ask at the last tick waits no more, and its search is dropped. Several
// bots that set off at once held their tick for each search; one search toward a goal it could not reach held it 44 ms (botWayBudget).
func (m *Match) queueWays(tick int) {
	m.botWaySpent, m.botWayFirst = false, nil
	for b, w := range m.botWays {
		if w.asked < tick-1 {
			delete(m.botWays, b)
		}
	}
	for _, b := range m.bots {
		if w, ok := m.botWays[b]; ok && (m.botWayFirst == nil || w.since < m.botWays[m.botWayFirst].since) {
			m.botWayFirst = b
		}
	}
	if w := m.botWay; w != nil && w.asked < tick-1 {
		w.drop() // its bot asks no more
		m.botWay = nil
	} else if w != nil && !w.done {
		m.botWayFirst = w.bot // a search under way keeps the tick's turn until it ends (wayPart)
	}
}

// spareWay says whether a training bot's leg gets its way search at this tick (bots.Pacer): the first to ask gets it, unless another
// has waited longer; the others wait.
func (m *Match) spareWay(b *bots.Bot) bool {
	if !m.botWaySpent && (m.botWayFirst == nil || m.botWayFirst == b) {
		m.botWaySpent = true
		delete(m.botWays, b)
		return true
	}
	if m.botWays == nil {
		m.botWays = map[*bots.Bot]botWayWait{}
	}
	w, ok := m.botWays[b]
	if !ok {
		w.since = m.tick
	}
	w.asked = m.tick
	m.botWays[b] = w
	return false
}

// sweepBots takes away the summoned bots their graphs destroyed (from main): every client that has one is sent its destroy.
func (m *Match) sweepBots() {
	for _, b := range m.botsGone {
		i := slices.Index(m.bots, b)
		if i < 0 {
			continue
		}
		for _, p := range m.players {
			if _, shown := m.combat.BotShownAt(p.slot, b.Entity); shown && p.out != nil {
				destroy := world.NewEntityUpdate(b.Entity)
				destroy.Op = world.OpDestroy
				p.out.QueueEntities([]*world.EntityUpdate{destroy})
			}
		}
		m.bots = slices.Delete(m.bots, i, i+1)
		m.dropGun(b)
		m.dropBrain(b.NoticeEntity)
		m.combat.ForgetVitals(b.Entity)
		m.logf("%s %08X went: its graphs took it away", b.Name, b.Entity)
	}
	m.botsGone = nil
}

// updatePlayer is one connected player's tick: the spawn steps, the statescript sends and acks, the countdown and the board.
func (m *Match) updatePlayer(p *Player, now float64, tick int) {
	p.finishDeathKillCamExit(0)
	m.sendStaticsEarly(p)
	if p.loadedAt.IsSet() {
		m.spawnSteps(p, now)
	}
	sends := m.sends()
	if sends && p.script.DataLast() > 0 && now >= p.script.NextAck { // one ack a datagram: a second would only cover the first
		m.ownerAck(p, p.script, now)
	}
	if p.controller != nil && p.spawned && sends {
		m.controllerFrames(p)
	}
	if p.cameraScript != nil && p.spawned && sends {
		m.cameraFrames(p)
	}
	if p.bodyScript != nil && p.spawned && sends {
		m.bodyFrames(p)
	}
	if p.bodyScript != nil && p.bodyScript.Stream != nil && sends {
		p.bodyScript.Stream.Went() // the tick's datagram takes the frames flushBodyFrame joined
	}
	p.flushed = 0 // the cap is per tick, not per datagram: sending every few ticks, each tick's command still gets its frame
	m.restartController(p)
	m.restartBodyScript(p)
	if p.spawned && sends {
		m.petFrames(p)
	}
	if (m.assembling() || m.settingUp()) && p.stepsDone >= 4 && now >= p.nextCountdown {
		m.sendCountdown(p, now)
	}
	if p.stepsDone >= 4 {
		m.sendBoard(p, now)
		m.sendRows(p, now)
		m.sendFire(p, now)
		m.sendSpawnRoom(p)
		hero := m.controllerHeroOf(p)
		if p.controller == nil && (hero != p.controllerHero || m.waves != nil && controllerSig(p) != p.missionSig) {
			m.sendController(p) // v940 follows the hero (a switch that kept the screen)
		}
	}
}

// showNewcomers shows each spawned player the other players and bodies it has not seen yet.
func (m *Match) showNewcomers() {
	for _, viewer := range m.players {
		if !viewer.spawned || viewer.out == nil {
			continue
		}
		m.showPlayers(viewer)
		for _, other := range m.players {
			if other != viewer && other.shownToOthers() && !viewer.seen.has(other.body) {
				viewer.out.QueueEntities([]*world.EntityUpdate{m.remoteBodyCreate(viewer, other)})
			}
		}
		m.showWatched(viewer)
	}
}

// spawnSteps are the messages that bring a player who loaded the map into the world, one step at a time.
func (m *Match) spawnSteps(p *Player, now float64) {
	waited := now - p.loadedAt.Get()
	if p.stepsDone == 0 && waited >= sendOwnEntity {
		p.out.QueueReliable(messages.OwnEntityID, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": p.entity}, "+0x7C": false, "+0x80": 0})
		p.stepsDone = 1
	}
	if p.stepsDone == 1 && waited >= sendGame {
		p.out.QueueReliable(messages.GameStructID, m.gameStructMessage(p))
		if !p.potgCandidateSent {
			reel.ClearPOTG(p)
		}
		p.stepsDone = 2
	}
	if p.stepsDone == 2 && waited >= sendWorld {
		p.out.QueueEntities(m.spawnUpdates(p))
		p.stepsDone = 3
		p.spawned = true
		m.notices.EnteredWorld(noticePlayer{p})
		m.logf("%s spawned", p.Describe())
		if !m.controller.IsPractice() && !m.assembleEnds.IsSet() {
			if m.modePlaysFromStart() {
				m.playFromStart(now)
			} else {
				m.beginAssemble(now)
			}
			// stepMode waits for the Yeti's controller before starting the intro. A hunter could otherwise skip it alone.
			if m.modePlay.mode == nil || !m.earlier() && (!m.yetiQueue() || !m.yetiLoading()) {
				m.modeWorldSent()
			}
		}
	}
	if p.stepsDone == 3 && waited >= sendController && (p.modeFrameQueued() || waited >= sendController+modeFrameWait) {
		p.stepsDone = 4
		m.startController(p)
		m.sendController(p)
		if p.spectator() {
			m.startCameraScript(p)
			m.sendStaticCameras(p)
		}
		m.combat.Spawned(p)
	}
}

// beginAssemble starts "assemble your team" with the match's own countdown (assembleEnds). When the clients follow the
// mode's graph (modeFromGraph), its assemble message ends the phase instead (assemblyOver).
//
// setupRuleset is the game setup's +0xA8 (a u64 before the mode at +0xB0): a mission's card ruleset. Round 48, DATA: the loading
// graph 0x147 shows #14575 (else the generic 0x0C0), which STUConfigVarGetGameModeRulesetLoadingScreen sets; that config var's evaluator (registration
// , slot 4) reads a game object's +0xA8 as an STUGameRuleset and gives its
// m_gamemode.m_loadingScreen (+0x70); the story ruleset 0x8D names 0x09A...63F there, the Blackwatch loading screen. INFERRED:
// that the object is this setup. Live, a mission loads with it and shows that screen. Other matches use the selected
// premade ruleset. The mode entity's component 114 field 2 carries the same value (gameModeCreate).
func (m *Match) setupRuleset() uint64 {
	if m.waves != nil && m.waves.mission.Ruleset != 0 {
		return m.waves.mission.Ruleset
	}
	return m.ruleset
}

func (m *Match) beginAssemble(now float64) {
	seconds := m.deps.Settings.AssembleSeconds
	if seconds == 0 {
		seconds = assembleSeconds
	}
	m.assembleEnds.Set(now + seconds)
	m.holdGates()
	m.logf("assemble your team, %.0f s", seconds)
}

// modePlaysFromStart: the mode graph already holds the playing message (guidname.MessagePlaying, 0x694) when the first player enters
// the world, so the mode has no assemble phase to count down: the Tutorial's 0x13A3 holds 0x694 in its root state n0
// (STUStatescriptStateSendGameMessage) from its first frame, with 0x6FD (n1); its controller 0x13A4 waits on 0x694 (n24) then 0x713 (n25) for
// its stat (n26/n27), and has no hero select state. The PvP graphs raise 0x694 only in their playing stage, after the
// assemble message 0x692.
func (m *Match) modePlaysFromStart() bool {
	return m.modePlay.mode != nil && m.modePlay.mode.Raised(guidname.MessagePlaying)
}

// playFromStart begins a match whose mode graph plays from its start: no "assemble your team" countdown (none is sent), the
// match is playing at once and the gates hold the playing message.
func (m *Match) playFromStart(now float64) {
	m.assembleEnds.Set(now)
	m.assembled = true
	m.phase = combat.PhasePlaying
	m.holdGates()
	m.logf("the mode graph plays from its start (it holds the playing message): no assemble countdown")
}

// MapLoaded implements server.Match: the client reports its map loaded.
func (m *Match) MapLoaded(sp server.Player, now float64) {
	p := m.playerOf(sp)
	if p != nil && !p.loadedAt.IsSet() {
		p.loadedAt.Set(now)
		m.logf("%s loaded the map", p.name)
		m.record(map[string]any{"t": "loaded", "p": p.name, "k": m.tick})
	}
}

// Steering the client's command clock with the ch3 time dilation. Retail kept the client's newest command one frame past
// the packet frame: in OW2 traffic a newest command 1 frame ahead came with no dilation, 0 ahead with Faster and 2 ahead
// with Slower. That frame was retail's command buffer: its server ran a command at its tick. This one steps a command when it
// comes (TakeCommands) while the lead is 0, the default. A frame of lead costs the client's view delay 16 ms: its frames ahead are its
// frame less the newest packet frame, and the command's Extra is (ahead + interp) ms
// (MEASURED 2026-11-14, kit scenarios: Extra 52.2 ms at lead 1, 35.9 at lead 0, the interp at its 20 ms floor; hits and visible
// desync rows alike; Hanzo's TrackMovement edge rows, cframe = frame - 1, 13 a run at lead 1, 21 at lead 0, 31 at lead -1, which
// the client's steering cannot hold: its frames ahead stop at 0). OW174_COMMAND_LEAD 1 puts retail's frame back, and its buffer with
// it: each datagram then waits for its newest command's tick (CommandLead, server.CommandHolder).
const (
	coarseDrift = 3  // frames off the lead from which the clock moves at the coarse step
	steerReach  = 64 // frames off the lead past which the newest command is too old to steer by
)

// TimeDilation implements server.Match: the time dilation of a packet frame for the player's client, none until we have
// its commands. It steers by the newest command the client sent, taken or not; a client whose newest commands wait past
// its pace (commands.Pace) is slowed however far ahead it is, until they are taken.
func (m *Match) TimeDilation(sp server.Player, tick int) world.Dilation {
	p := m.playerOf(sp)
	if p == nil || p.queue.Received() == 0 {
		return 0
	}
	newest := max(p.queue.Received(), p.waiting)
	drift := int32(newest-uint32(tick)) - int32(m.CommandLead()) // frames wrap with the uint32
	if newest != p.queue.LastFrame() {
		drift = min(drift, steerReach)
	}
	return dilation(drift)
}

// CommandLead implements server.CommandHolder: the frames the clients' newest commands are kept past the packet frame
// (bodyscript.EnvCommandLead); at 1 or more a command runs at its frame's tick.
func (m *Match) CommandLead() int {
	return bodyscript.CommandLeadFrames(m.deps.Settings.Body.Get(bodyscript.EnvCommandLead, ""))
}

// CommandsWait implements server.CommandHolder: the newest command frame of the player that waits for its tick, 0 for none.
func (m *Match) CommandsWait(sp server.Player, frame uint32) {
	if p := m.playerOf(sp); p != nil {
		p.waiting = frame
	}
}

// dilation steers a clock whose newest command is drift frames past where it should be.
func dilation(drift int32) world.Dilation {
	var d world.Dilation
	switch {
	case drift == 0 || drift > steerReach || drift < -steerReach:
		return 0
	case drift > 0:
		d = world.Slower
	default:
		d = world.Faster
	}
	if drift >= coarseDrift || drift <= -coarseDrift {
		d |= world.Coarse
	}
	return d
}

// CommandAck implements server.Match: the newest command frame we have; while the owner gets records of its body, it
// stays near them (package correction).
func (m *Match) CommandAck(sp server.Player, tick int) uint32 {
	p := m.playerOf(sp)
	if p == nil {
		return uint32(tick)
	}
	return uint32(m.deps.Settings.Corrector.CommandAck(correctionPlayer{p}, tick))
}

// ownerAck is a delta owner frame that only moves CmFD on, so the client replays fewer of its own commands. Only once
// the frames with data have arrived: a newer chunk whose range covers a queued one makes the client drop that one.
func (m *Match) ownerAck(p *Player, stream *statescript.Stream, now float64) {
	stream.NextAck = now + ownerAckEvery
	if stream.DataInFlight() || int(p.queue.LastFrame()) <= stream.CMFD() {
		return
	}
	cmfd := stream.NextCMFD(m.newestFrame(p))
	p.out.QueueEntities([]*world.EntityUpdate{stream.AckDelta(statescript.OwnerAck(cmfd))})
}

// gameStruct is the 1064-byte game struct of 20300 and 20301: the mode, the players and their teams. A team's +0x60 is
// its number and +0x61 its size, from which the hero select screen's team list takes its empty slots (
// size minus the players it lists). Players who left are not in it: a player who joins later takes their place. Hero
// bots are not either: every client gets them as players who joined after it (showPlayers), so no team outgrows its size.
func (m *Match) gameStruct(viewer *Player) jamcodec.Message {
	var playing []*Player
	for _, p := range m.players {
		if !p.gone && p.bot == nil {
			playing = append(playing, p)
		}
	}
	sizes := m.maps.TeamSizes
	var teams []any
	if m.maps.FreeForAll { // the mode's one team, "FFA", holds everyone
		slots := make([]any, len(playing))
		for i, p := range playing {
			slots[i] = jamcodec.Message{"+0x0": p.entity}
		}
		entry := jamcodec.Message{"+0x18": slots, "+0x60": freeForAllTeam, "+0x61": sizes[0]}
		m.putCustomRoster(entry, 0) // the room's one team (rosterAllows)
		teams = append(teams, entry)
	} else {
		for team := 0; team < 2; team++ {
			slots := []any{}
			for _, p := range playing {
				if p.team == team {
					slots = append(slots, jamcodec.Message{"+0x0": p.entity})
				}
			}
			entry := jamcodec.Message{"+0x18": slots, "+0x60": team, "+0x61": sizes[team]}
			if team == 0 && m.waves != nil && !m.waves.mission.AllHeroes {
				// the story's heroes (heroAllowed's) as the team's roster, which the hero select greys the others by (docs/CUSTOM-GAMES.md: +0x48 hero indexes, +0x62 set)
				allowed := m.missionRoster(team)
				roster := make([]any, len(allowed))
				for i, hero := range allowed {
					roster[i] = uint16(hero)
				}
				entry["+0x48"], entry["+0x62"] = roster, true
			} else {
				m.putCustomRoster(entry, team)
			}
			teams = append(teams, entry)
		}
	}
	// The GameSetup (game struct +0x000 / +0x000, schema C77F6403): its +0x00 is the Workshop rule tree and +0x110 its compact
	// text (workshop.Tree.Setup). Without a rule set both stay empty: +0x00 is the rule tree (rules of 0x78 bytes, +0x50 the
	// rule's name), and the client's reader parses the +0x110 text, blank = an empty tree. The player
	// names the Python server put there as rule names were no stock field (docs/WORKSHOP.md 3f).
	// The client keeps this struct as its runtime team table (copies 20300 +0x80 into the game client's +0x290; its
	// vt+0xD8, hands it out; reads it): +0xA8 the ruleset, +0xB0 the mode, +0xC0 the teams (: a
	// team's +0x61 is the most players STUConfigVarGetGameModeTeamSize gives it). When a record of the game client names another ruleset than
	// +0xA8 (record +0x140), rebuilds the teams from that ruleset's data, so +0xA8 is the card's premade
	// ruleset the match plays (the custom room's mode entry carries its own at the same place, 53001 +0x78 +0x0 +0x0).
	setup := jamcodec.Message{
		"+0xA8": m.setupRuleset(),
		"+0xB0": m.maps.ModeGUID,
		"+0xC0": teams,
		"+0xD8": m.masterVars(viewer),
	}
	for k, v := range m.setup {
		setup[k] = v
	}
	return jamcodec.Message{
		"+0x0": jamcodec.Message{
			"+0x0":   setup,
			"+0x274": 16,
		},
	}
}

// putCustomRoster puts the custom game's hero roster of the room's team entry on a team of the game setup, as the room's game
// setup holds it (gamehost.TeamSettings.Roster; lost in the merge a784ace50 with masterVars): the client's hero select greys
// out by it, and the server refuses by the same (rosterAllows).
func (m *Match) putCustomRoster(entry jamcodec.Message, team int) {
	if !m.custom.On || team >= len(m.custom.HeroSettings) {
		return
	}
	s := m.custom.HeroSettings[team]
	if len(s.Roster) == 0 && !s.RosterEnabled {
		return
	}
	indexes := make([]any, len(s.Roster))
	for i, hero := range s.Roster {
		indexes[i] = uint16(hero)
	}
	entry["+0x48"], entry["+0x62"] = indexes, s.RosterEnabled
}

// instanceKind is the instance byte of 20300 +0x78. The mode's graphs read it too, so the server's end sequence matches.
func (m *Match) instanceKind() int {
	if m.Ranked() {
		return ranked
	}
	return unranked
}

// InstanceMessage implements server.Match: 20300, load this map with this mode. +0x500 must equal the client's command
// frame length, else error 262445; +0x519 must match a byte that is 0 (error 262455). +0x78 is the
// instance type: ranked on a competitive card, so the team list shows the players' ranks.
func (m *Match) InstanceMessage(sp server.Player) jamcodec.Message {
	viewer := sp.(*Player)
	msg := jamcodec.Message{
		"+0x78":  m.instanceKind(),
		"+0x80":  m.gameStruct(viewer),
		"+0x4A8": m.maps.MapGUID,
		"+0x500": viewer.quanta,
		"+0x508": jamcodec.Message{"+0x0": 1, "+0x8": 1},
	}
	return m.fitted(viewer, messages.InstanceID, msg, "+0x80")
}

// gameStructMessage is 20301, the game struct alone.
func (m *Match) gameStructMessage(viewer *Player) jamcodec.Message {
	return m.fitted(viewer, messages.GameStructID, jamcodec.Message{"+0x78": m.gameStruct(viewer)}, "+0x78")
}

// fitted is msg with the game struct at key built again without the Workshop rule tree when the tree makes msg fit no datagram.
// A large script's tree and text do not fit (live 2026-11-08: FCMNT, 142 rules, made 20300 and 20301 43 KB, which were
// dropped and left the client on ENTERING GAME). The server runs the script either way; the client's copy is for its editor and
// Inspector. shortcut: no split reliable messages; send the tree in parts if the client's copy turns out to matter.
func (m *Match) fitted(viewer *Player, msgID uint32, msg jamcodec.Message, key string) jamcodec.Message {
	if len(m.setup) == 0 || m.deps.Messages == nil || server.ReliableFits(m.deps.Messages, msgID, msg) {
		return msg
	}
	m.logf("workshop: %d with the rule tree fits no datagram: sent without it", msgID)
	saved := m.setup
	m.setup = nil
	if ids := jamcodec.ListAt(jamcodec.MessageAt(saved, "+0x0"), "+0x48"); len(ids) > 0 {
		m.setup = jamcodec.Message{"+0x0": jamcodec.Message{"+0x48": ids}} // the client draws no extension's effect without them (workshop.Tree)
	}
	msg[key] = m.gameStruct(viewer)
	m.setup = saved
	return msg
}

// combatCollision is the map's collision as combat takes it: a nil interface while it loads.
func (m *Match) combatCollision() combat.Collision {
	if w := m.raysWorld(); w != nil {
		return w
	}
	return nil
}
