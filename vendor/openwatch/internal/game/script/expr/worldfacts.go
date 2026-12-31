// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "openwatch/internal/game/script/data"

// The config vars that a fact of the match or of the game's data answers and no graph variable holds: a value record's total, the
// number of entities a player has, the set a notice goes to, the length of the update. A context whose world knows the fact
// answers; with any other the class goes to Native and is null. The lookup by tags (role find_entity_by_tags) is entityOfTag in
// configvar.go. The classes and their fields come from the version table
// (data/statescript_roles_174.json, read into Names), with what each answer rests on.

// ValueRecords is a context that reads the total of a value record from the game's data (graph.Store.ValueTotal).
type ValueRecords interface {
	ValueTotal(cfg any) (float64, bool)
}

// OwnedCounter is a context whose world knows how many entities of a definition a controller's player has made.
type OwnedCounter interface {
	OwnedCount(controller uint32, definition uint64) (int, bool)
}

// NoticeAudience is a context whose world knows the entities that can listen for a notice (its answer to "everyone",
// Everyone).
type NoticeAudience interface {
	Audience() (Array, bool)
}

// HeroRoster is a context whose world knows the hero roster. HeroBody is a hero record's m_gameplayEntity (STUHero +0x28, the
// guid of its asset ref at +0x20), what STUConfigVarGetHeroGameplayEntityDef answers (client: res_get, IsA STUHero = STUHero's own
// class token at desc+8, id from [record+0x28]); false when the GUID names no hero. RosterHeroes is STUConfigVarGetAllPlaytestReadyHeroes's list (client
// : the asking world's vt+0x270 fills a vector of u64 ids, each set as a kind-4 value through): the hero
// records themselves. The data forces it: 0x265F n28's filter is param(0x8E6) && STUConfigVarGetHeroGameplayEntityDef(param 0x8E6) &&
// STUConfigVarArrayContains(list STUConfigVarGetAllPlaytestReadyHeroes, value param 0x8E6), and 94AED9DC answers only for a hero record, so the same value is in the
// list only when the list holds hero records (gameplay entities, tb10, could never pass). Which heroes vt+0x270 lists is
// HYPOTHESIS (the playable heroes, the computer's gallery).
type HeroRoster interface {
	HeroBody(hero uint64) (uint64, bool)
	RosterHeroes() (Array, bool)
}

// HeroImages is a context that knows the hero records' image tables: HeroImage is the texture of the entry whose m_id is key
// in the hero record's m_portraits (STUHeroPortrait {m_id, m_texture}; client scans the 32-byte entries at record +0xe0,
// m_id at +8, m_texture at +0x18, and answers 0 when none matches). known is false when the context does not hold the record.
type HeroImages interface {
	HeroImage(hero, key uint64) (texture uint64, known bool)
}

// FrameClock is a context that knows how long an update is, in whole milliseconds (the client's context +0x430).
type FrameClock interface {
	FrameMS() int
}

// The client's mode: the byte the client keeps in the object at its main world's +0x48 (ctor sets 1; requests
// , the higher pending mode wins; commit runs 5, 6, 7,
// 8, 9). Requests: 5 "Startup", "Unloading world", "Aborting replay due to user"; 7 "Begin Sequence
// capture"; 6 "End Sequence capture"; 8 kill cam reel, 9 highlight reel; the state ForceClientMode (STUStatescriptStateForceClientMode,
// , m_targetScope 1/2/4/5 6/5/7/9, the previous mode back at its end).
const (
	ClientModeLive      = 5
	ClientModeAfterSeq  = 6
	ClientModeSequence  = 7
	ClientModeKillCam   = 8
	ClientModeHighlight = 9
)

// ClientModer is a context whose world knows the client's mode (a kill cam or highlight reel playing, a forced mode).
type ClientModer interface {
	ClientMode() int
}

// clientModeOf is the context's client mode; a context that does not know it runs the live match (5).
func clientModeOf(ctx Context) int {
	if m, ok := ctx.(ClientModer); ok {
		return m.ClientMode()
	}
	return ClientModeLive
}

// evaluateWorldFact is the value of the classes above; ok is false for any other class and for one the world does not know.
func evaluateWorldFact(class string, o Config, ctx Context) (Value, bool) {
	n := names(ctx)
	switch class {
	case n.localToWorld:
		return localToWorld(o, ctx)
	case n.enumConst:
		// An enumeration literal: the number of the enum value m_status holds, as the team constant STUConfigVarTeam is its number.
		return I32(int64(data.Int(o[n.enumValue]))), true
	case n.fold:
		return foldList(o, ctx)
	case n.noticeSet:
		audience, ok := ctx.(NoticeAudience)
		if !ok {
			return nil, false
		}
		list, known := audience.Audience()
		if !known {
			return nil, false
		}
		subject := ToEntity(Evaluate(o[n.noticeEntity], ctx))
		out := Array{}
		for _, e := range list {
			if ToEntity(e) != subject || subject == InvalidEntity {
				out = append(out, e)
			}
		}
		return out, true
	case n.valueTotal:
		if records, ok := ctx.(ValueRecords); ok {
			if total, known := records.ValueTotal(o); known {
				return F32(total), true
			}
		}
		return nil, false
	case n.frameSeconds:
		// The update's length in seconds as the client's evaluator computes it, in float32: the millisecond count
		// converted to float32 times the float32 0.001. A float64 quotient
		// narrowed afterwards is one unit in the last place low at 5 ms and 20 ms.
		if clock, ok := ctx.(FrameClock); ok {
			return float64(float32(clock.FrameMS()) * float32(0.001)), true
		}
		return nil, false
	case n.ownedCount:
		counter, ok := ctx.(OwnedCounter)
		if !ok {
			return nil, false
		}
		controller := ToEntity(Evaluate(o[n.ownedOwner], ctx))
		definition, isAsset := Evaluate(o[n.ownedDef], ctx).(Asset)
		if !isAsset {
			return nil, false
		}
		if n, known := counter.OwnedCount(controller, definition.GUID); known {
			return I32(int64(n)), true
		}
		return nil, false
	}
	return nil, false
}

// overlayContext is a context with some of its variables and parameters given by the evaluation that makes it: the filter's
// candidate entity (the variable and the parameter of a filter's condition), the accumulator and the element of a fold. The
// world is the one the evaluation runs in, so the answers that depend on it go through to the context underneath.
type overlayContext struct {
	Context
	params map[int]Value // a parameter by id
	// every, when set, answers any parameter that params has not (a filter's condition reads the candidate whatever number it
	// names), and the variable everyVar of the instance scope or entity scope.
	every    Value
	hasEvery bool
	everyVar int
}

// StackPriority implements StackPriorities through the context underneath.
func (c overlayContext) StackPriority(guid uint64) (Priority, bool) {
	return stackPriorityIn(c.Context, guid)
}

// EnumerationFirstOption implements EnumerationOptions through the context underneath.
func (c overlayContext) EnumerationFirstOption(enum uint64) (uint64, bool) {
	return firstOptionIn(c.Context, enum)
}

func (c overlayContext) Var(scope, id int) Value {
	if c.hasEvery && id == c.everyVar {
		return c.every
	}
	return c.Context.Var(scope, id)
}

func (c overlayContext) Param(id int) Value {
	if v, ok := c.params[id]; ok {
		return v
	}
	if c.hasEvery {
		return c.every
	}
	return c.Context.Param(id)
}

// candidateContext is the context a filter's condition runs in for one candidate: the variable (and parameter) the
// identifier table's filter.candidate names holds it.
func candidateContext(ctx Context, entity Value) Context {
	return overlayContext{Context: ctx, every: entity, hasEvery: true, everyVar: names(ctx).candidateVar} // a field, not a map: one is made for each candidate tested
}

// CandidateContext is candidateContext for the filters other packages test (nodes' tag lists and FindEntities): the world's
// answers go through (the candidate's place, health and an area's test: 0x1457 n20's condition), which a struct embedding the
// Context interface alone would drop.
func CandidateContext(ctx Context, entity Value) Context { return candidateContext(ctx, entity) }

// Candidates is a context for testing one candidate after another in (CandidateContext): Of makes it the entity's, in place, so a
// filter makes one for its list and not one for each entity. Nothing may keep what Of gives past the entity's test.
type Candidates struct{ c overlayContext }

// NewCandidates are the candidates' context over ctx.
func NewCandidates(ctx Context) *Candidates {
	return &Candidates{overlayContext{Context: ctx, hasEvery: true, everyVar: names(ctx).candidateVar}}
}

// Of is the context for the entity.
func (c *Candidates) Of(entity Value) Context {
	c.c.every = entity
	return &c.c
}

// WithParams is ctx with the given parameters answered, as a frame the client pushes on the evaluation's stack (+0x4F8 of the
// context's owner) answers them for what is evaluated while it is there: the progress a volley hands its spread's
// m_spreadProgressOverride, the element a mapped list hands its mapper (mapList). Everything else goes to
// ctx.
func WithParams(ctx Context, params map[int]Value) Context {
	return overlayContext{Context: ctx, params: params}
}

// KnowsEntities: the evaluation runs where the world does.
func (c overlayContext) KnowsEntities() bool {
	k, ok := c.Context.(interface{ KnowsEntities() bool })
	return ok && k.KnowsEntities() || c.hasEvery
}

func (c overlayContext) Asks() bool {
	a, ok := c.Context.(Asker)
	return ok && a.Asks()
}

func (c overlayContext) Setting(key int) Value {
	if a, ok := c.Context.(Asker); ok {
		return a.Setting(key)
	}
	return nil
}

func (c overlayContext) GameMode() uint64 {
	if a, ok := c.Context.(Asker); ok {
		return a.GameMode()
	}
	return 0
}

func (c overlayContext) Fact(class string, entity uint32, cfg Config) (Value, bool) {
	if a, ok := c.Context.(Asker); ok {
		return a.Fact(class, entity, cfg)
	}
	return nil, false
}

func (c overlayContext) HasTag(entity uint32, tag uint64) bool {
	if f, ok := c.Context.(interface{ HasTag(uint32, uint64) bool }); ok {
		return f.HasTag(entity, tag)
	}
	return false
}

// foldList is a fold of a list in the client's frame, whose accumulator starts as none and whose index at 0:
// for a list with elements the start (m_initialValue), the first element bound, then the step (m_accumulatedValue) once for each
// element, each result the next accumulator; then the final (m_finalValue; none: the accumulator), the index past the last.
// The frame answers the element only below the count (SsFoldFrame_LookupVariable): past it, the context's. The bindings a
// fold's expressions read as parameters (SsSourceFold_Value: the accumulator, the element, its index and the list's count)
// and its fields are the role list_fold's.
func foldList(o Config, ctx Context) (Value, bool) {
	n := names(ctx)
	foldAccumulator, foldElement, foldIndex, foldCount := n.foldAccumulator, n.foldElement, n.foldIndex, n.foldCount
	var items Array
	switch x := Evaluate(o[n.foldList], ctx).(type) {
	case Array:
		items = x
	case nil:
	default:
		items = Array{x}
	}
	bound := foldContext{Context: ctx, params: map[int]Value{foldCount: len(items), foldAccumulator: nil, foldIndex: 0}}
	var in Context = bound
	if a, ok := ctx.(Asker); ok {
		in = askingFold{bound, a}
	}
	if len(items) > 0 {
		bound.params[foldElement] = items[0]
		bound.params[foldAccumulator] = Evaluate(o[n.foldInit], in)
		for i, item := range items {
			bound.params[foldElement], bound.params[foldIndex] = item, i
			bound.params[foldAccumulator] = Evaluate(o[n.foldStep], in)
		}
	}
	delete(bound.params, foldElement)
	bound.params[foldIndex] = len(items)
	if o[n.foldResult] == nil {
		return bound.params[foldAccumulator], true
	}
	return Evaluate(o[n.foldResult], in), true

}

// askingFold is a fold's context in one that answers the asked classes, which it answers as that one does.
type askingFold struct {
	foldContext
	Asker
}

// foldContext answers a fold's bindings as parameters and the rest as the context it is in.
type foldContext struct {
	Context
	params map[int]Value
}

// StackPriority implements StackPriorities through the context underneath.
func (f foldContext) StackPriority(guid uint64) (Priority, bool) {
	return stackPriorityIn(f.Context, guid)
}

// EnumerationFirstOption implements EnumerationOptions through the context underneath.
func (f foldContext) EnumerationFirstOption(enum uint64) (uint64, bool) {
	return firstOptionIn(f.Context, enum)
}

// firstOptionIn is the first option a context reads, through EnumerationOptions; false for a context that reads none.
func firstOptionIn(ctx Context, enum uint64) (uint64, bool) {
	if options, ok := ctx.(EnumerationOptions); ok {
		return options.EnumerationFirstOption(enum)
	}
	return 0, false
}

func (f foldContext) Param(id int) Value {
	if v, ok := f.params[id]; ok {
		return v
	}
	return f.Context.Param(id)
}

// MapHeaderMusic implements MapMusics through the context underneath.
func (c overlayContext) MapHeaderMusic(header uint64) (uint64, bool) {
	if host, ok := c.Context.(MapMusics); ok {
		return host.MapHeaderMusic(header)
	}
	return 0, false
}

// LoadoutFacts implements Loadouts through the context underneath.
func (c overlayContext) LoadoutFacts(loadout uint64) (LoadoutFacts, bool) {
	if host, ok := c.Context.(Loadouts); ok {
		return host.LoadoutFacts(loadout)
	}
	return LoadoutFacts{}, false
}

// AIMission implements AIMissions through the context underneath.
func (c overlayContext) AIMission(mission uint64) (data.Object, bool) {
	if host, ok := c.Context.(AIMissions); ok {
		return host.AIMission(mission)
	}
	return nil, false
}

// LoadoutTexture implements LoadoutTextures through the context underneath.
func (c overlayContext) LoadoutTexture(loadout uint64) (uint64, bool) {
	if host, ok := c.Context.(LoadoutTextures); ok {
		return host.LoadoutTexture(loadout)
	}
	return 0, false
}

// ButtonTextureClass is STUConfigVarGetTextureForLogicalButton {m_inputLogicalButton (+0x20) a logical button}: the button's texture.: m_inputLogicalButton
// evaluated (vt+0x20; none or failed: 0), its asset GUID via (an asset its GUID, a list its first item's, else 0),
// then resolves the generic settings 0x0CA00000000001A5 and scans its 32-byte
// rows for the first whose +0x8 is the button, answering its +0x18 (0 for no row or no table), set as an asset (
// kind 4). The ping graph 0x686 n227 writes it to the shared PingTexture (3793) after the ping's text (n219).
const ButtonTextureClass = "STUConfigVarGetTextureForLogicalButton"

// ButtonTextures is a context that knows the logical buttons' texture table; known is false without the table.
type ButtonTextures interface {
	ButtonTexture(button uint64) (texture uint64, known bool)
}

// buttonTexture is ButtonTextureClass's value; a context without the table leaves it to Native.
func buttonTexture(o Config, ctx Context) (Value, bool) {
	t, ok := ctx.(ButtonTextures)
	if !ok {
		return nil, false
	}
	var button uint64
	if o["m_inputLogicalButton"] != nil {
		button = textureGUID(Evaluate(o["m_inputLogicalButton"], ctx))
	}
	texture, known := t.ButtonTexture(button)
	if !known {
		return nil, false
	}
	return Asset{GUID: texture}, true
}

// StarScoresClass is STUConfigVarGetCurrentGameModeScoreArray {m_difficulty (+0x10) a difficulty}: takes the game
// client's GameSetup (ctx vt+0x90 vt+0xe0, its mode +0xb0), evaluates m_difficulty and answers 's float
// list (graph.Record.StarScores) as an array. The PvE graphs (0x283, 0xCC7, 0xEB7, 0x1462, 0x14CD) write it to StarScores.
const StarScoresClass = "STUConfigVarGetCurrentGameModeScoreArray"

// StarScoreTables is a context that knows the star score table for its match's mode.
type StarScoreTables interface {
	StarScores(difficulty uint64) (scores []float64, known bool)
}

// starScores is StarScoresClass's value; a context without the table leaves it to Native.
func starScores(o Config, ctx Context) (Value, bool) {
	t, ok := ctx.(StarScoreTables)
	if !ok {
		return nil, false
	}
	var difficulty uint64
	if o["m_difficulty"] != nil {
		difficulty = textureGUID(Evaluate(o["m_difficulty"], ctx))
	}
	scores, known := t.StarScores(difficulty)
	if !known {
		return nil, false
	}
	out := make(Array, len(scores))
	for i, s := range scores {
		out[i] = s
	}
	return out, true
}

// TournamentAdminClass is STUConfigVarTournamentMode (no fields): watches the entity table and answers the
// byte as a bool. Its one writer, the startup option reader, stores there whether the console
// variable "tank_TournamentModeAdmin" reads 1. HYPOTHESIS: the variable is unset on a
// server (and the byte keeps its initial 0), so false. The mode graph 0xF9D n996 takes its false branch (the normal match end).
const TournamentAdminClass = "STUConfigVarTournamentMode"

// NamedHashClass is STUConfigVarStringID {m_hash (+0x30) a uint64}: answers the qword as is, set as kind 4
// : the 64-bit names of 0xF73's Named stage listeners (nodes.namedListener).
const NamedHashClass = "STUConfigVarStringID"
