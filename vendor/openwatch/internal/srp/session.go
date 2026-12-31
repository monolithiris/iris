// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
)

// partLen is the length of K and of T.
const partLen = sha256.Size

// Session is what both sides hold after a successful exchange: K, which keys the secure channel, and the transcript
// hash T, 32 bytes each. Key and Transcript return copies. The bytes sit behind a pointer to a string, so that no
// printing, json.Marshal, log/slog handler or %p shows them; String, Format, MarshalJSON and LogValue say only that
// the session holds 32-byte values. (fmt prints a pointer field as an address; given a verb that does not fit, it
// prints the target of a pointer to an array, slice, struct or map, and a string escapes that.)
type Session struct {
	held *string // K, then T
}

func newSession(key, transcript []byte) Session {
	held := string(key) + string(transcript)
	return Session{held: &held}
}

// Key returns a copy of K, or nil for a Session that holds none.
func (s Session) Key() []byte {
	if s.held == nil {
		return nil
	}
	return []byte((*s.held)[:partLen])
}

// Transcript returns a copy of T, or nil for a Session that holds none.
func (s Session) Transcript() []byte {
	if s.held == nil {
		return nil
	}
	return []byte((*s.held)[partLen:])
}

// String says what the session holds, never the bytes.
func (s Session) String() string {
	var key, transcript int
	if s.held != nil {
		key, transcript = partLen, len(*s.held)-partLen
	}
	return fmt.Sprintf("srp.Session{Key: %d bytes, Transcript: %d bytes}", key, transcript)
}

// Format prints String whatever the verb.
func (s Session) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(s.String()))
}

// MarshalJSON writes String as a JSON string.
func (s Session) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// LogValue is String for a log/slog handler.
func (s Session) LogValue() slog.Value {
	return slog.StringValue(s.String())
}
