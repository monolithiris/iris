// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/vec"
)

// The table's words as the 1.74 PC dump holds them (its startup filled the table): + 4*index (
// ). They span the generator's first, second, third and last gen_rand_all.
// Catches: a table that is not the 1.74 PC client's own words (the words are the dump's, not this code's).
func TestTheRingTableIsTheClients(t *testing.T) {
	dump := map[int]uint32{
		0: 0x9CD08D8B, 1: 0xBA4625BC, 2: 0x137F3AC7, 63: 0xD8A8E045, 623: 0x56A0FAA4, 624: 0xE9BA5B42, 1247: 0xCCE4C1FC,
		1248: 0x6588C6B3, 3216: 0xE0EDC89D, 4095: 0xBFB49F23, 8191: 0x3B680224, 9612: 0xA1A8A9AA, 12287: 0x0E09165F,
		16383: 0x0B417FAC,
	}
	table := clientRandoms()
	for i, want := range dump {
		if table[i] != want {
			t.Errorf("word %d is %#08x, the dump has %#08x", i, table[i], want)
		}
	}
}

// The aim's quantization: straight ahead is the middle of both ranges; a quarter turn is 0x4000 either
// side; straight up and straight back (pi/2 and pi scale to 0x8000, past 0xFFFF with the 0x8000 offset) saturate to
// 0xFFFF, straight down to 0. The middle comes back as straight ahead exactly.
func TestTheRingAimIsQuantizedAsTheClientDoes(t *testing.T) {
	for _, c := range []struct {
		aim        vec32
		yaw, pitch uint16
	}{
		{vec32{0, 0, 1}, 0x8000, 0x8000},
		{vec32{1, 0, 0}, 0xC000, 0x8000},
		{vec32{-1, 0, 0}, 0x4000, 0x8000},
		{vec32{0, 1, 0}, 0x8000, 0xFFFF},
		{vec32{0, -1, 0}, 0x8000, 0},
		{vec32{0, 0, -1}, 0xFFFF, 0x8000},
	} {
		if yaw, pitch := quantizeAim(c.aim); yaw != c.yaw || pitch != c.pitch {
			t.Errorf("aim %v quantizes to %#04x %#04x, want %#04x %#04x", c.aim, yaw, pitch, c.yaw, c.pitch)
		}
	}
	if got := aimOf(0x8000, 0x8000); got != (vec32{0, 0, 1}) {
		t.Errorf("the middle of the ranges is %v", got)
	}
}

// The factory's conversions: a start in degrees becomes radians, a negative one wrapped into a turn (
// ); a count is a float rounded half away from zero, a bool 1 or 0, an array its first element.
func TestTheRingFactorysConversions(t *testing.T) {
	quarter := float32(90 * ringDegree)
	for _, c := range []struct {
		degrees, want float32
	}{
		{90, quarter},
		{0, 0},
		{-90, float32(-quarter + ringTwoPi)}, // no whole turn to take off, one turn added
		{-450, float32(float32(float32(-450*ringDegree)+ringTwoPi) + ringTwoPi)}, // one whole turn taken off, one added
	} {
		if got := ringStart(c.degrees); got != c.want {
			t.Errorf("a start of %v degrees is %v radians, want %v", c.degrees, got, c.want)
		}
	}
	if got := ringStart(-450); math.Abs(float64(got)-3*math.Pi/2) > 1e-5 {
		t.Errorf("a start of -450 degrees is %v radians, not three quarters of a turn", got)
	}
	for _, c := range []struct {
		v    expr.Value
		want int32
	}{
		{8, 8}, {2.5, 3}, {-2.5, -3}, {2.49, 2}, {true, 1}, {false, 0},
		{expr.Array{16.0}, 16}, {expr.Array{}, 0}, {"x", 0}, {nil, 0},
	} {
		if got := valueInt(c.v); got != c.want {
			t.Errorf("%v as a count is %d, want %d", c.v, got, c.want)
		}
	}
}

// enforcerRings are the rings of the Enforcer's volley (graph 13EB node 24): one projectile on the aim, 8 at radius 0.5
// and 16 at radius 1.
func enforcerRings() []ringSpec { return []ringSpec{{0, 1}, {0.5, 8}, {1, 16}} }

// ringAngle is the angle in degrees between two directions, atan2(|a x d|, a.d) so that it holds near 0.
func ringAngle(a, d Vec) float64 {
	return math.Atan2(vec.Length(vec.Cross(a, d)), vec.Dot(a, d)) * 180 / math.Pi
}

// ringAzimuth is d's turn about a in degrees, right-handed, from a crossed with the world's up.
func ringAzimuth(a, d Vec) float64 {
	across := vec.Normalize(vec.Cross(a, Vec{0, 1, 0}))
	other := vec.Cross(a, across)
	return math.Atan2(vec.Dot(d, other), vec.Dot(d, across)) * 180 / math.Pi
}

// ringTurn is b-a in degrees, folded into (-180, 180].
func ringTurn(a, b float64) float64 {
	d := math.Mod(b-a, 360)
	if d > 180 {
		d -= 360
	} else if d <= -180 {
		d += 360
	}
	return d
}

func vec64(v vec32) Vec { return Vec{float64(v[0]), float64(v[1]), float64(v[2])} }

// With no jitter and a fixed start, the Enforcer's rings lie where the ring math puts them: (S-J) times the radius from
// the quantized aim (S 2: 0, 1 and 2 degrees), 8 and 16 to a ring 45 and 22.5 degrees apart (turning right-handed about
// the aim), all turned by the start. With start 0 a ring's first projectile is straight up from the aim in the view.
// Catches: a ring turned the wrong way, a ring's first projectile not straight up in the view, or a radius that is not scaled by S-J.
func TestTheRingsLieWhereTheRingMathPutsThem(t *testing.T) {
	p := &ringPattern{rings: enforcerRings(), spread: 2, start: 0, aspect: 1}
	turned := *p
	turned.start = ringStart(30)
	for _, aim := range []Vec{{0, 0, 1}, vec.Normalize(Vec{0.3, -0.5, 0.8}), vec.Normalize(Vec{-0.6, 0.2, -0.75})} {
		a := vec64(ringAim(aim))
		dirs := p.directions(aim, 0x5A5A, 9, 25)
		shifted := turned.directions(aim, 0x5A5A, 9, 25)
		for i, d := range dirs {
			want := 0.0
			switch {
			case i >= 9:
				want = 2
			case i >= 1:
				want = 1
			}
			if got := ringAngle(a, d); math.Abs(got-want) > 1e-4 {
				t.Errorf("aim %v: projectile %d is %.7f degrees from the aim, want %v", aim, i, got, want)
			}
		}
		for _, ring := range []struct {
			first, count int
			step         float64
		}{{1, 8, 45}, {9, 16, 22.5}} {
			for k := range ring.count {
				i, next := ring.first+k, ring.first+(k+1)%ring.count
				if got := ringTurn(ringAzimuth(a, dirs[i]), ringAzimuth(a, dirs[next])); math.Abs(got-ring.step) > 1e-3 {
					t.Errorf("aim %v: projectiles %d to %d turn %.5f degrees, want %v", aim, i, next, got, ring.step)
				}
				if got := ringTurn(ringAzimuth(a, dirs[i]), ringAzimuth(a, shifted[i])); math.Abs(got-30) > 1e-3 {
					t.Errorf("aim %v: a start of 30 degrees turns projectile %d by %.5f", aim, i, got)
				}
			}
		}
		// a x (a x up) points down the view: straight up is -90 degrees from a x up
		for _, i := range []int{1, 9} {
			if got := ringAzimuth(a, dirs[i]); math.Abs(got+90) > 1e-3 {
				t.Errorf("aim %v: projectile %d, a ring's first, is at %.5f degrees, want -90 (straight up)", aim, i, got)
			}
		}
	}
	// Along +z: the first of the 8 is 1 degree up, the third (a quarter turn on) 1 degree toward -x.
	dirs := p.directions(Vec{0, 0, 1}, 1, 1, 25)
	s, c := math.Sin(math.Pi/180), math.Cos(math.Pi/180)
	for i, want := range map[int]Vec{0: {0, 0, 1}, 1: {0, s, c}, 3: {-s, 0, c}} {
		if d := vec.Sub(dirs[i], want); vec.Length(d) > 1e-6 {
			t.Errorf("along +z projectile %d is %v, want %v", i, dirs[i], want)
		}
	}
}

// A shot's directions are the same for the same seed, shot and index: again, and with fewer projectiles asked for.
// Another seed or shot gives others.
func TestARingVolleyIsTheSameForTheSameSeedShotAndIndex(t *testing.T) {
	p := &ringPattern{rings: enforcerRings(), spread: 4, jitter: 2, start: -1, aspect: 1}
	aim := vec.Normalize(Vec{0.2, 0.1, 0.97})
	first := p.directions(aim, 0x1234, 77, 25)
	again := p.directions(aim, 0x1234, 77, 25)
	fewer := p.directions(aim, 0x1234, 77, 10)
	for i := range first {
		if first[i] != again[i] || (i < len(fewer) && first[i] != fewer[i]) {
			t.Fatalf("projectile %d: %v, then %v, then %v", i, first[i], again[i], fewer[min(i, len(fewer)-1)])
		}
	}
	for _, other := range [][]Vec{p.directions(aim, 0x1235, 77, 25), p.directions(aim, 0x1234, 78, 25)} {
		same := 0
		for i := range first {
			if other[i] == first[i] {
				same++
			}
		}
		if same == len(first) {
			t.Error("another seed or shot gave the same directions")
		}
	}
	if got := p.directions(aim, 1, 1, 0); got != nil {
		t.Errorf("no projectiles gave %v", got)
	}
}

// Every direction is a unit vector. With no jitter none is further from the quantized aim than S (the outer ring's
// radius is 1). With jitter the second turn, j2 about an axis across the first tilt, can take one past S: polar+j1 is
// at most (S-J)+J = S and j2 at most J, so the bound is acos(cos S cos J), 4.47 degrees for S 4 and J 2.
func TestEveryRingDirectionIsAUnitVectorWithinItsBound(t *testing.T) {
	jittered := math.Acos(math.Cos(4*math.Pi/180)*math.Cos(2*math.Pi/180)) * 180 / math.Pi
	aims := []Vec{{0, 0, 1}, {1, 0, 0}, vec.Normalize(Vec{0.3, -0.5, 0.8}), vec.Normalize(Vec{-0.1, 0.99, 0.05}), {0, -1, 0}}
	for _, c := range []struct {
		name  string
		p     ringPattern
		bound float64
	}{
		{"S 4, no jitter", ringPattern{rings: enforcerRings(), spread: 4, start: -1, aspect: 1}, 4},
		{"S 4, J 2", ringPattern{rings: enforcerRings(), spread: 4, jitter: 2, start: -1, aspect: 1}, jittered},
	} {
		worst := 0.0
		for _, aim := range aims {
			a := vec64(ringAim(aim))
			for seed := uint16(0); seed < 400; seed += 7 {
				for shot := uint32(0); shot < 5; shot++ {
					for i, d := range c.p.directions(aim, seed, shot, 25) {
						if l := vec.Length(d); math.Abs(l-1) > 1e-6 {
							t.Fatalf("%s: aim %v seed %d shot %d projectile %d has length %v", c.name, aim, seed, shot, i, l)
						}
						angle := ringAngle(a, d)
						if angle > c.bound+1e-4 {
							t.Fatalf("%s: aim %v seed %d shot %d projectile %d is %.5f degrees from the aim, past %.5f",
								c.name, aim, seed, shot, i, angle, c.bound)
						}
						worst = max(worst, angle)
					}
				}
			}
		}
		t.Logf("%s: the furthest direction is %.4f degrees from the aim", c.name, worst)
	}
}

// Only a ring pattern's data makes one.
func TestANonRingMuzzleMakesNoRingPattern(t *testing.T) {
	for _, muzzle := range []data.Object{nil, {"$": stuname.STUStatescriptWeaponVolleyLaunchUniformSpread}} {
		if _, ok := newRingPattern(nil, scripttest.Names().Spread(), muzzle); ok {
			t.Errorf("%v made a ring pattern", muzzle)
		}
	}
}

// The Enforcer's volley (graph 13EB node 24 in the data folder's graphs) makes the rings (0, 1), (0.5, 8) and (1, 16),
// J 2, a random start (m_overrideRotationInDegrees is absent), aspect 1 and no y offset. Its S is the volley's instance variable 230
// (an STUConfigVarDynamic); the test sets that to 4 itself.
// Catches: a pattern built from other fields than the installed volley's (the rings 0/1, 0.5/8, 1/16 and J 2 are the install's data).
func TestTheEnforcersRingPatternFromItsGraph(t *testing.T) {
	g := scripttest.Graphs(t).Graph(0x13EB)
	if g == nil {
		t.Fatal("no graph 13EB")
	}
	node := g.Node(24)
	muzzle, _ := node.Field(stuname.M_projectileLaunch).(data.Object)
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	values := []runtime.VarValue{{Scope: expr.InstanceScope, ID: 230, Value: 4.0}}
	inst, err := c.Create(g, runtime.NoID, nil, -1, values, false)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := newRingPattern(inst.NodeState(node), scripttest.Names().Spread(), muzzle)
	if !ok {
		t.Fatalf("node 24's "+stuname.M_projectileLaunch+" (%v) made no ring pattern", muzzle["$"])
	}
	want := enforcerRings()
	if len(p.rings) != len(want) {
		t.Fatalf("rings %v", p.rings)
	}
	for i := range want {
		if p.rings[i] != want[i] {
			t.Errorf("ring %d is %v, want %v", i, p.rings[i], want[i])
		}
	}
	if got := [5]float32{p.spread, p.jitter, p.start, p.aspect, p.yOffset}; got != [5]float32{4, 2, -1, 1, 0} {
		t.Errorf("S, J, start, aspect and y offset are %v, want [4 2 -1 1 0]", got)
	}
}

// The volley's seed for the Enforcer's volley state (graph 13EB node 24, m_states index 14): 23 times
// the instance id, 7 times the state index and the activation counter's low 6 bits, kept to 16 bits; the weapon
// component's m_fixedRNGIndex is 0.
func TestTheVolleySeedIsTheClients(t *testing.T) {
	g := scripttest.Graphs(t).Graph(0x13EB)
	if g == nil {
		t.Fatal("no graph 13EB")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(g.Node(24))
	if state.Index != 14 {
		t.Fatalf("node 24 is state %d, want m_states index 14", state.Index)
	}
	for _, tc := range []struct {
		id, counter int
		want        uint16
	}{
		{1, 1, 23 + 7*14 + 1},
		{5, 64, 23*5 + 7*14},
		{5, 129, 23*5 + 7*14 + 1},
		{3000, 1, (23*3000 + 7*14 + 1) & 0xFFFF},
	} {
		inst.ID, state.Counter = tc.id, tc.counter
		if got := shotSeed(state); got != tc.want {
			t.Errorf("instance %d, counter %d: seed %#04x, want %#04x", tc.id, tc.counter, got, tc.want)
		}
	}
}

// A server shooter's Enforcer volley flies the ring pattern of node 24's muzzle, seeded by shotSeed, about the aim its shot
// record carries (the record's 16-bit yaw and pitch, rebuilt); anyone else's gets none from serverRays and stays on shotRays.
// Catches: a server shooter's ring volley laid by the approximation, or a player's laid by the server's pattern.
func TestTheEnforcersVolleyRaysAreItsRings(t *testing.T) {
	g := scripttest.Graphs(t).Graph(0x13EB)
	if g == nil {
		t.Fatal("no graph 13EB")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	values := []runtime.VarValue{{Scope: expr.InstanceScope, ID: 230, Value: 4.0}}
	inst, err := c.Create(g, runtime.NoID, nil, -1, values, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(g.Node(24))
	state.Counter = 3
	names := scripttest.Names()
	muzzle, _ := state.Node.Field(stuname.M_projectileLaunch).(data.Object)
	pattern, ok := newRingPattern(state, names.Spread(), muzzle)
	if !ok {
		t.Fatal("node 24 made no ring pattern")
	}
	direction := vec.Normalize(Vec{0.3, -0.1, 0.9})
	yaw, pitch := projectiles.Direction16(direction)
	aim := aimOf(uint16(yaw), uint16(pitch))
	want := pattern.directions(Vec{float64(aim[0]), float64(aim[1]), float64(aim[2])}, shotSeed(state), 0, 25)
	combat := &Combat{cfg: Config{Names: names}}
	got, ringed := combat.serverRays(serverShooter{}, state, direction, 25, 0)
	if !ringed || len(got) != len(want) {
		t.Fatalf("%d rays (ringed %v), want %d", len(got), ringed, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("projectile %d is %v, want %v", i, got[i], want[i])
		}
	}
	if _, ringed := combat.serverRays(playerShooter{}, state, direction, 25, 0); ringed {
		t.Error("a player's volley was laid in the server's ring pattern")
	}
}

// serverShooter and playerShooter are the shooters serverRays tells apart.
type serverShooter struct{ Combatant }

func (serverShooter) ServerShooter() bool { return true }

type playerShooter struct{ Combatant }
