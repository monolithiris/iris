// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package outbox is what a match can say to one connected game: the server's side of one link. The match queues
// reliable messages and entity records; the server sends them in the next frame and sends them again when their
// datagram is lost. It is a package of its own so that the match and the server both depend on it and not on each
// other.
package outbox

import (
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Outbox queues what goes to one game.
type Outbox interface {
	// QueueReliable queues a message that is delivered in order, once.
	QueueReliable(msgID uint32, value jamcodec.Message)
	// QueueEntities queues entity records for the next frame.
	QueueEntities(updates []*world.EntityUpdate)
}
