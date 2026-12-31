// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The one DLL loaded into the game at launch: the network policy, local crash dumps, optional Win32 settings-file
// redirection, the Warden guard, and the relay. The launcher loads it into the game it started, before the game runs, and
// calls OwStart in a remote thread with a request block (request.h). The thread's exit code is the status and the answer
// in the block says what was done; the launcher lets the game run only when the network policy is in force.
#include <windows.h>

#include <cstdio>
#include <cstring>

#include "crashdump.h"
#include "log.h"
#include "net_rules.h"
#include "policy.h"
#include "relay.h"
#include "request.h"
#include "settings_redirect.h"
#include "warden.h"

#ifndef OW_COMMIT
#define OW_COMMIT "unstamped"
#endif

extern "C" __declspec(dllexport) const char* OwCommit() { return OW_COMMIT; }

namespace {

volatile LONG g_started = 0;

// Static, not on the stack: they are large, and the start function's frame holds the exception handler.
ow::Request g_request;
ow::NetRules g_rules;

DWORD Finish(ow::Answer* answer, uint32_t status, uint32_t detail) {
    answer->status = status;
    answer->detail = detail;
    ow::log::Write("start: ended with status 0x%08X (detail %u)", status, detail);
    return status;
}

// Every few seconds, when something changed, one line with the counts of the policy and of the relay: the evidence of
// which calls were let through and refused, and how often the client asked its stream for data.
DWORD WINAPI Heartbeat(LPVOID) {
    char last[512] = {};
    for (;;) {
        Sleep(5000);
        ow::policy::Counts p = ow::policy::Snapshot();
        ow::relay::Counts r = ow::relay::Snapshot();
        char line[512];
        _snprintf_s(line, sizeof line, _TRUNCATE,
                    "policy refused %u (connects %u let through, %u refused; name calls %u let through, %u refused; binds moved %u; "
                    "programs refused %u); relay streams %u of %u swapped, sends %u, receives %u, bytes out %llu in %llu, pipe errors %u, "
                    "closes by the server %u, scans %u after %u dials (last %u ms, longest %u ms)",
                    p.refused, p.connects_passed, p.connects_refused, p.names_passed, p.names_refused, p.binds_moved,
                    p.processes_refused, r.streams, r.swaps, r.sends, r.recvs, static_cast<unsigned long long>(r.bytes_out),
                    static_cast<unsigned long long>(r.bytes_in), r.pipe_errors, r.eofs, r.scans, r.dials, r.scan_ms_last, r.scan_ms_max);
        if (strcmp(line, last) != 0) {
            ow::log::Write("stats: %s", line);
            strcpy_s(last, sizeof last, line);
        }
    }
}

bool g_relay_paced = false;
bool g_warden_armed = false;

// Before each connect the policy lets through. The client dials the sign-in server first and the lobby after it;
// when the request does not name the sign-in port, every connect counts.
void BeforeConnect(uint16_t port) {
    if (g_warden_armed && (g_request.bnet_port == 0 || port == g_request.bnet_port)) ow::warden::Require();
    if (g_relay_paced) ow::relay::NoteConnect(port);
}

uint32_t HookStageStatus(uint8_t stage) {
    return stage == ow::kStageCreate ? ow::kStatusHookCreate
           : stage == ow::kStageEnable ? ow::kStatusHookEnable
                                       : ow::kStatusHookInit;
}

DWORD StartInner(void* address) {
    ow::Block block;
    char why[200] = {};
    if (!ow::OpenBlock(address, &block, why, sizeof why)) return ow::kStatusBadBlock;
    ow::Answer* answer = block.answer;
    memset(answer, 0, sizeof *answer);
    answer->magic = ow::kAnswerMagic;
    answer->abi = ow::kAbiVersion;
    strncpy_s(answer->commit, sizeof answer->commit, OW_COMMIT, _TRUNCATE);
    if (InterlockedCompareExchange(&g_started, 1, 0) != 0) {
        answer->status = ow::kStatusStartedBefore;
        return ow::kStatusStartedBefore;
    }

    if (!ow::ParseRequest(block.request, block.request_len, &g_request, &g_rules, why, sizeof why)) {
        if (g_request.log_path[0] && ow::log::Open(g_request.log_path)) ow::log::Write("start: the request was refused: %s", why);
        return Finish(answer, ow::kStatusBadRequest, 0);
    }
    if (!ow::log::Open(g_request.log_path)) {
        answer->status = ow::kStatusLogFailed;
        answer->detail = GetLastError();
        return ow::kStatusLogFailed;
    }
    ow::log::Write("start: commit %s, game %u of this PC; %u destinations, %u ranges and %u names allowed; relay %s; settings-redirect %s",
                   OW_COMMIT, g_request.instance, static_cast<unsigned>(g_rules.AllowCount()),
                   static_cast<unsigned>(g_rules.NetCount()), static_cast<unsigned>(g_rules.NameCount()),
                   g_request.relay_port ? "asked for" : "not asked for", g_request.settings_redirect ? "on" : "off");

    // The network policy first: without it the game must not run, so nothing else matters if it fails.
    ow::HookResult hooks = {};
    if (!ow::policy::Install(g_rules, &hooks)) {
        ow::log::Write("policy: NOT installed (stage %u, hook %u of %u, status %d): %s", static_cast<unsigned>(hooks.stage),
                       static_cast<unsigned>(hooks.failed), static_cast<unsigned>(hooks.expected), hooks.status, hooks.what);
        answer->hooks_expected = hooks.expected;
        return Finish(answer, HookStageStatus(hooks.stage), hooks.failed ? hooks.failed : static_cast<uint32_t>(hooks.status));
    }
    answer->hooks_expected = hooks.expected;
    answer->hooks_installed = hooks.installed;
    char reason[160] = {};
    if (!ow::policy::SelfTest(reason, sizeof reason)) {
        ow::log::Write("policy: the self-test failed: %s", reason);
        return Finish(answer, ow::kStatusSelfTest, 0);
    }
    ow::log::Write("policy: %u hooks installed and the self-test passed", static_cast<unsigned>(hooks.installed));

    // Optional pure Win32 API settings redirection: fail closed if requested and hooks fail.
    if (g_request.settings_redirect) {
        ow::HookResult sr_hooks = {};
        if (!ow::settingsredirect::Install(&sr_hooks)) {
            ow::log::Write("settings: NOT installed (stage %u, hook %u of %u, status %d): %s",
                           static_cast<unsigned>(sr_hooks.stage), static_cast<unsigned>(sr_hooks.failed),
                           static_cast<unsigned>(sr_hooks.expected), sr_hooks.status, sr_hooks.what);
            return Finish(answer, HookStageStatus(sr_hooks.stage),
                          sr_hooks.failed ? sr_hooks.failed : static_cast<uint32_t>(sr_hooks.status));
        }
        ow::log::Write("settings: %u Win32 redirection hooks installed", static_cast<unsigned>(sr_hooks.installed));
    }

    answer->policy_installed = 1;

    // A crash's minidump, written by the DLL since child processes may not run: next to the log, local only.
    if (ow::crashdump::Arm(g_request.log_path)) {
        bool filter = ow::crashdump::InstallFilter();
        bool watchdog = ow::crashdump::StartWatchdog(5000);
        ow::log::Write("crash: armed; a crash writes <log>-crash-fatal.dmp and ends the game (filter %s), a window hung "
                       "for 5 s writes <log>-hang.dmp (watchdog %s)",
                       filter ? "in place" : "NOT in place", watchdog ? "running" : "NOT running");
    } else {
        ow::log::Write("crash: not armed (error %lu); a crash writes no minidump", GetLastError());
    }

    // The Warden guard, with or without the relay, when a runtime warden build descriptor was provided.
    uint64_t base = reinterpret_cast<uint64_t>(GetModuleHandleW(nullptr));
    if (!g_request.has_warden_build) {
        ow::log::Write("warden: skipped: no runtime warden build descriptor provided (wire-level lobby JAM proxy active)");
    } else if (g_request.has_relay_build && !ow::relay::CheckBuild(g_request.relay_build, base, reason, sizeof reason)) {
        ow::log::Write("warden: skipped: this binary does not match the runtime build descriptor (%s)", reason);
    } else if (!ow::warden::Start(g_request.warden_build, base)) {
        ow::log::Write("warden: skipped: it could not be started");
    } else {
        g_warden_armed = true;
        ow::log::Write("warden: started; it waits for the client's lobby message system");
    }

    // The relay: only allowed when the policy is active and a runtime relay build descriptor was provided.
    if (g_request.relay_port == 0) {
        answer->relay_state = ow::kRelayNotAsked;
        ow::log::Write("relay: not asked for");
    } else if (answer->policy_installed != 1 || !g_request.has_relay_build) {
        answer->relay_state = ow::kRelayOff;
        ow::log::Write("relay: refused to start (policy not active or no runtime relay build descriptor provided)");
    } else {
        if (!ow::relay::CheckBuild(g_request.relay_build, base, reason, sizeof reason)) {
            answer->relay_state = ow::kRelayMismatch;
            ow::log::Write("relay: this binary does not match the runtime build descriptor (%s); nothing is swapped and the game is left as it is",
                           reason);
        } else if (!ow::relay::Start(g_request.relay_build, base, static_cast<uint16_t>(g_request.relay_port),
                                     g_request.relay_wait_ms, g_request.bnet_port,
                                     g_request.bnet_port ? ow::relay::kPaced : ow::relay::kContinuous)) {
            answer->relay_state = ow::kRelayOff;
            ow::log::Write("relay: it could not be started; the game is left as it is");
        } else {
            g_relay_paced = g_request.bnet_port != 0;
            answer->relay_state = ow::kRelayArmed;
            ow::log::Write("relay: binary matches runtime build descriptor; relay armed");
        }
    }
    if (g_warden_armed || g_relay_paced) ow::policy::SetConnectObserver(&BeforeConnect);
    HANDLE heartbeat = CreateThread(nullptr, 0, Heartbeat, nullptr, 0, nullptr);
    if (heartbeat) CloseHandle(heartbeat);
    return Finish(answer, ow::kStatusOk, 0);
}

}  // namespace

// The launcher calls this through a remote thread once the DLL is loaded; a status other than 0 stops the launch.
extern "C" __declspec(dllexport) DWORD WINAPI OwStart(LPVOID block) {
#ifdef _MSC_VER
    __try {
        return StartInner(block);
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return ow::kStatusFault;
    }
#else
    return StartInner(block);
#endif
}

BOOL WINAPI DllMain(HINSTANCE module, DWORD reason, LPVOID) {
    if (reason == DLL_PROCESS_ATTACH) DisableThreadLibraryCalls(module);
    return TRUE;
}
