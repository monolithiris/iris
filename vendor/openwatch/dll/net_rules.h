// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The network policy's rules: what it allows and refuses. The hooks that ask them are in the policy_*.cpp files.
#pragma once

#include <cstddef>
#include <cstdint>

struct sockaddr;

namespace ow {

// An IPv4 or IPv6 address in 16 bytes. IPv4 is held as ::ffff:a.b.c.d, so one form compares both families.
struct Address {
    uint8_t bytes[16];
};

struct Endpoint {
    Address address;
    uint16_t port;  // host order
};

bool operator==(const Address& a, const Address& b);

Address MakeV4(uint8_t a, uint8_t b, uint8_t c, uint8_t d);
bool IsMappedV4(const Address& a);
bool IsLoopback(const Address& a);  // 127.0.0.0/8 and ::1

// The address and port of an IPv4 or IPv6 socket address; false for any other family or a buffer too short for it.
bool EndpointFromSockaddr(const sockaddr* sa, int len, Endpoint* out);

// A numeric host: dotted-decimal IPv4 with four parts, or an IPv6 literal. No zone, no brackets, no short forms; a
// string that is not exactly that is a name.
bool ParseNumericHost(const char* text, Address* out);
bool ParseNumericHost(const wchar_t* text, Address* out);

// a.b.c.d for IPv4, eight groups for IPv6.
void FormatAddress(const Address& a, char* buf, size_t cap);

// Transport protocol scope for deny rules.
enum class Proto : uint8_t { Any = 0, TCP = 1, UDP = 2 };

// What the game may reach. The allow-list and the names are filled before the hooks are enabled and not changed
// after; the ports the game bound on loopback itself are added while it runs.
class NetRules {
public:
    static constexpr size_t kMaxAllow = 64;
    static constexpr size_t kMaxDeny = 16;
    static constexpr size_t kMaxNets = 32;
    static constexpr size_t kMaxNames = 32;
    static constexpr size_t kMaxName = 253;
    static constexpr size_t kMaxOwnPorts = 512;

    bool AddAllow(const Address& address, uint16_t port);  // port 0 allows every port of the address
    // Allows inclusive port range [port_start, port_end] (or [0, 0] for every port); false on invalid range or full table.
    bool AddAllowRange(const Address& address, uint16_t port_start, uint16_t port_end);
    // Explicitly denies (address, port) for the given protocol BEFORE allow/allow-net/own-port checks.
    // port 0 denies every port of the address; Proto::Any denies both TCP and UDP.
    bool AddDeny(const Address& address, uint16_t port, Proto proto = Proto::Any);
    bool AddName(const char* name);  // an ASCII host name; false when full or not a name

    // One local IPv4 interface for remote datagram sockets; destinations still need AddAllow.
    bool SetUDPBind(const Address& address);
    const Address* UDPBind() const { return have_udp_bind_ ? &udp_bind_ : nullptr; }

    // A range of addresses: bits counts from the IPv4 address's first bit for IPv4 (8 to 32) and from the first bit
    // for IPv6 (32 to 128). False when full, narrower or wider than that, or when the range holds a loopback address or
    // the self-test's address (kSelfTestV4), which must stay refused.
    bool AddNet(const Address& base, unsigned bits, uint16_t port);

    // True for an address and port on the allow-list or in an allowed range, or on loopback at a port the game bound
    // itself, unless explicitly blocked by a deny rule matching the socket's protocol.
    bool EndpointAllowed(const Endpoint& endpoint, Proto proto = Proto::Any) const;

    // True when the address is on the allow-list or in an allowed range at some port (a reverse lookup of it is no harm).
    bool AddressListed(const Address& address) const;

    // True for no name, "localhost", a numeric host and the listed names; every other name is refused.
    bool NameAllowed(const char* utf8) const;
    bool NameAllowed(const wchar_t* wide) const;

    bool NoteOwnPort(uint16_t port);  // false when the table is full
    bool HasOwnPort(uint16_t port) const;

    // A WinHTTP session may be opened (the voice component's HTTP client); its lookups and connects still meet the
    // rules above.
    void AllowHttpSessions() { http_sessions_ = true; }
    bool HttpSessionsAllowed() const { return http_sessions_; }

    // A bind to every interface (0.0.0.0 or ::) stays one instead of being moved to loopback: the voice component's
    // sockets reach its servers from it. A bind to one other address is still moved, and listen still needs loopback.
    void AllowWildcardBinds() { wildcard_binds_ = true; }
    bool WildcardBindsAllowed() const { return wildcard_binds_; }

    // True when every rule names this PC: the game plays on a server here.
    bool OnlyThisPC() const {
        for (size_t i = 0; i < allow_count_; i++) {
            if (!IsLoopback(allow_[i].address)) return false;
        }
        return net_count_ == 0 && !have_udp_bind_;
    }

    size_t AllowCount() const { return allow_count_; }
    size_t DenyCount() const { return deny_count_; }
    size_t NetCount() const { return net_count_; }
    size_t NameCount() const { return name_count_; }

private:
    struct Slot {
        Address address;
        uint16_t port;      // 0 (with port_end == 0) allows every port; otherwise inclusive lower bound
        uint16_t port_end;  // inclusive upper bound (>= port when port > 0)
    };
    struct DenySlot {
        Address address;
        uint16_t port;  // 0 denies every port; otherwise exact port
        Proto proto;
    };
    struct Net {
        Address base;   // masked to its bits
        unsigned bits;  // of the 128
        uint16_t port;
    };
    bool InNets(const Address& address, bool any_port, uint16_t port) const;

    Slot allow_[kMaxAllow] = {};
    size_t allow_count_ = 0;
    DenySlot deny_[kMaxDeny] = {};
    size_t deny_count_ = 0;
    Net nets_[kMaxNets] = {};
    size_t net_count_ = 0;
    char names_[kMaxNames][kMaxName + 1] = {};
    size_t name_count_ = 0;
    bool http_sessions_ = false;
    bool wildcard_binds_ = false;
    uint16_t own_[kMaxOwnPorts] = {};
    size_t own_count_ = 0;
    Address udp_bind_ = {};
    bool have_udp_bind_ = false;
    mutable volatile long own_lock_ = 0;
};

// The documentation address the policy's self-test connects to (dll/policy.cpp): no rule may allow it.
constexpr uint8_t kSelfTestV4[4] = {192, 0, 2, 1};

// A host name in canonical form (ASCII, lower case, one trailing dot dropped); false when it is not a plausible name.
bool NormalizeName(const char* in, char* out, size_t cap);

}  // namespace ow
