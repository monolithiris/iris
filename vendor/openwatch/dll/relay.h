// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// The relay. The client's sign-in stream is a byte stream over a TLS stream. The relay finds those objects on the heap,
// makes the byte stream report that it is connected as soon as its socket is, and replaces the TLS stream's send and
// receive with a pipe to the server's loopback port, so that the client writes in the clear and TLS never runs. It changes
// the objects' method tables, which are heap data, and nothing in the game's image.
//
// The build descriptor (PE fingerprint, method tables, and field offsets) is supplied at runtime by the launcher from the
// user's locally prepared client profile. Before it swaps anything it verifies the image's header and the two method
// tables against that descriptor; on any difference it leaves the game as it is.
#pragma once

#include <cstddef>
#include <cstdint>

namespace ow {
namespace relay {

// Build descriptor supplied at runtime. Every table and slot address is an offset from the image base.
struct Build {
    uint32_t time_date_stamp;   // PE FileHeader.TimeDateStamp
    uint32_t size_of_image;     // PE OptionalHeader.SizeOfImage
    uint32_t check_sum;         // PE OptionalHeader.CheckSum
    uint32_t stream_table;      // byte stream vtable RVA
    uint32_t stream_slots[10];  // expected function RVAs in byte stream vtable
    uint32_t ssl_table;         // TLS stream vtable RVA
    uint32_t ssl_slots[15];     // expected function RVAs in TLS stream vtable
    // Offsets inside a byte stream object:
    uint32_t stream_to_ssl;     // pointer to the TLS stream
    uint32_t stream_host;       // target host string pointer or inline buffer
    uint32_t stream_host_len;   // target host string length/flag field
    uint32_t stream_port;       // target port field
    // Socket state lookup inside a byte stream object: pointer to the socket set, socket handle in that set,
    // and byte offset of the socket-state method in the set's vtable (1 = connected).
    uint32_t stream_socket_set;
    uint32_t stream_socket_handle;
    uint32_t socket_state_method;
};

constexpr size_t kStreamSlots = sizeof(Build::stream_slots) / sizeof(uint32_t);
constexpr size_t kSslSlots = sizeof(Build::ssl_slots) / sizeof(uint32_t);
constexpr size_t kMaxStreams = 64;

// Reads the header of the image at base and the two method tables and compares them with the build. False, with the first
// difference in why (numbers only), when this is not that build. Nothing is changed.
bool CheckBuild(const Build& build, uint64_t base, char* why, size_t why_cap);

struct Counts {
    uint32_t swaps;           // streams found and swapped
    uint32_t streams;         // streams in the table now
    uint32_t connects;        // pipes opened to the server
    uint32_t connect_errors;
    uint32_t sends;
    uint32_t recvs;
    uint32_t pipe_errors;     // a send or receive that failed
    uint32_t eofs;            // pipes the server closed
    uint32_t evictions;       // streams dropped to make room
    uint32_t scans;
    uint32_t dials;           // times the scan thread was woken by a dial of the sign-in port
    uint32_t scan_ms_last;
    uint32_t scan_ms_max;
    uint64_t bytes_out;       // client to server
    uint64_t bytes_in;
};

// How the scan thread paces itself. One scan reads private writable regions of the client's heap, which can grow large,
// so scans are paced around client dial events (NoteConnect): fast bursts right after a dial until a stream is swapped
// or the burst runs out, slower proportional scans while a dial still awaits its stream, and idle when none waits.
struct Pacing {
    uint32_t interval_ms;    // between scans while the client is dialling
    uint32_t burst_ms;       // how long after a dial the scans keep that interval
    uint32_t idle_min_ms;    // after a burst the sleep is the last scan's milliseconds times idle_factor, at least this ...
    uint32_t idle_factor;
    uint32_t idle_max_ms;    // ... and at most this
    uint32_t after_swap_ms;  // a burst ends this long after a scan swapped a stream
};

extern const Pacing kContinuous;  // continuous scan when no dial port is configured
extern const Pacing kPaced;       // paced scan when told the client's sign-in port

// Arms the relay for the build at base, which CheckBuild has accepted: it will pipe to 127.0.0.1:port and wait wait_ms
// for data in one receive. False when the relay is armed already.
bool Arm(const Build& build, uint64_t base, uint16_t port, uint32_t wait_ms);

// Arms the relay and starts the thread that scans the heap, paced as given. A dial of bnet_port (told by NoteConnect)
// starts a burst; a bnet_port of 0 means no dial is announced, and the pacing should then be kContinuous. False when it
// cannot start.
bool Start(const Build& build, uint64_t base, uint16_t port, uint32_t wait_ms, uint16_t bnet_port, const Pacing& pacing);

// The client dialled this port: wakes the scan thread when it is the sign-in port the relay was started with. Cheap,
// and safe to call from any thread at any time.
void NoteConnect(uint16_t port);

// One scan of the heap, in this thread; the number of streams it swapped.
uint32_t ScanOnce();

// Ends the scan thread, closes the pipes and forgets the armed build: for a start whose scan thread could not be created.
void Stop();

Counts Snapshot();

}  // namespace relay
}  // namespace ow
