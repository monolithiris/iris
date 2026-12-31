// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

const (
	tracerEmote uint64 = guidname.UnlockEmoteTracerHeroic // one of Tracer's unlocks in the data
	optionEmote uint64 = guidname.SlotEmoteUp             // the emote slot at the top of the wheel
)

// press sends a choice of the wheel as the client does (21608), then lets the players' commands run for seconds.
func press(s *scene, p *Player, option uint64, targeted bool, seconds float64) {
	s.a.m.WheelChoice(p, jamcodec.Message{"+0x78": option, "+0x80": targeted, "+0x84": jamcodec.Message{"+0x0": uint32(0)}})
	var actors []actor
	for _, q := range s.order {
		actors = append(actors, actor{q, steady(input{})})
	}
	s.drive(seconds, actors...)
}

// instanceOf is the first instance of a graph on the player's body, nil for none.
func instanceOf(p *Player, index int) *runtime.Instance {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == index {
			return inst
		}
	}
	return nil
}

// wheelScene is two allies playing Tracer on the Practice Range; any warning of the match fails the test.
func wheelScene(t *testing.T) *scene {
	t.Helper()
	return newSceneTuned(t, [2]int{3, 3}, func(d *Deps) { d.Log = warnLog{t} },
		sceneHero{"Alpha", guidname.HeroTracer, 0}, sceneHero{"Bravo", guidname.HeroTracer, 0})
}

// warnLog fails the test on any warning of the match: a body statescript that fails is turned off with one.
type warnLog struct{ t *testing.T }

func (l warnLog) Infof(string, ...any) {}
func (l warnLog) Warnf(format string, args ...any) {
	l.t.Errorf("the match warned: %s", fmt.Sprintf(format, args...))
}

// STUConfigVarGetEquippedEmoteAnimBlendTreeSet is the equipped emote's blend-tree set, not the emote unlock: the client's evaluator (0xCE18E0) answers
// the unlock's m_emoteBlendTreeSet (+0x108), and the graphs agree: 0x19
// n78 compares its answer with the blend-tree set 0x004...69C (the m_emoteBlendTreeSet of emote unlock 0x744 in the
// install), and 0x23A n61 puts it in the synced variable 0x22CC that the ApplyBlendSet state n60 (STUStatescriptStateSetOverrideAnimBlendTreeSet) applies.
// Tracer's emote 0x025...908 names the blend-tree set 0x637 (000000000637.021 in the install's 0A5 record).
//
// Catches: an emote played with the wrong animation set.
// Oracle: client 0xce18e0 (ConfigVar_DF7C7C63_EmoteBlendTreeSet), found, and the emote unlock in the install.
func TestAnEmotesBlendSetIsItsUnlocksBlendTreeSet(t *testing.T) {
	t.Parallel()
	const blendTreeSet uint64 = guidname.SetEmoteTracerHeroic
	s := wheelScene(t)
	alpha := s.order[0]
	alpha.cosmetics = map[uint64]gamehost.Cosmetics{guidname.HeroTracer: {Emotes: []uint64{tracerEmote}}}
	press(s, alpha, optionEmote, false, 0.8)
	inst := instanceOf(alpha, 0x023A)
	if inst == nil {
		t.Fatal("the emote press did not play 0x23A")
	}
	v := inst.FindVar(expr.InstanceScope, 0x22CC, false)
	if v == nil {
		t.Fatal("0x23A has no variable 0x22CC")
	}
	if got := v.Value(); !expr.Same(got, expr.Asset{GUID: blendTreeSet}) {
		t.Errorf("0x23A's blend set (0x22CC, synced, applied by n60): %v, want the unlock's blend-tree set %016X", got, blendTreeSet)
	}
}

// The emote's movement state multiplies the throttles by #2101, which only its looping branch writes (0x23A n42, n43). A plain
// emote leaves it unset, and the client reads that as 0 (LIVE 2026-11-07: the state keeps forward 0 while the key is held, and
// its velocity is the server's last less one friction step), so the server must hold the hero too or every walking frame mismatches.
func TestAnEmoteHoldsTheHeroAsTheClientDoes(t *testing.T) {
	s := wheelScene(t)
	p := s.order[0]
	p.cosmetics = map[uint64]gamehost.Cosmetics{guidname.HeroTracer: {Emotes: []uint64{tracerEmote}}}
	press(s, p, optionEmote, false, 1.0)
	if instanceOf(p, 0x023A) == nil {
		t.Fatal("the emote did not start")
	}
	for range 5 {
		s.drive(0.016, actor{p, steady(input{forward: 127})})
	}
	if got := p.mover.Throttles(); got != [2]int{} {
		t.Fatalf("throttles %v under the emote, want the client's 0", got)
	}
	if p.mover.Velocity != [3]float64{} {
		t.Fatalf("velocity %v under the emote, want none", p.mover.Velocity)
	}
}
