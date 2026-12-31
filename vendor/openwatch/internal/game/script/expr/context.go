// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/roles"
)

// Config is a config var of the graph data: {"$": class, ...}.
type Config = data.Object

// VarRef names a variable: its scope (InstanceScope or EntityScope) and id.
type VarRef struct{ Scope, ID int }

// Priority is a StackPriority: its level and the flag that puts a new entry above the entries of the same level.
type Priority struct {
	Level float64
	Above bool
}

// Rand is the random source the random opcodes use. Tests give a fixed one.
type Rand interface {
	// IntRange is a random integer in [lo, hi].
	IntRange(lo, hi int) int
	// FloatRange is a random float in [a, b].
	FloatRange(a, b float64) float64
}

type pcgRand struct{ r *rand.Rand }

// NewRand is a Rand over a PCG generator with the given seed.
func NewRand(seed uint64) Rand { return pcgRand{rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15))} }

func (p pcgRand) IntRange(lo, hi int) int { return lo + p.r.IntN(hi-lo+1) }

func (p pcgRand) FloatRange(a, b float64) float64 { return a + (b-a)*p.r.Float64() }

// sharedRand is the game's script random source: ONE stream that every script of a game draws from, in draw order. The
// client's statescript random (float, int, used by the random config vars / and the
// expression VM) takes the thread's generator:
// an SFMT-19937 (seed = init_gen_rand 0x6c078965, parity {1,0,0,0x13c9e684}; refill = 624
// words, read from the top down). There is no stream per instance or entity, and the seed is not shared: each generator is
// seeded by the high 16 bits of a process LCG started from time(NULL), so no draw can agree with a server and
// nothing is put on the wire. The server keeps the shape (one stream per match, the stock mapping of a 32-bit draw) over a
// PCG; the generator itself cannot matter. Safe for concurrent use.
type sharedRand struct {
	mu sync.Mutex
	r  *rand.Rand
}

// NewSharedRand is the one random stream of a game's scripts, seeded with seed (see sharedRand).
func NewSharedRand(seed uint64) Rand {
	return &sharedRand{r: rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15))}
}

func (s *sharedRand) draw() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.r.Uint32()
}

// IntRange is lo + draw % (hi-lo+1) (: the remainder of a 32-bit draw by the span plus one; a span of 0xFFFFFFFF
// takes the draw whole).
func (s *sharedRand) IntRange(lo, hi int) int {
	span := uint64(hi - lo)
	d := uint64(s.draw())
	if span >= 0xFFFFFFFF {
		return lo + int(d)
	}
	return lo + int(d%(span+1))
}

// FloatRange is a + (b-a)*draw*2^-32 in single precision (scales the draw by 0x2F800000; then
func (s *sharedRand) FloatRange(a, b float64) float64 {
	u := float32(s.draw()) * float32(1.0/4294967296.0)
	return float64(u*(float32(b)-float32(a)) + float32(a))
}

// Warner writes a line the first time a key is seen; the lines are about what the server does not model. Each line ends
// with where it was written, " (at match C63F, player \"Name\", frame 1234, entity 0000ABCD, graph 0BA8, node 12)": the
// owner's part (Owner), the entity, and the graph and node of a Warner made by At, whose lines are once per key and graph.
type Warner struct {
	mu   sync.Mutex // guards seen
	seen map[string]bool
	Log  func(format string, args ...any) // nil: nothing is written
	// Owner names whose script writes, read when a line is written: "match C63F, player \"Name\", frame 1234" (nil: none).
	Owner func() string
	// Entity is the entity whose script writes (0: the lines name the entity of At, or none).
	Entity uint32

	root   *Warner // the Warner that keeps the keys and writes the lines (nil: this one)
	at     bool    // the lines name entity, graph and node
	entity uint32
	graph  int
	node   int // -1: none
}

// At is a Warner whose lines name the entity, graph and node (node -1: none) they were written at, and whose keys are
// told apart by graph, so that each graph warns once of a kind.
func (w *Warner) At(entity uint32, graph, node int) *Warner {
	if w == nil {
		return nil
	}
	root := w
	if w.root != nil {
		root = w.root
	}
	return &Warner{root: root, at: true, entity: entity, graph: graph, node: node}
}

// Once logs the line unless the key was seen before.
func (w *Warner) Once(key, format string, args ...any) {
	if w == nil {
		return
	}
	root := w
	if w.root != nil {
		root = w.root
	}
	if w.at {
		key += "/" + strconv.FormatInt(int64(w.graph), 16)
	}
	root.mu.Lock()
	if root.seen == nil {
		root.seen = map[string]bool{}
	}
	fresh := !root.seen[key]
	root.seen[key] = true
	root.mu.Unlock()
	if fresh && root.Log != nil {
		root.Log("[script] "+format+"%s", append(args, w.site(root))...)
	}
}

// Seen reports whether Once was given key already, for a caller that would build the line's arguments at every read (a nil
// Warner writes nothing: true). A Warner of At, whose keys name the graph, answers false.
func (w *Warner) Seen(key string) bool {
	if w == nil {
		return true
	}
	if w.at {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seen[key]
}

// Every logs the line each time, tagged "[tag]" in place of "[script]": an event the server chose to act on, not a gap it
// warns of once (the "[correct]" lines of an owner corrected for an undecided apply frame), after
// commit 9dc94f71 (expr/context.go).
func (w *Warner) Every(tag, format string, args ...any) {
	if w == nil {
		return
	}
	root := w
	if w.root != nil {
		root = w.root
	}
	if root.Log != nil {
		root.Log("["+tag+"] "+format+"%s", append(args, w.site(root))...)
	}
}

// site is the line's ending that names where it was written ("" when nothing is known).
func (w *Warner) site(root *Warner) string {
	var parts []string
	if root.Owner != nil {
		if o := root.Owner(); o != "" {
			parts = append(parts, o)
		}
	}
	entity := root.Entity
	if w.at && w.entity != 0 {
		entity = w.entity
	}
	if entity != 0 {
		parts = append(parts, fmt.Sprintf("entity %08X", entity))
	}
	if w.at && w.graph >= 0 {
		parts = append(parts, fmt.Sprintf("graph %04X", w.graph))
	}
	if w.at && w.node >= 0 {
		parts = append(parts, "node "+itoa(w.node))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (at " + strings.Join(parts, ", ") + ")"
}

// Context is what an evaluation reads outside its expression: variables, game message parameters, the owner, the
// ruleset, and the config vars the server cannot compute (world queries, UI).
type Context interface {
	Var(scope, id int) Value
	// ProxyVar is a variable of the instance levels steps up the parent chain (a SubScript's parent).
	ProxyVar(levels, scope, id int) Value
	ProxyEntity(levels int) Value
	// Param is a parameter of the game message, CycleIndex candidate, ... being handled.
	Param(id int) Value
	Owner() Value
	// EntityValid reports whether the entity exists as far as the server knows.
	EntityValid(entity uint32) bool
	// Member is entity.#var: another entity's entity-scope variable.
	Member(entity uint32, id int) Value
	Position(entity uint32) Vec3
	// Ruleset is GetGameRulesetValue: the hero's or mode's ruleset value for a key.
	Ruleset(key int) Value
	// WouldStackToTop asks whether an entry of this priority would be the top of the variable now (v nil: no variable).
	WouldStackToTop(v *VarRef, p Priority) bool
	// Native is a config var the server cannot compute (a world query, the UI): its default.
	Native(cfg Config) Value
	Rand() Rand
	Warn() *Warner
	// Names are the version tables' names the evaluator reads (the composition root's NewNames).
	Names() *Names
}

// BaseContext answers like an empty world: no variables, no parameters, no owner. Embed it and override what a
// context knows.
type BaseContext struct {
	R Rand
	W *Warner
	N *Names
}

func (b BaseContext) Var(scope, id int) Value              { return nil }
func (b BaseContext) ProxyVar(levels, scope, id int) Value { return nil }
func (b BaseContext) ProxyEntity(levels int) Value         { return nil }
func (b BaseContext) Param(id int) Value                   { return nil }
func (b BaseContext) Owner() Value                         { return nil }
func (b BaseContext) EntityValid(entity uint32) bool       { return false }
func (b BaseContext) Member(entity uint32, id int) Value   { return nil }
func (b BaseContext) Position(entity uint32) Vec3          { return Vec3{} }
func (b BaseContext) Ruleset(key int) Value                { return nil }

// EntityRulesets is a context that answers the ruleset of another entity: GetGameRulesetValue's fallback when its value read
// a variable of that entity.
type EntityRulesets interface {
	EntityRuleset(entity uint32, key int) Value
}

func (b BaseContext) WouldStackToTop(*VarRef, Priority) bool { return true }
func (b BaseContext) Native(cfg Config) Value                { return b.N.DefaultNative(cfg, b.W) }
func (b BaseContext) Rand() Rand                             { return b.R }
func (b BaseContext) Warn() *Warner                          { return b.W }
func (b BaseContext) Names() *Names                          { return b.N }

// NativeDefaults are the config vars whose evaluator reads the client's own settings or an entity fact the server does
// not keep (the role table's native_default family, each with the client's evaluator), by class: the value of the
// client-constants table's entry the role names, so the server answers what the owning client computes in a normal game.
// They are the answers of the native_default classes of a role table, by class, from a client-constants table:
// a flag is a bool, a word the bool of its low byte (the client's setting byte beside its default), a count an int and
// any other unit a float32 number. A role whose attribute "by" names a field of the config var answers, for that field's
// value k, the constant named with ".k" after its own (byField: the client's evaluator picks a setting by a field).
func NativeDefaults(r *roles.Table, c *clientconst.Table) map[string]Value {
	out := map[string]Value{}
	for _, m := range r.Members("native_default") {
		name := m.Attrs["constant"]
		if by := m.Attrs["by"]; by != "" {
			k := byField{field: by, values: map[int]Value{}}
			for i := 0; ; i++ {
				each := name + "." + strconv.Itoa(i)
				e, ok := c.Entry(each)
				if !ok {
					break
				}
				k.values[i] = constantAnswer(c, each, e)
			}
			if len(k.values) == 0 {
				panic("expr: native_default " + m.Role + " names no client constant " + name + ".0")
			}
			out[m.Class] = k
			continue
		}
		e, ok := c.Entry(name)
		if !ok {
			panic("expr: native_default " + m.Role + " names no client constant " + name)
		}
		out[m.Class] = constantAnswer(c, name, e)
	}
	return out
}

// byField is a native default chosen by a field of the config var: the answers by the field's value.
type byField struct {
	field  string
	values map[int]Value
}

// constantAnswer is a client constant as a native default answers it, typed by its unit.
func constantAnswer(c *clientconst.Table, name string, e clientconst.Entry) Value {
	switch e.Unit {
	case clientconst.UnitFlag:
		return c.Flag(name)
	case clientconst.UnitWord:
		return c.Word(name)&0xFF != 0
	case clientconst.UnitCount: // an enumeration word, typed as the Enumeration constants it is compared with (EnumerationWord)
		return Asset{GUID: uint64(uint32(c.Count(name)))}
	default:
		return F32(c.Number(name))
	}
}

// DefaultNative is what the server answers for a config var it cannot compute. Nil names know no native default (a world
// asked with no instance, as a test does).
func (n *Names) DefaultNative(cfg Config, w *Warner) Value {
	class, _ := cfg["$"].(string)
	if class == "STUConfigVarIsCurrentInstanceOfType" {
		return false // the context has no local view or match instance
	}
	if class == ResourceEntityClass || class == "STUConfigVarGetNumSeenBy" {
		return nil // the client's answer too; only an AI controller's world has another
	}
	if class == "" {
		class = "?"
	}
	// every line below has the key class: once it was given (Seen), a read boxes no arguments for it
	if n == nil {
		if !w.Seen(class) {
			w.Once(class, "config var %s is not computed on the server: null", class)
		}
		return nil
	}
	if v, ok := n.nativeDefault(class); ok {
		k, chosen := v.(byField)
		if !chosen {
			return v
		}
		kind := data.Int(cfg[k.field])
		if answer, ok := k.values[kind]; ok {
			return answer
		}
		if !w.Seen(class) {
			w.Once(class, "config var %s with %s %d has no client constant: null", class, k.field, kind)
		}
		return nil
	}
	if !w.Seen(class) {
		w.Once(class, "config var %s is not computed on the server: null", class)
	}
	return nil
}
