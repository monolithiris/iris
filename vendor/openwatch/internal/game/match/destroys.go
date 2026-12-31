// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// The players' body graphs' DestroyEntity (STUStatescriptActionDestroyEntity, nodes.EntityDestroyer through
// driver.BodyWorld.Destroy) of an AI player's entities. The developers' architecture talk (GDC 2017, 00:45:12 to 00:46:01;
// stated, the client holds nothing on the server's frame) says an entity's destruction waits for the end of the frame, so a
// graph that destroys a body and then asks for that body's controller still finds it: a mission unit's 0x0E62 destroys its
// owner (n6) and then GetEntityController of its owner (n92), 8 s after the death (n9 -> n8 on the dead flag #478 -> n7) or
// 4 s while the master's #14603 is at least 9 (n88 -> n89); a hero body a wave made, 0x0D1D destroys its owner's possessor
// (n13) and then its owner (n12). The match keeps each destroy of the frame and carries them out, in the order asked, once
// the frame's graphs ran (Update).

// destroyLater is driver.BodyWorld.Destroy for a player's body script: the entity goes at the end of the frame.
func (m *Match) destroyLater(_, entity uint32) { m.destroying = append(m.destroying, entity) }

// carryOutDestroys carries out the frame's destroys. An AI player's body goes (takeBody); an AI player's own entity, the
// controller its body names (GetEntityController and GetPrimaryPossessorEntity answer it, controlOf), goes with all it holds
// (removeBot). A person's player entity and body are the connection's and are
// not taken away by a graph, nor are a bodyguard's, which respawns as a person does, nor the dead body of a bot a player made: the graphs of
// the tutorial's robots and the Shock-Tire destroy it 2 s after the death, before the bot's respawn, which then never came.
func (m *Match) carryOutDestroys() {
	destroying := m.destroying
	m.destroying = nil
	for _, entity := range destroying {
		for _, p := range m.players {
			if p.bot == nil || p.bot.pocket || p.gone {
				continue
			}
			if entity == p.entity {
				m.removeBot(p)
				break
			}
			if p.hasBody && entity == p.body {
				if p.bot.owner == nil || !m.combat.IsDead(p) {
					m.takeBody(p)
				}
				break
			}
		}
	}
}

// takeBody takes an AI player's body away: every client that has it is sent its destroy and its statescript stops. The
// player, its controller, stays until a graph destroys it too.
func (m *Match) takeBody(p *Player) {
	m.logf("%s's body %08X went: its graphs destroyed it", p.Describe(), p.body)
	m.destroyForOthers(p, p.body)
	m.stopBodyScript(p)
	p.hasBody = false
}
