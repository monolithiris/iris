// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"path/filepath"
	"runtime"
	"strings"
)

// BuildKey identifies the build configuration captured when the reader opened.
// It does not reread the install's active metadata.
func (in *Install) BuildKey() string {
	if in == nil || in.Info == nil {
		return ""
	}
	return in.Info.activeBuildKey()
}

// InstallPath returns the normalized canonical path of an install root.
func InstallPath(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	abs = filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs, nil
}
