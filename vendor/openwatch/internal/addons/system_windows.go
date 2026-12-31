// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandle = kernel32.NewProc("GetFinalPathNameByHandleW")
	procCreateJobObject          = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
)

const shareAll = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE

// finalPath is the path of an existing file or folder with every link and junction followed. filepath.EvalSymlinks does not
// follow a junction, so Windows is asked.
func finalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	name, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return "", err
	}
	h, err := syscall.CreateFile(name, 0, shareAll, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &os.PathError{Op: "open", Path: abs, Err: err}
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, syscall.MAX_PATH)
	for {
		n, _, err := procGetFinalPathNameByHandle.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
		if n == 0 {
			return "", &os.PathError{Op: "resolve", Path: abs, Err: err}
		}
		if int(n) >= len(buf) {
			buf = make([]uint16, n+1)
			continue
		}
		final := syscall.UTF16ToString(buf[:n])
		if unc, ok := strings.CutPrefix(final, `\\?\UNC\`); ok {
			return `\\` + unc, nil
		}
		return strings.TrimPrefix(final, `\\?\`), nil
	}
}

// jobObject ends every process in it when its last handle closes, so also when this process is killed.
type jobObject struct{ handle syscall.Handle }

func newJob() (*jobObject, error) {
	h, _, err := procCreateJobObject.Call(0, 0) // no attributes: a child does not inherit the handle
	if h == 0 {
		return nil, err
	}
	job := &jobObject{syscall.Handle(h)}
	const (
		extendedLimits = 9 // JobObjectExtendedLimitInformation
		killOnJobClose = 0x2000
	)
	var limits struct {
		perProcessTime, perJobTime int64
		flags                      uint32
		minWorkingSet, maxWorking  uintptr
		activeProcesses            uint32
		affinity                   uintptr
		priority, scheduling       uint32
		io                         [6]uint64
		memory                     [4]uintptr
	}
	limits.flags = killOnJobClose
	r, _, err := procSetInformationJobObject.Call(h, extendedLimits, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if r == 0 {
		job.close()
		return nil, err
	}
	return job, nil
}

// add puts a started process in the job. One that has ended already needs no job.
func (j *jobObject) add(p *os.Process) error {
	const setQuota = 0x0100
	h, err := syscall.OpenProcess(setQuota|syscall.PROCESS_TERMINATE|syscall.SYNCHRONIZE, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	r, _, err := procAssignProcessToJobObject.Call(uintptr(j.handle), uintptr(h))
	if r != 0 {
		return nil
	}
	if event, _ := syscall.WaitForSingleObject(h, 0); event == syscall.WAIT_OBJECT_0 {
		return nil
	}
	return err
}

func (j *jobObject) close() {
	if j != nil && j.handle != 0 {
		syscall.CloseHandle(j.handle)
		j.handle = 0
	}
}

// The job objects end what a program leaves behind, so its process needs no group.
func ownGroup(*exec.Cmd)         {}
func killGroup(p *os.Process)    { _ = p.Kill() }
func sweepGroup(int)             {}
func interrupt(*os.Process) bool { return false }

// stopGrace is how long a program gets to end once its standard input is closed.
const stopGrace = time.Second

var passedOn = []string{"SystemRoot", "windir", "SystemDrive", "PATH", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA",
	"APPDATA", "ComSpec", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE"}

func sameVariable(a, b string) bool { return strings.EqualFold(a, b) }
