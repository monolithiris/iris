// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Local crash dumps written in-process when external crash reporters are blocked by the process policy.
// Because child process creation is denied (policy_proc.cpp), an application's own crash handler may stall waiting for an
// external reporter. This module keeps the DLL's exception filter active (InstallFilter) so unhandled exceptions write a
// local minidump and stack trace next to the log, then terminate with the exception code. Recent first-chance exceptions
// are also kept (copied only, never handled) for Write, which has no exception of its own.
#pragma once

#include <winsock2.h>
#include <windows.h>

#include <cstddef>

namespace ow {
struct HookSpec;
namespace crashdump {

// Loads dbghelp from the system folder and starts keeping the last exceptions. Dumps go next to log_path: its name
// without ".log", then "-crash-N.dmp". False when dbghelp or the recorder is not available (nothing is written then).
bool Arm(const wchar_t* log_path);

// Writes one minidump of this process (at most kMaxDumps per process) and logs the kept exceptions. path receives the
// dump's path when not null. False when not armed, past the limit or the file could not be written.
constexpr unsigned kMaxDumps = 3;
bool Write(const char* reason, wchar_t* path, size_t cap);

// The hook on SetUnhandledExceptionFilter, installed with the policy's hooks: the host's calls only record their
// filter, which is never called, so the DLL's filter stays the process's.
const HookSpec* FilterHook();

// Makes the DLL's filter (Fatal, then the end of the process with the exception code) the process's. False when not
// armed or the hook is not installed.
bool InstallFilter();

// The crash's own dump ("<log>-crash-fatal.dmp", once per process, outside kMaxDumps) and log lines: the code, address,
// thread, and the stack's frames by module and offset (module+RVA). The log is flushed. Does not end the process.
bool Fatal(EXCEPTION_POINTERS* info, wchar_t* path, size_t cap);

// Starts a thread that writes one dump ("<log>-hang.dmp") when the application's window has not answered for timeout_ms.
bool StartWatchdog(unsigned timeout_ms);

// The frames of the stack from a context, unwound by the unwind data (the first is the context's address).
size_t Frames(const CONTEXT& start, unsigned long long* out, size_t cap);

// The qwords in [words, words + count) that point into [lo, hi): return addresses into code that has no unwind data.
size_t Scan(const unsigned long long* words, size_t count, unsigned long long lo, unsigned long long hi,
            unsigned long long* out, size_t cap);

// "<log_path without .log>-<tag>.dmp".
bool TagPath(const wchar_t* log_path, const wchar_t* tag, wchar_t* out, size_t cap);

// The dump path for log_path and dump number n (1-based): "<log_path without .log>-crash-<n>.dmp".
bool DumpPath(const wchar_t* log_path, unsigned n, wchar_t* out, size_t cap);

}  // namespace crashdump
}  // namespace ow
