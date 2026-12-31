// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The Warden guard against an image and a lobby message system made in memory, plus OWSB runtime warden build parsing.
// No message here holds Warden data: only the message's number is read.
#include <windows.h>

#include <cstdio>
#include <cstring>
#include <string>

#include "../net_rules.h"
#include "../request.h"
#include "../util.h"
#include "../warden.h"
#include "harness.h"

using namespace ow::warden;

namespace {

int g_received = 0;
uint32_t g_last = 0;
int g_registered = 0;
uint64_t* g_new_handler = nullptr;

// A message as the guard reads it.
struct Message {
    uint32_t id;
    uint8_t rest[0x54];
    uint32_t refused;
};

uint32_t MessageId(void* message) { return static_cast<Message*>(message)->id; }

int ClientReceive(void*, void* message) {
    g_received++;
    g_last = MessageId(message);
    return 7;
}

// mov rax, target; jmp rax
void Jump(uint8_t* at, const void* target) {
    const uint8_t code[] = {0x48, 0xB8, 0, 0, 0, 0, 0, 0, 0, 0, 0xFF, 0xE0};
    memcpy(at, code, sizeof code);
    memcpy(at + 2, &target, sizeof target);
}

std::string HexBytes(const uint8_t* bytes, size_t n) {
    static const char kHex[] = "0123456789abcdef";
    std::string out;
    out.reserve(n * 2);
    for (size_t i = 0; i < n; i++) {
        out.push_back(kHex[bytes[i] >> 4]);
        out.push_back(kHex[bytes[i] & 0x0F]);
    }
    return out;
}

std::string HexU32List(const uint32_t* vals, size_t count, char sep) {
    std::string out;
    for (size_t i = 0; i < count; i++) {
        if (i > 0) out.push_back(sep);
        char buf[16];
        _snprintf_s(buf, sizeof buf, _TRUNCATE, "%x", vals[i]);
        out += buf;
    }
    return out;
}

// The client's objects as the guard meets them.
struct Client {
    Build build = {};
    uint8_t* image = nullptr;
    uint64_t base = 0;
    uint64_t system[4] = {};
    uint64_t other[4] = {};
    uint64_t list[2] = {};
    uint64_t systems[0x180 / 8] = {};
    uint64_t link[8] = {};
    uint64_t service[8] = {};
    uint64_t root[8] = {}, node[8] = {};  // two groups of the tree
    uint64_t record[8] = {};
    uint64_t handler[8] = {}, foreign[8] = {};
    uint64_t handlers[2] = {};

    Client() {
        Build& b = build;
        b.system_table = 0x1000;
        b.listener_table = 0x1100;
        b.handler_table = 0x1200;
        b.receive = 0x3000;
        b.message_id = 0x3100;
        b.warden_blob = 0x3200;
        b.systems = 0x2000;
        b.systems_key = 0x2013;
        b.systems_mask = 0x1122334455667788;
        b.group = 0x500;
        b.blocked = 20820;
        for (size_t i = 0; i < kListenerSlots; i++) b.listener_slots[i] = 0x3300 + 0x10 * static_cast<uint32_t>(i);
        for (size_t i = 0; i < kHandlerSlots; i++) b.handler_slots[i] = 0x3400 + 0x10 * static_cast<uint32_t>(i);
        image = static_cast<uint8_t*>(VirtualAlloc(nullptr, 0x4000, MEM_COMMIT | MEM_RESERVE, PAGE_EXECUTE_READWRITE));
        base = reinterpret_cast<uint64_t>(image);
        Jump(image + b.receive, reinterpret_cast<const void*>(&ClientReceive));
        Jump(image + b.message_id, reinterpret_cast<const void*>(&MessageId));
        Jump(image + b.listener_slots[3], reinterpret_cast<const void*>(&RegisterGroups));
        memcpy(b.receive_code, image + b.receive, sizeof b.receive_code);
        memcpy(b.message_id_code, image + b.message_id, sizeof b.message_id_code);
        memcpy(b.warden_blob_code, image + b.warden_blob, sizeof b.warden_blob_code);
        for (size_t i = 0; i < kListenerSlots; i++) Word(b.listener_table + 8 * i) = base + b.listener_slots[i];
        for (size_t i = 0; i < kHandlerSlots; i++) Word(b.handler_table + 8 * i) = base + b.handler_slots[i];

        const uint64_t key = 0xE2D4044DE7E50173;
        const uint64_t mask = b.systems_mask - (key >> 12 | key << 52);
        memcpy(image + b.systems_key, &key, sizeof key);
        Word(b.systems) = At(systems);
        systems[0x168 / 8] = At(list);
        systems[0x170 / 8] = 2;
        list[0] = At(other) ^ mask;
        list[1] = At(system) ^ mask;
        system[0] = base + b.system_table;
        system[2] = base + b.listener_table;
        system[3] = At(link);
        link[5] = At(service);
        service[6] = At(root);
        root[4] = 0x100;  // the group is to the right of it
        root[2] = At(node);
        node[4] = b.group;
        node[5] = At(record);
        record[2] = At(handlers);
        record[3] = 2;
        handlers[0] = At(foreign);
        handlers[1] = At(handler);
        foreign[0] = base + b.handler_table;
        foreign[3] = base + 0x3500;  // another receive function
        Handler();
    }
    ~Client() { VirtualFree(image, 0, MEM_RELEASE); }

    static uint64_t At(const void* p) { return reinterpret_cast<uint64_t>(p); }
    uint64_t& Word(uint64_t at) { return *reinterpret_cast<uint64_t*>(image + at); }
    void Handler() {
        handler[0] = base + build.handler_table;
        handler[3] = base + build.receive;
    }
    int Send(uint32_t id, uint32_t refused = 0) {
        Message message = {id, {}, refused};
        return reinterpret_cast<int (*)(void*, void*)>(handler[3])(nullptr, &message);
    }

    static void RegisterGroups(void*) {
        g_registered++;
        g_new_handler[0] = g_new_handler[1];
        g_new_handler[3] = g_new_handler[2];
    }
};

}  // namespace

// Catches: message 20820 reaches the Warden loader, or another message of the group (20800 to 20825) is lost.
// Oracle: the client's receive function returns what the message's handler returns, 0 for 20820.
TEST(TheWardenGuardDropsOnlyItsMessage) {
    Client c;
    char why[160] = {};
    CHECK(CheckCode(c.build, c.base, why, sizeof why));
    CHECK(GuardOnce(c.build, c.base));
    CHECK_EQ(c.base + 0x3500, c.foreign[3]);
    g_received = 0;
    for (uint32_t id = 20800; id <= 20825; id++) CHECK_EQ(id == 20820 ? 0 : 7, c.Send(id));
    CHECK_EQ(25, g_received);
    CHECK_EQ(20825, g_last);
    CHECK(GuardOnce(c.build, c.base));  // a second look changes nothing
    c.Send(20819);
    CHECK_EQ(26, g_received);
    CHECK_EQ(7, c.Send(20820, 1));  // the client's own function refuses such a message before it reads the number
    CHECK_EQ(27, g_received);
}

// Catches: the client registers its groups after the guard's look, or again, and the new handlers are open until the
// next look.
TEST(TheWardenGuardHoldsWhenTheClientRegistersItsGroups) {
    Client c;
    c.record[3] = 0;  // nothing is registered yet
    CHECK(!GuardOnce(c.build, c.base));
    CHECK(c.system[2] != c.base + c.build.listener_table);
    c.record[3] = 2;
    c.handler[1] = c.base + c.build.handler_table;
    c.handler[2] = c.base + c.build.receive;
    g_new_handler = c.handler;
    g_registered = 0;
    for (int time = 1; time <= 2; time++) {
        const uint64_t* methods = reinterpret_cast<const uint64_t*>(c.system[2]);
        reinterpret_cast<void (*)(void*)>(methods[3])(&c.system[2]);
        CHECK_EQ(time, g_registered);
        g_received = 0;
        CHECK_EQ(0, c.Send(20820));
        CHECK_EQ(0, g_received);
        CHECK_EQ(7, c.Send(20811));
    }
}

// Catches: the client goes on without the guard: it registers its groups and the guarded one is not among them.
TEST(TheWardenGuardStopsTheGameWhenItCannotGuard) {
    static int stopped;
    stopped = 0;
    SetStop([](const char*) { stopped++; });
    Client c;
    c.record[3] = 0;
    uint64_t listener = 0;
    CHECK(Watch(c.build, c.base, &listener));
    CHECK_EQ(Client::At(&c.system[2]), listener);
    c.handler[1] = c.base + c.build.handler_table;
    c.handler[2] = c.base + c.build.receive;
    g_new_handler = c.handler;
    const uint64_t* methods = reinterpret_cast<const uint64_t*>(c.system[2]);
    reinterpret_cast<void (*)(void*)>(methods[3])(&c.system[2]);
    CHECK_EQ(1, stopped);
    c.record[3] = 2;
    reinterpret_cast<void (*)(void*)>(methods[3])(&c.system[2]);
    CHECK_EQ(1, stopped);
    Require();  // the client's code was never checked: no sign-in
    CHECK_EQ(2, stopped);
    SetStop(nullptr);
}

// Catches: the guard writes to a client whose code or objects are not the ones it knows.
TEST(TheWardenGuardLeavesAnUnknownClientAlone) {
    char why[160] = {};
    for (int change = 0; change < 5; change++) {
        Client c;
        if (change == 0) c.image[c.build.receive + 80] ^= 1;
        if (change == 1) c.image[c.build.message_id + 18] ^= 1;
        if (change == 2) c.image[c.build.warden_blob + 57] ^= 1;
        if (change == 3) c.Word(c.build.listener_table + 32) ^= 1;
        if (change == 4) c.Word(c.build.handler_table + 24) ^= 1;
        CHECK(!CheckCode(c.build, c.base, why, sizeof why));
    }
    Client c;
    c.system[0] = 1;
    CHECK(!GuardOnce(c.build, c.base));
    CHECK_EQ(c.base + c.build.listener_table, c.system[2]);
    c.system[0] = c.base + c.build.system_table;
    c.system[2] = 1;
    CHECK(!GuardOnce(c.build, c.base));
    CHECK_EQ(1, c.system[2]);
    CHECK_EQ(c.base + c.build.receive, c.handler[3]);
}

// Catches: OWSB request parser drops or misparses a runtime warden build descriptor, or accepts a partial one.
TEST(ParseRequestAcceptsRuntimeWardenBuildAndRejectsPartial) {
    Client c;
    const Build& b = c.build;
    char sys_line[160];
    _snprintf_s(sys_line, sizeof sys_line, _TRUNCATE, "warden-systems %x %x %llx %x %u\n", b.systems, b.systems_key,
                static_cast<unsigned long long>(b.systems_mask), b.group, b.blocked);
    std::string full = "log C:\\logs\\ow.log\n";
    full += "warden-tables " + HexU32List(&b.system_table, 1, ' ') + " " + HexU32List(&b.listener_table, 1, ' ') + " " +
            HexU32List(&b.handler_table, 1, ' ') + "\n";
    full += "warden-listener-slots " + HexU32List(b.listener_slots, kListenerSlots, ',') + "\n";
    full += "warden-handler-slots " + HexU32List(b.handler_slots, kHandlerSlots, ',') + "\n";
    full += "warden-funcs " + HexU32List(&b.receive, 1, ' ') + " " + HexU32List(&b.message_id, 1, ' ') + " " +
            HexU32List(&b.warden_blob, 1, ' ') + "\n";
    full += "warden-code " + HexBytes(b.receive_code, sizeof b.receive_code) + " " +
            HexBytes(b.message_id_code, sizeof b.message_id_code) + " " +
            HexBytes(b.warden_blob_code, sizeof b.warden_blob_code) + "\n";
    full += sys_line;

    ow::Request req;
    ow::NetRules rules;
    char why[200] = {};
    CHECK(ow::ParseRequest(full.c_str(), full.size(), &req, &rules, why, sizeof why));
    CHECK(req.has_warden_build);
    CHECK(memcmp(&req.warden_build, &b, sizeof b) == 0);
    CHECK(CheckCode(req.warden_build, c.base, why, sizeof why));

    // Partial warden specification must be rejected.
    std::string partial = "log C:\\logs\\ow.log\nwarden-tables 1000 1100 1200\n";
    ow::Request bad_req;
    ow::NetRules bad_rules;
    CHECK(!ow::ParseRequest(partial.c_str(), partial.size(), &bad_req, &bad_rules, why, sizeof why));
    CHECK(!bad_req.has_warden_build);
}
