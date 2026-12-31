// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/jamcodec"
)

// sayChat puts an AI's chat line (STUStatescriptActionAISayChat, nodes.Chatter) before the players: message 25804 {+0x78
// the sender, +0x80 the text asset} to every player's client, whose handler posts "<sender's name>: <text>" on
// channel 6 when it has the sender's entity. A line for the allies only goes to the clients of the sender's team (INFERRED,
// see nodes.aiSayChat: the client's own Execute only changes the channel).
func (m *Match) sayChat(line nodes.ChatLine) {
	team, known := m.teamOf(line.Sender)
	said := jamcodec.Message{"+0x78": entityField(line.Sender), "+0x80": line.Text}
	for _, p := range m.players {
		if p.gone || p.out == nil {
			continue
		}
		if line.AlliesOnly {
			if mine, ok := m.teamOf(p.entity); !known || !ok || mine != team {
				continue
			}
		}
		p.out.QueueReliable(messages.ChatLineID, said)
	}
	m.logf("chat: %#x says %#x (allies only %v)", line.Sender, line.Text, line.AlliesOnly)
}
