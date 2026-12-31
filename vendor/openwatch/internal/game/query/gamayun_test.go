// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// gmScenario is one table world of testdata/gamayun_query.json: Gamayun's query vectors, made by that implementation (not
// recorded from the client), so a pass is agreement with it.
type gmScenario struct {
	FreeForAll bool                  `json:"free_for_all"`
	Facts      [][10]json.RawMessage `json:"facts"`
	Masters    [][2]uint32           `json:"masters"`
	Candidates []uint32              `json:"candidates"`
	Collision  *struct {
		Flat      *float64     `json:"flat"`
		Triangles [][9]float64 `json:"triangles"`
		Masks     []uint16     `json:"masks"`
	} `json:"collision"`
	Asker     uint32               `json:"asker"`
	Vars      [][2]json.RawMessage `json:"vars"`
	Natives   [][2]json.RawMessage `json:"natives"`
	Relations [][3]int64           `json:"relations"`
	Passes    [][3]json.RawMessage `json:"passes"`
	Searches  [][2]json.RawMessage `json:"searches"`
}

type triangle struct{ a, b, c [3]float64 }

func f32(x float64) float64 { return float64(float32(x)) }

// gmWorld is a scenario's world: its facts, masters and candidates, and its collision (a floor 10 km wide, or the
// triangles whose masks stop a target search's line, 0x18) in float32 corners.
func gmWorld(t *testing.T, s gmScenario) *tableWorld {
	w := &tableWorld{facts: map[uint32]Facts{}, masters: map[uint32]uint32{}, freeForAll: s.FreeForAll, candidates: s.Candidates}
	for _, f := range s.Facts {
		var key uint32
		var team *int
		var facts Facts
		must(t, f[0], &key)
		must(t, f[1], &facts.Entity)
		must(t, f[2], &facts.Position)
		for k, p := range []*float64{&facts.Yaw, &facts.Pitch, &facts.Eye, &facts.Height, &facts.Radius} {
			must(t, f[3+k], p)
		}
		must(t, f[8], &team)
		must(t, f[9], &facts.Hero)
		facts.Team = NoTeam
		if team != nil {
			facts.Team = *team
		}
		w.facts[key] = facts
	}
	for _, m := range s.Masters {
		w.masters[m[0]] = m[1]
	}
	var tris []triangle
	switch c := s.Collision; {
	case c == nil:
	case c.Flat != nil:
		const half = 5000.0
		h := *c.Flat
		tris = []triangle{
			{[3]float64{-half, h, -half}, [3]float64{-half, h, half}, [3]float64{half, h, half}},
			{[3]float64{-half, h, -half}, [3]float64{half, h, half}, [3]float64{half, h, -half}},
		}
	default:
		for k, tri := range c.Triangles {
			if c.Masks[k]&0x18 == 0 {
				continue
			}
			tris = append(tris, triangle{[3]float64{tri[0], tri[1], tri[2]}, [3]float64{tri[3], tri[4], tri[5]}, [3]float64{tri[6], tri[7], tri[8]}})
		}
	}
	for k := range tris {
		for _, p := range []*[3]float64{&tris[k].a, &tris[k].b, &tris[k].c} {
			*p = [3]float64{f32(p[0]), f32(p[1]), f32(p[2])}
		}
	}
	if s.Collision != nil {
		w.walls = func(from, to [3]float64) bool {
			gap := sub(to, from)
			size := length(gap)
			if size <= tiny {
				return false
			}
			d := normal(gap)
			for _, tr := range tris {
				if hit, ok := rayTriangle(from, d, tr); ok && hit <= size {
					return true
				}
			}
			return false
		}
	}
	return w
}

// rayTriangle is the vectors' collision: a ray against a triangle from either side (Möller-Trumbore), no hit within 1e-6
// of the origin.
func rayTriangle(o, d [3]float64, t triangle) (float64, bool) {
	e1, e2 := sub(t.b, t.a), sub(t.c, t.a)
	p := cross(d, e2)
	det := dot(e1, p)
	if -1e-12 < det && det < 1e-12 {
		return 0, false
	}
	inv := 1 / det
	s := sub(o, t.a)
	u := dot(s, p) * inv
	if u < 0 || u > 1 {
		return 0, false
	}
	q := cross(s, e1)
	v := dot(d, q) * inv
	if v < 0 || u+v > 1 {
		return 0, false
	}
	hit := dot(e2, q) * inv
	return hit, hit > 1e-6
}

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{
		float64(a[1]*b[2]) - float64(a[2]*b[1]),
		float64(a[2]*b[0]) - float64(a[0]*b[2]),
		float64(a[0]*b[1]) - float64(a[1]*b[0]),
	}
}

func must(t *testing.T, raw json.RawMessage, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
}

// bitsOf is a float the vectors give as the hex of its float64 bits.
func bitsOf(t *testing.T, raw json.RawMessage) float64 {
	var text string
	must(t, raw, &text)
	n, err := strconv.ParseUint(text, 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	return math.Float64frombits(n)
}

func gmValue(t *testing.T, raw json.RawMessage) expr.Value {
	var parts []json.RawMessage
	must(t, raw, &parts)
	var kind string
	must(t, parts[0], &kind)
	switch kind {
	case "null":
		return nil
	case "bool":
		var b bool
		must(t, parts[1], &b)
		return b
	case "int":
		var n int
		must(t, parts[1], &n)
		return n
	case "float":
		return bitsOf(t, parts[1])
	case "vec3":
		var lanes [3]json.RawMessage
		must(t, parts[1], &lanes)
		return expr.Vec3{X: bitsOf(t, lanes[0]), Y: bitsOf(t, lanes[1]), Z: bitsOf(t, lanes[2])}
	case "entity":
		var id uint32
		must(t, parts[1], &id)
		return expr.Entity{ID: id}
	}
	t.Fatalf("value kind %s", kind)
	return nil
}

func sameBits(a, b expr.Value) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	case expr.Vec3:
		y, ok := b.(expr.Vec3)
		return ok && math.Float64bits(x.X) == math.Float64bits(y.X) && math.Float64bits(x.Y) == math.Float64bits(y.Y) &&
			math.Float64bits(x.Z) == math.Float64bits(y.Z)
	}
	return a == b
}

func config(t *testing.T, raw json.RawMessage) data.Object {
	var o any
	if err := data.Decode(raw, &o); err != nil {
		t.Fatal(err)
	}
	return data.Obj(o)
}

// Gamayun's query vectors through this package: every native config var (bit for bit), relation, entity filter and
// search, but for the searches with a cone and no axis.
// Catches: a search or a filter of ours that a runtime written by others answers otherwise.
// Oracle: testdata/gamayun_query.json, 60 scenarios made by Gamayun@6dbd1bdc85, not recorded from the client.
func TestTheQueriesAgreeWithGamayunsVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "gamayun_query.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Scenarios []gmScenario `json:"scenarios"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var total, bad [4]int // natives, relations, passes, searches
	noAxis, rayFilters, angleOrders, unsetDeparts, axisDeparts, touchDeparts, surfaceDeparts := 0, 0, 0, 0, 0, 0, 0
	for n, s := range v.Scenarios {
		w := gmWorld(t, s)
		a := &tableAsker{w: w, entity: s.Asker, vars: map[int]expr.Value{}}
		for _, entry := range s.Vars {
			var id int
			must(t, entry[0], &id)
			a.vars[id] = gmValue(t, entry[1])
		}
		for _, c := range s.Natives {
			total[0]++
			cfg := config(t, c[0])
			got, ok := Native(w, cfg, a)
			class, _ := cfg["$"].(string)
			if _, named := cfg["m_entity"]; !named && entityFact[class] {
				// stock: an unset m_entity is the null id, never the asker, where
				// Gamayun asks the asker: the filter test is false, every other fact unanswered
				unsetDeparts++
				want, wantOK := expr.Value(nil), true
				if cfg["$"] == passesClass {
					want = false
				}
				if ok != wantOK || got != want {
					bad[0]++
					t.Errorf("scenario %d: Native(%s) = %v %v with no m_entity, want %v", n, c[0], got, ok, want)
				}
				continue
			}
			if string(c[1]) == "null" {
				if ok {
					bad[0]++
					t.Errorf("scenario %d: Native(%s) = %v, want not answered", n, c[0], got)
				}
				continue
			}
			if want := gmValue(t, c[1]); ok && !sameBits(got, want) && class == upClass {
				// The up axis of a body stands level (driver.bodyPoseNative, client run 20261102-233457-rotate_probe): Gamayun
				// answers it with the view direction. Counted apart.
				axisDeparts++
				continue
			}
			if want := gmValue(t, c[1]); ok && class == facingClass {
				// Gamayun's level forward has a y of -0.
				g, isG := got.(expr.Vec3)
				w, isW := want.(expr.Vec3)
				if isG && isW && g.X == w.X && g.Y == w.Y && g.Z == w.Z {
					continue
				}
			}
			if want := gmValue(t, c[1]); !ok || !sameBits(got, want) {
				bad[0]++
				t.Errorf("scenario %d: Native(%s) = %#v %v, want %#v", n, c[0], got, ok, want)
			}
		}
		for _, r := range s.Relations {
			total[1]++
			asked, has := w.Facts(uint32(r[0]))
			other, _ := w.Facts(uint32(r[1]))
			if got := RelationOf(w, asked, has, other); got != Relation(r[2]) {
				bad[1]++
				t.Errorf("scenario %d: RelationOf(%#x, %#x) = %d, want %d", n, r[0], r[1], got, r[2])
			}
		}
		for _, c := range s.Passes {
			total[2]++
			var key uint32
			var want bool
			must(t, c[1], &key)
			must(t, c[2], &want)
			if got := Passes(w, config(t, c[0]), w.facts[key], a); got != want {
				bad[2]++
				t.Errorf("scenario %d: Passes(%s, %#x) = %v, want %v", n, c[0], key, got, want)
			}
		}
		for _, c := range s.Searches {
			total[3]++
			var want []uint32
			must(t, c[1], &want)
			// Gamayun reads the sight flag from m_allowTargetsToBeRemoved (+0x21d), the client from m_lineOfSightRequired (+0x21a).
			ask := strings.ReplaceAll(string(c[0]), stuname.M_allowTargetsToBeRemoved, stuname.M_lineOfSightRequired)
			fields := config(t, json.RawMessage(ask))
			// The client lays a cone without an axis (a swing's, of 90 degrees) around the way the searcher faces, Gamayun does not.
			if cone := fields[coneField]; cone != nil && expr.Float(a.Evaluate(cone)) < allAround && fields[coneYawField] == nil {
				total[3]--
				noAxis++
				continue
			}
			got := Search(w, fields, a)
			if !slices.Equal(got, want) && fields[otherFilterField] != nil && containsAll(got, want) {
				// m_lineOfSightFilter is the sight rays' filter and no candidate's (the scan reads it only for its rays,
				// after commit 354504ce); Gamayun applies it to the candidates as well, so its
				// result is the narrower. Counted apart.
				rayFilters++
				continue
			}
			if !slices.Equal(got, want) && fields[orderField] != nil && data.Int(fields[orderField]) == byAngle && sameMembers(got, want) {
				// The order by the angle has no distance term here (the client's sort, mode 3, after
				// commit d177c1da); Gamayun adds a hundredth of the distance to the angle. The members are
				// compared, the order is counted apart.
				angleOrders++
				continue
			}
			if !slices.Equal(got, want) && surfaceDeparted(w, fields, a, got, want) {
				// A cone measures to the body's surface; Gamayun measures to its
				// centre line. Counted apart.
				surfaceDeparts++
				continue
			}
			if !slices.Equal(got, want) && touchedAhead(w, fields, a, got, want) {
				// A body that touches the axis ahead of the centre is in whatever the cone's angle (shape.touches;
				// s109); Gamayun takes it only by the cone. Counted apart.
				touchDeparts++
				continue
			}
			if !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
				bad[3]++
				t.Errorf("scenario %d: Search(%s) = %v, want %v", n, ask, got, want)
			}
		}
	}
	for k, name := range []string{"natives", "relations", "passes", "searches"} {
		t.Logf("%s: %d of %d alike", name, total[k]-bad[k], total[k])
	}
	if len(v.Scenarios) != 60 || total != [4]int{1440, 1326, 720, 600 - noAxis} {
		t.Errorf("%d scenarios with %v natives, relations, passes and searches, %d searches left out; want 60 with 1440, 1326, 720 and 600 in all",
			len(v.Scenarios), total, noAxis)
	}
	t.Logf("%d natives with no m_entity, which depart on purpose (stock: the null id)", unsetDeparts)
	t.Logf("%d up axes of a body, which depart on purpose (level)", axisDeparts)
	t.Logf("%d searches with a cone and no axis left out", noAxis)
	t.Logf("%d searches whose ray filter "+stuname.M_lineOfSightFilter+" Gamayun applies to the candidates, which depart on purpose", rayFilters)
	t.Logf("%d searches by the angle whose order departs from Gamayun's on purpose (no distance term)", angleOrders)
	t.Logf("%d searches that take a body touching the axis ahead, which depart on purpose", touchDeparts)
	t.Logf("%d searches whose cone takes or leaves a body by its surface, which depart on purpose (coneAngle)", surfaceDeparts)
}

// touchedAhead reports whether a search found want and, beyond it, only bodies that touch its axis ahead of its centre with a cone
// wider than 0 (the touch rule shape.touches extends to every cone).
func touchedAhead(w World, fields data.Object, a Asker, got, want []uint32) bool {
	sh, ok := shapeOf(w, fields, a)
	if !ok || !sh.hasAxis || sh.cone <= 0 || sh.thick > 0 || !containsAll(got, want) || len(got) == len(want) {
		return false
	}
	for _, id := range got {
		if slices.Contains(want, id) {
			continue
		}
		c, known := w.Facts(id)
		if !known {
			return false
		}
		a0, b0 := c.segment()
		if !touchesAhead(sh.centre, sh.axis, sh.radius, a0, b0, c.Radius) {
			return false
		}
	}
	return true
}

// surfaceDeparted reports whether every body the two lists do not share is one the cone takes by its surface (coneAngle) and not
// by its centre line, or the other way round.
func surfaceDeparted(w World, fields data.Object, a Asker, got, want []uint32) bool {
	sh, ok := shapeOf(w, fields, a)
	if !ok || !sh.hasAxis || sh.cone <= 0 || sh.band != nil || fields[ShockwaveField] != nil || sameMembers(got, want) {
		return false
	}
	for _, id := range append(slices.Clone(got), want...) {
		if slices.Contains(got, id) && slices.Contains(want, id) {
			continue
		}
		c, known := w.Facts(id)
		if !known {
			return false
		}
		a0, b0 := c.segment()
		aimed := closest(along(sh.centre, sh.axis, dot(sub(closest(sh.centre, a0, b0), sh.centre), sh.axis)), a0, b0)
		byLine := angle(sh.axis, normal(sub(aimed, sh.centre))) <= sh.cone/2
		bySurface := coneAngle(sh.centre, sh.axis, sh.radius, a0, b0, c.Radius+sh.thick) <= sh.cone/2
		if byLine == bySurface {
			return false
		}
	}
	return true
}

// sameMembers tells whether two lists hold the same entities, in any order.
func sameMembers(a, b []uint32) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// containsAll reports whether every member of b is in a.
func containsAll(a, b []uint32) bool {
	for _, x := range b {
		if !slices.Contains(a, x) {
			return false
		}
	}
	return true
}

// tableWorld is a match of fixed facts: who owns what, which pairs of points a wall stands between.
type tableWorld struct {
	facts      map[uint32]Facts
	masters    map[uint32]uint32
	freeForAll bool
	candidates []uint32
	walls      func(from, to [3]float64) bool // true: a wall is in between
}

func (w *tableWorld) Facts(entity uint32) (Facts, bool) {
	f, ok := w.facts[entity]
	return f, ok
}

func (w *tableWorld) OwnerEntity(entity uint32) uint32 {
	if m, ok := w.masters[entity]; ok {
		return m
	}
	return entity
}

func (w *tableWorld) FreeForAll() bool { return w.freeForAll }

func (w *tableWorld) Candidates() []Facts {
	out := make([]Facts, len(w.candidates))
	for k, id := range w.candidates {
		out[k] = w.facts[id]
	}
	return out
}

func (w *tableWorld) Clear(r SightRay) bool { return w.walls == nil || !w.walls(r.From, r.To) }

// tableAsker is the asking entity: its variables, and the parameters its filters' conditions read.
type tableAsker struct {
	w      *tableWorld
	entity uint32
	vars   map[int]expr.Value
	params []map[int]expr.Value
}

func (a *tableAsker) Entity() uint32 { return a.entity }

// EvaluateRef reads the table as Evaluate does (the tables hold no lists to narrow).
func (a *tableAsker) EvaluateRef(cfg any) expr.Value { return a.Evaluate(cfg) }

func (a *tableAsker) Evaluate(cfg any) expr.Value {
	return expr.Evaluate(cfg, &tableContext{BaseContext: expr.BaseContext{R: expr.NewRand(1), N: scripttest.Names()}, a: a})
}

func (a *tableAsker) EvaluateFor(cfg any, candidate uint32) expr.Value {
	a.params = append(a.params, map[int]expr.Value{Candidate: expr.Entity{ID: candidate}})
	defer func() { a.params = a.params[:len(a.params)-1] }()
	return a.Evaluate(cfg)
}

func (a *tableAsker) EvaluateForTarget(cfg any, candidate uint32) expr.Value {
	a.params = append(a.params, map[int]expr.Value{runtime.EntityParam: expr.Entity{ID: candidate}})
	defer func() { a.params = a.params[:len(a.params)-1] }()
	return a.Evaluate(cfg)
}

type tableContext struct {
	expr.BaseContext
	a *tableAsker
}

func (c *tableContext) Var(scope, id int) expr.Value { return c.a.vars[id] }

// EntityValid: the search holds the entities its world has facts of (the evaluators answer an entity's scale only for one
// the context holds).
func (c *tableContext) EntityValid(entity uint32) bool {
	_, known := c.a.w.Facts(entity)
	return known
}

func (c *tableContext) Param(id int) expr.Value {
	for k := len(c.a.params) - 1; k >= 0; k-- {
		if v, ok := c.a.params[k][id]; ok {
			return v
		}
	}
	return nil
}

func (c *tableContext) Owner() expr.Value { return expr.Entity{ID: c.a.entity} }

func (c *tableContext) Native(cfg expr.Config) expr.Value {
	if v, ok := Native(c.a.w, cfg, c.a); ok {
		return v
	}
	return c.BaseContext.Native(cfg)
}

// entityFact are the classes Native answers of the entity m_entity names (entityOf).
var entityFact = map[string]bool{positionClass: true, eyeClass: true, yawClass: true, turnClass: true, pitchClass: true, upClass: true,
	facingClass: true, groundClass: true, scaleClass: true, passesClass: true, masterClass: true}
