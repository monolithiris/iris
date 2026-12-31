// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

// TickSeconds is the length of a server tick and of a command frame in retail. Every other tick or quantum constant
// derives from it. The untyped constants are exact, so TickMicroseconds is 16000 and 2/TickSeconds is 125.
const TickSeconds = 0.016

// TickMicroseconds is the command frame length in microseconds, the "quanta" the client is told in 20300.
const TickMicroseconds = TickSeconds * 1e6
