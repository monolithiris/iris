// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

// Operand bytes per opcode (the rest have none).
func operands(op int) int {
	switch op {
	case OpJump, OpAnd, OpOr, OpJumpIfFalse, OpJumpIfTrue, OpFloat, OpIdentifier, OpVar, OpVarAlt, OpParentVarByKey, OpParentEntityVar, OpParam, OpConfig, OpMap, OpArray, OpParentEntity:
		return 1
	case OpParentVar:
		return 2
	}
	return 0
}

func isUnaryOp(op int) bool {
	switch op {
	case OpNeg, OpNot, OpSqrt, OpRadians, OpDegrees, OpSinRadians, OpCosRadians, OpTanRadians, OpSin, OpCos, OpTan, OpAbs, OpMagnitude, OpMagnitudeXZ, OpNormalize, OpX, OpY, OpZ, OpFloor, OpCeil, OpRound:
		return true
	}
	return false
}
