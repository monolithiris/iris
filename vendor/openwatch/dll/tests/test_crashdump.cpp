// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The crash dump written in place of the refused crash reporter.
#include <winsock2.h>
#include <windows.h>

#include <cwchar>
#include <string>

#include "../crashdump.h"
#include "../log.h"
#include "harness.h"

TEST(TheCrashDumpGoesNextToTheLog) {
    wchar_t out[260];
    CHECK(ow::crashdump::DumpPath(L"F:\\root\\logs\\dll-game1-20261028-170000.log", 2, out, 260));
    CHECK(wcscmp(out, L"F:\\root\\logs\\dll-game1-20261028-170000-crash-2.dmp") == 0);
    CHECK(ow::crashdump::DumpPath(L"F:\\root\\logs\\game.txt", 1, out, 260));
    CHECK(wcscmp(out, L"F:\\root\\logs\\game.txt-crash-1.dmp") == 0);
    CHECK(!ow::crashdump::DumpPath(L"", 1, out, 260));
    CHECK(!ow::crashdump::DumpPath(nullptr, 1, out, 260));
}

namespace {
// The code of the dump's exception stream (MINIDUMP_EXCEPTION_STREAM), or 0 when it has none.
DWORD DumpedExceptionCode(const wchar_t* path) {
    HANDLE f = CreateFileW(path, GENERIC_READ, FILE_SHARE_READ, nullptr, OPEN_EXISTING, 0, nullptr);
    if (f == INVALID_HANDLE_VALUE) return 0;
    auto at = [f](DWORD offset, void* out, DWORD n) {
        DWORD got = 0;
        return SetFilePointer(f, static_cast<LONG>(offset), nullptr, FILE_BEGIN) != INVALID_SET_FILE_POINTER &&
               ReadFile(f, out, n, &got, nullptr) && got == n;
    };
    DWORD header[4] = {}, code = 0;
    if (at(0, header, sizeof header) && header[0] == 0x504D444D) {  // "MDMP", streams, directory
        for (DWORD i = 0; i < header[2]; i++) {
            DWORD entry[3] = {};  // type, size, offset
            if (!at(header[3] + i * 12, entry, sizeof entry)) break;
            if (entry[0] == 6 && at(entry[2] + 8, &code, sizeof code)) break;  // ExceptionStream: thread, pad, code
        }
    }
    CloseHandle(f);
    return code;
}

int RaiseAndCatch() {
    __try {
        RaiseException(0xC0DE0001, 0, 0, nullptr);
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return 1;
    }
    return 0;
}
}  // namespace

// Armed next to a log in the test program's folder, a handled exception is kept (and still handled by its own
// handler), and Write leaves a minidump there; past the limit no more are written.
TEST(AnArmedDllWritesAMinidumpWithTheKeptException) {
    wchar_t self[MAX_PATH];
    DWORD n = GetModuleFileNameW(nullptr, self, MAX_PATH);
    CHECK(n > 0 && n < MAX_PATH);
    wchar_t* slash = wcsrchr(self, L'\\');
    CHECK(slash != nullptr);
    if (!slash) return;
    wcscpy_s(slash + 1, MAX_PATH - (slash + 1 - self), L"crashdump-test.log");
    CHECK(ow::crashdump::Arm(self));
    CHECK_EQ(1, RaiseAndCatch());
    wchar_t written[MAX_PATH] = {};
    CHECK(ow::crashdump::Write("test", written, MAX_PATH));
    wchar_t expected[MAX_PATH];
    CHECK(ow::crashdump::DumpPath(self, 1, expected, MAX_PATH));
    CHECK(wcscmp(written, expected) == 0);
    WIN32_FILE_ATTRIBUTE_DATA data = {};
    CHECK(GetFileAttributesExW(expected, GetFileExInfoStandard, &data));
    CHECK(data.nFileSizeLow > 1024 || data.nFileSizeHigh > 0);
    CHECK_EQ(0xC0DE0001, DumpedExceptionCode(expected));
    DeleteFileW(expected);
    for (unsigned i = 1; i < ow::crashdump::kMaxDumps; i++) {
        CHECK(ow::crashdump::Write("test", written, MAX_PATH));
        DeleteFileW(written);
    }
    CHECK(!ow::crashdump::Write("past the limit", written, MAX_PATH));
}

TEST(TaggedDumpsGoNextToTheLog) {
    wchar_t out[260];
    CHECK(ow::crashdump::TagPath(L"F:/logs/dll-game1.log", L"crash-fatal", out, 260));
    CHECK(wcscmp(out, L"F:/logs/dll-game1-crash-fatal.dmp") == 0);
    CHECK(ow::crashdump::TagPath(L"F:/logs/dll-game1.log", L"hang", out, 260));
    CHECK(wcscmp(out, L"F:/logs/dll-game1-hang.dmp") == 0);
    CHECK(!ow::crashdump::TagPath(L"F:/logs/a.log", nullptr, out, 260));
}

TEST(TheStackScanKeepsOnlyAddressesInTheImage) {
    const unsigned long long words[] = {0x10, 0x000010001000, 0x00001fffffff, 0x000010000fff, 0x000010002000, 0};
    unsigned long long out[4];
    size_t n = ow::crashdump::Scan(words, 6, 0x000010001000, 0x000010003000, out, 4);
    CHECK_EQ(2u, n);
    CHECK(out[0] == 0x000010001000 && out[1] == 0x000010002000);
    CHECK_EQ(1u, ow::crashdump::Scan(words, 6, 0x000010001000, 0x000010003000, out, 1));
}

namespace {
__declspec(noinline) size_t FramesHere(unsigned long long* out, size_t cap) {
    CONTEXT c = {};
    RtlCaptureContext(&c);
    return ow::crashdump::Frames(c, out, cap);
}

wchar_t g_fatal_path[MAX_PATH];
bool g_fatal_ok = false;

int FatalFilter(EXCEPTION_POINTERS* info) {
    g_fatal_ok = ow::crashdump::Fatal(info, g_fatal_path, MAX_PATH);
    return EXCEPTION_EXECUTE_HANDLER;
}

int RaiseFatal() {
    __try {
        RaiseException(0xC0DE0002, 0, 0, nullptr);
    } __except (FatalFilter(GetExceptionInformation())) {
        return 1;
    }
    return 0;
}
}  // namespace

// The unwinder walks from a captured context through this test's frames into the test program.
TEST(TheStackIsUnwoundFromAContext) {
    unsigned long long frames[16];
    size_t n = FramesHere(frames, 16);
    CHECK(n >= 3);
    HMODULE self = GetModuleHandleW(nullptr), module = nullptr;
    CHECK(GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS | GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT,
                             reinterpret_cast<LPCWSTR>(frames[1]), &module));
    CHECK(module == self);
}

// The crash's own dump, on the crashing thread, carries its exception; it is written once per process.
TEST(AFatalExceptionWritesItsOwnDumpOnce) {
    wchar_t self[MAX_PATH];
    DWORD n = GetModuleFileNameW(nullptr, self, MAX_PATH);
    CHECK(n > 0 && n < MAX_PATH);
    wchar_t* slash = wcsrchr(self, L'\\');
    if (!slash) return;
    wcscpy_s(slash + 1, MAX_PATH - (slash + 1 - self), L"crashdump-fatal-test.log");
    CHECK(ow::crashdump::Arm(self));
    CHECK_EQ(1, RaiseFatal());
    CHECK(g_fatal_ok);
    wchar_t expected[MAX_PATH];
    CHECK(ow::crashdump::TagPath(self, L"crash-fatal", expected, MAX_PATH));
    CHECK(wcscmp(g_fatal_path, expected) == 0);
    CHECK_EQ(0xC0DE0002, DumpedExceptionCode(expected));
    DeleteFileW(expected);
    CHECK_EQ(1, RaiseFatal());
    CHECK(!g_fatal_ok);
}

TEST(LongLogFormattingTruncatesSafelyWithoutOverflow) {
    wchar_t temp_dir[MAX_PATH] = {};
    DWORD dir_len = GetTempPathW(MAX_PATH, temp_dir);
    CHECK(dir_len > 0 && dir_len < MAX_PATH);
    wchar_t log_path[MAX_PATH] = {};
    UINT unique = GetTempFileNameW(temp_dir, L"owl", 0, log_path);
    CHECK(unique != 0);
    if (unique == 0) return;

    // Truncate existing temp file before opening for append.
    HANDLE clear = CreateFileW(log_path, GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                               nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (clear != INVALID_HANDLE_VALUE) CloseHandle(clear);

    CHECK(ow::log::Open(log_path));
    std::string payload(1800, 'A');
    ow::log::Write("long: %s", payload.c_str());
    ow::log::Flush();

    HANDLE f = CreateFileW(log_path, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, nullptr,
                           OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    CHECK(f != INVALID_HANDLE_VALUE);
    if (f != INVALID_HANDLE_VALUE) {
        char buf[2048] = {};
        DWORD got = 0;
        CHECK(ReadFile(f, buf, sizeof buf - 1, &got, nullptr));
        CloseHandle(f);
        CHECK(got > 0 && got <= 1024);
        CHECK(got > 0 && buf[got - 1] == '\n');
        CHECK(std::strstr(buf, "long: AAAA") != nullptr);
    }
    DeleteFileW(log_path);

    // Small output buffer in TagPath must fail cleanly and stay null-terminated.
    wchar_t tiny[10] = {};
    CHECK(!ow::crashdump::TagPath(L"F:\\logs\\dll-game1.log", L"crash-1", tiny, 10));
    CHECK(tiny[9] == L'\0');
}
