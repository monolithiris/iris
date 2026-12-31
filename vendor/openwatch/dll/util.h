// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Reads of memory that may be unreadable, for the hooks (arguments from the game) and the relay (its heap scan).
#pragma once

#include <windows.h>

#include <cstddef>
#include <cstdint>
#include <cstring>

namespace ow {

// The three helpers that read (SafeCopy and the two below it) ask ReadProcessMemory for this process's own memory: memory
// that cannot be read makes the call fail and raises nothing. So a read needs no stack unwinding and none of the handler
// tables a compiler writes.
//
// The way is coolekuh's (PR 64, commit 14461d19). Under Wine an exception raised inside a function called from a __try
// block, such as memcpy, did not come back to that block. What was seen: the heap scan asked VirtualQuery about a region, the
// game freed the region, and the copy faulted on the scan thread with 0xC0000005 at openwatch.dll + 0x1E88B (coolekuh's
// Wine trace with +seh, 2026-10-15); under Proton most starts ended there, before the sign-in was done.
//
// Windows gains nothing by it: built with cl, the code before it did not fault on freed memory in a native test
// (2026-10-18). What Windows pays is
// one system call per read. Writes and string copies use the same path so MinGW (no MSVC __try) and Wine agree.
inline bool SafeCopy(void* dst, const void* src, size_t n) {
    if (n == 0) return true;
    SIZE_T done = 0;
    return ReadProcessMemory(GetCurrentProcess(), src, dst, n, &done) && done == n;
}

inline bool SafeReadU64(const void* src, uint64_t* out) {
    uint64_t value = 0;
    if (!SafeCopy(&value, src, sizeof value)) return false;
    *out = value;
    return true;
}

inline bool SafeReadU32(const void* src, uint32_t* out) {
    uint32_t value = 0;
    if (!SafeCopy(&value, src, sizeof value)) return false;
    *out = value;
    return true;
}

inline bool SafeWriteU64(void* dst, uint64_t value) {
    SIZE_T done = 0;
    return WriteProcessMemory(GetCurrentProcess(), dst, &value, sizeof value, &done) && done == sizeof value;
}

// Copies a NUL-terminated string of fewer than cap characters; false when it faults or does not fit.
inline bool SafeString(char* dst, size_t cap, const char* src) {
    if (cap == 0) return false;
    for (size_t i = 0; i < cap; i++) {
        char c = 0;
        if (!SafeCopy(&c, src + i, 1)) {
            dst[cap - 1] = 0;
            return false;
        }
        dst[i] = c;
        if (c == 0) return true;
    }
    dst[cap - 1] = 0;
    return false;
}

inline bool SafeWString(wchar_t* dst, size_t cap, const wchar_t* src) {
    if (cap == 0) return false;
    for (size_t i = 0; i < cap; i++) {
        wchar_t c = 0;
        if (!SafeCopy(&c, src + i, sizeof c)) {
            dst[cap - 1] = 0;
            return false;
        }
        dst[i] = c;
        if (c == 0) return true;
    }
    dst[cap - 1] = 0;
    return false;
}

}  // namespace ow
