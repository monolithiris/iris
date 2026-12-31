// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "warden.h"

#include <windows.h>

#include <cstdarg>
#include <cstdio>
#include <cstring>

#include "log.h"
#include "util.h"

#ifdef _MSC_VER
#pragma comment(lib, "user32.lib")
#endif

namespace ow {
namespace warden {

namespace {

constexpr uint32_t kMaxSystems = 4096;
constexpr uint64_t kMaxHandlers = 64;  // of one group
constexpr int kMaxDepth = 64;          // of the tree of groups
constexpr size_t kRegisterSlot = 3;
constexpr DWORD kSearchMs = 10;   // between looks until the listener is watched, long before the sign-in
constexpr DWORD kWatchMs = 1000;  // after that, or after kLateMs without it
constexpr ULONGLONG kLateMs = 120000;
constexpr DWORD kRequireMs = 3000;  // a sign-in waits this long for the guard

// Offsets inside the client's objects.
constexpr uint64_t kSystemsList = 0x168;
constexpr uint64_t kSystemsCount = 0x170;
constexpr uint64_t kSystemListener = 0x10;
constexpr uint64_t kListenerLink = 0x8;
constexpr uint64_t kLinkService = 0x28;
constexpr uint64_t kServiceGroups = 0x30;  // the root of the tree of groups
constexpr uint64_t kNodeLeft = 0x8;
constexpr uint64_t kNodeRight = 0x10;
constexpr uint64_t kNodeGroup = 0x20;
constexpr uint64_t kNodeRecord = 0x28;
constexpr uint64_t kRecordHandlers = 0x10;
constexpr uint64_t kRecordCount = 0x18;
constexpr uint64_t kHandlerReceive = 0x18;
constexpr uint64_t kMessageRefused = 0x58;  // not 0: the client's receive function returns 1 at once

using ReceiveFn = int (*)(void* link, void* message);  // 0: done with the message
using MessageIdFn = uint32_t (*)(void* message);
using RegisterFn = void (*)(void* listener);

const Build* g_build = nullptr;
uint64_t g_base = 0;
uint64_t g_listener_table[kListenerSlots];  // the client's own but for the method that registers the groups
SRWLOCK g_lock = SRWLOCK_INIT;
volatile LONG g_watched = 0;                // the listener has that table
volatile LONG g_code = 0;                   // CheckCode passed
volatile LONG g_stopping = 0;
StopFn g_stop = nullptr;                    // a test's, in place of Stop's own end
RateLogger g_limiter;

class SrwGuard {
public:
    explicit SrwGuard(SRWLOCK* lock) : lock_(lock) { AcquireSRWLockExclusive(lock_); }
    ~SrwGuard() { ReleaseSRWLockExclusive(lock_); }
    SrwGuard(const SrwGuard&) = delete;
    SrwGuard& operator=(const SrwGuard&) = delete;

private:
    SRWLOCK* lock_;
};

bool Rd64(uint64_t address, uint64_t* out) { return SafeReadU64(reinterpret_cast<const void*>(address), out); }
bool Rd32(uint64_t address, uint32_t* out) { return SafeReadU32(reinterpret_cast<const void*>(address), out); }

void Say(char* why, size_t cap, const char* format, ...) {
    if (!why || cap == 0) return;
    va_list args;
    va_start(args, format);
    _vsnprintf_s(why, cap, _TRUNCATE, format, args);
    va_end(args);
}

bool SameCode(const char* label, uint64_t base, uint32_t at, const uint8_t* code, size_t n, char* why, size_t why_cap) {
    uint8_t seen[128];
    if (n > sizeof seen || !SafeCopy(seen, reinterpret_cast<const void*>(base + at), n)) {
        Say(why, why_cap, "%s at 0x%X cannot be read", label, at);
        return false;
    }
    if (memcmp(seen, code, n) != 0) {
        Say(why, why_cap, "%s at 0x%X has other code", label, at);
        return false;
    }
    return true;
}

bool SameTable(const char* label, uint64_t base, uint32_t table, const uint32_t* slots, size_t count, char* why, size_t why_cap) {
    for (size_t i = 0; i < count; i++) {
        uint64_t value = 0;
        if (!Rd64(base + table + 8 * i, &value) || value != base + slots[i]) {
            Say(why, why_cap, "%s slot %u differs", label, static_cast<unsigned>(i));
            return false;
        }
    }
    return true;
}

int Receive(void* link, void* message) {
    const ReceiveFn receive = reinterpret_cast<ReceiveFn>(g_base + g_build->receive);
    if (*reinterpret_cast<const uint32_t*>(static_cast<const uint8_t*>(message) + kMessageRefused) != 0) {
        return receive(link, message);
    }
    uint32_t id = reinterpret_cast<MessageIdFn>(g_base + g_build->message_id)(message);
    if (id == g_build->blocked) {
        uint32_t n = g_limiter.Hit(id);
        if (n) log::Write("warden: message %u from the lobby server was dropped (x%u)", id, n);
        return 0;
    }
    return receive(link, message);
}

// Puts Receive in the group's handlers of the listener's service; how many hold it now.
uint32_t GuardGroup(uint64_t listener) {
    uint64_t link = 0, service = 0, node = 0;
    if (!Rd64(listener + kListenerLink, &link) || !Rd64(link + kLinkService, &service) || !service ||
        !Rd64(service + kServiceGroups, &node)) {
        return 0;
    }
    uint32_t group = 0;
    for (int depth = 0; node && depth < kMaxDepth; depth++) {
        if (!Rd32(node + kNodeGroup, &group)) return 0;
        if (group == g_build->group) break;
        if (!Rd64(node + (group < g_build->group ? kNodeRight : kNodeLeft), &node)) return 0;
    }
    uint64_t record = 0, handlers = 0, count = 0;
    if (!node || group != g_build->group || !Rd64(node + kNodeRecord, &record) || !Rd64(record + kRecordHandlers, &handlers) ||
        !Rd64(record + kRecordCount, &count) || count > kMaxHandlers) {
        return 0;
    }
    const uint64_t guarded = reinterpret_cast<uint64_t>(&Receive);
    uint32_t held = 0;
    for (uint64_t i = 0; i < count; i++) {
        uint64_t handler = 0, table = 0, receive = 0;
        if (!Rd64(handlers + 8 * i, &handler) || !Rd64(handler, &table) || table != g_base + g_build->handler_table ||
            !Rd64(handler + kHandlerReceive, &receive)) {
            continue;
        }
        if (receive == guarded) {
            held++;
        } else if (receive == g_base + g_build->receive &&
                   SafeWriteU64(reinterpret_cast<void*>(handler + kHandlerReceive), guarded)) {
            held++;
            log::Write("warden: the guard is in place; message %u from the lobby server will be dropped", g_build->blocked);
        }
    }
    return held;
}

// Ends the game with a message: without the guard a lobby server could write into the client's memory.
void Stop(const char* why) {
    if (g_stop) {
        g_stop(why);
        return;
    }
    if (InterlockedExchange(&g_stopping, 1) != 0) Sleep(INFINITE);  // another thread is ending the game
    log::Write("warden: NOT in place, the game is closed: %s", why);
    MessageBoxW(nullptr,
                L"OpenWatch could not protect the game against harmful servers, so the game will close without "
                L"connecting.\n\nStart it again. If this keeps happening, please report it with the DLL's log.",
                L"OpenWatch", MB_OK | MB_ICONERROR | MB_SYSTEMMODAL | MB_SETFOREGROUND);
    TerminateProcess(GetCurrentProcess(), 1);
}

// The client registers its groups: the new handlers are guarded before the client goes on.
void Register(void* listener) {
    reinterpret_cast<RegisterFn>(g_base + g_build->listener_slots[kRegisterSlot])(listener);
    uint32_t held = 0;
    {
        SrwGuard guard(&g_lock);
        held = GuardGroup(reinterpret_cast<uint64_t>(listener));
    }
    if (!held) Stop("the client's lobby messages were not found");
}

uint64_t FindSystem() {
    uint64_t systems = 0, key = 0, list = 0;
    uint32_t count = 0;
    if (!Rd64(g_base + g_build->systems, &systems) || !systems || !Rd64(g_base + g_build->systems_key, &key) ||
        !Rd64(systems + kSystemsList, &list) || !Rd32(systems + kSystemsCount, &count) || count > kMaxSystems) {
        return 0;
    }
    const uint64_t mask = g_build->systems_mask - (key >> 12 | key << 52);
    for (uint32_t i = 0; i < count; i++) {
        uint64_t system = 0, table = 0;
        if (!Rd64(list + 8 * i, &system)) return 0;
        system ^= mask;
        if (Rd64(system, &table) && table == g_base + g_build->system_table) return system;
    }
    return 0;
}

DWORD WINAPI Worker(LPVOID) {
    char why[160] = {};
    const ULONGLONG start = GetTickCount64();
    bool late = false, code = false;
    for (;;) {
        code = code || CheckCode(*g_build, g_base, why, sizeof why);
        if (code) InterlockedExchange(&g_code, 1);
        if (code) GuardOnce(*g_build, g_base);
        const bool watched = InterlockedCompareExchange(&g_watched, 0, 0) != 0;
        if (!watched && !late && GetTickCount64() - start > kLateMs) {
            late = true;
            log::Write("warden: NOT in place yet: %s", code ? "the client's lobby message system was not found" : why);
        }
        Sleep(watched || late ? kWatchMs : kSearchMs);
    }
}

}  // namespace

bool CheckCode(const Build& build, uint64_t base, char* why, size_t why_cap) {
    return SameCode("the receive function", base, build.receive, build.receive_code, sizeof build.receive_code, why, why_cap) &&
           SameCode("the message number function", base, build.message_id, build.message_id_code, sizeof build.message_id_code, why,
                    why_cap) &&
           SameCode("the Warden handler", base, build.warden_blob, build.warden_blob_code, sizeof build.warden_blob_code, why,
                    why_cap) &&
           SameTable("the listener table", base, build.listener_table, build.listener_slots, kListenerSlots, why, why_cap) &&
           SameTable("the handler table", base, build.handler_table, build.handler_slots, kHandlerSlots, why, why_cap);
}

bool Watch(const Build& build, uint64_t base, uint64_t* watched) {
    SrwGuard guard(&g_lock);
    g_build = &build;
    g_base = base;
    uint64_t system = FindSystem();
    if (!system) return false;
    const uint64_t listener = system + kSystemListener;
    const uint64_t ours = reinterpret_cast<uint64_t>(g_listener_table);
    uint64_t table = 0;
    if (!Rd64(listener, &table)) return false;
    if (table == base + build.listener_table) {
        for (size_t i = 0; i < kListenerSlots; i++) g_listener_table[i] = base + build.listener_slots[i];
        g_listener_table[kRegisterSlot] = reinterpret_cast<uint64_t>(&Register);
        if (!SafeWriteU64(reinterpret_cast<void*>(listener), ours)) return false;
        InterlockedExchange(&g_watched, 1);
        log::Write("warden: the client's lobby message system is watched");
    } else if (table != ours) {
        return false;
    }
    if (watched) *watched = listener;
    return true;
}

bool GuardOnce(const Build& build, uint64_t base) {
    uint64_t listener = 0;
    // Groups registered before the table was replaced.
    if (!Watch(build, base, &listener)) return false;
    SrwGuard guard(&g_lock);
    return GuardGroup(listener) > 0;
}

void SetStop(StopFn stop) { g_stop = stop; }

void Require() {
    const ULONGLONG start = GetTickCount64();
    for (;;) {
        if (InterlockedCompareExchange(&g_code, 0, 0) != 0) {
            uint64_t listener = 0;
            if (Watch(*g_build, g_base, &listener)) {
                SrwGuard guard(&g_lock);
                GuardGroup(listener);
                return;
            }
        }
        if (GetTickCount64() - start >= kRequireMs) break;
        Sleep(kSearchMs);
    }
    Stop(!g_build ? "it was not started" : g_code ? "the client's lobby message system was not found"
                                                  : "the client's code is not the code it knows");
}

bool Start(const Build& build, uint64_t base) {
    {
        SrwGuard guard(&g_lock);
        g_build = &build;
        g_base = base;
        for (size_t i = 0; i < kListenerSlots; i++) g_listener_table[i] = base + build.listener_slots[i];
        g_listener_table[kRegisterSlot] = reinterpret_cast<uint64_t>(&Register);
    }
    HANDLE thread = CreateThread(nullptr, 0, Worker, nullptr, 0, nullptr);
    if (!thread) return false;
    SetThreadPriority(thread, THREAD_PRIORITY_BELOW_NORMAL);
    CloseHandle(thread);
    return true;
}

}  // namespace warden
}  // namespace ow
