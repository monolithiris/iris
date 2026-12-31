// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"openwatch/internal/game/script/expr"
)

// The values below are the Workshop's server code (0x162 has no graphs): each is written from its catalogue description and
// the client-visible result (docs/WORKSHOP.md 3i). HYPOTHESIS for every one: the stock code is not in the client.
// Conventions taken from the editor's documentation: Left is +X, Up +Y, Forward +Z; a horizontal angle grows towards Left; a
// vertical angle is positive looking down (the command pitch, combat.Aim); degrees everywhere the name does not say radians.

// World answers the player and map values a MatchState does not (positions, facing, the map's geometry). The match
// implements it; without it those values read their zero value.
type World interface {
	Position(player uint32) expr.Vec3 // the feet
	EyePosition(player uint32) expr.Vec3
	Facing(player uint32) expr.Vec3 // the aim, a unit vector
	Velocity(player uint32) expr.Vec3
	OnGround(player uint32) bool
	Crouching(player uint32) bool
	IsBot(player uint32) bool
	MaxHealth(player uint32) float64
	Name(player uint32) string
	// RayCast is the first hit of the map's geometry from start to end: the point and the surface normal; false for none.
	RayCast(start, end expr.Vec3) (hit, normal expr.Vec3, ok bool)
	Throttle(player uint32) expr.Vec3 // the move input: X left, Z forward, each -1..1
	Phase() int                       // 1 assembling heroes, 2 setup, 3 the game in progress (combat.RoundPhase)
	Seconds() float64                 // the time since the match began
	InSpawnRoom(player uint32) bool   // the player stands in a spawn room of its team
	// AbilityCooldown is the seconds left on the cooldown of the ability on the Button member's button.
	AbilityCooldown(player uint32, button uint64) float64
	Ammo(player uint32, max bool) (float64, bool) // the weapon's clip (max: its size); false for none
	MatchTime() float64                           // the mode's clock: the seconds the phase has left
	// Weapon is the body's variable #31, what 0x1B4A's Weapon (0x79D0) reads: STUConfigVarExpressionTyped over dynamic var 31 of
	// the player's controlled body (STUConfigVarGetEntityGameModeParticipantPossessable); 0 without a body.
	Weapon(player uint32) float64
	MapName() string  // the match's map as the Workshop names it (Map(Eichenwalde))
	ModeName() string // the match's game mode as the Workshop names it (Game Mode(Skirmish))
}

func world(ev Event) World {
	w, _ := ev.Match.(World)
	return w
}

// teamSide is Is Team On Offense (offense) / Is Team On Defense: the match's sides (OnOffense); false in a mode with none.
func teamSide(offense bool) func(Event, []expr.Value) expr.Value {
	return func(ev Event, a []expr.Value) expr.Value {
		o, ok := ev.Match.(interface{ OnOffense(uint64) (bool, bool) })
		if !ok {
			return false
		}
		team, _ := a[0].(expr.Asset)
		on, sided := o.OnOffense(team.GUID)
		return sided && on == offense
	}
}

// playerStat is a stat of the match's (PlayerStat) by its member name.
func playerStat(ev Event, p uint32, name string) expr.Value {
	if s, ok := ev.Match.(interface{ PlayerStat(uint32, string) float64 }); ok {
		return s.PlayerStat(p, name)
	}
	return 0.0
}

// abilityValue is Ability Charge / Ability Resource: the last Set Ability Charge / Resource of the player's ability
// (noteAbility), else the default. shortcut: the ability's own charges and resource are not read from its state; a script that
// reads them without setting them gets 1 charge / 100 resource (HYPOTHESIS: a full ability).
func abilityValue(kind string) func(Event, []expr.Value) expr.Value {
	return func(ev Event, a []expr.Value) expr.Value {
		if ev.X != nil {
			if v, ok := ev.X.abilities[abilityKey{entity(a[0]), memberName(ev, a[1]), kind}]; ok {
				return v
			}
		}
		if kind == "charge" {
			return 1.0
		}
		return 100.0
	}
}

// communicating is Is Communicating Any (kind ""), Any Emote, Any Voice line: the match's note of the player's last wheel
// choice (Communicating).
func communicating(kind string) func(Event, []expr.Value) expr.Value {
	return func(ev Event, a []expr.Value) expr.Value {
		c, ok := ev.Match.(interface{ Communicating(uint32, string) bool })
		return ok && c.Communicating(entity(a[0]), kind)
	}
}

// roleHeroes is All Tank / Damage / Support Heroes: the playable heroes of the role (the match's hero table).
func roleHeroes(role string) func(Event, []expr.Value) expr.Value {
	return func(ev Event, _ []expr.Value) expr.Value {
		out := expr.Array{}
		if r, ok := ev.Match.(interface{ RoleHeroes(string) []uint64 }); ok {
			for _, h := range r.RoleHeroes(role) {
				out = append(out, expr.Asset{GUID: h})
			}
		}
		return out
	}
}

// memberNames are the display names of the enum members (Binder), for the values whose behaviour depends on which member an
// argument is (Round To Integer's Up/Down/To Nearest, World Vector Of's Rotation And Translation...). The catalogue is the
// same for every match, so one table serves all.
var memberNames sync.Map // uint64 -> string

// buttonValue is a "Is Firing Primary"-like value: the button of that member held (HYPOTHESIS: stock reads the weapon's
// state; the held button is what the client sent). Every member of the name is asked (the Button enum's is the one the
// match holds): the binder's table knew a member only once a script named it, so these were false in a script that did not.
func buttonValue(button string) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		if ev.Match == nil || ev.X == nil {
			return false
		}
		for _, id := range ev.X.membersNamed(button) {
			if ev.Match.ButtonHeld(entity(a[0]), id) {
				return true
			}
		}
		return false
	}
}

// membersNamed are the members of a name, from every enum (kept per name once looked up).
func (x *Executor) membersNamed(name string) []uint64 {
	if ids, ok := x.named[name]; ok {
		return ids
	}
	var ids []uint64
	for id, n := range x.memberNames {
		if n == name {
			ids = append(ids, id)
		}
	}
	if x.named == nil {
		x.named = map[string][]uint64{}
	}
	x.named[name] = ids
	return ids
}

func phaseIs(p int) valueFunc {
	return func(ev Event, _ []expr.Value) expr.Value { w := world(ev); return w != nil && w.Phase() == p }
}

// lastID is a value the executor keeps no record of (Last Assist ID): null (shortcut: Stop Assist given it does nothing).
func lastID(Event, []expr.Value) expr.Value { return expr.Entity{} }

func memberName(ev Event, v expr.Value) string {
	if a, ok := v.(expr.Asset); ok {
		if ev.X != nil && ev.X.memberNames != nil {
			return ev.X.memberNames[a.GUID]
		}
		if s, ok := memberNames.Load(a.GUID); ok {
			return s.(string)
		}
	}
	return ""
}

func num(v expr.Value) float64 { return expr.Float(v) }

// intBound is a Random Integer bound as a whole number inside int64: no number counts as 0, and a bound past int64 (or
// infinite) is its nearest end.
func intBound(x float64) float64 {
	x = math.Round(x)
	switch {
	case math.IsNaN(x):
		return 0
	case x < math.MinInt64:
		return math.MinInt64
	case x >= math.MaxInt64:
		return math.Nextafter(math.MaxInt64, 0)
	}
	return x
}

func entity(v expr.Value) uint32 { return expr.ToEntity(v) }

// vecOf is a value as a vector: a vector, or a player's position (the Workshop takes a player where it wants a position).
func vecOf(ev Event, v expr.Value) expr.Vec3 {
	switch x := v.(type) {
	case expr.Vec3:
		return x
	case expr.Entity:
		if w := world(ev); w != nil && expr.ValidEntity(x.ID) {
			return w.Position(x.ID)
		}
	case expr.Array:
		if len(x) > 0 {
			return vecOf(ev, x[0])
		}
	}
	return expr.Vec3{}
}

func isVec(v expr.Value) bool {
	switch v.(type) {
	case expr.Vec3, expr.Entity:
		return true
	}
	return false
}

func vadd(a, b expr.Vec3) expr.Vec3           { return expr.Vec3{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z} }
func vsub(a, b expr.Vec3) expr.Vec3           { return expr.Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z} }
func vscale(a expr.Vec3, k float64) expr.Vec3 { return expr.Vec3{X: a.X * k, Y: a.Y * k, Z: a.Z * k} }
func vdot(a, b expr.Vec3) float64             { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func vlen(a expr.Vec3) float64                { return math.Sqrt(vdot(a, a)) }
func vcross(a, b expr.Vec3) expr.Vec3 {
	return expr.Vec3{X: a.Y*b.Z - a.Z*b.Y, Y: a.Z*b.X - a.X*b.Z, Z: a.X*b.Y - a.Y*b.X}
}

func vnorm(a expr.Vec3) expr.Vec3 {
	if l := vlen(a); l > 0 {
		return vscale(a, 1/l)
	}
	return expr.Vec3{}
}

func f32vec(a expr.Vec3) expr.Vec3 {
	return expr.Vec3{X: expr.F32(a.X), Y: expr.F32(a.Y), Z: expr.F32(a.Z)}
}

const deg = 180 / math.Pi

// direction is the unit vector of a horizontal and vertical angle in degrees.
func direction(h, v float64) expr.Vec3 {
	h, v = h/deg, v/deg
	return expr.Vec3{X: math.Sin(h) * math.Cos(v), Y: -math.Sin(v), Z: math.Cos(h) * math.Cos(v)}
}

func horizontalAngle(d expr.Vec3) float64 {
	if d.X == 0 && d.Z == 0 {
		return 0
	}
	return math.Atan2(d.X, d.Z) * deg
}

func verticalAngle(d expr.Vec3) float64 {
	d = vnorm(d)
	return -math.Asin(math.Max(-1, math.Min(1, d.Y))) * deg
}

// arith is Add/Subtract/Multiply/Divide on numbers and vectors: a number against a vector applies to each component, two
// vectors work per component (a player counts as its position). Null is the number 0, not a player: scripts count from it, and
// as a vector their loops never ended (#792).
func arith(ev Event, op byte, a, b expr.Value) expr.Value {
	a, b = nullAsZero(a), nullAsZero(b)
	if !isVec(a) && !isVec(b) {
		x, y := num(a), num(b)
		switch op {
		case '+':
			return expr.F32(x + y)
		case '-':
			return expr.F32(x - y)
		case '*':
			return expr.F32(x * y)
		case '/':
			if y == 0 {
				return 0.0
			}
			return expr.F32(x / y)
		}
	}
	va, vb := vecOf(ev, a), vecOf(ev, b)
	if !isVec(a) {
		va = expr.Vec3{X: num(a), Y: num(a), Z: num(a)}
	}
	if !isVec(b) {
		vb = expr.Vec3{X: num(b), Y: num(b), Z: num(b)}
	}
	f := func(x, y float64) float64 {
		switch op {
		case '+':
			return x + y
		case '-':
			return x - y
		case '*':
			return x * y
		}
		if y == 0 {
			return 0
		}
		return x / y
	}
	return f32vec(expr.Vec3{X: f(va.X, vb.X), Y: f(va.Y, vb.Y), Z: f(va.Z, vb.Z)})
}

func numberFunc(f func(float64) float64) valueFunc {
	return func(_ Event, a []expr.Value) expr.Value { return expr.F32(f(num(a[0]))) }
}

func number2(f func(x, y float64) float64) valueFunc {
	return func(_ Event, a []expr.Value) expr.Value { return expr.F32(f(num(a[0]), num(a[1]))) }
}

func vecValue(v expr.Vec3) valueFunc {
	return func(Event, []expr.Value) expr.Value { return v }
}

// arrayOf is a value as an array: an array, or the one value (null: empty).
// arrayOf is a value as an array: an array, nothing for Null and for 0 (a variable's value before it is set, which the scripts
// take as an empty array: the parkour zeroes CheckpointCoords and tests Count Of(...) > 0, and appends to variables that start
// at 0, as orbEffects; HYPOTHESIS from those scripts: 0 is Null in the Workshop), else the one value.
// itemsOf is the operand of Append To Array / Remove From Array: an array's items, or the one value (0 too: arrayOf's empty
// array is an unset variable, and appending 0 dropped it, so a For loop's first index never went in).
func itemsOf(v expr.Value) expr.Array {
	switch x := v.(type) {
	case expr.Array:
		return x
	case nil:
		return expr.Array{}
	}
	return expr.Array{v}
}

// maxArray is the most elements a Workshop array holds; an append past it keeps the first maxArray. A no-wait loop that
// appends (HHHPHB's game over: 34 vectors a pass, for ever) grew one array by 340 000 a frame and stalled the match.
// HYPOTHESIS: stock's limit (the index write's bound too).
const (
	maxArray       = 1000
	maxArrayDepth  = 8
	maxStringBytes = 512
)

// clampString truncates s to at most maxStringBytes bytes on a UTF-8 rune boundary.
func clampString(s string) string {
	return takeUTF8(s, maxStringBytes)
}

// takeUTF8 returns the longest prefix of s of at most limit bytes that does not split a UTF-8 rune.
func takeUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	i := limit
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

// boundedReplaceAll replaces occurrences of from with to in s while capping the output at limit bytes
// without splitting a UTF-8 rune.
func boundedReplaceAll(s, from, to string, limit int) string {
	if from == "" {
		return takeUTF8(s, limit)
	}
	var b strings.Builder
	for len(s) > 0 && b.Len() < limit {
		idx := strings.Index(s, from)
		if idx < 0 {
			b.WriteString(takeUTF8(s, limit-b.Len()))
			break
		}
		if idx > 0 {
			chunk := s[:idx]
			if rem := limit - b.Len(); len(chunk) > rem {
				b.WriteString(takeUTF8(chunk, rem))
				break
			}
			b.WriteString(chunk)
		}
		if rem := limit - b.Len(); len(to) > rem {
			b.WriteString(takeUTF8(to, rem))
			break
		}
		b.WriteString(to)
		s = s[idx+len(from):]
	}
	return takeUTF8(b.String(), limit)
}

// arrayDepth returns the nesting depth of v (0 for scalars, 1 for a flat array, capped at maxArrayDepth+1).
func arrayDepth(v expr.Value, seen int) int {
	arr, ok := v.(expr.Array)
	if !ok {
		return 0
	}
	if seen > maxArrayDepth {
		return seen
	}
	best := 1
	for _, elem := range arr {
		if _, nested := elem.(expr.Array); nested {
			if d := 1 + arrayDepth(elem, seen+1); d > best {
				best = d
				if best > maxArrayDepth {
					return best
				}
			}
		}
	}
	return best
}

// clampElem prevents nested arrays from exceeding maxArrayDepth levels.
func clampElem(v expr.Value) expr.Value {
	if _, ok := v.(expr.Array); ok && arrayDepth(v, 1) >= maxArrayDepth {
		return expr.Array{}
	}
	return v
}

// appendItems is Append To Array: a's items then b's, at most maxArray and maxArrayDepth.
func appendItems(a, b expr.Value) expr.Array {
	arr, more := arrayOf(a), itemsOf(b)
	n := min(len(arr)+len(more), maxArray)
	out := make(expr.Array, 0, n)
	for _, elem := range arr[:min(len(arr), n)] {
		out = append(out, clampElem(elem))
	}
	for _, elem := range more[:n-len(out)] {
		out = append(out, clampElem(elem))
	}
	return out
}

func arrayOf(v expr.Value) expr.Array {
	switch x := v.(type) {
	case expr.Array:
		return x
	case nil:
		return expr.Array{}
	case float64:
		if x == 0 {
			return expr.Array{}
		}
	case int:
		if x == 0 {
			return expr.Array{}
		}
	}
	return expr.Array{v}
}

// compare is Compare's operator over two values: == and != are the typed equality, the orders compare numbers.
func compare(a expr.Value, op string, b expr.Value) bool {
	a, b = nullAsZero(a), nullAsZero(b)
	switch op {
	case "==":
		return expr.Equal(a, b)
	case "!=":
		return !expr.Equal(a, b)
	}
	x, y := num(a), num(b)
	switch op {
	case "<":
		return x < y-expr.Epsilon
	case "<=":
		return x <= y+expr.Epsilon
	case ">":
		return x > y+expr.Epsilon
	case ">=":
		return x >= y-expr.Epsilon
	}
	return false
}

func playerVec(f func(World, uint32) expr.Vec3) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		w, p := world(ev), entity(a[0])
		if w == nil || !expr.ValidEntity(p) {
			return expr.Vec3{}
		}
		return f32vec(f(w, p))
	}
}

func worldBool(f func(World, uint32) bool) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		w, p := world(ev), entity(a[0])
		return w != nil && expr.ValidEntity(p) && f(w, p)
	}
}

func worldNumber(f func(World, uint32) float64) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		w, p := world(ev), entity(a[0])
		if w == nil || !expr.ValidEntity(p) {
			return 0.0
		}
		return expr.F32(f(w, p))
	}
}

// players are the players a team member names, in the event's order.
func players(ev Event, team expr.Value, keep func(uint32) bool) expr.Array {
	return playersOn(ev, team, keep, MatchState.OnTeam)
}

// playersOn is players with the team test on.
func playersOn(ev Event, team expr.Value, keep func(uint32) bool, on func(MatchState, uint32, uint64) bool) expr.Array {
	t, _ := team.(expr.Asset)
	out := expr.Array{}
	for _, p := range ev.Players {
		if (t.GUID == 0 || ev.Match == nil || on(ev.Match, p, t.GUID)) && (keep == nil || keep(p)) {
			out = append(out, expr.Entity{ID: p})
		}
	}
	return out
}

// onTeamIndex is the team filter whose stock form is not read (the match's OnTeamIndex), else OnTeam.
func onTeamIndex(m MatchState, p uint32, team uint64) bool {
	if t, ok := m.(interface{ OnTeamIndex(uint32, uint64) bool }); ok {
		return t.OnTeamIndex(p, team)
	}
	return m.OnTeam(p, team)
}

func alive(ev Event) func(uint32) bool {
	return func(p uint32) bool { return ev.Match != nil && ev.Match.Alive(p) }
}

// onObjective keeps the players on (on false: off) a payload or control point, as Is On Objective tells it.
func onObjective(ev Event, on bool) func(uint32) bool {
	o, ok := ev.Match.(interface{ OnObjective(uint32) bool })
	return func(p uint32) bool { return (ok && o.OnObjective(p)) == on }
}

func eventField(f func(Event) expr.Value) valueFunc {
	return func(ev Event, _ []expr.Value) expr.Value { return f(ev) }
}

// rayCast is the hit of a ray cast from a[0] to a[1] (the other arguments, players to include or exclude, are not applied:
// the server's ray test is the map's geometry only).
func rayCast(ev Event, a []expr.Value) (hit, normal expr.Vec3, ok bool) {
	start, end := castPoint(ev, a[0]), castPoint(ev, a[1])
	if w := world(ev); w != nil {
		if hit, normal, ok = w.RayCast(start, end); ok {
			return f32vec(hit), f32vec(normal), true
		}
	}
	return end, expr.Vec3{}, false
}

// closest is the player of the team nearest to (far: farthest from) a position.
func closest(ev Event, a []expr.Value, far bool) expr.Value {
	at := vecOf(ev, a[0])
	var best expr.Value = expr.Entity{}
	bestD := math.Inf(1)
	if far {
		bestD = -1
	}
	for _, p := range players(ev, a[1], alive(ev)) {
		d := vlen(vsub(vecOf(ev, p), at))
		if far && d > bestD || !far && d < bestD {
			best, bestD = p, d
		}
	}
	return best
}

func init() {
	for name, f := range map[string]valueFunc{
		// numbers and logic
		"Number":                func(_ Event, a []expr.Value) expr.Value { return expr.F32(num(a[0])) },
		"Add":                   func(ev Event, a []expr.Value) expr.Value { return arith(ev, '+', a[0], a[1]) },
		"Subtract":              func(ev Event, a []expr.Value) expr.Value { return arith(ev, '-', a[0], a[1]) },
		"Multiply":              func(ev Event, a []expr.Value) expr.Value { return arith(ev, '*', a[0], a[1]) },
		"Divide":                func(ev Event, a []expr.Value) expr.Value { return arith(ev, '/', a[0], a[1]) },
		"Modulo":                number2(func(x, y float64) float64 { return mod(x, y) }),
		"Raise To Power":        number2(power),
		"Min":                   number2(math.Min),
		"Max":                   number2(math.Max),
		"Absolute Value":        numberFunc(math.Abs),
		"Square Root":           numberFunc(func(x float64) float64 { return math.Sqrt(math.Max(x, 0)) }),
		"Sine From Degrees":     numberFunc(func(x float64) float64 { return math.Sin(x / deg) }),
		"Sine From Radians":     numberFunc(math.Sin),
		"Cosine From Degrees":   numberFunc(func(x float64) float64 { return math.Cos(x / deg) }),
		"Cosine From Radians":   numberFunc(math.Cos),
		"Tangent From Degrees":  numberFunc(func(x float64) float64 { return math.Tan(x / deg) }),
		"Tangent From Radians":  numberFunc(math.Tan),
		"Arcsine In Degrees":    numberFunc(func(x float64) float64 { return math.Asin(x) * deg }),
		"Arcsine In Radians":    numberFunc(math.Asin),
		"Arccosine In Degrees":  numberFunc(func(x float64) float64 { return math.Acos(x) * deg }),
		"Arccosine In Radians":  numberFunc(math.Acos),
		"Arctangent In Degrees": number2(func(y, x float64) float64 { return math.Atan2(y, x) * deg }),
		"Arctangent In Radians": number2(math.Atan2),
		"Round To Integer": func(ev Event, a []expr.Value) expr.Value {
			x := num(a[0])
			switch memberName(ev, a[1]) {
			case "Up":
				return math.Ceil(x)
			case "Down":
				return math.Floor(x)
			}
			return math.Round(x)
		},
		"Random Integer": func(_ Event, a []expr.Value) expr.Value {
			lo, hi := intBound(num(a[0])), intBound(num(a[1]))
			if hi < lo {
				lo, hi = hi, lo
			}
			// The width of two int64 bounds fits a uint64, and hi stays under 2^63, so width+1 cannot wrap.
			l := int64(lo)
			width := uint64(int64(hi)) - uint64(l)
			return float64(l + int64(rand.Uint64N(width+1)))
		},
		"Random Real": func(_ Event, a []expr.Value) expr.Value {
			return expr.F32(num(a[0]) + rand.Float64()*(num(a[1])-num(a[0])))
		},
		"And":     func(_ Event, a []expr.Value) expr.Value { return expr.Truthy(a[0]) && expr.Truthy(a[1]) },
		"Or":      func(_ Event, a []expr.Value) expr.Value { return expr.Truthy(a[0]) || expr.Truthy(a[1]) },
		"Not":     func(_ Event, a []expr.Value) expr.Value { return !expr.Truthy(a[0]) },
		"Compare": func(_ Event, a []expr.Value) expr.Value { s, _ := a[1].(string); return compare(a[0], s, a[2]) },
		// the re-evaluation wrappers: the executor evaluates an action's arguments once (docs/WORKSHOP.md 3i)
		"Evaluate Once":      func(_ Event, a []expr.Value) expr.Value { return a[0] },
		"Update Every Frame": func(_ Event, a []expr.Value) expr.Value { return a[0] },

		// vectors
		"Vector": func(_ Event, a []expr.Value) expr.Value {
			return expr.Vec3{X: expr.F32(num(a[0])), Y: expr.F32(num(a[1])), Z: expr.F32(num(a[2]))}
		},
		"Up":             vecValue(expr.Vec3{Y: 1}),
		"Down":           vecValue(expr.Vec3{Y: -1}),
		"Left":           vecValue(expr.Vec3{X: 1}),
		"Right":          vecValue(expr.Vec3{X: -1}),
		"Forward":        vecValue(expr.Vec3{Z: 1}),
		"Backward":       vecValue(expr.Vec3{Z: -1}),
		"X Component Of": func(ev Event, a []expr.Value) expr.Value { return vecOf(ev, a[0]).X },
		"Y Component Of": func(ev Event, a []expr.Value) expr.Value { return vecOf(ev, a[0]).Y },
		"Z Component Of": func(ev Event, a []expr.Value) expr.Value { return vecOf(ev, a[0]).Z },
		"Distance Between": func(ev Event, a []expr.Value) expr.Value {
			return expr.F32(vlen(vsub(vecOf(ev, a[1]), vecOf(ev, a[0]))))
		},
		"Direction Towards": func(ev Event, a []expr.Value) expr.Value {
			return f32vec(vnorm(vsub(vecOf(ev, a[1]), vecOf(ev, a[0]))))
		},
		"Vector Towards": func(ev Event, a []expr.Value) expr.Value { return f32vec(vsub(vecOf(ev, a[1]), vecOf(ev, a[0]))) },
		"Normalize":      func(ev Event, a []expr.Value) expr.Value { return f32vec(vnorm(vecOf(ev, a[0]))) },
		"Magnitude Of":   func(ev Event, a []expr.Value) expr.Value { return expr.F32(vlen(vecOf(ev, a[0]))) },
		"Dot Product":    func(ev Event, a []expr.Value) expr.Value { return expr.F32(vdot(vecOf(ev, a[0]), vecOf(ev, a[1]))) },
		"Cross Product":  func(ev Event, a []expr.Value) expr.Value { return f32vec(vcross(vecOf(ev, a[0]), vecOf(ev, a[1]))) },
		"Angle Between Vectors": func(ev Event, a []expr.Value) expr.Value {
			x, y := vnorm(vecOf(ev, a[0])), vnorm(vecOf(ev, a[1]))
			return expr.F32(math.Acos(math.Max(-1, math.Min(1, vdot(x, y)))) * deg)
		},
		"Angle Difference":      number2(func(x, y float64) float64 { return wrapAngle(y - x) }),
		"Direction From Angles": func(_ Event, a []expr.Value) expr.Value { return f32vec(direction(num(a[0]), num(a[1]))) },
		"Horizontal Angle From Direction": func(ev Event, a []expr.Value) expr.Value {
			return expr.F32(horizontalAngle(vecOf(ev, a[0])))
		},
		"Vertical Angle From Direction": func(ev Event, a []expr.Value) expr.Value {
			return expr.F32(verticalAngle(vecOf(ev, a[0])))
		},
		"Horizontal Angle Towards": func(ev Event, a []expr.Value) expr.Value {
			p := entity(a[0])
			w := world(ev)
			if w == nil {
				return 0.0
			}
			to := vsub(vecOf(ev, a[1]), w.Position(p))
			return expr.F32(wrapAngle(horizontalAngle(to) - horizontalAngle(w.Facing(p))))
		},
		"Vertical Angle Towards": func(ev Event, a []expr.Value) expr.Value {
			p := entity(a[0])
			w := world(ev)
			if w == nil {
				return 0.0
			}
			return expr.F32(verticalAngle(vsub(vecOf(ev, a[1]), w.EyePosition(p))) - verticalAngle(w.Facing(p)))
		},
		"World Vector Of": func(ev Event, a []expr.Value) expr.Value { return localWorld(ev, a, true) },
		"Local Vector Of": func(ev Event, a []expr.Value) expr.Value { return localWorld(ev, a, false) },

		// arrays
		"Empty Array": func(Event, []expr.Value) expr.Value { return expr.Array{} },
		"Count Of":    func(_ Event, a []expr.Value) expr.Value { return float64(len(arrayOf(a[0]))) },
		"Value In Array": func(_ Event, a []expr.Value) expr.Value {
			arr, i := arrayOf(a[0]), int(num(a[1]))
			if i < 0 || i >= len(arr) {
				return nil
			}
			return arr[i]
		},
		"Last Of": func(_ Event, a []expr.Value) expr.Value {
			if arr := arrayOf(a[0]); len(arr) > 0 {
				return arr[len(arr)-1]
			}
			return nil
		},
		"Append To Array": func(_ Event, a []expr.Value) expr.Value {
			return appendItems(a[0], a[1])
		},
		"Remove From Array": func(_ Event, a []expr.Value) expr.Value {
			out := expr.Array{}
			drop := itemsOf(a[1])
			for _, v := range arrayOf(a[0]) {
				if !contains(drop, v) {
					out = append(out, v)
				}
			}
			return out
		},
		"Array Contains": func(_ Event, a []expr.Value) expr.Value { return contains(arrayOf(a[0]), a[1]) },
		"Index Of Array Value": func(_ Event, a []expr.Value) expr.Value {
			for i, v := range arrayOf(a[0]) {
				if expr.Equal(v, a[1]) {
					return float64(i)
				}
			}
			return -1.0
		},
		"Array Slice": func(_ Event, a []expr.Value) expr.Value {
			arr := arrayOf(a[0])
			start := int(num(a[1]))
			lo, hi := max(start, 0), min(start+int(num(a[2])), len(arr)) // the range within the array's bounds
			if lo >= hi {
				return expr.Array{}
			}
			return append(expr.Array{}, arr[lo:hi]...)
		},
		"Random Value In Array": func(_ Event, a []expr.Value) expr.Value {
			if arr := arrayOf(a[0]); len(arr) > 0 {
				return arr[rand.IntN(len(arr))]
			}
			return nil
		},
		"Current Array Element": func(ev Event, _ []expr.Value) expr.Value { return ev.Elem },
		"Current Array Index":   func(ev Event, _ []expr.Value) expr.Value { return float64(ev.Index) },

		// strings
		"String":               formatString,
		"Hero Icon String":     func(Event, []expr.Value) expr.Value { return "" },
		"Ability Icon String":  func(Event, []expr.Value) expr.Value { return "" },
		"Icon String":          func(Event, []expr.Value) expr.Value { return "" },
		"Input Binding String": func(ev Event, a []expr.Value) expr.Value { return "[" + memberName(ev, a[0]) + "]" },
		"String Length": func(_ Event, a []expr.Value) expr.Value {
			s, _ := a[0].(string) // "or 0 if the value is not a string"
			return float64(len([]rune(s)))
		},
		"String Contains": func(_ Event, a []expr.Value) expr.Value {
			return strings.Contains(textOf(a[0]), textOf(a[1]))
		},
		"Char In String": func(_ Event, a []expr.Value) expr.Value {
			r, i := []rune(textOf(a[0])), int(num(a[1]))
			if i < 0 || i >= len(r) {
				return ""
			}
			return string(r[i])
		},
		"String Slice": func(_ Event, a []expr.Value) expr.Value {
			r := []rune(textOf(a[0]))
			start, n := max(int(num(a[1])), 0), int(num(a[2]))
			if start >= len(r) || n <= 0 {
				return ""
			}
			return string(r[start:min(start+n, len(r))])
		},

		// players and the match
		"Position Of":         playerVec(func(w World, p uint32) expr.Vec3 { return w.Position(p) }),
		"Eye Position":        playerVec(func(w World, p uint32) expr.Vec3 { return w.EyePosition(p) }),
		"Facing Direction Of": playerVec(func(w World, p uint32) expr.Vec3 { return w.Facing(p) }),
		"Velocity Of":         playerVec(func(w World, p uint32) expr.Vec3 { return w.Velocity(p) }),
		"Speed Of":            worldNumber(func(w World, p uint32) float64 { return vlen(w.Velocity(p)) }),
		"Vertical Speed Of":   worldNumber(func(w World, p uint32) float64 { return w.Velocity(p).Y }),
		"Altitude Of": worldNumber(func(w World, p uint32) float64 {
			at := w.Position(p)
			if hit, _, ok := w.RayCast(at, vadd(at, expr.Vec3{Y: -1000})); ok {
				return at.Y - hit.Y
			}
			return 0
		}),
		"Horizontal Facing Angle Of": worldNumber(func(w World, p uint32) float64 { return horizontalAngle(w.Facing(p)) }),
		"Vertical Facing Angle Of":   worldNumber(func(w World, p uint32) float64 { return verticalAngle(w.Facing(p)) }),
		"Speed Of In Direction": func(ev Event, a []expr.Value) expr.Value {
			w := world(ev)
			if w == nil {
				return 0.0
			}
			return expr.F32(vdot(w.Velocity(entity(a[0])), vnorm(vecOf(ev, a[1]))))
		},
		"Is On Ground": worldBool(func(w World, p uint32) bool { return w.OnGround(p) }),
		"Is In Air":    worldBool(func(w World, p uint32) bool { return !w.OnGround(p) }),
		"Is Crouching": worldBool(func(w World, p uint32) bool { return w.Crouching(p) }),
		"Is Dummy Bot": worldBool(func(w World, p uint32) bool { return w.IsBot(p) }),
		"Max Health":   worldNumber(func(w World, p uint32) float64 { return w.MaxHealth(p) }),
		"Is Dead": func(ev Event, a []expr.Value) expr.Value {
			p := entity(a[0])
			return ev.Match != nil && ev.Match.Spawned(p) && !ev.Match.Alive(p)
		},
		"Normalized Health": func(ev Event, a []expr.Value) expr.Value {
			w, p := world(ev), entity(a[0])
			if w == nil || ev.Match == nil || w.MaxHealth(p) <= 0 {
				return 0.0
			}
			return expr.F32(ev.Match.Health(p) / w.MaxHealth(p))
		},
		"Entity Exists": func(ev Event, a []expr.Value) expr.Value {
			p := entity(a[0])
			for _, q := range ev.Players {
				if q == p {
					return true
				}
			}
			return false
		},
		"Slot Of": func(ev Event, a []expr.Value) expr.Value {
			if ev.Match == nil {
				return 0.0
			}
			return float64(ev.Match.Slot(entity(a[0])))
		},
		"Players In Slot": func(ev Event, a []expr.Value) expr.Value {
			slot := int(num(a[0]))
			out := players(ev, a[1], func(p uint32) bool { return ev.Match != nil && ev.Match.Slot(p) == slot })
			switch len(out) {
			case 1:
				return out[0]
			case 0:
				// an empty slot is Null, for All Teams too: scripts test "Players In Slot(s, All Teams) == Null" before Create
				// Dummy Bot (Taw's parkour editor's SetupCheckpoint, its "Handle player leaving"). HYPOTHESIS from that use: the
				// catalogue says only "the player or array of players in the slot".
				return expr.Entity{}
			}
			return out
		},
		"All Living Players": func(ev Event, a []expr.Value) expr.Value { return players(ev, a[0], alive(ev)) },
		"All Dead Players": func(ev Event, a []expr.Value) expr.Value {
			return players(ev, a[0], func(p uint32) bool { return ev.Match != nil && !ev.Match.Alive(p) })
		},
		"Number Of Players":        func(ev Event, a []expr.Value) expr.Value { return float64(len(players(ev, a[0], nil))) },
		"Number Of Living Players": func(ev Event, a []expr.Value) expr.Value { return float64(len(players(ev, a[0], alive(ev)))) },
		"Number Of Dead Players": func(ev Event, a []expr.Value) expr.Value {
			return float64(len(players(ev, a[0], func(p uint32) bool { return ev.Match != nil && !ev.Match.Alive(p) })))
		},
		"Number Of Heroes": func(ev Event, a []expr.Value) expr.Value {
			h, _ := a[0].(expr.Asset)
			return float64(len(players(ev, a[1], func(p uint32) bool { return ev.Match != nil && ev.Match.Hero(p) == h.GUID })))
		},
		"Is Hero Being Played": func(ev Event, a []expr.Value) expr.Value {
			h, _ := a[0].(expr.Asset)
			return len(players(ev, a[1], func(p uint32) bool { return ev.Match != nil && ev.Match.Hero(p) == h.GUID })) > 0
		},
		"Players Within Radius": func(ev Event, a []expr.Value) expr.Value {
			at, r := vecOf(ev, a[0]), num(a[1])
			return playersOn(ev, a[2], func(p uint32) bool {
				return alive(ev)(p) && vlen(vsub(vecOf(ev, expr.Entity{ID: p}), at)) <= r
			}, onTeamIndex)
		},
		"Closest Player To":    func(ev Event, a []expr.Value) expr.Value { return closest(ev, a, false) },
		"Farthest Player From": func(ev Event, a []expr.Value) expr.Value { return closest(ev, a, true) },
		"Opposite Team Of": func(ev Event, a []expr.Value) expr.Value {
			if t, ok := ev.Match.(interface{ OppositeTeam(uint64) uint64 }); ok {
				team, _ := a[0].(expr.Asset)
				return expr.Asset{GUID: t.OppositeTeam(team.GUID)}
			}
			return expr.Asset{}
		},
		"Ray Cast Hit Position": func(ev Event, a []expr.Value) expr.Value { hit, _, _ := rayCast(ev, a); return hit },
		"Ray Cast Hit Normal": func(ev Event, a []expr.Value) expr.Value {
			_, n, ok := rayCast(ev, a)
			if !ok { // "from End Pos to Start Pos if no hit occurs"
				return f32vec(vnorm(vsub(castPoint(ev, a[0]), castPoint(ev, a[1]))))
			}
			return n
		},
		"Ray Cast Hit Player": func(Event, []expr.Value) expr.Value { return expr.Entity{} },
		"Is In Line of Sight": func(ev Event, a []expr.Value) expr.Value {
			_, _, hit := rayCast(ev, a[:2])
			return !hit
		},
		"Is In View Angle": func(ev Event, a []expr.Value) expr.Value {
			w, p := world(ev), entity(a[0])
			if w == nil {
				return false
			}
			to := vnorm(vsub(vecOf(ev, a[1]), w.EyePosition(p)))
			return math.Acos(math.Max(-1, math.Min(1, vdot(to, w.Facing(p)))))*deg <= num(a[2])/2
		},
		"Nearest Walkable Position": func(ev Event, a []expr.Value) expr.Value {
			at := vecOf(ev, a[0])
			if w := world(ev); w != nil {
				if hit, _, ok := w.RayCast(vadd(at, expr.Vec3{Y: 2}), vadd(at, expr.Vec3{Y: -100})); ok {
					return hit
				}
			}
			return at
		},
		"Player Closest To Reticle": func(ev Event, a []expr.Value) expr.Value {
			w, p := world(ev), entity(a[0])
			var best expr.Value = expr.Entity{}
			if w == nil {
				return best
			}
			bestA := math.Inf(1)
			for _, q := range players(ev, a[1], alive(ev)) {
				if entity(q) == p {
					continue
				}
				d := vnorm(vsub(w.EyePosition(entity(q)), w.EyePosition(p)))
				if ang := math.Acos(math.Max(-1, math.Min(1, vdot(d, w.Facing(p))))); ang < bestA {
					best, bestA = q, ang
				}
			}
			return best
		},

		"Throttle Of":          playerVec(func(w World, p uint32) expr.Vec3 { return w.Throttle(p) }),
		"Horizontal Speed Of":  worldNumber(func(w World, p uint32) float64 { v := w.Velocity(p); return math.Hypot(v.X, v.Z) }),
		"Is Moving":            worldBool(func(w World, p uint32) bool { return vlen(w.Velocity(p)) > 0.1 }),
		"Is Firing Primary":    buttonValue("Primary Fire"),
		"Is Firing Secondary":  buttonValue("Secondary Fire"),
		"Is Meleeing":          buttonValue("Melee"),
		"Is Reloading":         buttonValue("Reload"),
		"Is Assembling Heroes": phaseIs(1),
		"Is In Setup":          phaseIs(2),
		"Is Game In Progress":  phaseIs(3),
		"Total Time Elapsed": func(ev Event, _ []expr.Value) expr.Value {
			if w := world(ev); w != nil {
				return expr.F32(w.Seconds())
			}
			return 0.0
		},
		"Score Of": func(ev Event, a []expr.Value) expr.Value {
			if ev.X == nil {
				return 0.0
			}
			return ev.X.scores[entity(a[0])]
		},
		"Team Score": func(ev Event, a []expr.Value) expr.Value {
			if teams := teamsOf(ev, a[0]); ev.X != nil && len(teams) == 1 {
				return ev.X.teamScores[teams[0]]
			}
			return 0.0
		},
		"All Tank Heroes":    roleHeroes("Tank"),
		"All Damage Heroes":  roleHeroes("Damage"),
		"All Support Heroes": roleHeroes("Support"),
		// HYPOTHESIS: off the ground beside a near-upright surface within 0.8 m at the waist (stock asks the mover's wall state)
		"Is On Wall": worldBool(func(w World, p uint32) bool {
			if w.OnGround(p) {
				return false
			}
			at := vadd(w.Position(p), expr.Vec3{Y: 1})
			for i := 0; i < 8; i++ {
				a := float64(i) * math.Pi / 4
				if _, n, ok := w.RayCast(at, vadd(at, expr.Vec3{X: 0.8 * math.Cos(a), Z: 0.8 * math.Sin(a)})); ok && math.Abs(n.Y) < 0.35 {
					return true
				}
			}
			return false
		}),
		"Objective Position": func(ev Event, a []expr.Value) expr.Value {
			if o, ok := ev.Match.(interface {
				ObjectivePosition(int) (expr.Vec3, bool)
			}); ok {
				if at, ok := o.ObjectivePosition(int(num(a[0]))); ok {
					return at
				}
			}
			return nil
		},
		"Is Communicating Any Spray": communicating("Spray"),
		// HYPOTHESIS: on the ground and still (the catalogue: "whether a player is standing")
		"Is Standing": worldBool(func(w World, p uint32) bool { return w.OnGround(p) && vlen(w.Velocity(p)) <= 0.1 }),
		"Max Health Of Type": func(ev Event, a []expr.Value) expr.Value {
			if h, ok := ev.Match.(interface {
				HealthOfType(uint32, string, bool) float64
			}); ok {
				return h.HealthOfType(entity(a[0]), memberName(ev, a[1]), true)
			}
			return 0.0
		},
		"Number Of Eliminations": func(ev Event, a []expr.Value) expr.Value { return playerStat(ev, entity(a[0]), "Eliminations") },
		"Number Of Final Blows":  func(ev Event, a []expr.Value) expr.Value { return playerStat(ev, entity(a[0]), "Final Blows") },
		"Number Of Deaths":       func(ev Event, a []expr.Value) expr.Value { return playerStat(ev, entity(a[0]), "Deaths") },
		"Player Stat":            func(ev Event, a []expr.Value) expr.Value { return playerStat(ev, entity(a[0]), memberName(ev, a[1])) },
		"Number Of Slots": func(ev Event, a []expr.Value) expr.Value {
			if s, ok := ev.Match.(interface{ Slots(uint64) int }); ok {
				team, _ := a[0].(expr.Asset)
				return float64(s.Slots(team.GUID))
			}
			return 0.0
		},
		"String Replace": func(_ Event, a []expr.Value) expr.Value {
			s, from, to := textOf(a[0]), textOf(a[1]), textOf(a[2])
			return boundedReplaceAll(s, from, to, maxStringBytes)
		},
		"Objective Index": func(ev Event, _ []expr.Value) expr.Value {
			if o, ok := ev.Match.(interface{ ObjectiveIndex() int }); ok {
				return float64(o.ObjectiveIndex())
			}
			return 0.0
		},
		"Is On Objective": func(ev Event, a []expr.Value) expr.Value {
			o, ok := ev.Match.(interface{ OnObjective(uint32) bool })
			return ok && o.OnObjective(entity(a[0]))
		},
		"Payload Position": func(ev Event, _ []expr.Value) expr.Value {
			if p, ok := ev.Match.(interface {
				Payload() (expr.Vec3, float64, bool)
			}); ok {
				if at, _, ok := p.Payload(); ok {
					return at
				}
			}
			return nil
		},
		"Payload Progress Percentage": func(ev Event, _ []expr.Value) expr.Value {
			if p, ok := ev.Match.(interface {
				Payload() (expr.Vec3, float64, bool)
			}); ok {
				_, pct, _ := p.Payload()
				return pct
			}
			return 0.0
		},
		// shortcut: the capture points' progress and the Control round's scoring team are not read from the mode; 0 / Null
		"Point Capture Percentage":  func(Event, []expr.Value) expr.Value { return 0.0 },
		"Control Mode Scoring Team": func(Event, []expr.Value) expr.Value { return nil },
		"Event Direction": func(ev Event, _ []expr.Value) expr.Value {
			if d, ok := ev.Match.(interface {
				EventDirection(uint32, uint32) expr.Vec3
			}); ok {
				return d.EventDirection(ev.Attacker, ev.Victim)
			}
			return expr.Vec3{}
		},
		"Match Round": func(ev Event, _ []expr.Value) expr.Value {
			if r, ok := ev.Match.(interface{ Round() int }); ok {
				return float64(r.Round())
			}
			return 1.0
		},
		"Is Team On Offense": teamSide(true),
		"Is Team On Defense": teamSide(false),
		"Player Hero Stat": func(ev Event, a []expr.Value) expr.Value {
			hero, _ := a[1].(expr.Asset)
			if s, ok := ev.Match.(interface {
				HeroStat(uint32, uint64, string) float64
			}); ok {
				return s.HeroStat(entity(a[0]), hero.GUID, memberName(ev, a[2]))
			}
			return 0.0
		},
		"String Split": func(_ Event, a []expr.Value) expr.Value {
			parts := strings.SplitN(textOf(a[0]), textOf(a[1]), maxArray+1)
			if len(parts) > maxArray {
				parts = parts[:maxArray]
			}
			out := make(expr.Array, 0, len(parts))
			for _, part := range parts {
				out = append(out, clampString(part))
			}
			return out
		},
		// shortcut: no Capture The Flag carrier or Control scoring share is read from the mode; Null / 0
		"Player Carrying Flag":            func(Event, []expr.Value) expr.Value { return nil },
		"Control Mode Scoring Percentage": func(Event, []expr.Value) expr.Value { return 0.0 },
		"Is Portrait On Fire": func(ev Event, a []expr.Value) expr.Value {
			f, ok := ev.Match.(interface{ PortraitOnFire(uint32) bool })
			return ok && f.PortraitOnFire(entity(a[0]))
		},
		"Number Of Players On Objective": func(ev Event, a []expr.Value) expr.Value {
			if o, ok := ev.Match.(interface{ OnObjectiveCount(uint64) int }); ok {
				team, _ := a[0].(expr.Asset)
				return float64(o.OnObjectiveCount(team.GUID))
			}
			return 0.0
		},
		// HYPOTHESIS: an objective is complete once the mode plays a later one (Assault's A while B is played)
		"Is Objective Complete": func(ev Event, a []expr.Value) expr.Value {
			o, ok := ev.Match.(interface{ ObjectiveIndex() int })
			return ok && int(num(a[0])) < o.ObjectiveIndex()
		},
		"Index Of String Char": func(_ Event, a []expr.Value) expr.Value {
			s, c := []rune(textOf(a[0])), []rune(textOf(a[1]))
			for i := range s {
				if len(c) > 0 && s[i] == c[0] {
					return float64(i)
				}
			}
			return -1.0
		},
		"Ability Charge":                  abilityValue("charge"),
		"Ability Resource":                abilityValue("resource"),
		"Is Communicating Any":            communicating(""),
		"Is Communicating Any Emote":      communicating("Emote"),
		"Is Communicating Any Voice line": communicating("Voice Line"),
		"Is Communicating": func(ev Event, a []expr.Value) expr.Value {
			kind, name := "Callout", memberName(ev, a[1])
			switch {
			case strings.HasPrefix(name, "Emote"):
				kind = "Emote"
			case strings.HasPrefix(name, "Voice Line"):
				kind = "Voice Line"
			}
			return communicating(kind)(ev, a)
		},
		"Health Of Type": func(ev Event, a []expr.Value) expr.Value {
			if h, ok := ev.Match.(interface {
				HealthOfType(uint32, string, bool) float64
			}); ok {
				return h.HealthOfType(entity(a[0]), memberName(ev, a[1]), false)
			}
			return 0.0
		},
		"Spawn Points": func(ev Event, a []expr.Value) expr.Value {
			out := expr.Array{}
			if sp, ok := ev.Match.(interface{ SpawnPoints(uint64) []expr.Vec3 }); ok {
				team, _ := a[0].(expr.Asset)
				for _, v := range sp.SpawnPoints(team.GUID) {
					out = append(out, v)
				}
			}
			return out
		},
		// shortcut: no hero's alternate form or Echo's duplicate is tracked; false / Null until one is
		"Is In Alternate Form":  func(Event, []expr.Value) expr.Value { return false },
		"Is Duplicating":        func(Event, []expr.Value) expr.Value { return false },
		"Hero Being Duplicated": func(Event, []expr.Value) expr.Value { return nil },
		// HYPOTHESIS: in the air and rising (the catalogue: "whether the player is jumping")
		"Is Jumping": worldBool(func(w World, p uint32) bool { return !w.OnGround(p) && w.Velocity(p).Y > 0.5 }),
		// a custom game waits for its players until it starts: the assemble phase (HYPOTHESIS: stock's own waiting state)
		"Is Waiting For Players": phaseIs(0),
		"Is Match Complete":      phaseIs(4),
		"Players in View Angle": func(ev Event, a []expr.Value) expr.Value {
			w, p := world(ev), entity(a[0])
			if w == nil {
				return expr.Array{}
			}
			return players(ev, a[1], func(q uint32) bool {
				if q == p || !alive(ev)(q) {
					return false
				}
				to := vnorm(vsub(w.EyePosition(q), w.EyePosition(p)))
				return math.Acos(math.Max(-1, math.Min(1, vdot(to, w.Facing(p)))))*deg <= num(a[2])/2
			})
		},
		"All Heroes": func(ev Event, _ []expr.Value) expr.Value {
			out := expr.Array{}
			if ev.Match != nil {
				for _, h := range ev.Match.AllowedHeroes(ev.Match.Host()) {
					out = append(out, expr.Asset{GUID: h})
				}
			}
			return out
		},
		"Last Created Entity":          lastMade(madeEntity),
		"Last Text ID":                 lastMade(madeText),
		"Last Created Health Pool":     lastMade(madeHealthPool),
		"Last Damage Over Time ID":     lastMade(madeDamageOverTime),
		"Last Heal Over Time ID":       lastMade(madeHealOverTime),
		"Last Damage Modification ID":  lastMade(madeDamageMod),
		"Last Healing Modification ID": lastMade(madeHealingMod),
		"Last Assist ID":               lastID,
		"Event Ability":                eventField(func(ev Event) expr.Value { return expr.Asset{GUID: ev.Ability} }),
		"Event Was Environment":        func(ev Event, _ []expr.Value) expr.Value { return ev.Attacker == 0 },
		"Has Status":                   hasStatus,
		"Is In Spawn Room":             worldBool(func(w World, p uint32) bool { return w.InSpawnRoom(p) }),
		"Ability Cooldown": func(ev Event, a []expr.Value) expr.Value {
			w := world(ev)
			b, _ := a[1].(expr.Asset)
			if w == nil {
				return 0.0
			}
			return expr.F32(w.AbilityCooldown(entity(a[0]), b.GUID))
		},
		"Ammo":     ammo(false),
		"Max Ammo": ammo(true),
		"Weapon": func(ev Event, a []expr.Value) expr.Value {
			if w := world(ev); w != nil {
				return expr.F32(w.Weapon(entity(a[0])))
			}
			return 0.0
		},
		// Current Map / Current Game Mode and Map(X) / Game Mode(X) as names (bind: mapOrMode). shortcut: the client's values are
		// the map and mode records (0x1B4A: GetMap 0x6937, GetGameMode 0x6C36, Map / Game Mode = their literal input), which only
		// equality needs here; send the GUIDs when a script shows one to the client.
		"Current Map": func(ev Event, _ []expr.Value) expr.Value {
			if w := world(ev); w != nil {
				return w.MapName()
			}
			return ""
		},
		"Current Game Mode": func(ev Event, _ []expr.Value) expr.Value {
			if w := world(ev); w != nil {
				return w.ModeName()
			}
			return ""
		},
		"Custom Color": customColor,
		"Match Time": func(ev Event, _ []expr.Value) expr.Value {
			if w := world(ev); w != nil {
				return expr.F32(w.MatchTime())
			}
			return 0.0
		},
		"Entity Count": func(ev Event, _ []expr.Value) expr.Value { return float64(ev.X.madeCount(madeEntity)) },
		"Text Count":   func(ev Event, _ []expr.Value) expr.Value { return float64(ev.X.madeCount(madeText)) },
		"Damage Over Time Count": func(ev Event, _ []expr.Value) expr.Value {
			return float64(ev.X.madeCount(madeDamageOverTime))
		},
		"Heal Over Time Count": func(ev Event, _ []expr.Value) expr.Value { return float64(ev.X.madeCount(madeHealOverTime)) },
		"Damage Modification Count": func(ev Event, _ []expr.Value) expr.Value {
			return float64(ev.X.madeCount(madeDamageMod))
		},
		"Healing Modification Count": func(ev Event, _ []expr.Value) expr.Value {
			return float64(ev.X.madeCount(madeHealingMod))
		},
		"Assist Count": func(Event, []expr.Value) expr.Value { return 0.0 }, // shortcut: as Last Assist ID, no assist is kept
		"All Players On Objective": func(ev Event, a []expr.Value) expr.Value {
			return players(ev, a[0], onObjective(ev, true))
		},
		"All Players Not On Objective": func(ev Event, a []expr.Value) expr.Value {
			return players(ev, a[0], onObjective(ev, false))
		},
		// shortcut: the match tells no control point lock or Capture The Flag state: unlocked, no flag; upgrade from the mode's
		// graph state when a script needs them
		"Is Control Mode Point Locked": func(Event, []expr.Value) expr.Value { return false },
		"Flag Position":                func(Event, []expr.Value) expr.Value { return expr.Vec3{} },
		"Is Flag At Base":              func(Event, []expr.Value) expr.Value { return false },
		"Is Flag Being Carried":        func(Event, []expr.Value) expr.Value { return false },
		"Is CTF Mode In Sudden Death":  func(Event, []expr.Value) expr.Value { return false },
		// the server keeps no load figure: 0 (shortcut: scripts that throttle on it never throttle; upgrade with a measure of
		// the match's update time)
		"Server Load":         func(Event, []expr.Value) expr.Value { return 0.0 },
		"Server Load Average": func(Event, []expr.Value) expr.Value { return 0.0 },
		"Server Load Peak":    func(Event, []expr.Value) expr.Value { return 0.0 },
		"Local Player":        func(Event, []expr.Value) expr.Value { return expr.Entity{} },

		// the event's own values (Player Dealt Damage, Died, Dealt Healing...)
		"Attacker":               eventField(func(ev Event) expr.Value { return expr.Entity{ID: ev.Attacker} }),
		"Victim":                 eventField(func(ev Event) expr.Value { return expr.Entity{ID: ev.Victim} }),
		"Healer":                 eventField(func(ev Event) expr.Value { return expr.Entity{ID: ev.Attacker} }),
		"Healee":                 eventField(func(ev Event) expr.Value { return expr.Entity{ID: ev.Victim} }),
		"Event Damage":           eventField(func(ev Event) expr.Value { return expr.F32(ev.Amount) }),
		"Event Healing":          eventField(func(ev Event) expr.Value { return expr.F32(ev.Amount) }),
		"Event Was Critical Hit": eventField(func(ev Event) expr.Value { return ev.Critical }),
		"Event Was Health Pack":  eventField(func(Event) expr.Value { return false }),

		// workshop settings: the default (argument 2) until the lobby imports the values
		"Workshop Setting Integer": setting("integer"),
		"Workshop Setting Real":    setting("real"),
		"Workshop Setting Toggle":  setting("toggle"),
		"Workshop Setting Hero":    setting("hero"), // the default (a[2]); shortcut: a settings line naming a hero is not read
		"Workshop Setting Combo":   setting("combo"),
	} {
		builtins[name] = f
	}
	for name, f := range map[string]lazyFunc{
		"If-Then-Else": func(ev Event, a []Value) expr.Value {
			if expr.Truthy(a[0].Eval(ev)) {
				return a[1].Eval(ev)
			}
			return a[2].Eval(ev)
		},
		"Filtered Array": func(ev Event, a []Value) expr.Value {
			out := expr.Array{}
			for i, v := range arrayOf(a[0].Eval(ev)) {
				if len(out) >= maxArray {
					break
				}
				if expr.Truthy(a[1].Eval(element(ev, v, i))) {
					out = append(out, clampElem(v))
				}
			}
			return out
		},
		"Mapped Array": func(ev Event, a []Value) expr.Value {
			out := expr.Array{}
			for i, v := range arrayOf(a[0].Eval(ev)) {
				if len(out) >= maxArray {
					break
				}
				out = append(out, clampElem(a[1].Eval(element(ev, v, i))))
			}
			return out
		},
		"Sorted Array": func(ev Event, a []Value) expr.Value {
			arr := append(expr.Array{}, arrayOf(a[0].Eval(ev))...)
			keys := make([]float64, len(arr))
			for i, v := range arr {
				keys[i] = num(a[1].Eval(element(ev, v, i)))
			}
			idx := make([]int, len(arr))
			for i := range idx {
				idx[i] = i
			}
			sort.SliceStable(idx, func(i, j int) bool { return keys[idx[i]] < keys[idx[j]] })
			out := make(expr.Array, len(arr))
			for i, k := range idx {
				out[i] = arr[k]
			}
			return out
		},
		"Is True For Any": func(ev Event, a []Value) expr.Value {
			for i, v := range arrayOf(a[0].Eval(ev)) {
				if expr.Truthy(a[1].Eval(element(ev, v, i))) {
					return true
				}
			}
			return false
		},
		"Is True For All": func(ev Event, a []Value) expr.Value {
			for i, v := range arrayOf(a[0].Eval(ev)) {
				if !expr.Truthy(a[1].Eval(element(ev, v, i))) {
					return false
				}
			}
			return true
		},
		"Array": func(ev Event, a []Value) expr.Value {
			out := expr.Array{}
			for _, v := range a {
				if len(out) >= maxArray {
					break
				}
				out = append(out, clampElem(v.Eval(ev)))
			}
			return out
		},
	} {
		lazyBuiltins[name] = f
	}
}

// element is ev with the current array element and index of a Filtered/Sorted/Mapped Array or Is True For Any/All.
func element(ev Event, v expr.Value, i int) Event {
	ev.Elem, ev.Index = v, i
	return ev
}

func contains(arr expr.Array, v expr.Value) bool {
	for _, x := range arr {
		if expr.Equal(x, v) {
			return true
		}
	}
	return false
}

// mod is the Workshop's modulo: the remainder takes the sign of the dividend (0 for a zero divisor).
func mod(x, y float64) float64 {
	if y == 0 {
		return 0
	}
	return math.Mod(x, y)
}

// nullAsZero is a value as a comparison and arith take it: Null is "Equivalent to the real number 0 for the purposes of comparison"
// (the client's text; graph 0x1B4A's Null 0x4E63 is the int 0, where the executor's Null is the null entity).
func nullAsZero(v expr.Value) expr.Value {
	if v == (expr.Entity{}) {
		return 0.0
	}
	return v
}

// castPoint is a ray cast's or line of sight's point: "If a Player is provided, a position 2 meters above the Player's
// feet is used" (the client's text).
func castPoint(ev Event, v expr.Value) expr.Vec3 {
	p := vecOf(ev, v)
	if arr, ok := v.(expr.Array); ok && len(arr) > 0 {
		v = arr[0]
	}
	if e, ok := v.(expr.Entity); ok && expr.ValidEntity(e.ID) && world(ev) != nil {
		p.Y += 2
	}
	return p
}

// wrapAngle is an angle in degrees wrapped to [-180, 180). Not mod: its remainder keeps the dividend's sign, so a difference
// below -180 stayed below it (Angle Difference(170, -170) was -340, not 20).
func wrapAngle(d float64) float64 { return d - 360*math.Floor((d+180)/360) }

// power is Raise To Power: 0 for a negative base (the client's text, 0DE000000000C415).
func power(x, y float64) float64 {
	if x < 0 {
		return 0
	}
	return math.Pow(x, y)
}

var (
	escapeFormatBraces  = strings.NewReplacer("{{", "\x00", "}}", "\x01")
	restoreFormatBraces = strings.NewReplacer("\x00", "{", "\x01", "}")
)

// maxText is the most bytes a text made by a script holds (maxStringBytes); a longer one keeps its start on a UTF-8 rune boundary.
const maxText = maxStringBytes

// formatString is String / Custom String: the text with {0} {1} {2} replaced by the other arguments.
func formatString(ev Event, a []expr.Value) expr.Value {
	s, _ := a[0].(string)
	// "To bypass this replacement and actually display a number surrounded by curly braces, use double curly braces."
	s = escapeFormatBraces.Replace(clampString(s))
	for i, v := range a[1:] {
		s = boundedReplaceAll(s, fmt.Sprintf("{%d}", i), textOfIn(ev, v), maxStringBytes)
	}
	return clampString(restoreFormatBraces.Replace(s))
}

// localWorld is World Vector Of (world true) / Local Vector Of: the vector a[0] in the frame of player a[1]'s horizontal
// facing (Left, Up, Forward), with its position when a[2] is "Rotation And Translation".
func localWorld(ev Event, a []expr.Value, toWorld bool) expr.Value {
	w, p := world(ev), entity(a[1])
	v := vecOf(ev, a[0])
	if w == nil {
		return v
	}
	f := w.Facing(p)
	f.Y = 0
	f = vnorm(f)
	if f == (expr.Vec3{}) {
		f = expr.Vec3{Z: 1}
	}
	up := expr.Vec3{Y: 1}
	left := vcross(up, f)
	translate := memberName(ev, a[2]) == "Rotation And Translation"
	if toWorld {
		out := vadd(vadd(vscale(left, v.X), vscale(up, v.Y)), vscale(f, v.Z))
		if translate {
			out = vadd(out, w.Position(p))
		}
		return f32vec(out)
	}
	if translate {
		v = vsub(v, w.Position(p))
	}
	return f32vec(expr.Vec3{X: vdot(v, left), Y: vdot(v, up), Z: vdot(v, f)})
}

// ammo is Ammo / Max Ammo: the weapon graph's clip variable (the instance variable Set Ammo's message 0x13CC writes, var 53;
// Set Max Ammo's 0x13CD, var 198: MEASURED over the 28 weapon graphs that take them). The weapon argument is not applied: the
// body's first weapon graph answers (HYPOTHESIS for the second weapon of a hero that has two).
func ammo(max bool) valueFunc {
	return func(ev Event, a []expr.Value) expr.Value {
		if w := world(ev); w != nil {
			if v, ok := w.Ammo(entity(a[0]), max); ok {
				return v
			}
		}
		return 0.0
	}
}

// customColor is Custom Color(r, g, b, a) as the colour value (type 9) the client's 0x7FAB (STUConfigVarColorComp) makes.
// Sent as that call it only worked where a graph resolves the copy for its consumer; Create Icon's m_color reads #21825 plain
// and drew an empty icon (live 2026-11-10). As an int the parameter read's clamp (no bounds: 0..0) made it 0, transparent.
func customColor(_ Event, a []expr.Value) expr.Value {
	var packed uint32
	for i, v := range a[:4] {
		packed |= uint32(uint8(math.Max(0, math.Min(255, expr.Float(v))))) << (8 * i)
	}
	return expr.Color(packed)
}
