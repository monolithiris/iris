// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The network policy: the game reaches the addresses on the allow-list, loopback ports it bound itself, and nothing
// else; it starts no other program. Inline hooks on the exports of system DLLs enforce it, never on the game's image.
// There is no switch that turns refusing off.
#pragma once

#include <cstddef>
#include <cstdint>

#include "hooks.h"
#include "net_rules.h"

namespace ow {
namespace policy {

struct Counts {
    uint32_t refused;          // every refusal of any kind
    uint32_t connects_passed;  // connects let through
    uint32_t connects_refused;
    uint32_t names_passed;
    uint32_t names_refused;
    uint32_t binds_moved;      // binds to a non-loopback address moved to loopback
    uint32_t processes_refused;
};

// What the policy says to a socket address (JudgeStorage in policy_internal.h).
enum class Verdict { Pass, Refuse, Fault };

// Called with the port of every connect the policy lets through, from the thread that made it. The relay uses it to learn
// that the client is dialling its sign-in address. Null for none.
using ConnectObserver = void (*)(uint16_t port);
void SetConnectObserver(ConnectObserver observer);

// Installs the whole set against these rules. False when any hook could not be installed: none stays installed and
// the result says which one failed.
bool Install(const NetRules& rules, HookResult* result);

// After Install: a UDP connect to a documentation address through the hooked export, which sends nothing either way.
// False, with the reason, when it was not refused.
bool SelfTest(char* why, size_t cap);

Counts Snapshot();

}  // namespace policy
}  // namespace ow
