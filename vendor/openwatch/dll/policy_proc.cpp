// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The process hooks: unconditionally deny all child process creation. Separate helper processes have network access
// of their own that this DLL cannot police, so every process-creation API is refused. Local crashes are dumped in-process
// by the DLL's own exception filter instead (crashdump.h).
#include <winsock2.h>
#include <windows.h>
#include <shellapi.h>

#include <cstddef>
#include <cstdio>

#include "policy_internal.h"
#include "util.h"

namespace ow {
namespace policy {
namespace internal {

namespace {

constexpr size_t kTextCap = 200;

// ExeEnd is the end of the first ".exe" in line that ends a word, or nullptr.
const char* ExeEnd(const char* line) {
    for (const char* c = line; *c; c++) {
        if (c[0] == '.' && (c[1] | 0x20) == 'e' && (c[2] | 0x20) == 'x' && (c[3] | 0x20) == 'e' && (c[4] == ' ' || !c[4])) {
            return c + 4;
        }
    }
    return nullptr;
}

// A refused start is logged by the file name of its program only: of the program's path, else of the program its
// command line starts with (quoted; or unquoted, up to the first ".exe" that ends a word, as Windows finds a path with
// spaces; else its first word). A folder can name the user and the rest of a command line can hold anything, a token
// among it, so the log says only that there was more.
void RefusedProcess(const char* what, const char* program, const char* command) {
    InterlockedIncrement(&g_tally.processes_refused);
    char first[kTextCap];
    const char* rest = command;
    if (!program[0]) {
        while (*rest == ' ') rest++;
        size_t n = 0;
        if (*rest == '"') {
            rest++;
            while (*rest && *rest != '"' && n + 1 < sizeof first) first[n++] = *rest++;
            if (*rest == '"') rest++;
        } else {
            const char* end = ExeEnd(rest);
            while (*rest && (end ? rest < end : *rest != ' ') && n + 1 < sizeof first) first[n++] = *rest++;
        }
        first[n] = 0;
        program = first;
    }
    while (*rest == ' ') rest++;
    const char* name = program;
    for (const char* c = program; *c; c++) {
        if (*c == '\\' || *c == '/' || *c == ':') name = c + 1;
    }
    char detail[kTextCap + 48];
    const char* more = *rest ? " (its folder and the rest of its command line are not logged)" : " (its folder is not logged)";
    _snprintf_s(detail, sizeof detail, _TRUNCATE, "'%s'%s", name, more);
    Refused(what, detail);
}

void RefusedProcessA(const char* what, const char* program, const char* command) {
    char a[kTextCap], b[kTextCap];
    ReadText(program, a, sizeof a);
    ReadText(command, b, sizeof b);
    RefusedProcess(what, a, b);
}

void RefusedProcessW(const char* what, const wchar_t* program, const wchar_t* command) {
    char a[kTextCap], b[kTextCap];
    ReadTextW(program, a, sizeof a);
    ReadTextW(command, b, sizeof b);
    RefusedProcess(what, a, b);
}

BOOL WINAPI Hook_CreateProcessW(LPCWSTR app, LPWSTR cmd, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL, DWORD, LPVOID,
                                LPCWSTR, LPSTARTUPINFOW, LPPROCESS_INFORMATION) {
    RefusedProcessW("CreateProcessW", app, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_CreateProcessA(LPCSTR app, LPSTR cmd, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL, DWORD, LPVOID,
                                LPCSTR, LPSTARTUPINFOA, LPPROCESS_INFORMATION) {
    RefusedProcessA("CreateProcessA", app, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_CreateProcessAsUserW(HANDLE, LPCWSTR app, LPWSTR cmd, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL,
                                      DWORD, LPVOID, LPCWSTR, LPSTARTUPINFOW, LPPROCESS_INFORMATION) {
    RefusedProcessW("CreateProcessAsUserW", app, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_CreateProcessAsUserA(HANDLE, LPCSTR app, LPSTR cmd, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL,
                                      DWORD, LPVOID, LPCSTR, LPSTARTUPINFOA, LPPROCESS_INFORMATION) {
    RefusedProcessA("CreateProcessAsUserA", app, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

// The account and password arguments are never read.
BOOL WINAPI Hook_CreateProcessWithLogonW(LPCWSTR, LPCWSTR, LPCWSTR, DWORD, LPCWSTR app, LPWSTR cmd, DWORD, LPVOID, LPCWSTR,
                                         LPSTARTUPINFOW, LPPROCESS_INFORMATION) {
    RefusedProcessW("CreateProcessWithLogonW", app, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_CreateProcessWithTokenW(HANDLE, DWORD, LPCWSTR app, LPWSTR cmd, DWORD, LPVOID, LPCWSTR, LPSTARTUPINFOW,
                                         LPPROCESS_INFORMATION) {
    RefusedProcessW("CreateProcessWithTokenW", app, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

UINT WINAPI Hook_WinExec(LPCSTR cmd, UINT) {
    RefusedProcessA("WinExec", nullptr, cmd);
    SetLastError(ERROR_ACCESS_DENIED);
    return ERROR_ACCESS_DENIED;  // a value of 31 or less is a failure
}

HINSTANCE WINAPI Hook_ShellExecuteW(HWND, LPCWSTR, LPCWSTR file, LPCWSTR params, LPCWSTR, INT) {
    RefusedProcessW("ShellExecuteW", file, params);
    SetLastError(ERROR_ACCESS_DENIED);
    return reinterpret_cast<HINSTANCE>(static_cast<INT_PTR>(SE_ERR_ACCESSDENIED));
}

HINSTANCE WINAPI Hook_ShellExecuteA(HWND, LPCSTR, LPCSTR file, LPCSTR params, LPCSTR, INT) {
    RefusedProcessA("ShellExecuteA", file, params);
    SetLastError(ERROR_ACCESS_DENIED);
    return reinterpret_cast<HINSTANCE>(static_cast<INT_PTR>(SE_ERR_ACCESSDENIED));
}

BOOL WINAPI Hook_ShellExecuteExW(SHELLEXECUTEINFOW* info) {
    SHELLEXECUTEINFOW copy = {};
    if (info && SafeCopy(&copy, info, sizeof copy)) {
        RefusedProcessW("ShellExecuteExW", copy.lpFile, copy.lpParameters);
        HINSTANCE denied = reinterpret_cast<HINSTANCE>(static_cast<INT_PTR>(SE_ERR_ACCESSDENIED));
        SafeCopy(reinterpret_cast<char*>(info) + offsetof(SHELLEXECUTEINFOW, hInstApp), &denied, sizeof denied);
    } else {
        RefusedProcessW("ShellExecuteExW", nullptr, nullptr);
    }
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_ShellExecuteExA(SHELLEXECUTEINFOA* info) {
    SHELLEXECUTEINFOA copy = {};
    if (info && SafeCopy(&copy, info, sizeof copy)) {
        RefusedProcessA("ShellExecuteExA", copy.lpFile, copy.lpParameters);
        HINSTANCE denied = reinterpret_cast<HINSTANCE>(static_cast<INT_PTR>(SE_ERR_ACCESSDENIED));
        SafeCopy(reinterpret_cast<char*>(info) + offsetof(SHELLEXECUTEINFOA, hInstApp), &denied, sizeof denied);
    } else {
        RefusedProcessA("ShellExecuteExA", nullptr, nullptr);
    }
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

#ifndef WDA_NONE
#define WDA_NONE 0x00000000
#endif

static BOOL(WINAPI* Orig_SetWindowDisplayAffinity)(HWND, DWORD) = nullptr;
static BOOL(WINAPI* Orig_NtUserSetWindowDisplayAffinity)(HWND, DWORD) = nullptr;

// Refuses non-zero display affinity (WDA_MONITOR / WDA_EXCLUDEFROMCAPTURE) so neither a remote server nor legacy
// message 20819 can black out screenshots, recordings, or screen shares.
BOOL WINAPI Hook_SetWindowDisplayAffinity(HWND hwnd, DWORD affinity) {
    if (affinity != WDA_NONE) {
        Refused("SetWindowDisplayAffinity", "capture-block");
        SetLastError(ERROR_SUCCESS);
        return TRUE;
    }
    return Orig_SetWindowDisplayAffinity ? Orig_SetWindowDisplayAffinity(hwnd, affinity) : TRUE;
}

BOOL WINAPI Hook_NtUserSetWindowDisplayAffinity(HWND hwnd, DWORD affinity) {
    if (affinity != WDA_NONE) {
        Refused("NtUserSetWindowDisplayAffinity", "capture-block");
        SetLastError(ERROR_SUCCESS);
        return TRUE;
    }
    return Orig_NtUserSetWindowDisplayAffinity ? Orig_NtUserSetWindowDisplayAffinity(hwnd, affinity) : TRUE;
}

#define PROCESS_HOOK(module, name) { module, #name, reinterpret_cast<void*>(&Hook_##name), nullptr, false }

}  // namespace

const HookSpec kProcessHooks[] = {
    PROCESS_HOOK(L"kernel32.dll", CreateProcessW),
    PROCESS_HOOK(L"kernel32.dll", CreateProcessA),
    PROCESS_HOOK(L"kernel32.dll", WinExec),
    PROCESS_HOOK(L"advapi32.dll", CreateProcessAsUserW),
    PROCESS_HOOK(L"advapi32.dll", CreateProcessAsUserA),
    PROCESS_HOOK(L"advapi32.dll", CreateProcessWithLogonW),
    PROCESS_HOOK(L"advapi32.dll", CreateProcessWithTokenW),
    PROCESS_HOOK(L"shell32.dll", ShellExecuteW),
    PROCESS_HOOK(L"shell32.dll", ShellExecuteA),
    PROCESS_HOOK(L"shell32.dll", ShellExecuteExW),
    PROCESS_HOOK(L"shell32.dll", ShellExecuteExA),
    {L"user32.dll", "SetWindowDisplayAffinity", reinterpret_cast<void*>(&Hook_SetWindowDisplayAffinity),
     reinterpret_cast<void**>(&Orig_SetWindowDisplayAffinity), true},
    {L"win32u.dll", "NtUserSetWindowDisplayAffinity", reinterpret_cast<void*>(&Hook_NtUserSetWindowDisplayAffinity),
     reinterpret_cast<void**>(&Orig_NtUserSetWindowDisplayAffinity), true},
};
const size_t kProcessHookCount = sizeof kProcessHooks / sizeof kProcessHooks[0];

}  // namespace internal
}  // namespace policy
}  // namespace ow
