// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "net_rules.h"

#include <winsock2.h>
#include <ws2tcpip.h>

#include <cstdio>
#include <cstring>

namespace ow {

namespace {

const uint8_t kMappedPrefix[12] = {0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff};

class SpinGuard {
public:
    explicit SpinGuard(volatile long* lock) : lock_(lock) {
        while (InterlockedExchange(lock_, 1) != 0) YieldProcessor();
    }
    ~SpinGuard() { InterlockedExchange(lock_, 0); }
    SpinGuard(const SpinGuard&) = delete;
    SpinGuard& operator=(const SpinGuard&) = delete;

private:
    volatile long* lock_;
};

}  // namespace

bool operator==(const Address& a, const Address& b) { return memcmp(a.bytes, b.bytes, sizeof a.bytes) == 0; }

Address MakeV4(uint8_t a, uint8_t b, uint8_t c, uint8_t d) {
    Address address;
    memcpy(address.bytes, kMappedPrefix, sizeof kMappedPrefix);
    address.bytes[12] = a;
    address.bytes[13] = b;
    address.bytes[14] = c;
    address.bytes[15] = d;
    return address;
}

bool IsMappedV4(const Address& a) { return memcmp(a.bytes, kMappedPrefix, sizeof kMappedPrefix) == 0; }

bool IsLoopback(const Address& a) {
    if (IsMappedV4(a)) return a.bytes[12] == 127;
    static const uint8_t v6[16] = {0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1};
    return memcmp(a.bytes, v6, sizeof v6) == 0;
}

bool EndpointFromSockaddr(const sockaddr* sa, int len, Endpoint* out) {
    if (!sa || !out || len < static_cast<int>(sizeof(ADDRESS_FAMILY))) return false;
    if (sa->sa_family == AF_INET && len >= static_cast<int>(sizeof(sockaddr_in))) {
        const sockaddr_in* in = reinterpret_cast<const sockaddr_in*>(sa);
        const uint8_t* b = reinterpret_cast<const uint8_t*>(&in->sin_addr);
        out->address = MakeV4(b[0], b[1], b[2], b[3]);
        out->port = ntohs(in->sin_port);
        return true;
    }
    if (sa->sa_family == AF_INET6 && len >= static_cast<int>(sizeof(sockaddr_in6))) {
        const sockaddr_in6* in6 = reinterpret_cast<const sockaddr_in6*>(sa);
        memcpy(out->address.bytes, &in6->sin6_addr, 16);
        out->port = ntohs(in6->sin6_port);
        return true;
    }
    return false;
}

bool ParseNumericHost(const char* text, Address* out) {
    if (!text || !*text) return false;
    IN_ADDR v4;
    if (InetPtonA(AF_INET, text, &v4) == 1) {
        const uint8_t* b = reinterpret_cast<const uint8_t*>(&v4);
        if (out) *out = MakeV4(b[0], b[1], b[2], b[3]);
        return true;
    }
    IN6_ADDR v6;
    if (InetPtonA(AF_INET6, text, &v6) == 1) {
        if (out) memcpy(out->bytes, &v6, 16);
        return true;
    }
    return false;
}

bool ParseNumericHost(const wchar_t* text, Address* out) {
    if (!text || !*text) return false;
    IN_ADDR v4;
    if (InetPtonW(AF_INET, text, &v4) == 1) {
        const uint8_t* b = reinterpret_cast<const uint8_t*>(&v4);
        if (out) *out = MakeV4(b[0], b[1], b[2], b[3]);
        return true;
    }
    IN6_ADDR v6;
    if (InetPtonW(AF_INET6, text, &v6) == 1) {
        if (out) memcpy(out->bytes, &v6, 16);
        return true;
    }
    return false;
}

void FormatAddress(const Address& a, char* buf, size_t cap) {
    if (cap == 0) return;
    if (IsMappedV4(a)) {
        _snprintf_s(buf, cap, _TRUNCATE, "%u.%u.%u.%u", a.bytes[12], a.bytes[13], a.bytes[14], a.bytes[15]);
        return;
    }
    _snprintf_s(buf, cap, _TRUNCATE, "%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x",
                a.bytes[0], a.bytes[1], a.bytes[2], a.bytes[3], a.bytes[4], a.bytes[5], a.bytes[6], a.bytes[7],
                a.bytes[8], a.bytes[9], a.bytes[10], a.bytes[11], a.bytes[12], a.bytes[13], a.bytes[14], a.bytes[15]);
}

bool NormalizeName(const char* in, char* out, size_t cap) {
    if (!in || !out || cap < 2) return false;
    size_t n = strnlen(in, NetRules::kMaxName + 3);
    if (n > 0 && in[n - 1] == '.') n--;
    if (n == 0 || in[n - 1] == '.' || n > NetRules::kMaxName || n + 1 > cap) return false;
    char previous = '.';  // a name does not start with a dot either
    for (size_t i = 0; i < n; i++) {
        char c = in[i];
        if (c >= 'A' && c <= 'Z') c = static_cast<char>(c - 'A' + 'a');
        bool ok = (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.';
        if (!ok || (c == '.' && previous == '.')) return false;
        out[i] = c;
        previous = c;
    }
    out[n] = 0;
    return true;
}

bool NetRules::AddAllow(const Address& address, uint16_t port) {
    return AddAllowRange(address, port, port);
}

bool NetRules::AddAllowRange(const Address& address, uint16_t port_start, uint16_t port_end) {
    if (port_start == 0) {
        if (port_end != 0) return false;
    } else if (port_end < port_start) {
        return false;
    }
    for (size_t i = 0; i < allow_count_; i++) {
        if (allow_[i].address == address && allow_[i].port == port_start && allow_[i].port_end == port_end) return true;
    }
    if (allow_count_ >= kMaxAllow) return false;
    allow_[allow_count_].address = address;
    allow_[allow_count_].port = port_start;
    allow_[allow_count_].port_end = port_end;
    allow_count_++;
    return true;
}

bool NetRules::AddDeny(const Address& address, uint16_t port, Proto proto) {
    for (size_t i = 0; i < deny_count_; i++) {
        if (deny_[i].address == address && deny_[i].port == port && deny_[i].proto == proto) return true;
    }
    if (deny_count_ >= kMaxDeny) return false;
    deny_[deny_count_].address = address;
    deny_[deny_count_].port = port;
    deny_[deny_count_].proto = proto;
    deny_count_++;
    return true;
}

bool NetRules::SetUDPBind(const Address& address) {
    if (have_udp_bind_ || !IsMappedV4(address) || address.bytes[12] == 0 || address.bytes[12] == 127 ||
        address.bytes[12] >= 224 || (address.bytes[12] == 169 && address.bytes[13] == 254)) {
        return false;
    }
    udp_bind_ = address;
    have_udp_bind_ = true;
    return true;
}

namespace {

// True when a and b agree on their first bits bits.
bool SamePrefix(const Address& a, const Address& b, unsigned bits) {
    unsigned whole = bits / 8;
    if (memcmp(a.bytes, b.bytes, whole) != 0) return false;
    unsigned rest = bits % 8;
    if (rest == 0) return true;
    uint8_t mask = static_cast<uint8_t>(0xFF << (8 - rest));
    return (a.bytes[whole] & mask) == (b.bytes[whole] & mask);
}

}  // namespace

bool NetRules::AddNet(const Address& base, unsigned bits, uint16_t port) {
    unsigned total;
    if (IsMappedV4(base)) {
        if (bits < 8 || bits > 32) return false;
        total = 96 + bits;
    } else {
        if (bits < 32 || bits > 128) return false;
        total = bits;
    }
    Address masked = {};
    memcpy(masked.bytes, base.bytes, total / 8);
    if (total % 8 != 0) masked.bytes[total / 8] = static_cast<uint8_t>(base.bytes[total / 8] & (0xFF << (8 - total % 8)));
    // Two prefixes overlap when they agree on the shorter one's bits: 127.0.0.0/8 is ::ffff:127.0.0.0/104.
    const Address v4_loopback = MakeV4(127, 0, 0, 0);
    Address v6_loopback = {};
    v6_loopback.bytes[15] = 1;
    const Address self_test = MakeV4(kSelfTestV4[0], kSelfTestV4[1], kSelfTestV4[2], kSelfTestV4[3]);
    if (SamePrefix(masked, v4_loopback, total < 104 ? total : 104) || SamePrefix(masked, v6_loopback, total) ||
        SamePrefix(masked, self_test, total)) {
        return false;
    }
    for (size_t i = 0; i < net_count_; i++) {
        if (nets_[i].base == masked && nets_[i].bits == total && nets_[i].port == port) return true;
    }
    if (net_count_ >= kMaxNets) return false;
    nets_[net_count_].base = masked;
    nets_[net_count_].bits = total;
    nets_[net_count_].port = port;
    net_count_++;
    return true;
}

bool NetRules::InNets(const Address& address, bool any_port, uint16_t port) const {
    for (size_t i = 0; i < net_count_; i++) {
        if ((any_port || nets_[i].port == 0 || nets_[i].port == port) && SamePrefix(address, nets_[i].base, nets_[i].bits)) {
            return true;
        }
    }
    return false;
}

bool NetRules::AddName(const char* name) {
    char normal[kMaxName + 1];
    if (!NormalizeName(name, normal, sizeof normal)) return false;
    for (size_t i = 0; i < name_count_; i++) {
        if (strcmp(names_[i], normal) == 0) return true;
    }
    if (name_count_ >= kMaxNames) return false;
    memcpy(names_[name_count_], normal, strlen(normal) + 1);
    name_count_++;
    return true;
}

bool NetRules::EndpointAllowed(const Endpoint& endpoint, Proto proto) const {
    if (endpoint.port == 0) return false;
    for (size_t i = 0; i < deny_count_; i++) {
        const bool proto_match =
            deny_[i].proto == Proto::Any || proto == Proto::Any || deny_[i].proto == proto;
        if (proto_match && deny_[i].address == endpoint.address &&
            (deny_[i].port == 0 || deny_[i].port == endpoint.port)) {
            return false;
        }
    }
    for (size_t i = 0; i < allow_count_; i++) {
        if (allow_[i].address == endpoint.address &&
            (allow_[i].port == 0 || (endpoint.port >= allow_[i].port && endpoint.port <= allow_[i].port_end))) {
            return true;
        }
    }
    if (InNets(endpoint.address, false, endpoint.port)) return true;
    return IsLoopback(endpoint.address) && HasOwnPort(endpoint.port);
}

bool NetRules::AddressListed(const Address& address) const {
    for (size_t i = 0; i < allow_count_; i++) {
        if (allow_[i].address == address) return true;
    }
    return InNets(address, true, 0);
}

bool NetRules::NameAllowed(const char* utf8) const {
    if (!utf8 || !*utf8) return true;
    if (ParseNumericHost(utf8, nullptr)) return true;
    char normal[kMaxName + 1];
    if (!NormalizeName(utf8, normal, sizeof normal)) return false;
    if (strcmp(normal, "localhost") == 0) return true;
    for (size_t i = 0; i < name_count_; i++) {
        if (strcmp(names_[i], normal) == 0) return true;
    }
    return false;
}

bool NetRules::NameAllowed(const wchar_t* wide) const {
    if (!wide || !*wide) return true;
    char narrow[kMaxName + 3];
    size_t n = 0;
    for (; wide[n]; n++) {
        if (n >= sizeof narrow - 1 || wide[n] > 0x7f) return false;
        narrow[n] = static_cast<char>(wide[n]);
    }
    narrow[n] = 0;
    return NameAllowed(narrow);
}

bool NetRules::NoteOwnPort(uint16_t port) {
    if (port == 0) return true;
    SpinGuard guard(&own_lock_);
    for (size_t i = 0; i < own_count_; i++) {
        if (own_[i] == port) return true;
    }
    if (own_count_ >= kMaxOwnPorts) return false;
    own_[own_count_++] = port;
    return true;
}

bool NetRules::HasOwnPort(uint16_t port) const {
    SpinGuard guard(&own_lock_);
    for (size_t i = 0; i < own_count_; i++) {
        if (own_[i] == port) return true;
    }
    return false;
}

}  // namespace ow
