// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "relay.h"

#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>

#include <cstdarg>
#include <cstdio>
#include <cstring>

#include "log.h"
#include "util.h"

namespace ow {
namespace relay {

namespace {

constexpr uint64_t kHeapHigh = 0x00007FF000000000ull;
constexpr uint64_t kMaxRegion = 0x8000000;  // a region of more than 128 MB is not scanned
constexpr size_t kChunk = 256 * 1024;
constexpr uint64_t kObjectSpan = 0xC0;  // the bytes of a byte stream object the relay may look at
constexpr uint64_t kMaxIo = 1u << 20;  // the most one send or receive of a pipe moves
constexpr size_t kNone = static_cast<size_t>(-1);

struct Pipe {
    SOCKET sock;
    volatile LONG refs;  // 1 for table ownership + 1 per active ThunkSend/ThunkRecv caller
    volatile LONG retired;
};

struct Entry {
    uint64_t self;  // the TLS stream object
    Pipe* pipe;
    bool eof;
    uint32_t used;  // the order of use, for making room
    uint64_t bytes_out;
    uint64_t bytes_in;
};

struct Tally {
    volatile LONG swaps, connects, connect_errors, sends, recvs, pipe_errors, eofs, evictions, scans, dials;
    volatile LONG scan_ms_last, scan_ms_max;
    volatile LONG64 bytes_out, bytes_in;
};

struct State {
    bool armed;
    volatile LONG armed_flag;
    Build build;
    uint64_t base, stream_table, ssl_table;
    uint16_t port;
    uint32_t wait_ms;
    uint64_t* stream_copy;
    uint64_t* ssl_copy;
    uint8_t* chunk;
    uint64_t scan_low, scan_high;
    Entry entries[kMaxStreams];
    size_t count;
    uint32_t clock;
    bool lock_ready;
    volatile LONG lock_ready_flag;
    CRITICAL_SECTION lock;
    volatile LONG wsa_state;  // 0 uninitialized, 1 initializing, 2 ready
    volatile LONG active_thunks;
    volatile LONG stop;
    HANDLE thread;
    HANDLE wake;  // set by NoteConnect, auto-reset
    Pacing pacing;
};

State g;
Tally t;
RateLogger g_limiter;

// What NoteConnect reads: set last by Start and cleared first by Stop, apart from g, which Arm clears as a whole.
volatile LONG g_notify_port = 0;
HANDLE volatile g_notify_event = nullptr;
volatile LONG g_dials_noted = 0;  // dials of the sign-in port NoteConnect was told of

class Lock {
public:
    Lock() { EnterCriticalSection(&g.lock); }
    ~Lock() { LeaveCriticalSection(&g.lock); }
    Lock(const Lock&) = delete;
    Lock& operator=(const Lock&) = delete;
};

// A line that could repeat every call: the first time and then at each power of two.
void Limited(const char* key, const char* format, ...) {
    uint32_t n = g_limiter.Hit(HashText(key));
    if (!n) return;
    char text[400];
    va_list args;
    va_start(args, format);
    _vsnprintf_s(text, sizeof text, _TRUNCATE, format, args);
    va_end(args);
    log::Write("%s (x%u)", text, n);
}

// The heap is below kHeapHigh on every system. With Bottom-up ASLR off, and under Wine, it can sit below 1 TB, so the
// scan starts at the system's lowest application address instead of a fixed bound.
bool InHeap(uint64_t p) { return p >= g.scan_low && p < kHeapHigh && (p & 7) == 0; }
bool Rd64(uint64_t address, uint64_t* out) { return SafeReadU64(reinterpret_cast<const void*>(address), out); }
bool Rd32(uint64_t address, uint32_t* out) { return SafeReadU32(reinterpret_cast<const void*>(address), out); }

size_t Find(uint64_t self) {
    for (size_t i = 0; i < g.count; i++) {
        if (g.entries[i].self == self) return i;
    }
    return kNone;
}

Pipe* NewPipe(SOCKET s) {
    Pipe* p = static_cast<Pipe*>(HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(Pipe)));
    if (!p) {
        closesocket(s);
        return nullptr;
    }
    p->sock = s;
    p->refs = 1;
    p->retired = 0;
    return p;
}

void DropPipe(Pipe* p) {
    if (!p) return;
    if (InterlockedDecrement(&p->refs) == 0) {
        if (p->sock != INVALID_SOCKET) closesocket(p->sock);
        HeapFree(GetProcessHeap(), 0, p);
    }
}

Pipe* DetachPipe(Entry* e) {
    Pipe* p = e->pipe;
    e->pipe = nullptr;
    return p;
}

void RetirePipe(Pipe* p) {
    if (!p) return;
    InterlockedExchange(&p->retired, 1);
    if (p->sock != INVALID_SOCKET) shutdown(p->sock, SD_BOTH);
    DropPipe(p);
}

bool PipeRetired(Pipe* p) { return !p || InterlockedCompareExchange(&p->retired, 0, 0) != 0; }

// A table is full: the stream whose pipe the server closed, else the one used longest ago.
size_t Victim() {
    size_t best = 0;
    for (size_t i = 0; i < g.count; i++) {
        const Entry& e = g.entries[i];
        const Entry& b = g.entries[best];
        if ((e.eof && !b.eof) || (e.eof == b.eof && e.used < b.used)) best = i;
    }
    return best;
}

// A stream object has been swapped. One at the address of an earlier stream is a new object, and the earlier one's pipe is
// retired outside the lock.
void Register(uint64_t self) {
    Pipe* old_pipe = nullptr;
    {
        Lock lock;
        size_t i = Find(self);
        if (i == kNone) {
            if (g.count < kMaxStreams) {
                i = g.count++;
            } else {
                i = Victim();
                InterlockedIncrement(&t.evictions);
                Limited("evict", "relay: the table of streams is full; the least recently used one was dropped");
            }
        }
        old_pipe = DetachPipe(&g.entries[i]);
        g.entries[i] = {self, nullptr, false, ++g.clock, 0, 0};
    }
    RetirePipe(old_pipe);
}

void EnsureWSA() {
    if (InterlockedCompareExchange(&g.wsa_state, 0, 0) == 2) return;
    if (InterlockedCompareExchange(&g.wsa_state, 1, 0) == 0) {
        WSADATA wsa;
        WSAStartup(MAKEWORD(2, 2), &wsa);
        InterlockedExchange(&g.wsa_state, 2);
        return;
    }
    while (InterlockedCompareExchange(&g.wsa_state, 0, 0) != 2) Sleep(1);
}

SOCKET OpenPipe(uint16_t port) {
    EnsureWSA();
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) {
        InterlockedIncrement(&t.connect_errors);
        Limited("socket", "relay: no socket for the pipe (error %d)", WSAGetLastError());
        return INVALID_SOCKET;
    }
    BOOL on = TRUE;
    setsockopt(s, IPPROTO_TCP, TCP_NODELAY, reinterpret_cast<const char*>(&on), sizeof on);
    sockaddr_in to = {};
    to.sin_family = AF_INET;
    to.sin_port = htons(port);
    to.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(s, reinterpret_cast<sockaddr*>(&to), sizeof to) != 0) {
        int error = WSAGetLastError();
        closesocket(s);
        InterlockedIncrement(&t.connect_errors);
        Limited("connect", "relay: the server did not take the pipe on loopback port %u (error %d)",
                static_cast<unsigned>(port), error);
        return INVALID_SOCKET;
    }
    InterlockedIncrement(&t.connects);
    log::Write("relay: a stream is piped to the server on loopback port %u", static_cast<unsigned>(port));
    return s;
}

// The pipe of a stream, opened outside the lock on its first use and reference-counted so a concurrent eviction or Stop
// never closes the socket while ThunkSend or ThunkRecv is using it. Callers must balance every non-null return with DropPipe.
Pipe* AcquirePipe(uint64_t self) {
    uint16_t port = 0;
    {
        if (InterlockedCompareExchange(&g.armed_flag, 0, 0) == 0) return nullptr;
        Lock lock;
        size_t i = Find(self);
        if (i == kNone) return nullptr;
        Entry& e = g.entries[i];
        e.used = ++g.clock;
        if (e.eof) return nullptr;
        if (e.pipe) {
            InterlockedIncrement(&e.pipe->refs);
            return e.pipe;
        }
        port = g.port;
    }
    SOCKET s = OpenPipe(port);
    if (s == INVALID_SOCKET) return nullptr;
    Pipe* fresh = NewPipe(s);
    if (!fresh) return nullptr;
    Pipe* use = nullptr;
    {
        if (InterlockedCompareExchange(&g.armed_flag, 0, 0) != 0) {
            Lock lock;
            size_t i = Find(self);
            if (i != kNone && !g.entries[i].eof) {
                Entry& e = g.entries[i];
                e.used = ++g.clock;
                if (!e.pipe) {
                    e.pipe = fresh;
                    fresh = nullptr;
                    use = e.pipe;
                    InterlockedIncrement(&use->refs);
                } else {
                    use = e.pipe;
                    InterlockedIncrement(&use->refs);
                }
            }
        }
    }
    if (fresh) RetirePipe(fresh);
    return use;
}

void Account(uint64_t self, Pipe* p, uint64_t out, uint64_t in) {
    if (InterlockedCompareExchange(&g.armed_flag, 0, 0) == 0 || PipeRetired(p)) return;
    Lock lock;
    size_t i = Find(self);
    if (i == kNone || g.entries[i].pipe != p) return;
    g.entries[i].bytes_out += out;
    g.entries[i].bytes_in += in;
}

void ServerClosed(uint64_t self, Pipe* p) {
    if (InterlockedCompareExchange(&g.armed_flag, 0, 0) == 0 || PipeRetired(p)) return;
    Lock lock;
    size_t i = Find(self);
    if (i == kNone || g.entries[i].pipe != p || g.entries[i].eof) return;
    g.entries[i].eof = true;  // the socket stays open until the slot is reused, so that no thread meets a closed handle
    InterlockedIncrement(&t.eofs);
    log::Write("relay: the server closed a stream (%llu bytes sent to it, %llu received from it)",
               static_cast<unsigned long long>(g.entries[i].bytes_out), static_cast<unsigned long long>(g.entries[i].bytes_in));
}

void PipeError(const char* what, int error) {
    InterlockedIncrement(&t.pipe_errors);
    Limited(what, "relay: %s on a pipe failed (error %d)", what, error);
}

void WriteOut(uint64_t* out, uint64_t value) {
    if (out) SafeWriteU64(out, value);
}

// The byte stream's state: reports connected once its underlying socket is connected (1), delegating to the socket
// set's state method so a stream swapped while a dial is still connecting does not prematurely trigger sends before
// the socket is ready. Returns 0 (not connected) if the socket fields cannot be read.
int ThunkState(void* self) {
    uint64_t bs = reinterpret_cast<uint64_t>(self);
    uint64_t set = 0, table = 0, handle = 0, method = 0;
    if (!Rd64(bs + g.build.stream_socket_set, &set) || !Rd64(set, &table) || !Rd64(bs + g.build.stream_socket_handle, &handle) ||
        !Rd64(table + g.build.socket_state_method, &method) || !method) {
        return 0;
    }
    using SocketState = int (*)(void* set, uint64_t handle);
    return reinterpret_cast<SocketState>(method)(reinterpret_cast<void*>(set), handle);
}

// The TLS stream's send: forwards plaintext bytes directly to the local server pipe; errors are counted and logged.
int ThunkSend(void* self, void* buf, uint64_t len, uint64_t* out) {
    InterlockedIncrement(&g.active_thunks);
    InterlockedIncrement(&t.sends);
    uint64_t id = reinterpret_cast<uint64_t>(self);
    Pipe* p = AcquirePipe(id);
    if (p && !PipeRetired(p) && p->sock != INVALID_SOCKET && buf) {
        uint64_t done = 0;
        bool failed = false;
        while (done < len && !failed && !PipeRetired(p)) {
            uint64_t n = len - done < kMaxIo ? len - done : kMaxIo;
            int r = send(p->sock, static_cast<const char*>(buf) + done, static_cast<int>(n), 0);
            if (r > 0) {
                done += static_cast<uint64_t>(r);
            } else {
                if (!PipeRetired(p)) PipeError("send", WSAGetLastError());
                failed = true;
            }
        }
        InterlockedAdd64(&t.bytes_out, static_cast<LONG64>(done));
        Account(id, p, done, 0);
    }
    DropPipe(p);
    InterlockedDecrement(&g.active_thunks);
    WriteOut(out, len);
    return 0;
}

// The TLS stream's receive: what the server has sent, waiting up to the configured time for it; none is not an error.
int ThunkRecv(void* self, void* dst, uint64_t max, uint64_t* out) {
    InterlockedIncrement(&g.active_thunks);
    InterlockedIncrement(&t.recvs);
    uint64_t id = reinterpret_cast<uint64_t>(self);
    uint64_t got = 0;
    Pipe* p = AcquirePipe(id);
    if (p && !PipeRetired(p) && p->sock != INVALID_SOCKET && dst && max != 0) {
        fd_set readable;
        FD_ZERO(&readable);
        FD_SET(p->sock, &readable);
        timeval wait = {static_cast<long>(g.wait_ms / 1000), static_cast<long>((g.wait_ms % 1000) * 1000)};
        if (select(0, &readable, nullptr, nullptr, &wait) > 0 && !PipeRetired(p)) {
            int r = recv(p->sock, static_cast<char*>(dst), static_cast<int>(max < kMaxIo ? max : kMaxIo), 0);
            if (r > 0) {
                got = static_cast<uint64_t>(r);
                InterlockedAdd64(&t.bytes_in, r);
                Account(id, p, 0, got);
            } else if (r == 0) {
                if (!PipeRetired(p)) ServerClosed(id, p);
            } else {
                int error = WSAGetLastError();
                if (error != WSAEWOULDBLOCK && !PipeRetired(p)) PipeError("receive", error);
            }
        }
    }
    DropPipe(p);
    InterlockedDecrement(&g.active_thunks);
    WriteOut(out, got);
    return 0;
}

// How many slots a copy of a method table holds: the recorded ones and those after them.
constexpr size_t kCopySlots = 64;

// A copy of a method table: the recorded slots, and the slots after them as far as they can be read, so that a method the
// relay does not replace stays the client's own whatever its slot; what cannot be read stays zero.
bool CopyTable(uint64_t* to, uint64_t from, size_t recorded) {
    if (!SafeCopy(to, reinterpret_cast<const void*>(from), recorded * 8)) return false;
    for (size_t i = recorded; i < kCopySlots; i++) {
        if (!SafeReadU64(reinterpret_cast<const void*>(from + i * 8), &to[i])) break;
    }
    return true;
}

// The two method tables the swapped objects point to: copies of the originals with the client's connected check, send and
// receive replaced. Made once, read-only after.
bool MakeTables() {
    if (g.stream_copy && g.ssl_copy) return true;
    uint64_t* tables = static_cast<uint64_t*>(VirtualAlloc(nullptr, 4096, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE));
    if (!tables) return false;
    uint64_t* stream = tables;
    uint64_t* ssl = tables + kCopySlots;
    if (!CopyTable(stream, g.stream_table, kStreamSlots) || !CopyTable(ssl, g.ssl_table, kSslSlots)) {
        VirtualFree(tables, 0, MEM_RELEASE);
        return false;
    }
    stream[1] = reinterpret_cast<uint64_t>(&ThunkState);
    ssl[2] = reinterpret_cast<uint64_t>(&ThunkRecv);
    ssl[3] = reinterpret_cast<uint64_t>(&ThunkSend);
    DWORD old = 0;
    VirtualProtect(tables, 4096, PAGE_READONLY, &old);
    g.stream_copy = stream;
    g.ssl_copy = ssl;
    return true;
}

// What a byte stream was asked to connect to: a name and a port, for the log (the name only, no payload).
void DescribeTarget(uint64_t bs, char* host, size_t cap, unsigned* port) {
    host[0] = 0;
    *port = 0;
    if (g.build.stream_port) {
        uint32_t port32 = 0;
        if (Rd32(bs + g.build.stream_port, &port32)) *port = port32 & 0xFFFF;
    }
    if (!g.build.stream_host || !g.build.stream_host_len) return;
    uint64_t pointer = 0, length = 0;
    if (!Rd64(bs + g.build.stream_host, &pointer) || !Rd64(bs + g.build.stream_host_len, &length)) return;
    uint64_t from = InHeap(pointer) ? pointer : bs + g.build.stream_host;  // short names are kept inside the object
    size_t n = length < cap - 1 ? static_cast<size_t>(length) : cap - 1;
    if (!SafeCopy(host, reinterpret_cast<const void*>(from), n)) {
        host[0] = 0;
        return;
    }
    for (size_t i = 0; i < n; i++) {
        unsigned char c = static_cast<unsigned char>(host[i]);
        host[i] = (c >= 32 && c < 127) ? static_cast<char>(c) : '.';
    }
    host[n] = 0;
}

// A byte stream object whose method table is the client's own: swap it and its TLS stream, when that stream is of the one
// class the relay knows.
bool TrySwap(uint64_t bs) {
    uint64_t ssl = 0, ssl_vt = 0;
    if (!Rd64(bs + g.build.stream_to_ssl, &ssl) || !InHeap(ssl) || !Rd64(ssl, &ssl_vt) || ssl_vt != g.ssl_table) return false;
    if (!MakeTables()) {
        Limited("tables", "relay: the method tables could not be made");
        return false;
    }
    char host[80];
    unsigned port = 0;
    DescribeTarget(bs, host, sizeof host, &port);
    Register(ssl);
    // The TLS stream first: a send in between still finds a registered stream.
    bool ok = SafeWriteU64(reinterpret_cast<void*>(ssl), reinterpret_cast<uint64_t>(g.ssl_copy)) &&
              SafeWriteU64(reinterpret_cast<void*>(bs), reinterpret_cast<uint64_t>(g.stream_copy));
    if (!ok) {
        Limited("swapwrite", "relay: a stream could not be swapped (its memory went away)");
        return false;
    }
    LONG n = InterlockedIncrement(&t.swaps);
    log::Write("relay: stream %ld swapped (asked to connect to '%s' port %u)", n, host, port);
    return true;
}

uint32_t ScanRegion(uint64_t rb, uint64_t rs) {
    uint32_t swapped = 0;
    uint64_t end = rb + rs;
    for (uint64_t at = rb; at < end; at += kChunk) {
        size_t n = end - at < kChunk ? static_cast<size_t>(end - at) : kChunk;
        if (!SafeCopy(g.chunk, reinterpret_cast<const void*>(at), n)) continue;
        const uint64_t* words = reinterpret_cast<const uint64_t*>(g.chunk);
        for (size_t i = 0; i < n / 8; i++) {
            if (words[i] != g.stream_table) continue;
            uint64_t p = at + 8 * i;
            if (p + kObjectSpan > end) continue;
            if (TrySwap(p)) swapped++;
        }
    }
    return swapped;
}

uint32_t MillisSince(const LARGE_INTEGER& start) {
    LARGE_INTEGER now, frequency;
    QueryPerformanceCounter(&now);
    QueryPerformanceFrequency(&frequency);
    return static_cast<uint32_t>((now.QuadPart - start.QuadPart) * 1000 / frequency.QuadPart);
}

uint32_t Clamp(uint64_t value, uint32_t low, uint32_t high) {
    return static_cast<uint32_t>(value < low ? low : value > high ? high : value);
}

// The dials whose stream no scan has swapped yet.
LONG DialsWaiting() {
    LONG waiting = InterlockedCompareExchange(&g_dials_noted, 0, 0) - InterlockedCompareExchange(&t.swaps, 0, 0);
    return waiting > 0 ? waiting : 0;
}

void Say(char* why, size_t cap, const char* format, ...) {
    if (!why || cap == 0) return;
    va_list args;
    va_start(args, format);
    _vsnprintf_s(why, cap, _TRUNCATE, format, args);
    va_end(args);
}

bool ReadBytes(uint64_t address, void* out, size_t n) { return SafeCopy(out, reinterpret_cast<const void*>(address), n); }

// A table slot holds the address of its function: the base plus the offset, or, while the loader has not yet moved the
// image from its preferred base, that base plus the offset.
bool CheckTable(const char* label, uint64_t base, uint64_t preferred, uint32_t table, const uint32_t* slots, size_t count,
                char* why, size_t why_cap) {
    for (size_t i = 0; i < count; i++) {
        uint64_t value = 0;
        if (!SafeReadU64(reinterpret_cast<const void*>(base + table + 8 * i), &value)) {
            Say(why, why_cap, "%s slot %u cannot be read", label, static_cast<unsigned>(i));
            return false;
        }
        if (value != base + slots[i] && value != preferred + slots[i]) {
            Say(why, why_cap, "%s slot %u holds 0x%llX, expected 0x%llX", label, static_cast<unsigned>(i),
                static_cast<unsigned long long>(value), static_cast<unsigned long long>(base + slots[i]));
            return false;
        }
    }
    return true;
}

// Scans at the short interval after each dial, until a scan has swapped every dial's stream (and a moment longer) or
// burst_ms are over; then, while a dial still waits, after a sleep in proportion to the last scan; with none waiting it
// sleeps until the next dial. Without a dial port it never stops scanning. A dial ends the sleep at once.
DWORD WINAPI Worker(LPVOID) {
    const Pacing pacing = g.pacing;
    const bool dials_announced = InterlockedCompareExchange(&g_notify_port, 0, 0) != 0;
    ULONGLONG burst_until = 0;
    uint32_t last_ms = 0;
    while (InterlockedCompareExchange(&g.stop, 0, 0) == 0) {
        bool bursting = GetTickCount64() < burst_until;
        DWORD sleep = INFINITE;
        if (bursting) {
            sleep = pacing.interval_ms;
        } else if (!dials_announced || DialsWaiting() > 0) {
            sleep = Clamp(static_cast<uint64_t>(last_ms) * pacing.idle_factor, pacing.idle_min_ms, pacing.idle_max_ms);
        }
        if (WaitForSingleObject(g.wake, sleep) == WAIT_OBJECT_0) {
            InterlockedIncrement(&t.dials);
            burst_until = GetTickCount64() + pacing.burst_ms;
            Limited("dial", "relay: the client dialled the sign-in port; scanning every %u ms until a stream is swapped (%u ms at most)",
                    pacing.interval_ms, pacing.burst_ms);
        }
        if (InterlockedCompareExchange(&g.stop, 0, 0) != 0) break;
        uint32_t swapped = ScanOnce();
        last_ms = static_cast<uint32_t>(t.scan_ms_last);
        ULONGLONG now = GetTickCount64();
        if (swapped && DialsWaiting() == 0 && now < burst_until && now + pacing.after_swap_ms < burst_until) {
            burst_until = now + pacing.after_swap_ms;
        }
    }
    return 0;
}

}  // namespace

const Pacing kContinuous = {8, 0, 8, 0, 8, 0};
const Pacing kPaced = {8, 3000, 8, 16, 5000, 250};

bool CheckBuild(const Build& build, uint64_t base, char* why, size_t why_cap) {
    IMAGE_DOS_HEADER dos;
    if (!base || !ReadBytes(base, &dos, sizeof dos)) {
        Say(why, why_cap, "the image cannot be read");
        return false;
    }
    if (dos.e_magic != IMAGE_DOS_SIGNATURE || dos.e_lfanew < static_cast<LONG>(sizeof dos) || dos.e_lfanew > 0x1000) {
        Say(why, why_cap, "no executable header at the image base");
        return false;
    }
    IMAGE_NT_HEADERS64 nt;
    if (!ReadBytes(base + static_cast<uint64_t>(dos.e_lfanew), &nt, sizeof nt) || nt.Signature != IMAGE_NT_SIGNATURE) {
        Say(why, why_cap, "no PE header at the image base");
        return false;
    }
    if (nt.OptionalHeader.Magic != IMAGE_NT_OPTIONAL_HDR64_MAGIC) {
        Say(why, why_cap, "not a 64-bit image (optional header magic 0x%X)", static_cast<unsigned>(nt.OptionalHeader.Magic));
        return false;
    }
    if (nt.FileHeader.TimeDateStamp != build.time_date_stamp) {
        Say(why, why_cap, "time stamp 0x%08X, expected 0x%08X", nt.FileHeader.TimeDateStamp, build.time_date_stamp);
        return false;
    }
    if (nt.OptionalHeader.SizeOfImage != build.size_of_image) {
        Say(why, why_cap, "image size 0x%X, expected 0x%X", nt.OptionalHeader.SizeOfImage, build.size_of_image);
        return false;
    }
    if (nt.OptionalHeader.CheckSum != build.check_sum) {
        Say(why, why_cap, "check sum 0x%X, expected 0x%X", nt.OptionalHeader.CheckSum, build.check_sum);
        return false;
    }
    uint64_t preferred = nt.OptionalHeader.ImageBase;
    if (!CheckTable("byte stream table", base, preferred, build.stream_table, build.stream_slots, kStreamSlots, why, why_cap)) {
        return false;
    }
    return CheckTable("TLS stream table", base, preferred, build.ssl_table, build.ssl_slots, kSslSlots, why, why_cap);
}

bool Arm(const Build& build, uint64_t base, uint16_t port, uint32_t wait_ms) {
    if (g.armed) return false;
    memset(&g, 0, sizeof g);
    memset(&t, 0, sizeof t);
    InitializeCriticalSection(&g.lock);
    g.lock_ready = true;
    InterlockedExchange(&g.lock_ready_flag, 1);
    g.chunk = static_cast<uint8_t*>(VirtualAlloc(nullptr, kChunk, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE));
    if (!g.chunk) {
        InterlockedExchange(&g.lock_ready_flag, 0);
        DeleteCriticalSection(&g.lock);
        g.lock_ready = false;
        return false;
    }
    g.build = build;
    g.base = base;
    g.stream_table = base + build.stream_table;
    g.ssl_table = base + build.ssl_table;
    g.port = port;
    g.wait_ms = wait_ms;
    SYSTEM_INFO si;
    GetSystemInfo(&si);
    g.scan_low = reinterpret_cast<uint64_t>(si.lpMinimumApplicationAddress);
    g.scan_high = reinterpret_cast<uint64_t>(si.lpMaximumApplicationAddress);
    for (Entry& e : g.entries) e.pipe = nullptr;
    g.armed = true;
    InterlockedExchange(&g.armed_flag, 1);
    log::Write("relay: armed for the build with time stamp 0x%08X; streams are piped to loopback port %u, a receive waits %u ms",
               build.time_date_stamp, static_cast<unsigned>(port), wait_ms);
    return true;
}

bool Start(const Build& build, uint64_t base, uint16_t port, uint32_t wait_ms, uint16_t bnet_port, const Pacing& pacing) {
    if (pacing.interval_ms == 0 || pacing.idle_min_ms == 0 || pacing.idle_min_ms > pacing.idle_max_ms) return false;
    if (!Arm(build, base, port, wait_ms)) return false;
    g.pacing = pacing;
    InterlockedExchange(&g_dials_noted, 0);
    InterlockedExchange(&g_notify_port, bnet_port);  // the worker reads it when it starts
    g.wake = CreateEventW(nullptr, FALSE, FALSE, nullptr);
    if (g.wake) g.thread = CreateThread(nullptr, 0, Worker, nullptr, 0, nullptr);
    if (!g.thread) {
        log::Write("relay: the scan thread could not be made (error %lu)", GetLastError());
        Stop();
        return false;
    }
    SetThreadPriority(g.thread, THREAD_PRIORITY_BELOW_NORMAL);
    g_notify_event = g.wake;
    log::Write("relay: after a dial of port %u scans every %u ms until a stream is swapped (%u ms at most), else after %u times the last scan's ms (%u to %u ms)",
               static_cast<unsigned>(bnet_port), pacing.interval_ms, pacing.burst_ms, pacing.idle_factor, pacing.idle_min_ms,
               pacing.idle_max_ms);
    return true;
}

void NoteConnect(uint16_t port) {
    LONG want = g_notify_port;
    HANDLE event = g_notify_event;
    if (want != 0 && port == static_cast<uint16_t>(want) && event) {
        InterlockedIncrement(&g_dials_noted);
        SetEvent(event);
    }
}

uint32_t ScanOnce() {
    if (!g.armed) return 0;
    LARGE_INTEGER start;
    QueryPerformanceCounter(&start);
    uint32_t swapped = 0, regions = 0;
    uint64_t bytes = 0;
    uint64_t a = g.scan_low;
    MEMORY_BASIC_INFORMATION m;
    while (a < g.scan_high && VirtualQuery(reinterpret_cast<void*>(a), &m, sizeof m)) {
        uint64_t rb = reinterpret_cast<uint64_t>(m.BaseAddress);
        uint64_t rs = m.RegionSize;
        if (m.State == MEM_COMMIT && m.Type == MEM_PRIVATE && InHeap(rb) && (m.Protect & (PAGE_READWRITE | PAGE_EXECUTE_READWRITE)) &&
            !(m.Protect & PAGE_GUARD) && rs <= kMaxRegion) {
            swapped += ScanRegion(rb, rs);
            regions++;
            bytes += rs;
        }
        a = rb + rs;
    }
    uint32_t ms = MillisSince(start);
    InterlockedExchange(&t.scan_ms_last, static_cast<LONG>(ms));
    if (static_cast<LONG>(ms) > t.scan_ms_max) InterlockedExchange(&t.scan_ms_max, static_cast<LONG>(ms));
    LONG n = InterlockedIncrement(&t.scans);
    if ((n & (n - 1)) == 0) {
        log::Write("relay: scan %ld read %llu MB in %u regions in %u ms (longest %ld ms)", n,
                   static_cast<unsigned long long>(bytes >> 20), regions, ms, t.scan_ms_max);
    }
    return swapped;
}

void Stop() {
    if (!g.armed) return;
    InterlockedExchange(&g_notify_port, 0);
    g_notify_event = nullptr;
    InterlockedExchange(&g.armed_flag, 0);
    InterlockedExchange(&g.lock_ready_flag, 0);
    InterlockedExchange(&g.stop, 1);
    bool worker_gone = true;
    if (g.thread) {
        SetEvent(g.wake);
        worker_gone = (WaitForSingleObject(g.thread, 10000) == WAIT_OBJECT_0);
        CloseHandle(g.thread);
        g.thread = nullptr;
    }
    if (g.wake) {
        CloseHandle(g.wake);
        g.wake = nullptr;
    }
    Pipe* detached[kMaxStreams] = {};
    size_t n_detached = 0;
    {
        Lock lock;
        for (size_t i = 0; i < g.count; i++) detached[n_detached++] = DetachPipe(&g.entries[i]);
        g.count = 0;
    }
    for (size_t i = 0; i < n_detached; i++) RetirePipe(detached[i]);
    for (int i = 0; i < 400 && InterlockedCompareExchange(&g.active_thunks, 0, 0) > 0; i++) Sleep(5);
    bool thunks_gone = (InterlockedCompareExchange(&g.active_thunks, 0, 0) == 0);
    g.armed = false;
    g.lock_ready = false;
    if (worker_gone && thunks_gone) {
        if (g.stream_copy) VirtualFree(g.stream_copy, 0, MEM_RELEASE);  // the tables share one allocation, starting here
        if (g.chunk) VirtualFree(g.chunk, 0, MEM_RELEASE);
        DeleteCriticalSection(&g.lock);
        g.stream_copy = g.ssl_copy = nullptr;
        g.chunk = nullptr;
    }
}

Counts Snapshot() {
    Counts c = {};
    c.swaps = static_cast<uint32_t>(t.swaps);
    c.connects = static_cast<uint32_t>(t.connects);
    c.connect_errors = static_cast<uint32_t>(t.connect_errors);
    c.sends = static_cast<uint32_t>(t.sends);
    c.recvs = static_cast<uint32_t>(t.recvs);
    c.pipe_errors = static_cast<uint32_t>(t.pipe_errors);
    c.eofs = static_cast<uint32_t>(t.eofs);
    c.evictions = static_cast<uint32_t>(t.evictions);
    c.scans = static_cast<uint32_t>(t.scans);
    c.dials = static_cast<uint32_t>(t.dials);
    c.scan_ms_last = static_cast<uint32_t>(t.scan_ms_last);
    c.scan_ms_max = static_cast<uint32_t>(t.scan_ms_max);
    c.bytes_out = static_cast<uint64_t>(t.bytes_out);
    c.bytes_in = static_cast<uint64_t>(t.bytes_in);
    InterlockedIncrement(&g.active_thunks);
    if (InterlockedCompareExchange(&g.armed_flag, 0, 0) != 0 && InterlockedCompareExchange(&g.lock_ready_flag, 0, 0) != 0) {
        Lock lock;
        c.streams = static_cast<uint32_t>(g.count);
    }
    InterlockedDecrement(&g.active_thunks);
    return c;
}

}  // namespace relay
}  // namespace ow
