// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
)

// TestTheMatchProgressionRowsEncodeAsTheSummaryReadsThem verifies 24304 level rows, level-up boxes (+0x18), and
// final experience/level (+0x48, +0x68) round-trip through the wire schema.
func TestTheMatchProgressionRowsEncodeAsTheSummaryReadsThem(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := &accounts.Profile{Level: 1, Experience: 1000}
	rows, levelUps := p.AddExperience(2700)
	boxes := p.AddBoxes(catalog.BoxTypes[0].ID, levelUps)
	msg := MatchProgression(p, rows, boxes, accounts.XPNotices{})
	body, err := schemas.Encode(msg.CRC, msg.ID, msg.Value)
	if err != nil {
		t.Fatal(err)
	}
	back, err := schemas.Decode(msg.CRC, msg.ID, body, true)
	if err != nil {
		t.Fatal(err)
	}
	block := back["+0x78"].(jamcodec.Message)
	got := block["+0x0"].([]any)
	if len(got) != 2 || jamcodec.UintAt(got[0].(jamcodec.Message), "+0x0") != 1500 ||
		jamcodec.UintAt(got[0].(jamcodec.Message), "+0x8") != 500 || jamcodec.UintAt(got[1].(jamcodec.Message), "+0x18") != 2 {
		t.Fatalf("rows %v", got)
	}
	if n := len(block["+0x18"].([]any)); n != 1 {
		t.Fatalf("%d boxes, want 1 for one level-up", n)
	}
	if jamcodec.UintAt(block, "+0x48") != 2200 || jamcodec.UintAt(block, "+0x68") != 2 {
		t.Fatalf("experience %v level %v", block["+0x48"], block["+0x68"])
	}
}

// TestTheFirstWinGainRowCarriesItsStringLabel verifies 24304 +0x30 {label string GUID, amount} rows encode the
// first-win-of-the-day label GUID and XP amount cleanly.
func TestTheFirstWinGainRowCarriesItsStringLabel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := &accounts.Profile{Level: 3, Experience: 0}
	rows, _ := p.AddExperience(accounts.XPFirstWin)
	msg := MatchProgression(p, rows, nil, accounts.XPNotices{}, Gain{Label: guidname.TextFirstWinLabel, Amount: accounts.XPFirstWin})
	body, err := schemas.Encode(msg.CRC, msg.ID, msg.Value)
	if err != nil {
		t.Fatal(err)
	}
	back, err := schemas.Decode(msg.CRC, msg.ID, body, true)
	if err != nil {
		t.Fatal(err)
	}
	gains := back["+0x78"].(jamcodec.Message)["+0x30"].([]any)
	if len(gains) != 1 || jamcodec.UintAt(gains[0].(jamcodec.Message), "+0x0") != guidname.TextFirstWinLabel ||
		jamcodec.UintAt(gains[0].(jamcodec.Message), "+0x8") != uint64(accounts.XPFirstWin) {
		t.Fatalf("gains %v, want one row 07C/4563 = %d", gains, accounts.XPFirstWin)
	}
}

// Summary notice flags live at +0x70 (Happy Hour), +0x71 (group bonus), and +0x72 (custom-game daily limit).
func TestTheXPNoticesEncodeAtTheOffsetsTheSummaryReads(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := &accounts.Profile{Level: 3}
	rows, _ := p.AddExperience(100)
	for _, c := range []struct {
		n    accounts.XPNotices
		want [3]bool
	}{{accounts.XPNotices{HappyHour: true}, [3]bool{true, false, false}}, {accounts.XPNotices{Group: true}, [3]bool{false, true, false}},
		{accounts.XPNotices{CustomLimit: true}, [3]bool{false, false, true}}} {
		msg := MatchProgression(p, rows, nil, c.n)
		body, err := schemas.Encode(msg.CRC, msg.ID, msg.Value)
		if err != nil {
			t.Fatal(err)
		}
		back, err := schemas.Decode(msg.CRC, msg.ID, body, true)
		if err != nil {
			t.Fatal(err)
		}
		b := back["+0x78"].(jamcodec.Message)
		got := [3]bool{b["+0x70"] == true, b["+0x71"] == true, b["+0x72"] == true}
		if got != c.want {
			t.Fatalf("%+v: +0x70..72 = %v (%v %v %v), want %v", c.n, got, b["+0x70"], b["+0x71"], b["+0x72"], c.want)
		}
	}
}

func TestTheLeaverMeterCarriesTheProfilesLeaveHistory(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := &accounts.Profile{}
	p.RecordMatch(true)
	p.RecordMatch(false)
	p.RecordMatch(true)
	body, err := schemas.Encode(jamgroups.Lobby, 20813, LeaverMeter(p))
	if err != nil {
		t.Fatal(err)
	}
	back, err := schemas.Decode(jamgroups.Lobby, 20813, body, true)
	if err != nil {
		t.Fatal(err)
	}
	// Verify leave bitmask (+0x78), window size (+0x80), and penalty/warn thresholds (+0x88, +0x90).
	if bits, _ := jamcodec.Uint(back["+0x78"]); bits != 0b101 {
		t.Fatalf("+0x78 = %v, want the left games 0b101", back["+0x78"])
	}
	if w, _ := jamcodec.Uint(back["+0x80"]); w != accounts.LeaverWindow {
		t.Fatalf("+0x80 = %v, want the window %d", back["+0x80"], accounts.LeaverWindow)
	}
	if back["+0x88"] != accounts.LeaverPenaltyRate || back["+0x90"] != accounts.LeaverWarnRate {
		t.Fatalf("rates %v %v", back["+0x88"], back["+0x90"])
	}
}

func TestXPMultiplierScalesGainAndSetsHappyHourFlag(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "data", "schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}

	c := &Content{}
	defer c.SetXPMultiplier(1.0)

	if got := c.XPMultiplier(); got != 1.0 {
		t.Fatalf("default XPMultiplier = %v, want 1.0", got)
	}
	if got := c.SetXPMultiplier(25.0); got != MaxXPMultiplier {
		t.Fatalf("clamped high XPMultiplier = %v, want %v", got, MaxXPMultiplier)
	}
	if got := c.SetXPMultiplier(0.1); got != MinXPMultiplier {
		t.Fatalf("clamped low XPMultiplier = %v, want %v", got, MinXPMultiplier)
	}

	// Sub-1x scales down without setting HappyHour.
	gain, notices := c.ApplyXPMultiplier(1000, accounts.XPNotices{})
	if gain != 500 || notices.HappyHour {
		t.Fatalf("0.5x ApplyXPMultiplier = (%d, %+v), want (500, HappyHour=false)", gain, notices)
	}

	// >1x scales up and sets native Happy Hour (+0x70 in 24304).
	c.SetXPMultiplier(2.0)
	gain, notices = c.ApplyXPMultiplier(1250, accounts.XPNotices{Group: true})
	if gain != 2500 || !notices.HappyHour || !notices.Group {
		t.Fatalf("2x ApplyXPMultiplier = (%d, %+v), want (2500, HappyHour=true, Group=true)", gain, notices)
	}

	p := &accounts.Profile{Level: 3}
	rows, _ := p.AddExperience(gain)
	msg := c.MatchProgression(p, rows, nil, accounts.XPNotices{})
	body, err := schemas.Encode(msg.CRC, msg.ID, msg.Value)
	if err != nil {
		t.Fatal(err)
	}
	back, err := schemas.Decode(msg.CRC, msg.ID, body, true)
	if err != nil {
		t.Fatal(err)
	}
	block := back["+0x78"].(jamcodec.Message)
	if block["+0x70"] != true {
		t.Fatalf("24304 +0x70 (HappyHour) = %v, want true when XPMultiplier > 1.0", block["+0x70"])
	}
}
