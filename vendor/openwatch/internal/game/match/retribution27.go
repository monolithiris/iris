// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import ()

// Round 27 (docs/RETRIBUTION.md): the units' plates, the ropes and zip lines ridden down, the assassin's leap, the teammate
// cards' portraits and the end screen's rows. Every piece here runs in a mission only (m.waves).

// The end screen's rows (item C; round 29 corrected round 27). DATA: the mission's leaderboard step (0x1272's list n37/n40:
// 0x14CC presents 0x631 End_of_Match_Retribution_Leaderboard, a LeaderboardControl bound to Items) is the presenter class
// STUStatescriptStateUXEndOfMatchLeaderboard with the view model STUStatescriptUXView, the same pair as the in-game board 0x1272 n33. Round 27 sent 25800, the
// post-game cards: its fields match the client's, but the client reads the list it fills
// (the ranked-summary system +0xC8/+0xD0) only in MatchRecap_FillCards and the card vote (the:
// every reader of the system's slot, 's 42 callers), the cards step 0x283 that the mission's list does not hold. So no
// 25800 is sent; the board's numbers are the players' board stats (component 64, round 7).

// missionCardAgain is when a viewer is sent another player's card again after his possession reached it in a mission (item A,
// live round 26: each client drew its teammate's card with a grey silhouette). A card is sent again cardAgainTicks after the
// player came into the world so that the team list is redrawn once the portraits are loaded; in a mission that is in the line-up,
// before anyone has a hero, so the portrait of the hero picked later was never drawn. INFERRED: that the redraw takes it.
func (m *Match) missionCardAgain(shown *shownController) {
	if m.waves != nil {
		shown.cardAgain.Set(m.tick + cardAgainTicks)
	}
}
