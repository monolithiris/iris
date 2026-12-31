// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"slices"

	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// 07C/7EDA is the notice for leaving with a loss and no early-leave penalty.
const safeLeaveText uint64 = 0x0DE0000000007EDA

func (s *Server) NotifySafeLeave(ctx context.Context, id gamehost.MatchID, departed uint64, team int, recipients []uint64) ([]uint64, error) {
	if team < 0 || team >= 2 {
		return nil, nil
	}
	return call(ctx, s, func() []uint64 {
		var sent []uint64
		s.onMatch(id, func(r *runner, m Match) {
			if (ctx != nil && ctx.Err() != nil) || r.broken || m.Ended() || gameOver(m) || !m.Ranked() || m.Card() == 0 || len(m.FreePlaces()) < 2 {
				return
			}
			for _, p := range m.Players() {
				if p.Account() == departed && !p.Gone() {
					if c := r.clientOf(p); c != nil && c.open && !c.closed {
						return
					}
				}
			}
			for _, p := range m.Players() {
				if p.Gone() || p.Team() != team || r.sentHome[p] || !slices.Contains(recipients, p.Account()) {
					continue
				}
				if c := r.clientOf(p); c != nil && c.open && !c.closed {
					c.QueueReliable(messages.SystemNoticeID, jamcodec.Message{"+0x78": safeLeaveText})
					sent = append(sent, p.Account())
				}
			}
		})
		return sent
	})
}
