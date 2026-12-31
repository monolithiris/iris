// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"math"

	"openwatch/internal/game/script/expr"
)

// Recheck is what one evaluation of a state's field read from outside the evaluation, in the order it read it: variables by
// value, and the world's answers it asked (a native, a fact, another entity's variable, a parameter, the owner, a rule) by the
// answer. An evaluation is a function of what it reads, so when every read gives what it gave, the evaluation gives what it gave:
// Same asks each read again, with the read's own effects (a watch, a told read, a poll, a stack's re-evaluation, a chase's step
// to now, a ray's recast once a ms), and a state whose reads all answer as before keeps the value it holds instead of
// evaluating again. A polled switch or stack is evaluated at every update and nearly always reads what it read the update
// before.
//
// A record is no good (ok false) when the evaluation read what Same does not ask again: a world read it keeps no question of
// (a position, a tag, a ray, an AI's sight), or a random draw.
type Recheck struct {
	reads []recheckRead
	more  []recheckMore
	ok    bool
}

type recheckKind uint8

const (
	readVar recheckKind = iota + 1
	readProxyVar
	readMember
	readNative
	readFact
	readParam
	readOwner
	readRuleset
	readSetting
	readGameMode
	readPoll
	readValid
	readEntityRuleset
	readController
	readWouldStack
	readHeroBody
)

// recheckRead is one read: 64 bytes, a cache line, as Same walks every polled state's reads at every update and the matches of a
// server together hold far more of them than its caches do. What few kinds need is beside it (recheckMore).
type recheckRead struct {
	kind      recheckKind
	known     bool   // a fact's or a controller's known; a validity's, a stacking's or a body's answer
	more      uint16 // 1 + the place of its recheckMore, 0 for none
	entity    uint32
	ctx       *InstanceContext
	v         *Var // a variable read's variable
	cfg       expr.Config
	scope, id int // a stacking's reference too
	value     expr.Value
}

type recheckMore struct {
	class    string
	levels   int
	key, n   uint64 // a hero asked of the roster, and its body; n the game mode
	priority expr.Priority
}

// Forget drops the record: a state that begins or ends evaluates again.
func (r *Recheck) Forget() { r.ok = false }

// Record runs eval, which evaluates s's field, and keeps what it read.
func (r *Recheck) Record(s *State, eval func()) {
	c := s.Inst.Comp
	outer, asking, draws := c.recording, c.asking, c.draws
	r.reads, r.more, r.ok = r.reads[:0], r.more[:0], true
	c.recording, c.asking = r, 0
	defer func() {
		c.recording, c.asking = outer, asking
		if c.draws != draws {
			r.ok = false
		}
	}()
	eval()
}

// Same asks every read of the record again, in its order, and reports whether each answered as it did: then the evaluation
// would read and give the same. It stops at the first read that answers otherwise; the evaluation that follows reads that
// one again.
func (r *Recheck) Same(s *State) bool {
	if !r.ok || !s.Active {
		return false
	}
	c := s.Inst.Comp
	outer, asking := c.recording, c.asking
	c.recording, c.asking = nil, 0
	defer func() { c.recording, c.asking = outer, asking }()
	return r.same()
}

// same is Same's reads. It is a function of its own because Go runs a defer in place only in a function of few returns: in this
// one the defer took 2 % of Same (MEASURED 2026-12-28, e2e TestLoadMatches), and more while the collector marks.
func (r *Recheck) same() bool {
	for i := range r.reads {
		read := &r.reads[i]
		ctx := read.ctx
		switch read.kind {
		case readVar:
			if !expr.Same(ctx.varAgain(read), read.value) {
				return false
			}
		case readProxyVar:
			if !expr.Same(ctx.ProxyVar(r.moreOf(read).levels, read.scope, read.id), read.value) {
				return false
			}
		case readMember:
			if !expr.Same(ctx.Member(read.entity, read.id), read.value) {
				return false
			}
		case readNative:
			if !expr.Same(ctx.Native(read.cfg), read.value) {
				return false
			}
		case readFact:
			v, known := ctx.Fact(r.moreOf(read).class, read.entity, read.cfg)
			if known != read.known || !expr.Same(v, read.value) {
				return false
			}
		case readParam:
			if !expr.Same(ctx.Param(read.id), read.value) {
				return false
			}
		case readOwner:
			if !expr.Same(ctx.Owner(), read.value) {
				return false
			}
		case readRuleset:
			if !expr.Same(ctx.Ruleset(read.id), read.value) {
				return false
			}
		case readSetting:
			if !expr.Same(ctx.Setting(read.id), read.value) {
				return false
			}
		case readGameMode:
			if ctx.GameMode() != r.moreOf(read).n {
				return false
			}
		case readPoll:
			ctx.PollClass(r.moreOf(read).class)
		case readValid:
			if ctx.EntityValid(read.entity) != read.known {
				return false
			}
		case readEntityRuleset:
			if !expr.Same(ctx.EntityRuleset(read.entity, read.id), read.value) {
				return false
			}
		case readController:
			v, known := ctx.ControllerOf(read.entity)
			if known != read.known || !expr.Same(v, read.value) {
				return false
			}
		case readWouldStack:
			ref := expr.VarRef{Scope: read.scope, ID: read.id}
			if ctx.WouldStackToTop(&ref, r.moreOf(read).priority) != read.known {
				return false
			}
		case readHeroBody:
			more := r.moreOf(read)
			if body, known := ctx.HeroBody(more.key); known != read.known || body != more.n {
				return false
			}
		}
	}
	return true
}

// record keeps a read of the evaluation being recorded, when one is and the read is its own (no ask's).
func (c *InstanceContext) record(read recheckRead) {
	if comp := c.inst.Comp; comp.recording != nil && comp.asking == 0 {
		read.ctx = c
		comp.recording.reads = append(comp.recording.reads, read)
	}
}

// recordMore is record of a read with more to keep than a recheckRead holds.
func (c *InstanceContext) recordMore(read recheckRead, more recheckMore) {
	comp := c.inst.Comp
	if comp.recording == nil || comp.asking != 0 {
		return
	}
	r := comp.recording
	if len(r.more) == math.MaxUint16 {
		r.ok = false // no place left to name: the evaluation is simply run again
		return
	}
	r.more = append(r.more, more)
	read.more = uint16(len(r.more))
	c.record(read)
}

// moreOf is what the record keeps beside a read recordMore kept.
func (r *Recheck) moreOf(read *recheckRead) *recheckMore { return &r.more[read.more-1] }

// unrecorded says the evaluation being recorded read what Same cannot ask again (Recheck).
func (c *InstanceContext) unrecorded() {
	if comp := c.inst.Comp; comp.recording != nil && comp.asking == 0 {
		comp.recording.ok = false
	}
}

// asked runs a question whose own reads are its answer's: Same asks the question again, not its reads.
func (c *InstanceContext) asked(question func() expr.Value) expr.Value {
	comp := c.inst.Comp
	comp.asking++
	defer func() { comp.asking-- }()
	return question()
}

// askedFact is Fact's question (asked).
func (c *InstanceContext) askedFact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	comp := c.inst.Comp
	comp.asking++
	defer func() { comp.asking-- }()
	return c.fact(class, entity, cfg)
}

// varAgain is Var asked again by Same: the variable the read found, when it found one (an instance's and an entity's variables
// are only ever added, never replaced, so FindVar answers it again), read as Var reads it.
func (c *InstanceContext) varAgain(read *recheckRead) expr.Value {
	v := read.v
	if v == nil {
		return c.Var(read.scope, read.id)
	}
	value := c.read(v)
	c.record(recheckRead{kind: readVar, v: v, scope: read.scope, id: read.id, value: value})
	return value
}
