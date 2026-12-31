// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The Warden guard. The client's lobby link hands message 20820 of group 0x1A9879A4 to its Warden module loader, which
// copies the message into a buffer sized from a field of that message, before it checks a signature: a lobby server can
// write past the end of the buffer. No OpenWatch server sends 20820, so the guard drops it before the loader sees it.
//
// The client keeps the receive function of each message group in a heap object. The guard puts its own function there for
// that one group; every other message goes on to the client's own function. The client makes these objects anew each time it
// registers its groups, so the guard also replaces the method that registers them, in a copy of the method table. Like the
// relay, it changes heap data only and nothing in the game's image.
//
// When armed with a runtime build descriptor, the guard must be in place before the client dials the sign-in server,
// which it does before it dials the lobby. Otherwise the player is told and the game is closed.
#pragma once

#include <cstddef>
#include <cstdint>

namespace ow {
namespace warden {

// One build of the client, supplied at runtime via the OWSB request block. Every address is an offset from the image base.
struct Build {
    uint32_t system_table;    // the lobby message system's method table
    uint32_t listener_table;  // the method table of its connection listener, which is part of the same object
    uint32_t listener_slots[5];
    uint32_t handler_table;  // the method table of the objects that hold a group's receive function
    uint32_t handler_slots[4];
    uint32_t receive;       // the receive function of the group
    uint32_t message_id;    // gives a message's number
    uint32_t warden_blob;   // what the receive function calls for the message: it queues the bytes for the loader
    uint8_t receive_code[81];
    uint8_t message_id_code[19];
    uint8_t warden_blob_code[58];
    uint32_t systems;       // the pointer to the object that lists the client's systems
    uint32_t systems_key;   // the list's pointers are XORed with systems_mask less this value rotated right by 12
    uint64_t systems_mask;
    uint32_t group;
    uint32_t blocked;       // the message to drop
};

constexpr size_t kListenerSlots = sizeof(Build::listener_slots) / sizeof(uint32_t);
constexpr size_t kHandlerSlots = sizeof(Build::handler_slots) / sizeof(uint32_t);
constexpr size_t kReceiveCodeBytes = sizeof(Build::receive_code);
constexpr size_t kMessageIdCodeBytes = sizeof(Build::message_id_code);
constexpr size_t kWardenBlobCodeBytes = sizeof(Build::warden_blob_code);

// Compares the functions' code and the method tables of the image at base with the build. False, with the first
// difference in why, when they differ. The client unpacks its code some time after the DLL loads.
bool CheckCode(const Build& build, uint64_t base, char* why, size_t why_cap);

// One look for the client's lobby message system: replaces what is not replaced yet. True when the group's receive function
// is the guard's. The code must have passed CheckCode.
bool GuardOnce(const Build& build, uint64_t base);

// GuardOnce's first half: the client registers its groups through the guard from now on. The listener is put in watched.
bool Watch(const Build& build, uint64_t base, uint64_t* watched);

// Called before the client signs in. Returns when the guard is in place; waits a moment for it, then ends the game.
void Require();

// A test's own end in place of the message and the end of the process.
using StopFn = void (*)(const char* why);
void SetStop(StopFn stop);

// Starts the thread that waits for the client's code and system and guards them. False when it cannot start.
bool Start(const Build& build, uint64_t base);

}  // namespace warden
}  // namespace ow
