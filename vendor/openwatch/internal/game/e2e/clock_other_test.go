// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package e2e

import "time"

// precise is time.Now here, which already reads to the nanosecond (clock_windows_test.go).
type precise time.Time

func preciseNow() precise { return precise(time.Now()) }

// since is the time from p to now.
func (p precise) since() time.Duration { return time.Since(time.Time(p)) }
