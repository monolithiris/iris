// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// What the launcher hands the DLL's start function, and what the start function hands back.
//
// The launcher writes one block into the game's memory and passes its address to OwStart:
//
// offset 0 u32 magic "OWSB" (bytes 4F 57 53 42)
// offset 4 u32 version, 1
// offset 8 u32 total size of the block
// offset 12 u32 length of the request text
// offset 16 the request text, UTF-8, lines ending in \n
// offset A the answer, 64 bytes, zero when written by the launcher; A is 16 + the request's length rounded up
// to a multiple of 8
//
// The request has one setting a line, the key then a space then the value:
//
// instance <1..9> which game of this PC this is (default 1)
// relay-port <1..65535> the loopback port the relay pipes to (absent: no relay)
// relay-wait-ms <0..1000> how long the relay's receive waits for data (default 0)
// bnet-port <1..65535> the port the client dials for sign-in: the relay scans the heap in bursts after a dial
// of it (absent: the relay scans without pause)
// relay-pe <timestamp_hex> <imgsize_hex> <checksum_hex>
// PE header fingerprint for the runtime relay build descriptor
// relay-vtable <stream_rva_hex> <ssl_rva_hex>
// byte stream and TLS stream vtable RVAs
// relay-stream-slots <10 comma-separated hex RVAs>
// expected function RVAs in the byte stream vtable
// relay-ssl-slots <15 comma-separated hex RVAs>
// expected function RVAs in the TLS stream vtable
// relay-offsets <7 comma-separated hex offsets: ssl_ptr,host,port,flag,sockset,sock,state_vfunc>
// stream object field and socket-state offsets
// warden-tables <system_rva> <listener_rva> <handler_rva>
// runtime Warden guard method-table RVAs (all six warden-* lines required together when used)
// warden-listener-slots <5 comma-separated hex RVAs>
// expected function RVAs in the listener method table
// warden-handler-slots <4 comma-separated hex RVAs>
// expected function RVAs in the handler method table
// warden-funcs <receive_rva> <message_id_rva> <warden_blob_rva>
// receive, message-id, and Warden-loader function RVAs
// warden-code <receive_hex> <message_id_hex> <warden_blob_hex>
// hex-encoded expected code bytes for the three verified functions
// warden-systems <systems_rva> <systems_key_rva> <systems_mask_hex64> <group_hex32> <blocked_u32>
// systems table pointer, key, obfuscation mask, guarded group id, and blocked message number
// settings-redirect on|off enable pure Win32 API settings-file redirection (default off)
// udp-bind <ipv4> the launcher's local route for remote UDP, once; destinations still need allow lines
// allow <ip> <port, start-end, or *> a destination the game may reach (0 to 64 lines)
// deny|deny-tcp|deny-udp <ip> <port or *>
// a destination explicitly blocked before allow/allow-net rules (0 to 16 lines)
// allow-net <ip>/<bits> <port or *>
// a range of destinations the game may reach (0 to 32 lines): /8 to /32 for IPv4,
// /32 to /128 for IPv6, never one that holds a loopback or the self-test's address
// name <host name> a name the game may resolve (0 to 32 lines)
// http-sessions allow WinHTTP sessions may be opened, without a proxy (absent: refused)
// wildcard-binds allow a bind to every interface stays one (absent: moved to loopback or the udp-bind route)
// log <path> where the DLL writes its log
//
// An unknown key, a repeated single setting or a malformed value ends the start with kStatusBadRequest. The log line
// comes first so that the log can say which line was wrong.
#pragma once

#include "net_rules.h"
#include "relay.h"
#include "warden.h"

namespace ow {

constexpr uint32_t kBlockMagic = 0x4253574F;  // "OWSB" as little-endian bytes
constexpr uint32_t kBlockVersion = 1;
constexpr uint32_t kBlockHeaderSize = 16;
constexpr uint32_t kMaxRequest = 16384;
constexpr uint32_t kAnswerMagic = 0x4E41574F;  // "OWAN"
constexpr uint32_t kAbiVersion = 1;

// Statuses of OwStart. 0 is success; the others cannot be mistaken for STILL_ACTIVE (259).
constexpr uint32_t kStatusOk = 0;
constexpr uint32_t kStatusBadBlock = 0x4F570001;
constexpr uint32_t kStatusLogFailed = 0x4F570002;
constexpr uint32_t kStatusHookInit = 0x4F570003;
constexpr uint32_t kStatusHookCreate = 0x4F570004;  // detail: the failing hook's number, counted from 1
constexpr uint32_t kStatusHookEnable = 0x4F570005;
constexpr uint32_t kStatusFault = 0x4F570006;
constexpr uint32_t kStatusStartedBefore = 0x4F570007;
constexpr uint32_t kStatusBadRequest = 0x4F570008;  // the request text was refused: the log, when it could be opened, says why
constexpr uint32_t kStatusSelfTest = 0x4F570009;    // the hooks are in and a call they must refuse was not refused

constexpr uint8_t kRelayOff = 0;       // not started
constexpr uint8_t kRelayArmed = 1;     // scanning for the client's sign-in stream
constexpr uint8_t kRelayMismatch = 2;  // this is not the build the relay was configured for; nothing was swapped
constexpr uint8_t kRelayNotAsked = 3;  // the request names no relay port

struct Answer {
    uint32_t magic;
    uint32_t status;
    uint16_t hooks_expected;
    uint16_t hooks_installed;
    uint8_t relay_state;
    uint8_t policy_installed;  // 1 when every required hook was installed and self-test passed
    uint16_t reserved16;
    uint32_t detail;
    uint32_t abi;
    uint32_t reserved32[2];
    char commit[32];
};
static_assert(sizeof(Answer) == 64, "the answer is 64 bytes");

struct Request {
    uint32_t instance = 1;
    uint16_t relay_port = 0;
    uint16_t bnet_port = 0;
    uint32_t relay_wait_ms = 0;
    wchar_t log_path[1024] = {};
    bool settings_redirect = false;
    bool has_relay_build = false;
    relay::Build relay_build = {};
    bool has_warden_build = false;
    warden::Build warden_build = {};
};

// Reads the request text into the request and the rules. On failure why says what, without echoing values.
bool ParseRequest(const char* text, size_t len, Request* request, NetRules* rules, char* why, size_t why_cap);

struct Block {
    const char* request;
    uint32_t request_len;
    Answer* answer;
};

// Checks that the address holds a whole, writable block of this version and finds its parts.
bool OpenBlock(void* base, Block* out, char* why, size_t why_cap);

}  // namespace ow
