// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/archives"
	"openwatch/internal/game/heroselect"
)

// Round 47 (docs/RETRIBUTION.md): the movies' skip panel.

// skipPanel is the player's side of the skip vote of the movie that plays (the intro's or the ending comic's) for its
// controller frame: 0xF44 state 6 plays 0x1194, whose panel shows "HOLD SPACE TO SKIP" and an icon per voter (heroselect.SkipVote);
// nil when no movie plays or its vote is over. DATA: graph 1194, 1195, 13A6 (the movie holds 0x6AF and 0xA36). INFERRED: that
// the client's voter icons (n15, a FindEntities of its own) count the controllers whose #9831 is true.
func (m *Match) skipPanel(p *Player) *heroselect.SkipVote {
	if m.waves == nil || m.mode == nil || !p.canVoteSkip() {
		return nil
	}
	v := &m.waves.skip
	if v.movie == nil || v.done || v.movie != m.mode.Comp.Running(archives.MovieGraph) {
		return nil
	}
	press := v.holds[p]
	s := &heroselect.SkipVote{Voted: v.voted[p], Holding: press.at.IsSet() && !v.voted[p],
		Pressed: press.frame != 0, HoldFrame: press.frame, FrameMS: p.quanta / 1000}
	for _, o := range m.players {
		if o.canVoteSkip() {
			s.Votes = append(s.Votes, v.voted[o])
		}
	}
	return s
}
