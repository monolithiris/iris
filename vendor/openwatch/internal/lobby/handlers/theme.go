// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/catalog"
	"openwatch/internal/lobby"
)

// themeCommand sets the event of every account, the connected ones at once and the ones made later: .theme <event|off>.
func themeCommand(_ context.Context, sess *lobby.Session, rest string) answer {
	event, done := strings.ToLower(rest), "The event is off for everyone."
	if event != "off" {
		var names []string
		for _, p := range catalog.Presets() {
			if p.Available {
				names = append(names, p.Name)
			}
		}
		if !slices.Contains(names, event) {
			return answer{fmt.Sprintf("Use .theme <event> or .theme off. Events: %s.", strings.Join(names, ", ")), commandUsage}
		}
		done = fmt.Sprintf("The event of everyone is %s now.", event)
	}
	return adminAct(sess, "event.all", map[string]string{"event": event}, func() string { return done }, "The event was not set for everyone")
}
