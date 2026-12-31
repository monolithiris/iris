// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

#include "request.h"

#include <windows.h>

#include <cstdarg>
#include <cstdio>
#include <cstring>

#include "util.h"

namespace ow {

namespace {

void Fail(char* why, size_t cap, const char* format, ...) {
    if (!why || cap == 0) return;
    va_list args;
    va_start(args, format);
    _vsnprintf_s(why, cap, _TRUNCATE, format, args);
    va_end(args);
}

// Decimal digits only, no sign, no leading zero (except "0" itself), at most max.
bool ParseUint(const char* s, size_t n, uint32_t max, uint32_t* out) {
    if (n == 0 || n > 9) return false;
    if (n > 1 && s[0] == '0') return false;
    uint32_t value = 0;
    for (size_t i = 0; i < n; i++) {
        if (s[i] < '0' || s[i] > '9') return false;
        value = value * 10 + static_cast<uint32_t>(s[i] - '0');
    }
    if (value > max) return false;
    *out = value;
    return true;
}

// Unsigned 32-bit hex value, with optional 0x/0X prefix, 1 to 8 hex digits.
bool ParseHexU32(const char* s, size_t n, uint32_t* out) {
    if (n >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X')) {
        s += 2;
        n -= 2;
    }
    if (n == 0 || n > 8) return false;
    uint32_t value = 0;
    for (size_t i = 0; i < n; i++) {
        char c = s[i];
        uint32_t digit = 0;
        if (c >= '0' && c <= '9') {
            digit = static_cast<uint32_t>(c - '0');
        } else if (c >= 'a' && c <= 'f') {
            digit = 10u + static_cast<uint32_t>(c - 'a');
        } else if (c >= 'A' && c <= 'F') {
            digit = 10u + static_cast<uint32_t>(c - 'A');
        } else {
            return false;
        }
        value = (value << 4) | digit;
    }
    *out = value;
    return true;
}

// Parses exactly count sep-delimited hex uint32 values from s[0..n). No empty tokens or trailing separators.
bool ParseHexList(const char* s, size_t n, char sep, uint32_t* out, size_t count) {
    size_t pos = 0;
    for (size_t i = 0; i < count; i++) {
        if (pos >= n) return false;
        size_t end = pos;
        while (end < n && s[end] != sep) end++;
        if (end == pos) return false;
        if (!ParseHexU32(s + pos, end - pos, &out[i])) return false;
        if (i + 1 < count) {
            if (end >= n || s[end] != sep) return false;
            pos = end + 1;
        } else {
            if (end != n) return false;
        }
    }
    return true;
}

// Unsigned 64-bit hex value, with optional 0x/0X prefix, 1 to 16 hex digits.
bool ParseHexU64(const char* s, size_t n, uint64_t* out) {
    if (n >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X')) {
        s += 2;
        n -= 2;
    }
    if (n == 0 || n > 16) return false;
    uint64_t value = 0;
    for (size_t i = 0; i < n; i++) {
        char c = s[i];
        uint64_t digit = 0;
        if (c >= '0' && c <= '9') {
            digit = static_cast<uint64_t>(c - '0');
        } else if (c >= 'a' && c <= 'f') {
            digit = 10u + static_cast<uint64_t>(c - 'a');
        } else if (c >= 'A' && c <= 'F') {
            digit = 10u + static_cast<uint64_t>(c - 'A');
        } else {
            return false;
        }
        value = (value << 4) | digit;
    }
    *out = value;
    return true;
}

bool ParseHexByte(char hi, char lo, uint8_t* out) {
    uint32_t v = 0;
    char pair[2] = {hi, lo};
    if (!ParseHexU32(pair, 2, &v)) return false;
    *out = static_cast<uint8_t>(v);
    return true;
}

bool ParseHexBytes(const char* s, size_t n, uint8_t* out, size_t count) {
    if (n != count * 2) return false;
    for (size_t i = 0; i < count; i++) {
        if (!ParseHexByte(s[i * 2], s[i * 2 + 1], &out[i])) return false;
    }
    return true;
}

bool ValidWardenBuild(const warden::Build& b) {
    if (!b.system_table || !b.listener_table || !b.handler_table) return false;
    if (!b.receive || !b.message_id || !b.warden_blob) return false;
    if (!b.systems || !b.systems_key || !b.group || !b.blocked) return false;
    for (size_t i = 0; i < warden::kListenerSlots; i++) {
        if (!b.listener_slots[i]) return false;
    }
    for (size_t i = 0; i < warden::kHandlerSlots; i++) {
        if (!b.handler_slots[i]) return false;
    }
    return true;
}

bool ValidRelayBuild(const relay::Build& b) {
    if (!b.time_date_stamp || !b.size_of_image || !b.stream_table || !b.ssl_table) return false;
    if (!b.stream_to_ssl || !b.stream_socket_set || !b.stream_socket_handle || !b.socket_state_method) return false;
    for (size_t i = 0; i < relay::kStreamSlots; i++) {
        if (!b.stream_slots[i]) return false;
    }
    for (size_t i = 0; i < relay::kSslSlots; i++) {
        if (!b.ssl_slots[i]) return false;
    }
    return true;
}

bool IsAbsolutePath(const wchar_t* p) {
    if (((p[0] >= L'a' && p[0] <= L'z') || (p[0] >= L'A' && p[0] <= L'Z')) && p[1] == L':' && p[2] == L'\\') return true;
    return p[0] == L'\\' && p[1] == L'\\';
}

}  // namespace

bool ParseRequest(const char* text, size_t len, Request* request, NetRules* rules, char* why, size_t why_cap) {
    *request = Request{};
    bool have_instance = false, have_port = false, have_wait = false, have_bnet = false, have_log = false,
         have_http = false, have_wildcard = false, have_settings_redirect = false;
    bool have_relay_pe = false, have_relay_vtable = false, have_relay_stream_slots = false,
         have_relay_ssl_slots = false, have_relay_offsets = false;
    bool have_warden_tables = false, have_warden_listener_slots = false, have_warden_handler_slots = false,
         have_warden_funcs = false, have_warden_code = false, have_warden_systems = false;
    unsigned line_no = 0;
    size_t pos = 0;
    while (pos < len) {
        size_t end = pos;
        while (end < len && text[end] != '\n') end++;
        line_no++;
        if (end == len) {
            Fail(why, why_cap, "line %u is not ended by a newline", line_no);
            return false;
        }
        if (end == pos) {
            Fail(why, why_cap, "line %u is empty", line_no);
            return false;
        }
        for (size_t i = pos; i < end; i++) {
            unsigned char c = static_cast<unsigned char>(text[i]);
            if (c < 0x20 || c == 0x7f) {
                Fail(why, why_cap, "line %u holds a control character", line_no);
                return false;
            }
        }
        const char* line = text + pos;
        size_t line_len = end - pos;
        const char* space = static_cast<const char*>(memchr(line, ' ', line_len));
        if (!space || space == line || static_cast<size_t>(space - line) + 1 >= line_len) {
            Fail(why, why_cap, "line %u is not a key and a value", line_no);
            return false;
        }
        size_t key_len = static_cast<size_t>(space - line);
        const char* value = space + 1;
        size_t value_len = line_len - key_len - 1;
        uint32_t number = 0;

        if (key_len == 8 && memcmp(line, "instance", 8) == 0) {
            if (have_instance || !ParseUint(value, value_len, 9, &number) || number < 1) {
                Fail(why, why_cap, "line %u: instance is a number from 1 to 9, once", line_no);
                return false;
            }
            have_instance = true;
            request->instance = number;
        } else if (key_len == 10 && memcmp(line, "relay-port", 10) == 0) {
            if (have_port || !ParseUint(value, value_len, 65535, &number) || number < 1) {
                Fail(why, why_cap, "line %u: relay-port is a port from 1 to 65535, once", line_no);
                return false;
            }
            have_port = true;
            request->relay_port = static_cast<uint16_t>(number);
        } else if (key_len == 9 && memcmp(line, "bnet-port", 9) == 0) {
            if (have_bnet || !ParseUint(value, value_len, 65535, &number) || number < 1) {
                Fail(why, why_cap, "line %u: bnet-port is a port from 1 to 65535, once", line_no);
                return false;
            }
            have_bnet = true;
            request->bnet_port = static_cast<uint16_t>(number);
        } else if (key_len == 13 && memcmp(line, "relay-wait-ms", 13) == 0) {
            if (have_wait || !ParseUint(value, value_len, 1000, &number)) {
                Fail(why, why_cap, "line %u: relay-wait-ms is a number from 0 to 1000, once", line_no);
                return false;
            }
            have_wait = true;
            request->relay_wait_ms = number;
        } else if (key_len == 8 && memcmp(line, "relay-pe", 8) == 0) {
            uint32_t vals[3] = {};
            if (have_relay_pe || !ParseHexList(value, value_len, ' ', vals, 3)) {
                Fail(why, why_cap, "line %u: relay-pe needs three hex fields, once", line_no);
                return false;
            }
            have_relay_pe = true;
            request->relay_build.time_date_stamp = vals[0];
            request->relay_build.size_of_image = vals[1];
            request->relay_build.check_sum = vals[2];
        } else if (key_len == 12 && memcmp(line, "relay-vtable", 12) == 0) {
            uint32_t vals[2] = {};
            if (have_relay_vtable || !ParseHexList(value, value_len, ' ', vals, 2)) {
                Fail(why, why_cap, "line %u: relay-vtable needs two hex RVAs, once", line_no);
                return false;
            }
            have_relay_vtable = true;
            request->relay_build.stream_table = vals[0];
            request->relay_build.ssl_table = vals[1];
        } else if (key_len == 18 && memcmp(line, "relay-stream-slots", 18) == 0) {
            if (have_relay_stream_slots ||
                !ParseHexList(value, value_len, ',', request->relay_build.stream_slots, relay::kStreamSlots)) {
                Fail(why, why_cap, "line %u: relay-stream-slots needs %u comma-separated hex RVAs, once", line_no,
                     static_cast<unsigned>(relay::kStreamSlots));
                return false;
            }
            have_relay_stream_slots = true;
        } else if (key_len == 15 && memcmp(line, "relay-ssl-slots", 15) == 0) {
            if (have_relay_ssl_slots || !ParseHexList(value, value_len, ',', request->relay_build.ssl_slots, relay::kSslSlots)) {
                Fail(why, why_cap, "line %u: relay-ssl-slots needs %u comma-separated hex RVAs, once", line_no,
                     static_cast<unsigned>(relay::kSslSlots));
                return false;
            }
            have_relay_ssl_slots = true;
        } else if (key_len == 13 && memcmp(line, "relay-offsets", 13) == 0) {
            uint32_t vals[7] = {};
            if (have_relay_offsets || !ParseHexList(value, value_len, ',', vals, 7)) {
                Fail(why, why_cap, "line %u: relay-offsets needs 7 comma-separated hex offsets, once", line_no);
                return false;
            }
            have_relay_offsets = true;
            request->relay_build.stream_to_ssl = vals[0];
            request->relay_build.stream_host = vals[1];
            request->relay_build.stream_port = vals[2];
            request->relay_build.stream_host_len = vals[3];
            request->relay_build.stream_socket_set = vals[4];
            request->relay_build.stream_socket_handle = vals[5];
            request->relay_build.socket_state_method = vals[6];
        } else if (key_len == 13 && memcmp(line, "warden-tables", 13) == 0) {
            uint32_t vals[3] = {};
            if (have_warden_tables || !ParseHexList(value, value_len, ' ', vals, 3)) {
                Fail(why, why_cap, "line %u: warden-tables needs three hex RVAs, once", line_no);
                return false;
            }
            have_warden_tables = true;
            request->warden_build.system_table = vals[0];
            request->warden_build.listener_table = vals[1];
            request->warden_build.handler_table = vals[2];
        } else if (key_len == 21 && memcmp(line, "warden-listener-slots", 21) == 0) {
            if (have_warden_listener_slots ||
                !ParseHexList(value, value_len, ',', request->warden_build.listener_slots, warden::kListenerSlots)) {
                Fail(why, why_cap, "line %u: warden-listener-slots needs %u comma-separated hex RVAs, once", line_no,
                     static_cast<unsigned>(warden::kListenerSlots));
                return false;
            }
            have_warden_listener_slots = true;
        } else if (key_len == 20 && memcmp(line, "warden-handler-slots", 20) == 0) {
            if (have_warden_handler_slots ||
                !ParseHexList(value, value_len, ',', request->warden_build.handler_slots, warden::kHandlerSlots)) {
                Fail(why, why_cap, "line %u: warden-handler-slots needs %u comma-separated hex RVAs, once", line_no,
                     static_cast<unsigned>(warden::kHandlerSlots));
                return false;
            }
            have_warden_handler_slots = true;
        } else if (key_len == 12 && memcmp(line, "warden-funcs", 12) == 0) {
            uint32_t vals[3] = {};
            if (have_warden_funcs || !ParseHexList(value, value_len, ' ', vals, 3)) {
                Fail(why, why_cap, "line %u: warden-funcs needs three hex RVAs, once", line_no);
                return false;
            }
            have_warden_funcs = true;
            request->warden_build.receive = vals[0];
            request->warden_build.message_id = vals[1];
            request->warden_build.warden_blob = vals[2];
        } else if (key_len == 11 && memcmp(line, "warden-code", 11) == 0) {
            if (have_warden_code) {
                Fail(why, why_cap, "line %u: warden-code is given once", line_no);
                return false;
            }
            const char* sp1 = static_cast<const char*>(memchr(value, ' ', value_len));
            if (!sp1 || sp1 == value) {
                Fail(why, why_cap, "line %u: warden-code needs three hex byte sequences", line_no);
                return false;
            }
            size_t len1 = static_cast<size_t>(sp1 - value);
            const char* p2 = sp1 + 1;
            size_t rem2 = value_len - len1 - 1;
            const char* sp2 = static_cast<const char*>(memchr(p2, ' ', rem2));
            if (!sp2 || sp2 == p2) {
                Fail(why, why_cap, "line %u: warden-code needs three hex byte sequences", line_no);
                return false;
            }
            size_t len2 = static_cast<size_t>(sp2 - p2);
            const char* p3 = sp2 + 1;
            size_t len3 = rem2 - len2 - 1;
            if (!ParseHexBytes(value, len1, request->warden_build.receive_code, warden::kReceiveCodeBytes) ||
                !ParseHexBytes(p2, len2, request->warden_build.message_id_code, warden::kMessageIdCodeBytes) ||
                !ParseHexBytes(p3, len3, request->warden_build.warden_blob_code, warden::kWardenBlobCodeBytes)) {
                Fail(why, why_cap, "line %u: warden-code has invalid hex bytes or lengths", line_no);
                return false;
            }
            have_warden_code = true;
        } else if (key_len == 14 && memcmp(line, "warden-systems", 14) == 0) {
            if (have_warden_systems) {
                Fail(why, why_cap, "line %u: warden-systems is given once", line_no);
                return false;
            }
            const char* tok[5] = {};
            size_t tok_len[5] = {};
            size_t cur = 0;
            for (int i = 0; i < 5; i++) {
                if (cur >= value_len) {
                    Fail(why, why_cap, "line %u: warden-systems needs five fields", line_no);
                    return false;
                }
                size_t next = cur;
                while (next < value_len && value[next] != ' ') next++;
                if (next == cur || (i < 4 && next >= value_len) || (i == 4 && next != value_len)) {
                    Fail(why, why_cap, "line %u: warden-systems needs five fields", line_no);
                    return false;
                }
                tok[i] = value + cur;
                tok_len[i] = next - cur;
                cur = next + 1;
            }
            if (!ParseHexU32(tok[0], tok_len[0], &request->warden_build.systems) ||
                !ParseHexU32(tok[1], tok_len[1], &request->warden_build.systems_key) ||
                !ParseHexU64(tok[2], tok_len[2], &request->warden_build.systems_mask) ||
                !ParseHexU32(tok[3], tok_len[3], &request->warden_build.group) ||
                !ParseUint(tok[4], tok_len[4], 65535, &request->warden_build.blocked) ||
                request->warden_build.blocked == 0) {
                Fail(why, why_cap, "line %u: warden-systems fields are invalid", line_no);
                return false;
            }
            have_warden_systems = true;
        } else if (key_len == 17 && memcmp(line, "settings-redirect", 17) == 0) {
            if (have_settings_redirect) {
                Fail(why, why_cap, "line %u: settings-redirect is given once", line_no);
                return false;
            }
            if (value_len == 2 && memcmp(value, "on", 2) == 0) {
                request->settings_redirect = true;
            } else if (value_len == 3 && memcmp(value, "off", 3) == 0) {
                request->settings_redirect = false;
            } else {
                Fail(why, why_cap, "line %u: settings-redirect must be \"on\" or \"off\"", line_no);
                return false;
            }
            have_settings_redirect = true;
        } else if (key_len == 8 && memcmp(line, "udp-bind", 8) == 0) {
            char ip[64];
            if (value_len >= sizeof ip) {
                Fail(why, why_cap, "line %u: UDP bind address is too long", line_no);
                return false;
            }
            memcpy(ip, value, value_len);
            ip[value_len] = 0;
            Address address;
            if (!ParseNumericHost(ip, &address) || !rules->SetUDPBind(address)) {
                Fail(why, why_cap, "line %u: udp-bind needs one local unicast IPv4 interface, once", line_no);
                return false;
            }
        } else if (key_len == 5 && memcmp(line, "allow", 5) == 0) {
            const char* last = nullptr;
            for (size_t i = 0; i < value_len; i++) {
                if (value[i] == ' ') last = value + i;
            }
            if (!last || last == value || last + 1 >= value + value_len) {
                Fail(why, why_cap, "line %u: allow is an address then a port", line_no);
                return false;
            }
            size_t ip_len = static_cast<size_t>(last - value);
            char ip[64];
            if (ip_len >= sizeof ip) {
                Fail(why, why_cap, "line %u: the address is too long", line_no);
                return false;
            }
            memcpy(ip, value, ip_len);
            ip[ip_len] = 0;
            Address address;
            if (!ParseNumericHost(ip, &address)) {
                Fail(why, why_cap, "line %u: allow needs a numeric address", line_no);
                return false;
            }
            const char* port_text = last + 1;
            size_t port_len = static_cast<size_t>(value + value_len - port_text);
            uint32_t port_start = 0, port_end = 0;
            const char* dash = static_cast<const char*>(memchr(port_text, '-', port_len));
            if (port_len == 1 && port_text[0] == '*') {
                port_start = 0;
                port_end = 0;
            } else if (dash) {
                size_t first_len = static_cast<size_t>(dash - port_text);
                size_t second_len = port_len - first_len - 1;
                if (first_len == 0 || second_len == 0 ||
                    !ParseUint(port_text, first_len, 65535, &port_start) ||
                    !ParseUint(dash + 1, second_len, 65535, &port_end) ||
                    port_start < 1 || port_end < port_start) {
                    Fail(why, why_cap, "line %u: the port range is start-end (1 to 65535, start <= end)", line_no);
                    return false;
                }
            } else if (!ParseUint(port_text, port_len, 65535, &port_start) || port_start < 1) {
                Fail(why, why_cap, "line %u: the port is 1 to 65535, start-end, or *", line_no);
                return false;
            } else {
                port_end = port_start;
            }
            if (!rules->AddAllowRange(address, static_cast<uint16_t>(port_start), static_cast<uint16_t>(port_end))) {
                Fail(why, why_cap, "line %u: more than %u allow lines", line_no, static_cast<unsigned>(NetRules::kMaxAllow));
                return false;
            }
        } else if ((key_len == 4 && memcmp(line, "deny", 4) == 0) ||
                   (key_len == 8 && memcmp(line, "deny-tcp", 8) == 0) ||
                   (key_len == 8 && memcmp(line, "deny-udp", 8) == 0)) {
            Proto proto = Proto::Any;
            if (key_len == 8) proto = (line[5] == 't') ? Proto::TCP : Proto::UDP;
            const char* last = nullptr;
            for (size_t i = 0; i < value_len; i++) {
                if (value[i] == ' ') last = value + i;
            }
            if (!last || last == value || last + 1 >= value + value_len) {
                Fail(why, why_cap, "line %u: deny is an address then a port", line_no);
                return false;
            }
            size_t ip_len = static_cast<size_t>(last - value);
            char ip[64];
            if (ip_len >= sizeof ip) {
                Fail(why, why_cap, "line %u: the address is too long", line_no);
                return false;
            }
            memcpy(ip, value, ip_len);
            ip[ip_len] = 0;
            Address address;
            if (!ParseNumericHost(ip, &address)) {
                Fail(why, why_cap, "line %u: deny needs a numeric address", line_no);
                return false;
            }
            const char* port_text = last + 1;
            size_t port_len = static_cast<size_t>(value + value_len - port_text);
            uint32_t port = 0;
            if (!(port_len == 1 && port_text[0] == '*') && (!ParseUint(port_text, port_len, 65535, &port) || port < 1)) {
                Fail(why, why_cap, "line %u: the port is 1 to 65535 or *", line_no);
                return false;
            }
            if (!rules->AddDeny(address, static_cast<uint16_t>(port), proto)) {
                Fail(why, why_cap, "line %u: more than %u deny lines", line_no, static_cast<unsigned>(NetRules::kMaxDeny));
                return false;
            }
        } else if (key_len == 9 && memcmp(line, "allow-net", 9) == 0) {
            const char* space2 = static_cast<const char*>(memchr(value, ' ', value_len));
            const char* slash = static_cast<const char*>(memchr(value, '/', value_len));
            if (!space2 || !slash || slash > space2 || slash == value || slash + 1 == space2 || space2 + 1 >= value + value_len) {
                Fail(why, why_cap, "line %u: allow-net is an address range (address/bits) then a port", line_no);
                return false;
            }
            size_t ip_len = static_cast<size_t>(slash - value);
            char ip[64];
            if (ip_len >= sizeof ip) {
                Fail(why, why_cap, "line %u: the address is too long", line_no);
                return false;
            }
            memcpy(ip, value, ip_len);
            ip[ip_len] = 0;
            Address address;
            uint32_t bits = 0;
            if (!ParseNumericHost(ip, &address) ||
                !ParseUint(slash + 1, static_cast<size_t>(space2 - slash - 1), 128, &bits)) {
                Fail(why, why_cap, "line %u: allow-net needs a numeric address and a number of bits", line_no);
                return false;
            }
            const char* port_text = space2 + 1;
            size_t port_len = static_cast<size_t>(value + value_len - port_text);
            uint32_t port = 0;
            if (!(port_len == 1 && port_text[0] == '*') && (!ParseUint(port_text, port_len, 65535, &port) || port < 1)) {
                Fail(why, why_cap, "line %u: the port is 1 to 65535 or *", line_no);
                return false;
            }
            if (!rules->AddNet(address, bits, static_cast<uint16_t>(port))) {
                Fail(why, why_cap,
                     "line %u: the range is wider than a /8 (IPv4) or /32 (IPv6), holds a loopback or the self-test's "
                     "address, or the request has more than %u ranges",
                     line_no, static_cast<unsigned>(NetRules::kMaxNets));
                return false;
            }
        } else if (key_len == 13 && memcmp(line, "http-sessions", 13) == 0) {
            if (have_http || value_len != 5 || memcmp(value, "allow", 5) != 0) {
                Fail(why, why_cap, "line %u: http-sessions is \"allow\", once", line_no);
                return false;
            }
            have_http = true;
            rules->AllowHttpSessions();
        } else if (key_len == 14 && memcmp(line, "wildcard-binds", 14) == 0) {
            if (have_wildcard || value_len != 5 || memcmp(value, "allow", 5) != 0) {
                Fail(why, why_cap, "line %u: wildcard-binds is \"allow\", once", line_no);
                return false;
            }
            have_wildcard = true;
            rules->AllowWildcardBinds();
        } else if (key_len == 4 && memcmp(line, "name", 4) == 0) {
            char name[NetRules::kMaxName + 2];
            if (value_len >= sizeof name) {
                Fail(why, why_cap, "line %u: the name is too long", line_no);
                return false;
            }
            memcpy(name, value, value_len);
            name[value_len] = 0;
            if (!rules->AddName(name)) {
                Fail(why, why_cap, "line %u: not a host name, or more than %u names", line_no,
                     static_cast<unsigned>(NetRules::kMaxNames));
                return false;
            }
        } else if (key_len == 3 && memcmp(line, "log", 3) == 0) {
            if (have_log) {
                Fail(why, why_cap, "line %u: log is given once", line_no);
                return false;
            }
            int wide = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, value, static_cast<int>(value_len),
                                           request->log_path, static_cast<int>(sizeof request->log_path / sizeof(wchar_t)) - 1);
            if (wide <= 0) {
                Fail(why, why_cap, "line %u: the log path is not UTF-8 or is too long", line_no);
                return false;
            }
            request->log_path[wide] = 0;
            if (!IsAbsolutePath(request->log_path)) {
                Fail(why, why_cap, "line %u: the log path is not absolute", line_no);
                return false;
            }
            have_log = true;
        } else {
            Fail(why, why_cap, "line %u: unknown setting", line_no);
            return false;
        }
        pos = end + 1;
    }
    if (!have_log) {
        Fail(why, why_cap, "the request has no log line");
        return false;
    }
    int relay_parts = (have_relay_pe ? 1 : 0) + (have_relay_vtable ? 1 : 0) + (have_relay_stream_slots ? 1 : 0) +
                      (have_relay_ssl_slots ? 1 : 0) + (have_relay_offsets ? 1 : 0);
    if (relay_parts != 0 && relay_parts != 5) {
        Fail(why, why_cap, "incomplete relay build specification");
        return false;
    }
    if (relay_parts == 5) {
        if (!ValidRelayBuild(request->relay_build)) {
            Fail(why, why_cap, "relay build specification has zero required fields");
            return false;
        }
        request->has_relay_build = true;
    }
    int warden_parts = (have_warden_tables ? 1 : 0) + (have_warden_listener_slots ? 1 : 0) +
                       (have_warden_handler_slots ? 1 : 0) + (have_warden_funcs ? 1 : 0) +
                       (have_warden_code ? 1 : 0) + (have_warden_systems ? 1 : 0);
    if (warden_parts != 0 && warden_parts != 6) {
        Fail(why, why_cap, "incomplete warden build specification");
        return false;
    }
    if (warden_parts == 6) {
        if (!ValidWardenBuild(request->warden_build)) {
            Fail(why, why_cap, "warden build specification has zero required fields");
            return false;
        }
        request->has_warden_build = true;
    }
    return true;
}

bool OpenBlock(void* base, Block* out, char* why, size_t why_cap) {
    uint32_t header[4];
    if (!base || !SafeCopy(header, base, sizeof header)) {
        Fail(why, why_cap, "the block cannot be read");
        return false;
    }
    if (header[0] != kBlockMagic || header[1] != kBlockVersion) {
        Fail(why, why_cap, "not a request block of version %u", kBlockVersion);
        return false;
    }
    uint32_t total = header[2];
    uint32_t request_len = header[3];
    if (request_len > kMaxRequest) {
        Fail(why, why_cap, "the request is longer than %u bytes", kMaxRequest);
        return false;
    }
    uint32_t answer_at = (kBlockHeaderSize + request_len + 7u) & ~7u;
    if (total != answer_at + static_cast<uint32_t>(sizeof(Answer))) {
        Fail(why, why_cap, "the block's size does not match its request");
        return false;
    }
    MEMORY_BASIC_INFORMATION info;
    if (VirtualQuery(base, &info, sizeof info) == 0 || info.State != MEM_COMMIT ||
        (info.Protect & (PAGE_READWRITE | PAGE_EXECUTE_READWRITE)) == 0 || (info.Protect & PAGE_GUARD) != 0) {
        Fail(why, why_cap, "the block is not committed writable memory");
        return false;
    }
    uintptr_t region_end = reinterpret_cast<uintptr_t>(info.BaseAddress) + info.RegionSize;
    if (reinterpret_cast<uintptr_t>(base) + total > region_end) {
        Fail(why, why_cap, "the block does not fit its memory region");
        return false;
    }
    uint8_t* bytes = static_cast<uint8_t*>(base);
    out->request = reinterpret_cast<const char*>(bytes + kBlockHeaderSize);
    out->request_len = request_len;
    out->answer = reinterpret_cast<Answer*>(bytes + answer_at);
    return true;
}

}  // namespace ow
