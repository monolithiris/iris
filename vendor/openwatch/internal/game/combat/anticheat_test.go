// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/roles"
)

type aimProbePlayer struct {
	*told
	team   int
	feet   Vec
	bodyID uint64
	mv     *mover.Mover
}

func (p *aimProbePlayer) Team() int               { return p.team }
func (p *aimProbePlayer) HasBody() bool           { return true }
func (p *aimProbePlayer) Spawned() bool           { return true }
func (p *aimProbePlayer) HasClient() bool         { return true }
func (p *aimProbePlayer) Crouched() bool          { return false }
func (p *aimProbePlayer) Feet() Vec               { return p.feet }
func (p *aimProbePlayer) BodyGUID() uint64        { return p.bodyID }
func (p *aimProbePlayer) Quanta() int             { return 16000 }
func (p *aimProbePlayer) Pools() [3]float64       { return [3]float64{200, 0, 0} }
func (p *aimProbePlayer) BodyMover() *mover.Mover { return p.mv }

type aimProbeArena struct {
	Arena
	players []Combatant
}

func (a *aimProbeArena) Combatants() []Combatant { return a.players }
func (a *aimProbeArena) Bots() []*bots.Bot       { return nil }
func (a *aimProbeArena) FreeForAll() bool        { return false }
func (a *aimProbeArena) Collision() Collision    { return nil }

func testCombatMover() *mover.Mover {
	ms := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	data := ms.Default()
	data.Eye = 1.55
	return ms.New([3]float64{}, 0, nil, data, 0)
}

// TestCombatCommandClampsClickPitchAndFeedsAimToAimstat verifies that:
// 1. Combat.Command clamps out-of-range ClickPitch to +-89 degrees.
// 2. probeAim inspects command.Aim() (ClickYaw/ClickPitch when HasClick is set) rather than raw
// command.Yaw/Pitch, so silent-aim click shots cannot bypass aimstat PressesOn / PSilent detection.
func TestCombatCommandClampsClickPitchAndFeedsAimToAimstat(t *testing.T) {
	t.Parallel()
	shooter := &aimProbePlayer{told: newTold(0, 0x101), team: 0, feet: Vec{0, 0, 0}, mv: testCombatMover()}
	// Enemy directly at +X (yaw = +90 deg = 16384 units, pitch = 0).
	enemy := &aimProbePlayer{told: newTold(1, 0x102), team: 1, feet: Vec{20, 0, 0}}
	arena := &aimProbeArena{players: []Combatant{shooter, enemy}}
	c := &Combat{
		cfg:    Config{Arena: arena},
		tick:   100,
		vitals: map[uint32]*Vitals{enemy.Body(): NewVitals(enemy.Body(), 200, 0, 0)},
		aimTargets: []Target{{
			Entity: enemy.Body(), Team: enemy.Team(), Player: enemy,
			Feet: enemy.Feet(), Height: 1.8, Radius: 0.45, Eye: 1.6,
		}},
		aimTick: 100,
	}

	// Verify ClampCommand through Combat.clampCommandAim clamps ClickPitch > 89 deg.
	clamped := c.clampCommandAim(shooter, commands.Command{
		Frame: 100, Yaw: 0, Pitch: 25000, HasClick: true, ClickYaw: 16384, ClickPitch: 25000,
	})
	if clamped.Pitch != 16202 || clamped.ClickPitch != 16202 {
		t.Fatalf("clampCommandAim did not clamp Pitch/ClickPitch to 16202 (+89 deg): got Pitch=%d ClickPitch=%d",
			clamped.Pitch, clamped.ClickPitch)
	}

	// Feed a sequence where camera view stays at Yaw=0 (+Z), while HasClick snaps to Yaw=16384 (+X, right on enemy).
	frame := uint32(1000)
	for range 4 {
		// Idle view facing +Z (90 deg away from enemy).
		c.Command(shooter, commands.Command{Frame: frame, Yaw: 0, Pitch: 0, Subframe: commands.NoSubframe})
		frame++
		// Silent-aim click shot facing +X (directly on enemy), camera still at +Z.
		c.Command(shooter, commands.Command{
			Frame: frame, Yaw: 0, Pitch: 0,
			Buttons: commands.Fire | 0x10000, Subframe: 128,
			HasClick: true, ClickYaw: 16384, ClickPitch: 0,
		})
		frame++
		// Release fire back at +Z.
		c.Command(shooter, commands.Command{Frame: frame, Yaw: 0, Pitch: 0, Subframe: commands.NoSubframe})
		frame++
	}

	summaries := c.AimSummaries()
	if len(summaries) != 1 {
		t.Fatalf("got %d aim summaries, want 1", len(summaries))
	}
	s := summaries[0]
	if s.PressesOn != 4 {
		t.Errorf("PressesOn = %d, want 4 (probeAim must inspect command.Aim() so click shots cannot bypass)", s.PressesOn)
	}
	if s.PSilent != 4 {
		t.Errorf("PSilent = %d, want 4", s.PSilent)
	}
	if !s.Review || !strings.Contains(strings.Join(s.Flags, ";"), "psilent:") {
		t.Errorf("expected psilent review flag, got Review=%v Flags=%v", s.Review, s.Flags)
	}
}

func TestClampCommandAimRespectsViewLockAndSteer(t *testing.T) {
	t.Parallel()
	mv := testCombatMover()
	rad := math.Pi / 180
	mv.TrackViewLock(&mover.ViewLock{
		Yaw: 0, YawLow: -10 * rad, YawHigh: 10 * rad, PitchLow: -5 * rad, PitchHigh: 5 * rad,
	}, 49)

	shooter := &aimProbePlayer{told: newTold(0, 0x201), team: 0, mv: mv}
	c := &Combat{}
	got := c.clampCommandAim(shooter, commands.Command{
		Frame: 50, Yaw: 0, Pitch: 0, HasClick: true, ClickYaw: 16384, ClickPitch: 8192,
	})
	if math.Abs(float64(got.ClickYaw))*360.0/65536.0 > 10.1 || math.Abs(float64(got.ClickPitch))*360.0/65536.0 > 5.1 {
		t.Fatalf("ViewLock did not clamp ClickAim through Combat: got (%d, %d)", got.ClickYaw, got.ClickPitch)
	}

	// Bare mover (nil rules) still safely clamps ClickPitch to +-89 degrees.
	bare := &aimProbePlayer{told: newTold(1, 0x202), team: 0, mv: &mover.Mover{}}
	gotBare := c.clampCommandAim(bare, commands.Command{
		Frame: 50, Yaw: 0, Pitch: -30000, HasClick: true, ClickYaw: 0, ClickPitch: -30000,
	})
	if gotBare.ClickPitch != -16202 || gotBare.Pitch != -16202 {
		t.Fatalf("bare mover clamp: got Pitch=%d ClickPitch=%d, want -16202", gotBare.Pitch, gotBare.ClickPitch)
	}
}
