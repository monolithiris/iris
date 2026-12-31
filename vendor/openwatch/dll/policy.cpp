// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "policy.h"

#include <windows.h>

#include <cstdio>
#include <cstring>

#include "crashdump.h"
#include "policy_internal.h"
#include "util.h"

namespace ow {
namespace policy {

namespace internal {

NetRules g_rules;
RateLogger g_limiter;
Tally g_tally = {};
ConnectObserver volatile g_observer = nullptr;

int(WSAAPI* g_getsockname)(SOCKET, sockaddr*, int*) = nullptr;
int(WSAAPI* g_getpeername)(SOCKET, sockaddr*, int*) = nullptr;
int(WSAAPI* g_closesocket)(SOCKET) = nullptr;

Read ReadText(const char* in, char* out, size_t cap) {
    if (cap == 0) return Read::TooLong;
    if (!in) {
        out[0] = 0;
        return Read::Ok;
    }
    for (size_t i = 0; i + 1 < cap; i++) {
        char c = 0;
        if (!SafeCopy(&c, in + i, 1)) {
            out[0] = 0;
            return Read::Fault;
        }
        if (c == 0) {
            out[i] = 0;
            return Read::Ok;
        }
        out[i] = (c >= 0x20 && c < 0x7f) ? c : '?';
    }
    out[cap - 1] = 0;
    return Read::TooLong;
}

Read ReadTextW(const wchar_t* in, char* out, size_t cap) {
    if (cap == 0) return Read::TooLong;
    if (!in) {
        out[0] = 0;
        return Read::Ok;
    }
    for (size_t i = 0; i + 1 < cap; i++) {
        wchar_t c = 0;
        if (!SafeCopy(&c, in + i, sizeof c)) {
            out[0] = 0;
            return Read::Fault;
        }
        if (c == 0) {
            out[i] = 0;
            return Read::Ok;
        }
        out[i] = (c >= 0x20 && c < 0x7f) ? static_cast<char>(c) : '?';
    }
    out[cap - 1] = 0;
    return Read::TooLong;
}

void Refused(const char* what, const char* detail) {
    InterlockedIncrement(&g_tally.refused);
    uint64_t key = HashText(what) * 1099511628211ull ^ HashText(detail);
    uint32_t n = g_limiter.Hit(key);
    if (n) log::Write("policy: refused %s %s (x%u)", what, detail, n);
}

void RefusedName(const char* what, const char* name) { Refused(what, name); }

void DescribeSockaddr(const sockaddr* sa, int len, char* out, size_t cap) {
    Endpoint ep;
    if (EndpointFromSockaddr(sa, len, &ep)) {
        char text[64];
        FormatAddress(ep.address, text, sizeof text);
        if (IsMappedV4(ep.address)) {
            _snprintf_s(out, cap, _TRUNCATE, "%s:%u", text, static_cast<unsigned>(ep.port));
        } else {
            _snprintf_s(out, cap, _TRUNCATE, "[%s]:%u", text, static_cast<unsigned>(ep.port));
        }
    } else {
        _snprintf_s(out, cap, _TRUNCATE, "(family %d, %d bytes)", len >= 2 ? static_cast<int>(sa->sa_family) : -1, len);
    }
}

void RefusedEndpoint(const char* what, const sockaddr* sa, int len) {
    char text[96];
    DescribeSockaddr(sa, len, text, sizeof text);
    Refused(what, text);
}

bool CopySockaddr(const sockaddr* sa, int len, sockaddr_storage* copy, int* copy_len) {
    memset(copy, 0, sizeof *copy);
    *copy_len = 0;
    if (!sa || len < 0) return false;
    int n = len < static_cast<int>(sizeof *copy) ? len : static_cast<int>(sizeof *copy);
    if (n > 0 && !SafeCopy(copy, sa, static_cast<size_t>(n))) return false;
    *copy_len = n;
    return true;
}

bool NameOk(const char* name) { return g_rules.NameAllowed(name); }

bool AddressOk(const Address& address) { return IsLoopback(address) || g_rules.AddressListed(address); }

}  // namespace internal

namespace {

constexpr size_t kMaxHooks = 80;
bool g_active = false;

bool FailStart(HookResult* result, const char* why) {
    memset(result, 0, sizeof *result);
    result->stage = kStageSetup;
    _snprintf_s(result->what, sizeof result->what, _TRUNCATE, "%s", why);
    return false;
}

}  // namespace

namespace internal {

Verdict JudgeStorage(const NetRules& rules, const sockaddr_storage& copy, int len, Proto proto) {
    if (copy.ss_family == 1) return Verdict::Pass;  // AF_UNIX: a local socket
    Endpoint ep;
    if (!EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(&copy), len, &ep)) return Verdict::Refuse;
    return rules.EndpointAllowed(ep, proto) ? Verdict::Pass : Verdict::Refuse;
}

}  // namespace internal

void SetConnectObserver(ConnectObserver observer) { internal::g_observer = observer; }

bool Install(const NetRules& rules, HookResult* result) {
    using namespace internal;
    if (g_active) return FailStart(result, "the policy is already installed");
    static HookSpec all[kMaxHooks];
    size_t count = 0;
    const HookSpec* tables[] = {kSocketHooks, kNameHooks, kProcessHooks, crashdump::FilterHook()};
    const size_t sizes[] = {kSocketHookCount, kNameHookCount, kProcessHookCount, 1};
    for (int t = 0; t < 4; t++) {
        for (size_t i = 0; i < sizes[t]; i++) {
            if (count >= kMaxHooks) return FailStart(result, "more hooks than the table holds");
            all[count++] = tables[t][i];
        }
    }
    g_rules = rules;
    memset(&g_tally, 0, sizeof g_tally);
    HMODULE ws = static_cast<HMODULE>(SystemModule(L"ws2_32.dll"));
    if (!ws) return FailStart(result, "ws2_32.dll cannot be loaded");
    g_getsockname = reinterpret_cast<decltype(g_getsockname)>(reinterpret_cast<void*>(GetProcAddress(ws, "getsockname")));
    g_getpeername = reinterpret_cast<decltype(g_getpeername)>(reinterpret_cast<void*>(GetProcAddress(ws, "getpeername")));
    g_closesocket = reinterpret_cast<decltype(g_closesocket)>(reinterpret_cast<void*>(GetProcAddress(ws, "closesocket")));
    if (!g_getsockname || !g_getpeername || !g_closesocket) return FailStart(result, "a Winsock function is missing");
    if (!InstallHooks(all, count, result)) return false;
    g_active = true;
    return true;
}

Counts Snapshot() {
    using namespace internal;
    Counts c;
    c.refused = static_cast<uint32_t>(g_tally.refused);
    c.connects_passed = static_cast<uint32_t>(g_tally.connects_passed);
    c.connects_refused = static_cast<uint32_t>(g_tally.connects_refused);
    c.names_passed = static_cast<uint32_t>(g_tally.names_passed);
    c.names_refused = static_cast<uint32_t>(g_tally.names_refused);
    c.binds_moved = static_cast<uint32_t>(g_tally.binds_moved);
    c.processes_refused = static_cast<uint32_t>(g_tally.processes_refused);
    return c;
}

bool SelfTest(char* why, size_t cap) {
    auto fail = [&](const char* text) {
        _snprintf_s(why, cap, _TRUNCATE, "%s", text);
        return false;
    };
    WSADATA wsa;
    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) return fail("WSAStartup failed");
    // With wildcard binds allowed, a bind to every interface stays one: the test binds to one other address instead,
    // which must still be moved.
    const bool wildcard = internal::g_rules.WildcardBindsAllowed();
    log::Write(wildcard ? "policy: self-test (an off-list UDP connect and UDP/TCP binds to 10.255.255.254; neither sends anything)"
                        : "policy: self-test (an off-list UDP connect and UDP/TCP binds; neither sends anything)");

    SOCKET s = socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP);
    if (s == INVALID_SOCKET) return fail("the self-test socket could not be made");
    sockaddr_in far_away = {};
    far_away.sin_family = AF_INET;
    far_away.sin_port = htons(9);
    far_away.sin_addr.s_addr = htonl(0xC0000201u);  // 192.0.2.1, a documentation address
    uint32_t before = static_cast<uint32_t>(internal::g_tally.connects_refused);
    int r = connect(s, reinterpret_cast<sockaddr*>(&far_away), sizeof far_away);
    int error = WSAGetLastError();
    closesocket(s);
    if (r != SOCKET_ERROR || error != WSAECONNREFUSED || static_cast<uint32_t>(internal::g_tally.connects_refused) != before + 1) {
        return fail("a connect to an address off the allow-list was not refused");
    }

    s = socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP);
    if (s == INVALID_SOCKET) return fail("the self-test socket could not be made");
    sockaddr_in any = {};
    any.sin_family = AF_INET;
    any.sin_addr.s_addr = htonl(wildcard ? 0x0AFFFFFEu : INADDR_ANY);  // 10.255.255.254, or every interface
    sockaddr_in bound = {};
    int bound_len = sizeof bound;
    Endpoint endpoint = {};
    bool ok = bind(s, reinterpret_cast<sockaddr*>(&any), sizeof any) == 0 &&
              getsockname(s, reinterpret_cast<sockaddr*>(&bound), &bound_len) == 0 &&
              EndpointFromSockaddr(reinterpret_cast<sockaddr*>(&bound), bound_len, &endpoint);
    const Address* route = internal::g_rules.UDPBind();
    ok = ok && (route ? endpoint.address == *route : IsLoopback(endpoint.address));
    closesocket(s);
    if (!ok) return fail(wildcard ? "a UDP bind to another address was not moved to the selected local interface"
                                  : "a UDP bind was not moved to the selected local interface");

    s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) return fail("the TCP self-test socket could not be made");
    bound_len = sizeof bound;
    ok = bind(s, reinterpret_cast<sockaddr*>(&any), sizeof any) == 0 &&
         getsockname(s, reinterpret_cast<sockaddr*>(&bound), &bound_len) == 0 &&
         EndpointFromSockaddr(reinterpret_cast<sockaddr*>(&bound), bound_len, &endpoint) && IsLoopback(endpoint.address);
    closesocket(s);
    if (!ok) return fail(wildcard ? "a TCP bind to another address was not moved to loopback"
                                  : "a TCP bind to every interface was not moved to loopback");
    return true;
}

}  // namespace policy
}  // namespace ow
