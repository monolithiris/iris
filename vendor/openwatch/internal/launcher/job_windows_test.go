// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package launcher

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// How it works: the test binary starts itself as a launcher (OW_JOB_HELPER chooses that in TestMain). That launcher starts
// the binary once more, as its game, with the real Start, prints the game's process id and waits to be killed. The game stays
// suspended: none of its code runs and nothing is loaded into it.

const (
	accessTerminate   = 0x0001
	accessSynchronize = 0x00100000
)

func TestMain(m *testing.M) {
	if os.Getenv("OW_JOB_HELPER") == "1" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Println(err)
			os.Exit(2)
		}
		game, err := windowsSystem{}.Start(exe, []string{"-test.run=^$"}, filepath.Dir(exe))
		if err != nil {
			fmt.Println(err)
			os.Exit(2)
		}
		fmt.Printf("game %d\n", game.PID())
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// endProcess ends the process the handle is for if it still runs, waits for it to be gone and lets go of the handle.
func endProcess(h syscall.Handle) {
	syscall.TerminateProcess(h, 1)
	syscall.WaitForSingleObject(h, 5000)
	syscall.CloseHandle(h)
}

// Catches: a game that outlives its launcher and goes on with no policy around it.
// Oracle: Windows' own handling of a job object, on a real child process.
func TestAGameEndsWhenItsLauncherIsKilled(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helper := exec.Command(exe, "-test.run=^$")
	helper.Env = append(os.Environ(), "OW_JOB_HELPER=1")
	said, err := helper.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		helper.Process.Kill()
		helper.Wait()
	})
	stuck := time.AfterFunc(30*time.Second, func() { helper.Process.Kill() })
	defer stuck.Stop()

	line, readErr := bufio.NewReader(said).ReadString('\n')
	var pid uint32
	if _, err := fmt.Sscanf(line, "game %d", &pid); err != nil {
		t.Fatalf("the launcher did not say its game's process id: %q, %v", line, readErr)
	}
	game, err := syscall.OpenProcess(accessTerminate|accessSynchronize, false, pid)
	if err != nil {
		t.Fatalf("the game cannot be opened: %v", err)
	}
	t.Cleanup(func() { endProcess(game) })

	if event, err := syscall.WaitForSingleObject(game, 0); event != waitTimeout || err != nil {
		t.Fatalf("the game had ended while its launcher still ran: wait %#x, %v", event, err)
	}
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	helper.Wait()
	if event, err := syscall.WaitForSingleObject(game, 5000); event != waitObject0 || err != nil {
		t.Fatalf("the game did not end when its launcher was killed: wait %#x, %v", event, err)
	}
}

// Catches: launcherJob omitting JOB_OBJECT_LIMIT_ACTIVE_PROCESS=1, which would allow direct syscalls to spawn child processes.
func TestLauncherJobEnforcesActiveProcessLimit(t *testing.T) {
	job, err := launcherJob()
	if err != nil {
		t.Fatalf("launcherJob: %v", err)
	}
	defer syscall.CloseHandle(job)

	procQuery := kernel32.NewProc("QueryInformationJobObject")
	var got jobExtendedLimits
	var written uint32
	r, _, e := procQuery.Call(
		uintptr(job),
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&got)),
		unsafe.Sizeof(got),
		uintptr(unsafe.Pointer(&written)),
	)
	if r == 0 {
		t.Fatalf("QueryInformationJobObject: %v", e)
	}
	wantFlags := uint32(jobLimitKillOnJobClose | jobLimitActiveProcess)
	if got.BasicLimitInformation.LimitFlags&wantFlags != wantFlags {
		t.Fatalf("LimitFlags = %#x, want bits %#x set", got.BasicLimitInformation.LimitFlags, wantFlags)
	}
	if got.BasicLimitInformation.ActiveProcessLimit != 1 {
		t.Fatalf("ActiveProcessLimit = %d, want 1", got.BasicLimitInformation.ActiveProcessLimit)
	}
}

// Catches: helper processes (such as ssh.exe with ProxyCommand) getting ActiveProcessLimit=1 instead of KillOnJobClose alone.
func TestHelperJobSetsKillOnCloseWithoutActiveProcessLimit(t *testing.T) {
	job, err := makeLauncherJob(false)
	if err != nil {
		t.Fatalf("makeLauncherJob(false): %v", err)
	}
	defer syscall.CloseHandle(job)

	procQuery := kernel32.NewProc("QueryInformationJobObject")
	var got jobExtendedLimits
	var written uint32
	r, _, e := procQuery.Call(
		uintptr(job),
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&got)),
		unsafe.Sizeof(got),
		uintptr(unsafe.Pointer(&written)),
	)
	if r == 0 {
		t.Fatalf("QueryInformationJobObject: %v", e)
	}
	if got.BasicLimitInformation.LimitFlags&jobLimitKillOnJobClose == 0 {
		t.Fatalf("LimitFlags = %#x, want jobLimitKillOnJobClose set", got.BasicLimitInformation.LimitFlags)
	}
	if got.BasicLimitInformation.LimitFlags&jobLimitActiveProcess != 0 {
		t.Fatalf("LimitFlags = %#x, helper job must NOT set jobLimitActiveProcess", got.BasicLimitInformation.LimitFlags)
	}
}
