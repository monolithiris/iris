// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package replays

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// ParseRoot reads the replay URL to which the client appends the stream path.
func ParseRoot(raw string) (*url.URL, int, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		!strings.HasSuffix(raw, "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") {
		return nil, 0, errors.New("give an HTTP or HTTPS URL with a host and a path that ends in /")
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" || strings.HasSuffix(u.Host, ":") {
		port, err = strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return nil, 0, errors.New("give a port from 1 to 65535")
		}
	}
	return u, port, nil
}
