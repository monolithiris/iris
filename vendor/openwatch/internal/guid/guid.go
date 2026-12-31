// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package guid reads and writes the 64-bit GUIDs the game and the profile store as hex text.
package guid

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse reads hex text with an optional 0x or 0X prefix, such as "0x0250000000001149" or "1A3".
func Parse(text string) (uint64, error) {
	return strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(text, "0x"), "0X"), 16, 64)
}

// ParseLoose reads text with any Go base prefix (0x hex, 0o octal, 0b binary) and decimal when there is none.
// It is for values a player or the dashboard typed, where a bare number is decimal.
func ParseLoose(text string) (uint64, error) {
	return strconv.ParseUint(text, 0, 64)
}

// Format writes a GUID the way the profile stores it: "0x" and sixteen upper-case hex digits.
func Format(guid uint64) string {
	return fmt.Sprintf("0x%016X", guid)
}
