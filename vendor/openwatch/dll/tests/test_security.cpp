// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Unit tests for bounded allow port ranges and SetWindowDisplayAffinity capture-block prevention.
#include <winsock2.h>
#include <windows.h>

#include <cstring>

#include "../hooks.h"
#include "../net_rules.h"
#include "../policy.h"
#include "../policy_internal.h"
#include "../request.h"
#include "harness.h"

using ow::Address;
using ow::Endpoint;
using ow::MakeV4;
using ow::NetRules;
using ow::ParseRequest;
using ow::Request;

TEST(NetRulesAllowPortRangeEnforcesExactBounds) {
    NetRules rules;
    Address remote = MakeV4(203, 0, 113, 20);
    Address other = MakeV4(203, 0, 113, 21);

    CHECK(rules.AddAllow(remote, 5222));
    CHECK(rules.AddAllow(remote, 13729));
    CHECK(rules.AddAllowRange(remote, 3850, 4105));
    // Duplicate range is a no-op and succeeds.
    CHECK(rules.AddAllowRange(remote, 3850, 4105));
    CHECK(rules.AllowCount() == 3);

    // Invalid ranges must be rejected.
    CHECK(!rules.AddAllowRange(remote, 0, 4000));
    CHECK(!rules.AddAllowRange(remote, 4105, 3850));

    CHECK(rules.EndpointAllowed(Endpoint{remote, 5222}));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 13729}));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 3850}));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 3999}));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 4105}));

    // Ports outside the bounded range and on other hosts must be refused.
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 3849}));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 4106}));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 80}));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 443}));
    CHECK(!rules.EndpointAllowed(Endpoint{other, 3850}));
}

TEST(ParseRequestAcceptsPortRangeAndRejectsInvalidRanges) {
    const char* valid =
        "log C:\\openwatch\\dll.log\n"
        "instance 1\n"
        "allow 203.0.113.20 5222\n"
        "allow 203.0.113.20 13729\n"
        "allow 203.0.113.20 3850-4105\n";
    Request req;
    NetRules rules;
    char why[256] = {};
    CHECK(ParseRequest(valid, std::strlen(valid), &req, &rules, why, sizeof why));
    Address remote = MakeV4(203, 0, 113, 20);
    CHECK(rules.EndpointAllowed(Endpoint{remote, 3850}));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 4105}));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 3849}));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 4106}));

    const char* invalid_cases[] = {
        "log C:\\openwatch\\dll.log\ninstance 1\nallow 203.0.113.20 0-100\n",
        "log C:\\openwatch\\dll.log\ninstance 1\nallow 203.0.113.20 4105-3850\n",
        "log C:\\openwatch\\dll.log\ninstance 1\nallow 203.0.113.20 3850-\n",
        "log C:\\openwatch\\dll.log\ninstance 1\nallow 203.0.113.20 -4105\n",
        "log C:\\openwatch\\dll.log\ninstance 1\nallow 203.0.113.20 3850-65536\n",
    };
    for (const char* text : invalid_cases) {
        Request bad_req;
        NetRules bad_rules;
        CHECK(!ParseRequest(text, std::strlen(text), &bad_req, &bad_rules, why, sizeof why));
    }
}

TEST(SetWindowDisplayAffinityHookBlocksCaptureExclusion) {
    const ow::HookSpec* found = nullptr;
    for (size_t i = 0; i < ow::policy::internal::kProcessHookCount; i++) {
        if (std::strcmp(ow::policy::internal::kProcessHooks[i].name, "SetWindowDisplayAffinity") == 0) {
            found = &ow::policy::internal::kProcessHooks[i];
            break;
        }
    }
    CHECK(found != nullptr);
    if (!found) return;

    ow::HookResult hr = {};
    CHECK(ow::InstallAdditionalHooks(found, 1, &hr));
    CHECK(hr.installed == 1);

    HWND hwnd = CreateWindowExW(0, L"STATIC", L"ow_affinity_test", WS_POPUP, 0, 0, 1, 1, nullptr, nullptr,
                                GetModuleHandleW(nullptr), nullptr);
    CHECK(hwnd != nullptr);
    if (!hwnd) return;

    uint32_t before = ow::policy::Snapshot().refused;
    CHECK(SetWindowDisplayAffinity(hwnd, 0x00000001u /* WDA_MONITOR */) != FALSE);
    CHECK(SetWindowDisplayAffinity(hwnd, 0x00000011u /* WDA_EXCLUDEFROMCAPTURE */) != FALSE);
    DWORD got = 0xFFFFFFFFu;
    CHECK(GetWindowDisplayAffinity(hwnd, &got) != FALSE);
    CHECK(got == 0u /* WDA_NONE */);
    CHECK(ow::policy::Snapshot().refused >= before + 2);
    CHECK(SetWindowDisplayAffinity(hwnd, 0u /* WDA_NONE */) != FALSE);

    DestroyWindow(hwnd);
}

TEST(NetRulesDenyOverridesAllowRangeAndNetByProtocol) {
    NetRules rules;
    Address remote = MakeV4(203, 0, 113, 20);
    Address loop = MakeV4(127, 0, 0, 1);

    // Allow same port (13724) via direct allow, range, net, and own-port.
    CHECK(rules.AddAllow(remote, 13724));
    CHECK(rules.AddAllowRange(remote, 13720, 13735));
    CHECK(rules.AddNet(MakeV4(203, 0, 113, 0), 24, 0));
    CHECK(rules.NoteOwnPort(45000));

    // Port 0 must always be refused by EndpointAllowed.
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 0}, ow::Proto::TCP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 0}, ow::Proto::UDP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 0}, ow::Proto::Any));

    // Deny TCP on 13724 (proxied lobby) while leaving UDP 13724 (same-port game server) allowed!
    CHECK(rules.AddDeny(remote, 13724, ow::Proto::TCP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 13724}, ow::Proto::TCP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 13724}, ow::Proto::Any));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 13724}, ow::Proto::UDP));

    // Deny UDP on 13730 (gameroute-proxied game server) while leaving TCP 13730 unaffected.
    CHECK(rules.AddDeny(remote, 13730, ow::Proto::UDP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 13730}, ow::Proto::UDP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 13730}, ow::Proto::Any));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 13730}, ow::Proto::TCP));

    // Deny Proto::Any overrides loopback own-port as well.
    CHECK(rules.EndpointAllowed(Endpoint{loop, 45000}, ow::Proto::TCP));
    CHECK(rules.AddDeny(loop, 45000, ow::Proto::Any));
    CHECK(!rules.EndpointAllowed(Endpoint{loop, 45000}, ow::Proto::TCP));
    CHECK(!rules.EndpointAllowed(Endpoint{loop, 45000}, ow::Proto::UDP));
}

TEST(ParseRequestSupportsDenyDirectivesAndRejectsInvalid) {
    const char* valid =
        "log C:\\openwatch\\dll.log\n"
        "instance 1\n"
        "allow 203.0.113.20 13724\n"
        "allow 203.0.113.20 13730\n"
        "deny-tcp 203.0.113.20 13724\n"
        "deny-udp 203.0.113.20 13730\n"
        "deny 198.51.100.5 *\n";
    Request req;
    NetRules rules;
    char why[256] = {};
    CHECK(ParseRequest(valid, std::strlen(valid), &req, &rules, why, sizeof why));
    Address remote = MakeV4(203, 0, 113, 20);
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 13724}, ow::Proto::TCP));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 13724}, ow::Proto::UDP));
    CHECK(!rules.EndpointAllowed(Endpoint{remote, 13730}, ow::Proto::UDP));
    CHECK(rules.EndpointAllowed(Endpoint{remote, 13730}, ow::Proto::TCP));
    CHECK(rules.DenyCount() == 3);

    const char* bad_cases[] = {
        "log C:\\openwatch\\dll.log\ninstance 1\ndeny-tcp not-an-ip 13724\n",
        "log C:\\openwatch\\dll.log\ninstance 1\ndeny 198.51.100.5 0\n",
    };
    for (const char* text : bad_cases) {
        Request bad_req;
        NetRules bad_rules;
        CHECK(!ParseRequest(text, std::strlen(text), &bad_req, &bad_rules, why, sizeof why));
    }
}
