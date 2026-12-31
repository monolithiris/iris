// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package addons

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// finalPath is the path of an existing file or folder with every link followed.
func finalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// jobObject exists on Windows only; process groups do its work here.
type jobObject struct{}

func newJob() (*jobObject, error)          { return nil, nil }
func (j *jobObject) add(*os.Process) error { return nil }
func (j *jobObject) close()                {}

// ownGroup starts the program in a process group of its own, so that what it starts can be ended with it.
func ownGroup(cmd *exec.Cmd)       { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func killGroup(p *os.Process)      { _ = syscall.Kill(-p.Pid, syscall.SIGKILL) }
func sweepGroup(pid int)           { _ = syscall.Kill(-pid, syscall.SIGKILL) }
func interrupt(p *os.Process) bool { return syscall.Kill(-p.Pid, syscall.SIGINT) == nil }

// stopGrace is how long a program gets to end once it is interrupted.
const stopGrace = 3 * time.Second

var passedOn = []string{"PATH", "HOME", "TMPDIR", "USER", "LOGNAME", "LANG", "TZ"}

func sameVariable(a, b string) bool { return a == b }
