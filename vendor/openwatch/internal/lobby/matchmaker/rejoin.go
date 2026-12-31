// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"errors"
	"fmt"

	"openwatch/internal/gamehost"
)

// Rejoin puts a player whose game dropped out of a queue match back in it, on its team and in its role (Rejoin
// Match): the game goes to the match as at a Join, with no "Game Found!".
func (m *Matchmaker) Rejoin(account uint64, match gamehost.MatchID, team, role int, card uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	host := m.env.Game()
	if host == nil {
		return errors.New("the game server is off (--game-port 0)")
	}
	p := m.env.Player(account)
	if p == nil {
		return fmt.Errorf("player %X is not connected", account)
	}
	entries := []entry{{p, &Ticket{Members: []Member{{Account: p.Account()}}}, team, role}}
	specs, err := m.gamePlayers(entries, card)
	if err != nil {
		return err
	}
	handoffs, err := host.JoinMatch(m.callContext(), match, specs)
	if err != nil {
		return fmt.Errorf("rejoining match %s: %w", match.Label(), err)
	}
	m.sendToGame(entries, handoffs, "Rejoin Match", 0)
	return nil
}
