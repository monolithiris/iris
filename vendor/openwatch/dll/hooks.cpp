// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "hooks.h"

#include <windows.h>

#include <cstdio>
#include <cstring>

#include "MinHook.h"

namespace ow {

void* SystemModule(const wchar_t* name) {
    HMODULE module = GetModuleHandleW(name);
    if (module) return module;
    wchar_t directory[MAX_PATH];
    UINT n = GetSystemDirectoryW(directory, MAX_PATH);
    if (n == 0 || n >= MAX_PATH - 2) return nullptr;
    wchar_t path[MAX_PATH + 64];
    if (swprintf_s(path, L"%ls\\%ls", directory, name) < 0) return nullptr;
    return LoadLibraryExW(path, nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
}

namespace {

bool Fail(HookResult* result, uint8_t stage, size_t index, int status, const wchar_t* module, const char* name,
          const char* why) {
    result->installed = 0;
    result->stage = stage;
    result->failed = static_cast<uint16_t>(index);
    result->status = status;
    if (module && name) {
        _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "%ls!%s: %s", module, name, why);
    } else {
        _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "%s", why);
    }
    MH_Uninitialize();
    return false;
}

}  // namespace

bool InstallHooks(const HookSpec* specs, size_t count, HookResult* result) {
    memset(result, 0, sizeof *result);
    result->expected = static_cast<uint16_t>(count);
    if (count == 0 || !specs) {
        result->stage = kStageSetup;
        _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "there is no hook to install");
        return false;
    }
    MH_STATUS status = MH_Initialize();
    if (status != MH_OK) {
        return Fail(result, kStageInit, 0, status, nullptr, nullptr, MH_StatusToString(status));
    }
    void* seen[128] = {};
    size_t seen_count = 0;
    for (size_t i = 0; i < count; i++) {
        const HookSpec& hook = specs[i];
        HMODULE module = static_cast<HMODULE>(SystemModule(hook.module));
        if (!module && hook.optional) {
            result->skipped++;
            continue;
        }
        if (!module) return Fail(result, kStageCreate, i + 1, MH_ERROR_MODULE_NOT_FOUND, hook.module, hook.name, "module not loaded");
        void* target = reinterpret_cast<void*>(GetProcAddress(module, hook.name));
        if (!target && hook.optional) {
            result->skipped++;
            continue;
        }
        if (!target) return Fail(result, kStageCreate, i + 1, MH_ERROR_FUNCTION_NOT_FOUND, hook.module, hook.name, "export not found");
        bool duplicate = false;
        for (size_t s = 0; s < seen_count; s++) {
            if (seen[s] == target) {
                duplicate = true;
                break;
            }
        }
        if (duplicate && hook.optional) {
            result->skipped++;
            continue;
        }
        status = MH_CreateHook(target, hook.detour, hook.original);
        if (status != MH_OK) return Fail(result, kStageCreate, i + 1, status, hook.module, hook.name, MH_StatusToString(status));
        if (seen_count < sizeof seen / sizeof seen[0]) seen[seen_count++] = target;
    }
    result->expected = static_cast<uint16_t>(count - result->skipped);
    status = MH_EnableHook(MH_ALL_HOOKS);
    if (status != MH_OK) {
        return Fail(result, kStageEnable, 0, status, nullptr, nullptr, MH_StatusToString(status));
    }
    result->installed = result->expected;
    return true;
}

bool InstallAdditionalHooks(const HookSpec* specs, size_t count, HookResult* result) {
    constexpr size_t kMaxBatch = 32;
    memset(result, 0, sizeof *result);
    result->expected = static_cast<uint16_t>(count);
    if (count == 0 || !specs || count > kMaxBatch) {
        result->stage = kStageSetup;
        _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "invalid hook batch size");
        return false;
    }
    MH_STATUS status = MH_Initialize();
    bool owns_init = false;
    if (status == MH_OK) {
        owns_init = true;
    } else if (status != MH_ERROR_ALREADY_INITIALIZED) {
        result->stage = kStageInit;
        result->status = status;
        _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "%s", MH_StatusToString(status));
        return false;
    }
    void* created[kMaxBatch] = {};
    size_t created_count = 0;
    auto rollback = [&](uint8_t stage, size_t index, int err_status, const wchar_t* module, const char* name,
                        const char* why) {
        for (size_t j = 0; j < created_count; j++) {
            MH_DisableHook(created[j]);
            MH_RemoveHook(created[j]);
        }
        if (owns_init) MH_Uninitialize();
        result->installed = 0;
        result->stage = stage;
        result->failed = static_cast<uint16_t>(index);
        result->status = err_status;
        if (module && name) {
            _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "%ls!%s: %s", module, name, why);
        } else {
            _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "%s", why);
        }
        return false;
    };
    for (size_t i = 0; i < count; i++) {
        const HookSpec& hook = specs[i];
        HMODULE module = static_cast<HMODULE>(SystemModule(hook.module));
        if (!module && hook.optional) {
            result->skipped++;
            continue;
        }
        if (!module) {
            return rollback(kStageCreate, i + 1, MH_ERROR_MODULE_NOT_FOUND, hook.module, hook.name, "module not loaded");
        }
        void* target = reinterpret_cast<void*>(GetProcAddress(module, hook.name));
        if (!target && hook.optional) {
            result->skipped++;
            continue;
        }
        if (!target) {
            return rollback(kStageCreate, i + 1, MH_ERROR_FUNCTION_NOT_FOUND, hook.module, hook.name, "export not found");
        }
        bool duplicate = false;
        for (size_t s = 0; s < created_count; s++) {
            if (created[s] == target) {
                duplicate = true;
                break;
            }
        }
        if (duplicate && hook.optional) {
            result->skipped++;
            continue;
        }
        status = MH_CreateHook(target, hook.detour, hook.original);
        if (status != MH_OK) {
            return rollback(kStageCreate, i + 1, status, hook.module, hook.name, MH_StatusToString(status));
        }
        created[created_count++] = target;
    }
    result->expected = static_cast<uint16_t>(count - result->skipped);
    for (size_t i = 0; i < created_count; i++) {
        status = MH_QueueEnableHook(created[i]);
        if (status != MH_OK) {
            return rollback(kStageEnable, i + 1, status, nullptr, nullptr, MH_StatusToString(status));
        }
    }
    status = MH_ApplyQueued();
    if (status != MH_OK) {
        return rollback(kStageEnable, 0, status, nullptr, nullptr, MH_StatusToString(status));
    }
    result->installed = result->expected;
    return true;
}

}  // namespace ow
