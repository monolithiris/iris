// overlay.cpp
#include "overlay.h"

#include <tlhelp32.h>

#include <cstdio>
#include <vector>

#include "util.h"

namespace ct {

namespace {

std::wstring full_path_w(const std::wstring& p) {
    if (p.empty()) return p;
    wchar_t buf[4096];
    DWORD n = GetFullPathNameW(p.c_str(), _countof(buf), buf, nullptr);
    if (n > 0 && n < _countof(buf)) return std::wstring(buf, n);
    return p;
}

std::string err_text(const char* what, DWORD e) {
    char b[160];
    _snprintf_s(b, sizeof(b), _TRUNCATE, "%s failed (error %lu)", what, (unsigned long)e);
    return std::string(b);
}

// Run LoadLibraryW(path) in the target process via CreateRemoteThread; always frees the
// remote argument buffer and closes handles before returning.
bool remote_load_library(HANDLE hp, FARPROC loadlib, const std::wstring& path, std::string& err) {
    SIZE_T bytes = (path.size() + 1) * sizeof(wchar_t);
    void* remote = VirtualAllocEx(hp, nullptr, bytes, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE);
    if (!remote) {
        err = err_text("VirtualAllocEx", GetLastError());
        return false;
    }
    SIZE_T written = 0;
    if (!WriteProcessMemory(hp, remote, path.c_str(), bytes, &written) || written != bytes) {
        DWORD e = GetLastError();
        err = err_text("WriteProcessMemory", e);
        VirtualFreeEx(hp, remote, 0, MEM_RELEASE);
        return false;
    }
    HANDLE ht = CreateRemoteThread(hp, nullptr, 0, (LPTHREAD_START_ROUTINE)loadlib, remote, 0, nullptr);
    if (!ht) {
        DWORD e = GetLastError();
        err = err_text("CreateRemoteThread", e);
        VirtualFreeEx(hp, remote, 0, MEM_RELEASE);
        return false;
    }
    bool ok = false;
    DWORD wr = WaitForSingleObject(ht, 30000);
    if (wr == WAIT_TIMEOUT) {
        err = "remote LoadLibraryW thread timed out after 30 s";
    } else if (wr != WAIT_OBJECT_0) {
        err = err_text("WaitForSingleObject", GetLastError());
    } else {
        DWORD code = 0;
        if (!GetExitCodeThread(ht, &code)) {
            err = err_text("GetExitCodeThread", GetLastError());
        } else if (code == 0) {
            err = "LoadLibraryW returned NULL in target process (architecture mismatch or missing DLL dependency?)";
        } else {
            ok = true;
        }
    }
    CloseHandle(ht);
    VirtualFreeEx(hp, remote, 0, MEM_RELEASE);
    return ok;
}

}  // namespace

std::wstring resolve_overlay_dll(const std::wstring& base, const Config& cfg, bool* found) {
    if (found) *found = false;
    std::wstring rel = cfg.overlay_dll.empty() ? std::wstring(kDefaultOverlayDll) : cfg.overlay_dll;
    if (is_abs_path(rel)) {
        if (found && file_exists(rel)) *found = true;
        return rel;
    }
    std::vector<std::wstring> cands;
    cands.push_back(join_path(base, rel));
    std::wstring ed = exe_dir();
    if (!ed.empty()) cands.push_back(join_path(ed, rel));
    std::wstring rd = repo_dir();
    if (!rd.empty()) cands.push_back(join_path(rd, rel));
    for (const auto& c : cands) {
        if (file_exists(c)) {
            if (found) *found = true;
            return c;
        }
    }
    return cands.front();
}

bool overlay_module_loaded(DWORD pid, const std::wstring& dll_path) {
    if (pid == 0 || dll_path.empty()) return false;
    std::wstring target_name = lower_w(file_name(full_path_w(dll_path)));
    std::wstring target_full = lower_w(full_path_w(dll_path));
    HANDLE snap = CreateToolhelp32Snapshot(TH32CS_SNAPMODULE | TH32CS_SNAPMODULE32, pid);
    if (snap == INVALID_HANDLE_VALUE) return false;
    bool loaded = false;
    MODULEENTRY32W me{};
    me.dwSize = sizeof(me);
    if (Module32FirstW(snap, &me)) {
        do {
            if (iequals_w(me.szModule, target_name) || lower_w(me.szExePath) == target_full) {
                loaded = true;
                break;
            }
        } while (Module32NextW(snap, &me));
    }
    CloseHandle(snap);
    return loaded;
}

InjectResult inject_dll(DWORD pid, const std::wstring& dll_path) {
    InjectResult res;
    res.pid = pid;
    if (pid == 0) {
        res.error = "invalid target PID 0";
        return res;
    }
    if (dll_path.empty() || !file_exists(dll_path)) {
        res.error = "overlay DLL not found: " + wide_to_utf8(dll_path);
        return res;
    }
    std::wstring full = full_path_w(dll_path);
    res.dll = full;
    if (overlay_module_loaded(pid, full)) {
        res.ok = true;
        res.already_loaded = true;
        return res;
    }
    const DWORD access = PROCESS_CREATE_THREAD | PROCESS_VM_OPERATION | PROCESS_VM_WRITE | PROCESS_VM_READ |
                         PROCESS_QUERY_INFORMATION;
    HANDLE hp = OpenProcess(access, FALSE, pid);
    if (!hp) {
        DWORD e = GetLastError();
        res.error = err_text("OpenProcess", e);
        if (e == ERROR_INVALID_PARAMETER) res.error += " (process not running?)";
        else if (e == ERROR_ACCESS_DENIED) res.error += " (access denied; try running as administrator)";
        return res;
    }
    HMODULE k32 = GetModuleHandleW(L"kernel32.dll");
    FARPROC loadlib = k32 ? GetProcAddress(k32, "LoadLibraryW") : nullptr;
    if (!loadlib) {
        res.error = err_text("GetProcAddress(LoadLibraryW)", GetLastError());
        CloseHandle(hp);
        return res;
    }
    // Preload app-local VC runtime DLLs that sit next to the overlay DLL so that the
    // overlay's imports resolve from its own folder (LOAD_WITH_ALTERED_SEARCH_PATH not
    // needed; already-loaded modules by full path satisfy import resolution). Absent files
    // are skipped (system/installer runtime may already provide them).
    std::wstring dll_dir = parent_dir(full);
    const wchar_t* deps[] = {L"msvcp140.dll", L"vcruntime140.dll", L"vcruntime140_1.dll"};
    for (const wchar_t* dep : deps) {
        std::wstring dep_path = join_path(dll_dir, dep);
        if (!file_exists(dep_path)) continue;
        if (overlay_module_loaded(pid, dep_path)) {
            res.preloaded.push_back(dep);
            continue;
        }
        std::string derr;
        if (!remote_load_library(hp, loadlib, dep_path, derr)) {
            res.error = "preload " + wide_to_utf8(dep) + " failed: " + derr;
            CloseHandle(hp);
            return res;
        }
        res.preloaded.push_back(dep);
    }
    std::string oerr;
    if (!remote_load_library(hp, loadlib, full, oerr)) {
        res.error = oerr;
        CloseHandle(hp);
        return res;
    }
    CloseHandle(hp);
    res.ok = true;
    return res;
}

void log_overlay_inject(const std::wstring& base, const std::wstring& message) {
    std::wstring dir = runtime_paths(base).logs_dir;
    ensure_dir(dir);
    std::wstring path = join_path(dir, L"overlay-inject.log");
    std::wstring line = utf8_to_wide(now_iso()) + L" [iris " + kToolVersion + L"] " + message + L"\r\n";
    std::string utf8 = wide_to_utf8(line);
    HANDLE h = CreateFileW(path.c_str(), FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE, nullptr, OPEN_ALWAYS,
                           FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return;
    SetFilePointer(h, 0, nullptr, FILE_END);
    DWORD wrote = 0;
    WriteFile(h, utf8.data(), (DWORD)utf8.size(), &wrote, nullptr);
    CloseHandle(h);
}

}  // namespace ct
