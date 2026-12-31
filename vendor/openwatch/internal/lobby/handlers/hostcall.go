// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"time"

	"openwatch/internal/lobby"
)

// hostTimeout is how long a handler waits for the game server before it gives up. The lobby holds its state
// lock meanwhile, so it is short.
const hostTimeout = 3 * time.Second

// hostContext is the context of a call to the game server: it times out, and ends when the server shuts down.
func hostContext(s *lobby.Server) (context.Context, context.CancelFunc) {
	return context.WithTimeout(s.Context(), hostTimeout)
}
