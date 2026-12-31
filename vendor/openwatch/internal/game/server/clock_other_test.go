// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package server

// clockAlreadyFine is true: only Windows has a coarse timer, and FineClock does nothing elsewhere, so a step there would only show how busy
// the machine is.
func clockAlreadyFine() bool { return true }
