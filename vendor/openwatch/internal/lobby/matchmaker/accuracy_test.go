// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"testing"
	"time"

	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
)

// quickPlayWaits are role cards in 56200's order: flex 40 s, tank 90 s, support 150 s, damage 600 s (300 s with a pass).
var quickPlayWaits = []content.RoleWait{{Role: 0, Seconds: 40}, {Role: guidname.IdentifierTank, Seconds: 90},
	{Role: guidname.IdentifierSupport, Seconds: 150}, {Role: guidname.IdentifierDamage, Seconds: 600, WithPass: 300}}

// Catches: a player judged against a card they did not look at. One role reads its own card (its pass wait with a pass
// spent), two roles the shorter of the two, none or every role the flex card.
func TestTheShownWaitIsTheCardOfThePicks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		picks      []int
		pass       bool
		pick, want int
	}{
		{[]int{1}, false, 1, 600},
		{[]int{1}, true, 1, 300},
		{[]int{2}, false, 2, 90},
		{[]int{1, 3}, false, anyRoleWait, 150},
		{[]int{1, 2, 3}, false, anyRoleWait, 40},
		{nil, false, anyRoleWait, 40},
	} {
		if pick, got := shownFor(quickPlayWaits, c.picks, c.pass); pick != c.pick || got != c.want {
			t.Errorf("picks %v pass %v: %s %d s, want %s %d s", c.picks, c.pass, roleName(pick), got, roleName(c.pick), c.want)
		}
	}
}

// Catches: a promise judged by the wrong band. The client draws 30 s as "< 1 MIN" and 150 s as "< 3 MINS"; past its
// 20 minutes it draws "> 20 MINS".
func TestAWaitKeepsThePromiseOfItsMinute(t *testing.T) {
	t.Parallel()
	over := content.CapRoleWaitSeconds(1 << 30)
	for _, c := range []struct {
		shown, waited int
		want          bool
	}{{30, 59, true}, {30, 60, false}, {150, 10, true}, {150, 179, true}, {150, 180, false}, {over, 1300, true}, {over, 600, false}} {
		if got := kept(c.shown, c.waited); got != c.want {
			t.Errorf("shown %d s, waited %d s: kept %v, want %v", c.shown, c.waited, got, c.want)
		}
	}
}

// Catches: medians over the wrong players. Three damage players shown 60 s wait 30, 90 and 300 s, one shown nothing
// waits 500 s, and a day-old one is dropped: medians over the three, the one without a wait counted apart.
func TestQueueAccuracyIsTheMedianOfRecentPlayers(t *testing.T) {
	t.Parallel()
	now := time.Unix(1e9, 0)
	m := &Matchmaker{Now: func() time.Time { return now }, env: quietEnv{}}
	card := uint64(guidname.CardQuickPlay)
	shown := []content.RoleWait{{}, {}, {}, {Role: guidname.IdentifierDamage, Seconds: 60}}
	at := func(ago time.Duration) float64 { return float64(now.Add(-ago).UnixNano()) / 1e9 }
	now = now.Add(-25 * time.Hour)
	m.noteAccuracy(card, shown, []int{1}, at(10*time.Second), false) // dropped by tomorrow
	now = now.Add(25 * time.Hour)
	for _, waited := range []time.Duration{30 * time.Second, 90 * time.Second, 300 * time.Second} {
		m.noteAccuracy(card, shown, []int{1}, at(waited), false)
	}
	m.noteAccuracy(card, make([]content.RoleWait, 4), []int{1}, at(500*time.Second), false)
	rows := m.QueueAccuracy()
	if len(rows) != 1 {
		t.Fatalf("rows %+v, want one", rows)
	}
	r := rows[0]
	if r.Players != 3 || r.NoEstimate != 1 || r.Shown != 60 || r.Waited != 90 || r.Bias != 30 || r.Error != 30 {
		t.Errorf("row %+v, want 3 players, 1 without a wait, shown 60, waited 90, bias +30, error 30", r)
	}
	if r.Kept < 0.66 || r.Kept > 0.67 {
		t.Errorf("kept %.2f, want 2 of 3 (60 s reads \"< 2 MINS\": 30 and 90 s keep it)", r.Kept)
	}
}
