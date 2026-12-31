// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The name hooks: which host names the game may resolve, and the other lookups and probes that would reach the network
// without a connect of the game's own (proxy discovery, ICMP echo, service lookups, service discovery, multicast and raw
// DNS, NetBIOS).
#define _WINSOCK_DEPRECATED_NO_WARNINGS  // the hooks stand in for the very calls the header deprecates
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <windns.h>
#include <nb30.h>

#include <cstdio>
#include <cstring>

#include "policy_internal.h"
#include "util.h"

// Older MinGW windns.h omits DnsQueryEx types. Newer headers define DNS_QUERY_RESULT
// (gated by DNS_QUERY_RESULTS_VERSION1) but still omit REQUEST and CANCEL.
// Typedef names are not macros, so guard with the version macros, not the type names.
#ifdef __MINGW32__
typedef struct _DNS_QUERY_REQUEST {
    ULONG Version;
    ULONG Flags;
    PCWSTR QueryName;
    WORD QueryType;
    ULONG64 QueryOptions;
    PVOID pDnsServerList;
    ULONG InterfaceIndex;
    PVOID pQueryCompletionCallback;
    PVOID pQueryContext;
} DNS_QUERY_REQUEST, *PDNS_QUERY_REQUEST;
#ifndef DNS_QUERY_RESULTS_VERSION1
typedef struct _DNS_QUERY_RESULT {
    ULONG Version;
    DNS_STATUS QueryStatus;
    ULONG64 QueryOptions;
    PDNS_RECORD pQueryRecords;
    PVOID Reserved;
} DNS_QUERY_RESULT, *PDNS_QUERY_RESULT;
#endif
typedef struct _DNS_QUERY_CANCEL {
    CHAR Reserved[32];
} DNS_QUERY_CANCEL, *PDNS_QUERY_CANCEL;
#endif

namespace ow {
namespace policy {
namespace internal {

namespace {

constexpr size_t kNameCap = 272;  // a longer name is refused: the longest allowed one is 253 characters

int(WSAAPI* o_getaddrinfo)(const char*, const char*, const ADDRINFOA*, PADDRINFOA*);
int(WSAAPI* o_GetAddrInfoW)(PCWSTR, PCWSTR, const ADDRINFOW*, PADDRINFOW*);
int(WSAAPI* o_GetAddrInfoExA)(PCSTR, PCSTR, DWORD, LPGUID, const ADDRINFOEXA*, PADDRINFOEXA*, timeval*, LPOVERLAPPED,
                              LPLOOKUPSERVICE_COMPLETION_ROUTINE, LPHANDLE);
int(WSAAPI* o_GetAddrInfoExW)(PCWSTR, PCWSTR, DWORD, LPGUID, const ADDRINFOEXW*, PADDRINFOEXW*, timeval*, LPOVERLAPPED,
                              LPLOOKUPSERVICE_COMPLETION_ROUTINE, LPHANDLE);
hostent*(WSAAPI* o_gethostbyname)(const char*);
hostent*(WSAAPI* o_gethostbyaddr)(const char*, int, int);
int(WSAAPI* o_getnameinfo)(const SOCKADDR*, socklen_t, PCHAR, DWORD, PCHAR, DWORD, INT);
INT(WSAAPI* o_GetNameInfoW)(const SOCKADDR*, socklen_t, PWCHAR, DWORD, PWCHAR, DWORD, INT);
DNS_STATUS(WINAPI* o_DnsQuery_A)(PCSTR, WORD, DWORD, PVOID, PDNS_RECORD*, PVOID*);
DNS_STATUS(WINAPI* o_DnsQuery_UTF8)(PCSTR, WORD, DWORD, PVOID, PDNS_RECORD*, PVOID*);
DNS_STATUS(WINAPI* o_DnsQuery_W)(PCWSTR, WORD, DWORD, PVOID, PDNS_RECORD*, PVOID*);
DNS_STATUS(WINAPI* o_DnsQueryEx)(PDNS_QUERY_REQUEST, PDNS_QUERY_RESULT, PDNS_QUERY_CANCEL);
LPVOID(WINAPI* o_WinHttpOpen)(LPCWSTR, DWORD, LPCWSTR, LPCWSTR, DWORD);
INT(WSAAPI* o_WSALookupServiceBeginA)(LPWSAQUERYSETA, DWORD, LPHANDLE);
INT(WSAAPI* o_WSALookupServiceBeginW)(LPWSAQUERYSETW, DWORD, LPHANDLE);

enum class NameCall { Pass, Refuse, Fault };

NameCall JudgeName(const char* name, char* text) {
    switch (ReadText(name, text, kNameCap)) {
        case Read::Fault:
            return NameCall::Fault;
        case Read::TooLong:
            return NameCall::Refuse;
        default:
            return NameOk(text) ? NameCall::Pass : NameCall::Refuse;
    }
}

NameCall JudgeNameW(const wchar_t* name, char* text) {
    switch (ReadTextW(name, text, kNameCap)) {
        case Read::Fault:
            return NameCall::Fault;
        case Read::TooLong:
            return NameCall::Refuse;
        default:
            return NameOk(text) ? NameCall::Pass : NameCall::Refuse;
    }
}

void CountName(NameCall call, const char* what, const char* text) {
    if (call == NameCall::Pass) {
        InterlockedIncrement(&g_tally.names_passed);
    } else {
        InterlockedIncrement(&g_tally.names_refused);
        RefusedName(what, call == NameCall::Fault ? "(a name that cannot be read)" : text);
    }
}

void ClearOut(void* slot) {
    void* none = nullptr;
    if (slot) SafeCopy(slot, &none, sizeof none);
}

int WSAAPI Hook_getaddrinfo(const char* node, const char* service, const ADDRINFOA* hints, PADDRINFOA* result) {
    char text[kNameCap];
    NameCall call = node ? JudgeName(node, text) : NameCall::Pass;
    CountName(call, "getaddrinfo", text);
    if (call == NameCall::Pass) return o_getaddrinfo(node, service, hints, result);
    ClearOut(result);
    WSASetLastError(call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND);
    return call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND;
}

int WSAAPI Hook_GetAddrInfoW(PCWSTR node, PCWSTR service, const ADDRINFOW* hints, PADDRINFOW* result) {
    char text[kNameCap];
    NameCall call = node ? JudgeNameW(node, text) : NameCall::Pass;
    CountName(call, "GetAddrInfoW", text);
    if (call == NameCall::Pass) return o_GetAddrInfoW(node, service, hints, result);
    ClearOut(result);
    WSASetLastError(call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND);
    return call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND;
}

int WSAAPI Hook_GetAddrInfoExA(PCSTR node, PCSTR service, DWORD ns, LPGUID provider, const ADDRINFOEXA* hints,
                               PADDRINFOEXA* result, timeval* timeout, LPOVERLAPPED ov,
                               LPLOOKUPSERVICE_COMPLETION_ROUTINE routine, LPHANDLE handle) {
    char text[kNameCap];
    NameCall call = node ? JudgeName(node, text) : NameCall::Pass;
    CountName(call, "GetAddrInfoExA", text);
    if (call == NameCall::Pass) return o_GetAddrInfoExA(node, service, ns, provider, hints, result, timeout, ov, routine, handle);
    ClearOut(result);
    WSASetLastError(call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND);
    return call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND;
}

int WSAAPI Hook_GetAddrInfoExW(PCWSTR node, PCWSTR service, DWORD ns, LPGUID provider, const ADDRINFOEXW* hints,
                               PADDRINFOEXW* result, timeval* timeout, LPOVERLAPPED ov,
                               LPLOOKUPSERVICE_COMPLETION_ROUTINE routine, LPHANDLE handle) {
    char text[kNameCap];
    NameCall call = node ? JudgeNameW(node, text) : NameCall::Pass;
    CountName(call, "GetAddrInfoExW", text);
    if (call == NameCall::Pass) return o_GetAddrInfoExW(node, service, ns, provider, hints, result, timeout, ov, routine, handle);
    ClearOut(result);
    WSASetLastError(call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND);
    return call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND;
}

hostent* WSAAPI Hook_gethostbyname(const char* name) {
    char text[kNameCap];
    NameCall call = name ? JudgeName(name, text) : NameCall::Pass;
    CountName(call, "gethostbyname", text);
    if (call == NameCall::Pass) return o_gethostbyname(name);
    WSASetLastError(call == NameCall::Fault ? WSAEFAULT : WSAHOST_NOT_FOUND);
    return nullptr;
}

bool AddressFromBytes(const char* bytes, int len, int type, Address* address) {
    if (!bytes) return false;
    if (type == AF_INET && len == 4) {
        uint8_t b[4];
        if (!SafeCopy(b, bytes, 4)) return false;
        *address = MakeV4(b[0], b[1], b[2], b[3]);
        return true;
    }
    if (type == AF_INET6 && len == 16) return SafeCopy(address->bytes, bytes, 16);
    return false;
}

hostent* WSAAPI Hook_gethostbyaddr(const char* addr, int len, int type) {
    Address address;
    if (AddressFromBytes(addr, len, type, &address) && AddressOk(address)) {
        InterlockedIncrement(&g_tally.names_passed);
        return o_gethostbyaddr(addr, len, type);
    }
    InterlockedIncrement(&g_tally.names_refused);
    Refused("gethostbyaddr", "a reverse lookup of an address off the allow-list");
    WSASetLastError(WSAHOST_NOT_FOUND);
    return nullptr;
}

// A lookup by address that is numeric only asks nobody; one that is not needs the address to be allowed.
bool ReverseLookupAllowed(const SOCKADDR* sa, socklen_t len, INT flags) {
    if (flags & NI_NUMERICHOST) return true;
    sockaddr_storage copy;
    int n = 0;
    Endpoint ep;
    return CopySockaddr(sa, static_cast<int>(len), &copy, &n) &&
           EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(&copy), n, &ep) && AddressOk(ep.address);
}

int WSAAPI Hook_getnameinfo(const SOCKADDR* sa, socklen_t len, PCHAR host, DWORD host_len, PCHAR service,
                            DWORD service_len, INT flags) {
    if (ReverseLookupAllowed(sa, len, flags)) {
        InterlockedIncrement(&g_tally.names_passed);
        return o_getnameinfo(sa, len, host, host_len, service, service_len, flags);
    }
    InterlockedIncrement(&g_tally.names_refused);
    Refused("getnameinfo", "a reverse lookup of an address off the allow-list");
    WSASetLastError(WSAHOST_NOT_FOUND);
    return WSAHOST_NOT_FOUND;
}

INT WSAAPI Hook_GetNameInfoW(const SOCKADDR* sa, socklen_t len, PWCHAR host, DWORD host_len, PWCHAR service,
                             DWORD service_len, INT flags) {
    if (ReverseLookupAllowed(sa, len, flags)) {
        InterlockedIncrement(&g_tally.names_passed);
        return o_GetNameInfoW(sa, len, host, host_len, service, service_len, flags);
    }
    InterlockedIncrement(&g_tally.names_refused);
    Refused("GetNameInfoW", "a reverse lookup of an address off the allow-list");
    WSASetLastError(WSAHOST_NOT_FOUND);
    return WSAHOST_NOT_FOUND;
}

// getaddrinfo reaches a name through this call, so it cannot be refused outright; it is judged by the name it carries,
// and a query with no name is refused.
INT WSAAPI Hook_WSALookupServiceBeginA(LPWSAQUERYSETA query, DWORD flags, LPHANDLE lookup) {
    WSAQUERYSETA copy;
    char text[kNameCap];
    text[0] = 0;
    NameCall call = NameCall::Fault;
    if (query && SafeCopy(&copy, query, sizeof copy)) {
        call = copy.lpszServiceInstanceName ? JudgeName(copy.lpszServiceInstanceName, text) : NameCall::Refuse;
    }
    CountName(call, "WSALookupServiceBeginA", text);
    if (call == NameCall::Pass) return o_WSALookupServiceBeginA(query, flags, lookup);
    WSASetLastError(WSASERVICE_NOT_FOUND);
    return SOCKET_ERROR;
}

INT WSAAPI Hook_WSALookupServiceBeginW(LPWSAQUERYSETW query, DWORD flags, LPHANDLE lookup) {
    WSAQUERYSETW copy;
    char text[kNameCap];
    text[0] = 0;
    NameCall call = NameCall::Fault;
    if (query && SafeCopy(&copy, query, sizeof copy)) {
        call = copy.lpszServiceInstanceName ? JudgeNameW(copy.lpszServiceInstanceName, text) : NameCall::Refuse;
    }
    CountName(call, "WSALookupServiceBeginW", text);
    if (call == NameCall::Pass) return o_WSALookupServiceBeginW(query, flags, lookup);
    WSASetLastError(WSASERVICE_NOT_FOUND);
    return SOCKET_ERROR;
}

HANDLE WSAAPI Hook_WSAAsyncGetHostByName(HWND, u_int, const char*, char*, int) {
    InterlockedIncrement(&g_tally.names_refused);
    Refused("WSAAsyncGetHostByName", "(an asynchronous lookup)");
    WSASetLastError(WSAEACCES);
    return nullptr;
}

HANDLE WSAAPI Hook_WSAAsyncGetHostByAddr(HWND, u_int, const char*, int, int, char*, int) {
    InterlockedIncrement(&g_tally.names_refused);
    Refused("WSAAsyncGetHostByAddr", "(an asynchronous reverse lookup)");
    WSASetLastError(WSAEACCES);
    return nullptr;
}

DNS_STATUS WINAPI Hook_DnsQuery_A(PCSTR name, WORD type, DWORD options, PVOID extra, PDNS_RECORD* results, PVOID* reserved) {
    char text[kNameCap];
    NameCall call = JudgeName(name, text);
    CountName(call, "DnsQuery_A", text);
    if (call == NameCall::Pass) return o_DnsQuery_A(name, type, options, extra, results, reserved);
    ClearOut(results);
    return DNS_ERROR_RCODE_NAME_ERROR;
}

DNS_STATUS WINAPI Hook_DnsQuery_UTF8(PCSTR name, WORD type, DWORD options, PVOID extra, PDNS_RECORD* results, PVOID* reserved) {
    char text[kNameCap];
    NameCall call = JudgeName(name, text);
    CountName(call, "DnsQuery_UTF8", text);
    if (call == NameCall::Pass) return o_DnsQuery_UTF8(name, type, options, extra, results, reserved);
    ClearOut(results);
    return DNS_ERROR_RCODE_NAME_ERROR;
}

DNS_STATUS WINAPI Hook_DnsQuery_W(PCWSTR name, WORD type, DWORD options, PVOID extra, PDNS_RECORD* results, PVOID* reserved) {
    char text[kNameCap];
    NameCall call = JudgeNameW(name, text);
    CountName(call, "DnsQuery_W", text);
    if (call == NameCall::Pass) return o_DnsQuery_W(name, type, options, extra, results, reserved);
    ClearOut(results);
    return DNS_ERROR_RCODE_NAME_ERROR;
}

DNS_STATUS WINAPI Hook_DnsQueryEx(PDNS_QUERY_REQUEST request, PDNS_QUERY_RESULT result, PDNS_QUERY_CANCEL cancel) {
    DNS_QUERY_REQUEST copy;
    char text[kNameCap];
    text[0] = 0;
    NameCall call = NameCall::Fault;
    if (request && SafeCopy(&copy, request, sizeof copy)) call = JudgeNameW(copy.QueryName, text);
    CountName(call, "DnsQueryEx", text);
    if (call == NameCall::Pass) return o_DnsQueryEx(request, result, cancel);
    if (result) {
        DNS_QUERY_RESULT none;
        if (SafeCopy(&none, result, sizeof none)) {
            none.QueryStatus = DNS_ERROR_RCODE_NAME_ERROR;
            none.pQueryRecords = nullptr;
            SafeCopy(result, &none, sizeof none);
        }
    }
    return DNS_ERROR_RCODE_NAME_ERROR;
}

// Proxy discovery asks the network (and a system service) on the game's behalf: it is refused. A WinHTTP session is
// refused too unless the request allows them (the voice component's HTTP client); an allowed one is opened without a
// proxy, so that its lookups and connects are the game's own and meet the name and socket hooks.
constexpr DWORD kWinHttpNoProxy = 1;  // WINHTTP_ACCESS_TYPE_NO_PROXY

LPVOID WINAPI Hook_WinHttpOpen(LPCWSTR agent, DWORD, LPCWSTR, LPCWSTR, DWORD flags) {
    if (g_rules.HttpSessionsAllowed()) {
        log::Write("policy: let through WinHttpOpen (an HTTP session, without a proxy)");
        return o_WinHttpOpen(agent, kWinHttpNoProxy, nullptr, nullptr, flags);
    }
    Refused("WinHttpOpen", "(an HTTP session)");
    SetLastError(ERROR_ACCESS_DENIED);
    return nullptr;
}

BOOL WINAPI Hook_WinHttpGetProxyForUrl(LPVOID, LPCWSTR, LPVOID, LPVOID) {
    Refused("WinHttpGetProxyForUrl", "(a proxy lookup)");
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_WinHttpGetIEProxyConfigForCurrentUser(LPVOID) {
    Refused("WinHttpGetIEProxyConfigForCurrentUser", "(a proxy lookup)");
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

BOOL WINAPI Hook_WinHttpDetectAutoProxyConfigUrl(DWORD, LPWSTR*) {
    Refused("WinHttpDetectAutoProxyConfigUrl", "(proxy discovery)");
    SetLastError(ERROR_ACCESS_DENIED);
    return FALSE;
}

DWORD WINAPI Hook_IcmpSendEcho(HANDLE, ULONG, LPVOID, WORD, LPVOID, LPVOID, DWORD, DWORD) {
    Refused("IcmpSendEcho", "(an ICMP echo)");
    SetLastError(ERROR_ACCESS_DENIED);
    return 0;
}

DWORD WINAPI Hook_IcmpSendEcho2(HANDLE, HANDLE, LPVOID, PVOID, ULONG, LPVOID, WORD, LPVOID, LPVOID, DWORD, DWORD) {
    Refused("IcmpSendEcho2", "(an ICMP echo)");
    SetLastError(ERROR_ACCESS_DENIED);
    return 0;
}

DWORD WINAPI Hook_IcmpSendEcho2Ex(HANDLE, HANDLE, LPVOID, PVOID, ULONG, ULONG, LPVOID, WORD, LPVOID, LPVOID, DWORD,
                                  DWORD) {
    Refused("IcmpSendEcho2Ex", "(an ICMP echo)");
    SetLastError(ERROR_ACCESS_DENIED);
    return 0;
}

DWORD WINAPI Hook_Icmp6SendEcho2(HANDLE, HANDLE, LPVOID, PVOID, LPVOID, LPVOID, LPVOID, WORD, LPVOID, LPVOID, DWORD,
                                 DWORD) {
    Refused("Icmp6SendEcho2", "(an ICMPv6 echo)");
    SetLastError(ERROR_ACCESS_DENIED);
    return 0;
}

// Service discovery (DNS-SD), multicast DNS and raw DNS queries are made by the system's DNS service, and NetBIOS by a
// driver, past the socket hooks: all of them are refused. A request is read only for the name it asks about, for the log.

// The start of a DNS-SD browse or resolve request and of a multicast query request: a version, a second number, then
// the name asked about.
struct NamedRequest {
    ULONG version;
    ULONG other;
    PCWSTR name;
};

void RefusedRequest(const char* what, const void* request) {
    char text[kNameCap] = "(a request that cannot be read)";
    NamedRequest copy;
    if (request && SafeCopy(&copy, request, sizeof copy) && copy.name &&
        ReadTextW(copy.name, text, kNameCap) == Read::Fault) {
        strcpy_s(text, sizeof text, "(a name that cannot be read)");
    }
    Refused(what, text);
}

LONG WINAPI Hook_DnsServiceBrowse(PVOID request, PVOID) {
    RefusedRequest("DnsServiceBrowse", request);
    return ERROR_ACCESS_DENIED;
}

LONG WINAPI Hook_DnsServiceResolve(PVOID request, PVOID) {
    RefusedRequest("DnsServiceResolve", request);
    return ERROR_ACCESS_DENIED;
}

DWORD WINAPI Hook_DnsServiceRegister(PVOID, PVOID) {
    Refused("DnsServiceRegister", "(a service announced on the network)");
    return ERROR_ACCESS_DENIED;
}

LONG WINAPI Hook_DnsStartMulticastQuery(PVOID request, PVOID) {
    RefusedRequest("DnsStartMulticastQuery", request);
    return ERROR_ACCESS_DENIED;
}

LONG WINAPI Hook_DnsQueryRaw(PVOID, PVOID) {
    Refused("DnsQueryRaw", "(a raw DNS query)");
    return ERROR_ACCESS_DENIED;
}

// A refused command is answered as a failure at once; a command made to complete later has its event set, so that
// nothing waits on it.
UCHAR APIENTRY Hook_Netbios(PNCB ncb) {
    char detail[48] = "(a NetBIOS command that cannot be read)";
    NCB copy;
    if (ncb && SafeCopy(&copy, ncb, sizeof copy)) {
        _snprintf_s(detail, sizeof detail, _TRUNCATE, "(NetBIOS command 0x%02X)", copy.ncb_command & ~ASYNCH & 0xFF);
        UCHAR failed = NRC_SYSTEM;
        SafeCopy(&ncb->ncb_retcode, &failed, sizeof failed);
        SafeCopy(&ncb->ncb_cmd_cplt, &failed, sizeof failed);
        if ((copy.ncb_command & ASYNCH) && copy.ncb_event) SetEvent(copy.ncb_event);
    }
    Refused("Netbios", detail);
    return NRC_SYSTEM;
}

#define NAME_HOOK(module, name) \
    { module, #name, reinterpret_cast<void*>(&Hook_##name), reinterpret_cast<void**>(&o_##name), false }
#define OPTIONAL_NAME_HOOK(module, name) \
    { module, #name, reinterpret_cast<void*>(&Hook_##name), reinterpret_cast<void**>(&o_##name), true }
#define REFUSAL_HOOK(module, name) { module, #name, reinterpret_cast<void*>(&Hook_##name), nullptr, false }
#define OPTIONAL_REFUSAL_HOOK(module, name) { module, #name, reinterpret_cast<void*>(&Hook_##name), nullptr, true }

}  // namespace

const HookSpec kNameHooks[] = {
    NAME_HOOK(L"ws2_32.dll", getaddrinfo),
    NAME_HOOK(L"ws2_32.dll", GetAddrInfoW),
    OPTIONAL_NAME_HOOK(L"ws2_32.dll", GetAddrInfoExA),  // Wine lacks it
    NAME_HOOK(L"ws2_32.dll", GetAddrInfoExW),
    NAME_HOOK(L"ws2_32.dll", gethostbyname),
    NAME_HOOK(L"ws2_32.dll", gethostbyaddr),
    NAME_HOOK(L"ws2_32.dll", getnameinfo),
    NAME_HOOK(L"ws2_32.dll", GetNameInfoW),
    NAME_HOOK(L"ws2_32.dll", WSALookupServiceBeginA),
    NAME_HOOK(L"ws2_32.dll", WSALookupServiceBeginW),
    REFUSAL_HOOK(L"ws2_32.dll", WSAAsyncGetHostByName),
    REFUSAL_HOOK(L"ws2_32.dll", WSAAsyncGetHostByAddr),
    NAME_HOOK(L"dnsapi.dll", DnsQuery_A),
    NAME_HOOK(L"dnsapi.dll", DnsQuery_UTF8),
    NAME_HOOK(L"dnsapi.dll", DnsQuery_W),
    NAME_HOOK(L"dnsapi.dll", DnsQueryEx),
    NAME_HOOK(L"winhttp.dll", WinHttpOpen),
    REFUSAL_HOOK(L"winhttp.dll", WinHttpGetProxyForUrl),
    REFUSAL_HOOK(L"winhttp.dll", WinHttpGetIEProxyConfigForCurrentUser),
    REFUSAL_HOOK(L"winhttp.dll", WinHttpDetectAutoProxyConfigUrl),
    REFUSAL_HOOK(L"iphlpapi.dll", IcmpSendEcho),
    REFUSAL_HOOK(L"iphlpapi.dll", IcmpSendEcho2),
    REFUSAL_HOOK(L"iphlpapi.dll", IcmpSendEcho2Ex),
    REFUSAL_HOOK(L"iphlpapi.dll", Icmp6SendEcho2),
    REFUSAL_HOOK(L"netapi32.dll", Netbios),
    OPTIONAL_REFUSAL_HOOK(L"dnsapi.dll", DnsServiceBrowse),
    OPTIONAL_REFUSAL_HOOK(L"dnsapi.dll", DnsServiceResolve),
    OPTIONAL_REFUSAL_HOOK(L"dnsapi.dll", DnsServiceRegister),
    OPTIONAL_REFUSAL_HOOK(L"dnsapi.dll", DnsStartMulticastQuery),
    OPTIONAL_REFUSAL_HOOK(L"dnsapi.dll", DnsQueryRaw),
};
const size_t kNameHookCount = sizeof kNameHooks / sizeof kNameHooks[0];

}  // namespace internal
}  // namespace policy
}  // namespace ow
