// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package audit

import (
	"errors"
	"os"
)

var _ = busy // used by the file locks of the other platforms

const releaseBeforeReplace = false

// openLocked fails: without a file lock the log cannot promise a single writer. Verify still works.
func openLocked(string, bool) (*os.File, error) {
	return nil, errors.New("audit: this platform has no file lock, so a log cannot be opened for writing")
}

func syncDir(string) error { return nil }
