// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Crash dumps without the crash reporter (crashdump.h).
#include <winsock2.h>
#include <windows.h>
#ifdef _MSC_VER
#pragma warning(push)
#pragma warning(disable : 4091)  // dbghelp.h: a typedef with no name in an older SDK
#endif
#include <dbghelp.h>
#ifdef _MSC_VER
#pragma warning(pop)
#endif

#include <cstdio>
#include <cstring>
#include <cwchar>

#include "crashdump.h"
#include "hooks.h"
#include "log.h"
#include "util.h"

#ifdef _MSC_VER
#pragma comment(lib, "user32.lib")  // the watchdog's window calls; the game has user32 loaded already
#endif

namespace ow {
namespace crashdump {

namespace {

using MiniDumpWriteDumpFn = BOOL(WINAPI*)(HANDLE, DWORD, HANDLE, MINIDUMP_TYPE, PMINIDUMP_EXCEPTION_INFORMATION,
                                          PMINIDUMP_USER_STREAM_INFORMATION, PMINIDUMP_CALLBACK_INFORMATION);

constexpr size_t kPathCap = 1056;
constexpr unsigned kKept = 8;

struct Kept {
    volatile LONG filled;  // 0 while empty or being written
    DWORD thread;
    EXCEPTION_RECORD record;
    CONTEXT context;
};

MiniDumpWriteDumpFn g_write = nullptr;
wchar_t g_log_path[kPathCap] = {};
volatile LONG g_armed = 0;
volatile LONG g_dumps = 0;
volatile LONG g_next = 0;
volatile LONG g_fatal = 0;
Kept g_kept[kKept];

// The dump's content: threads with their stacks, modules, the modules' data segments, handles and the memory the
// stacks and registers point at; not the whole heap, so a game's dump stays well under a gigabyte.
constexpr MINIDUMP_TYPE kDumpType = static_cast<MINIDUMP_TYPE>(
    MiniDumpWithDataSegs | MiniDumpWithIndirectlyReferencedMemory | MiniDumpWithThreadInfo | MiniDumpWithUnloadedModules |
    MiniDumpWithProcessThreadData | MiniDumpWithHandleData | MiniDumpWithFullMemoryInfo);

// Informational codes the game raises in normal running: thread names and debug output.
bool Informational(DWORD code) {
    return code == 0x406D1388 || code == DBG_PRINTEXCEPTION_C || code == 0x4001000A || code == DBG_CONTROL_C;
}

// Copies every exception (first chance, before any handler of the game) into the ring and lets the search go on: it
// never handles or changes one.
LONG CALLBACK Keep(EXCEPTION_POINTERS* info) {
    if (!info || !info->ExceptionRecord || Informational(info->ExceptionRecord->ExceptionCode)) return EXCEPTION_CONTINUE_SEARCH;
    LONG n = InterlockedIncrement(&g_next) - 1;
    Kept& k = g_kept[static_cast<unsigned>(n) % kKept];
    InterlockedExchange(&k.filled, 0);
    k.thread = GetCurrentThreadId();
    k.record = *info->ExceptionRecord;
    k.record.ExceptionRecord = nullptr;
    if (info->ContextRecord) k.context = *info->ContextRecord;
    InterlockedExchange(&k.filled, n + 1);
    return EXCEPTION_CONTINUE_SEARCH;
}

// "module+0xOFFSET" for a code address, or the bare address.
void Where(const void* address, char* out, size_t cap) {
    if (!out || cap == 0) return;
    HMODULE module = nullptr;
    wchar_t file[kPathCap];
    int written = -1;
    if (GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS | GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT,
                           static_cast<LPCWSTR>(address), &module) &&
        GetModuleFileNameW(module, file, kPathCap)) {
        const wchar_t* name = file;
        for (const wchar_t* c = file; *c; c++) {
            if (*c == L'\\' || *c == L'/') name = c + 1;
        }
        written = _snprintf_s(
            out, cap, _TRUNCATE, "%ls+0x%llx", name,
            static_cast<unsigned long long>(static_cast<const char*>(address) - reinterpret_cast<const char*>(module)));
    } else {
        written = _snprintf_s(out, cap, _TRUNCATE, "0x%p", address);
    }
    if (written < 0 || static_cast<size_t>(written) >= cap) {
        out[cap - 1] = '\0';
    }
}

// Logs the kept exceptions, newest first, and copies the newest error-severity one into *out (returning true) with
// atomic sequence re-verification so concurrent VEH writes cannot produce a torn read.
bool LogKept(Kept* out = nullptr) {
    bool found = false;
    LONG last = InterlockedCompareExchange(&g_next, 0, 0);
    for (LONG i = 0; i < static_cast<LONG>(kKept) && last - i > 0; i++) {
        const LONG want = last - i;
        const Kept& slot = g_kept[static_cast<unsigned>(want - 1) % kKept];
        if (InterlockedCompareExchange(const_cast<volatile LONG*>(&slot.filled), 0, 0) != want) continue;
        Kept snap = {};
        snap.thread = slot.thread;
        snap.record = slot.record;
        snap.context = slot.context;
        if (InterlockedCompareExchange(const_cast<volatile LONG*>(&slot.filled), 0, 0) != want) continue;
        char where[kPathCap + 32];
        Where(snap.record.ExceptionAddress, where, sizeof where);
        DWORD code = snap.record.ExceptionCode;
        if (code == EXCEPTION_ACCESS_VIOLATION && snap.record.NumberParameters >= 2) {
            ULONG_PTR kind = snap.record.ExceptionInformation[0];
            log::Write("crash: exception %u back: 0x%08X at %s, thread %u, %s of 0x%llx", static_cast<unsigned>(i),
                       static_cast<unsigned>(code), where, static_cast<unsigned>(snap.thread),
                       kind == 0 ? "read" : kind == 1 ? "write" : kind == 8 ? "execute" : "access",
                       static_cast<unsigned long long>(snap.record.ExceptionInformation[1]));
        } else {
            log::Write("crash: exception %u back: 0x%08X at %s, thread %u", static_cast<unsigned>(i), static_cast<unsigned>(code),
                       where, static_cast<unsigned>(snap.thread));
        }
        if (!found && (code & 0xC0000000u) == 0xC0000000u) {
            if (out) *out = snap;
            found = true;
        }
    }
    return found;
}

// Writes the minidump to file_path with the exception (of thread) when info is not null, and logs the result.
bool Dump(const wchar_t* file_path, EXCEPTION_POINTERS* info, DWORD thread) {
    HANDLE file = CreateFileW(file_path, GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (file == INVALID_HANDLE_VALUE) {
        log::Write("crash: the dump file could not be created (error %lu)", GetLastError());
        return false;
    }
    MINIDUMP_EXCEPTION_INFORMATION exception = {};
    exception.ThreadId = thread;
    exception.ExceptionPointers = info;
    exception.ClientPointers = FALSE;
    BOOL ok = g_write(GetCurrentProcess(), GetCurrentProcessId(), file, kDumpType, info ? &exception : nullptr, nullptr,
                      nullptr);
    DWORD error = ok ? 0 : GetLastError();
    LARGE_INTEGER size = {};
    GetFileSizeEx(file, &size);
    CloseHandle(file);
    if (!ok) {
        log::Write("crash: the minidump failed (error 0x%08lX)", error);
        return false;
    }
    log::Write("crash: minidump written, %lld bytes, %s exception record, to %ls", static_cast<long long>(size.QuadPart),
               info ? "with the crash's" : "without an", file_path);
    return true;
}

// The bounds of this process's main executable image.
void Image(unsigned long long* lo, unsigned long long* hi) {
    const char* base = reinterpret_cast<const char*>(GetModuleHandleW(nullptr));
    const IMAGE_DOS_HEADER* dos = reinterpret_cast<const IMAGE_DOS_HEADER*>(base);
    const IMAGE_NT_HEADERS* nt = reinterpret_cast<const IMAGE_NT_HEADERS*>(base + dos->e_lfanew);
    *lo = reinterpret_cast<unsigned long long>(base);
    *hi = *lo + nt->OptionalHeader.SizeOfImage;
}

// Copies up to count qwords of the stack at rsp into out; fewer when the stack ends or cannot be read.
size_t ReadStack(unsigned long long rsp, unsigned long long* out, size_t count) {
    size_t n = 0;
    for (; n < count; n++) {
        if (!ow::SafeReadU64(reinterpret_cast<const void*>(rsp + n * sizeof(unsigned long long)), &out[n])) break;
    }
    return n;
}

LPTOP_LEVEL_EXCEPTION_FILTER g_game_filter = nullptr;  // recorded, never called: it waits for the refused reporter
using SetFilterFn = LPTOP_LEVEL_EXCEPTION_FILTER(WINAPI*)(LPTOP_LEVEL_EXCEPTION_FILTER);
SetFilterFn g_set_filter = nullptr;

// The process's filter: the crash's dump and log lines on the crashing thread, then the end of the process.
LONG WINAPI Filter(EXCEPTION_POINTERS* info) {
    DWORD code = info && info->ExceptionRecord ? info->ExceptionRecord->ExceptionCode : 0;
    Fatal(info, nullptr, 0);
    log::Write("crash: the game ends with exit code 0x%08lX", code);
    log::Flush();
    TerminateProcess(GetCurrentProcess(), code ? code : 1);
    return EXCEPTION_EXECUTE_HANDLER;
}

LPTOP_LEVEL_EXCEPTION_FILTER WINAPI SetFilterDetour(LPTOP_LEVEL_EXCEPTION_FILTER filter) {
    LPTOP_LEVEL_EXCEPTION_FILTER previous = g_game_filter;
    g_game_filter = filter;
    static volatile LONG logged = 0;
    if (InterlockedExchange(&logged, 1) == 0) {
        char where[kPathCap + 32];
        Where(reinterpret_cast<const void*>(filter), where, sizeof where);
        log::Write("crash: the game set its exception filter %s; the DLL's stays in place", where);
    }
    return previous;
}

unsigned g_hang_ms = 0;

struct FindWindowArg {
    DWORD pid;
    HWND found;
};

BOOL CALLBACK FindGameWindow(HWND w, LPARAM p) {
    FindWindowArg* f = reinterpret_cast<FindWindowArg*>(p);
    DWORD pid = 0;
    GetWindowThreadProcessId(w, &pid);
    if (pid != f->pid || !IsWindowVisible(w) || GetWindow(w, GW_OWNER)) return TRUE;
    f->found = w;
    return FALSE;
}

// Once a second asks the game's window for an answer; one that does not come within g_hang_ms writes one dump.
DWORD WINAPI Watchdog(LPVOID) {
    for (;;) {
        Sleep(1000);
        FindWindowArg find = {GetCurrentProcessId(), nullptr};
        EnumWindows(FindGameWindow, reinterpret_cast<LPARAM>(&find));
        if (!find.found) continue;
        DWORD_PTR answer = 0;
        SetLastError(0);
        if (SendMessageTimeoutW(find.found, WM_NULL, 0, 0, SMTO_ABORTIFHUNG | SMTO_BLOCK, g_hang_ms, &answer)) continue;
        if (GetLastError() != ERROR_TIMEOUT && !IsHungAppWindow(find.found)) continue;
        DWORD thread = GetWindowThreadProcessId(find.found, nullptr);
        log::Write("crash: hang: the game's window (thread %lu) has not answered for %u ms; writing one dump", thread,
                   g_hang_ms);
        LogKept();
        wchar_t file_path[kPathCap];
        if (TagPath(g_log_path, L"hang", file_path, kPathCap)) Dump(file_path, nullptr, 0);
        log::Flush();
        return 0;
    }
}

}  // namespace

bool TagPath(const wchar_t* log_path, const wchar_t* tag, wchar_t* out, size_t cap) {
    if (!log_path || !log_path[0] || !tag || !out || cap == 0) return false;
    size_t len = wcsnlen(log_path, kPathCap);
    if (len >= kPathCap) return false;
    if (len > 4 && _wcsicmp(log_path + len - 4, L".log") == 0) len -= 4;
    int written = _snwprintf_s(out, cap, _TRUNCATE, L"%.*ls-%ls.dmp", static_cast<int>(len), log_path, tag);
    if (written <= 0 || static_cast<size_t>(written) >= cap) {
        out[cap - 1] = L'\0';
        return false;
    }
    return true;
}

bool DumpPath(const wchar_t* log_path, unsigned n, wchar_t* out, size_t cap) {
    wchar_t tag[24];
    constexpr size_t kTagCap = sizeof(tag) / sizeof(tag[0]);
    int written = _snwprintf_s(tag, kTagCap, _TRUNCATE, L"crash-%u", n);
    if (written <= 0 || static_cast<size_t>(written) >= kTagCap) {
        tag[kTagCap - 1] = L'\0';
        return false;
    }
    return TagPath(log_path, tag, out, cap);
}

size_t Frames(const CONTEXT& start, unsigned long long* out, size_t cap) {
    CONTEXT c = start;
    size_t n = 0;
    while (n < cap && c.Rip) {
        out[n++] = c.Rip;
        DWORD64 image = 0;
        PRUNTIME_FUNCTION entry = RtlLookupFunctionEntry(c.Rip, &image, nullptr);
        if (entry) {
            void* data = nullptr;
            DWORD64 frame = 0;
            RtlVirtualUnwind(UNW_FLAG_NHANDLER, image, c.Rip, entry, &c, &data, &frame, nullptr);
        } else {  // a leaf, or code without unwind data: take the top of the stack as the return address
            unsigned long long ret = 0;
            if (ReadStack(c.Rsp, &ret, 1) != 1) break;
            c.Rip = ret;
            c.Rsp += 8;
        }
    }
    return n;
}

size_t Scan(const unsigned long long* words, size_t count, unsigned long long lo, unsigned long long hi,
            unsigned long long* out, size_t cap) {
    size_t n = 0;
    for (size_t i = 0; i < count && n < cap; i++) {
        if (words[i] >= lo && words[i] < hi) out[n++] = words[i];
    }
    return n;
}

bool Arm(const wchar_t* log_path) {
    if (!log_path || wcsnlen(log_path, kPathCap) >= kPathCap) return false;
    HMODULE dbghelp = LoadLibraryExW(L"dbghelp.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (!dbghelp) return false;
    g_write = reinterpret_cast<MiniDumpWriteDumpFn>(reinterpret_cast<void*>(GetProcAddress(dbghelp, "MiniDumpWriteDump")));
    if (!g_write) return false;
    wcscpy_s(g_log_path, kPathCap, log_path);
    if (InterlockedCompareExchange(&g_armed, 1, 0) == 0 && !AddVectoredExceptionHandler(0, Keep)) {
        InterlockedExchange(&g_armed, 0);
        return false;
    }
    return true;
}

bool Write(const char* reason, wchar_t* path, size_t cap) {
    if (!g_armed || !g_write) return false;
    LONG n = InterlockedIncrement(&g_dumps);
    if (n > static_cast<LONG>(kMaxDumps)) return false;
    wchar_t file_path[kPathCap];
    if (!DumpPath(g_log_path, static_cast<unsigned>(n), file_path, kPathCap)) return false;
    log::Write("crash: %s; writing a minidump (dump %ld of at most %u)", reason ? reason : "asked for", n, kMaxDumps);
    Kept crash = {};
    const bool has_crash = LogKept(&crash);
    EXCEPTION_POINTERS pointers = {};
    if (has_crash) {
        pointers.ExceptionRecord = &crash.record;
        pointers.ContextRecord = &crash.context;
    }
    if (!Dump(file_path, has_crash ? &pointers : nullptr, has_crash ? crash.thread : 0)) return false;
    if (path && cap) wcscpy_s(path, cap, file_path);
    return true;
}

bool Fatal(EXCEPTION_POINTERS* info, wchar_t* path, size_t cap) {
    if (!g_armed || !g_write || InterlockedExchange(&g_fatal, 1) != 0) return false;
    const EXCEPTION_RECORD* r = info ? info->ExceptionRecord : nullptr;
    char where[kPathCap + 32] = "?";
    if (r) Where(r->ExceptionAddress, where, sizeof where);
    if (r && r->ExceptionCode == EXCEPTION_ACCESS_VIOLATION && r->NumberParameters >= 2) {
        ULONG_PTR kind = r->ExceptionInformation[0];
        log::Write("crash: FATAL unhandled exception 0x%08lX at %s, thread %lu, %s of 0x%llx", r->ExceptionCode, where,
                   GetCurrentThreadId(), kind == 0 ? "read" : kind == 1 ? "write" : kind == 8 ? "execute" : "access",
                   static_cast<unsigned long long>(r->ExceptionInformation[1]));
    } else {
        log::Write("crash: FATAL unhandled exception 0x%08lX at %s, thread %lu", r ? r->ExceptionCode : 0ul, where,
                   GetCurrentThreadId());
    }
    if (info && info->ContextRecord) {
        unsigned long long frames[32];
        size_t n = Frames(*info->ContextRecord, frames, 32);
        for (size_t i = 0; i < n; i++) {
            Where(reinterpret_cast<const void*>(frames[i]), where, sizeof where);
            log::Write("crash: frame %zu: %s", i, where);
        }
        static unsigned long long stack[1024];  // static: the crashing thread's stack may be nearly used up
        unsigned long long lo = 0, hi = 0, found[24];
        Image(&lo, &hi);
        size_t words = ReadStack(info->ContextRecord->Rsp, stack, 1024);
        size_t m = Scan(stack, words, lo, hi, found, 24);
        for (size_t i = 0; i < m; i++) log::Write("crash: stack scan %zu: exe+0x%llx", i, found[i] - lo);
    }
    log::Flush();
    wchar_t file_path[kPathCap];
    bool ok = TagPath(g_log_path, L"crash-fatal", file_path, kPathCap) && Dump(file_path, info, GetCurrentThreadId());
    log::Flush();
    if (ok && path && cap) wcscpy_s(path, cap, file_path);
    return ok;
}

const HookSpec* FilterHook() {
    static const HookSpec spec = {L"kernel32.dll", "SetUnhandledExceptionFilter", reinterpret_cast<void*>(&SetFilterDetour),
                                  reinterpret_cast<void**>(&g_set_filter), false};
    return &spec;
}

bool InstallFilter() {
    if (!g_armed || !g_set_filter) {
        log::Write("crash: the exception filter is not replaced (%s)", g_armed ? "no hook" : "not armed");
        return false;
    }
    g_game_filter = g_set_filter(&Filter);
    return true;
}

bool StartWatchdog(unsigned timeout_ms) {
    if (!g_armed || g_hang_ms || timeout_ms == 0) return false;
    g_hang_ms = timeout_ms;
    HANDLE thread = CreateThread(nullptr, 0, Watchdog, nullptr, 0, nullptr);
    if (!thread) return false;
    CloseHandle(thread);
    return true;
}

}  // namespace crashdump
}  // namespace ow
