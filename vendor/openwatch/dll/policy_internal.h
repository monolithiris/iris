// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// What the files of the network policy share. Not for use outside them.
#pragma once

#include <winsock2.h>
#include <ws2tcpip.h>

#include <cstddef>
#include <cstdint>

#include "hooks.h"
#include "log.h"
#include "net_rules.h"
#include "policy.h"

namespace ow {
namespace policy {
namespace internal {

extern NetRules g_rules;
extern RateLogger g_limiter;
extern ConnectObserver volatile g_observer;

struct Tally {
    volatile LONG refused;
    volatile LONG connects_passed;
    volatile LONG connects_refused;
    volatile LONG names_passed;
    volatile LONG names_refused;
    volatile LONG binds_moved;
    volatile LONG processes_refused;
};
extern Tally g_tally;

// Winsock exports the policy itself uses, taken before any hook is enabled so that they are never hooked.
extern int(WSAAPI* g_getsockname)(SOCKET, sockaddr*, int*);
extern int(WSAAPI* g_getpeername)(SOCKET, sockaddr*, int*);
extern int(WSAAPI* g_closesocket)(SOCKET);

enum class Read { Ok, Fault, TooLong };

// A copy of a NUL-terminated string from memory that may be unreadable or unterminated, with every character that is
// not printable ASCII replaced by '?', safe to put in a log line. A wide string is narrowed the same way.
Read ReadText(const char* in, char* out, size_t cap);
Read ReadTextW(const wchar_t* in, char* out, size_t cap);

// Counts a refusal and writes it to the log the first time and then at each power of two. what names the call, detail
// what it was refused for, never payload.
void Refused(const char* what, const char* detail);
void RefusedName(const char* what, const char* name);
void RefusedEndpoint(const char* what, const sockaddr* sa, int len);

// "a.b.c.d:port" or "[addr]:port" for a socket address; "(family N)" for any other.
void DescribeSockaddr(const sockaddr* sa, int len, char* out, size_t cap);

// Copies a socket address (at most a sockaddr_storage); false when it cannot be read.
bool CopySockaddr(const sockaddr* sa, int len, sockaddr_storage* copy, int* copy_len);

// The rules' verdict on a socket address already copied: local sockets pass, IP addresses by the rules, every other
// family is refused.
Verdict JudgeStorage(const NetRules& rules, const sockaddr_storage& copy, int len, Proto proto = Proto::Any);

bool NameOk(const char* name);           // a readable, short, allowed name; the call is judged by this
bool AddressOk(const Address& address);  // loopback or on the allow-list at any port: reverse lookups

// The three parts' hook tables.
extern const HookSpec kSocketHooks[];
extern const size_t kSocketHookCount;
extern const HookSpec kNameHooks[];
extern const size_t kNameHookCount;
extern const HookSpec kProcessHooks[];
extern const size_t kProcessHookCount;

}  // namespace internal
}  // namespace policy
}  // namespace ow
