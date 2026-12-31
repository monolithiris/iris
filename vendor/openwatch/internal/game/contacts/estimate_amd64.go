// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The client's mover and physics normalise with rsqrtps and divide with rcpps, each refined once by a Newton step. Those
// two are the CPU's own 12-bit table estimates, not 1/sqrt(x) and 1/x: a Newton step from the estimate lands up to two
// ulps from a step from the exact value, which the owner's compare sees as a different
// state (live 2026-10-30 desync csv: +0x344 off by 1-2 ulps in 357 of the 419 fully listed move_mismatch rows). So the
// server asks the CPU the same question: on the player's own machine the answers are the client's to the bit (another
// CPU make can round its table differently).

// hwRsqrt is the CPU's.
//
//go:noescape
func hwRsqrt(x float32) float32

// hwRecip is the CPU's rcpss of x (the same lane estimate as rcpps).
//
//go:noescape
func hwRecip(x float32) float32
