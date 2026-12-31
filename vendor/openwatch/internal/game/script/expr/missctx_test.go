// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"openwatch/internal/game/script/expr"
)

// missCtx asks and knows controllers, but has no entry for any entity (a nil value with true: a miss).
type missCtx struct{ *classCtx }

func (missCtx) Asks() bool                                          { return true }
func (missCtx) Setting(int) expr.Value                              { return nil }
func (missCtx) GameMode() uint64                                    { return 0 }
func (missCtx) Fact(string, uint32, expr.Config) (expr.Value, bool) { return nil, false }
func (missCtx) ControllerOf(uint32) (expr.Value, bool)              { return nil, true }
