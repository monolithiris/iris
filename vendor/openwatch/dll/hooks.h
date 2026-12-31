// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Installing a set of inline hooks on the exports of system DLLs, all or none.
#pragma once

#include <cstddef>
#include <cstdint>

namespace ow {

struct HookSpec {
    const wchar_t* module;  // a system DLL, such as L"ws2_32.dll"; loaded from the system folder when it is not loaded
    const char* name;       // the export
    void* detour;
    void** original;        // receives the trampoline that runs the export's own code
    bool optional;          // an export older Windows builds or Wine lack: where it is missing nothing can call it, and it is skipped
};

// Where an install stopped.
constexpr uint8_t kStageNone = 0;
constexpr uint8_t kStageInit = 1;    // the library would not start
constexpr uint8_t kStageCreate = 2;  // a hook could not be made: HookResult.failed says which
constexpr uint8_t kStageEnable = 3;  // the hooks were made and could not all be turned on
constexpr uint8_t kStageSetup = 4;   // nothing was tried: the set or what it needs was not right

struct HookResult {
    uint16_t expected;   // the hooks of the set this system has: those of every export it has
    uint16_t installed;  // hooks created and enabled; 0 after a failure, since none stays enabled
    uint16_t skipped;    // optional hooks whose export this system lacks
    uint16_t failed;     // 1-based position of the first hook that failed, 0 when none did
    uint8_t stage;       // one of the stages above when the install failed
    int status;          // the library's status of the failure
    char what[96];       // which export and why, without a path
};

// A system DLL already in the process, else the one in the system folder; never one found by searching. Null when it
// cannot be loaded.
void* SystemModule(const wchar_t* name);

// Creates every hook, then enables them all in one step; an optional hook whose export is missing is skipped. On any
// failure no hook stays enabled and the result says which one failed. Not thread safe; the start function calls it once.
bool InstallHooks(const HookSpec* specs, size_t count, HookResult* result);

// Creates and enables an additional batch of hooks after MinHook has already been initialized (or initializes MinHook if
// it has not been initialized yet). On any failure, removes only the hooks created by this call and leaves any earlier
// hooks intact.
bool InstallAdditionalHooks(const HookSpec* specs, size_t count, HookResult* result);

}  // namespace ow
