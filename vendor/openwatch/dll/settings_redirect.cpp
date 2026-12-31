// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Pure Win32 API settings redirection (settings_redirect.h).
#include "settings_redirect.h"

#include <windows.h>

#include <cstdio>
#include <cstring>
#include <cwchar>

#include "log.h"
#include "util.h"

namespace ow {
namespace settingsredirect {

namespace {

constexpr size_t kPathCap = 1024;

struct Rule {
    const wchar_t* from;
    size_t from_len;
    const wchar_t* to;
    size_t to_len;
    const char* label;
};

constexpr Rule kRules[] = {
    {L"Settings_v0.ini", 15, L"ow1Settings.ini", 15, "ow1Settings.ini"},
    {L"GUI_Settings2.ini", 17, L"ow1UISettings.ini", 17, "ow1UISettings.ini"},
};

constexpr wchar_t kParentDir[] = L"settings";
constexpr size_t kParentDirLen = 8;

inline bool IsSep(wchar_t c) { return c == L'\\' || c == L'/'; }

inline wchar_t AsciiLower(wchar_t c) {
    return (c >= L'A' && c <= L'Z') ? static_cast<wchar_t>(c - L'A' + L'a') : c;
}

bool EqualsNoCaseAscii(const wchar_t* a, const wchar_t* b, size_t n) {
    for (size_t i = 0; i < n; i++) {
        if (AsciiLower(a[i]) != AsciiLower(b[i])) return false;
    }
    return true;
}

bool MatchAndRewrite(const wchar_t* path, wchar_t* out, size_t cap, const char** label_out) {
    if (!path || !out || cap == 0) return false;
    size_t len = wcslen(path);
    for (const Rule& r : kRules) {
        // Requires: <sep> "Settings" <sep> <filename>
        size_t need = 1 + kParentDirLen + 1 + r.from_len;
        if (len < need) continue;
        size_t name_pos = len - r.from_len;
        if (!EqualsNoCaseAscii(path + name_pos, r.from, r.from_len)) continue;
        if (!IsSep(path[name_pos - 1])) continue;
        size_t dir_pos = name_pos - 1 - kParentDirLen;
        if (!EqualsNoCaseAscii(path + dir_pos, kParentDir, kParentDirLen)) continue;
        if (!IsSep(path[dir_pos - 1])) continue;
        size_t out_len = name_pos + r.to_len;
        if (out_len + 1 > cap) return false;
        if (out != path) wmemmove(out, path, name_pos);
        wmemcpy(out + name_pos, r.to, r.to_len);
        out[out_len] = L'\0';
        if (label_out) *label_out = r.label;
        return true;
    }
    return false;
}

bool g_installed = false;
RateLogger g_limiter;

void NoteRedirect(const char* api, const char* target_label) {
    uint64_t key = HashText(api) * 1099511628211ull ^ HashText(target_label);
    uint32_t n = g_limiter.Hit(key);
    if (n) log::Write("settings: redirected %s to %s (x%u)", api, target_label, n);
}

// Safely reads a caller path and rewrites it if it matches a settings rule.
// Returns redirected_buf on match, or original path unchanged otherwise.
LPCWSTR MaybeRedirect(const char* api, LPCWSTR path, wchar_t* redirected_buf, size_t cap) {
    if (!path) return path;
    wchar_t copy[kPathCap];
    if (!SafeWString(copy, kPathCap, path)) return path;
    const char* label = nullptr;
    if (!MatchAndRewrite(copy, redirected_buf, cap, &label)) return path;
    NoteRedirect(api, label);
    return redirected_buf;
}

using CreateFileWFn = HANDLE(WINAPI*)(LPCWSTR, DWORD, DWORD, LPSECURITY_ATTRIBUTES, DWORD, DWORD, HANDLE);
using GetFileAttributesWFn = DWORD(WINAPI*)(LPCWSTR);
using GetFileAttributesExWFn = BOOL(WINAPI*)(LPCWSTR, GET_FILEEX_INFO_LEVELS, LPVOID);
using MoveFileExWFn = BOOL(WINAPI*)(LPCWSTR, LPCWSTR, DWORD);
using DeleteFileWFn = BOOL(WINAPI*)(LPCWSTR);

CreateFileWFn o_CreateFileW = nullptr;
GetFileAttributesWFn o_GetFileAttributesW = nullptr;
GetFileAttributesExWFn o_GetFileAttributesExW = nullptr;
MoveFileExWFn o_MoveFileExW = nullptr;
DeleteFileWFn o_DeleteFileW = nullptr;

HANDLE WINAPI Hook_CreateFileW(LPCWSTR file_name, DWORD access, DWORD share, LPSECURITY_ATTRIBUTES sa, DWORD disp,
                               DWORD flags, HANDLE tmpl) {
    wchar_t buf[kPathCap];
    LPCWSTR use = MaybeRedirect("CreateFileW", file_name, buf, kPathCap);
    return o_CreateFileW(use, access, share, sa, disp, flags, tmpl);
}

DWORD WINAPI Hook_GetFileAttributesW(LPCWSTR file_name) {
    wchar_t buf[kPathCap];
    LPCWSTR use = MaybeRedirect("GetFileAttributesW", file_name, buf, kPathCap);
    return o_GetFileAttributesW(use);
}

BOOL WINAPI Hook_GetFileAttributesExW(LPCWSTR file_name, GET_FILEEX_INFO_LEVELS level, LPVOID info) {
    wchar_t buf[kPathCap];
    LPCWSTR use = MaybeRedirect("GetFileAttributesExW", file_name, buf, kPathCap);
    return o_GetFileAttributesExW(use, level, info);
}

BOOL WINAPI Hook_MoveFileExW(LPCWSTR existing_name, LPCWSTR new_name, DWORD flags) {
    wchar_t existing_buf[kPathCap];
    wchar_t new_buf[kPathCap];
    LPCWSTR use_existing = MaybeRedirect("MoveFileExW", existing_name, existing_buf, kPathCap);
    LPCWSTR use_new = MaybeRedirect("MoveFileExW", new_name, new_buf, kPathCap);
    return o_MoveFileExW(use_existing, use_new, flags);
}

BOOL WINAPI Hook_DeleteFileW(LPCWSTR file_name) {
    wchar_t buf[kPathCap];
    LPCWSTR use = MaybeRedirect("DeleteFileW", file_name, buf, kPathCap);
    return o_DeleteFileW(use);
}

const HookSpec kSettingsHooks[] = {
    {L"kernel32.dll", "CreateFileW", reinterpret_cast<void*>(&Hook_CreateFileW),
     reinterpret_cast<void**>(&o_CreateFileW), false},
    {L"kernel32.dll", "GetFileAttributesW", reinterpret_cast<void*>(&Hook_GetFileAttributesW),
     reinterpret_cast<void**>(&o_GetFileAttributesW), false},
    {L"kernel32.dll", "GetFileAttributesExW", reinterpret_cast<void*>(&Hook_GetFileAttributesExW),
     reinterpret_cast<void**>(&o_GetFileAttributesExW), false},
    {L"kernel32.dll", "MoveFileExW", reinterpret_cast<void*>(&Hook_MoveFileExW),
     reinterpret_cast<void**>(&o_MoveFileExW), false},
    {L"kernel32.dll", "DeleteFileW", reinterpret_cast<void*>(&Hook_DeleteFileW),
     reinterpret_cast<void**>(&o_DeleteFileW), false},
};

}  // namespace

bool RedirectSettingsPath(const wchar_t* path, wchar_t* out, size_t cap) {
    return MatchAndRewrite(path, out, cap, nullptr);
}

bool Install(HookResult* result) {
    if (g_installed) {
        memset(result, 0, sizeof *result);
        result->stage = kStageSetup;
        _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "settings redirection is already installed");
        return false;
    }
    if (!InstallAdditionalHooks(kSettingsHooks, sizeof kSettingsHooks / sizeof kSettingsHooks[0], result)) {
        return false;
    }
    g_installed = true;
    return true;
}

}  // namespace settingsredirect
}  // namespace ow
