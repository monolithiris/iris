// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
)

const (
	// QueuePopped is the 44202 reason of a queue that found its match.
	QueuePopped = 1
	// GameQueue is the 53000 match lobby type for a popped queue.
	GameQueue = 4
	// GameFound is the 53003 reason that displays "Game Found!".
	GameFound = 4
)

// HandoffMessage is 20600 for one player.
func HandoffMessage(h gamehost.Handoff, host string, port int) content.Message {
	address := make([]byte, 64)
	copy(address, host[:min(len(host), 63)])
	return content.Message{
		"+0x78": false,
		"+0x80": content.Message{
			"+0x0":  content.Message{"+0x0": uint64(h.Match[0]), "+0x8": uint64(h.Match[1])},
			"+0x28": h.Conn,
			"+0x2C": port,
			"+0x2E": byteList(address),
			"+0x6E": byteList(address),
			"+0xAE": byteList(h.KeyIn[:]),
			"+0xCE": byteList(h.KeyOut[:]),
			"+0xEE": false,
		},
	}
}

// MatchLobby builds 53000 for a popped queue: queue key, lobby/match ID, and lobby type.
// +0xE8 is the queue ticket (matching 44201 +0x48, sent as 0); the client replies with 52903.
func MatchLobby(key content.Message, match gamehost.MatchID) content.Message {
	return content.Message{
		"+0x78": content.Message{
			"+0x0": key, "+0x30": content.Message{"+0x0": matchPair(match)}, "+0x60": GameQueue,
		},
		"+0xE0": false,
		"+0xE8": 0,
	}
}

// LobbyLeft builds 53003 to leave the match lobby. Nonzero +0x88 shows "Leaving game" for 5 s; GameFound shows
// "Game Found!" for 5 s.
func LobbyLeft(match gamehost.MatchID, reason int) content.Message {
	return content.Message{
		"+0x78": content.Message{"+0x0": matchPair(match)}, "+0x88": 0,
		"+0x90": content.Message{"+0x0": []any{uint64(0), uint64(0)}}, "+0xA0": reason,
	}
}

func matchPair(m gamehost.MatchID) []any { return []any{uint64(m[0]), uint64(m[1])} }

// byteList is a byte array field as the codec takes it: a list of numbers.
func byteList(b []byte) []any {
	out := make([]any, len(b))
	for i, v := range b {
		out[i] = uint64(v)
	}
	return out
}
