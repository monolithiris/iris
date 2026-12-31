// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build windows

package launcher

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// samePath reports whether two Windows paths are spelled alike as far as it matters: the case, the separators, a leading
// \\?\ and dots in the path do not.
func samePath(a, b string) bool {
	clean := func(s string) string { return strings.ToLower(filepath.Clean(strings.TrimPrefix(s, `\\?\`))) }
	return clean(a) == clean(b)
}

const (
	createSuspended = 0x00000004

	memCommit     = 0x1000
	memReserve    = 0x2000
	memRelease    = 0x8000
	pageReadWrite = 0x04
	waitObject0   = 0
	waitTimeout   = 0x102
	stillActive   = 259

	// JobObjectExtendedLimitInformation: end every process of the job when its last handle closes, and cap active
	// processes to 1 so the game cannot spawn child processes even by bypassing user-mode hooks via direct syscalls.
	jobObjectExtendedLimitInformation = 9
	jobLimitActiveProcess             = 0x00000008
	jobLimitKillOnJobClose            = 0x2000

	// Offsets in the 64-bit process environment block and loader tables that the module list is read through.
	pebLdr       = 0x18
	ldrLoadOrder = 0x10 // PEB_LDR_DATA.InLoadOrderModuleList
	entryDllBase = 0x30 // LDR_DATA_TABLE_ENTRY.DllBase (InLoadOrderLinks is at 0)
	entryName    = 0x48 // LDR_DATA_TABLE_ENTRY.FullDllName, a UNICODE_STRING
	maxModules   = 4096
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")

	procVirtualAllocEx            = kernel32.NewProc("VirtualAllocEx")
	procVirtualFreeEx             = kernel32.NewProc("VirtualFreeEx")
	procReadProcessMemory         = kernel32.NewProc("ReadProcessMemory")
	procWriteProcessMemory        = kernel32.NewProc("WriteProcessMemory")
	procCreateRemoteThread        = kernel32.NewProc("CreateRemoteThread")
	procGetExitCodeThread         = kernel32.NewProc("GetExitCodeThread")
	procResumeThread              = kernel32.NewProc("ResumeThread")
	procTerminateProcess          = kernel32.NewProc("TerminateProcess")
	procLoadLibraryW              = kernel32.NewProc("LoadLibraryW")
	procCreateJobObjectW          = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject   = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject  = kernel32.NewProc("AssignProcessToJobObject")
	procNtQueryInformationProcess = ntdll.NewProc("NtQueryInformationProcess")
)

// JOBOBJECT_BASIC_LIMIT_INFORMATION as laid out in a 64-bit process: 64 bytes.
type jobBasicLimits struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

// IO_COUNTERS: 48 bytes.
type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

// JOBOBJECT_EXTENDED_LIMIT_INFORMATION as laid out in a 64-bit process: 144 bytes.
type jobExtendedLimits struct {
	BasicLimitInformation jobBasicLimits
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type windowsSystem struct{}

// NewSystem is the launcher's view of Windows.
func NewSystem() System { return windowsSystem{} }

var procGetUserDefaultLocaleName = kernel32.NewProc("GetUserDefaultLocaleName")

// UserLocale is the Windows user's language as a game code such as "enUS", "" when it cannot be read.
func UserLocale() string {
	var name [85]uint16 // LOCALE_NAME_MAX_LENGTH
	n, _, _ := procGetUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if n == 0 || int(n) > len(name) {
		return ""
	}
	return LocaleFromTag(syscall.UTF16ToString(name[:n]))
}

type windowsProcess struct {
	pid     int
	process syscall.Handle
	thread  syscall.Handle
	job     syscall.Handle // kept open until the launcher ends, which ends the game with it; Close leaves it
	jobErr  error          // why the game is not in the job, nil when it is
}

// makeLauncherJob makes a job whose processes end when its last handle is closed. When limitActiveProcess is true
// (for the game process), it also enforces ActiveProcessLimit = 1 so the game cannot spawn child processes via direct
// syscalls; if the OS/Wine rejects ActiveProcessLimit, it falls back to KillOnJobClose alone so the tie still holds.
func makeLauncherJob(limitActiveProcess bool) (syscall.Handle, error) {
	r, _, e := procCreateJobObjectW.Call(0, 0)
	if r == 0 {
		return 0, fmt.Errorf("cannot make a job for the process: %v", e)
	}
	job := syscall.Handle(r)
	var limits jobExtendedLimits
	if limitActiveProcess {
		limits.BasicLimitInformation.LimitFlags = jobLimitKillOnJobClose | jobLimitActiveProcess
		limits.BasicLimitInformation.ActiveProcessLimit = 1
		if r, _, _ := procSetInformationJobObject.Call(uintptr(job), jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); r != 0 {
			return job, nil
		}
		// Fallback for older Wine/Proton builds that do not support JOB_OBJECT_LIMIT_ACTIVE_PROCESS.
		limits = jobExtendedLimits{}
	}
	limits.BasicLimitInformation.LimitFlags = jobLimitKillOnJobClose
	if r, _, e := procSetInformationJobObject.Call(uintptr(job), jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); r == 0 {
		syscall.CloseHandle(job)
		return 0, fmt.Errorf("cannot set the job to end the process with the launcher: %v", e)
	}
	return job, nil
}

// launcherJob makes a job for the game process (KillOnJobClose + ActiveProcessLimit = 1). Its handle is not inheritable.
func launcherJob() (syscall.Handle, error) { return makeLauncherJob(true) }

func (windowsSystem) Start(path string, args []string, dir string) (Process, error) {
	app, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	line := syscall.EscapeArg(path)
	for _, arg := range args {
		line += " " + syscall.EscapeArg(arg)
	}
	command, err := syscall.UTF16PtrFromString(line)
	if err != nil {
		return nil, err
	}
	folder, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	var startup syscall.StartupInfo
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var info syscall.ProcessInformation
	// The job is made first, so that only putting the game in it lies between its start and its tie to the launcher.
	job, jobErr := launcherJob()
	if err := syscall.CreateProcess(app, command, nil, nil, false, createSuspended, nil, folder, &startup, &info); err != nil {
		if job != 0 {
			syscall.CloseHandle(job)
		}
		return nil, err
	}
	if jobErr == nil {
		if r, _, e := procAssignProcessToJobObject.Call(uintptr(job), uintptr(info.Process)); r == 0 {
			syscall.CloseHandle(job)
			job, jobErr = 0, fmt.Errorf("cannot put the game in its job: %v", e)
		}
	}
	return &windowsProcess{pid: int(info.ProcessId), process: info.Process, thread: info.Thread, job: job, jobErr: jobErr}, nil
}

func (p *windowsProcess) PID() int { return p.pid }

type jobCloser struct {
	mu     sync.Mutex
	handle syscall.Handle
}

func (j *jobCloser) Close() error {
	j.mu.Lock()
	h := j.handle
	j.handle = 0
	j.mu.Unlock()
	if h == 0 {
		return nil
	}
	return syscall.CloseHandle(h)
}

// EndWithThisProcessHandle ties a helper process (such as ssh.exe) to this launcher with KillOnJobClose only
// (never ActiveProcessLimit=1, so OpenSSH can spawn conhost/askpass helpers) and returns a Closer that releases
// the kernel Job handle once the helper has exited.
func EndWithThisProcessHandle(pid int) (io.Closer, error) {
	job, err := makeLauncherJob(false)
	if err != nil {
		return nil, err
	}
	const processSetQuota, processTerminate = 0x0100, 0x0001
	h, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(pid))
	if err != nil {
		syscall.CloseHandle(job)
		return nil, err
	}
	defer syscall.CloseHandle(h)
	if r, _, e := procAssignProcessToJobObject.Call(uintptr(job), uintptr(h)); r == 0 {
		syscall.CloseHandle(job)
		return nil, e
	}
	return &jobCloser{handle: job}, nil
}

// EndWithThisProcess ties a process this one started to it: the process ends when this one does, however this one ends
// (a helper such as an SSH client, whose ports would be held otherwise).
func EndWithThisProcess(pid int) error {
	_, err := EndWithThisProcessHandle(pid)
	return err
}

// JobError is why the game is not tied to the launcher, nil when it is. A game that is not tied stays as it is, suspended
// or running, when the launcher is killed.
func (p *windowsProcess) JobError() error { return p.jobErr }

func (p *windowsProcess) ReadMemory(address uint64, n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	var got uintptr
	r, _, e := procReadProcessMemory.Call(uintptr(p.process), uintptr(address), uintptr(unsafe.Pointer(&buf[0])), uintptr(n), uintptr(unsafe.Pointer(&got)))
	if r == 0 || int(got) != n {
		return nil, fmt.Errorf("cannot read %d bytes of the game at 0x%X: %v", n, address, e)
	}
	return buf, nil
}

func (p *windowsProcess) write(address uint64, data []byte) (uintptr, syscall.Errno) {
	var written uintptr
	r, _, e := procWriteProcessMemory.Call(uintptr(p.process), uintptr(address), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&written)))
	if r == 0 {
		errno, _ := e.(syscall.Errno)
		if errno == 0 {
			errno = syscall.EINVAL
		}
		return written, errno
	}
	return written, 0
}

// WriteMemory writes data into allocated read-write memory in the game process.
func (p *windowsProcess) WriteMemory(address uint64, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	written, errno := p.write(address, data)
	if errno != 0 || int(written) != len(data) {
		return fmt.Errorf("cannot write %d bytes of the game at 0x%X: %v", len(data), address, errno)
	}
	return nil
}

func (p *windowsProcess) Alloc(n int) (uint64, error) {
	r, _, e := procVirtualAllocEx.Call(uintptr(p.process), 0, uintptr(n), memCommit|memReserve, pageReadWrite)
	if r == 0 {
		return 0, fmt.Errorf("cannot make %d bytes in the game: %v", n, e)
	}
	return uint64(r), nil
}

func (p *windowsProcess) free(address uint64) {
	procVirtualFreeEx.Call(uintptr(p.process), uintptr(address), 0, memRelease)
}

func (p *windowsProcess) peb() (uint64, error) {
	var info [6]uintptr // PROCESS_BASIC_INFORMATION: the exit status, the PEB address, and four more
	status, _, _ := procNtQueryInformationProcess.Call(uintptr(p.process), 0, uintptr(unsafe.Pointer(&info[0])), unsafe.Sizeof(info), 0)
	if status != 0 || info[1] == 0 {
		return 0, fmt.Errorf("the game's process block cannot be found (status 0x%X)", status)
	}
	return uint64(info[1]), nil
}

func (p *windowsProcess) readU64(address uint64) (uint64, error) {
	b, err := p.ReadMemory(address, 8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b), nil
}

// module is a DLL or executable loaded in the game.
type module struct {
	base uint64
	path string
}

// modules reads the game's own list of loaded modules from its process environment block. The list exists once the
// game's loader has started, which a remote thread starts.
func (p *windowsProcess) modules() ([]module, error) {
	peb, err := p.peb()
	if err != nil {
		return nil, err
	}
	ldr, err := p.readU64(peb + pebLdr)
	if err != nil {
		return nil, err
	}
	if ldr == 0 {
		return nil, errors.New("the game's loader has not started")
	}
	head := ldr + ldrLoadOrder
	entry, err := p.readU64(head)
	if err != nil {
		return nil, err
	}
	var out []module
	for i := 0; entry != head && entry != 0 && i < maxModules; i++ {
		base, err := p.readU64(entry + entryDllBase)
		if err != nil {
			return nil, err
		}
		header, err := p.ReadMemory(entry+entryName, 16)
		if err != nil {
			return nil, err
		}
		length := int(binary.LittleEndian.Uint16(header[0:])) &^ 1
		buffer := binary.LittleEndian.Uint64(header[8:])
		name := ""
		if length > 0 && buffer != 0 && length <= 2*syscall.MAX_LONG_PATH {
			raw, err := p.ReadMemory(buffer, length)
			if err != nil {
				return nil, err
			}
			wide := make([]uint16, length/2)
			for j := range wide {
				wide[j] = binary.LittleEndian.Uint16(raw[2*j:])
			}
			name = string(utf16.Decode(wide))
		}
		out = append(out, module{base: base, path: name})
		if entry, err = p.readU64(entry); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *windowsProcess) spawn(entry, argument uint64, timeout time.Duration) (uint32, error) {
	var id uint32
	thread, _, e := procCreateRemoteThread.Call(uintptr(p.process), 0, 0, uintptr(entry), uintptr(argument), 0, uintptr(unsafe.Pointer(&id)))
	if thread == 0 {
		return 0, fmt.Errorf("cannot start a thread in the game: %v", e)
	}
	handle := syscall.Handle(thread)
	defer syscall.CloseHandle(handle)
	event, err := syscall.WaitForSingleObject(handle, uint32(timeout.Milliseconds()))
	if err != nil {
		return 0, err
	}
	if event != waitObject0 {
		return 0, fmt.Errorf("the thread did not finish in %v", timeout)
	}
	var code uint32
	if r, _, e := procGetExitCodeThread.Call(uintptr(handle), uintptr(unsafe.Pointer(&code))); r == 0 {
		return 0, fmt.Errorf("cannot read the thread's exit code: %v", e)
	}
	return code, nil
}

func (p *windowsProcess) Call(entry, argument uint64, timeout time.Duration) (uint32, error) {
	return p.spawn(entry, argument, timeout)
}

// LoadLibrary runs LoadLibraryW of this process's kernel32 in the game, which maps system DLLs at one address in every
// process of a boot, and finds the DLL in the game's own list of modules.
func (p *windowsProcess) LoadLibrary(path string, timeout time.Duration) (uint64, error) {
	if err := procLoadLibraryW.Find(); err != nil {
		return 0, err
	}
	wide, err := syscall.UTF16FromString(path)
	if err != nil {
		return 0, err
	}
	remote, err := p.Alloc(2 * len(wide))
	if err != nil {
		return 0, err
	}
	raw := make([]byte, 2*len(wide))
	for i, c := range wide {
		binary.LittleEndian.PutUint16(raw[2*i:], c)
	}
	if err := p.WriteMemory(remote, raw); err != nil {
		p.free(remote)
		return 0, err
	}
	code, err := p.spawn(uint64(procLoadLibraryW.Addr()), remote, timeout)
	if err != nil {
		return 0, err // the loader may still be reading the path: it is not freed
	}
	p.free(remote)
	if code == 0 {
		return 0, fmt.Errorf("LoadLibrary failed in the game for %s", path)
	}
	modules, err := p.modules()
	if err != nil {
		return 0, err
	}
	for _, m := range modules {
		if samePath(m.path, path) {
			return m.base, nil
		}
	}
	return 0, fmt.Errorf("%s is not among the game's modules after it was loaded", path)
}

func (p *windowsProcess) Resume() error {
	r, _, e := procResumeThread.Call(uintptr(p.thread))
	if int32(r) == -1 {
		return fmt.Errorf("cannot resume the game's thread: %v", e)
	}
	return nil
}

func (p *windowsProcess) Kill() error {
	if r, _, e := procTerminateProcess.Call(uintptr(p.process), 1); r == 0 {
		// A process that has ended already is no failure.
		if code, exited, _ := p.Wait(0); exited && code != stillActive {
			return nil
		}
		return fmt.Errorf("cannot end the game: %v", e)
	}
	p.Wait(5 * time.Second)
	return nil
}

func (p *windowsProcess) Wait(timeout time.Duration) (uint32, bool, error) {
	milliseconds := uint32(syscall.INFINITE)
	if timeout >= 0 {
		milliseconds = uint32(min(timeout.Milliseconds(), int64(syscall.INFINITE)-1))
	}
	event, err := syscall.WaitForSingleObject(p.process, milliseconds)
	if err != nil {
		return 0, false, err
	}
	if event == waitTimeout {
		return 0, false, nil
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(p.process, &code); err != nil {
		return 0, true, err
	}
	return code, true, nil
}

// Close releases the handles to the game, not the job's: that stays open until the launcher ends.
func (p *windowsProcess) Close() error {
	var first error
	for _, h := range []*syscall.Handle{&p.thread, &p.process} {
		if *h != 0 {
			if err := syscall.CloseHandle(*h); err != nil && first == nil {
				first = err
			}
			*h = 0
		}
	}
	return first
}
