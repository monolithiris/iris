// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Included only by the MinGW build (-include): MSVC secure-CRT names map to the C library MinGW has.
#pragma once

#include <cstdarg>
#include <cstdio>
#include <cstring>
#include <cwchar>

#ifndef _TRUNCATE
#define _TRUNCATE static_cast<size_t>(-1)
#endif

// Inline wrappers implementing MSVC _TRUNCATE semantics: on null/zero buffer or truncation
// (r < 0 || static_cast<size_t>(r) >= limit), null-terminate the buffer and return -1.
inline int ow_vsnprintf_s(char* buf, size_t size, size_t count, const char* fmt, va_list args) {
    if (!buf || size == 0 || !fmt) return -1;
    size_t limit = size;
    if (count != _TRUNCATE && count < size - 1) limit = count + 1;
    int r = vsnprintf(buf, limit, fmt, args);
    if (r < 0 || static_cast<size_t>(r) >= limit) {
        buf[limit - 1] = '\0';
        return -1;
    }
    return r;
}

inline int ow_snprintf_s(char* buf, size_t size, size_t count, const char* fmt, ...) {
    va_list args;
    va_start(args, fmt);
    int r = ow_vsnprintf_s(buf, size, count, fmt, args);
    va_end(args);
    return r;
}

inline int ow_snwprintf_s(wchar_t* buf, size_t size, size_t count, const wchar_t* fmt, ...) {
    if (!buf || size == 0 || !fmt) return -1;
    size_t limit = size;
    if (count != _TRUNCATE && count < size - 1) limit = count + 1;
    va_list args;
    va_start(args, fmt);
    int r = vsnwprintf(buf, limit, fmt, args);
    va_end(args);
    if (r < 0 || static_cast<size_t>(r) >= limit) {
        buf[limit - 1] = L'\0';
        return -1;
    }
    return r;
}

#undef _snprintf_s
#define _snprintf_s ow_snprintf_s
#undef _vsnprintf_s
#define _vsnprintf_s ow_vsnprintf_s
#undef _snwprintf_s
#define _snwprintf_s ow_snwprintf_s

inline int strcpy_s(char* dst, size_t cap, const char* src) {
    if (!dst || !cap || !src) return 1;
    size_t n = strlen(src);
    if (n >= cap) {
        dst[0] = 0;
        return 1;
    }
    memcpy(dst, src, n + 1);
    return 0;
}

inline int strncpy_s(char* dst, size_t cap, const char* src, size_t count) {
    if (!dst || !cap || !src) return 1;
    size_t n = strlen(src);
    if (count != _TRUNCATE && count < n) n = count;
    if (n >= cap) n = cap - 1;
    memcpy(dst, src, n);
    dst[n] = 0;
    return 0;
}

inline int wcscpy_s(wchar_t* dst, size_t cap, const wchar_t* src) {
    if (!dst || !cap || !src) return 1;
    wcsncpy(dst, src, cap - 1);
    dst[cap - 1] = 0;
    return 0;
}
