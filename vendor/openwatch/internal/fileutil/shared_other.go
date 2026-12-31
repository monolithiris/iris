// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package fileutil

// inUse reports whether err is another process holding the file: on these systems a file being read by one process
// never keeps another from reading it.
func inUse(error) bool { return false }
