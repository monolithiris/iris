// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package logx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// rotatingFile appends to a file and, once it would pass maxBytes, renames it to name.1 (and name.1 to
// name.2, up to backups) and starts a new one. A rotation that fails (another program holds the file, the disk refuses) leaves the
// lines going to the same file, which says so, and is tried again after a part of maxBytes more.
type rotatingFile struct {
	mu       sync.Mutex // guards the file, its size and rotation
	name     string
	maxBytes int64
	rotateAt int64 // the size the next line may not pass without a rotation
	backups  int
	file     *os.File // nil after a failure to open it, which each line tries again
	size     int64
}

// OpenRotating opens a rotating file for lines that are not log lines.
func OpenRotating(name string, maxBytes int64, backups int) (io.WriteCloser, error) {
	r, err := openRotating(name, maxBytes, backups)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func openRotating(name string, maxBytes int64, backups int) (*rotatingFile, error) {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return nil, err
	}
	r := &rotatingFile{name: name, maxBytes: maxBytes, rotateAt: maxBytes, backups: backups}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotatingFile) open() error {
	file, err := os.OpenFile(r.name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	r.file, r.size = file, info.Size()
	return nil
}

func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	if r.size > 0 && r.size+int64(len(p)) > r.rotateAt {
		if err := r.rotate(); err != nil {
			if r.file == nil {
				return 0, err
			}
			r.rotateAt = r.size + r.maxBytes/16
			n, _ := fmt.Fprintf(r.file, "%s ! The log file did not rotate: %v\n", time.Now().Format("15:04:05.000"), err)
			r.size += int64(n)
		}
	}
	n, err := r.file.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate moves the file aside and opens a new one. The file is closed only for the renames: whatever they did, it is open again
// on return unless opening it failed, which leaves it nil.
func (r *rotatingFile) rotate() error {
	err := r.file.Close()
	r.file = nil
	if err == nil {
		err = r.moveAside()
	}
	if err == nil {
		r.rotateAt = r.maxBytes
	}
	return errors.Join(err, r.open())
}

func (r *rotatingFile) moveAside() error {
	if r.backups > 0 {
		for i := r.backups - 1; i >= 1; i-- {
			// A missing backup is the normal case while the history is still short.
			_ = os.Rename(fmt.Sprintf("%s.%d", r.name, i), fmt.Sprintf("%s.%d", r.name, i+1))
		}
		if err := rename(r.name, r.name+".1"); err != nil {
			// Windows refuses the rename while another process holds the file (a viewer tailing it): copy it out and
			// truncate it instead. rotate reopens the file whatever fails, so the log never stops on a closed file.
			if err := copyOut(r.name, r.name+".1"); err != nil {
				return err
			}
			return os.Truncate(r.name, 0)
		}
		return nil
	}
	return os.Remove(r.name)
}

// rename is os.Rename (a test makes it fail as Windows does on a file another process holds).
var rename = os.Rename

// copyOut copies the file name to backup, replacing it.
func copyOut(name, backup string) error {
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(backup)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (r *rotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	return r.file.Close()
}
