// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package fileutil

import (
	"fmt"
	"os"
	"syscall"
)

// MakePrivate gives the folder dir an access list of its own, protected from inheritance, that lets in only the
// current user and the system, and that every file and folder in it inherits, replacing what they had inherited. It
// writes nothing when dir already has that list. Elsewhere than Windows it sets dir's mode to 0700.
func MakePrivate(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("fileutil: %s is not a folder", dir)
	}
	return os.Chmod(dir, 0o700)
}

// IsPrivate reports whether the folder dir has the access list MakePrivate gives it: here, no access for group or others.
func IsPrivate(dir string) (bool, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	return info.Mode().Perm()&0o077 == 0, nil
}

// CheckOwner returns an error when path belongs to an account other than the current user, the system or the
// Administrators group (Windows), or other than the current user or root (elsewhere). The error names path and says
// that it belongs to another account, and holds no account name or SID.
func CheckOwner(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("fileutil: cannot tell who owns %s", path)
	}
	if stat.Uid != 0 && int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("fileutil: %s belongs to another account", path)
	}
	return nil
}
