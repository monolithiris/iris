// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"maps"
	"math"
	"slices"
	"sort"

	"openwatch/internal/casc"
	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
)

// Class names of the config vars the evaluator knows.
const (
	classDynamic    = "STUConfigVarDynamic"
	classExpression = "STUConfigVarExpression"
	classExprData   = "STUConfigVarExpressionTyped"
	classConfigList = "STUConfigVarArray"
)

// EnumerationWord is the value of an Enumeration (STUConfigVarEnumeration) of the entry id of the UX enum ty, as the client's evaluator
// 0xccc3f0 makes it: (ty & 0xFFFF) << 16 | (id & 0xFFFF), an id (type 4). Without an entry the client answers the enum's first
// entry (0x17c7320), 0 when no enum is named; a named enum without an entry needs the enum's record and is nil here
// (FirstOptionWord gives it).
func EnumerationWord(ty, id uint64) Value {
	switch {
	case id != 0:
		return Asset{GUID: (ty&0xFFFF)<<16 | id&0xFFFF}
	case ty == 0:
		return Asset{GUID: 0}
	}
	return nil
}

// noTeamColor is the colour of a team without a colour set: white, alpha 0 (packed 0x00FFFFFF as the client packs it), a colour
// (GetUITeamColor's evaluator 0x9447A0 sets it through the colour setter 0xF67010).
const noTeamColor = Color(0x00FFFFFF)

// resources are the resource config vars: their value is the resource's id, in the field named here.
var resourceFields = map[string]string{
	"STUConfigVarIdentifier":    "m_identifier",
	"STUConfigVarGameMessage":   "m_gameMessage",
	"STUConfigVarEffect":        "m_effect",
	"STUConfigVarLoadout":       "m_loadout",
	"STUConfigVarHardPoint":     "m_hardPoint",
	"STUConfigVarGameMode":      "m_gameMode",
	"STUConfigVarStackPriority": "m_priority", // StackPriority: a .024 asset
}

func isExpression(class string) bool { return class == classExprData || class == classExpression }

// IsConstant says whether a config var reads nothing: it is neither an expression nor a dynamic variable (a literal, an asset, a list
// of literals).
func IsConstant(cfg any) bool {
	o, ok := cfg.(Config)
	if !ok {
		return cfg != nil
	}
	class, _ := o["$"].(string)
	return class != classDynamic && !isExpression(class)
}

// EnumerationOptions is a context that reads the enumeration records (114) of the game's data (graph.Store's records).
type EnumerationOptions interface {
	// EnumerationFirstOption is the GUID of the first option of the enumeration enum, 0 for one without options; false when
	// the data holds no enumeration of that GUID.
	EnumerationFirstOption(enum uint64) (uint64, bool)
}

// FirstOptionWord is an Enumeration of the type ty with no id, as the client's 0x17C7320 makes it: (ty & 0xFFFF) << 16 | the
// first option's id & 0xFFFF, the id 0 when the type is no enumeration of the data or has no option.
func FirstOptionWord(ty uint64, ctx Context) Value {
	if options, ok := ctx.(EnumerationOptions); ok {
		if first, known := options.EnumerationFirstOption(ty); known && first != 0 {
			return EnumerationWord(ty, first)
		}
	}
	return Asset{GUID: 0}
}

// StackPriorities is a context that reads the stack priority records (.024) of the game's data (graph.Store's records).
type StackPriorities interface {
	StackPriority(guid uint64) (Priority, bool)
}

// stackPriorityIn is the record a context reads, through StackPriorities; false for a context that reads none.
func stackPriorityIn(ctx Context, guid uint64) (Priority, bool) {
	if records, ok := ctx.(StackPriorities); ok {
		return records.StackPriority(guid)
	}
	return Priority{}, false
}

// StackPriorityOf is (priority, above equals) of a StackPriority config var: the record it names, as the context reads it.
// No asset: 0 and above; a record the context does not know: 0 and not above.
func StackPriorityOf(cfg any, ctx Context) Priority {
	var guid uint64
	if o, ok := cfg.(Config); ok {
		guid = data.GUID(o["m_priority"])
	}
	if guid == 0 {
		return Priority{0, true}
	}
	if p, known := stackPriorityIn(ctx, guid); known {
		return p
	}
	return Priority{}
}

// NoneIsZero reports whether a state's number read of cfg that answers no value is 0 rather than the reader's default: true for
// a dynamic variable. The client's ConfigVarDynamic value read (slot 4, 0x1B76650) looks the variable up (0x1BA3C80 ->
// 0x1BA6BE0), making it when the read has a watcher (arg_28h: a state reading its own config), and answers success with the
// value cleared to none when the variable holds nothing (0xF672D0); only a variable it neither finds nor makes fails. The
// number readers (eval vt+0x20, then ToFloat 0xF64C80, e.g. 0x8F4EC3) take their default only for a missing config var or a
// failed eval, and ToFloat reads none (type 0xFF) as 0.0 whatever its default. So a state's unwritten variable reads as 0.
// HYPOTHESIS for the movement states' readers (0xD3C1E0 is obfuscated, its watcher not read): confirmed by the stock
// client's throttles 0 under the emote 0x23A n111 (playtest 20261107-1032). Readers without a watcher (the volley fields,
// State.Evaluate(cfg, false)) keep their defaults.
func NoneIsZero(cfg any) bool {
	_, ok := Dynamic(cfg)
	return ok
}

// Dynamic is (scope, var id) of a STUConfigVarDynamic; false for anything else.
func Dynamic(cfg any) (VarRef, bool) {
	o, ok := cfg.(Config)
	if !ok {
		return VarRef{}, false
	}
	if c := lvalueEntry(o); c != nil {
		return c.ref, c.kind == kindDynamic
	}
	if o["$"] != classDynamic {
		return VarRef{}, false
	}
	scope := InstanceScope
	if data.Truthy(o["m_global"]) {
		scope = EntityScope
	}
	return VarRef{scope, data.Int(o["m_identifier"])}, true
}

// Lvalue is (scope, var id) that an out var writes: a STUConfigVarDynamic, or an expression that is a single
// PUSH_VAR (the client's lvalue mode records the first push).
func Lvalue(cfg any) (VarRef, bool) {
	if o, ok := cfg.(Config); ok {
		if c := lvalueEntry(o); c != nil {
			return c.lvalue, c.hasLvalue
		}
	}
	return lvalueOf(cfg)
}

// lvalueEntry is the compiled entry of o when compile read o itself (not a copy of it, which holds the same entry), nil else: its
// ref and lvalue are Dynamic's and Lvalue's answers, read once, as nodes ask them of their fields at every tick.
func lvalueEntry(o Config) *compiled {
	if c, ok := o[compiledKey].(*compiled); ok && c.read == mapPointer(o) {
		return c
	}
	return nil
}

// lvalueOf is Lvalue read from the fields.
func lvalueOf(cfg any) (VarRef, bool) {
	if found, ok := Dynamic(cfg); ok {
		return found, true
	}
	o, ok := cfg.(Config)
	if !ok || !isExpression(data.Str(o["$"])) {
		return VarRef{}, false
	}
	code, dynamics, _ := parts(o)
	if len(code) >= 2 && (code[0] == 8 || code[0] == 9) && (len(code) == 2 || code[2] == 0) {
		if code[1] >= 0 && code[1] < len(dynamics) {
			return Dynamic(dynamics[code[1]])
		}
	}
	return VarRef{}, false
}

// A Step leads from a value to a place inside it: an array's element by its index, or a structure's member by its key.
type Step struct {
	Member bool
	Key    int
	Index  int
}

// Place is the variable and the steps into it that an out var writes when it is an expression naming a place inside a
// variable: the variable pushed, then each step, an index (a variable or a constant, then OpIndex) or a member (an
// identifier, then OpMember), as the crowd-control script 224E keeps its statuses (#7B28[#27].6BD6). The indexes are
// read in ctx. false for any other expression; a whole variable is Lvalue's.
func Place(cfg any, ctx Context) (ref VarRef, steps []Step, ok bool) {
	o, isConfig := cfg.(Config)
	if !isConfig || !isExpression(data.Str(o["$"])) {
		return VarRef{}, nil, false
	}
	code, dynamics, floats := parts(o)
	defer func() {
		if r := recover(); r != nil {
			if _, broke := r.(broken); !broke {
				panic(r)
			}
			ref, steps, ok = VarRef{}, nil, false
		}
	}()
	if len(code) < 2 || (code[0] != OpVar && code[0] != OpVarAlt) {
		return VarRef{}, nil, false
	}
	ref = dynamicAt(dynamics, code[1])
	for pc := 2; pc < len(code) && code[pc] != OpEnd; pc += 3 {
		if pc+2 >= len(code) {
			return VarRef{}, nil, false
		}
		op, arg, then := code[pc], code[pc+1], code[pc+2]
		switch {
		case op == OpIdentifier && (then == OpMember || then == OpMemberAlt):
			steps = append(steps, Step{Member: true, Key: identifierAt(dynamics, arg)})
		case (op == OpVar || op == OpVarAlt) && then == OpIndex:
			at := dynamicAt(dynamics, arg)
			steps = append(steps, Step{Index: Int(ctx.Var(at.Scope, at.ID))})
		case op == OpFloat && then == OpIndex && arg >= 0 && arg < len(floats):
			steps = append(steps, Step{Index: Int(F32(data.Float(floats[arg])))})
		default:
			return VarRef{}, nil, false
		}
	}
	return ref, steps, len(steps) > 0
}

// constantValue is the value of a constant config var; ok is false for other classes.
func constantValue(class string, cfg Config) (Value, bool) {
	switch class {
	case "STUConfigVarBool":
		return data.Truthy(cfg["m_value"]), true
	case "STUConfigVarInt":
		return I32(int64(data.Int(cfg["m_value"]))), true
	case "STUConfigVarFloat":
		return F32(data.Float(cfg["m_value"])), true
	case "STUConfigVarAISampleFrequency": // STUConfigVarAISampleFrequency: its STUAISampleFrequency value
		return I32(int64(data.Int(cfg["m_frequency"]))), true
	case "STUConfigVarTeam": // a literal team number, read as an int (class SsOperandIntLiteral16, whose Value is 0x1b860f0)
		return I32(int64(data.Int(cfg["m_teamIdx"]))), true
	case "STUConfigVarEnumeration": // Enumeration: the enumeration word (client evaluator 0xccc3f0, set through the id setter 0xf67090);
		// a type without an id reads the type's record (evaluateSpecial)
		v := EnumerationWord(data.GUID(cfg["m_type"]), data.GUID(cfg["m_id"]))
		return v, v != nil
	case "STUConfigVarLogicalButton":
		return data.Int(cfg["m_logicalButton"]), true
	case "STUConfigVarHealthType": // the pool selector literal, m_healthType (enum 539C28BF: 0 health, 1 armour, 2 shield), read as an int (client hud_classes.rs)
		return I32(int64(data.Int(cfg["m_healthType"]))), true
	case "STUConfigVarColor": // the literal teColorRGBA packed as the client's evaluator 0x1b77c70 does, R low, A high: per channel the
		// float32 times 255 in float32 (MULSS), truncated (CVTTSS2SI) to its low byte (0x1B77C8D-0x1B77CC4); a colour (type 9,
		// set by 0xF67010: `cmp eax, 9` at 0xF6701F). A float64 product is one step low for some channels (0xB7C n114's
		// B = 0.7490196 packs 0xBF, not 0xBE).
		c := data.Obj(cfg["m_value"])
		pack := func(k string) uint32 { return uint32(uint8(int32(float32(float32(data.Float(c[k])) * 255)))) }
		return Color(pack("R") | pack("G")<<8 | pack("B")<<16 | pack("A")<<24), true
	case "STUConfigVarGetCurPvPPhase": // the null resource: stock 0xceb0e0 hands the id setter 0xf67090 the id 0 and succeeds, in every
		// world (PROVEN me8; modescript answered it alone, so every body's 0BA4 n10 read null)
		return Asset{}, true
	case "STUConfigVarShouldApplyConsoleBalanceAdjustments": // a flag of the local player (no fields). CODE 0x937530: no local player object -> fails (al=0 at
		// 0x9377ea); with one it writes true only when the setting byte +0x20b is set, the player's +0x41c is 0xf47266 and the
		// global byte client routine (0 in the image) is set, else false (0x937854). The client evaluates every graph with its
		// local player, so its answer is false (HYPOTHESIS: the global byte stays 0); unanswered, Ashe's B.O.B. 25C3, the
		// Symmetra turret 2658 and the Torbjorn turret 28B7 read null (me10; Ana's second hit radius reads it too)
		return false, true
	case "STUConfigVarString": // a text constant, such as a control point's letter (0x6D9): the evaluator 0x930a00 makes a string of m_value
		if text, ok := cfg["m_value"].(string); ok {
			return text, true
		}
		// no text (graph 0B8B's InstanceEvent m_eventTypeString, value null): 0x930a00 still hands 0xf67110 its string (the empty
		// one) and succeeds on both paths (al=1 at 0x930a22 and 0x930a3b)
		return "", true
	default:
		if field, ok := intLiterals[class]; ok {
			return I32(int64(data.Int(cfg[field]))), true
		}
	}
	return nil, false
}

// intLiterals are the classes the client's shared int evaluator 0x1b860f0 answers: the dword at +0x10 (the class's one own
// field, an int, a uint or an enum) as an int value (setter 0xf66e10, type 2); absent, the field is 0. The base int classes
// (STUConfigVarInt, STUConfigVarTeam, STUConfigVarLogicalButton, STUConfigVarHealthType) have their own cases above.
var intLiterals = map[string]string{
	"STUConfigVarUsableUnlockSlot": "m_value", "STUConfigVarUsableUnlockType": "m_value", "STUConfigVarUInt": "m_value",
	"STUConfigVarAISampleFrequency": "m_frequency", "STUConfigVarAITeamGoal": "m_goal", "STUConfigVarUnlockType": "m_unlockType",
	"STUConfigVarAbilityStatus": "m_status", "STUConfigVarLocale": "m_locale", "STUConfigVarBlockTransferType": "m_type",
	"STUConfigVarRegion": "m_region", "STUConfigVarStoreProductCategory": "m_category", "STUConfigVarAssistType": "m_assistType",
	"STUConfigVarUnlockCurrency": "m_unlockCurrency", "STUConfigVarTrackItemType": "m_itemType", "STUConfigVarPlayerWinState": "m_winState",
	"STUConfigVarHeroItemType": "m_heroItemType", "STUConfigVarAISpatialRegistryChannel": "m_channel", "STUConfigVarAISampleSize": "m_size",
	"STUConfigVarModelLOD": "m_modelLOD", "STUConfigVarInputLogicalButtonMode": "m_mode", "STUConfigVarUnlockRarity": "m_unlockRarity",
	"STUConfigVarLootBox": "m_lootBoxType",
}

// Constant is the value of a config var that is a constant (a bool, int, float or text); false for any other.
func Constant(cfg any) (Value, bool) {
	o, ok := cfg.(Config)
	if !ok {
		return nil, false
	}
	class, _ := o["$"].(string)
	return constantValue(class, o)
}

// sharedEval are the classes whose value evaluation (client vtable slot 4, +0x20) is the shared evaluator 0x1b78550: the class's
// reference (slot 5, +0x28) handed through 0xf65cc0, the first element of a list (tag 0xc), nothing for an empty list.
var sharedEval = map[string]bool{}

func init() {
	for _, h := range []string{"STUConfigVarArraySort", "STUConfigVarSwitch", "STUConfigVarArrayMid", "STUConfigVarCGLogicArray", "STUConfigVarGetPets", "STUConfigVarArrayPopulate", "STUConfigVarCGLogicStringSplit", "STUConfigVarGetPrimaryAndCurrentPossessedEntities",
		"STUConfigVarArrayMap", "STUConfigVarGameParticipantsList", "STUConfigVarCGLogicValueInput0", "STUConfigVarGetCGLogicValue", "STUConfigVarArrayLeft", "STUConfigVarGetModerators", "STUConfigVarExpressionTyped", "STUConfigVarArrayChoose", "STUConfigVarCGLogicClamp", "STUConfigVarGetDynamicConfigValue",
		"STUConfigVarGetAllPlaytestReadyHeroes", "STUConfigVarCGLogicValueInput4", "STUConfigVarUXGetHeroGalleryFilterObject", "STUConfigVarCGLogicBypassPeriodicUpdater", "STUConfigVarGetFilteredUnlocks", "STUConfigVarGameParticipantsBodyList", "STUConfigVarPeriodicUpdater", "STUConfigVarGetResourceKeysFromActiveCelebrations", "STUConfigVarCGLogicValueInput3", "STUConfigVarGetHeroPoolDenylist",
		"STUConfigVarCGLogicValueInput1", "STUConfigVarCGLogicValueInput2", "STUConfigVarCGLogicEvaluateOnce",
		// STUConfigVarArray (config list): its slot 4 gives the first item, nothing for an empty list (vq18/vq20 RE of its vtable)
		"STUConfigVarArray"} {
		sharedEval[h] = true
	}
	sharedEval["STUConfigVarExpression"] = true
	// The list iterators of base STUConfigVarIterable (configiter.go): their slot 4 is 0x1B781A0, which begins the iterator and gives
	// the first item, nothing when there is none.
	for _, h := range iteratorLists {
		sharedEval[h] = true
	}
}

// Scalar is a class's value (slot 4) from its reference (slot 5): STUConfigVarDynamic's evaluator 0x1b76650 gives the first
// element of a list and Int 0 for an empty one (0xf672d0, tag 2); the shared evaluator 0x1b78550 the first element and nothing
// for an empty list. Other classes keep their value.
func Scalar(class string, v Value) Value {
	list, ok := v.(Array)
	if !ok {
		return v
	}
	switch {
	case class == classDynamic && len(list) == 0:
		return I32(0)
	case (class == classDynamic || sharedEval[class]) && len(list) == 0:
		return nil
	case class == classDynamic || sharedEval[class]:
		return list[0]
	}
	return v
}

// Reading is a config var of the graph data with its readings (compile), for a caller that evaluates the same one again and
// again: its Evaluate is Evaluate's value without finding the readings anew. The zero Reading is of no such config var.
type Reading struct {
	c *compiled
	o Config
}

// ReadingOf is cfg's Reading: the zero one when cfg holds no readings (a config var made in code, a value, no config var).
func ReadingOf(cfg any) Reading {
	if o, ok := cfg.(Config); ok {
		if c, ok := o[compiledKey].(*compiled); ok {
			return Reading{c, o}
		}
	}
	return Reading{}
}

// Has reports whether the Reading is of a config var.
func (r Reading) Has() bool { return r.c != nil }

// Evaluate is Evaluate(cfg, ctx) of the config var cfg whose Reading it is.
func (r Reading) Evaluate(ctx Context) Value { return valueOfCompiled(r.c, r.o, ctx) }

// EvaluateRef is EvaluateRef(cfg, ctx) of the config var cfg whose Reading it is.
func (r Reading) EvaluateRef(ctx Context) Value { return evaluateCompiled(r.c, r.o, ctx) }

// Evaluate is the value of a config var (nil for no config var), as the client's value evaluation (slot 4) reads it: a list
// held by a variable or made by a shared-evaluator class gives its first element (Scalar). List consumers take EvaluateRef.
func Evaluate(cfg any, ctx Context) Value {
	if o, ok := cfg.(Config); ok {
		if c, ok := o[compiledKey].(*compiled); ok {
			return valueOfCompiled(c, o, ctx)
		}
		if class, _ := o["$"].(string); class == classConfigList {
			return configListValue(o, ctx)
		}
	}
	v := EvaluateRef(cfg, ctx)
	list, isList := v.(Array)
	if !isList {
		return v // Scalar keeps it, whatever the class
	}
	if o, ok := cfg.(Config); ok {
		class, _ := o["$"].(string)
		return Scalar(class, list)
	}
	return v
}

// valueOfCompiled is Evaluate's answer for a compiled config var.
func valueOfCompiled(c *compiled, o Config, ctx Context) Value {
	if c.class == classConfigList {
		return configListValue(o, ctx)
	}
	return scalarOf(c.class, evaluateCompiled(c, o, ctx))
}

// configListValue is a config list's value: STUConfigVarArray slot 4 (0x1B77980) evaluates its first config var's value alone
// (slot 4 of m_configVars[0], 0x1B779BF), nothing when the list is empty or that config var is null; the reference (slot 5,
// configList) is the whole list.
func configListValue(o Config, ctx Context) Value {
	items := data.Lst(o["m_configVars"])
	if len(items) == 0 || items[0] == nil {
		return nil
	}
	return Evaluate(items[0], ctx)
}

// scalarOf is Evaluate's answer for a config var of the class that read v.
func scalarOf(class string, v Value) Value {
	if list, isList := v.(Array); isList {
		return Scalar(class, list)
	}
	return v
}

// EvaluateRef is a config var read as a reference (client slot 5, ConfigVarDynamic 0x1b768a0): a list stays the whole list.
func EvaluateRef(cfg any, ctx Context) Value {
	if cfg == nil {
		return nil
	}
	o, ok := cfg.(Config)
	if !ok {
		return plainValue(cfg)
	}
	if c, ok := o[compiledKey].(*compiled); ok {
		return evaluateCompiled(c, o, ctx)
	}
	class, _ := o["$"].(string)
	if class == classDynamic {
		ref, _ := Dynamic(o)
		return ctx.Var(ref.Scope, ref.ID)
	}
	if v, ok := constantValue(class, o); ok {
		return v
	}
	if isExpression(class) {
		return Run(o, ctx)
	}
	if field, ok := resourceFields[class]; ok {
		return Asset{data.GUID(o[field])}
	}
	o = withPoolKind(class, o, ctx)
	if v, ok := evaluateSpecial(class, o, ctx, nil); ok {
		return v
	}
	return evaluateResource(o, ctx)
}

// evaluateCompiled is EvaluateRef of a config var with its compiled reading.
func evaluateCompiled(c *compiled, o Config, ctx Context) Value {
	switch c.kind {
	case kindDynamic:
		return ctx.Var(c.ref.Scope, c.ref.ID)
	case kindValue:
		return c.value
	case kindExpression:
		return runProgram(c.code, ctx)
	case kindOwner:
		return ctx.Owner()
	}
	// kindOther: no dynamic, constant, expression or resource field (compile): what is left of EvaluateRef's reading
	if c.onePool {
		o = withPoolKind(c.class, o, ctx)
	}
	fields := c.fieldsOf(o)
	if v, ok := evaluateSpecial(c.class, o, ctx, fields); ok {
		return v
	}
	if fields == nil {
		return evaluateResource(o, ctx)
	}
	return fields.resource.value(o, ctx)
}

// onePoolGetters are the pool getters that read one list, named by m_healthType (driver's pool getters with oneList).
var onePoolGetters = map[string]bool{
	"STUConfigVarGetEntityHealth": true, "STUConfigVarGetEntityMaxHealth": true,
	"STUConfigVarGetEntityCurrentRestorableHealth": true, "STUConfigVarGetEntityMaxRestorableHealth": true,
}

// withPoolKind is a one-list pool getter's config with m_healthType evaluated: the client's evaluator (0xCDFCC0) evaluates the
// field (configvar_evaluate, then ss_value_to_int: 0 when it gives nothing) and hands the int to the pool read (0xD1AC30), so a
// variable there names the list it holds. The worlds read the list from an STUConfigVarHealthType literal (driver.PoolAnswer):
// any other field is replaced by the literal of its value; a literal, an absent field and any other class keep the config.
// m_healthPoolFamily, which the evaluator also hands on (ss_value_to_id), is not: the worlds' pools keep no family.
func withPoolKind(class string, o Config, ctx Context) Config {
	if !onePoolGetters[class] {
		return o
	}
	field, ok := o["m_healthType"].(Config)
	if !ok || field["$"] == "STUConfigVarHealthType" {
		return o
	}
	resolved := maps.Clone(o)
	resolved["m_healthType"] = Config{"$": "STUConfigVarHealthType", "m_healthType": Int(Evaluate(field, ctx))}
	return resolved
}

// knowsEntities reports whether the context's world knows its entities (the mode's and the map objects' do; a hero body's does
// not): the classes that name entities are evaluated only there, as they were not before they were modelled.
func knowsEntities(ctx Context) bool {
	aware, ok := ctx.(interface{ KnowsEntities() bool })
	return ok && aware.KnowsEntities()
}

// looksUpTags reports whether the context's world, knowing no list of its entities, looks one up by its tags (runtime.TagFinder).
func looksUpTags(ctx Context) bool {
	finder, ok := ctx.(interface{ LooksUpTags() bool })
	return ok && finder.LooksUpTags()
}

// firstDynamic is the first dynamic variable an expression reads; false for a config var that is no expression or reads none.
// When the key of a ruleset question is an expression, the client (0xccfac0) takes the first entry of the expression's list of
// variables and looks that id up in the entity's variable store (0xd9c540).
func firstDynamic(cfg any) (VarRef, bool) {
	o, ok := cfg.(Config)
	if !ok {
		return VarRef{}, false
	}
	if class, _ := o["$"].(string); !isExpression(class) {
		return VarRef{}, false
	}
	if c, ok := o[compiledKey].(*compiled); ok && c.code != nil { // the graph data's: its variables were read once (programOf)
		if len(c.code.vars) == 0 {
			return VarRef{}, false
		}
		return c.code.vars[0].ref, c.code.vars[0].isDynamic
	}
	_, dynamics, _ := parts(o)
	if len(dynamics) == 0 {
		return VarRef{}, false
	}
	return Dynamic(dynamics[0])
}

// randomFloat is a float between m_min and m_max, of the run's random source.
func randomFloat(o Config, ctx Context) Value {
	lo, hi := data.Float(o["m_min"]), data.Float(o["m_max"])
	return F32(ctx.Rand().FloatRange(lo, hi)) // equal bounds draw too (0x1B79620 has no test)
}

// RandomChanceClass is STUConfigVarBoolRandom {m_chance (+0x10), a float constant}: CODE evaluator 0x1B7A860 draws one float of the
// script random (0x44A6B0: a 32-bit draw times 2^-32, in [0, 1)) and answers the bool draw < m_chance (0xF66AF0), so true
// with the chance m_chance. It draws every time, whatever the chance.
const RandomChanceClass = "STUConfigVarBoolRandom"

// randomChance is RandomChanceClass's value, of the run's random source.
func randomChance(o Config, ctx Context) Value {
	draw := float32(ctx.Rand().FloatRange(0, 1))
	return draw < float32(data.Float(o["m_chance"]))
}

// randomInt is an int from m_min to m_max, of the run's random source; the bounds may stand in either order.
func randomInt(o Config, ctx Context) Value {
	lo, hi := data.Int(o["m_min"]), data.Int(o["m_max"])
	if lo > hi {
		lo, hi = hi, lo
	}
	return I32(int64(ctx.Rand().IntRange(lo, hi))) // equal bounds draw too, modulo 1 (0x1B78420 has no test)
}

// Tags are the target tags a value holds: an asset's GUID, a plain id, or those of all items of an array in order, nested
// arrays with them; nil for any other value.
func Tags(v Value) []uint64 {
	switch x := v.(type) {
	case Asset:
		return []uint64{x.GUID}
	case uint64:
		return []uint64{x}
	case Array:
		var out []uint64
		for _, item := range x {
			switch y := item.(type) { // a tag appended as Tags(item) is, without the list of one made for it
			case Asset:
				out = append(out, y.GUID)
			case uint64:
				out = append(out, y)
			default:
				out = append(out, Tags(item)...)
			}
		}
		return out
	}
	return nil
}

// EntityOfTagClass is the class the version table's role find_entity_by_tags names in 1.74 (Names.FindEntity), evaluated
// by entityOfTag; WouldStackToTopClass is role var_would_stack_to_top's (Names.WouldStackToTop), evaluated in evaluateSpecial
// after stock 0x1b79500 -> 0x1b95e10 (dq12).
const (
	EntityOfTagClass     = "STUConfigVarFindEntity"
	WouldStackToTopClass = "STUConfigVarWouldVarStackToTop"
)

// entityOfTag is STUConfigVarFindEntity (client 0xcd3910): the entity with the lowest id that has one or more of the tags in
// m_acceptTargetTags, all of those in m_requireTargetTags and none of those in m_rejectTargetTags; the null entity when there
// is none. ok is false where the world does not know its entities (a hero body's), which leaves the node's default.
//
// HYPOTHESIS: the client takes the first match of the world's tag index (0xdb41b0), read here as the lowest id. A lookup that
// matches several entities, of which a live game takes another, would refute it; Lucioball's lookups match one point each.
//
// Not modelled: m_filter, which the client hands to the lookup too, and a node with no tag member, for which it runs the
// filter over every entity with component 0x19. Those keep their default (34 of the install's 315 nodes have a filter).
func entityOfTag(o Config, ctx Context) (Value, bool) {
	finder, ok := ctx.(interface {
		FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool)
	})
	n := names(ctx)
	// a world that does not know its entities may still look one up by its tags (runtime.TagFinder: a body pet the mode made)
	if !ok || !(knowsEntities(ctx) || looksUpTags(ctx)) || o[n.findFilter] != nil || (o[n.findAny] == nil && o[n.findAll] == nil && o[n.findNone] == nil) {
		return nil, false
	}
	// each tag member is read whole (EvaluateRef): 0xcd3910 hands each to the tag collector 0xdb2c10 (0xcd3e28/0xcd3e4d/0xcd3e72),
	// which walks every item of a list (0x1b7e940/0x1b7f680/0x1b7f700), before the lookup 0xdb41b0 (0xcd3ea0)
	entity, known := finder.FirstTagged(Tags(EvaluateRef(o[n.findAny], ctx)), Tags(EvaluateRef(o[n.findAll], ctx)),
		Tags(EvaluateRef(o[n.findNone], ctx)))
	if !known {
		return nil, false
	}
	return Entity{ID: entity}, true
}

// evaluateSpecial is the config vars with a class of their own; ok is false for any other class. c is o's compiled reading, nil
// for a config var made in code.
func evaluateSpecial(class string, o Config, ctx Context, c *compiled) (Value, bool) {
	n := names(ctx)
	switch class {
	case "STUConfigVarGetOwner": // GetOwner (compiled: kindOwner)
		return ctx.Owner(), true
	case "STUConfigVarEnumeration": // a type with no id (constantValue gives the rest): the type's first option
		return FirstOptionWord(data.GUID(o["m_type"]), ctx), true
	case SpectateOptionsClass:
		// 0xCE6960: the spectator component (84) of m_spectatorEntity (+0x10), its flags (+0x68) against the mask m_option
		// (+0x18): m_forwardChaining (+0x20) 0 asks all of them set, 1 any (SpectateOptionsSet); false for an entity without the
		// component or another mode. The flags are what the spectator's own SetLocalPlayerSpectateOptions set (the camera's
		// 114D n11, button 120), which it also sends the server in 42700: the world's Fact answers from those (the match keeps
		// them). A world that keeps none has every flag clear: false, as no instance of the data has an empty mask (0B6B n14 8
		// and n15 9, the spectator camera's other script and its movement mod; 114D, 11BB, 1147).
		id := ToEntity(Evaluate(o["m_spectatorEntity"], ctx))
		if a, ok := ctx.(Asker); ok && a.Asks() && !NoEntity(id) {
			if v, known := a.Fact(class, id, o); known {
				return v, true
			}
		}
		return false, true
	case EntityRedirectClass: // an entity redirect of the Workshop's action graphs (Set Ability Cooldown/Charge/Resource 0x2735/29B4/
		// 29B5 n7 m_entity = STUConfigVarGetCGLogicNonPlayerEntity{GetOwner} inside the per-target state). STOCK evaluator 0xce3a40 (impl vt 0x2662f20,
		// c22): m_entity (+0x10; unset: the null id 0x3241288) is evaluated and looked up in the world (vt+0x60 -> vt+0x168); a
		// held entity with component 44 (0xbd59a0: word 0, bit 1<<44) answers the body 0xda6c30 gives (as ControlledBodyClass:
		// slot 0, else slot 2, else the null id); a held entity without it, and an id the world lacks, answer the id ITSELF
		// (0xce3db4, [rbp+0x28]), not the context's entity; always a value. The world's Fact answers the component-44 case;
		// a world that does not know the entity, or knows it without the component, leaves it to the id itself.
		id := ToEntity(Evaluate(o["m_entity"], ctx))
		if id == InvalidEntity {
			return Entity{}, true
		}
		if a, ok := ctx.(Asker); ok && a.Asks() {
			if v, known := a.Fact(class, id, o); known {
				return v, true
			}
		}
		return Entity{ID: id}, true
	case PossessionListClass: // an entity's possession list (STOCK 0xcf2ee0, PossessionListClass): the world's answer (asked) in
		// every world, the map objects' and the mode's too (s14: an entity without component 44, a map object or the mode entity,
		// lists nothing, no longer itself); a world that knows no facts leaves it unanswered. Its users are the Workshop's
		// per-player action graphs run on a player's entity (0x1D1F n5 STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner}, runtime.Launch.For) and their
		// instigators (0x1F15/0x2470/0x2E1D param 142, a player's entity), the computer's relay 0x265F n29 and client-only 0x2206 n170.
		return evaluateAsked(class, o, ctx, c)
	case ClearPlaceClass: // where an entity's feet can go towards a point (clearplace.go, 0xcd8ff0)
		return clearPlace(o, ctx)
	case FireTargetClass: // a controller's AI fire target in slot m_targetingID, where the context knows it
		return fireTarget(o, ctx)
	case AIRecordFloatClass, AIRecordFloat2Class: // a float of a controller's AI record of a target, where the context knows the table
		return aiRecordFloat(class, o, ctx)
	case AIRecordCountClass: // the count of a controller's engaged AI records in range, where the context knows the table
		return aiRecordCount(o, ctx)
	case AIRecordNearestClass: // the entity of a controller's AI record nearest its pawn, where the context knows the table
		return aiRecordNearest(o, ctx)
	case ControllerClass: // an entity's controller where the context knows it, else what the expression names (a CreateEntity's owner)
		return controllerOf(o, ctx)
	case "STUConfigVarGetEntityDefinition": // the definition of the entity m_entity: the client's 0xcc99a0 -> 0xd18750 reads the entity's
		// definition (entity +0x30, its resource id) and sets it as an id; no entity gives the empty id (Echo's Duplicate
		// makes the copy of the target hero from it: 0x19EB n4's m_entityDef)
		entity := ToEntity(Evaluate(o["m_entity"], ctx))
		if a, ok := ctx.(DefinitionAsker); ok && ValidEntity(entity) {
			if guid, known := a.DefinitionOf(entity); known && guid != 0 {
				return Asset{GUID: guid}, true
			}
		}
		return nil, true
	case EntityScaleClass: // an entity's scale where the world holds it (0xcec030, heldentity.go)
		return entityScale(o, ctx)
	case GameplayTypeClass: // whether an entity is made from a hero's gameplay entity (0xcf52d0, heldentity.go)
		return matchingGameplayType(o, ctx)
	case OutlierClass: // the entity of a list farthest from their centroid (0xcddd90, heldentity.go)
		return outlierEntity(o, ctx)
	case OwnedOfDefinitionClass: // how many entities of a definition an entity has (0xccf2d0)
		return ownedOfDefinition(o, ctx)
	case ButtonClass: // whether an entity holds a button (0xccf4a0)
		return buttonHeld(o, ctx)
	case "STUConfigVarGetAISpawnEntityIDFromReturnedSpawnDataIndex": // its one own member is the expression m_returnedSpawnDataIndex (ConfigVarBaseImpl, typeinfo 0x2d77820).
		// HYPOTHESIS: the value of that expression, unchanged. Only the spawn managers 0xF63 and 0xF72 use it, on the first entity the
		// point finder returns, and any other value would leave the answer 0x687 without a point. A recorded 0x687 whose point is not
		// the first of the list would refute it.
		return Evaluate(o["m_returnedSpawnDataIndex"], ctx), true
	case "STUConfigVarGetCGLogicValue": // a Workshop parameter read (every action graph, the condition 0x14A4): m_valueObject (+0x18) the parameter,
		// m_minValue (+0x20) / m_maxValue (+0x28) the catalogue's min and max. Client slot 5 0xd09a10: it evaluates both bounds as
		// floats (0x8f62e0: absent -> 0), reads the parameter by reference (vt+0x28 at 0xd09ab2), resolves it (tag 0xd, 0xd04870;
		// the server's parameter is already resolved) and clamps the result by its type (0xd05350, clampParameter).
		lo := F32(ToFloat(Evaluate(o["m_minValue"], ctx), 0))
		hi := F32(ToFloat(Evaluate(o["m_maxValue"], ctx), 0))
		return WorkshopParameter(EvaluateRef(o["m_valueObject"], ctx), lo, hi), true
	case "STUConfigVarCGLogicClamp": // the value the Workshop's Modify Variable graphs (0x136C/0x136D...) write, m_value (07DD813E, +0x10) the
		// operation over the variable and the operand. Its slot 4 is the shared 0x1b78550 (stock.csv: shared by 32 classes, one own
		// field); its slot 5 0xcd89c0 reads m_value by reference (vt+0x28 at 0xcd89e0), copies it (a list passes whole) and keeps
		// it in the Workshop's bounds (0xd04650, c22: workshopBounded).
		return workshopBounded(EvaluateRef(o["m_value"], ctx)), true
	case ValueTextClass:
		return valueText(o, ctx), true
	case TournamentAdminClass: // the console variable tank_TournamentModeAdmin, off on a server
		return false, true
	case NamedHashClass: // a 64-bit name literal
		return Asset{GUID: data.GUID64(o["m_hash"])}, true
	case StarScoresClass: // the PvE star scores of the match's mode at a difficulty, where the context knows the table
		if v, ok := starScores(o, ctx); ok {
			return v, true
		}
	case ButtonTextureClass: // a logical button's texture, where the context knows the table
		if v, ok := buttonTexture(o, ctx); ok {
			return v, true
		}
	case TextureTextClass: // a texture as the Workshop's icon string
		return textureText(o, ctx), true
	case IdentifierIndexClass:
		return identifierIndex(Evaluate(o["m_cGLogicTeam"], ctx)), true
	case "STUConfigVarClientScoped": // a Workshop scope over one value {m_value (07DD813E, +0x10), m_scope (+0x18): 1 or 2 in the data}.
		// CODE evaluator 0x1b7ab10: it saves the script context's dword +0x4c0, writes m_scope there, evaluates m_value
		// (vt+0x20; no m_value: no value), restores +0x4c0 and answers what m_value answered. HYPOTHESIS: no server reading
		// of m_value depends on +0x4c0 (its reader was not found in 0x1a00000..0x1d00000), so the value passes as it is.
		if o["m_value"] == nil {
			return nil, true
		}
		return Evaluate(o["m_value"], ctx), true
	case "STUConfigVarIsCustomGame": // no fields, no client impl record (its node 0x2d77f90 has no impl record pointing at it, where
		// STUConfigVarGetEntityIsOmniscientSpectator's has 0x2f89188; only the STU registration 0x1a93b0 and a .data entry name it), so the server evaluates it:
		// its one use is the mode graph 0x0F4A n547, a remote Stack (sync var 29093) of
		// !#9544 ? (21A5BB52() ? valueOr(#29093, B182C5C9()) : B182C5C9()) : valueOr(#29093, B182C5C9()). #29093 is written only
		// by n548's message 0x11BA ("Starts Assault Test"), which nothing sends, so both branches give B182C5C9() in every
		// reachable state; false keeps the stack's value where null left it empty. HYPOTHESIS: false (a test-mode flag).
		return false, true
	case "STUConfigVarGetDynamicConfigValue": // CODE: its reference (slot 5, vtable 0x2664978 -> 0xcf4a60) never reads m_dynamicConfig: it watches the
		// entity table (0xbdba60, 0x18) and resets the out value through the type table 0x2664a98..0x266aea8 (per value type id
		// at out+0x10) to its type's default; slot 4 is the shared 0x1b78550. Its one graph, the mode graph 0x0CBB, reads it
		// as a number (n122 "> 0 ? it : 24", n126's timeout) and a condition (n143): 0 and false, which the zero number gives.
		return F32(0), true
	case "STUConfigVarGet2DDistance": // the distance between two points across the ground. CODE evaluator 0xcc8300: m_posA (+0x10) and
		// m_posB (+0x18) evaluated as vectors (0x8f6de0, absent: the zero vector 0x3241710), both y lanes zeroed
		// (0xcc8353, 0xcc8363), (0 + dx*dx) + dz*dz, its root (rsqrtss and one Newton step, 0 at or below 1.17549435e-36),
		// always answered (al=1). Map object graph 0x0BC1 n12 (Hybrid, Practice Range).
		a, b := vec(Evaluate(o["m_posA"], ctx)), vec(Evaluate(o["m_posB"], ctx))
		return root(squares(F32(b.X-a.X), 0, F32(b.Z-a.Z))), true
	case lineSegmentDistanceClass:
		d, ok := lineSegmentDistance(vec(Evaluate(o["m_sourcePoint"], ctx)), vec(Evaluate(o["m_lineSegmentStart"], ctx)), vec(Evaluate(o["m_lineSegmentEnd"], ctx)))
		if !ok {
			return nil, true
		}
		return d, true
	case "STUConfigVarGetPvPEntity": // GetPvPEntity, a stub in 1.74: CODE evaluator 0xcc8000 writes the null entity id (0x3241288,
		// 0xf66c80) and answers (al=1), in every world (the C++ server's docs/: the tutorial bar binding 0x1CF n64 then reads false)
		return Entity{}, true
	case "STUConfigVarProjectVectorToPlane": // a vector flattened onto a plane (planecolor.go, 0xcc7070)
		return planeProjection(o, ctx), true
	case "STUConfigVarGetColorCodeString": // a colour as "rrggbbaa" text (planecolor.go, 0x94be60)
		return colorText(o, ctx), true
	case "STUConfigVarIsCGLogicConditionTrue": // a STUConfigVarBoolBase (OWLib) over one config var, m_dependencyProviderIndex: whether that value holds. The client gives
		// it no own vtable (node-classes: it registers the base 1482DDBB's 0x26292e0), so it reads as the base bool of the
		// wrapped value. Its one use is 0x14A4 n3 over the dynamic var 0x5753, which no graph writes (scriptedit names): the
		// Workshop executor sets it (docs/WORKSHOP.md E1).
		return Truthy(Evaluate(o["m_dependencyProviderIndex"], ctx)), true
	case "STUConfigVarCGLogicMaybeCacheEvaluateOnce": // STUConfigVarCGLogicMaybeCacheEvaluateOnce: its m_value. The Workshop action graphs' per-target
		// children copy their parameters through it (0x1D8A n6: 29763 = parent1.0x4933[0]); the cache it names keeps an "Evaluate
		// Once" argument from changing on the client, and the server evaluates the copy once anyway (SetVars runs once per child).
		return Evaluate(o["m_value"], ctx), true
	case "STUConfigVarGetEntityExists": // whether an entity is valid (read from how the graphs branch on it)
		entity := ToEntity(Evaluate(o["m_entity"], ctx))
		if p, ok := ctx.(interface{ PollClass(class string) }); ok {
			p.PollClass(class) // whether an entity exists is no variable: the state that asks re-checks every update
		}
		return ValidEntity(entity) && ctx.EntityValid(entity), true
	case CurrentPossessableClass: // the body a player's entity controls now, m_controllerEntity naming it (0xC90 n175's .#232, about 80
		// nodes of the hero graphs). CODE client evaluator 0xCE7660 (vtable 0x2663578 slot 4): m_controllerEntity (+0x10) to an
		// entity, its component 44 read at +0xD0 (the study's runs on a staged entity: table
		// STUConfigVarGetEntityCurrentPossessable.entity, every value of +0xD0 given back, 0 for an entity without the field set),
		// not the primary possessable at +0xD8 that PawnClass reads. The world's own answer (EntityFacts.Controlled); a world
		// that keeps no current body apart from the primary one answers PawnClass's. Where the world does not ask, the class is
		// left to Native.
		if !asks(ctx) {
			return nil, false
		}
		id := ToEntity(Evaluate(o["m_controllerEntity"], ctx))
		if o["m_controllerEntity"] == nil || NoEntity(id) {
			return Entity{}, true // a handle that does not resolve gives 0 (the pawn class leaves it unanswered)
		}
		if v, known := ctx.(Asker).Fact(class, id, o); known {
			return v, true
		}
		return evaluateAsked(PawnClass, Config{"$": PawnClass, "m_entity": o["m_controllerEntity"]}, ctx, nil)
	case PawnClass: // the body a player possesses (0xcedbd0), of the world; a context that does not ask reads the entity m_entity itself
		if v, ok := evaluateAsked(class, o, ctx, c); ok || asks(ctx) {
			return v, ok
		}
		return Evaluate(o["m_entity"], ctx), true
	case "STUStatescriptGameMessageTargetSpecific": // the receivers of a state's message: m_targets, in every world. The client's send state
		// (MessageSource_Refresh 0xd4c3e0) runs the config var iterator 0x1b7e940 over m_targets with its own entity and state and
		// drops null and invalid ids. That needs no knowledge of the world, so a hero body's world answers it as well: the point
		// aura sends this way.
		return EvaluateRef(o["m_targets"], ctx), true
	case "STUConfigVarArray": // a list of config vars, in every world, after LeSqueed's vm-casc-parser commit b576bfbf: its items
		// are the world's own answers, and a hero body's world, which knows no entities, has such lists (0x1C8 n183 sends
		// 0x251A = [0.15, 0.15, 0.4] by one)
		return configList(o, ctx), true
	case "STUConfigVarArrayDeep", "STUConfigVarEnumerationArray", "STUConfigVarColorArray", "STUConfigVarFloatArray", "STUConfigVarIntArray":
		return iteratorList(class, o, ctx), true
	case "STUConfigVarGetArrayValue": // select a list element: the client's evaluator (PC 626E99A60 in the source's numbering) requires an array,
		// unlike the expression INDEX opcode, which also accepts a scalar at index zero; the index is evaluated first
		at := uint32(Int(Evaluate(o["m_index"], ctx)))
		if items, ok := EvaluateRef(o["m_array"], ctx).(Array); ok && uint64(at) < uint64(len(items)) {
			return items[at], true
		}
		return nil, true
	case "STUConfigVarArrayContains": // whether the list m_array holds the value m_value (a filter's test of an entity against another list)
		// Stock 0x1b76300 -> 0x1b7fe00 also tests m_key against each entry's key, but m_key is null in every 1.74 instance
		// (dq9: 0 of 550), so only the value path runs; a value that does not evaluate is false.
		list := CollectionItems(EvaluateRef(o["m_array"], ctx)) // a value that is no list is the one item (0x1B803D0)
		value := Evaluate(o["m_value"], ctx)
		if value == nil {
			return false, true
		}
		for _, item := range list {
			if Equal(item, value) {
				return true, true
			}
		}
		return false, true
	case "STUConfigVarIsScopeLiveGame": // the graph runs in the main world (0x953d10: the admin world table's main slot 0x329c60 == the asking
		// world, ctx vt+0x240; dq2). The server runs every graph in its one live world, which is the main one
		return true, true
	case LoadoutTextureClass:
		return loadoutTexture(o, ctx), true
	case MissionCommonScriptClass, MissionSpecificScriptClass, MissionFlowScriptClass:
		return missionScript(o, ctx, missionScriptFields[class]), true
	case LoadoutFactClass:
		return loadoutFact(o, ctx), true
	case MapMusicClass:
		return mapMusic(o, ctx), true
	case "STUConfigVarIsModeKillCam": // the client's mode is "kill cam playing" (0x939940 -> 0x597880: mode byte == 8)
		return clientModeOf(ctx) == ClientModeKillCam, true
	case "STUConfigVarIsModeHighlight": // the client's mode is "highlight reel playing" (0x947260 -> 0x597560: mode byte == 9; the same
		// world/mode path as 99A1D7EB's 0x939940, only the compared byte differs). Sym teleporter graph 1590 n18 switches on it
		return clientModeOf(ctx) == ClientModeHighlight, true
	case "STUConfigVarIsModeReplay": // the client's mode is 7 (0x940580 -> 0x597ec0; "Begin Sequence capture", ForceClientMode 4)
		return clientModeOf(ctx) == ClientModeSequence, true
	case "STUConfigVarIsFromReelKillCam", "STUConfigVarIsFromReelHighlight": // no fields. 0D179CAF (0x92cfc0) is the same test with 0xa6e9b0 required instead of
		// excluded (0x92d2f5 je -> false); both write false outside the replay world (0x92d2e8 jne -> 0x92d7d9).
		// CODE 0x926190: the asking world (ctx vt+0x70 -> 0x979260) against the replay world
		// (the admin world table 0x2f53f08 +0xa0, slot 0x329c60, through 0x5960a0: CC570F3C's test); another world writes false
		// and succeeds (0x9264b8 -> 0x9269a9, 0xf66af0(0), al=1). In the replay world: false when 0xa6e9b0 (the client manager's
		// setting 0x0D800000000004AA) holds, else the client mode is 6 (0x597240) or 8, the kill cam (0x597880). INFERRED that
		// 0x979260 gives the asking world (it is compared with one). The server runs every graph in the live world: false
		return false, true
	case "STUConfigVarIsScopeReplay": // the graph runs in the replay world (0x91cd50: asking world == App_replay_world 0x5960a0); the server
		// runs every graph in the live world
		return false, true
	case "STUConfigVarGetHeroGameplayEntityDef": // a hero's roster record, m_hero (+0x20) naming the hero. CODE client evaluator 0xce7b80: it evaluates
		// m_hero, resolves the asset it names (0xcb5540, 0x148ba30), type-checks it against the hero record class (IsA
		// client routine) and answers the record's reference at +0x28 (0xcb7090), nothing when it names no hero record. Its 7
		// uses are truth tests (0x265F n22's filter, the pets' 0x25B4 n3 switch). HYPOTHESIS: every hero record of the install
		// holds that reference, so the answer is true for an asset of the hero type (0x075) and nothing else.
		a, ok := Evaluate(o["m_hero"], ctx).(Asset)
		if !ok || a.GUID == 0 || casc.AssetType(a.GUID) != 0x075 {
			return nil, true
		}
		if roster, ok := ctx.(HeroRoster); ok { // tb10: the record's +0x28 is its m_gameplayEntity (HeroRoster)
			if body, known := roster.HeroBody(a.GUID); known {
				return Asset{GUID: body}, true
			}
		}
		return true, true
	case "STUConfigVarGetAllPlaytestReadyHeroes": // the roster's gameplay entities (HeroRoster); a world that does not know it leaves it to Native
		if roster, ok := ctx.(HeroRoster); ok {
			if list, known := roster.RosterHeroes(); known {
				return list, true
			}
		}
		return nil, false
	case "STUConfigVarDoesEntityHaveTag": // whether the entity m_entity carries the target tag m_tagToMatch; a world that knows no entities (a hero
		// body's) leaves it to the asked classes, which answer it from the match's tags
		if tagged, ok := ctx.(interface{ HasTag(uint32, uint64) bool }); ok && knowsEntities(ctx) {
			return tagged.HasTag(ToEntity(Evaluate(o["m_entity"], ctx)), data.GUID(o["m_tagToMatch"])), true
		}
		return nil, false
	case n.findEntity:
		return entityOfTag(o, ctx)
	case "STUConfigVarArrayChoose": // the items of the list m_array for which m_condition holds, the item as the condition's candidate (read from
		// 0xDD8 n55: the targets that joined a list, the items of the new list the old one does not hold)
		list := listOrZero(EvaluateRef(o["m_array"], ctx))
		kept := Array{}
		for _, item := range list {
			if Truthy(Evaluate(o["m_condition"], candidateContext(ctx, item))) {
				kept = append(kept, item)
			}
		}
		return kept, true
	case MapListClass:
		return mapList(o, ctx), true
	case "STUConfigVarArrayLeft":
		return leftOfList(o, ctx), true
	case "STUConfigVarArrayMid":
		return midOfList(o, ctx), true
	case "STUConfigVarArrayPopulate":
		return populatedList(o, ctx)
	case "STUConfigVarArraySort": // the list m_array in the order of each item's key m_valueRank, the item as the key's candidate
		return sortedByKey(o, ctx), true
	case "STUConfigVarIsEntityPossessedByLiveGameLocalPlayer": // whether m_entity is the entity the local player views (stock 0x933cd0): the live world (0x594800)
		// and the local player (0x581330 -> 0x5cd700) are looked up first; with no local player (a server) it answers false
		// (0x934251 -> 0x9342b9, 0xf66af0(0)). 0x1CB n4 then syncs m_reelID = -1 (the client evaluates its own copy)
		return false, true
	case "STUConfigVarBacklitColor": // a colour of the client's settings (stock 0x949b00): the client manager's (0x2f586e0 +0x140) current
		// settings object (0xbdfdc0) holds 7 RGBA rows (+0x08 .. +0x68) picked by m_backlitColor, alpha * m_applyAlpha; with no such
		// object (a server) it succeeds without writing a value (0x949b62 -> 0x949d14, al=1): null, no not-computed warning
		return nil, true
	case TimeTextClass: // the text of a time in seconds (timetext.go)
		return timeText(o, ctx), true
	case "STUConfigVarIsEntityViewedFirstPerson": // whether the client's view watches m_entity (stock 0x92b580): the view cast 0x978a30 of ctx vt+0x70 is
		// null where no local player plays (a server), and the evaluator then answers false (0x92b6a6..0x92b6d0, 0xf66af0(0))
		return false, true
	case "STUConfigVarIsPartyLeader": // the front end's "may start a local game" (no fields). STOCK 0x953570: the client manager
		// (0x2f586e0) +0x140 record's current state object (table by 0x634630's byte), its vt+0x18 bool; the instance is only
		// registered for re-polls (0xbdba60 flags 0xc/0xd). The server has no client manager; HYPOTHESIS: a solo player on PC
		// may (the client's menus.rs MAY_TRAIN reads it true), so TRAINING is not greyed in the graphs that ask it.
		return true, true
	case "STUConfigVarGetLocalPlayerPrimaryPossessable", "STUConfigVarGetCosmeticEntity", "STUConfigVarGetLocalPlayer1PEntity":
		// BD82DDBE (0x93efa0) and 0C963938 (0x951fd0) start from ctx vt+0x40, the local player; with none (a server) both
		// return false with no value (0x93f057, 0x95239c): null, without the not-computed warning. 9521A27E (no fields, 0x94d550)
		// too: the local player (ctx vt+0x40) gives the entity its view holds (0x99bda0 from vt+0x68's view cast 0x978a30,
		// written by 0xf66c80); with none it returns false at 0x94d560/0x94d575 -> 0x94d603 with no value
		return nil, true
	case LocalTeamClass:
		return localTeam(ctx), true
	case "STUConfigVarGetUsingGamePad", "STUConfigVarGetLocalPlayerCrouchToggled": // the first swaps the ability buttons and is off in the PC layout;
		// the second is a flag of the client alone (HYPOTHESIS)
		return false, true
	case "STUConfigVarVecFromYawPitch": // a direction from a yaw and a pitch in degrees
		return directionOf(Float(Evaluate(o["m_yawDegrees"], ctx)), Float(Evaluate(o["m_pitchDegrees"], ctx))), true
	case "STUConfigVarRotateVectorByDegrees": // a point turned about a pivot around one axis (rotatedAbout)
		return rotatedAbout(Evaluate(o["m_vec"], ctx), Evaluate(o["m_pivotPos"], ctx), Float(Evaluate(o["m_degrees"], ctx)),
			data.Int(o["m_rotationAxis"])), true
	case "STUConfigVarGetYawPitchFromFacingVec": // the yaw and pitch in degrees of the direction m_facingVec (anglesOf)
		return anglesOf(Evaluate(o["m_facingVec"], ctx)), true
	case "STUConfigVarIsValueSpecified": // whether the value is set (HYPOTHESIS, from the point's graph: both counts are 0 or more when it is tested, so
		// "is it a number" is what lets the capture run; a count of 0 is a value). A world that knows no entities leaves it
		// to the asked classes (a hero body's graphs ask it of the hero's own variables).
		if !knowsEntities(ctx) {
			return evaluateAsked(class, o, ctx, c)
		}
		return Evaluate(o["m_value"], ctx) != nil, true
	case "STUConfigVarGetCaptureSpeedScalar": // a factor of the points' capture rate in Assault, Escort and Hybrid (HYPOTHESIS: 1; read from its one use, 0xF4A n269, and
		// that the rate would be 0 without it)
		if !knowsEntities(ctx) {
			return nil, false
		}
		return F32(1), true
	case "STUConfigVarGetGameRulesetValue": // GetGameRulesetValue
		key := o["m_value"]
		if found, ok := Dynamic(key); ok {
			return ctx.Ruleset(found.ID), true
		}
		if found, ok := firstDynamic(key); ok {
			// Stock 0xccfac0 evaluates m_value first (a variable of the settings entity or of a pawn) and answers its value
			// when it has one; only then the ruleset of the key, the variable it reads (dq9).
			// The fallback is the ruleset of the entity whose variable m_value read (a member of settings() or pawn() writes
			// it to the context, 0x1b80c30 +0x230; 0xccfac0 asks that entity's store, 0xd9c540), else the own one (0xd0d9b0).
			v, read := RunReading(key.(Config), ctx)
			if v != nil {
				return v, true
			}
			if rs, ok := ctx.(EntityRulesets); ok && read != 0 {
				return rs.EntityRuleset(read, found.ID), true
			}
			return ctx.Ruleset(found.ID), true
		}
		return ctx.Ruleset(Int(Evaluate(key, ctx))), true
	case GameSettingClass:
		// a game setting with its default: m_varID names the setting (an identifier, 0x0D80000000001961 in the
		// training bots' gun 0xBA3 n28), m_defaultValue is the value without one. The client has no impl record for the class
		// (stock.csv "data", parent E896B267; its only code reference is the STU registration at 0x1952f0), so it is the
		// server's to evaluate. HYPOTHESIS (field roles read from the data: identifier + default, as classLeast's
		// m_defaultValue fallback): the ruleset value of the key, else the default.
		// (Setting, not Ruleset: an instance's Ruleset answers 0 for a key no ruleset has)
		// m_srcEntityOverride (table +0x20, optional: 25 of the 84 uses in the 01B graphs) is an entity expression (var 27/40,
		// DB742151(var 40), F76C486C(self)) next to the identifier, never instead of it: the entity whose variable of the key
		// is asked, else the default (HYPOTHESIS, data only; keys such as 0x1961 are entity variables other graphs set).
		key := settingKey(Evaluate(o["m_varID"], ctx))
		if o["m_srcEntityOverride"] != nil {
			if e := ToEntity(Evaluate(o["m_srcEntityOverride"], ctx)); e != 0 && key != 0 {
				if v := ctx.Member(e, key); v != nil {
					return v, true
				}
			}
			return Evaluate(o["m_defaultValue"], ctx), true
		}
		if s, ok := ctx.(interface{ Setting(key int) Value }); ok {
			if v := s.Setting(key); v != nil {
				return v, true
			}
		}
		return Evaluate(o["m_defaultValue"], ctx), true
	case "STUConfigVarFloatRandom": // a random float between two bounds (0x1b79620)
		return randomFloat(o, ctx), true
	case RandomChanceClass:
		return randomChance(o, ctx), true
	case "STUConfigVarIntRandom": // a random int between two bounds, in any order
		return randomInt(o, ctx), true
	case "STUConfigVarValueOrDefault": // ValueOrDefault
		if value := Evaluate(o["m_value"], ctx); value != nil {
			return value, true
		}
		return Evaluate(o["m_default"], ctx), true
	case n.wouldStackToTop: // WouldVarStackToTop (STUConfigVarWouldVarStackToTop)
		// Stock 0x1b79500 -> 0x1b95e10 (dq12): no variable, priority id 0 (the priority config var's value is not an id)
		// or a priority record it cannot find is false, before the stack is asked.
		found, ok := Dynamic(o[n.stackVar])
		if !ok {
			return false, true
		}
		var guid uint64
		if c, isCfg := o[n.stackPriority].(Config); isCfg {
			guid = data.GUID(c["m_priority"])
		}
		if guid == 0 {
			return false, true
		}
		p, known := stackPriorityIn(ctx, guid)
		if !known {
			return false, true
		}
		return ctx.WouldStackToTop(&found, p), true
	case "STUConfigVarTuxViewModel": // a view model in place: the map whose first pair is (0, the model's type m_schema) and then each member
		// (m_propertyOverrides: m_id, m_value) of m_instance, as the client's evaluator builds it (cfg.rs inline_vm)
		model := data.Obj(o["m_instance"])
		if model == nil {
			return nil, true
		}
		// stock 0xcdb460 keys the type by the identifier 0x0D8000000000536D (the members' m_id GUID type), not 0 (dq9)
		items := []MapItem{{Key: Asset{guidname.IdentifierVMTypeKey}, Value: Asset{data.GUID(model["m_schema"])}}}
		for _, item := range data.Lst(model["m_propertyOverrides"]) {
			if member := data.Obj(item); member != nil && data.GUID(member["m_id"]) != 0 {
				items = append(items, MapItem{Key: Asset{data.GUID(member["m_id"])}, Value: Evaluate(member["m_value"], ctx)})
			}
		}
		return Map{Items: items}, true
	case AngleDeltaClass:
		return angleDelta(o, ctx), true
	case HeroIconClass:
		return heroIcon(o, ctx)
	case ConfigVarListClass:
		return nil, true
	case "STUConfigVarIsPlatformMac", "STUConfigVarIsCurrentPvPPhaseSetupOrMain", "STUConfigVarIsBetaBuild", "STUConfigVarPsPlusPurchasePromptEnabled", "STUConfigVarIsPlatformXboxOne",
		"STUConfigVarIsPlatformXBL", "STUConfigVarIsPlatformOrbis", "STUConfigVarIsConsoleActiveUserValid", "STUConfigVarHasPSPlusPurchaseDiscount", "STUConfigVarHasPSPlus",
		"STUConfigVarIsPlatformPSN", "STUConfigVarIsPlatformNSO", "STUConfigVarIsPlatformSwitch", "STUConfigVarIsHotReloading", "STUConfigVarIsPlatformConsole": // FalseEvaluatorClasses
		return false, true // CODE 0xCEF730: false (0xF66AF0(0)), success
	case EntityWrapperClass:
		return nil, true
	case ResourceEntityClass: // the client has no value for it; the server's world answers for the AI controller it runs
		return ctx.Native(o), true
	case "STUConfigVarGetReplayErrorStrings", "STUConfigVarGatherGameParticipantBodies", "STUConfigVarInternalOnly": // NoValueEvaluatorClasses
		return nil, true
	case AIPropPositionClass:
		return aiPropPosition(o, ctx), true
	case "STUConfigVarGetTeamTacticalInfluenceAtPosition", "STUConfigVarGetTimeUntilNextAllySpawn", "STUConfigVarGetStat", "STUConfigVarIsBreakableAtFullHealth", "STUConfigVarGetEscortPos",
		"STUConfigVarGetAICapPointProgress", "STUConfigVarCanHitWithBallisticProjectile", "STUConfigVarDifficultyNum", "STUConfigVarGetCapPointOwningTeam", "STUConfigVarGetClosestMatchingInfluenceVolume", "STUConfigVarGetUniquePOTGID", "STUConfigVarGetAIHintVolumePrimaryAxis",
		"STUConfigVarGetRandomSpawnLocEntityID", "STUConfigVarGetAISquadPayload", "STUConfigVarGetNumAIPursuingObjective", "STUConfigVarSpectatorBodyList", "STUConfigVarGetAIPropAvgVelocity",
		"STUConfigVarHasEscortPos", "STUConfigVarAIGetNumConsecutivePathFindFailures", "STUConfigVarIsEntityOnCapPoint", "STUConfigVarGetCurrentAIStance", "STUConfigVarGetActiveCostForSpawnFamily",
		"STUConfigVarGetTacticalVolumeCentroid", "STUConfigVarAITestNoPathStuckOnSmallIsland", "STUConfigVarGetEstimatedCostRemainingForSpawnFamily", "STUConfigVarGetParametricMoverPreviousCheckpoints", "STUConfigVarGetAISquadDestination",
		"STUConfigVarGetAIDestination", "STUConfigVarAIStance", "STUConfigVarPlayOfTheGameEntity", "STUConfigVarAIGetNumConsecutivePathFollowFailures", "STUConfigVarAIFindPathableRoot",
		"STUConfigVarGetAIOwningSpawnFountain", "STUConfigVarSegmentIntersectsWithKillShape", "STUConfigVarGetFlowFromHandle", "STUConfigVarGetGameInfoSnapshotInterval", "STUConfigVarGetAIHintVolumeActive", "STUConfigVarGetKnockerback",
		"STUConfigVarIsPositionOnMainPathIsland", "STUConfigVarGetTacticalVolumeID", "STUConfigVarIsCapPointUnderAttack", "STUConfigVarGetFixedRNGInitialIndex", "STUConfigVarAIFindDirectionToMainPathIsland", "STUConfigVarGetSpawnBotHerores",
		"STUConfigVarGetAISquadCapPoint", "STUConfigVarAICantBeClassifiedToPathArea", "STUConfigVarAIHasSquadDestination", "STUConfigVarGetNumAIBotEntities", "STUConfigVarGetAIPathDestinationPos", "STUConfigVarGetNumAISpawnDataEntities", "STUConfigVarGetCurrentStrategicGoal": // NoRecordClasses
		// The client has no record for these (no value there), so a graph node that reads one runs on the server alone, whose
		// binary had them: the server's world answers what it models (driver.BodyWorld: STUConfigVarDifficultyNum the difficulty pick,
		// STUConfigVarIsPositionOnMainPathIsland safe ground), and any other world's Native gives nil, the client's "no value".
		return ctx.Native(o), true
	case "STUConfigVarGetNumSeenBy": // {m_observedEntity, m_includeAllies, m_includeEnemies, m_excludeDead, m_withinRange} under STUConfigVarNumeric: no value, as
		// STUConfigVarGetScoreStat below: class_rva finds the hash only in its registration (.text 0x1A1C52) and descriptor (.data 0x3028150).
		// The server's world counts for the AI controller it runs.
		return ctx.Native(o), true
	case "STUConfigVarGetScoreStat": // {m_entity at +0x10} under STUConfigVarNumeric: no value. Neither class has a
		// runtime record: class_rva finds each hash only in its STU registration (.text 0x1A4A72, 0x18DF12) and its descriptor
		// (.data 0x3028ED0, 0x3001710). The node factory 0x1B8FE60 climbs the parent chain on a miss up to STUConfigVar, so it
		// builds ConfigVarBaseImpl 0x1B7FC40 (vtable 0x26292E0), whose evaluator 0x123CC10 is "xor al,al; ret", as for
		// EntityWrapperClass
		return nil, true
	case "STUConfigVarIsCurrentInstanceOfType": // {m_instanceOfType enum}. CODE 0x93f990: the local player (ctx vt+0x40), its view (vt+0x70 -> 0x978a30) and
		// the view's table (+0x140, slot 0xbdcfa0) entry's +0x18 (the instance byte of 20300 +0x78) through 0xd9dab0 against
		// m_instanceOfType. The server answers as its clients do: only "ranked" adds the competitive page (17CB) to the end
		// sequence (180A n15). With no known byte, false.
		if v := ctx.Native(o); v != nil {
			return v, true
		}
		return false, true
	case "STUConfigVarGetHeroLoadoutIcon": // {m_logicalButton +0x20, m_entity +0x28, m_loadoutTargetTag +0x30} (base STUConfigVarGetHeroLoadoutBase). CODE 0x9184d0: with the
		// owner (ctx vt+0x30) it evaluates the three, then 0x973d30 starts from the owner's local view (vt+0x70 -> 0x978a30) and
		// finds a record whose +0x50 reference is the answer; with no view (a server) it gives none and the evaluator writes
		// the reference 0 (0xf67090) and succeeds (al=1)
		return Asset{}, true
	case KeyBindingLabelClass: // no binding table: 0x93ACA0 hands 0xF67090 the id 0 and succeeds (LABEL_15, al=1)
		return Asset{}, true
	case MaterialTierClass: // no local game client: no value (0x9387E0 returns 0 when ctx vt+0x70 -> vt+0x240 is null)
		return nil, true
	case LocalClientEntityClass: // no local game client: the null id (0x91A7C0 -> 0xF66C80 with 0x3241288)
		return Entity{}, true
	case InQueueClass: // no matchmaking service: not queuing (0x926af0 -> 0xb8d590)
		return false, true
	case LowViolenceClass: // no local player's options: neither the option nor ForceLowViolence (0x91b7f0 -> 0x6242e0)
		return false, true
	case KeyLabelTextClass: // no binding table: 0x94FD40 hands 0xF67110 the empty string at 0x25E1640 and succeeds (al=1)
		return "", true
	case EntityVoiceClass, EntityPlayerNameClass, EntityNameClass:
		if v, ok := entityQuestion(class, o, ctx); ok {
			return v, true
		}
		return nil, false
	case GraphWithOverridesClass:
		return graphWithOverrides(o, ctx), true
	case GraphEntriesClass:
		return graphEntries(o, ctx), true
	case AIRecordEngagedClass:
		// CODE 0xce3860 evaluates m_target (+0x10) and m_perceiver (+0x18), the null entity 0x3241288 when unset, and asks the host
		// entity's vt+0x248 (0xd14240, slot 73 of the entity vtables 0x262e740 and 0x266d1b8): the world lookup (vt+0x70 ->
		// vt+0x168) of m_perceiver failing gives false (PROVEN); else its component 70 (0xbc87e0: word 1 bit 6, the AI fire
		// control) is asked by 0xbc7530 for the record of m_target in its table (+0x98, 0xbc6a70), true only when the record's
		// +0x90 is 1. The class is STUConfigVarAICanSeeTarget (names_174.csv), m_perceiver its m_perceiver: a host that runs the AI
		// answers whether the perceiver sees the target: from its table where it keeps one (AIRecordsAsker: the record's +0x90),
		// else through AISightAsker; anyone else holds no records and answers false.
		perceiver := ToEntity(Evaluate(o["m_perceiver"], ctx))
		if records, _, _, known := aiRecords(ctx, perceiver); known {
			target := ToEntity(Evaluate(o["m_target"], ctx))
			for _, r := range records {
				if r.Entity == target && ValidEntity(target) {
					return r.Visible, true
				}
			}
			return false, true
		}
		if asker, ok := ctx.(AISightAsker); ok {
			if seen, known := asker.AICanSee(ToEntity(Evaluate(o["m_perceiver"], ctx)), ToEntity(Evaluate(o["m_target"], ctx))); known {
				return seen, true
			}
		}
		return false, true
	case FormattedTextClass:
		return formattedText(o, ctx), true
	case "STUConfigVarGetStringFromDisplayText": // a display text wrapping another config var, m_displayText (+0x10): stock 0x950890 evaluates it (slot 4)
		// and keeps a text asset (tag 4, its string through 0x2506890) or a string (tag 5); anything else, no asset and no value
		// give the empty string, always answered
		switch v := Evaluate(o["m_displayText"], ctx).(type) {
		case Asset:
			if v.GUID != 0 {
				return v, true
			}
		case string:
			return v, true
		}
		return "", true
	case "STUConfigVarUXDisplayText": // the text asset m_displayText; no text: no value (the client's evaluator does the same).
		// A set m_resourceKey gates it (see evaluateResource).
		if g := data.GUID(o["m_resourceKey"]); g != 0 && g != ^uint64(0) {
			held, known := casc.ResourceKeyHeld(g)
			if !known {
				return ctx.Native(o), true
			}
			if !held {
				return Asset{0}, true
			}
		}
		if guid := data.GUID(o["m_displayText"]); guid != 0 && guid != ^uint64(0) {
			return Asset{guid}, true
		}
		return Asset{0}, true // the shared evaluator 0x1B85C30 writes the reference at +0x28 whatever it is: no text is id 0
	case "STUConfigVarIsLogicalButtonInCategory", "STUConfigVarGetHeroSelectCanSelectHero",
		"STUConfigVarGetEmoteSlotfromLogicalButton", "STUConfigVarGetSpraySlotfromLogicalButton":
		// The input is read as the client reads it: a button as an id (ss_value_to_id 0xF65540 with 0: an id, an array's
		// element 0, else 0; 0xCE1810), the possessor as an entity (ss_value_to_entity 0xF64C20: an entity, an array's
		// element 0, else the invalid id). No button id or no valid possessor is the client's answer for the null one
		// (0xCD4710, 0xCF1F40: false; 0xCE1810, 0xCEBCE0: the slot of id 0, -1), so an operand of another type (an int, a
		// float, a vector) answers it too; a real one is the world's (the player's loadout).
		input := Evaluate(o[uiInputField[class]], ctx)
		if class == "STUConfigVarGetHeroSelectCanSelectHero" {
			if !ValidEntity(ToEntity(input)) {
				return uiUnsetAnswer[class], true
			}
		} else if idOf(input) == 0 {
			return uiUnsetAnswer[class], true
		}
		return nil, false
	case "STUConfigVarGetUITeamColor": // colour number m_color (0..4) of the team's (m_teamIndex, default 0) colour set. The server holds no team colour
		// table (the client's table is empty without custom team colours), so the answer is the client's "none": white with alpha 0
		// (HYPOTHESIS, hud_classes.rs 32208212)
		return noTeamColor, true
	case "STUConfigVarGetTeamColor": // the team colour asset of a team (m_teamIndex, default 0): the client's evaluator 0x92b3f0 reads the 64-bit entry
		// of its team colour table, 0 when the team has none. The server holds no table (the client's is empty without custom team
		// colours), so every team answers the id 0 (hud_classes.rs 377B7AAB)
		return Asset{0}, true
	case "STUConfigVarIsTeamColorSpecified": // whether the team colour table has an entry for the team m_teamIndex (default -1: any of the five teams), client
		// evaluator 0x9317f0. No table on the server, so false for every team (hud_classes.rs 67AFF7D7)
		return false, true
	case "STUConfigVarGetLocalPlayer": // the local player's controller entity. The server has no local player: the graph runs for the player it serves,
		// so the answer is the controller of the graph's owner where the context knows controllers, else the owner (HYPOTHESIS, from how
		// the client's graphs compare it with their owner on every player's controller machine)
		owner := ctx.Owner()
		if a, ok := ctx.(ControllerAsker); ok && asks(ctx) {
			if v, known := a.ControllerOf(ToEntity(owner)); known {
				if v == nil { // no controller entry: stock 0x9302b0 gives the null id (0x930383)
					return Entity{}, true
				}
				return v, true
			}
		}
		return owner, true
	case "STUConfigVarAbilityCooldownDuration":
		return cooldownDuration(o, ctx), true
	case "STUConfigVarVec3":
		return vec3Literal(data.Obj(o["m_value"]), asks(ctx)), true
	case "STUConfigVarKVPairArray": // a map of its pairs (STUConfigVarKVPair {m_key, m_value}), in order (unverified: the container)
		var items []MapItem
		for _, item := range data.Lst(o["m_configVars"]) {
			if pair := data.Obj(item); pair != nil {
				items = append(items, MapItem{Key: Evaluate(pair["m_key"], ctx), Value: Evaluate(pair["m_value"], ctx)})
			}
		}
		return Map{Items: items}, true
	case "STUConfigVarKVPair": // a pair alone: its value
		return Evaluate(o["m_value"], ctx), true
	case "STUConfigVarVec3Comp": // a vector of three numbers (STUConfigVarVecBase). CODE 0x1B766C0: m_valueZ (+0x20, z), then
		// m_valueY (+0x18, y), then m_valueX (+0x10, x), each evaluated and taken as a number by 0xF64C80 (ToFloat, default 0),
		// 0 for a field that is null or does not evaluate; written as a vector (0xF675D0), always a value
		z, y, x := Float(Evaluate(o["m_valueZ"], ctx)), Float(Evaluate(o["m_valueY"], ctx)), Float(Evaluate(o["m_valueX"], ctx))
		return Vec3{X: F32(x), Y: F32(y), Z: F32(z)}, true
	case "STUConfigVarClampDirectionVectorToAngles": // a direction held near another (0xceb820)
		return clampedDirection(o, ctx), true
	case WorldToLocalClass: // a world point in an entity's space (0xce5c40, frame.go)
		if v, ok := worldToLocal(o, ctx); ok {
			return v, true
		}
	case AbilityVarClass: // a value of the ability a button drives (0xcd8d90, abilityvar.go)
		if v, ok := abilityVar(o, ctx); ok {
			return v, true
		}
	case RayHitClass: // where a ray stops (0xcd30a0, rayhit.go)
		if v, ok := rayHit(o, ctx); ok {
			return v, true
		}
	case RayDistanceClass: // how far a ray runs (0xcc7b60, raydistance.go)
		if v, ok := rayDistance(o, ctx); ok {
			return v, true
		}
	case InstanceNumberClass: // the evaluating instance's number (0xcdfea0, instancenumber.go)
		if v, ok := instanceNumber(o, ctx); ok {
			return v, true
		}
	case EntityDirectionClass: // a vector through an entity's frame (0xcdf960, frame.go)
		if v, ok := entityDirection(o, ctx); ok {
			return v, true
		}
	}
	if v, ok := evaluateWorldFact(class, o, ctx); ok {
		return v, true
	}
	return evaluateAsked(class, o, ctx, c)
}

// clampedDirection is STUConfigVarClampDirectionVectorToAngles (client 0xceb820): m_vecToClamp turned until its yaw is within
// m_clampYaw degrees and its pitch within m_clampPitch degrees of m_vecClampDirection's. A vector that is missing is (0, 0, 1)
// (the default of 0x8f6de0,). Both are normalised; one whose squares sum to less than 1.2e-36
// (0x25e1860) gives no value (0xceb820 writes the zero vector and returns false). Yaw is atan2(x, z), 0 when x and z are both 0; pitch is asin(-y) with -y held in
// [-1, 1]. The difference, the reference's angle less the direction's, is wrapped to half a turn either way (0x184aec0); past the
// limit the answer is the edge of the range on the direction's own side. A limit that is not set is 0. The result is the
// forward vector of the two angles (0x18496e0): (sin yaw * cos pitch, -sin pitch, cos yaw * cos pitch).
func clampedDirection(o Config, ctx Context) Value {
	direction, ok := unitOrForward(o["m_vecToClamp"], ctx)
	reference, known := unitOrForward(o["m_vecClampDirection"], ctx)
	if !ok || !known {
		return nil
	}
	yaw := func(v Vec3) float64 {
		if v.X == 0 && v.Z == 0 {
			return 0
		}
		return math.Atan2(v.X, v.Z)
	}
	pitch := func(v Vec3) float64 { return float64(clientmath.Asinf(float32(max(-1, min(1, -v.Y))))) }
	hold := func(angle, centre, limit float64) float64 {
		switch d := math.Remainder(centre-angle, 2*math.Pi); {
		case math.Abs(d) <= limit:
			return angle
		case d > 0:
			return centre - limit
		}
		return centre + limit
	}
	limit := func(field string) float64 { return F32(Float(Evaluate(o[field], ctx))) * (math.Pi / 180) }
	y := hold(yaw(direction), yaw(reference), limit("m_clampYaw"))
	p := hold(pitch(direction), pitch(reference), limit("m_clampPitch"))
	return Vec3{F32(math.Sin(y) * math.Cos(p)), F32(-math.Sin(p)), F32(math.Cos(y) * math.Cos(p))}
}

// unitOrForward is the unit vector of a config var's vector, (0, 0, 1) when it gives none; false for a vector too short to have
// a direction. Its components stay float64.
func unitOrForward(cfg any, ctx Context) (Vec3, bool) {
	v, ok := Evaluate(cfg, ctx).(Vec3)
	if !ok {
		return Vec3{Z: 1}, true
	}
	sum := v.X*v.X + v.Y*v.Y + v.Z*v.Z
	if sum < 1.1754943508222875e-36 {
		return Vec3{}, false
	}
	n := math.Sqrt(sum)
	return Vec3{v.X / n, v.Y / n, v.Z / n}, true
}

// vec3Literal is a vector literal (teVec3): the data's axes are X, Y and Z; capital is false where the asked classes are
// not answered, which reads only x, y and z, as before (every literal of the data was then 0, 0, 0).
func vec3Literal(v Config, capital bool) Vec3 {
	axis := func(lower, upper string) float64 {
		if x, ok := v[upper]; ok && capital {
			return F32(data.Float(x))
		}
		return F32(data.Float(v[lower]))
	}
	return Vec3{axis("x", "X"), axis("y", "Y"), axis("z", "Z")}
}

// ungatedResourceClasses are resource classes whose own evaluator writes the reference at +0x28 and succeeds, reading no key
// and asking nothing: STUConfigVarPhysicalButton (0xcd2200: 0x1cb7090(out, [cfg+0x28]); return 1), though it has m_resourceKey (base
// STUConfigVarPhysicalButtonBase, 0x38BFB46C (m_resourceKey)).
var ungatedResourceClasses = map[string]bool{"STUConfigVarPhysicalButton": true}

// evaluateResource is a resource config var of any other class: the resource's id. Anything else is a config var the
// server cannot compute. m_resourceKey is a gate, not the value: the stock evaluator shared by the resource classes
// (0x1b85c30) gives the own reference when the key is unset, and when it is set first asks 0x171b8d0 whether the key passes,
// the null reference when not. The key is a content (TACT) key name, not a guid: 0x171b8d0 decrypts the content handler
// (global 0x2e5a658) and 0x17234f0 looks the name up in its key set, which the build keyring fills (casc.ResourceKeyHeld).
// 1.74: one key on 11 instances, not held (their references are absent from the manifests). No install opened: Native.
func evaluateResource(o Config, ctx Context) Value {
	class, _ := o["$"].(string)
	return readResource(class, o).value(o, ctx)
}

// resourceRead is what evaluateResource reads of a config var's fields, which do not change (a compiled config var keeps it):
// whether it has m_resourceKey, the key when it gates (set, of a class that is not ungated; 0 for none), its own reference (the
// first field in name order holding a guid other than the key; 0 for none) and whether it asks the world when it has none.
type resourceRead struct {
	keyed, asks bool
	gate, ref   uint64
}

func readResource(class string, o Config) (r resourceRead) {
	key, keyed := o["m_resourceKey"]
	if !keyed {
		return r
	}
	r.keyed = true
	if g := data.GUID(key); g != 0 && g != ^uint64(0) && !ungatedResourceClasses[class] {
		r.gate = g
	}
	keys := make([]string, 0, len(o))
	for key := range o {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if g := data.GUID(o[key]); key != "m_resourceKey" && g != 0 && g != ^uint64(0) {
			r.ref = g
			break
		}
	}
	// No own reference (an empty STUConfigVarAnimCategory, STUConfigVarTexture or STUConfigVarUXScreen): stock 0x1b85c30 still
	// writes its +0x28 word, 0, and succeeds (al=1 at 0x1b85c67) -- the null reference, never "no answer". A class with its
	// own evaluator that the world answers (STUConfigVarGetEquippedEmoteAnimBlendTreeSet, the emote's blend-tree set, stock 0xce18e0) is not that
	// evaluator's: its answer comes first. A class on the shared evaluator never asks (gatedLiteralClasses): asking made
	// every empty AnimCategory/Texture read warn "no answer" and put its state on the poll list.
	r.asks = !gatedLiteralClasses[class] && !ungatedResourceClasses[class]
	return r
}

// value is evaluateResource's answer for the config var o whose fields r read.
func (r resourceRead) value(o Config, ctx Context) Value {
	if !r.keyed {
		return ctx.Native(o)
	}
	if r.gate != 0 {
		held, known := casc.ResourceKeyHeld(r.gate)
		if !known {
			return ctx.Native(o)
		}
		if !held {
			return Asset{0}
		}
	}
	if r.ref != 0 {
		return Asset{r.ref}
	}
	if r.asks {
		if v := ctx.Native(o); v != nil {
			return v
		}
	}
	return Asset{0}
}

// plainValue is a data value that is not a config var, as the evaluator hands it back.
func plainValue(v any) Value {
	switch x := v.(type) {
	case bool, string:
		return x
	case int:
		return x
	case float64:
		return x
	case interface{ String() string }: // json.Number
		if data.IsInt(x) {
			return data.Int(x)
		}
		return data.Float(x)
	}
	return v
}

// cooldownDuration is AbilityCooldownDuration (evaluator client routine, field offsets from its type's field list):
// max(base * scalar, least); the scalar defaults to 1 (a cooldown rule of the mode or hero).
func cooldownDuration(cfg Config, ctx Context) float64 {
	base := Float(Evaluate(cfg["m_baseDuration"], ctx))
	least := Float(Evaluate(cfg["m_minDuration"], ctx))
	scalar := 1.0 // stock 0xcd2e80: +0x20 absent or unanswered -> 1, else converted with the default 1 (0x1cb4c80)
	if s := cfg["m_scalar"]; s != nil {
		if v := Evaluate(s, ctx); v != nil {
			scalar = ToFloat(v, 1)
		}
	}
	product := F32(scalar * base)
	if product > least {
		return product
	}
	return least
}

// directionOf is the unit direction of a yaw and a pitch in degrees: (sin y cos p, -sin p, cos y cos p).
// anglesOf is STUConfigVarGetYawPitchFromFacingVec's answer, the inverse of directionOf: (yaw, pitch, 0) in degrees of a direction, yaw = atan2(x, z)
// and pitch = asin(-y), down positive, as STUConfigVarGetEntityYaw and STUConfigVarGetEntityPitch give an aim's (graph 0x14E4 sets #501/#502 from
// those in n102/n103 and from x and y of this one in n105/n106; 0x1203 n58 aims its cone at x - the aim's yaw and -y up).
// CODE: the evaluator RVA 0xCD29B0 (slot 4 of the runtime vtable 0x2661A60 that 0xD08E70 builds for the typeinfo 0x2D76A20,
// registered with the class hash 0xD0E0DA18 (STUConfigVarGetYawPitchFromFacingVec) by 0x1A7640): it evaluates m_facingVec (+0x10) as a vector with the default
// (0, 0, 1), which it also takes when the evaluation fails (0x8F6DE0); a vector of squared length under 1.1754944e-36
// becomes (0, 0, 1), any other is normalised (rsqrtps and one Newton step); the yaw is atan2f(x, z) (0x2500A04) when x or z
// is not 0, else 0; the pitch is asinf(-y clamped to [-1, 1]) (0x2503594); both times 57.29578 in float32, written as the
// x and y of a vector value (0xF674D0: kind 6, z 0 when the value held no vector).
func anglesOf(v Value) Vec3 {
	d, ok := v.(Vec3)
	if !ok {
		d = Vec3{Z: 1}
	}
	x, y, z := float32(d.X), float32(d.Y), float32(d.Z)
	if sq := y*y + x*x + z*z; sq < 1.1754944e-36 {
		x, y, z = 0, 0, 1
	} else {
		inv := float32(1 / math.Sqrt(float64(sq)))
		x, y, z = x*inv, y*inv, z*inv
	}
	yaw := float32(0)
	if x != 0 || z != 0 {
		yaw = float32(math.Atan2(float64(x), float64(z)))
	}
	pitch := clientmath.Asinf(max(-1, min(-y, 1)))
	const degrees = float32(57.29578)
	return Vec3{X: float64(yaw * degrees), Y: float64(pitch * degrees)}
}

// rotatedAbout is STUConfigVarRotateVectorByDegrees's answer: the point m_vec (+0x10, default (0, 0, 1)) turned by m_degrees degrees (+0x20,
// none: 0) about the pivot m_pivotPos (+0x18, default (0, 0, 0)) around the axis m_rotationAxis (+0x28: 0 x, 1 y, 2 z; any other
// leaves the point), in float32. CODE: the evaluator RVA 0xCD8A20 (slot 4 of the vtable 0x2662258 of the typeinfo 0x2D76A30):
// both vectors through 0x8F6DE0 with the defaults 0x32417A0 (0, 0, 1) and 0x3241710 (0, 0, 0), the angle times 0.017453292
// (0x260FC98), s = sinf 0x2501350 (x - x^3/6 near 0), c = cosf 0x2500E50, d = point - pivot; axis 0: (y, z) = (y c - z s,
// y s + z c); axis 1: (x, z) = (x c + z s, z c - x s); axis 2: (x, y) = (x c - y s, x s + y c); the answer d + pivot. Mei's Ice
// Wall 0x622 n150 sets the wall's yaw #501 from it when her turned forward #3192 is level (0x622 reads it at the confirm; the
// server answered null, live 2026-11-03 13:00:35).
func rotatedAbout(point, pivot Value, degrees float64, axis int) Vec3 {
	p, ok := point.(Vec3)
	if !ok {
		p = Vec3{Z: 1}
	}
	o, _ := pivot.(Vec3)
	a := float32(degrees) * float32(0.017453292)
	s, c := float32(math.Sin(float64(a))), float32(math.Cos(float64(a)))
	x, y, z := float32(p.X)-float32(o.X), float32(p.Y)-float32(o.Y), float32(p.Z)-float32(o.Z)
	switch axis {
	case 0:
		y, z = y*c-z*s, y*s+z*c
	case 1:
		x, z = x*c+z*s, z*c-x*s
	case 2:
		x, y = x*c-y*s, x*s+y*c
	}
	return Vec3{X: float64(x + float32(o.X)), Y: float64(y + float32(o.Y)), Z: float64(z + float32(o.Z))}
}

// directionOf is STUConfigVarVecFromYawPitch: the angles in float32 times 0.017453292, float32 sine and cosine (the CRT's sinf
// and cosf, clientmath) and float32 products, (sin yaw cos pitch, -sin pitch, cos yaw cos pitch): cos 90 is -4.371139e-8.
func directionOf(yawDegrees, pitchDegrees float64) Vec3 {
	yaw, pitch := float32(yawDegrees)*float32(0.017453292), float32(pitchDegrees)*float32(0.017453292)
	sy, cy, sp, cp := clientmath.Sinf(yaw), clientmath.Cosf(yaw), clientmath.Sinf(pitch), clientmath.Cosf(pitch)
	return Vec3{X: float64(sy * cp), Y: float64(-sp), Z: float64(cy * cp)}
}

// sortedByKey is STUConfigVarArraySort: the items of the list m_array ranked by their key m_valueRank, evaluated with the item as the
// candidate, the smallest first, items of equal keys in the list's order; a key that is a list (STUConfigVarArray) ranks by its first
// entry, then its second. The client's evaluator is junk-coded in dump3 (its type registered by RVA 0x18A550, its vtable
// 0x26CBAF0), so the order is read from the install's four uses (d28): Deathmatch's ranking 0x105D n12 keys a player by
// (-score 0x9C3, 0x4964), whose first entry the mode's leader 0x2C29 is (0x105D n0) and the end's score limit is read of
// (0xF73 n189); 0x1A5A n246 keys by a distance (the nearest first); 0xF9D n317 by a random number (a shuffle). HYPOTHESIS
// (ascending and stable); refuted by a recorded Deathmatch scoreboard whose leader is not the highest score.
func sortedByKey(o Config, ctx Context) Array {
	list := listOrZero(EvaluateRef(o["m_array"], ctx))
	type ranked struct {
		item Value
		key  Value
	}
	items := make([]ranked, 0, len(list))
	for _, item := range list {
		// the key read whole (EvaluateRef): a key list (STUConfigVarArray, Deathmatch's (-score, 0x4964)) ranks entry by entry
		items = append(items, ranked{item, EvaluateRef(o["m_valueRank"], candidateContext(ctx, item))})
	}
	sort.SliceStable(items, func(i, j int) bool { return compareKeys(items[i].key, items[j].key) < 0 })
	out := make(Array, len(items))
	for i, r := range items {
		out[i] = r.item
	}
	return out
}

// MapListClass is STUConfigVarArrayMap {m_array (+0x10, a reference), m_eachKey (+0x18), m_eachValue (+0x20)}: a list mapped through
// an expression. CODE 0x1b79dd0 (slot 5, vtable 0x27ad918): for each 0x20-byte element, with a frame (vtable 0x27ad818, its
// lookup 0x1b79920: param 12 the index, param 142 the element's value, param 0x5AB its key) pushed at world +0x4f8, m_eachKey
// by value replaces the element's key (+0x0), m_eachValue by reference its value (+0x10; no answer: none). A source that is no
// list stays one value, read and replaced the same way, with key none and index 0. The list's own elements are the values
// (0xf65cc0 gives +0x10). An Array keeps no keys, and no use in the install sets m_eachKey, so a key reads as none here.
const MapListClass = "STUConfigVarArrayMap"

const (
	mapListIndexParam = 12
	mapListValueParam = 142
)

func mapList(o Config, ctx Context) Value {
	source := EvaluateRef(o["m_array"], ctx)
	mapper := o["m_eachValue"]
	if source == nil || mapper == nil {
		return source
	}
	mapped := func(value Value, index int) Value {
		v := EvaluateRef(mapper, overlayContext{Context: ctx, params: map[int]Value{mapListIndexParam: index, mapListValueParam: value}})
		if v == nil { // a value that gives nothing is the int 0 (0xF672D0 with type 2 in 0x1B79DD0)
			return I32(0)
		}
		return v
	}
	list, isList := source.(Array)
	if !isList {
		return mapped(source, 0)
	}
	out := make(Array, len(list))
	for i, item := range list {
		out[i] = mapped(item, i)
	}
	return out
}

// idOf is the client's ss_value_to_id (0xF65540) with the default 0: an id's GUID, an array's element 0, else 0.
func idOf(v Value) uint64 {
	switch x := v.(type) {
	case Asset:
		return x.GUID
	case Array:
		if len(x) > 0 {
			return idOf(x[0])
		}
	}
	return 0
}

// uiInputField is the input field of the UI and hero-select classes whose unset input has an answer of the client's.
var uiInputField = map[string]string{
	"STUConfigVarIsLogicalButtonInCategory":     "m_inputLogicalButton",
	"STUConfigVarGetEmoteSlotfromLogicalButton": "m_inputLogicalButton",
	"STUConfigVarGetSpraySlotfromLogicalButton": "m_inputLogicalButton",
	"STUConfigVarGetHeroSelectCanSelectHero":    "m_possessor",
}

// uiUnsetAnswer is each of those classes' answer for an unset input (the study's runs: test tables of the same names).
var uiUnsetAnswer = map[string]Value{
	"STUConfigVarIsLogicalButtonInCategory":     false,
	"STUConfigVarGetEmoteSlotfromLogicalButton": I32(-1),
	"STUConfigVarGetSpraySlotfromLogicalButton": I32(-1),
	"STUConfigVarGetHeroSelectCanSelectHero":    false,
}

// leftOfList is STUConfigVarArrayLeft {m_array +0x10, m_count +0x18}, slot 5 0x1B78A50: m_count by value as an int (0 when it
// gives nothing); not above 0, the empty list; else m_array by reference (the int 0 when it gives nothing), a list cut to its
// first m_count items, any other value made its one element (0xF68130).
func leftOfList(o Config, ctx Context) Array {
	count := Int(Evaluate(o["m_count"], ctx))
	if count <= 0 {
		return Array{}
	}
	source := EvaluateRef(o["m_array"], ctx)
	if source == nil {
		source = I32(0)
	}
	list, isList := source.(Array)
	if !isList {
		return Array{source}
	}
	return slices.Clone(list[:min(count, len(list))])
}

// midOfList is STUConfigVarArrayMid {m_array +0x10, m_startIndex +0x18, m_count +0x20}, slot 5 0x1B796C0: the start and the count
// by value as ints (0 when they give nothing); a negative start is taken off the count and starts at 0; a count not above 0 is
// the empty list. m_array by reference (the int 0 when it gives nothing): a list with the first start items removed (0x1C66020)
// and, when it held more than count items, sized to count (0x9E9600, which pads with the int 0); a start at or past its end, the
// empty list. Any other value is its one element at start 0, the empty list at any other start.
func midOfList(o Config, ctx Context) Array {
	start, count := Int(Evaluate(o["m_startIndex"], ctx)), Int(Evaluate(o["m_count"], ctx))
	if start < 0 {
		count += start
		start = 0
	}
	if count <= 0 {
		return Array{}
	}
	source := EvaluateRef(o["m_array"], ctx)
	if source == nil {
		source = I32(0)
	}
	list, isList := source.(Array)
	switch {
	case !isList && start == 0:
		return Array{source}
	case !isList || start >= len(list):
		return Array{}
	}
	out := slices.Clone(list[start:])
	if len(list) > count {
		out = resized(out, count)
	}
	return out
}

// resized is list sized to n as 0x9E9600 sizes a list: cut, or grown with elements of the int 0.
func resized(list Array, n int) Array {
	if n <= len(list) {
		return list[:n]
	}
	for len(list) < n {
		list = append(list, I32(0))
	}
	return list
}

// populatedList is STUConfigVarArrayPopulate {m_count +0x10, m_eachKey +0x18, m_eachValue +0x20}, slot 5 0x1B7AC20: m_count by
// reference as an int; no field, no answer or below 0, no value. Else a list of m_count elements, each made with the frame that
// answers parameter 12 with its index, its value m_eachValue by reference (the int 0 when it gives nothing or is absent). The
// element's key (m_eachKey) is not kept: an Array keeps no keys.
func populatedList(o Config, ctx Context) (Value, bool) {
	if o["m_count"] == nil {
		return nil, true
	}
	n := EvaluateRef(o["m_count"], ctx)
	if n == nil || Int(n) < 0 {
		return nil, true
	}
	out := make(Array, Int(n))
	for i := range out {
		out[i] = I32(0)
		if each := o["m_eachValue"]; each != nil {
			if v := EvaluateRef(each, overlayContext{Context: ctx, params: map[int]Value{mapListIndexParam: i}}); v != nil {
				out[i] = v
			}
		}
	}
	return out, true
}

// compareKeys orders two sort keys: lists entry by entry (a shorter list that agrees first), anything else as a number.
func compareKeys(a, b Value) int {
	x, xs := a.(Array)
	y, ys := b.(Array)
	if xs || ys {
		for i := 0; i < len(x) && i < len(y); i++ {
			if c := compareKeys(x[i], y[i]); c != 0 {
				return c
			}
		}
		return len(x) - len(y)
	}
	switch p, q := Float(a), Float(b); {
	case p < q:
		return -1
	case p > q:
		return 1
	}
	return 0
}

// GameSettingClass is STUConfigVarGetAITuningValue, a game setting with its default (Evaluate).
const GameSettingClass = "STUConfigVarGetAITuningValue"

// settingKey is the ruleset key an identifier names: its low 32 bits (0x1961 of 0x0D80000000001961), 0 for any other value.
func settingKey(v Value) int {
	switch id := v.(type) {
	case Asset:
		return int(uint32(id.GUID))
	case nil:
		return 0
	}
	return Int(v)
}

// WorkshopParameter is what STUConfigVarGetCGLogicValue answers on the server for the parameter v within lo and hi.
func WorkshopParameter(v Value, lo, hi float64) Value {
	if t, ok := v.(*ClientText); ok { // the server reads a text the clients format as its own text
		v = t.Text
	}
	return clampParameter(v, lo, hi, true)
}

// clampParameter is the client's 0xd05350 (top level) and 0xd0b810 (list items): an int is clamped to the truncated bounds
// (below min -> min, above max -> max, 0xf66e10); a float (tag 3) and each vector component (0xd0b9d0) to max(min(v, hi), lo);
// a list item by item, except at the top level when both bounds are 0 (the list passes as it is); any other value passes as
// it is when lo <= 0 <= hi, else it becomes the float clamp of its number value (0xf64c80, 0xf66d00). Nothing stays nothing.
func clampParameter(v Value, lo, hi float64, top bool) Value {
	clampF := func(x float64) float64 { return math.Max(math.Min(x, hi), lo) }
	switch x := v.(type) {
	case nil:
		return nil
	case int:
		min, max := int(int32(lo)), int(int32(hi))
		if x < min {
			return min
		}
		if x > max {
			return max
		}
		return x
	case float64:
		return F32(clampF(x))
	case Vec3:
		return Vec3{F32(clampF(x.X)), F32(clampF(x.Y)), F32(clampF(x.Z))}
	case Array:
		if top && lo == 0 && hi == 0 {
			return x
		}
		if len(x) == 0 && (lo > 0 || hi < 0) {
			// 0xd0b810 (c22): an empty list under a range that leaves out 0 gets one item, the float 0 clamped (0x3d7a30)
			return Array{F32(clampF(0))}
		}
		out := make(Array, len(x))
		for i, item := range x {
			out[i] = clampParameter(item, lo, hi, false)
		}
		return out
	}
	if lo <= 0 && hi >= 0 {
		return v
	}
	return F32(clampF(ToFloat(v, 0)))
}

// YawOfForward is the yaw of a forward axis as the client's evaluators give it (0xCD00F0, 0xD23A8B): float32 atan2f(x, z) * 57.29578, in degrees.
func YawOfForward(f Vec3) float64 {
	return F32(float64(float32(math.Atan2(f.X, f.Z))) * 57.29578)
}

// IdentifierIndexClass is STUConfigVarGetTeamFromCGLogicTeam {m_cGLogicTeam (+0x10)}: CODE evaluator 0xCEE930 evaluates m_cGLogicTeam as an object
// (0xF65540: an asset's GUID; a list's first item, recursively; anything else, or no value, 0) and answers the int 0 for the
// identifier 0x0D80000000004D4F, 1 for 0x0D80000000004D50 and -1 for anything else (0xF66E10), never no value. Its uses read
// a Workshop parameter (STUConfigVarGetCGLogicValue) into a team index (1C3C n8, 1DAF n9).
const IdentifierIndexClass = "STUConfigVarGetTeamFromCGLogicTeam"

// identifierIndex is IdentifierIndexClass's value of the evaluated m_cGLogicTeam.
func identifierIndex(v Value) int {
	switch firstAssetGUID(v) {
	case guidname.IdentifierWorkshopTeam1:
		return 0
	case guidname.IdentifierWorkshopTeam2:
		return 1
	}
	return -1
}

// firstAssetGUID is a value read as an object as 0xF65540 does: an asset's GUID, a list's first item's (recursively), else 0.
func firstAssetGUID(v Value) uint64 {
	switch t := v.(type) {
	case Asset:
		return t.GUID
	case Array:
		if len(t) > 0 {
			return firstAssetGUID(t[0])
		}
	}
	return 0
}
