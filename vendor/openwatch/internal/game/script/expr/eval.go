// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"
	"sync"
	"unsafe"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// parts are an expression's opcodes, dynamic vars and float constants.
func parts(cfg Config) (code []int, dynamics []any, floats []any) {
	body := data.Obj(cfg["m_expression"])
	if opcodes := data.Lst(body["m_opcodes"]); len(opcodes) > 0 {
		code = make([]int, len(opcodes))
		for i, v := range opcodes {
			code[i] = data.Int(v)
		}
	}
	return code, data.Lst(body["m_dynamicVars"]), data.Lst(body[stuname.M_floatLiterals])
}

// compiledKey is the member a config var read from the graph data holds its readings in (compile). No field is called this, and a
// config var made in code has none and is read from its fields.
const compiledKey = "\x00c"

// compiled is a config var read once: the graphs do not change, and a tick evaluates a config var thousands of times, each going
// through several string-keyed maps for its class, its opcodes and its tables, and boxing its numbers anew.
type compiled struct {
	class string
	kind  compiledKind
	ref   VarRef   // kindDynamic
	value Value    // kindValue: what it always is
	code  *program // kindExpression
	// onePool is a one-list pool getter (withPoolKind): read once here, as a native is evaluated at every update
	onePool bool
	// fact (an entity fact of entityFacts: its entity field) and resource (evaluateResource's fields) are kindOther's fields read
	// once, as the classes a tick asks the world most read them at every evaluation; they are of the map src alone (fieldsOf)
	fact     *factField
	resource resourceRead
	src      unsafe.Pointer
	shared   any // what OnCompiled made of the config var (CompiledShared)
	// lvalue is Lvalue of the config var, and read the map compile read (lvalueEntry)
	lvalue    VarRef
	hasLvalue bool
	read      unsafe.Pointer
}

// fieldsOf is c when it read the fields of o, nil for another map that holds it: a copy of the config var (withPoolKind's, one
// a caller changes) is read by its fields' names.
func (c *compiled) fieldsOf(o Config) *compiled {
	if mapPointer(o) != c.src {
		return nil
	}
	return c
}

// mapPointer is the map o is: a map value is a pointer, and a copy is another map.
func mapPointer(o Config) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&o)) }

type compiledKind uint8

const (
	kindOther compiledKind = iota
	kindDynamic
	kindValue
	kindExpression
	kindOwner // STUConfigVarGetOwner, the config var a tick evaluates most: evaluateSpecial's first case, without its switch
)

// program is an expression as the vm runs it.
type program struct {
	code    []int
	floats  []Value // F32 of each float constant
	vars    []programVar
	configs []any
	// compiledConfigs is each config's compiled reading (nil: none, read through Evaluate): the graph data's are compiled before the
	// expression that holds them (data.OnShared, members first)
	compiledConfigs []*compiled
}

// programVar is an entry of an expression's dynamic vars.
type programVar struct {
	ref        VarRef
	isDynamic  bool
	identifier Value // its m_identifier
}

func init() { data.OnShared = compileShared }

// OnCompiled, when set, makes what a reader of a config var of the graph data keeps of it (CompiledShared), once the var is
// compiled: the graph data does not change, so a reader that takes the same config var apart at every read takes it apart once.
var OnCompiled func(Config) any

// CompiledShared is what OnCompiled made of a config var of the graph data, nil for any other.
func CompiledShared(o Config) any {
	if c := lvalueEntry(o); c != nil { // compile read o itself: a copy holds the entry of the map it was copied from
		return c.shared
	}
	return nil
}

// compileShared leaves its readings in a config var of the graph data.
func compileShared(o data.Object) {
	class, ok := o["$"].(string)
	if !ok {
		return
	}
	c := compile(class, o)
	o[compiledKey] = c // kindOther too: its class, and that it is none of the others, which a read then skips
	if OnCompiled != nil {
		c.shared = OnCompiled(o)
	}
}

func compile(class string, o Config) *compiled {
	c := &compiled{class: class}
	if class == classDynamic {
		c.kind = kindDynamic
		c.ref, _ = Dynamic(o)
	} else if v, ok := constantValue(class, o); ok {
		c.kind, c.value = kindValue, v
	} else if isExpression(class) {
		c.kind, c.code = kindExpression, programOf(o)
	} else if field, ok := resourceFields[class]; ok {
		c.kind, c.value = kindValue, Asset{data.GUID(o[field])}
	} else if class == "STUConfigVarGetOwner" {
		c.kind = kindOwner
	} else {
		c.onePool = onePoolGetters[class]
		c.resource, c.src = readResource(class, o), mapPointer(o)
		if field, ok := entityFacts[class]; ok {
			c.fact = &factField{value: o[field], read: ReadingOf(o[field])}
		}
	}
	c.lvalue, c.hasLvalue = lvalueOf(o)
	c.read = mapPointer(o)
	return c
}

func programOf(cfg Config) *program {
	code, dynamics, floats := parts(cfg)
	p := &program{code: code, configs: data.Lst(cfg["m_configVars"])}
	for i, item := range p.configs {
		if o, ok := item.(Config); ok {
			if c, ok := o[compiledKey].(*compiled); ok {
				if p.compiledConfigs == nil {
					p.compiledConfigs = make([]*compiled, len(p.configs))
				}
				p.compiledConfigs[i] = c
			}
		}
	}
	if len(floats) > 0 {
		p.floats = make([]Value, len(floats))
		for i, f := range floats {
			p.floats[i] = F32(data.Float(f))
		}
	}
	if len(dynamics) > 0 {
		p.vars = make([]programVar, len(dynamics))
		for i, d := range dynamics {
			p.vars[i].ref, p.vars[i].isDynamic = Dynamic(d)
			p.vars[i].identifier = data.Int(data.Obj(d)["m_identifier"])
		}
	}
	return p
}

// programFor is the expression's program.
func programFor(cfg Config) *program {
	if c, ok := cfg[compiledKey].(*compiled); ok && c.code != nil {
		return c.code
	}
	return programOf(cfg)
}

// Run runs an expression's bytecode. A broken stream or an opcode we do not know gives null, as the client leaves the
// result untouched on an unknown opcode.
func Run(cfg Config, ctx Context) (result Value) {
	return runProgram(programFor(cfg), ctx)
}

// stackRooms are the stacks runProgram's vms start on: a tick runs thousands of expressions, and most stay within one. Each run
// has its room to itself until it ends (a pool, as matches run at the same time), and no value holds on to one: top and pop copy an
// entry out and popN clones.
var stackRooms = sync.Pool{New: func() any { return new([8]Value) }}

func runProgram(p *program, ctx Context) (result Value) {
	room := stackRooms.Get().(*[8]Value)
	defer func() {
		clear(room[:]) // a pooled room keeps nothing a graph's run left alive
		stackRooms.Put(room)
		if r := recover(); r != nil {
			b, ok := r.(broken)
			if !ok {
				panic(r)
			}
			ctx.Warn().Once("broken"+b.msg, "expression %v could not run (%s): null", p.code, b.msg)
			result = nil
		}
	}()
	m := vm{program: p, code: p.code, ctx: ctx, st: room[:0]}
	return m.run()
}

// RunReading is Run that also gives the entity whose variable a member opcode (15/16) read last, 0 when none: the client's
// member of an entity (0x1b80c30) writes the entity's id to the context (+0x230) once its variable store is found, and
// GetGameRulesetValue (0xccfac0) asks that entity's ruleset when the value is null.
func RunReading(cfg Config, ctx Context) (result Value, read uint32) {
	p := programFor(cfg)
	room := stackRooms.Get().(*[8]Value)
	m := &vm{program: p, code: p.code, ctx: ctx, st: room[:0]}
	defer func() {
		clear(room[:])
		stackRooms.Put(room)
		if r := recover(); r != nil {
			if _, ok := r.(broken); !ok {
				panic(r)
			}
			result, read = nil, m.read
		}
	}()
	return m.run(), m.read
}

// EntityVarKey is the variable id OpEntityVarByIndex names for an index: the index held in 0..127 (0x1b81bdc), then
// (index - 129) as a uint16 (0x1b81c2f), so the 128 Workshop variables are the entity variables 0xFF7F..0xFFFE.
func EntityVarKey(index int) int {
	index = min(max(index, 0), 127)
	return int(uint16(index - 129))
}

// IndexedEntityVar is the variable an out var expression ending in OpEntityVarByIndex names: the entity and the entity-scope
// variable, when the expression leaves exactly the entity under the index (the client writes the descriptor only then).
func IndexedEntityVar(cfg any, ctx Context) (entity uint32, ref VarRef, ok bool) {
	o, isCfg := cfg.(Config)
	if !isCfg || !isExpression(data.Str(o["$"])) {
		return 0, VarRef{}, false
	}
	p := programFor(o)
	code := p.code
	n := len(code)
	if n < 2 || code[n-2] != OpEntityVarByIndex || code[n-1] != OpEnd {
		return 0, VarRef{}, false
	}
	m := &vm{program: p, code: code[:n-2], ctx: ctx}
	defer func() {
		if r := recover(); r != nil {
			if _, broke := r.(broken); !broke {
				panic(r)
			}
			ok = false
		}
	}()
	m.run()
	if len(m.st) != 2 {
		return 0, VarRef{}, false
	}
	key := EntityVarKey(Int(m.st.pop()))
	return ToEntity(m.st.pop()), VarRef{Scope: EntityScope, ID: key}, true
}

// vm is one run of an expression: its code, the tables the code indexes, the value stack and the program counter.
type vm struct {
	*program
	code []int // the program's, or the part of it that runs
	ctx  Context
	st   stack
	pc   int
	// read is the entity whose variable a member opcode read last (0x1b80c30 writes it to the context at +0x230).
	read uint32
}

func (m *vm) push(v Value) { m.st = append(m.st, v) }

// dynamicAt is the variable an entry of the dynamic vars names, as the stream's dynamicAt.
func (p *program) dynamicAt(i int) VarRef {
	if i < 0 || i >= len(p.vars) {
		fail("dynamic var index")
	}
	if !p.vars[i].isDynamic {
		fail("not a dynamic var")
	}
	return p.vars[i].ref
}

// identifierAt is an entry's m_identifier, an int.
func (p *program) identifierAt(i int) Value {
	if i < 0 || i >= len(p.vars) {
		fail("dynamic var index")
	}
	return p.vars[i].identifier
}

func (m *vm) run() Value {
	for m.pc < len(m.code) {
		op := m.code[m.pc]
		arg := 0
		if m.pc+1 < len(m.code) {
			arg = m.code[m.pc+1]
		}
		switch {
		case op == OpEnd:
			return m.st.top()
		case op >= OpJump && op <= OpJumpIfTrue:
			m.jump(op, arg)
			continue
		case op >= OpFloat && op <= OpConfig, op == OpParentEntity, op == OpEntityVarByIndex, op == OpDeref, op == OpGlobalDeref:
			m.load(op, arg)
		case op >= OpMember && op <= OpArray, op == OpConcat:
			m.collection(op, arg)
		case op >= OpLessEqual && op <= OpNotEqual:
			m.compare(op)
		case op >= OpDistance && op <= OpCross, op == OpVec3, op == OpHalf4:
			m.vector(op)
		case op >= OpAdd && op <= OpNot, op >= OpSqrt && op <= OpMagnitudeXZ, op == OpNormalize, op >= OpX && op <= OpLerp:
			m.number(op)
		default:
			m.ctx.Warn().Once("op"+itoa(op), "expression opcode %d is not modelled: null", op)
			return nil
		}
		m.pc += 1 + operands(op)
	}
	return m.st.top()
}

// jump runs the opcodes that set the program counter themselves.
func (m *vm) jump(op, arg int) {
	switch {
	case op == OpJump:
		m.pc += arg
	case op == OpAnd || op == OpOr:
		if len(m.st) == 0 {
			fail("stack underflow")
		}
		keep := Truthy(m.st.top()) != (op == OpAnd)
		if keep {
			m.pc += arg
		} else {
			m.st.pop()
			m.pc += 2
		}
	case op == OpJumpIfFalse || op == OpJumpIfTrue:
		jump := Truthy(m.st.pop()) == (op == OpJumpIfTrue)
		if jump {
			m.pc += arg
		} else {
			m.pc += 2
		}
	}
}

// load pushes a constant, a variable, a parameter or a config var.
func (m *vm) load(op, arg int) {
	switch {
	case op == OpFloat:
		if arg < 0 || arg >= len(m.floats) {
			fail("float index")
		}
		m.push(m.floats[arg])
	case op == OpIdentifier:
		m.push(m.identifierAt(arg))
	case op == OpVar || op == OpVarAlt:
		ref := m.dynamicAt(arg)
		m.push(m.ctx.Var(ref.Scope, ref.ID))
	case op == OpParentVar:
		ref := m.dynamicAt(at(m.code, m.pc+2))
		m.push(m.ctx.ProxyVar(arg, ref.Scope, ref.ID))
	case op == OpParentVarByKey || op == OpParentEntityVar:
		key := Int(m.st.pop())
		scope := InstanceScope
		if op == OpParentEntityVar {
			scope = EntityScope
		}
		m.push(m.ctx.ProxyVar(arg, scope, key))
	case op == OpEntityVarByIndex:
		key := EntityVarKey(Int(m.st.pop()))
		m.push(m.ctx.Member(ToEntity(m.st.pop()), key))
	case op == OpParam:
		m.push(m.ctx.Param(m.identifierAt(arg).(int)))
	case op == OpConfig:
		// the child is read by reference, its slot 5 (`call [rax+0x28]` at 0x1B81B09): a list stays the whole list; a null
		// child or one that gives nothing pushes null (0x1B81B34)
		var item any
		if arg >= 0 && arg < len(m.configs) {
			item = m.configs[arg]
			if m.compiledConfigs != nil {
				if c := m.compiledConfigs[arg]; c != nil {
					m.push(evaluateCompiled(c, item.(Config), m.ctx))
					return
				}
			}
		}
		m.push(EvaluateRef(item, m.ctx))
	case op == OpParentEntity:
		m.push(m.ctx.ProxyEntity(arg))
	case op == OpDeref || op == OpGlobalDeref:
		key := Int(m.st.pop())
		scope := InstanceScope
		if op == OpGlobalDeref {
			scope = EntityScope
		}
		m.push(m.ctx.Var(scope, key))
	}
}

// collection runs the opcodes that build or read arrays, maps and entity members.
func (m *vm) collection(op, arg int) {
	switch {
	case op == OpMember || op == OpMemberAlt:
		m.member()
	case op == OpIndex:
		idx := m.st.pop()
		m.push(index(m.st.pop(), idx))
	case op == OpCount:
		switch v := m.st.pop().(type) {
		case Array:
			m.push(len(v))
		case Entity:
			// one entity counts one: the PvE revive (0x125E n51, count(#13744) > 0) reads the reviver that 0x125B's 0x9FB gives
			// as its own entity (n15, param 0x598), not a list. INFERRED from that use; the client's operator is not read.
			if ValidEntity(v.ID) {
				m.push(1)
			} else {
				m.push(0)
			}
		default:
			m.push(0)
		}
	case op == OpMap:
		pairs := m.st.popN(2 * arg)
		items := make([]MapItem, 0, arg)
		for k := 0; k < len(pairs); k += 2 {
			items = append(items, MapItem{Int(pairs[k]), pairs[k+1]})
		}
		m.push(Map{items})
	case op == OpArray:
		if arg == 0 { // case 20 (0x1B8201A) starts the value as int 0 and appends nothing: no array
			m.push(0)
			break
		}
		items := m.st.popN(arg)
		m.push(Array(items))
	case op == OpConcat:
		b, a := m.st.pop(), m.st.pop()
		m.push(concat(a, b))
	}
}

func (m *vm) member() {
	keyValue := m.st.pop()
	var key int
	if asset, ok := keyValue.(Asset); ok {
		key = int(asset.GUID & 0xFFFF)
	} else {
		key = Int(keyValue)
	}
	obj := m.st.pop()
	if _, ok := obj.(Entity); ok && ValidEntity(ToEntity(obj)) {
		m.read = ToEntity(obj)
	}
	m.push(member(obj, key, m.ctx))
}

// compare runs the comparisons and the equality tests.
func (m *vm) compare(op int) {
	b, a := m.st.pop(), m.st.pop()
	m.push(Compare(op, a, b))
}

// Compare is what a comparison opcode (OpLessEqual to OpNotEqual) answers for two values.
func Compare(op int, a, b Value) bool {
	if op >= OpLessEqual && op <= OpGreater {
		return compare(op, Float(a), Float(b))
	}
	return Equal(a, b) == (op == OpEqual)
}

// number runs the arithmetic, the one-operand math and the scalar functions.
func (m *vm) number(op int) {
	switch {
	case op >= OpAdd && op <= OpPow:
		b, a := m.st.pop(), m.st.pop()
		m.push(arith(op, a, b, m.ctx))
	case op == OpAtan2Radians || op == OpAtan2:
		x, y := Float(m.st.pop()), Float(m.st.pop())
		angle := atan2(F32(y), F32(x))
		if op == OpAtan2 {
			// 0x1b83b30: atan2f gives a float32, which is then multiplied by 180/pi in float32
			angle = F32(angle * radToDeg)
		}
		m.push(angle)
	case op == OpMin || op == OpMax:
		// 0x1b84b22 and 0x1b84bd4 are minss and maxss: on a tie or a NaN the second operand is the answer
		b, a := Float(m.st.pop()), Float(m.st.pop())
		if op == OpMin {
			m.push(minss(a, b))
		} else {
			m.push(maxss(a, b))
		}
	case op == OpClamp:
		// 0x1b84c86: the bounds may stand in either order
		hi, lo, v := Float(m.st.pop()), Float(m.st.pop()), Float(m.st.pop())
		if lo > hi {
			lo, hi = hi, lo
		}
		m.push(maxss(minss(v, hi), lo))
	case op == OpRandom || op == OpRandomInt:
		m.random(op)
	case op == OpLerp:
		m.lerp()
	case isUnaryOp(op):
		m.push(unary(op, m.st.pop(), m.ctx))
	}
}

func (m *vm) random(op int) {
	b, a := m.st.pop(), m.st.pop()
	ai, aInt := a.(int)
	bi, bInt := b.(int)
	if op == OpRandomInt || (aInt && bInt) {
		low, high := Int(a), Int(b)
		if aInt && bInt {
			low, high = ai, bi
		}
		if low > high {
			low, high = high, low
		}
		m.push(m.ctx.Rand().IntRange(low, high))
	} else {
		m.push(F32(m.ctx.Rand().FloatRange(Float(a), Float(b))))
	}
}

// lerp is 0x1b850c2: the way from the start to the end by an amount, by component when the end is a vector or an entity.
func (m *vm) lerp() {
	to, from, t := m.st.pop(), m.st.pop(), Float(m.st.pop())
	if !isVecOrEntity(to) {
		m.push(lerpF32(Float(from), Float(to), t))
		return
	}
	a, b := lookupPosition(from, m.ctx), lookupPosition(to, m.ctx)
	m.push(Vec3{lerpF32(a.X, b.X, t), lerpF32(a.Y, b.Y, t), lerpF32(a.Z, b.Z, t)})
}

// lerpF32 is one component of lerp, each of its three steps in float32.
func lerpF32(from, to, t float64) float64 { return F32(F32(F32(to-from)*t) + from) }

// vector runs the opcodes that build vectors or measure them.
func (m *vm) vector(op int) {
	switch {
	case op == OpDistance || op == OpDistanceXZ:
		b, a := listEntity(m.st.pop()), listEntity(m.st.pop())
		if !isVecOrEntity(a) || !isVecOrEntity(b) { // two numbers, a lone vector counting as 0 (0x1b83f71)
			m.push(F32(math.Abs(F32(Float(a) - Float(b)))))
			break
		}
		d := vecOp(lookupPosition(a, m.ctx), lookupPosition(b, m.ctx), func(x, y float64) float64 { return x - y })
		if op == OpDistance {
			m.push(length(d))
		} else {
			m.push(root(squares(d.X, 0, d.Z)))
		}
	case op == OpDot || op == OpCross:
		m.dotCross(op)
	case op == OpVec3:
		z, y, x := Float(m.st.pop()), Float(m.st.pop()), Float(m.st.pop())
		m.push(Vec3{F32(x), F32(y), F32(z)})
	case op == OpHalf4:
		// 0x1B8490A: four pops through ToFloat (default 0), each packed by 0x184B410, set by 0x1B80B10 (0xF67430: type 8)
		// with the first pushed in the first lane.
		w, z, y, x := Float(m.st.pop()), Float(m.st.pop()), Float(m.st.pop()), Float(m.st.pop())
		m.push(Half4{halfBits(x), halfBits(y), halfBits(z), halfBits(w)})
	}
}

// dotCross is the dot product (0x1b84214) and the cross product (0x1b8442e). Without two vectors or entities the first is the
// product of two numbers and the second 0.
func (m *vm) dotCross(op int) {
	b, a := m.st.pop(), m.st.pop()
	if !isVecOrEntity(a) || !isVecOrEntity(b) {
		if op == OpDot {
			m.push(F32(Float(a) * Float(b)))
		} else {
			m.push(0.0)
		}
		return
	}
	v, w := lookupPosition(a, m.ctx), lookupPosition(b, m.ctx)
	if op == OpDot {
		m.push(F32(F32(F32(v.Y*w.Y)+F32(v.X*w.X)) + F32(v.Z*w.Z)))
		return
	}
	minor := func(a, b, c, d float64) float64 { return F32(F32(a*b) - F32(c*d)) }
	m.push(Vec3{minor(v.Y, w.Z, v.Z, w.Y), minor(v.Z, w.X, v.X, w.Z), minor(v.X, w.Y, v.Y, w.X)})
}
