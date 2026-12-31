// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package audit

import (
	"errors"
	"os"
	"syscall"
)

const (
	errorSharingViolation syscall.Errno = 32
	errorLockViolation    syscall.Errno = 33
)

// releaseBeforeReplace is true where a file that is open cannot be replaced by a rename.
const releaseBeforeReplace = true

// openLocked opens the log file for reading and appending, creating it if it is absent, in a share mode that lets
// others read it but not write it. For a repair it opens an existing file, with write access too, so that a second
// repair or an Open, which are refused by the share mode, cannot share it.
func openLocked(path string, repair bool) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	access, disposition := uint32(syscall.GENERIC_READ|syscall.FILE_APPEND_DATA), uint32(syscall.OPEN_ALWAYS)
	if repair {
		access, disposition = syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.OPEN_EXISTING
	}
	h, err := syscall.CreateFile(name, access, syscall.FILE_SHARE_READ, nil, disposition, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, errorSharingViolation) || errors.Is(err, errorLockViolation) {
			return nil, busy(path, err)
		}
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// syncDir makes a rename in the folder durable, where the system lets a program ask for it.
// Windows has no folder sync, so a crash right after a repair's rename can undo it; the next Repair redoes it.
func syncDir(string) error { return nil }
