// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows && !linux

package server

import "errors"

// lastLevelCaches does not know on this system.
func lastLevelCaches() []cache { return nil }

// coreCPUs does not know on this system.
func coreCPUs() []cpuSet { return nil }

// allowedCPUs does not know on this system.
func allowedCPUs() cpuSet { return cpuSet{} }

// setThreadCPUs cannot on this system.
func setThreadCPUs(cpuSet) error { return errors.New("no thread placement here") }

// setThreadFirst does nothing on this system.
func setThreadFirst(bool) error { return nil }

// setProcessCPUs cannot on this system.
func setProcessCPUs(cpuSet) error { return errors.New("no thread placement here") }
