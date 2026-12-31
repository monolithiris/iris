// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

// OpcodeStatus is one opcode the evaluator (vm.run and its helpers) handles, with its status for the client's implementation
// list (cmd/covdump -ops; statuses implemented partial stub missing). An opcode the table does not name is missing.
type OpcodeStatus struct {
	Op     int
	Name   string
	Status string
}

// Opcodes is the evaluator's opcode table. Guard test (TestOpcodeTableMatchesEvaluator): every opcode constant the evaluator
// files use has a row, and every row's constant is used there.
var Opcodes = []OpcodeStatus{
	{OpJump, "OpJump", "implemented"},
	{OpAnd, "OpAnd", "implemented"},
	{OpOr, "OpOr", "implemented"},
	{OpJumpIfFalse, "OpJumpIfFalse", "implemented"},
	{OpJumpIfTrue, "OpJumpIfTrue", "implemented"},
	{OpFloat, "OpFloat", "implemented"},
	{OpIdentifier, "OpIdentifier", "implemented"},
	{OpVar, "OpVar", "implemented"},
	{OpVarAlt, "OpVarAlt", "implemented"},
	{OpParentVar, "OpParentVar", "implemented"},
	{OpParentVarByKey, "OpParentVarByKey", "implemented"},
	{OpParentEntityVar, "OpParentEntityVar", "implemented"},
	{OpParam, "OpParam", "implemented"},
	{OpConfig, "OpConfig", "implemented"},
	{OpMember, "OpMember", "implemented"},
	{OpMemberAlt, "OpMemberAlt", "implemented"},
	{OpIndex, "OpIndex", "implemented"},
	{OpCount, "OpCount", "implemented"},
	{OpMap, "OpMap", "implemented"},
	{OpArray, "OpArray", "implemented"},
	{OpParentEntity, "OpParentEntity", "implemented"},
	{OpConcat, "OpConcat", "implemented"},
	{OpAdd, "OpAdd", "implemented"},
	{OpSub, "OpSub", "implemented"},
	{OpMul, "OpMul", "implemented"},
	{OpDiv, "OpDiv", "implemented"},
	{OpMod, "OpMod", "implemented"},
	{OpPow, "OpPow", "implemented"},
	{OpNeg, "OpNeg", "implemented"},
	{OpNot, "OpNot", "implemented"},
	{OpDeref, "OpDeref", "implemented"},
	{OpGlobalDeref, "OpGlobalDeref", "implemented"},
	{OpLessEqual, "OpLessEqual", "implemented"},
	{OpLess, "OpLess", "implemented"},
	{OpGreaterEqual, "OpGreaterEqual", "implemented"},
	{OpGreater, "OpGreater", "implemented"},
	{OpEqual, "OpEqual", "implemented"},
	{OpNotEqual, "OpNotEqual", "implemented"},
	{OpSqrt, "OpSqrt", "implemented"},
	{OpRadians, "OpRadians", "implemented"},
	{OpDegrees, "OpDegrees", "implemented"},
	{OpSinRadians, "OpSinRadians", "implemented"},
	{OpCosRadians, "OpCosRadians", "implemented"},
	{OpTanRadians, "OpTanRadians", "implemented"},
	{OpAtan2Radians, "OpAtan2Radians", "implemented"},
	{OpSin, "OpSin", "implemented"},
	{OpCos, "OpCos", "implemented"},
	{OpTan, "OpTan", "implemented"},
	{OpAtan2, "OpAtan2", "implemented"},
	{OpAbs, "OpAbs", "implemented"},
	{OpMagnitude, "OpMagnitude", "implemented"},
	{OpMagnitudeXZ, "OpMagnitudeXZ", "implemented"},
	{OpDistance, "OpDistance", "implemented"},
	{OpDistanceXZ, "OpDistanceXZ", "implemented"},
	{OpDot, "OpDot", "implemented"},
	{OpCross, "OpCross", "implemented"},
	{OpNormalize, "OpNormalize", "implemented"},
	{OpVec3, "OpVec3", "implemented"},
	{OpHalf4, "OpHalf4", "implemented"},
	{OpX, "OpX", "implemented"},
	{OpY, "OpY", "implemented"},
	{OpZ, "OpZ", "implemented"},
	{OpMin, "OpMin", "implemented"},
	{OpMax, "OpMax", "implemented"},
	{OpClamp, "OpClamp", "implemented"},
	{OpFloor, "OpFloor", "implemented"},
	{OpCeil, "OpCeil", "implemented"},
	{OpRound, "OpRound", "implemented"},
	{OpRandom, "OpRandom", "implemented"},
	{OpRandomInt, "OpRandomInt", "implemented"},
	{OpLerp, "OpLerp", "implemented"},
	{OpEntityVarByIndex, "OpEntityVarByIndex", "implemented"},
}
