// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The DLL's log: one text line per event, no payload bytes and no secrets.
#pragma once

#include <cstddef>
#include <cstdint>

namespace ow {
namespace log {

// Opens the file for appending (other programs may read it while it is written). False when it cannot be opened.
bool Open(const wchar_t* path);

// One line with the time and the thread. Text beyond 1000 bytes is cut. Safe from any thread; before Open it does
// nothing.
void Write(const char* format, ...);

// Flushes the file to the disk (for a crash's last lines).
void Flush();

}  // namespace log

// Logs the first time a key is seen and then each time its count reaches a power of two, so that a game asking for
// the same refused name every frame leaves a few lines, not thousands. Keys beyond the capacity are counted together.
class RateLogger {
public:
    // The count so far including this call, or 0 when this call is not to be logged.
    uint32_t Hit(uint64_t key);
    uint32_t Overflowed() const { return overflow_; }

private:
    static constexpr size_t kCapacity = 512;
    uint64_t keys_[kCapacity] = {};
    uint32_t counts_[kCapacity] = {};
    size_t used_ = 0;
    uint32_t overflow_ = 0;
    // The caller holds no lock; one tiny spin lock keeps the table consistent.
    volatile long lock_ = 0;
};

uint64_t HashText(const char* text);
uint64_t HashBytes(const void* data, size_t n);

}  // namespace ow
