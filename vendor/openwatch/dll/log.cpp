// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "log.h"

#include <windows.h>

#include <cstdarg>
#include <cstdio>
#include <cstring>

namespace ow {
namespace log {

namespace {
HANDLE g_file = INVALID_HANDLE_VALUE;
SRWLOCK g_lock = SRWLOCK_INIT;
}  // namespace

bool Open(const wchar_t* path) {
    HANDLE file = CreateFileW(path, FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, nullptr,
                              OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (file == INVALID_HANDLE_VALUE) return false;
    AcquireSRWLockExclusive(&g_lock);
    HANDLE old = g_file;
    g_file = file;
    ReleaseSRWLockExclusive(&g_lock);
    if (old != INVALID_HANDLE_VALUE) CloseHandle(old);
    return true;
}

void Write(const char* format, ...) {
    char line[1024];
    SYSTEMTIME t;
    GetLocalTime(&t);
    int n = _snprintf_s(line, sizeof line, _TRUNCATE, "%04u-%02u-%02u %02u:%02u:%02u.%03u [%lu] ", t.wYear, t.wMonth,
                        t.wDay, t.wHour, t.wMinute, t.wSecond, t.wMilliseconds, GetCurrentThreadId());
    if (n < 0 || static_cast<size_t>(n) >= sizeof line - 2) return;
    size_t prefix = static_cast<size_t>(n);
    size_t avail = sizeof line - prefix - 1;
    va_list args;
    va_start(args, format);
    int m = _vsnprintf_s(line + prefix, avail, _TRUNCATE, format, args);
    va_end(args);
    size_t len = 0;
    if (m < 0 || static_cast<size_t>(m) >= avail) {
        line[sizeof line - 2] = '\0';
        len = strnlen(line, sizeof line - 2);
    } else {
        len = prefix + static_cast<size_t>(m);
    }
    if (len >= sizeof line - 1) len = sizeof line - 2;
    line[len++] = '\n';
    AcquireSRWLockShared(&g_lock);
    if (g_file != INVALID_HANDLE_VALUE) {
        DWORD written = 0;
        WriteFile(g_file, line, static_cast<DWORD>(len), &written, nullptr);
    }
    ReleaseSRWLockShared(&g_lock);
}

void Flush() {
    AcquireSRWLockShared(&g_lock);
    if (g_file != INVALID_HANDLE_VALUE) FlushFileBuffers(g_file);
    ReleaseSRWLockShared(&g_lock);
}

}  // namespace log

uint32_t RateLogger::Hit(uint64_t key) {
    while (InterlockedExchange(&lock_, 1) != 0) YieldProcessor();
    uint32_t result = 0;
    size_t i = 0;
    while (i < used_ && keys_[i] != key) i++;
    if (i == used_) {
        if (used_ < kCapacity) {
            keys_[used_] = key;
            counts_[used_] = 0;
            used_++;
        } else {
            overflow_++;
            i = kCapacity;
        }
    }
    if (i < kCapacity) {
        uint32_t count = ++counts_[i];
        if ((count & (count - 1)) == 0) result = count;
    }
    InterlockedExchange(&lock_, 0);
    return result;
}

uint64_t HashBytes(const void* data, size_t n) {
    const uint8_t* p = static_cast<const uint8_t*>(data);
    uint64_t h = 1469598103934665603ull;
    for (size_t i = 0; i < n; i++) {
        h ^= p[i];
        h *= 1099511628211ull;
    }
    return h;
}

uint64_t HashText(const char* text) {
    size_t n = 0;
    while (text[n]) n++;
    return HashBytes(text, n);
}

}  // namespace ow
