// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package audit

import (
	"errors"
	"os"
	"syscall"
)

// releaseBeforeReplace is true where a file that is open cannot be replaced by a rename.
const releaseBeforeReplace = false

// openLocked opens the log file for reading and appending, creating it if it is absent, and takes an exclusive lock
// on it that readers do not ask for. For a repair the file must exist and is opened for reading only. A file that was
// replaced, as a repair does, between the open and the lock is let go and the one at the path is taken instead.
func openLocked(path string, repair bool) (*os.File, error) {
	flags := os.O_RDWR | os.O_APPEND | os.O_CREATE
	if repair {
		flags = os.O_RDONLY
	}
	for range 5 {
		f, err := os.OpenFile(path, flags, 0o600)
		if err != nil {
			return nil, err
		}
		if err := lock(f); err != nil {
			f.Close()
			return nil, err
		}
		held, err := f.Stat()
		if now, err2 := os.Stat(path); err == nil && err2 == nil && os.SameFile(held, now) {
			return f, nil
		}
		f.Close()
	}
	return nil, busy(path, errors.New("the file keeps being replaced"))
}

func lock(f *os.File) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var lockErr error
	if err := rc.Control(func(fd uintptr) {
		for {
			if lockErr = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB); lockErr != syscall.EINTR {
				return
			}
		}
	}); err != nil {
		return err
	}
	if errors.Is(lockErr, syscall.EWOULDBLOCK) {
		return busy(f.Name(), lockErr)
	}
	return lockErr
}

// syncDir makes a rename in the folder durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
