// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

// The opcodes of an expression's bytecode, named by what the evaluator (Run) and the decompiler (Source) do with them.
// The numbers are the client's. 8 and 9, 15 and 16 are handled alike.
const (
	OpEnd             = 0
	OpJump            = 1
	OpAnd             = 2 // short-circuit: keep the top and jump when it is false
	OpOr              = 3 // short-circuit: keep the top and jump when it is true
	OpJumpIfFalse     = 4
	OpJumpIfTrue      = 5
	OpFloat           = 6
	OpIdentifier      = 7
	OpVar             = 8 // the scope comes from the dynamic var
	OpVarAlt          = 9 // handled like OpVar
	OpParentVar       = 10
	OpParentVarByKey  = 11 // instance scope, key from the stack
	OpParentEntityVar = 12 // entity scope, key from the stack
	OpParam           = 13
	OpConfig          = 14
	OpMember          = 15
	OpMemberAlt       = 16 // handled like OpMember
	OpIndex           = 17
	OpCount           = 18
	OpMap             = 19
	OpArray           = 20
	OpParentEntity    = 21
	OpConcat          = 22
	OpAdd             = 23
	OpSub             = 24
	OpMul             = 25
	OpDiv             = 26
	OpMod             = 27
	OpPow             = 28
	OpNeg             = 29
	OpNot             = 30
	OpDeref           = 31
	OpGlobalDeref     = 32
	OpLessEqual       = 33
	OpLess            = 34
	OpGreaterEqual    = 35
	OpGreater         = 36
	OpEqual           = 37
	OpNotEqual        = 38
	OpSqrt            = 39
	OpRadians         = 40
	OpDegrees         = 41
	OpSinRadians      = 42
	OpCosRadians      = 43
	OpTanRadians      = 44
	OpAtan2Radians    = 45
	OpSin             = 46
	OpCos             = 47
	OpTan             = 48
	OpAtan2           = 49
	OpAbs             = 50
	OpMagnitude       = 51
	OpMagnitudeXZ     = 52
	OpDistance        = 53
	OpDistanceXZ      = 54
	OpDot             = 55
	OpCross           = 56
	OpNormalize       = 57
	OpVec3            = 58
	OpHalf4           = 59 // four floats packed as half floats (no authored expression uses it)
	OpX               = 60 // OpX, OpY and OpZ index a vector as op-OpX
	OpY               = 61
	OpZ               = 62
	OpMin             = 63
	OpMax             = 64
	OpClamp           = 65
	OpFloor           = 66
	OpCeil            = 67
	OpRound           = 68
	OpRandom          = 69
	OpRandomInt       = 70
	OpLerp            = 71
	// OpEntityVarByIndex (no operand) pops an index and an entity: that entity's variable EntityVarKey(index). Expression_run
	// case 72: the index cut to int and held in 0..127; as an out var (one
	// value left, the entity) it names the entity-scope variable (index - 129) as a uint16, the descriptor case 32 makes.
	// Workshop global/player variables (Set Global Variable 0x1367: settings entity, 0x4933[0]).
	OpEntityVarByIndex = 72
)
