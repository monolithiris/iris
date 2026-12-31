// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"fmt"
	"math"
	"strings"
	"time"

	"openwatch/internal/accounts"
)

// Noon and Day are the second counts the server date arithmetic uses.
const (
	Noon = 12 * 3600
	Day  = 24 * 3600
)

// Clock tells the real time, in Unix seconds. Tests give a fixed one.
type Clock func() float64

// SystemClock is the real time.
func SystemClock() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// ServerTime is the time the lobby tells the client: noon of the profile's server date, or the real time when
// the date is empty or "now". A date that is not YYYY-MM-DD counts as "now".
func ServerTime(p *accounts.Profile, now Clock) float64 {
	date := strings.TrimSpace(p.ServerDate)
	if date != "" && !strings.EqualFold(date, "now") {
		if len(date) > 10 {
			date = date[:10]
		}
		var y, m, d int
		if _, err := fmt.Sscanf(date, "%d-%d-%d", &y, &m, &d); err == nil && m >= 1 && m <= 12 && d >= 1 && d <= 31 {
			return float64(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Unix() + Noon)
		}
	}
	return now()
}

// STUDatetime packs a Unix time into the game's date format: year since 2000 at bit 36, then month, day,
// hour, minute and second.
func STUDatetime(seconds float64) uint64 {
	utc := time.Unix(int64(math.Floor(seconds)), 0).UTC()
	return uint64(utc.Year()-2000)<<36 |
		uint64(utc.Month())<<32 |
		uint64(utc.Day())<<27 |
		uint64(utc.Hour())<<22 |
		uint64(utc.Minute())<<16 |
		uint64(utc.Second())<<10
}
