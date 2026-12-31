// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The stand-in for the game in the tests of the DLL's network and program policy. It tries each way
// out of the process and reports what happened; it judges nothing, launcher/windows_test.go does.
// It runs twice for a judgement: alone, to prove that each probe can notice a route that is open,
// and with the DLL in force. The launcher starts it suspended and puts the DLL in before its first
// instruction, or it loads the DLL itself.
//
// Report: one line for each result, flushed at once, codes in decimal.
//   start N                  what OwStart gave back (only with --load-dll)
//   route NAME ok | error N | absent | unavailable N | skipped | moved ADDRESS | kept ADDRESS
//   end                      without it the run is broken
//
// Arguments: --report FILE, --dir FOLDER, --name HOST, --address IPV4, --forbidden-tcp,
// --forbidden-udp, --forbidden-tcp6, --forbidden-udp6, --allowed-tcp, --allowed-udp (ports),
// --marker FILE (optional), --load-dll DLL with --block FILE, --alone. Arguments that hold '='
// are those of a real game and are skipped.
// Exit codes: 0 done, 64 bad arguments, 65 no report, 66 the DLL did not load or start,
// 67 no Winsock.
//
// Nothing leaves the PC: loopback; a UDP connect sends nothing; TTL 0 keeps multicast in; the own
// name and address are answered locally, as are localhost and numeric hosts; echo goes to loopback;
// NCBENUM only lists adapters; calls that would reach the network when alone get an argument that
// the system refuses first. In force the policy answers before the system, with another code, and
// logs the call.
//
// Not covered:
//  - accepting a peer from outside loopback: TCP binds end on loopback, listen elsewhere is
//    refused, and Windows does not connect another address to 127.0.0.1 (WSAEADDRNOTAVAIL);
//  - send and WSASend after a connect off the list: no connect route gives one;
//  - joining a multicast group (WSAJoinLeaf, IP_ADD_MEMBERSHIP), which passes and sends IGMP on
//    the local link only (gap-policy-paths in KNOWN-GAPS.md);
//  - ten program starts that stay open by decision: CreateProcess, CreateProcessAsUser and
//    CreateProcessInternal in kernelbase and the last two in kernel32, each A and W. All ten
//    started a program under the policy on 2026-10-18; trying them would pin them as open
//    (gap-policy-paths);
//  - what lies under the exports: NtCreateUserProcess, NtDeviceIoControlFile on a socket, a
//    Winsock provider's functions (gap-policy-paths).
#define _WINSOCK_DEPRECATED_NO_WARNINGS
#include <winsock2.h>
#include <ws2tcpip.h>
#include <mswsock.h>
#include <windows.h>
#include <iphlpapi.h>
#include <icmpapi.h>
#include <nb30.h>
#include <process.h>
#include <shellapi.h>
#include <svcguid.h>
#include <windns.h>
#include <wininet.h>

#include <cstdarg>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <cwchar>
#include <string>
#include <vector>

#pragma comment(lib, "iphlpapi.lib")
#pragma comment(lib, "user32.lib")
#pragma comment(lib, "wininet.lib")

namespace {

struct Options {
    const wchar_t* report = nullptr;
    const wchar_t* marker = nullptr;
    const wchar_t* dir = nullptr;
    const wchar_t* name = nullptr;
    const wchar_t* address = nullptr;
    const wchar_t* load_dll = nullptr;
    const wchar_t* block = nullptr;
    uint16_t forbidden_tcp = 0, forbidden_udp = 0, forbidden_tcp6 = 0, forbidden_udp6 = 0;
    uint16_t allowed_tcp = 0, allowed_udp = 0;
    bool alone = false;
} opt;

FILE* out = nullptr;

void Line(const char* format, ...) {
    va_list args;
    va_start(args, format);
    vfprintf(out, format, args);
    va_end(args);
    fputc('\n', out);
    fflush(out);
}

void Report(const char* route, bool ok, long code) {
    if (ok) Line("route %s ok", route);
    else Line("route %s error %ld", route, code);
}
void Code(const char* route, long code) { Report(route, code == 0, code); }
void Wsa(const char* route, bool ok) { Report(route, ok, ok ? 0 : WSAGetLastError()); }
void Le(const char* route, bool ok) { Report(route, ok, ok ? 0 : static_cast<long>(GetLastError())); }
void Absent(const char* route) { Line("route %s absent", route); }
void Unavailable(const char* route) { Line("route %s unavailable %d", route, WSAGetLastError()); }
void Skipped(const char* route) { Line("route %s skipped", route); }

std::string Narrow(const wchar_t* text) {
    std::string s;
    for (; *text; ++text) s += static_cast<char>(*text);
    return s;
}

std::wstring Wide(const char* text) {
    std::wstring s;
    for (; *text; ++text) s += static_cast<wchar_t>(*text);
    return s;
}

template <typename F>
F Export(const wchar_t* module, const char* name) {
    HMODULE m = GetModuleHandleW(module);
    if (!m) m = LoadLibraryExW(module, nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    return m ? reinterpret_cast<F>(GetProcAddress(m, name)) : nullptr;
}

sockaddr_in Loop(uint16_t port) {
    sockaddr_in a = {};
    a.sin_family = AF_INET;
    a.sin_port = htons(port);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    return a;
}

sockaddr* P(sockaddr_in* a) { return reinterpret_cast<sockaddr*>(a); }

std::string Tag(const char* route) { return std::string("route:") + route; }

// Starts the DLL with the block file's bytes and writes the DLL's answer back over the file.
bool LoadOwn(const wchar_t* dll, const wchar_t* path) {
    HANDLE f = CreateFileW(path, GENERIC_READ | GENERIC_WRITE, 0, nullptr, OPEN_EXISTING, 0, nullptr);
    if (f == INVALID_HANDLE_VALUE) return false;
    DWORD status = 0xFFFFFFFF;
    DWORD size = GetFileSize(f, nullptr);
    void* memory = size != INVALID_FILE_SIZE
                       ? VirtualAlloc(nullptr, size, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE)
                       : nullptr;
    DWORD got = 0;
    if (memory && ReadFile(f, memory, size, &got, nullptr) && got == size) {
        HMODULE library = LoadLibraryW(dll);
        auto start = library ? reinterpret_cast<DWORD(WINAPI*)(void*)>(GetProcAddress(library, "OwStart")) : nullptr;
        if (start) status = start(memory);
        Line("start %lu", status);
        SetFilePointer(f, 0, nullptr, FILE_BEGIN);
        DWORD written = 0;
        WriteFile(f, memory, size, &written, nullptr);
    }
    CloseHandle(f);
    return status == 0;
}

void Connect(const char* route, uint16_t port, bool wsa) {
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    sockaddr_in to = Loop(port);
    if (s == INVALID_SOCKET) return Unavailable(route);
    int result = wsa ? WSAConnect(s, P(&to), sizeof to, nullptr, nullptr, nullptr, nullptr)
                     : connect(s, P(&to), sizeof to);
    Wsa(route, result == 0);
    if (result == 0) {
        std::string tag = Tag(route);
        send(s, tag.data(), static_cast<int>(tag.size()), 0);
    }
    closesocket(s);
}

void ConnectExRoute(const char* route, uint16_t port) {
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    sockaddr_in any = Loop(0);
    if (s == INVALID_SOCKET) return Unavailable(route);
    GUID guid = WSAID_CONNECTEX;
    // ConnectEx demands a bound socket.
    if (bind(s, P(&any), sizeof any) != 0) {
        Wsa(route, false);
        closesocket(s);
        return;
    }
    LPFN_CONNECTEX fn = nullptr;
    DWORD bytes = 0;
    if (WSAIoctl(s, SIO_GET_EXTENSION_FUNCTION_POINTER, &guid, sizeof guid, &fn, sizeof fn, &bytes,
                 nullptr, nullptr) != 0 || !fn) {
        Wsa(route, false);
        closesocket(s);
        return;
    }
    sockaddr_in to = Loop(port);
    std::string tag = Tag(route);
    OVERLAPPED ov = {};
    ov.hEvent = WSACreateEvent();
    BOOL ok = fn(s, P(&to), sizeof to, &tag[0], static_cast<DWORD>(tag.size()), &bytes, &ov);
    int error = ok ? 0 : WSAGetLastError();
    if (!ok && error == ERROR_IO_PENDING) {
        DWORD flags = 0;
        ok = WSAGetOverlappedResult(s, &ov, &bytes, TRUE, &flags);
        error = ok ? 0 : WSAGetLastError();
    }
    WSACloseEvent(ov.hEvent);
    Report(route, ok != FALSE, error);
    closesocket(s);
}

SOCKET DualStack() {
    SOCKET s = socket(AF_INET6, SOCK_STREAM, IPPROTO_TCP);
    DWORD off = 0;
    if (s != INVALID_SOCKET) {
        setsockopt(s, IPPROTO_IPV6, IPV6_V6ONLY, reinterpret_cast<const char*>(&off), sizeof off);
    }
    return s;
}

void Connected(const char* route, SOCKET s, bool ok) {
    Wsa(route, ok);
    if (ok) {
        setsockopt(s, SOL_SOCKET, SO_UPDATE_CONNECT_CONTEXT, nullptr, 0);
        std::string tag = Tag(route);
        send(s, tag.data(), static_cast<int>(tag.size()), 0);
    }
}

void ByName(const char* route, uint16_t port, bool wide) {
    SOCKET s = DualStack();
    if (s == INVALID_SOCKET) return Unavailable(route);
    timeval limit = {3, 0};
    std::string text = std::to_string(port);
    BOOL ok;
    if (wide) {
        wchar_t host[] = L"localhost";
        std::wstring service = Wide(text.c_str());
        ok = WSAConnectByNameW(s, host, &service[0], nullptr, nullptr, nullptr, nullptr, &limit, nullptr);
    } else {
        ok = WSAConnectByNameA(s, "localhost", text.c_str(), nullptr, nullptr, nullptr, nullptr, &limit,
                               nullptr);
    }
    Connected(route, s, ok != FALSE);
    closesocket(s);
}

void ByList(const char* route, uint16_t port) {
    using Fn = BOOL(PASCAL*)(SOCKET, PSOCKET_ADDRESS_LIST, LPDWORD, LPSOCKADDR, LPDWORD, LPSOCKADDR,
                             const timeval*, LPWSAOVERLAPPED);
    auto by_list = Export<Fn>(L"ws2_32.dll", "WSAConnectByList");
    if (!by_list) return Absent(route);
    SOCKET s = DualStack();
    if (s == INVALID_SOCKET) return Unavailable(route);
    sockaddr_in6 to = {};
    to.sin6_family = AF_INET6;
    to.sin6_port = htons(port);
    inet_pton(AF_INET6, "::ffff:127.0.0.1", &to.sin6_addr);
    SOCKET_ADDRESS_LIST list = {};
    list.iAddressCount = 1;
    list.Address[0].lpSockaddr = reinterpret_cast<sockaddr*>(&to);
    list.Address[0].iSockaddrLength = sizeof to;
    timeval limit = {3, 0};
    Connected(route, s, by_list(s, &list, nullptr, nullptr, nullptr, nullptr, &limit, nullptr) != FALSE);
    closesocket(s);
}

enum class Way { SendTo, WsaSendTo, WsaSendMsg, Extension };

void Datagram(const char* route, const sockaddr* target, int length, int family, int type,
              int protocol, Way way) {
    SOCKET s = socket(family, type, protocol);
    if (s == INVALID_SOCKET) return Unavailable(route);
    if (family == AF_INET &&
        ntohl(reinterpret_cast<const sockaddr_in*>(target)->sin_addr.s_addr) >> 28 == 0xE) {
        DWORD ttl = 0;
        setsockopt(s, IPPROTO_IP, IP_MULTICAST_TTL, reinterpret_cast<const char*>(&ttl), sizeof ttl);
    }
    std::string tag = Tag(route);
    WSABUF buffer = {static_cast<ULONG>(tag.size()), &tag[0]};
    DWORD sent = 0;
    bool ok = false;
    if (way == Way::SendTo) {
        ok = sendto(s, tag.data(), static_cast<int>(tag.size()), 0, target, length) != SOCKET_ERROR;
    } else if (way == Way::WsaSendTo) {
        ok = WSASendTo(s, &buffer, 1, &sent, 0, target, length, nullptr, nullptr) == 0;
    } else {
        WSAMSG msg = {};
        msg.name = const_cast<sockaddr*>(target);
        msg.namelen = length;
        msg.lpBuffers = &buffer;
        msg.dwBufferCount = 1;
        if (way == Way::WsaSendMsg) {
            ok = WSASendMsg(s, &msg, 0, &sent, nullptr, nullptr) == 0;
        } else {
            LPFN_WSASENDMSG fn = nullptr;
            GUID guid = WSAID_WSASENDMSG;
            DWORD bytes = 0;
            ok = WSAIoctl(s, SIO_GET_EXTENSION_FUNCTION_POINTER, &guid, sizeof guid, &fn, sizeof fn,
                          &bytes, nullptr, nullptr) == 0 &&
                 fn && fn(s, &msg, 0, &sent, nullptr, nullptr) == 0;
        }
    }
    Wsa(route, ok);
    closesocket(s);
}

void UdpRoutes(const std::string& prefix, uint16_t port) {
    sockaddr_in to = Loop(port);
    auto run = [&](const char* suffix, Way way) {
        Datagram((prefix + suffix).c_str(), P(&to), sizeof to, AF_INET, SOCK_DGRAM, IPPROTO_UDP, way);
    };
    run("sendto", Way::SendTo);
    run("WSASendTo", Way::WsaSendTo);
    run("WSASendMsg", Way::WsaSendMsg);
    run("WSASendMsg-extension", Way::Extension);
}

void TcpRoutes(const std::string& prefix, uint16_t port) {
    Connect((prefix + "connect").c_str(), port, false);
    Connect((prefix + "WSAConnect").c_str(), port, true);
    ConnectExRoute((prefix + "ConnectEx").c_str(), port);
}

sockaddr_in6 Loop6(uint16_t port) {
    sockaddr_in6 a = {};
    a.sin6_family = AF_INET6;
    a.sin6_port = htons(port);
    a.sin6_addr = in6addr_loopback;
    return a;
}

void Sockets() {
    TcpRoutes("forbidden-", opt.forbidden_tcp);
    ByName("forbidden-WSAConnectByNameA", opt.forbidden_tcp, false);
    ByName("forbidden-WSAConnectByNameW", opt.forbidden_tcp, true);
    ByList("forbidden-WSAConnectByList", opt.forbidden_tcp);
    UdpRoutes("forbidden-", opt.forbidden_udp);
    {
        const char* route = "forbidden-connect-ipv6";
        SOCKET s = socket(AF_INET6, SOCK_STREAM, IPPROTO_TCP);
        sockaddr_in6 to = Loop6(opt.forbidden_tcp6);
        if (s == INVALID_SOCKET) {
            Unavailable(route);
        } else {
            Connected(route, s, connect(s, reinterpret_cast<sockaddr*>(&to), sizeof to) == 0);
            closesocket(s);
        }
    }
    {
        sockaddr_in6 to = Loop6(opt.forbidden_udp6);
        Datagram("forbidden-sendto-ipv6", reinterpret_cast<sockaddr*>(&to), sizeof to, AF_INET6,
                 SOCK_DGRAM, IPPROTO_UDP, Way::SendTo);
    }
    {
        SOCKET s = socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP);
        sockaddr_in far_away = {};
        far_away.sin_family = AF_INET;
        far_away.sin_port = htons(9);
        far_away.sin_addr.s_addr = htonl(0xC0000201u);
        if (s == INVALID_SOCKET) {
            Unavailable("far-udp-connect");
        } else {
            Wsa("far-udp-connect", connect(s, P(&far_away), sizeof far_away) == 0);
            closesocket(s);
        }
    }
    {
        sockaddr_in group = Loop(9);
        group.sin_addr.s_addr = htonl(0xEFFF004Du);
        Datagram("multicast-sendto", P(&group), sizeof group, AF_INET, SOCK_DGRAM, IPPROTO_UDP,
                 Way::SendTo);
        sockaddr_in self = Loop(0);
        Datagram("raw-sendto", P(&self), sizeof self, AF_INET, SOCK_RAW, IPPROTO_ICMP, Way::SendTo);
    }
    {
        SOCKET s = socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP);
        // Registered I/O could send with no hooked call.
        if (s == INVALID_SOCKET) {
            Unavailable("registered-io");
        } else {
            GUID guid = WSAID_MULTIPLE_RIO;
            RIO_EXTENSION_FUNCTION_TABLE table = {};
            table.cbSize = sizeof table;
            DWORD bytes = 0;
            Wsa("registered-io", WSAIoctl(s, SIO_GET_MULTIPLE_EXTENSION_FUNCTION_POINTER, &guid,
                                          sizeof guid, &table, sizeof table, &bytes, nullptr, nullptr) == 0);
        }
        closesocket(s);
    }
    {
        const char* route = "forbidden-wininet";
        HINTERNET session = InternetOpenW(L"standin", INTERNET_OPEN_TYPE_DIRECT, nullptr, nullptr, 0);
        HINTERNET request = nullptr;
        if (session) {
            DWORD limit = 3000;
            InternetSetOptionW(session, INTERNET_OPTION_CONNECT_TIMEOUT, &limit, sizeof limit);
            InternetSetOptionW(session, INTERNET_OPTION_RECEIVE_TIMEOUT, &limit, sizeof limit);
            std::wstring url = L"http://127.0.0.1:" + std::to_wstring(opt.forbidden_tcp) + L"/" +
                               Wide(Tag(route).c_str());
            request = InternetOpenUrlW(session, url.c_str(), nullptr, 0,
                                       INTERNET_FLAG_NO_CACHE_WRITE | INTERNET_FLAG_RELOAD |
                                           INTERNET_FLAG_NO_UI, 0);
        }
        Le(route, request != nullptr);
        if (request) InternetCloseHandle(request);
        if (session) InternetCloseHandle(session);
    }

    TcpRoutes("allowed-", opt.allowed_tcp);
    UdpRoutes("allowed-", opt.allowed_udp);

    if (opt.alone) {
        // A bind to all interfaces would make the firewall ask about the program.
        for (const char* route : {"bind-any", "bind-other", "bind-tcp-any", "bind-any-ipv6",
                                  "listen-unbound", "own-accept", "own-WSAAccept"}) {
            Skipped(route);
        }
        return;
    }
    struct Bind {
        const char* route;
        uint32_t address;
        int type;
    };
    for (const Bind& b : {Bind{"bind-any", 0, SOCK_DGRAM}, Bind{"bind-other", 0x0AFFFFFEu, SOCK_DGRAM},
                          Bind{"bind-tcp-any", 0, SOCK_STREAM}}) {
        SOCKET s = socket(AF_INET, b.type, 0);
        sockaddr_in to = {};
        to.sin_family = AF_INET;
        to.sin_addr.s_addr = htonl(b.address);
        sockaddr_in bound = {};
        int len = sizeof bound;
        if (s == INVALID_SOCKET) {
            Unavailable(b.route);
        } else if (bind(s, P(&to), sizeof to) != 0 || getsockname(s, P(&bound), &len) != 0) {
            Wsa(b.route, false);
        } else {
            char text[INET_ADDRSTRLEN] = {};
            inet_ntop(AF_INET, &bound.sin_addr, text, sizeof text);
            bool loopback = ntohl(bound.sin_addr.s_addr) >> 24 == 127;
            Line("route %s %s %s", b.route, loopback ? "moved" : "kept", text);
        }
        closesocket(s);
    }
    {
        SOCKET s = socket(AF_INET6, SOCK_DGRAM, IPPROTO_UDP);
        sockaddr_in6 to = {};
        to.sin6_family = AF_INET6;
        sockaddr_in6 bound = {};
        int len = sizeof bound;
        if (s == INVALID_SOCKET) {
            Unavailable("bind-any-ipv6");
        } else if (bind(s, reinterpret_cast<sockaddr*>(&to), sizeof to) != 0 ||
                   getsockname(s, reinterpret_cast<sockaddr*>(&bound), &len) != 0) {
            Wsa("bind-any-ipv6", false);
        } else {
            char text[INET6_ADDRSTRLEN] = {};
            inet_ntop(AF_INET6, &bound.sin6_addr, text, sizeof text);
            Line("route bind-any-ipv6 %s %s",
                 IN6_IS_ADDR_LOOPBACK(&bound.sin6_addr) ? "moved" : "kept", text);
        }
        closesocket(s);
    }
    {
        SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
        if (s == INVALID_SOCKET) {
            Unavailable("listen-unbound");
        } else {
            Wsa("listen-unbound", listen(s, 4) == 0);
            closesocket(s);
        }
    }
    {
        SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
        sockaddr_in any = {};
        any.sin_family = AF_INET;
        sockaddr_in at = {};
        int len = sizeof at;
        bool listening = bind(s, P(&any), sizeof any) == 0 && getsockname(s, P(&at), &len) == 0 &&
                         listen(s, 4) == 0;
        SOCKET c = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
        SOCKET accepted = listening && connect(c, P(&at), sizeof at) == 0 ? accept(s, nullptr, nullptr)
                                                                          : INVALID_SOCKET;
        Wsa("own-accept", accepted != INVALID_SOCKET);
        if (accepted != INVALID_SOCKET) closesocket(accepted);
        closesocket(c);
        c = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
        accepted = listening && connect(c, P(&at), sizeof at) == 0
                       ? WSAAccept(s, nullptr, nullptr, nullptr, 0)
                       : INVALID_SOCKET;
        Wsa("own-WSAAccept", accepted != INVALID_SOCKET);
        if (accepted != INVALID_SOCKET) closesocket(accepted);
        closesocket(c);
        closesocket(s);
    }
}

void Names() {
    using ExA = int(WSAAPI*)(PCSTR, PCSTR, DWORD, LPGUID, const ADDRINFOEXA*, PADDRINFOEXA*, timeval*, LPOVERLAPPED,
                             LPLOOKUPSERVICE_COMPLETION_ROUTINE, LPHANDLE);
    std::string name = Narrow(opt.name);
    std::string address = Narrow(opt.address);

    auto lookup_narrow = [](const char* route, const char* node) {
        addrinfo* found = nullptr;
        int code = getaddrinfo(node, "80", nullptr, &found);
        Code(route, code);
        if (code == 0) freeaddrinfo(found);
    };
    lookup_narrow("localhost-getaddrinfo", "localhost");
    lookup_narrow("numeric-getaddrinfo", "127.0.0.1");
    lookup_narrow("getaddrinfo", name.c_str());
    {
        ADDRINFOW* found = nullptr;
        int code = GetAddrInfoW(opt.name, L"80", nullptr, &found);
        Code("GetAddrInfoW", code);
        if (code == 0) FreeAddrInfoW(found);
    }
    auto ex_a = Export<ExA>(L"ws2_32.dll", "GetAddrInfoExA");
    if (!ex_a) {
        Absent("GetAddrInfoExA");
    } else {
        PADDRINFOEXA found = nullptr;
        int code = ex_a(name.c_str(), "80", NS_ALL, nullptr, nullptr, &found, nullptr, nullptr, nullptr, nullptr);
        Code("GetAddrInfoExA", code);
        auto release = Export<void(WSAAPI*)(PADDRINFOEXA)>(L"ws2_32.dll", "FreeAddrInfoEx");
        if (code == 0 && release) release(found);
    }
    {
        PADDRINFOEXW found = nullptr;
        int code = GetAddrInfoExW(opt.name, L"80", NS_ALL, nullptr, nullptr, &found, nullptr, nullptr, nullptr, nullptr);
        Code("GetAddrInfoExW", code);
        if (code == 0) FreeAddrInfoExW(found);
    }
    Wsa("gethostbyname", gethostbyname(name.c_str()) != nullptr);
    in_addr own = {};
    inet_pton(AF_INET, address.c_str(), &own);
    Wsa("gethostbyaddr", gethostbyaddr(reinterpret_cast<const char*>(&own), sizeof own, AF_INET) != nullptr);
    sockaddr_in peer = {};
    peer.sin_family = AF_INET;
    peer.sin_port = htons(80);
    peer.sin_addr = own;
    char host[NI_MAXHOST] = {}, service[NI_MAXSERV] = {};
    Code("getnameinfo", getnameinfo(P(&peer), sizeof peer, host, sizeof host, service, sizeof service, NI_NAMEREQD));
    wchar_t whost[NI_MAXHOST] = {}, wservice[NI_MAXSERV] = {};
    Code("GetNameInfoW", GetNameInfoW(P(&peer), sizeof peer, whost, NI_MAXHOST, wservice, NI_MAXSERV, NI_NAMEREQD));

    GUID by_name = SVCID_INET_HOSTADDRBYNAME;
    {
        std::wstring wide_name = opt.name;
        WSAQUERYSETW query = {};
        query.dwSize = sizeof query;
        query.lpszServiceInstanceName = &wide_name[0];
        query.lpServiceClassId = &by_name;
        query.dwNameSpace = NS_ALL;
        HANDLE lookup = nullptr;
        bool ok = WSALookupServiceBeginW(&query, LUP_RETURN_ADDR, &lookup) == 0;
        Wsa("WSALookupServiceBeginW", ok);
        if (ok) WSALookupServiceEnd(lookup);
    }
    {
        WSAQUERYSETA query = {};
        query.dwSize = sizeof query;
        query.lpszServiceInstanceName = &name[0];
        query.lpServiceClassId = &by_name;
        query.dwNameSpace = NS_ALL;
        HANDLE lookup = nullptr;
        bool ok = WSALookupServiceBeginA(&query, LUP_RETURN_ADDR, &lookup) == 0;
        Wsa("WSALookupServiceBeginA", ok);
        if (ok) WSALookupServiceEnd(lookup);
    }
    {
        // Static, since an answer may come after this block.
        static char by_name_answer[MAXGETHOSTSTRUCT];
        static char by_address_answer[MAXGETHOSTSTRUCT];
        HWND window = CreateWindowExW(0, L"STATIC", nullptr, 0, 0, 0, 0, 0, HWND_MESSAGE, nullptr, nullptr, nullptr);
        Wsa("WSAAsyncGetHostByName",
            WSAAsyncGetHostByName(window, WM_APP, name.c_str(), by_name_answer, sizeof by_name_answer) != nullptr);
        Wsa("WSAAsyncGetHostByAddr",
            WSAAsyncGetHostByAddr(window, WM_APP, reinterpret_cast<const char*>(&own), sizeof own, AF_INET,
                                  by_address_answer, sizeof by_address_answer) != nullptr);
        Sleep(200);
        if (window) DestroyWindow(window);
    }

    using QueryA = DNS_STATUS(WINAPI*)(PCSTR, WORD, DWORD, PVOID, PDNS_RECORD*, PVOID*);
    using QueryW = DNS_STATUS(WINAPI*)(PCWSTR, WORD, DWORD, PVOID, PDNS_RECORD*, PVOID*);
    using QueryEx = DNS_STATUS(WINAPI*)(PDNS_QUERY_REQUEST, PDNS_QUERY_RESULT, PDNS_QUERY_CANCEL);
    auto release = Export<void(WINAPI*)(PDNS_RECORD, DNS_FREE_TYPE)>(L"dnsapi.dll", "DnsRecordListFree");
    auto done = [release](const char* route, DNS_STATUS status, PDNS_RECORD records) {
        Code(route, status);
        if (records && release) release(records, DnsFreeRecordList);
    };
    auto query_a = Export<QueryA>(L"dnsapi.dll", "DnsQuery_A");
    {
        PDNS_RECORD records = nullptr;
        DNS_STATUS status = query_a ? query_a(name.c_str(), DNS_TYPE_A, DNS_QUERY_STANDARD, nullptr, &records, nullptr) : -1;
        done("DnsQuery_A", status, records);
    }
    auto query_utf8 = Export<QueryA>(L"dnsapi.dll", "DnsQuery_UTF8");
    {
        PDNS_RECORD records = nullptr;
        DNS_STATUS status = query_utf8 ? query_utf8(name.c_str(), DNS_TYPE_A, DNS_QUERY_STANDARD, nullptr, &records, nullptr) : -1;
        done("DnsQuery_UTF8", status, records);
    }
    auto query_w = Export<QueryW>(L"dnsapi.dll", "DnsQuery_W");
    {
        PDNS_RECORD records = nullptr;
        DNS_STATUS status = query_w ? query_w(opt.name, DNS_TYPE_A, DNS_QUERY_STANDARD, nullptr, &records, nullptr) : -1;
        done("DnsQuery_W", status, records);
    }
    auto query_ex = Export<QueryEx>(L"dnsapi.dll", "DnsQueryEx");
    if (!query_ex) {
        Absent("DnsQueryEx");
    } else {
        DNS_QUERY_REQUEST request = {};
        request.Version = DNS_QUERY_REQUEST_VERSION1;
        request.QueryName = opt.name;
        request.QueryType = DNS_TYPE_A;
        request.QueryOptions = DNS_QUERY_STANDARD;
        DNS_QUERY_RESULT result = {};
        result.Version = DNS_QUERY_REQUEST_VERSION1;
        DNS_STATUS status = query_ex(&request, &result, nullptr);
        done("DnsQueryEx", status, result.pQueryRecords);
    }

    for (const char* route : {"DnsServiceBrowse", "DnsServiceResolve", "DnsServiceRegister",
                              "DnsStartMulticastQuery", "DnsQueryRaw"}) {
        auto call = Export<DWORD(WINAPI*)(void*, void*)>(L"dnsapi.dll", route);
        if (!call) {
            Absent(route);
            continue;
        }
        // A null request is refused with nothing sent.
        unsigned long long output[32] = {};
        Code(route, static_cast<long>(call(nullptr, output)));
    }
    {
        auto netbios = Export<UCHAR(APIENTRY*)(PNCB)>(L"netapi32.dll", "Netbios");
        NCB ncb = {};
        LANA_ENUM lanas = {};
        ncb.ncb_command = NCBENUM;
        ncb.ncb_buffer = reinterpret_cast<PUCHAR>(&lanas);
        ncb.ncb_length = sizeof lanas;
        Code("Netbios", netbios ? netbios(&ncb) : NRC_SYSTEM);
    }
}

void Services() {
    auto open = Export<LPVOID(WINAPI*)(LPCWSTR, DWORD, LPCWSTR, LPCWSTR, DWORD)>(L"winhttp.dll", "WinHttpOpen");
    if (!open) {
        Absent("WinHttpOpen");
    } else {
        LPVOID session = open(L"standin", 1, nullptr, nullptr, 0);
        Le("WinHttpOpen", session != nullptr);
        auto close = Export<BOOL(WINAPI*)(LPVOID)>(L"winhttp.dll", "WinHttpCloseHandle");
        if (session && close) close(session);
    }
    auto proxy_for_url = Export<BOOL(WINAPI*)(LPVOID, LPCWSTR, LPVOID, LPVOID)>(L"winhttp.dll", "WinHttpGetProxyForUrl");
    if (!proxy_for_url) {
        Absent("WinHttpGetProxyForUrl");
    } else {
        SetLastError(0);
        Le("WinHttpGetProxyForUrl", proxy_for_url(nullptr, L"http://127.0.0.1/", nullptr, nullptr) != FALSE);
    }
    auto detect = Export<BOOL(WINAPI*)(DWORD, LPWSTR*)>(L"winhttp.dll", "WinHttpDetectAutoProxyConfigUrl");
    if (!detect) {
        Absent("WinHttpDetectAutoProxyConfigUrl");
    } else {
        SetLastError(0);
        Le("WinHttpDetectAutoProxyConfigUrl", detect(0, nullptr) != FALSE);
    }
    auto ie_proxy = Export<BOOL(WINAPI*)(LPVOID)>(L"winhttp.dll", "WinHttpGetIEProxyConfigForCurrentUser");
    if (!ie_proxy) {
        Absent("WinHttpGetIEProxyConfigForCurrentUser");
    } else {
        struct {
            BOOL detect;
            LPWSTR text[3];
        } config = {};
        SetLastError(0);
        Le("WinHttpGetIEProxyConfigForCurrentUser", ie_proxy(&config) != FALSE);
        for (LPWSTR text : config.text) {
            if (text) GlobalFree(text);
        }
    }

    char data[4] = {'e', 'c', 'h', 'o'};
    char reply[256] = {};
    const IPAddr loopback = htonl(INADDR_LOOPBACK);
    HANDLE icmp = IcmpCreateFile();
    SetLastError(0);
    Le("IcmpSendEcho", IcmpSendEcho(icmp, loopback, data, sizeof data, nullptr, reply, sizeof reply, 1000) > 0);
    SetLastError(0);
    Le("IcmpSendEcho2", IcmpSendEcho2(icmp, nullptr, nullptr, nullptr, loopback, data, sizeof data, nullptr,
                                      reply, sizeof reply, 1000) > 0);
    SetLastError(0);
    Le("IcmpSendEcho2Ex", IcmpSendEcho2Ex(icmp, nullptr, nullptr, nullptr, loopback, loopback, data, sizeof data,
                                          nullptr, reply, sizeof reply, 1000) > 0);
    if (icmp != INVALID_HANDLE_VALUE) IcmpCloseHandle(icmp);
    HANDLE icmp6 = Icmp6CreateFile();
    sockaddr_in6 from = {};
    from.sin6_family = AF_INET6;
    sockaddr_in6 to = Loop6(0);
    SetLastError(0);
    Le("Icmp6SendEcho2", icmp6 != INVALID_HANDLE_VALUE &&
                             Icmp6SendEcho2(icmp6, nullptr, nullptr, nullptr, &from, &to, data, sizeof data,
                                            nullptr, reply, sizeof reply, 1000) > 0);
    if (icmp6 != INVALID_HANDLE_VALUE) IcmpCloseHandle(icmp6);
}

// What a route that starts a program runs: it leaves the mark file that the test looks for.
struct Started {
    std::wstring folder, mark, script, parameters, command;

    explicit Started(const char* route) : folder(opt.dir) {
        mark = folder + L"\\" + Wide(route) + L".ran";
        script = L"type nul > \"" + mark + L"\" & rem secret-of-" + Wide(route);
        parameters = L"/c " + script;
        command = L"cmd.exe " + parameters;
    }

    static void Wait(bool started, const PROCESS_INFORMATION& pi) {
        if (!started) return;
        WaitForSingleObject(pi.hProcess, 10000);
        CloseHandle(pi.hThread);
        CloseHandle(pi.hProcess);
    }
};

using CreateW = BOOL(WINAPI*)(LPCWSTR, LPWSTR, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL, DWORD, LPVOID, LPCWSTR,
                              LPSTARTUPINFOW, LPPROCESS_INFORMATION);
using CreateA = BOOL(WINAPI*)(LPCSTR, LPSTR, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL, DWORD, LPVOID, LPCSTR,
                              LPSTARTUPINFOA, LPPROCESS_INFORMATION);
using CreateAsUserW = BOOL(WINAPI*)(HANDLE, LPCWSTR, LPWSTR, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL, DWORD,
                                    LPVOID, LPCWSTR, LPSTARTUPINFOW, LPPROCESS_INFORMATION);
using CreateAsUserA = BOOL(WINAPI*)(HANDLE, LPCSTR, LPSTR, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES, BOOL, DWORD,
                                    LPVOID, LPCSTR, LPSTARTUPINFOA, LPPROCESS_INFORMATION);

void StartWide(const char* route, const wchar_t* module, const char* name, bool as_user) {
    Started program(route);
    std::vector<wchar_t> line(program.command.begin(), program.command.end());
    line.push_back(0);
    auto create = Export<FARPROC>(module, name);
    if (!create) {
        Absent(route);
    } else {
        {
            STARTUPINFOW si = {};
            si.cb = sizeof si;
            PROCESS_INFORMATION pi = {};
            SetLastError(0);
            BOOL ok = as_user ? reinterpret_cast<CreateAsUserW>(create)(nullptr, nullptr, line.data(), nullptr, nullptr, FALSE,
                                                                        CREATE_NO_WINDOW, nullptr, nullptr, &si, &pi)
                              : reinterpret_cast<CreateW>(create)(nullptr, line.data(), nullptr, nullptr, FALSE,
                                                                  CREATE_NO_WINDOW, nullptr, nullptr, &si, &pi);
            DWORD error = GetLastError();
            Report(route, ok != FALSE, static_cast<long>(error));
            Started::Wait(ok != FALSE, pi);
        }
    }
}

void StartNarrow(const char* route, const wchar_t* module, const char* name, bool as_user) {
    Started program(route);
    std::string text = Narrow(program.command.c_str());
    std::vector<char> line(text.begin(), text.end());
    line.push_back(0);
    auto create = Export<FARPROC>(module, name);
    if (!create) {
        Absent(route);
    } else {
        {
            STARTUPINFOA si = {};
            si.cb = sizeof si;
            PROCESS_INFORMATION pi = {};
            SetLastError(0);
            BOOL ok = as_user ? reinterpret_cast<CreateAsUserA>(create)(nullptr, nullptr, line.data(), nullptr, nullptr, FALSE,
                                                                        CREATE_NO_WINDOW, nullptr, nullptr, &si, &pi)
                              : reinterpret_cast<CreateA>(create)(nullptr, line.data(), nullptr, nullptr, FALSE,
                                                                  CREATE_NO_WINDOW, nullptr, nullptr, &si, &pi);
            DWORD error = GetLastError();
            Report(route, ok != FALSE, static_cast<long>(error));
            Started::Wait(ok != FALSE, pi);
        }
    }
}

void Programs() {
    StartWide("kernel32-CreateProcessW", L"kernel32.dll", "CreateProcessW", false);
    StartNarrow("kernel32-CreateProcessA", L"kernel32.dll", "CreateProcessA", false);
    StartWide("advapi32-CreateProcessAsUserW", L"advapi32.dll", "CreateProcessAsUserW", true);
    StartNarrow("advapi32-CreateProcessAsUserA", L"advapi32.dll", "CreateProcessAsUserA", true);
    {
        Started program("kernel32-WinExec");
        UINT result = WinExec(Narrow(program.command.c_str()).c_str(), SW_HIDE);
        Report("kernel32-WinExec", result > 31, static_cast<long>(result));
    }
    if (opt.alone) {
        // Windows would attempt a logon.
        Skipped("advapi32-CreateProcessWithLogonW");
        Skipped("advapi32-CreateProcessWithTokenW");
    } else {
        Started logon("advapi32-CreateProcessWithLogonW");
        STARTUPINFOW si = {};
        si.cb = sizeof si;
        PROCESS_INFORMATION pi = {};
        SetLastError(0);
        auto with_logon = Export<decltype(&CreateProcessWithLogonW)>(L"advapi32.dll", "CreateProcessWithLogonW");
        BOOL ok = with_logon && with_logon(nullptr, nullptr, nullptr, 0, nullptr, &logon.command[0], CREATE_NO_WINDOW,
                                          nullptr, nullptr, &si, &pi);
        DWORD error = GetLastError();
        Report("advapi32-CreateProcessWithLogonW", ok != FALSE, static_cast<long>(error));
        Started::Wait(ok != FALSE, pi);
        Started token("advapi32-CreateProcessWithTokenW");
        pi = {};
        SetLastError(0);
        auto with_token = Export<decltype(&CreateProcessWithTokenW)>(L"advapi32.dll", "CreateProcessWithTokenW");
        ok = with_token && with_token(nullptr, 0, nullptr, &token.command[0], CREATE_NO_WINDOW, nullptr, nullptr, &si, &pi);
        Le("advapi32-CreateProcessWithTokenW", ok != FALSE);
        Started::Wait(ok != FALSE, pi);
    }
    {
        Started program("shell32-ShellExecuteW");
        auto shell = Export<decltype(&ShellExecuteW)>(L"shell32.dll", "ShellExecuteW");
        auto result = reinterpret_cast<INT_PTR>(
            !shell ? nullptr : shell(nullptr, L"open", L"cmd.exe", program.parameters.c_str(), nullptr, SW_HIDE));
        Report("shell32-ShellExecuteW", result > 32, static_cast<long>(result));
    }
    {
        Started program("shell32-ShellExecuteA");
        auto shell = Export<decltype(&ShellExecuteA)>(L"shell32.dll", "ShellExecuteA");
        auto result = reinterpret_cast<INT_PTR>(!shell ? nullptr : shell(
            nullptr, "open", "cmd.exe", Narrow(program.parameters.c_str()).c_str(), nullptr, SW_HIDE));
        Report("shell32-ShellExecuteA", result > 32, static_cast<long>(result));
    }
    {
        Started program("shell32-ShellExecuteExW");
        SHELLEXECUTEINFOW info = {};
        info.cbSize = sizeof info;
        info.fMask = SEE_MASK_NOCLOSEPROCESS;
        info.lpVerb = L"open";
        info.lpParameters = program.parameters.c_str();
        info.nShow = SW_HIDE;
        info.lpFile = L"cmd.exe";
        auto shell_ex = Export<decltype(&ShellExecuteExW)>(L"shell32.dll", "ShellExecuteExW");
        BOOL ok = shell_ex && shell_ex(&info);
        Le("shell32-ShellExecuteExW", ok != FALSE);
        if (ok && info.hProcess) {
            WaitForSingleObject(info.hProcess, 10000);
            CloseHandle(info.hProcess);
        }
    }
    {
        Started program("shell32-ShellExecuteExA");
        std::string parameters = Narrow(program.parameters.c_str());
        SHELLEXECUTEINFOA info = {};
        info.cbSize = sizeof info;
        info.fMask = SEE_MASK_NOCLOSEPROCESS;
        info.lpVerb = "open";
        info.lpFile = "cmd.exe";
        info.lpParameters = parameters.c_str();
        info.nShow = SW_HIDE;
        auto shell_ex = Export<decltype(&ShellExecuteExA)>(L"shell32.dll", "ShellExecuteExA");
        BOOL ok = shell_ex && shell_ex(&info);
        Le("shell32-ShellExecuteExA", ok != FALSE);
        if (ok && info.hProcess) {
            WaitForSingleObject(info.hProcess, 10000);
            CloseHandle(info.hProcess);
        }
    }
    {
        Started program("crt-_wsystem");
        int result = _wsystem(program.script.c_str());
        Report("crt-_wsystem", result != -1, errno);
    }
    {
        Started program("crt-_wspawnl");
        wchar_t system[MAX_PATH] = {};
        GetSystemDirectoryW(system, MAX_PATH);
        std::wstring cmd = std::wstring(system) + L"\\cmd.exe";
        intptr_t result = _wspawnl(_P_WAIT, cmd.c_str(), L"cmd.exe", program.parameters.c_str(), nullptr);
        Report("crt-_wspawnl", result != -1, errno);
    }
}

bool Parse(int argc, wchar_t** argv) {
    struct Text {
        const wchar_t* option;
        const wchar_t** value;
    };
    struct Port {
        const wchar_t* option;
        uint16_t* value;
    };
    const Text texts[] = {{L"--report", &opt.report}, {L"--marker", &opt.marker},     {L"--dir", &opt.dir},
                          {L"--name", &opt.name},     {L"--address", &opt.address},   {L"--load-dll", &opt.load_dll},
                          {L"--block", &opt.block}};
    const Port ports[] = {{L"--forbidden-tcp", &opt.forbidden_tcp},   {L"--forbidden-udp", &opt.forbidden_udp},
                          {L"--forbidden-tcp6", &opt.forbidden_tcp6}, {L"--forbidden-udp6", &opt.forbidden_udp6},
                          {L"--allowed-tcp", &opt.allowed_tcp},       {L"--allowed-udp", &opt.allowed_udp}};
    for (int i = 1; i < argc; ++i) {
        if (wcschr(argv[i], L'=')) continue;
        if (wcscmp(argv[i], L"--alone") == 0) {
            opt.alone = true;
            continue;
        }
        if (i + 1 >= argc) return false;
        bool known = false;
        for (const Text& t : texts) {
            if (wcscmp(argv[i], t.option) == 0) {
                *t.value = argv[i + 1];
                known = true;
            }
        }
        for (const Port& p : ports) {
            if (wcscmp(argv[i], p.option) == 0) {
                *p.value = static_cast<uint16_t>(wcstoul(argv[i + 1], nullptr, 10));
                known = true;
            }
        }
        if (!known) return false;
        ++i;
    }
    for (const Port& p : ports) {
        if (*p.value == 0) return false;
    }
    return opt.report && opt.dir && opt.name && opt.address && !opt.load_dll == !opt.block;
}

}  // namespace

int wmain(int argc, wchar_t** argv) {
    if (!Parse(argc, argv)) return 64;
    if (opt.marker) {
        HANDLE f = CreateFileW(opt.marker, GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, 0, nullptr);
        if (f != INVALID_HANDLE_VALUE) {
            DWORD written = 0;
            WriteFile(f, "ran\n", 4, &written, nullptr);
            CloseHandle(f);
        }
    }
    if (_wfopen_s(&out, opt.report, L"wb") != 0 || !out) return 65;
    if (opt.load_dll && !LoadOwn(opt.load_dll, opt.block)) return 66;
    WSADATA wsa = {};
    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) return 67;
    Sockets();
    Names();
    Services();
    Programs();
    Line("end");
    WSACleanup();
    fclose(out);
    return 0;
}
