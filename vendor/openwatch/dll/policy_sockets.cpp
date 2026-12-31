// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The socket hooks: where the game may connect, send, bind, listen and accept.
#include <winsock2.h>
#include <ws2tcpip.h>
#include <mswsock.h>
#include <windows.h>

#include <cstdio>
#include <cstring>

#include "policy_internal.h"
#include "util.h"

#ifndef SIO_GET_MULTIPLE_EXTENSION_FUNCTION_POINTER
#define SIO_GET_MULTIPLE_EXTENSION_FUNCTION_POINTER _WSAIORW(IOC_WS2, 36)
#endif
#ifndef WSAID_MULTIPLE_RIO
// {8509e781-31ad-4217-817a-4f19c582d135}
static const GUID WSAID_MULTIPLE_RIO = {
    0x8509e781, 0x31ad, 0x4217, {0x81, 0x7a, 0x4f, 0x19, 0xc5, 0x82, 0xd1, 0x35}};
#endif

namespace ow {
namespace policy {
namespace internal {

namespace {

// Trampolines to the exports' own code, filled in by the hook library.
int(WSAAPI* o_connect)(SOCKET, const sockaddr*, int);
int(WSAAPI* o_WSAConnect)(SOCKET, const sockaddr*, int, LPWSABUF, LPWSABUF, LPQOS, LPQOS);
int(WSAAPI* o_sendto)(SOCKET, const char*, int, int, const sockaddr*, int);
int(WSAAPI* o_WSASendTo)(SOCKET, LPWSABUF, DWORD, LPDWORD, DWORD, const sockaddr*, int, LPWSAOVERLAPPED,
                         LPWSAOVERLAPPED_COMPLETION_ROUTINE);
int(WSAAPI* o_WSASendMsg)(SOCKET, LPWSAMSG, DWORD, LPDWORD, LPWSAOVERLAPPED, LPWSAOVERLAPPED_COMPLETION_ROUTINE);
int(WSAAPI* o_send)(SOCKET, const char*, int, int);
int(WSAAPI* o_WSASend)(SOCKET, LPWSABUF, DWORD, LPDWORD, DWORD, LPWSAOVERLAPPED, LPWSAOVERLAPPED_COMPLETION_ROUTINE);
int(WSAAPI* o_bind)(SOCKET, const sockaddr*, int);
int(WSAAPI* o_listen)(SOCKET, int);
SOCKET(WSAAPI* o_accept)(SOCKET, sockaddr*, int*);
SOCKET(WSAAPI* o_WSAAccept)(SOCKET, sockaddr*, LPINT, LPCONDITIONPROC, DWORD_PTR);
int(WSAAPI* o_WSAIoctl)(SOCKET, DWORD, LPVOID, DWORD, LPVOID, DWORD, LPDWORD, LPWSAOVERLAPPED,
                        LPWSAOVERLAPPED_COMPLETION_ROUTINE);

// The extension functions the game asked for through WSAIoctl, which the policy answers with its own: the first one the
// system handed out of each kind, kept for good by an atomic exchange, so that game threads asking at once agree.
using ConnectExFn = BOOL(PASCAL*)(SOCKET, const sockaddr*, int, PVOID, DWORD, LPDWORD, LPOVERLAPPED);
using SendMsgFn = int(WSAAPI*)(SOCKET, LPWSAMSG, DWORD, LPDWORD, LPWSAOVERLAPPED, LPWSAOVERLAPPED_COMPLETION_ROUTINE);
void* volatile g_real_connectex = nullptr;
void* volatile g_real_sendmsg = nullptr;

// Keeps real in slot when the slot is empty; false when the slot holds another function already.
bool KeepExtension(void* volatile* slot, void* real) {
    void* before = InterlockedCompareExchangePointer(slot, real, nullptr);
    return before == nullptr || before == real;
}

template <typename F>
F Kept(void* volatile* slot) {
    return reinterpret_cast<F>(InterlockedCompareExchangePointer(slot, nullptr, nullptr));
}

struct Dest {
    sockaddr_storage address;
    int length;
};

Proto SocketProto(SOCKET s) {
    int type = 0;
    int len = sizeof type;
    if (getsockopt(s, SOL_SOCKET, SO_TYPE, reinterpret_cast<char*>(&type), &len) == 0) {
        if (type == SOCK_STREAM) return Proto::TCP;
        if (type == SOCK_DGRAM) return Proto::UDP;
    }
    return Proto::Any;
}

Verdict JudgeDestination(SOCKET s, const sockaddr* name, int namelen, Dest* dest) {
    if (!CopySockaddr(name, namelen, &dest->address, &dest->length)) return Verdict::Fault;
    return JudgeStorage(g_rules, dest->address, dest->length, SocketProto(s));
}

const sockaddr* AsSockaddr(const Dest& dest) { return reinterpret_cast<const sockaddr*>(&dest.address); }

// The verdict on a connected socket by whom it is connected to. A socket that is not connected gets Pass: the call
// that follows fails by itself and sends nothing.
Verdict JudgePeer(SOCKET s, sockaddr_storage* peer, int* peer_len) {
    memset(peer, 0, sizeof *peer);
    *peer_len = sizeof *peer;
    if (g_getpeername(s, reinterpret_cast<sockaddr*>(peer), peer_len) != 0) return Verdict::Pass;
    if (peer->ss_family == 1) return Verdict::Pass;  // AF_UNIX
    Endpoint ep;
    if (!EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(peer), *peer_len, &ep)) return Verdict::Refuse;
    if (g_rules.EndpointAllowed(ep, SocketProto(s))) return Verdict::Pass;
    if (IsLoopback(ep.address)) {
        // The accepted end of a connection between two sockets of the game: its peer is the other socket's ephemeral
        // port, and its own port is one the game bound.
        sockaddr_storage me = {};
        int me_len = sizeof me;
        Endpoint mine;
        if (g_getsockname(s, reinterpret_cast<sockaddr*>(&me), &me_len) == 0 &&
            EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(&me), me_len, &mine) && IsLoopback(mine.address) &&
            g_rules.HasOwnPort(mine.port)) {
            return Verdict::Pass;
        }
    }
    return Verdict::Refuse;
}

// True when the send must be stopped; the error is set.
bool StopSend(const char* what, SOCKET s) {
    sockaddr_storage peer;
    int peer_len = 0;
    if (JudgePeer(s, &peer, &peer_len) != Verdict::Refuse) return false;
    char text[96];
    DescribeSockaddr(reinterpret_cast<const sockaddr*>(&peer), peer_len, text, sizeof text);
    char detail[128];
    _snprintf_s(detail, sizeof detail, _TRUNCATE, "to %s", text);
    Refused(what, detail);
    WSASetLastError(WSAECONNRESET);
    return true;
}

// The port a socket is now bound to, when that is a loopback address: the game may reach it.
void NoteBound(SOCKET s) {
    sockaddr_storage ss = {};
    int len = sizeof ss;
    Endpoint ep;
    if (g_getsockname(s, reinterpret_cast<sockaddr*>(&ss), &len) == 0 &&
        EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(&ss), len, &ep) && IsLoopback(ep.address)) {
        g_rules.NoteOwnPort(ep.port);
    }
}

bool LocalPeer(SOCKET s) {
    sockaddr_storage peer = {};
    int len = sizeof peer;
    if (g_getpeername(s, reinterpret_cast<sockaddr*>(&peer), &len) != 0) return false;
    if (peer.ss_family == 1) return true;
    Endpoint ep;
    return EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(&peer), len, &ep) && IsLoopback(ep.address);
}

// Tells the observer, when there is one, the port of a connect that was let through.
void NoteDial(const Dest& dest) {
    ConnectObserver observer = g_observer;
    Endpoint ep;
    if (observer && EndpointFromSockaddr(AsSockaddr(dest), dest.length, &ep)) observer(ep.port);
}

int ConnectGate(SOCKET s, const char* what, const sockaddr* name, int namelen, Dest* dest) {
    switch (JudgeDestination(s, name, namelen, dest)) {
        case Verdict::Pass:
            InterlockedIncrement(&g_tally.connects_passed);
            NoteDial(*dest);
            return 0;
        case Verdict::Refuse:
            InterlockedIncrement(&g_tally.connects_refused);
            RefusedEndpoint(what, AsSockaddr(*dest), dest->length);
            WSASetLastError(WSAECONNREFUSED);
            return SOCKET_ERROR;
        default:
            WSASetLastError(WSAEFAULT);
            return SOCKET_ERROR;
    }
}

int WSAAPI Hook_connect(SOCKET s, const sockaddr* name, int namelen) {
    Dest dest;
    if (ConnectGate(s, "connect", name, namelen, &dest) != 0) return SOCKET_ERROR;
    return o_connect(s, AsSockaddr(dest), dest.length);
}

int WSAAPI Hook_WSAConnect(SOCKET s, const sockaddr* name, int namelen, LPWSABUF caller, LPWSABUF callee, LPQOS sqos,
                           LPQOS gqos) {
    Dest dest;
    if (ConnectGate(s, "WSAConnect", name, namelen, &dest) != 0) return SOCKET_ERROR;
    return o_WSAConnect(s, AsSockaddr(dest), dest.length, caller, callee, sqos, gqos);
}

// The name-taking connects cannot be judged before they resolve and connect inside Winsock, and the game has no need
// of them: its servers are addresses. They are refused.
BOOL PASCAL Hook_WSAConnectByNameA(SOCKET, LPCSTR node, LPCSTR service, LPDWORD, LPSOCKADDR, LPDWORD, LPSOCKADDR,
                                   const timeval*, LPWSAOVERLAPPED) {
    char name[160], port[24];
    ReadText(node, name, sizeof name);
    ReadText(service, port, sizeof port);
    char detail[200];
    _snprintf_s(detail, sizeof detail, _TRUNCATE, "%s:%s", name, port);
    InterlockedIncrement(&g_tally.connects_refused);
    Refused("WSAConnectByNameA", detail);
    WSASetLastError(WSAECONNREFUSED);
    return FALSE;
}

BOOL PASCAL Hook_WSAConnectByNameW(SOCKET, LPWSTR node, LPWSTR service, LPDWORD, LPSOCKADDR, LPDWORD, LPSOCKADDR,
                                   const timeval*, LPWSAOVERLAPPED) {
    char name[160], port[24];
    ReadTextW(node, name, sizeof name);
    ReadTextW(service, port, sizeof port);
    char detail[200];
    _snprintf_s(detail, sizeof detail, _TRUNCATE, "%s:%s", name, port);
    InterlockedIncrement(&g_tally.connects_refused);
    Refused("WSAConnectByNameW", detail);
    WSASetLastError(WSAECONNREFUSED);
    return FALSE;
}

BOOL PASCAL Hook_WSAConnectByList(SOCKET, PSOCKET_ADDRESS_LIST, LPDWORD, LPSOCKADDR, LPDWORD, LPSOCKADDR, const timeval*,
                                  LPWSAOVERLAPPED) {
    InterlockedIncrement(&g_tally.connects_refused);
    Refused("WSAConnectByList", "(a list of addresses)");
    WSASetLastError(WSAECONNREFUSED);
    return FALSE;
}

int WSAAPI Hook_sendto(SOCKET s, const char* buf, int len, int flags, const sockaddr* to, int tolen) {
    if (!to) {
        if (StopSend("sendto", s)) return SOCKET_ERROR;
        return o_sendto(s, buf, len, flags, to, tolen);
    }
    Dest dest;
    switch (JudgeDestination(s, to, tolen, &dest)) {
        case Verdict::Pass:
            return o_sendto(s, buf, len, flags, AsSockaddr(dest), dest.length);
        case Verdict::Refuse:
            RefusedEndpoint("sendto", AsSockaddr(dest), dest.length);
            WSASetLastError(WSAECONNREFUSED);
            return SOCKET_ERROR;
        default:
            WSASetLastError(WSAEFAULT);
            return SOCKET_ERROR;
    }
}

int WSAAPI Hook_WSASendTo(SOCKET s, LPWSABUF bufs, DWORD count, LPDWORD sent, DWORD flags, const sockaddr* to, int tolen,
                          LPWSAOVERLAPPED ov, LPWSAOVERLAPPED_COMPLETION_ROUTINE routine) {
    if (!to) {
        if (StopSend("WSASendTo", s)) return SOCKET_ERROR;
        return o_WSASendTo(s, bufs, count, sent, flags, to, tolen, ov, routine);
    }
    Dest dest;
    switch (JudgeDestination(s, to, tolen, &dest)) {
        case Verdict::Pass:
            return o_WSASendTo(s, bufs, count, sent, flags, AsSockaddr(dest), dest.length, ov, routine);
        case Verdict::Refuse:
            RefusedEndpoint("WSASendTo", AsSockaddr(dest), dest.length);
            WSASetLastError(WSAECONNREFUSED);
            return SOCKET_ERROR;
        default:
            WSASetLastError(WSAEFAULT);
            return SOCKET_ERROR;
    }
}

int SendMsgGate(int(WSAAPI* real)(SOCKET, LPWSAMSG, DWORD, LPDWORD, LPWSAOVERLAPPED, LPWSAOVERLAPPED_COMPLETION_ROUTINE),
                SOCKET s, LPWSAMSG msg, DWORD flags, LPDWORD sent, LPWSAOVERLAPPED ov,
                LPWSAOVERLAPPED_COMPLETION_ROUTINE routine) {
    if (!real) {
        WSASetLastError(WSAEOPNOTSUPP);
        return SOCKET_ERROR;
    }
    WSAMSG copy;
    if (!msg || !SafeCopy(&copy, msg, sizeof copy)) {
        WSASetLastError(WSAEFAULT);
        return SOCKET_ERROR;
    }
    if (!copy.name) {
        if (StopSend("WSASendMsg", s)) return SOCKET_ERROR;
        return real(s, msg, flags, sent, ov, routine);
    }
    Dest dest;
    switch (JudgeDestination(s, copy.name, copy.namelen, &dest)) {
        case Verdict::Pass:
            copy.name = const_cast<sockaddr*>(AsSockaddr(dest));
            copy.namelen = dest.length;
            return real(s, &copy, flags, sent, ov, routine);
        case Verdict::Refuse:
            RefusedEndpoint("WSASendMsg", AsSockaddr(dest), dest.length);
            WSASetLastError(WSAECONNREFUSED);
            return SOCKET_ERROR;
        default:
            WSASetLastError(WSAEFAULT);
            return SOCKET_ERROR;
    }
}

int WSAAPI Hook_WSASendMsg(SOCKET s, LPWSAMSG msg, DWORD flags, LPDWORD sent, LPWSAOVERLAPPED ov,
                           LPWSAOVERLAPPED_COMPLETION_ROUTINE routine) {
    return SendMsgGate(o_WSASendMsg, s, msg, flags, sent, ov, routine);
}

int WSAAPI Extension_WSASendMsg(SOCKET s, LPWSAMSG msg, DWORD flags, LPDWORD sent, LPWSAOVERLAPPED ov,
                                LPWSAOVERLAPPED_COMPLETION_ROUTINE routine) {
    return SendMsgGate(Kept<SendMsgFn>(&g_real_sendmsg), s, msg, flags, sent, ov, routine);
}

BOOL PASCAL Extension_ConnectEx(SOCKET s, const sockaddr* name, int namelen, PVOID send_buffer, DWORD send_length,
                                LPDWORD sent, LPOVERLAPPED ov) {
    Dest dest;
    ConnectExFn real = Kept<ConnectExFn>(&g_real_connectex);
    if (!real) {
        WSASetLastError(WSAEOPNOTSUPP);
        return FALSE;
    }
    if (ConnectGate(s, "ConnectEx", name, namelen, &dest) != 0) return FALSE;
    return real(s, AsSockaddr(dest), dest.length, send_buffer, send_length, sent, ov);
}

int WSAAPI Hook_send(SOCKET s, const char* buf, int len, int flags) {
    if (StopSend("send", s)) return SOCKET_ERROR;
    return o_send(s, buf, len, flags);
}

int WSAAPI Hook_WSASend(SOCKET s, LPWSABUF bufs, DWORD count, LPDWORD sent, DWORD flags, LPWSAOVERLAPPED ov,
                        LPWSAOVERLAPPED_COMPLETION_ROUTINE routine) {
    if (StopSend("WSASend", s)) return SOCKET_ERROR;
    return o_WSASend(s, bufs, count, sent, flags, ov, routine);
}

// LogWildcardBind logs a bind to every interface the policy let through, once for each port and socket type: the port
// the system gave, the result and whether the socket lets another bind share its port (SO_REUSEADDR). Two games on one
// PC whose voice sockets share a port get each other's packets on one of them, and the other's voice library hears
// nothing; this line, in each game's log, shows it.
static void LogWildcardBind(SOCKET s, int result) {
    const int error = result == 0 ? 0 : WSAGetLastError();
    int type = 0, reuse = 0, exclusive = 0;
    int len = sizeof type;
    getsockopt(s, SOL_SOCKET, SO_TYPE, reinterpret_cast<char*>(&type), &len);
    len = sizeof reuse;
    getsockopt(s, SOL_SOCKET, SO_REUSEADDR, reinterpret_cast<char*>(&reuse), &len);
    len = sizeof exclusive;
    getsockopt(s, SOL_SOCKET, SO_EXCLUSIVEADDRUSE, reinterpret_cast<char*>(&exclusive), &len);
    unsigned port = 0;
    sockaddr_storage me = {};
    int me_len = sizeof me;
    if (result == 0 && g_getsockname(s, reinterpret_cast<sockaddr*>(&me), &me_len) == 0) {
        if (me.ss_family == AF_INET) port = ntohs(reinterpret_cast<sockaddr_in*>(&me)->sin_port);
        if (me.ss_family == AF_INET6) port = ntohs(reinterpret_cast<sockaddr_in6*>(&me)->sin6_port);
    }
    char key[48];
    _snprintf_s(key, sizeof key, _TRUNCATE, "bind-wildcard %d %u %d", type, port, error);
    uint32_t n = g_limiter.Hit(HashText(key));
    if (n) {
        log::Write("policy: let through a bind to every interface: %s port %u, %s, shared port %s%s (x%u)",
                   type == SOCK_DGRAM ? "UDP" : type == SOCK_STREAM ? "TCP" : "socket", port,
                   error ? "failed" : "bound", reuse ? "allowed" : "not allowed", exclusive ? ", exclusive" : "", n);
        if (error) log::Write("policy: the bind failed with error %d", error);
    }
    WSASetLastError(error);
}

int WSAAPI Hook_bind(SOCKET s, const sockaddr* name, int namelen) {
    sockaddr_storage copy;
    int len = 0;
    if (!CopySockaddr(name, namelen, &copy, &len)) {
        WSASetLastError(WSAEFAULT);
        return SOCKET_ERROR;
    }
    bool moved = false, kept_wildcard = false;
    const bool wildcard_allowed = g_rules.WildcardBindsAllowed();
    if (copy.ss_family == AF_INET && len >= static_cast<int>(sizeof(sockaddr_in))) {
        sockaddr_in* in = reinterpret_cast<sockaddr_in*>(&copy);
        if (wildcard_allowed && in->sin_addr.s_addr == htonl(INADDR_ANY)) {
            kept_wildcard = true;
        } else if ((ntohl(in->sin_addr.s_addr) >> 24) != 127) {
            int socket_type = 0;
            int type_len = sizeof socket_type;
            const Address* route = g_rules.UDPBind();
            if (route && getsockopt(s, SOL_SOCKET, SO_TYPE, reinterpret_cast<char*>(&socket_type), &type_len) == 0 &&
                socket_type == SOCK_DGRAM) {
                memcpy(&in->sin_addr, route->bytes + 12, sizeof in->sin_addr);
            } else {
                in->sin_addr.s_addr = htonl(INADDR_LOOPBACK);
            }
            moved = true;
        }
    } else if (copy.ss_family == AF_INET6 && len >= static_cast<int>(sizeof(sockaddr_in6))) {
        sockaddr_in6* in6 = reinterpret_cast<sockaddr_in6*>(&copy);
        Address address;
        memcpy(address.bytes, &in6->sin6_addr, 16);
        static const uint8_t kAny6[16] = {};
        if (wildcard_allowed && memcmp(address.bytes, kAny6, 16) == 0) {
            kept_wildcard = true;
        } else if (!IsLoopback(address)) {
            memset(&in6->sin6_addr, 0, sizeof in6->sin6_addr);
            in6->sin6_addr.s6_addr[15] = 1;
            in6->sin6_scope_id = 0;
            moved = true;
        }
    }
    int result = o_bind(s, reinterpret_cast<const sockaddr*>(&copy), len);
    const int bind_err = result == 0 ? 0 : WSAGetLastError();
    if (result == 0) NoteBound(s);
    if (moved) {
        InterlockedIncrement(&g_tally.binds_moved);
        char text[96];
        DescribeSockaddr(reinterpret_cast<const sockaddr*>(&copy), len, text, sizeof text);
        uint32_t n = g_limiter.Hit(HashText("bind-moved"));
        if (n) log::Write("policy: a bind to a non-loopback address was moved to the selected local address %s (x%u)", text, n);
    }
    if (kept_wildcard) LogWildcardBind(s, result);
    if (result != 0) WSASetLastError(bind_err);
    return result;
}

// A socket that listens must be bound to loopback already: bind is moved to loopback, and one that was never bound
// would listen on every interface. A socket whose address cannot be read is refused too.
int WSAAPI Hook_listen(SOCKET s, int backlog) {
    sockaddr_storage ss = {};
    int len = sizeof ss;
    if (g_getsockname(s, reinterpret_cast<sockaddr*>(&ss), &len) != 0) {
        int error = WSAGetLastError();
        Refused("listen", "on a socket whose address cannot be read");
        WSASetLastError(error ? error : WSAEINVAL);
        return SOCKET_ERROR;
    }
    bool local = ss.ss_family == 1;
    Endpoint ep;
    if (!local && EndpointFromSockaddr(reinterpret_cast<const sockaddr*>(&ss), len, &ep)) local = IsLoopback(ep.address);
    if (!local) {
        Refused("listen", "on a socket not bound to loopback");
        WSASetLastError(WSAEINVAL);
        return SOCKET_ERROR;
    }
    return o_listen(s, backlog);
}

SOCKET WSAAPI Hook_accept(SOCKET s, sockaddr* addr, int* addrlen) {
    SOCKET accepted = o_accept(s, addr, addrlen);
    if (accepted != INVALID_SOCKET && !LocalPeer(accepted)) {
        g_closesocket(accepted);
        Refused("accept", "a peer that is not local");
        WSASetLastError(WSAECONNRESET);
        return INVALID_SOCKET;
    }
    return accepted;
}

SOCKET WSAAPI Hook_WSAAccept(SOCKET s, sockaddr* addr, LPINT addrlen, LPCONDITIONPROC condition, DWORD_PTR data) {
    SOCKET accepted = o_WSAAccept(s, addr, addrlen, condition, data);
    if (accepted != INVALID_SOCKET && !LocalPeer(accepted)) {
        g_closesocket(accepted);
        Refused("WSAAccept", "a peer that is not local");
        WSASetLastError(WSAECONNRESET);
        return INVALID_SOCKET;
    }
    return accepted;
}

bool SameGuid(const GUID& a, const GUID& b) { return memcmp(&a, &b, sizeof(GUID)) == 0; }

void DescribeGuid(const GUID& g, char* out, size_t cap) {
    _snprintf_s(out, cap, _TRUNCATE, "%08lx-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x", g.Data1, g.Data2, g.Data3,
                g.Data4[0], g.Data4[1], g.Data4[2], g.Data4[3], g.Data4[4], g.Data4[5], g.Data4[6], g.Data4[7]);
}

// ConnectEx and WSASendMsg can start traffic and are handed out as the policy's own functions that judge the address
// first; the registered I/O table (asked for by its own control code) can send anywhere and is refused; the extensions
// that only work on connected or listening sockets pass; any other is refused.
int WSAAPI Hook_WSAIoctl(SOCKET s, DWORD code, LPVOID in, DWORD in_len, LPVOID out, DWORD out_len, LPDWORD returned,
                         LPWSAOVERLAPPED ov, LPWSAOVERLAPPED_COMPLETION_ROUTINE routine) {
    if (code == SIO_GET_MULTIPLE_EXTENSION_FUNCTION_POINTER) {
        GUID table;
        static const GUID registered_io = WSAID_MULTIPLE_RIO;
        if (in_len == sizeof(GUID) && in && SafeCopy(&table, in, sizeof table) && SameGuid(table, registered_io)) {
            Refused("WSAIoctl", "the registered I/O function table");
            WSASetLastError(WSAEOPNOTSUPP);
            return SOCKET_ERROR;
        }
        return o_WSAIoctl(s, code, in, in_len, out, out_len, returned, ov, routine);
    }
    if (code != SIO_GET_EXTENSION_FUNCTION_POINTER) {
        return o_WSAIoctl(s, code, in, in_len, out, out_len, returned, ov, routine);
    }
    GUID guid;
    if (in_len != sizeof(GUID) || !in || !SafeCopy(&guid, in, sizeof guid)) {
        return o_WSAIoctl(s, code, in, in_len, out, out_len, returned, ov, routine);
    }
    static const GUID connectex = WSAID_CONNECTEX;
    static const GUID sendmsg = WSAID_WSASENDMSG;
    static const GUID passing[] = {WSAID_ACCEPTEX,   WSAID_GETACCEPTEXSOCKADDRS, WSAID_TRANSMITFILE,
                                   WSAID_TRANSMITPACKETS, WSAID_DISCONNECTEX,    WSAID_WSARECVMSG};
    bool wrap_connectex = SameGuid(guid, connectex);
    bool wrap_sendmsg = SameGuid(guid, sendmsg);
    if (wrap_connectex || wrap_sendmsg) {
        int result = o_WSAIoctl(s, code, in, in_len, out, out_len, returned, ov, routine);
        void* real = nullptr;
        if (result == 0 && out && out_len >= sizeof(void*) && SafeCopy(&real, out, sizeof real) && real) {
            void* mine = nullptr;
            if (wrap_connectex) {
                if (!KeepExtension(&g_real_connectex, real)) {
                    Refused("WSAIoctl", "a second ConnectEx");
                    WSASetLastError(WSAEOPNOTSUPP);
                    return SOCKET_ERROR;
                }
                mine = reinterpret_cast<void*>(&Extension_ConnectEx);
            } else {
                if (!KeepExtension(&g_real_sendmsg, real)) {
                    Refused("WSAIoctl", "a second WSASendMsg");
                    WSASetLastError(WSAEOPNOTSUPP);
                    return SOCKET_ERROR;
                }
                mine = reinterpret_cast<void*>(&Extension_WSASendMsg);
            }
            if (!SafeCopy(out, &mine, sizeof mine)) {
                WSASetLastError(WSAEFAULT);
                return SOCKET_ERROR;
            }
        }
        return result;
    }
    for (const GUID& ok : passing) {
        if (SameGuid(guid, ok)) return o_WSAIoctl(s, code, in, in_len, out, out_len, returned, ov, routine);
    }
    char text[48];
    DescribeGuid(guid, text, sizeof text);
    char detail[96];
    _snprintf_s(detail, sizeof detail, _TRUNCATE, "extension function %s", text);
    Refused("WSAIoctl", detail);
    WSASetLastError(WSAEOPNOTSUPP);
    return SOCKET_ERROR;
}

#define SOCKET_HOOK(name) \
    { L"ws2_32.dll", #name, reinterpret_cast<void*>(&Hook_##name), reinterpret_cast<void**>(&o_##name), false }
#define SOCKET_REFUSAL(name) { L"ws2_32.dll", #name, reinterpret_cast<void*>(&Hook_##name), nullptr, false }
#define OPTIONAL_SOCKET_REFUSAL(name) { L"ws2_32.dll", #name, reinterpret_cast<void*>(&Hook_##name), nullptr, true }

}  // namespace

const HookSpec kSocketHooks[] = {
    SOCKET_HOOK(connect),
    SOCKET_HOOK(WSAConnect),
    SOCKET_REFUSAL(WSAConnectByNameA),
    SOCKET_REFUSAL(WSAConnectByNameW),
    OPTIONAL_SOCKET_REFUSAL(WSAConnectByList),  // Wine lacks it
    SOCKET_HOOK(sendto),
    SOCKET_HOOK(WSASendTo),
    SOCKET_HOOK(WSASendMsg),
    SOCKET_HOOK(send),
    SOCKET_HOOK(WSASend),
    SOCKET_HOOK(bind),
    SOCKET_HOOK(listen),
    SOCKET_HOOK(accept),
    SOCKET_HOOK(WSAAccept),
    SOCKET_HOOK(WSAIoctl),
};
const size_t kSocketHookCount = sizeof kSocketHooks / sizeof kSocketHooks[0];

}  // namespace internal
}  // namespace policy
}  // namespace ow
