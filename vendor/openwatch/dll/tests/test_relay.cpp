// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Tests for the relay's runtime build verification, stream-state thunk, safe memory reads, and OWSB request parsing.
#include <windows.h>

#include <cstdio>
#include <cstring>
#include <string>

#include "../net_rules.h"
#include "../relay.h"
#include "../request.h"
#include "../util.h"
#include "harness.h"

using namespace ow::relay;

namespace {

// A synthetic build descriptor, small enough to construct an image in memory.
Build TestBuild() {
    Build b = {};
    b.time_date_stamp = 0x12345678;
    b.size_of_image = 0x10000;
    b.check_sum = 0xABCDEF;
    b.stream_table = 0x1000;
    for (size_t i = 0; i < kStreamSlots; i++) b.stream_slots[i] = 0x4000 + 0x10 * static_cast<uint32_t>(i);
    b.ssl_table = 0x2000;
    for (size_t i = 0; i < kSslSlots; i++) b.ssl_slots[i] = 0x5000 + 0x10 * static_cast<uint32_t>(i);
    b.stream_to_ssl = 0x48;
    b.stream_host = 0x80;
    b.stream_host_len = 0x88;
    b.stream_port = 0xA8;
    b.stream_socket_set = 0x8;
    b.stream_socket_handle = 0x18;
    b.socket_state_method = 0x28;
    return b;
}

// An image in memory with the PE header and the two method tables of a synthetic build.
uint8_t* MakeImage(const Build& b) {
    uint8_t* image = static_cast<uint8_t*>(VirtualAlloc(nullptr, b.size_of_image, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE));
    CHECK(image != nullptr);
    if (!image) return nullptr;
    IMAGE_DOS_HEADER* dos = reinterpret_cast<IMAGE_DOS_HEADER*>(image);
    dos->e_magic = IMAGE_DOS_SIGNATURE;
    dos->e_lfanew = 0x80;
    IMAGE_NT_HEADERS64* nt = reinterpret_cast<IMAGE_NT_HEADERS64*>(image + 0x80);
    nt->Signature = IMAGE_NT_SIGNATURE;
    nt->FileHeader.Machine = IMAGE_FILE_MACHINE_AMD64;
    nt->FileHeader.TimeDateStamp = b.time_date_stamp;
    nt->OptionalHeader.Magic = IMAGE_NT_OPTIONAL_HDR64_MAGIC;
    nt->OptionalHeader.SizeOfImage = b.size_of_image;
    nt->OptionalHeader.CheckSum = b.check_sum;
    nt->OptionalHeader.AddressOfEntryPoint = 0x1230;
    uint64_t at = reinterpret_cast<uint64_t>(image);
    nt->OptionalHeader.ImageBase = at;
    uint64_t* streams = reinterpret_cast<uint64_t*>(image + b.stream_table);
    for (size_t i = 0; i < kStreamSlots; i++) streams[i] = at + b.stream_slots[i];
    uint64_t* ssls = reinterpret_cast<uint64_t*>(image + b.ssl_table);
    for (size_t i = 0; i < kSslSlots; i++) ssls[i] = at + b.ssl_slots[i];
    return image;
}

std::string HexList(const uint32_t* vals, size_t count, char sep) {
    std::string out;
    for (size_t i = 0; i < count; i++) {
        if (i > 0) out.push_back(sep);
        char buf[16];
        _snprintf_s(buf, sizeof buf, _TRUNCATE, "%x", vals[i]);
        out += buf;
    }
    return out;
}

}  // namespace

// CheckBuild accepts an image whose volatile header fields (machine, entry point, data directories) were altered
// in memory, while validating timestamp, image size, checksum, and both vtables.
TEST(CheckBuildAcceptsRewrittenHeaderAndRejectsMismatches) {
    Build b = TestBuild();
    uint8_t* image = MakeImage(b);
    if (!image) return;
    IMAGE_NT_HEADERS64* nt = reinterpret_cast<IMAGE_NT_HEADERS64*>(image + 0x80);
    nt->FileHeader.Machine = 0x200;
    nt->OptionalHeader.AddressOfEntryPoint = 0x7957F63C;
    for (size_t i = 0; i < 16; i++) {
        nt->OptionalHeader.DataDirectory[i].VirtualAddress = 0x7957F5E8 + static_cast<DWORD>(i);
        nt->OptionalHeader.DataDirectory[i].Size = 0;
    }
    char why[200] = {};
    uint64_t base = reinterpret_cast<uint64_t>(image);
    CHECK(CheckBuild(b, base, why, sizeof why));
    if (why[0]) std::printf("  refused: %s\n", why);

    // Every critical field mismatch must fail CheckBuild.
    Build bad = b;
    bad.time_date_stamp ^= 1;
    CHECK(!CheckBuild(bad, base, why, sizeof why));

    bad = b;
    bad.size_of_image += 0x1000;
    CHECK(!CheckBuild(bad, base, why, sizeof why));

    bad = b;
    bad.check_sum ^= 1;
    CHECK(!CheckBuild(bad, base, why, sizeof why));

    bad = b;
    bad.stream_slots[kStreamSlots - 1] += 8;
    CHECK(!CheckBuild(bad, base, why, sizeof why));

    bad = b;
    bad.ssl_slots[kSslSlots - 1] += 8;
    CHECK(!CheckBuild(bad, base, why, sizeof why));

    VirtualFree(image, 0, MEM_RELEASE);
}

// ParseRequest parses runtime relay build fields and settings-redirect, and rejects partial/malformed or unknown requests.
TEST(ParseRequestParsesRuntimeRelayBuildAndSettingsRedirect) {
    Build want = TestBuild();
    std::string text;
    text += "log C:\\temp\\game.log\n";
    text += "instance 2\n";
    text += "relay-port 21119\n";
    text += "bnet-port 1119\n";
    text += "relay-wait-ms 5\n";
    text += "relay-pe 12345678 10000 abcdef\n";
    text += "relay-vtable 1000 2000\n";
    text += "relay-stream-slots " + HexList(want.stream_slots, kStreamSlots, ',') + "\n";
    text += "relay-ssl-slots " + HexList(want.ssl_slots, kSslSlots, ',') + "\n";
    text += "relay-offsets 48,80,a8,88,8,18,28\n";
    text += "settings-redirect on\n";

    ow::Request req;
    ow::NetRules rules;
    char why[200] = {};
    CHECK(ow::ParseRequest(text.data(), text.size(), &req, &rules, why, sizeof why));
    if (why[0]) std::printf("  parse error: %s\n", why);
    CHECK_EQ(2u, req.instance);
    CHECK_EQ(21119u, req.relay_port);
    CHECK_EQ(1119u, req.bnet_port);
    CHECK_EQ(5u, req.relay_wait_ms);
    CHECK(req.settings_redirect);
    CHECK(req.has_relay_build);
    CHECK_EQ(want.time_date_stamp, req.relay_build.time_date_stamp);
    CHECK_EQ(want.size_of_image, req.relay_build.size_of_image);
    CHECK_EQ(want.check_sum, req.relay_build.check_sum);
    CHECK_EQ(want.stream_table, req.relay_build.stream_table);
    CHECK_EQ(want.ssl_table, req.relay_build.ssl_table);
    for (size_t i = 0; i < kStreamSlots; i++) CHECK_EQ(want.stream_slots[i], req.relay_build.stream_slots[i]);
    for (size_t i = 0; i < kSslSlots; i++) CHECK_EQ(want.ssl_slots[i], req.relay_build.ssl_slots[i]);
    CHECK_EQ(want.stream_to_ssl, req.relay_build.stream_to_ssl);
    CHECK_EQ(want.stream_host, req.relay_build.stream_host);
    CHECK_EQ(want.stream_port, req.relay_build.stream_port);
    CHECK_EQ(want.stream_host_len, req.relay_build.stream_host_len);
    CHECK_EQ(want.stream_socket_set, req.relay_build.stream_socket_set);
    CHECK_EQ(want.stream_socket_handle, req.relay_build.stream_socket_handle);
    CHECK_EQ(want.socket_state_method, req.relay_build.socket_state_method);

    // The parsed build passes CheckBuild against a matching synthetic image.
    uint8_t* image = MakeImage(want);
    if (image) {
        CHECK(CheckBuild(req.relay_build, reinterpret_cast<uint64_t>(image), why, sizeof why));
        VirtualFree(image, 0, MEM_RELEASE);
    }

    // settings-redirect off is accepted and sets settings_redirect = false; omitting relay-* leaves has_relay_build = false.
    {
        std::string off_text = "log C:\\temp\\game.log\nsettings-redirect off\n";
        ow::Request r2;
        ow::NetRules rules2;
        CHECK(ow::ParseRequest(off_text.data(), off_text.size(), &r2, &rules2, why, sizeof why));
        CHECK(!r2.settings_redirect);
        CHECK(!r2.has_relay_build);
    }

    // Incomplete relay build spec is refused.
    {
        std::string partial = "log C:\\temp\\game.log\nrelay-pe 12345678 10000 abcdef\n";
        ow::Request r3;
        ow::NetRules rules3;
        CHECK(!ow::ParseRequest(partial.data(), partial.size(), &r3, &rules3, why, sizeof why));
    }

    // Unknown setting is refused.
    {
        std::string unknown = "log C:\\temp\\game.log\nunknown-option value\n";
        ow::Request r4;
        ow::NetRules rules4;
        CHECK(!ow::ParseRequest(unknown.data(), unknown.size(), &r4, &rules4, why, sizeof why));
    }

    // Invalid settings-redirect value is refused.
    {
        std::string bad_sr = "log C:\\temp\\game.log\nsettings-redirect maybe\n";
        ow::Request r5;
        ow::NetRules rules5;
        CHECK(!ow::ParseRequest(bad_sr.data(), bad_sr.size(), &r5, &rules5, why, sizeof why));
    }

    // Wrong slot count is refused.
    {
        std::string bad_slots = "log C:\\temp\\game.log\nrelay-stream-slots 1,2,3\n";
        ow::Request r6;
        ow::NetRules rules6;
        CHECK(!ow::ParseRequest(bad_slots.data(), bad_slots.size(), &r6, &rules6, why, sizeof why));
    }
}

// A read of memory that went away (a heap region freed while the scan reads it) fails and does not fault, nor
// does one that runs from a readable page into a freed one.
TEST(SafeReadsOfFreedMemoryFailWithoutFaulting) {
    SYSTEM_INFO si;
    GetSystemInfo(&si);
    const size_t page = si.dwPageSize;
    uint8_t* region = static_cast<uint8_t*>(VirtualAlloc(nullptr, 2 * page, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE));
    CHECK(region != nullptr);
    memset(region, 0xAB, 2 * page);
    uint8_t buf[64] = {};
    CHECK(ow::SafeCopy(buf, region + page - 32, sizeof buf));
    CHECK_EQ(0xAB, static_cast<int>(buf[63]));
    CHECK(VirtualFree(region + page, page, MEM_DECOMMIT));
    CHECK(!ow::SafeCopy(buf, region + page - 32, sizeof buf));
    uint64_t word = 0;
    uint32_t half = 0;
    CHECK(!ow::SafeReadU64(region + page, &word));
    CHECK(!ow::SafeReadU32(region + page, &half));
    CHECK(ow::SafeReadU64(region, &word));
    CHECK_EQ(0xABABABABABABABABull, word);
    CHECK(VirtualFree(region, 0, MEM_RELEASE));
    CHECK(!ow::SafeCopy(buf, region, sizeof buf));
}

namespace {

int g_socket_state = 0;
uint64_t g_socket_asked = 0;

// The socket set's state method: returns the state set by the test for the handle queried.
int FakeSocketState(void*, uint64_t handle) {
    g_socket_asked = handle;
    return g_socket_state;
}

// What the client calls through a byte stream's method table: slot 1, its state.
int StreamState(uint64_t* stream) {
    using State = int (*)(void*);
    return reinterpret_cast<State>(reinterpret_cast<uint64_t*>(stream[0])[1])(stream);
}

}  // namespace

// A stream swapped before its socket connects must report the socket set's state until connected (1),
// rather than falsely reporting connected early.
TEST(AStreamSwappedBeforeItsDialConnectsReportsItsSocketsState) {
    Build b = TestBuild();
    uint8_t* image = MakeImage(b);
    if (!image) return;
    uint64_t base = reinterpret_cast<uint64_t>(image);
    uint8_t* heap = static_cast<uint8_t*>(VirtualAlloc(nullptr, 0x10000, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE));
    CHECK(heap != nullptr);
    if (!heap) return;
    uint64_t* stream = reinterpret_cast<uint64_t*>(heap + 0x100);
    uint64_t* ssl = reinterpret_cast<uint64_t*>(heap + 0x400);
    uint64_t* set = reinterpret_cast<uint64_t*>(heap + 0x600);
    uint64_t* set_table = reinterpret_cast<uint64_t*>(heap + 0x800);
    set_table[5] = reinterpret_cast<uint64_t>(&FakeSocketState);
    set[0] = reinterpret_cast<uint64_t>(set_table);
    ssl[0] = base + b.ssl_table;
    stream[1] = reinterpret_cast<uint64_t>(set);
    stream[3] = 0x1234;  // the socket's handle
    stream[9] = reinterpret_cast<uint64_t>(ssl);
    memcpy(heap + 0x100 + 0x80, "127.0.0.1", 9);
    stream[0x88 / 8] = 9;
    stream[0xA8 / 8] = 1119;
    stream[0] = base + b.stream_table;  // last: the scan looks for this word
    CHECK(Arm(b, base, 1, 0));
    g_socket_state = 0;  // the dial is under way when the scan swaps the stream
    CHECK(ScanOnce() >= 1);
    CHECK(stream[0] != base + b.stream_table);
    CHECK(ssl[0] != base + b.ssl_table);
    CHECK_EQ(0, StreamState(stream));
    CHECK_EQ(0x1234, g_socket_asked);
    g_socket_state = 1;  // the socket has connected
    CHECK_EQ(1, StreamState(stream));
    g_socket_state = 3;  // other socket states pass through unchanged
    CHECK_EQ(3, StreamState(stream));
    Stop();
    VirtualFree(heap, 0, MEM_RELEASE);
    VirtualFree(image, 0, MEM_RELEASE);
}

// Catches: with Bottom-up ASLR off the client's heap sits below 1 TB, and a scan that starts at 1 TB skips it, so no
// stream is swapped and the launcher never connects.
// Oracle: a byte stream object in committed private memory below 1 TB (placed there with VirtualAlloc at a fixed
// address) is found and swapped.
TEST(TheScanFindsAStreamBelowOneTerabyte) {
    Build b = TestBuild();
    uint8_t* image = MakeImage(b);
    if (!image) return;
    uint64_t base = reinterpret_cast<uint64_t>(image);
    const uint64_t spots[] = {0x20000000ull, 0x40000000ull, 0x80000000ull, 0x100000000ull, 0x200000000ull,
                              0x400000000ull, 0x1000000000ull, 0x2000000000ull, 0x4000000000ull, 0x8000000000ull};
    uint8_t* heap = nullptr;
    for (uint64_t at : spots) {
        heap = static_cast<uint8_t*>(
            VirtualAlloc(reinterpret_cast<void*>(at), 0x10000, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE));
        if (heap) break;
    }
    CHECK(heap != nullptr);
    if (!heap) {
        VirtualFree(image, 0, MEM_RELEASE);
        return;
    }
    CHECK(reinterpret_cast<uint64_t>(heap) < 0x10000000000ull);
    uint64_t* stream = reinterpret_cast<uint64_t*>(heap + 0x100);
    uint64_t* ssl = reinterpret_cast<uint64_t*>(heap + 0x400);
    ssl[0] = base + b.ssl_table;
    stream[9] = reinterpret_cast<uint64_t>(ssl);  // stream_to_ssl is 0x48
    memcpy(heap + 0x100 + 0x80, "127.0.0.1", 9);
    stream[0x88 / 8] = 9;
    stream[0xA8 / 8] = 1119;
    stream[0] = base + b.stream_table;  // last: the scan looks for this word
    CHECK(Arm(b, base, 1, 0));
    CHECK(ScanOnce() >= 1);
    CHECK(stream[0] != base + b.stream_table);
    CHECK(ssl[0] != base + b.ssl_table);
    Stop();
    VirtualFree(heap, 0, MEM_RELEASE);
    VirtualFree(image, 0, MEM_RELEASE);
}
