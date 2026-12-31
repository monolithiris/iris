// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/vec"
)

// angleBetween is the angle between two directions in degrees.
func angleBetween(a, b Vec) float64 {
	cos := vec.Dot(a, b) / (vec.Length(a) * vec.Length(b))
	return math.Acos(math.Max(-1, math.Min(1, cos))) * 180 / math.Pi
}

// Catches: a random spread's cone not growing from its minimum to its maximum over its shots, or a draw off
// the aim past the cone.
func TestARandomSpreadTurnsEachRayWithinItsCone(t *testing.T) {
	t.Parallel()
	s := randomSpread{shots: 3, min: 0, max: 3.5, aspect: 1}
	for fired, want := range map[int]float64{0: 0, 1: 3.5 / 3, 3: 3.5, 9: 3.5} {
		if cone := float64(s.cone(fired, 0)) * 180 / math.Pi; math.Abs(cone-want) > 1e-4 {
			t.Errorf("after %d shots the cone is %v degrees, want %v", fired, cone, want)
		}
	}
	aim := Vec{0.6, 0, 0.8}
	cone := s.cone(5, 0)
	for seed := range uint16(20) {
		if off := angleBetween(s.direction(aim, cone, seed, 5, 1), aim); off > 3.5+1e-3 {
			t.Fatalf("seed %d is %v degrees off the aim", seed, off)
		}
	}
}

// The index a spread model draws a projectile's turns at is the low 14 bits of the table's word at 131*seed + 23*shot
// + 3*place. The five vectors are reference test vectors for (seed, shot, place).
// The seed is the 16-bit sum of the counter's low 6 bits, 7 times the state's index, 23 times
// the instance's id and m_fixedRNGIndex.
// Catches: an index or seed formula that differs from the client's, or a sum that keeps more than 16 bits.
func TestTheIndexAndSeedAreTheClients(t *testing.T) {
	t.Parallel()
	for _, v := range []struct {
		seed        uint16
		shot, place int
		index       uint32
	}{
		{0, 0, 0, 0x0D8B},
		{5, 2, 1, 0x28C7},
		{1234, 3, 0, 0x2433},
		{65535, 100, 9, 0x0EAC},
		{517, 11, 5, 0x2AB0},
	} {
		if got := clientRandomIndex(v.seed, v.shot, v.place); got != v.index {
			t.Errorf("index of seed %d, shot %d, place %d is %#04x, the client's %#04x", v.seed, v.shot, v.place, got, v.index)
		}
	}
	for _, v := range []struct {
		counter, index, instance int
		fixed                    uint16
		want                     uint16
	}{
		{1, 14, 1, 0, 1 + 7*14 + 23},
		{64, 14, 5, 0, 7*14 + 23*5},
		{129, 14, 5, 0, 1 + 7*14 + 23*5},
		{1, 14, 3000, 0, (1 + 7*14 + 23*3000) & 0xFFFF},
		{63, 2, 7, 0xFFF0, (63 + 7*2 + 23*7 + 0xFFF0) & 0xFFFF},
	} {
		if got := volleySeed(v.counter, v.index, v.instance, v.fixed); got != v.want {
			t.Errorf("seed of counter %d, index %d, instance %d, m_fixedRNGIndex %#x is %#04x, want %#04x", v.counter, v.index,
				v.instance, v.fixed, got, v.want)
		}
	}
}

// contextRuns are reference vectors for the spawn context of a random spread model (vertical offset, aspect, seed, aim,
// cone, shot, place): the direction the context hands the spawner, by its float32 bits.
var contextRuns = []struct {
	seed           uint16
	aim            Vec
	cone           float32
	shot, place    int
	aspect, offset float32
	want           [3]uint32
}{
	{1234, Vec{0.3, 0.1, 0.9486833}, 0.0349066, 3, 0, 1, 0, [3]uint32{0x3e9c2805, 0x3dbb7f2a, 0x3f72ac74}},
	{517, Vec{-0.5, 0.2, 0.84}, 0.0872665, 11, 5, 0.1, 0, [3]uint32{0xbf01c73d, 0x3e310859, 0x3f582eaf}},
	{517, Vec{-0.5, 0.2, 0.84}, 0.0872665, 11, 5, 3, 0.1, [3]uint32{0xbf0568e8, 0x3e917131, 0x3f4e085e}},
	{99, Vec{0.001, 0.99999, 0.002}, 0.05, 2, 1, 1, 0, [3]uint32{0x3ce40742, 0x3f7fe2ef, 0x3c2d54eb}},
	{40000, Vec{0.7071, -0.3, -0.64}, 0.1, 7, 2, 1, -0.05, [3]uint32{0x3f2659c1, 0xbec53614, 0xbf27c044}},
	{0, Vec{0, 0, 1}, 0.05235988, 0, 0, 1, 0, [3]uint32{0x3bde72c5, 0xbc2bb5dd, 0x3f7ffae4}},
}

// The random model lays each projectile about the aim the context quantized to 16-bit yaw and pitch (:
// then), not about the command's aim: within 1e-6 of the client's direction for the runs with no vertical offset (the
// quantization moves an aim by up to 5e-5 rad).
// Catches: a random spread drawn about the unquantized aim.
func TestARandomSpreadIsLaidAboutTheQuantizedAim(t *testing.T) {
	t.Parallel()
	for _, r := range contextRuns {
		if r.offset != 0 {
			continue
		}
		s := randomSpread{aspect: r.aspect}
		got := s.direction(r.aim, r.cone, r.seed, r.shot, r.place)
		for k := range got {
			if want := float64(math.Float32frombits(r.want[k])); math.Abs(got[k]-want) > 1e-6 {
				t.Errorf("seed %d, aim %v: %v, the client's lane %d is %v", r.seed, r.aim, got, k, want)
				break
			}
		}
	}
}

// samplerRuns are reference vectors for the random spread sampler (quantized aim inputs): the output direction by
// its float32 values.
var samplerRuns = []struct {
	seed        uint16
	aim         vec32
	cone        float32
	shot, place uint32
	aspect      float32
	want        vec32
}{
	{0, vec32{0, 0, 1}, 0.05235988, 0, 0, 1, vec32{0.006788583938032389, -0.010480371303856373, 0.9999220371246338}},
	{1234, vec32{0.6, 0, 0.8}, 0.0349066, 3, 0, 1, vec32{0.6039263010025024, -0.00850727129727602, 0.7969948053359985}},
	{40000, vec32{0, 0.6, 0.8}, 0.1, 7, 2, 1, vec32{0.05066860467195511, 0.5626614093780518, 0.8251332640647888}},
	{517, vec32{-0.48, 0.6, -0.64}, 0.0872665, 11, 5, 1, vec32{-0.4597897529602051, 0.5773063898086548, -0.6747671365737915}},
	{517, vec32{-0.48, 0.6, -0.64}, 0.0872665, 11, 5, 0.1, vec32{-0.48677778244018555, 0.5777088403701782, -0.6552098393440247}},
	{517, vec32{-0.48, 0.6, -0.64}, 0.0872665, 11, 5, 3, vec32{-0.4533328413963318, 0.5922109484672546, -0.6661648154258728}},
	{99, vec32{0, 1, 0}, 0.05, 2, 1, 1, vec32{-0.020165646448731422, 0.9995575547218323, -0.021862955763936043}},
}

// The random model's directions are the client's to the bit: its sampler for the seven runs with the context's byte 0,
// and its spawn context (quantized aim, sampler, vertical offset, normalization) for the six context runs.
// Catches: the spread laid in float64, by Go's math, or with a step left unrounded; the vertical offset or the normalization
// left out.
func TestARandomSpreadIsTheClientsToTheBit(t *testing.T) {
	t.Parallel()
	for _, r := range samplerRuns {
		got := randomSpread{aspect: r.aspect}.sample(r.aim, r.cone, r.seed, r.shot, r.place)
		if got != r.want {
			t.Errorf("sampler, seed %d, aim %v, aspect %v: %v, the client's %v", r.seed, r.aim, r.aspect, got, r.want)
		}
	}
	for _, r := range contextRuns {
		got := randomSpread{aspect: r.aspect, offset: r.offset}.direction(r.aim, r.cone, r.seed, r.shot, r.place)
		for k := range got {
			if bits := math.Float32bits(float32(got[k])); bits != r.want[k] {
				t.Errorf("context, seed %d, aim %v: lane %d is %#08x, the client's %#08x", r.seed, r.aim, k, bits, r.want[k])
			}
		}
	}
}

// A draw from the table matches the expected float32 bit results for each (index, lo, hi) input.
// Catches: a draw in another order of steps, or with a step left unrounded.
func TestADrawIsTheClients(t *testing.T) {
	t.Parallel()
	for _, r := range []struct {
		index  uint32
		lo, hi float32
		want   uint32
	}{
		{3467, 0, 6.2831855, 0x406dd929},
		{3468, 0, 0.0872665, 0x3caa7e14},
		{100, -0.3, 0.3, 0xbda703d2},
		{16383, 0.2, 1.5, 0x3e83aa4c},
		{0, 0.1, 1, 0x3f26bbb3},
		{9999, -5, 7, 0xbe3f9ce0},
		{20000, -0.01047, 0.01047, 0x3bd5fbd2},
	} {
		if got := math.Float32bits(tableRand(r.index, r.lo, r.hi)); got != r.want {
			t.Errorf("draw at %d in %v..%v is %#08x, the client's %#08x", r.index, r.lo, r.hi, got, r.want)
		}
	}
}

// Catches: the client's random table not made as the client makes it: SFMT-19937 seeded with 1, each refill's 624 words taken
// from the last; the words were verified against observed 1.74 spread vectors.
func TestTheClientsRandomTableIsSFMTSeededWithOne(t *testing.T) {
	t.Parallel()
	table := clientRandoms()
	if len(table) != 1<<14 {
		t.Fatalf("the table holds %d words", len(table))
	}
	for at, want := range map[int]uint32{0: 2630913419, 1: 3125159356, 2: 327105223, 3: 3075436084, 16383: 188841900} {
		if table[at] != want {
			t.Errorf("word %d is %d, the dump's %d", at, table[at], want)
		}
	}
}

// The Eradicator's fan (0x0D9E n14: m_spread 15, no m_angleToRotateInDegrees, which is 90) against the client's own spawn context
// the volley launch with its fan spread, with the spread in the context (+0x20): with none there all three fly the aim.
// Catches: a fan laid with another turn than the client's, or a record that does not carry the fan's spread.
func TestTheEradicatorsFanIsTheClients(t *testing.T) {
	g := scripttest.Graphs(t).Graph(0xD9E)
	if g == nil {
		t.Fatal("no graph D9E")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	state, combat := inst.NodeState(g.Node(14)), &Combat{cfg: Config{Names: scripttest.Names()}}
	if got := combat.recordCone(state, 0); got != 15*ringDegree {
		t.Errorf("the record carries the spread %v, want 15 degrees", got)
	}
	for aim, want := range map[Vec][3]Vec{
		{0, 0, 1}:           {{0.130526, 0, 0.991445}, {0, 0, 1}, {-0.130526, 0, 0.991445}},
		{0.3, -0.5, 0.8124}: {{0.419900, -0.495736, 0.760217}, {0.300024, -0.500014, 0.812387}, {0.175014, -0.495736, 0.850656}},
	} {
		for k, got := range combat.launchRays(state, SpawnAim(aim), 3, 0) {
			if off := angleBetween(got, want[k]); off > 0.01 {
				t.Errorf("aim %v: projectile %d flies %v, the client's %v", aim, k, got, want[k])
			}
		}
	}
}
