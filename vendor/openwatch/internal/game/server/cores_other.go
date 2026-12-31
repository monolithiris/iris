// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows && !linux

package server

import "errors"

// physicalCores does not know on this system.
func physicalCores() int { return 0 }

// physicalMemory does not know on this system.
func physicalMemory() uint64 { return 0 }

// fineClock does nothing here.
func fineClock() error { return nil }

// setPriorityClass cannot on this system.
func setPriorityClass(uint32) error { return errors.New("no priority classes here") }
