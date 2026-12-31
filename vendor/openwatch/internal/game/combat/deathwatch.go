// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

// RespawnTimer is an arena whose rules change how long a death lasts (a custom game's Respawn Time Scalar).
type RespawnTimer interface {
	// RespawnSeconds is how long the victim's death lasts, of the seconds the mode gives it.
	RespawnSeconds(victim Combatant, seconds float64) float64
}

// BotRespawnTimer is an arena whose rules change how long a training bot lies dead (the Practice Range's Training Bot
// Respawn Time Scalar).
type BotRespawnTimer interface {
	// BotRespawnSeconds is how long a bot's death lasts, of BotRespawn.
	BotRespawnSeconds(seconds float64) float64
}

// DeathWatcher is an arena that is told of each player's death, once combat has dealt with it (the notices, the body's own
// "died", the respawn's turn): a game mode whose rules count the deaths wants to know (Team Deathmatch's score).
type DeathWatcher interface {
	// PlayerDied: victim died. killer is who did it: the victim itself when nobody else did.
	PlayerDied(killer, victim Combatant)
}

// DeathTeller is an arena told of every player's death as combat makes it, whoever asks for the respawn (DeathWatcher is
// not told when the controller's graph respawns the player): a custom game's Workshop rules (Player Died) want each one.
type DeathTeller interface {
	// Died: victim died; killer is who did it, the victim itself when nobody else did.
	Died(killer, victim Combatant)
}
