// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

type nl5PlayersHost struct {
	Host
	players []uint32
}

func (h nl5PlayersHost) Players() []uint32 { return h.players }

// nl5 census: a map object's graph reads every player of the match (STUConfigVarGameParticipantsList; the gallery 265F n25 targets them, pr/kr
// goldens asked null before) as the mode's world answers it: the players' entities in the order they joined.
func TestAMapObjectWorldAnswersEveryPlayer(t *testing.T) {
	t.Parallel()
	w := &world{r: &Runner{host: nl5PlayersHost{players: []uint32{0xA0000100, 0xA0000200}}}}
	got, _ := w.Native(expr.Config{"$": stuname.STUConfigVarGameParticipantsList}, nil).(expr.Array)
	if len(got) != 2 || expr.ToEntity(got[1]) != 0xA0000200 {
		t.Errorf("every player = %v, want [A0000100 A0000200]", got)
	}
}
