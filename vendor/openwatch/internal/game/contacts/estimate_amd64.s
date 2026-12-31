// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "textflag.h"

// func hwRsqrt(x float32) float32
TEXT ·hwRsqrt(SB), NOSPLIT, $0-12
	MOVSS x+0(FP), X0
	RSQRTSS X0, X0
	MOVSS X0, ret+8(FP)
	RET

// func hwRecip(x float32) float32
TEXT ·hwRecip(SB), NOSPLIT, $0-12
	MOVSS x+0(FP), X0
	RCPSS X0, X0
	MOVSS X0, ret+8(FP)
	RET
