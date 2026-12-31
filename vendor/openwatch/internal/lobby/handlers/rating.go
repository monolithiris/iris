// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
)

// roleOfKey is the role GUID a competitive skill key's rating record names (36301 +0x30 +0x0); 0 for a one-rating card.
var roleOfKey = map[string]uint64{
	"tank": guidname.IdentifierTank, "damage": guidname.IdentifierDamage, "support": guidname.IdentifierSupport,
}

// ratedSeat is nil for a match the matchmaker did not rate, also one from before a restart.
func ratedSeat(s *lobby.Server, ev gamehost.Result) *content.RatedSeat {
	if s.Matchmaker == nil {
		return nil
	}
	seat, ok := s.Matchmaker.Rated(ev.Account, ev.Match)
	if !ok || seat.Key == "" {
		return nil
	}
	return &content.RatedSeat{Key: seat.Key, Card: ev.Card, Role: roleOfKey[seat.Key], Mine: seat.Mine, Theirs: seat.Theirs}
}
