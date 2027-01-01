// overlay.h -- editor overlay DLL path resolution and standard remote-thread DLL injection.
#pragma once
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <windows.h>

#include <string>
#include <vector>

#include "capture.h"

namespace ct {

constexpr const wchar_t* kDefaultOverlayDll = L"overlay\\ow2_overlay.dll";

struct InjectResult {
    bool ok = false;
    bool already_loaded = false;
    DWORD pid = 0;
    std::wstring dll;
    std::vector<std::wstring> preloaded;  // app-local runtime DLLs loaded into target first
    std::string error;
};

// Resolve overlay_dll relative to <base> first, then <exe_dir>, then <repo> (dev fallback).
// found reports whether an existing file was located; when not found the first candidate
// (relative to <base>) is returned for diagnostics.
std::wstring resolve_overlay_dll(const std::wstring& base, const Config& cfg, bool* found = nullptr);

// Module-presence check via Toolhelp32 (read-only).
bool overlay_module_loaded(DWORD pid, const std::wstring& dll_path);

// Standard CreateRemoteThread(LoadLibraryW) injection. Never throws; returns detailed error.
InjectResult inject_dll(DWORD pid, const std::wstring& dll_path);

// Append one line to <base>\logs\overlay-inject.log (creates directories; never throws).
void log_overlay_inject(const std::wstring& base, const std::wstring& message);

}  // namespace ct
