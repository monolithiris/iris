// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"cmp"
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/comms"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// The hero sweep (OPENWATCH_SWEEP=1): every playable hero alone on the Practice Range presses every input it has in turn
// (fire, secondary fire, abilities 1 and 2, melee, interact, reload, jump, crouch, the ultimate with its charge filled by the
// test command, fire after it and the ultimate again: D.Va's self-destruct, then her pilot's call of the mech), then walks
// off a drop of the map to die and respawn when the map has one. Every frame its game takes is judged by the end-to-end rules
// (report.check: frame_readable, component_not_in_definition, movement_without_mover ...) and by the stock create reader's
// refusals (stockcheck.Checker.CheckHead: missing definition, movement block without component 28, placeable index),
// the world setup handler's (stockcheck.CheckWorldSetup on every 20300), the server log's warnings (clean_log; ParentRule
// ones as parent_rule) and the game still being in the match (connected: the run ends without error, no 20304 leave, no
// "dropping the game"). Each failure goes to the input whose window holds its tick. Nothing fails the test: the matrix is
// the result (heroes.csv and summary.txt under OPENWATCH_SWEEP_OUT, default the report dir's sweep).
//
// OPENWATCH_SWEEP_HEROES=a,b limits the heroes (a part of the name); OPENWATCH_SWEEP_PAR is the matches at once (3).

// sweepWindow is one input's window of the run, in ticks, with the server log's lines in it.
type sweepWindow struct {
	input        string
	from, to     int
	logFrom      int
	logTo        int
	skipped      string // why the input was not pressed (a death with no drop to walk to)
	failures     []sweepFailure
	ultimateNote string
}

type sweepFailure struct{ rule, detail string }

type sweepRun struct {
	hero    catalog.GameHero
	windows []*sweepWindow
	report  *report
	// frames and creates are how many world frames the game took and how many creates the stock reader check saw.
	frames, creates int
}

var tickPattern = regexp.MustCompile(`tick (\d+)`)

func TestSweepHeroes(t *testing.T) {
	if os.Getenv("OPENWATCH_SWEEP") == "" {
		t.Skip("the hero sweep runs with OPENWATCH_SWEEP=1")
	}
	s := load(t)
	wear := defaultCosmetics(t)
	defer startStateCov(t)()
	defs := newDefinitions(t, s)
	checker := stockcheck.New(gamedatatest.Graphs(t), gamedatatest.Source(t).OfType(0x400))
	checker.Placeables = stockcheck.NewPlaceables(gamedatatest.Source(t))
	heroes := s.deps.Heroes.All()
	if only := os.Getenv("OPENWATCH_SWEEP_HEROES"); only != "" {
		heroes = slices.DeleteFunc(heroes, func(h catalog.GameHero) bool {
			for _, part := range strings.Split(only, ",") {
				if part != "" && strings.Contains(strings.ToLower(h.Name), strings.ToLower(part)) {
					return false
				}
			}
			return true
		})
	}
	par := 3
	if n, err := strconv.Atoi(os.Getenv("OPENWATCH_SWEEP_PAR")); err == nil && n > 0 {
		par = n
	}
	pr := catalog.PracticeRange
	practice := hosted{spec: gamehost.MapSpec{MapGUID: pr.MapGUID, ModeGUID: pr.ModeGUID, ModeName: pr.ModeName, TeamSizes: pr.TeamSizes, Practice: true}, name: "Practice Range"}
	runs := make([]*sweepRun, len(heroes))
	slots := make(chan struct{}, par)
	var wg sync.WaitGroup
	for i, h := range heroes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			hr := practice
			hr.name = "Practice Range, sweep " + h.Name
			r := &run{hosted: hr, s: s, wear: wear}
			sr := &sweepRun{hero: h}
			var err error
			func() {
				defer func() {
					if p := recover(); p != nil {
						err = fmt.Errorf("the run panicked: %v", p)
					}
				}()
				if err = r.begin(1); err == nil {
					err = r.playSweep(sr)
				}
				if r.srv != nil {
					r.srv.EndRecordings()
				}
			}()
			sr.report = &report{run: r, err: err}
			runs[i] = sr
		}()
	}
	wg.Wait()
	for _, sr := range runs {
		sr.report.check(defs) // one at a time: the install is read here
		sr.judge(checker)
	}
	out := os.Getenv("OPENWATCH_SWEEP_OUT")
	if out == "" {
		out = filepath.Join(reportDir(t), "sweep")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("OPENWATCH_SWEEP_LOGS"); dir != "" { // sc10: each hero's notes and server log, to read a window's cause
		_ = os.MkdirAll(dir, 0o755)
		for _, sr := range runs {
			r := sr.report.run
			r.log.mu.Lock()
			text := strings.Join(r.done, "\n") + "\n----\n" + strings.Join(r.log.lines, "\n")
			r.log.mu.Unlock()
			_ = os.WriteFile(filepath.Join(dir, sr.hero.Name+".log"), []byte(text), 0o644)
		}
	}
	summary := writeSweep(t, out, runs)
	t.Logf("sweep: %s\n%s", out, summary)
}

// pickGUID is pick by the hero's GUID (two heroes may share a part of their names).
func (r *run) pickGUID(g *game, h catalog.GameHero) {
	bag := heroselect.PickBag(h.GUID)
	err := g.queue(messages.GameMessageID, g.pickMessage(bag))
	if r.pickedAt == nil {
		r.pickedAt = map[*game]int{}
	}
	r.pickedAt[g] = r.tick
	r.picks = append(r.picks, heroPick{g, h.Name, r.tick})
	r.note("%s picks %s (%v)", g.name, h.Name, err)
}

func (r *run) logLen() int {
	r.log.mu.Lock()
	defer r.log.mu.Unlock()
	return len(r.log.lines)
}

// playSweep is the sweep's script for one hero (TestSweepHeroes).
func (r *run) playSweep(sr *sweepRun) error {
	g := r.games[0]
	if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
		return err
	}
	ticks := func(s float64) int { return int(math.Round(s / server.TickSeconds)) }
	setup := &sweepWindow{input: "setup", from: 0, logFrom: 0}
	sr.windows = append(sr.windows, setup)
	if err := r.until(1); err != nil {
		return err
	}
	g.sending = true
	r.pickGUID(g, sr.hero)
	if err := r.until(5); err != nil {
		return err
	}
	setup.to, setup.logTo = r.tick, r.logLen()
	step := func(input string, do func(w *sweepWindow), seconds float64) error {
		w := &sweepWindow{input: input, from: r.tick, logFrom: r.logLen()}
		sr.windows = append(sr.windows, w)
		do(w)
		err := r.until(r.seconds() + seconds)
		w.to, w.logTo = r.tick, r.logLen()
		return err
	}
	press := func(bits int, hold float64, what string) func(*sweepWindow) {
		return func(*sweepWindow) { r.press(g, bits, max(2, ticks(hold)), what) }
	}
	ult := func(w *sweepWindow) {
		u, err := call(r, func(ctx context.Context) (gamehost.Ultimate, error) { return r.srv.FillUltimate(ctx, g.account, 1) })
		r.note("%s's ultimate filled: %+v %v", g.name, u, err)
		if err != nil {
			w.ultimateNote = "fill refused: " + err.Error()
		}
		r.press(g, ultimate, 2, "the ultimate")
	}
	if sr.hero.Name == "D.Va" {
		return r.dvaRoute(sr, step, press, ult)
	}
	// The targets (rs2): an ally bot spawned with the hero turned sweepAllyYaw to the side and an enemy straight ahead
	// (botSpot: BotDistance in front), so that hits, target status graphs and ally-aimed abilities have a body to act on.
	base := g.command.Yaw
	turn := func(yaw, pitch int) {
		g.command.Yaw, g.command.Pitch = yaw, pitch
		_ = r.until(r.seconds() + 0.3)
	}
	targets := func(w *sweepWindow) {
		n, err := call(r, func(ctx context.Context) (int, error) { return r.srv.RemoveBots(ctx, g.account) })
		r.note("%s's bots removed: %d %v", g.name, n, err)
		hero := sweepTargetHero(r.s.deps.Spawnable, sr.hero)
		spawn := func(team gamehost.BotTeam, name string) error {
			b, err := call(r, func(ctx context.Context) (gamehost.Bot, error) {
				return r.srv.SpawnBot(ctx, g.account, hero.GUID, gamehost.BotOptions{Team: team})
			})
			r.note("%s's %s bot (%s): %+v %v", g.name, name, hero.Name, b, err)
			return err
		}
		// An enemy bot is refused in the player's spawn room (inHostileRoom) or before a wall (ErrNoRoom): the hero strolls out
		// (bodies_test stroll) and tries again each second, at most 12 s.
		mode := r.spec.ModeGUID
		world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
		err = spawn(gamehost.BotEnemy, "enemy")
		for until := r.seconds() + 12; err != nil && r.seconds() < until; {
			for next := r.seconds() + 1; r.seconds() < next; {
				r.stroll(world)
				if r.step() != nil {
					break
				}
			}
			g.command.Forward, g.command.Right = 0, 0
			_ = r.until(r.seconds() + 0.2)
			err = spawn(gamehost.BotEnemy, "enemy")
		}
		g.command.Forward, g.command.Right = 0, 0
		base = g.command.Yaw
		note := "bots " + hero.Name
		if err != nil {
			note += "; enemy bot refused: " + err.Error()
		}
		turn(base+sweepAllyYaw, 0)
		if err := spawn(gamehost.BotSelf, "ally"); err != nil {
			note += "; ally bot refused: " + err.Error()
		}
		turn(base, 0)
		w.ultimateNote = strings.TrimSpace(w.ultimateNote + " " + note)
	}
	hold := func(bits int, what string) func(*sweepWindow) {
		return press(bits, sweepHold, what+" (held, released)")
	}
	// twice is a two-stage press: the button, a second of the first stage, the button again, then fire to confirm a placement.
	twice := func(bits int, what string, pitch int) func(*sweepWindow) {
		return func(*sweepWindow) {
			if pitch != 0 {
				turn(base, pitch)
			}
			r.press(g, bits, 2, what)
			_ = r.until(r.seconds() + 1)
			r.press(g, bits, 2, what+" again")
			_ = r.until(r.seconds() + 0.6)
			r.press(g, fire, 2, "fire to confirm")
			_ = r.until(r.seconds() + 0.6)
			if pitch != 0 {
				turn(base, 0)
			}
		}
	}
	atAlly := func(bits int, ticksHeld float64, what string) func(*sweepWindow) {
		return func(*sweepWindow) {
			turn(base+sweepAllyYaw, 0)
			r.press(g, bits, max(2, ticks(ticksHeld)), what+" at the ally")
			_ = r.until(r.seconds() + ticksHeld + 1)
			turn(base, 0)
		}
	}
	script := []struct {
		input   string
		do      func(*sweepWindow)
		seconds float64
	}{
		{"targets", targets, 1},
		{"primary", press(fire, 1.5, "fire (held)"), 3},
		{"secondary", press(secondary, 1.5, "secondary fire (held)"), 3},
		{"ability1", press(shift, 0, "ability 1"), 3},
		{"ability2", press(ability2, 0, "ability 2"), 3},
		{"melee", press(buttonMelee, 0, "melee"), 1.5},
		{"interact", press(buttonInteract, 0, "interact"), 1.5},
		{"reload", press(buttonReload, 0, "reload"), 2},
		{"jump", press(jump, 0, "jump"), 1.5},
		{"crouch", press(buttonCrouch, 1, "crouch (held)"), 1.5},
		{"ability1_hold", hold(shift, "ability 1"), 3},
		{"ability2_hold", hold(ability2, "ability 2"), 3},
		{"ally_primary", atAlly(fire, 1.5, "fire (held)"), 0.5},
		{"ally_secondary", atAlly(secondary, 1.5, "secondary fire (held)"), 0.5},
		{"ability1_second", twice(shift, "ability 1", 0), 1},
		{"ability2_second", twice(ability2, "ability 2", 0), 1},
		{"targets_again", targets, 1},
		// sc10: the ultimate cancelled by secondary fire while it is on (first, from a fresh ultimate: Cassidy's Deadeye: the channel's transition and the
		// secondary press are the two ways into the join 0x22F pos 8, which checkJoins judges).
		{"ultimate_secondary", func(w *sweepWindow) {
			ult(w)
			_ = r.until(r.seconds() + 1.5)
			r.press(g, secondary, 2, "secondary fire during the ultimate")
		}, 3},
		{"ultimate", ult, 6},
		{"primary_after_ult", press(fire, 1.5, "fire after the ultimate (held)"), 3},
		{"ultimate_again", ult, 6},
		{"ability1_floor", twice(shift, "ability 1 at the floor", sweepFloorPitch), 1},
		{"ability2_floor", twice(ability2, "ability 2 at the floor", sweepFloorPitch), 1},
		{"ally_ability1", atAlly(shift, 0, "ability 1"), 1},
		{"ally_ability2", atAlly(ability2, 0, "ability 2"), 1},
	}
	for _, option := range sweepWheelOptions() {
		choose := func(*sweepWindow) {
			err := g.queue(messages.WheelChoiceID, jamcodec.Message{"+0x78": option, "+0x80": false, "+0x84": jamcodec.Message{"+0x0": uint32(0)}})
			r.note("%s chooses wheel option %016X: %v", g.name, option, err)
		}
		script = append(script, struct {
			input   string
			do      func(*sweepWindow)
			seconds float64
		}{fmt.Sprintf("wheel:%X", option&0xFFFF), choose, sweepWheelGap})
	}
	for _, s := range script {
		if err := step(s.input, s.do, s.seconds); err != nil {
			return err
		}
	}
	if err := r.sweepDeath(sr); err != nil {
		return err
	}
	// The kills with an enemy hero (sc8): the enemy bot kills the hero, then (after the respawn) the hero kills the enemy bot (server.BotKiller:
	// combat.Kill with the killer, the damage path's instakill), so the died message names an enemy hero (0x5AC n1's killer
	// filters), the kill notices, elimination and kill feed run and the hero's death chain (0x14B1) follows a real kill.
	trade := func(playerDies bool, what string) func(*sweepWindow) {
		return func(w *sweepWindow) {
			kill := func() error {
				_, err := call(r, func(ctx context.Context) (struct{}, error) {
					return struct{}{}, r.srv.KillWithEnemyBot(ctx, g.account, playerDies)
				})
				r.note("%s: %s by the test command: %v", g.name, what, err)
				return err
			}
			err := kill()
			if err != nil && strings.Contains(err.Error(), "no living enemy hero bot") {
				// sc10: the hero's own deployables (Symmetra's sentry turrets) may have killed the enemy bot since it was put:
				// a new one, killed at once.
				targets(w)
				err = kill()
			}
			if err != nil {
				w.skipped = what + " refused: " + err.Error()
			}
		}
	}
	// The resurrect (sc10): an allied Mercy bot raises the hero after an enemy hero kills it, by her Resurrect (ability 2,
	// graph 0xCA n56 -> n114 -> n25 sends 0x686 to the mode graph 0xC8E, which sends 0x6B, so 0x1C7 n34 begins 0xCB on the
	// raised hero), the press held by the bot's own command facing the dead hero (server.BotPresser).
	rezTargets := func(w *sweepWindow) {
		n, err := call(r, func(ctx context.Context) (int, error) { return r.srv.RemoveBots(ctx, g.account) })
		r.note("%s's bots removed for the resurrect: %d %v", g.name, n, err)
		var mercy catalog.GameHero
		for _, h := range r.s.deps.Spawnable.All() {
			if h.Name == "Mercy" {
				mercy = h
			}
		}
		spawn := func(team gamehost.BotTeam, guid uint64, name string) {
			b, err := call(r, func(ctx context.Context) (gamehost.Bot, error) {
				return r.srv.SpawnBot(ctx, g.account, guid, gamehost.BotOptions{Team: team})
			})
			r.note("%s's %s bot: %+v %v", g.name, name, b, err)
			if err != nil {
				w.ultimateNote = strings.TrimSpace(w.ultimateNote + " " + name + " bot refused: " + err.Error())
			}
		}
		spawn(gamehost.BotEnemy, sweepTargetHero(r.s.deps.Spawnable, sr.hero).GUID, "enemy")
		turn(base+sweepAllyYaw, 0)
		spawn(gamehost.BotSelf, mercy.GUID, "ally Mercy")
		turn(base, 0)
	}
	resurrect := func(w *sweepWindow) {
		trade(true, "the enemy bot kills the hero")(w)
		if w.skipped != "" {
			return
		}
		_ = r.until(r.seconds() + 1)
		_, err := call(r, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, r.srv.PressWithAllyBot(ctx, g.account, ability2, ticks(0.5))
		})
		r.note("%s's ally Mercy bot presses Resurrect at the dead hero: %v", g.name, err)
		if err != nil {
			w.skipped = "resurrect refused: " + err.Error()
		}
	}
	for _, s := range []struct {
		input   string
		do      func(*sweepWindow)
		seconds float64
	}{
		{"targets_enemy_kill", targets, 1},
		{"killed_by_enemy", trade(true, "the enemy bot kills the hero"), 12},
		{"kill_enemy", trade(false, "the hero kills the enemy bot"), 2},
		{"targets_rez", rezTargets, 1},
		{"resurrected", resurrect, 9},
	} {
		if err := step(s.input, s.do, s.seconds); err != nil {
			return err
		}
	}
	return nil
}

// The sweep's communication wheel (sc4): the client sends every wheel choice and wheel hotkey as 21608 (comms.ChoiceOf), which
// the server hands the hero as game message 0x2A3; the hero's wheel graph 0x5AD routes it (emote script 0x69A from n109, the
// ping/callout TrackTargets n113/n115 and 0x686 from n117, the voice line and spray graphs). The options: the wheel's eight
// , the
// equipped emote ring's other slots, one voice line and one spray slot, and the callout options 0x5AD names (0x1E5..0x1F9).
// defaultCosmetics is what a new account wears on every hero, as the lobby hands it in each player's spec (lobby
// PlayerCosmetics): the collection's starting loadouts. Without it the sweep's players wore nothing, every emote slot answered
// null (comms STUConfigVarEquippedEmote) and 0x5AD n107 never let a wheel emote reach 0x69A (the emote script, launcher of 0x23A).
func defaultCosmetics(t *testing.T) map[uint64]gamehost.Cosmetics {
	t.Helper()
	data := testutil.DataDir(t)
	lists, err := catalog.LoadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	items, err := catalog.LoadItems(data)
	if err != nil {
		t.Fatal(err)
	}
	c, err := content.NewCollection(lists, items)
	if err != nil {
		t.Fatal(err)
	}
	return c.Cosmetics(&accounts.Profile{})
}

// sweepWheelGap spaces the choices past the wheel's own lock (the fourth press inside four seconds is refused, 0x5AD n76).
const sweepWheelGap = 1.4

func sweepWheelOptions() []uint64 {
	// The emote first (sc8): after seven presses the wheel's lock (0x5AD n84 on #7416 -> n85) refused the eighth, EMOTE (UP)
	// 0x172, so 0x5AD n4 -> n139 -> n107 -> n109 never ran and 0x69A/0x23A never began (match bench: 0x172 alone plays 0x69A,
	// after 0x16B..0x171 at sweepWheelGap it does not). The ring's other slots follow (empty on a new account: refused at n107).
	out := []uint64{comms.EmoteRing[0]}
	for o := uint64(0x16B); o <= 0x171; o++ {
		out = append(out, 0x0A90000000000000|o)
	}
	out = append(out, comms.EmoteRing[1:]...)
	out = append(out, comms.VoiceRing[1], comms.SprayRing[1])
	for _, o := range []uint64{0x1E5, 0x1E6, 0x1E7, 0x1E8, 0x1E9, 0x1EA, 0x1EB, 0x1EC, 0x1ED, 0x1EE, 0x1EF, 0x1F0, 0x1F1, 0x1F2, 0x1F3, 0x1F4, 0x1F7, 0x1F9} {
		out = append(out, 0x0A90000000000000|o)
	}
	return out
}

// The sweep's aim and hold (rs2). sweepHold: no single stock hold threshold is in the data (a hold is the graph's own While a
// button is held state, which waits on the button), so one second covers the charge and hold states of the kits; then the
// button is let go. sweepAllyYaw turns about 39 degrees to the ally bot; sweepFloorPitch looks 45 degrees down (positive pitch
// is down) for placements.
const (
	sweepHold       = 1.0
	sweepAllyYaw    = 0x1C00
	sweepFloorPitch = 0x2000
)

// sweepTargetHero is what the sweep's target bots play: a training bot NPC when the spawnable table has one, so that the
// bots' own graphs do not count for a playable hero's coverage; else the swept hero itself.
func sweepTargetHero(spawnable *catalog.GameHeroes, own catalog.GameHero) catalog.GameHero {
	if spawnable != nil {
		for _, h := range spawnable.All() {
			if h.NPC && strings.Contains(strings.ToLower(h.Name), "training bot") {
				return h
			}
		}
	}
	return own
}

// possession is the player's component 44 as its own game has it: the body its controls drive (slot 0) and its primary
// possessable, the hero's own body (slot 2); and whether each is an entity the game has alive.
func (g *game) possession() (control, own uint32, controlAlive, ownAlive bool) {
	var player uint32
	for _, m := range g.Told {
		if m.ID == messages.OwnEntityID {
			player = entityOf(m.Value["+0x78"])
		}
	}
	e := g.World[player]
	if e == nil {
		return
	}
	control, own = entityOf(e.Components[44][0]), entityOf(e.Components[44][2])
	alive := func(id uint32) bool { s := g.World[id]; return id != 0 && s != nil && s.Alive }
	return control, own, alive(control), alive(own)
}

// dvaRoute is D.Va's ordered route: she spawns in the mech (the controls drive a mech body that is not her own, and her own,
// the pilot, exists), plays the mech's kit, self-destructs and is ejected (the controls drive her own body), plays the pilot's
// gun and calls the mech (the controls drive a mech body again). Each step's window is a row dva:<step>; a transition that
// does not hold is a dva_possession failure of the step.
func (r *run) dvaRoute(sr *sweepRun, step func(string, func(*sweepWindow), float64) error, press func(int, float64, string) func(*sweepWindow), ult func(*sweepWindow)) error {
	g := r.games[0]
	expect := func(inMech bool) func(*sweepWindow) {
		return func(w *sweepWindow) {
			control, own, ca, oa := g.possession()
			var bad string
			switch {
			case !oa:
				bad = fmt.Sprintf("the pilot (own body %08X) is not alive in the game", own)
			case !ca:
				bad = fmt.Sprintf("the controlled body %08X is not alive in the game", control)
			case inMech && control == own:
				bad = fmt.Sprintf("the controls drive the pilot %08X, not a mech", own)
			case !inMech && control != own:
				bad = fmt.Sprintf("the controls drive %08X, not the pilot %08X", control, own)
			}
			def := uint64(0)
			if s := g.World[control]; s != nil && s.Create != nil {
				def = s.Create.Definition
			}
			w.ultimateNote = strings.TrimSpace(w.ultimateNote + fmt.Sprintf(" control %08X (definition %016X), pilot %08X", control, def, own))
			if bad != "" {
				w.failures = append(w.failures, sweepFailure{"dva_possession", fmt.Sprintf("tick %d: %s", r.tick, bad)})
			}
		}
	}
	route := []struct {
		input   string
		do      func(*sweepWindow)
		seconds float64
		after   func(*sweepWindow)
	}{
		{"dva:spawn", func(*sweepWindow) {}, 1, expect(true)},
		{"dva:mech_primary", press(fire, 1.5, "fire (fusion cannons)"), 3, expect(true)},
		{"dva:mech_secondary", press(secondary, 1.5, "Defense Matrix (held)"), 3, expect(true)},
		{"dva:boosters", press(shift, 1, "Boosters"), 4, expect(true)},
		{"dva:micro_missiles", press(ability2, 0, "Micro Missiles"), 4, expect(true)},
		{"dva:mech_melee", press(buttonMelee, 0, "melee"), 2, expect(true)},
		{"dva:self_destruct", ult, 8, expect(false)},
		{"dva:pilot_primary", press(fire, 1.5, "light gun (held)"), 3, expect(false)},
		{"dva:call_mech", ult, 8, expect(true)},
	}
	for _, s := range route {
		if err := step(s.input, s.do, s.seconds); err != nil {
			return err
		}
		s.after(sr.windows[len(sr.windows)-1])
	}
	return r.sweepDeath(sr)
}

// The command button bits the e2e script did not need before (driver.edgeBits: 0x04 -> logical 30, 0x800 -> 31, 0x400 -> 14,
// 0x80 -> 12).
const (
	buttonInteract = 0x04
	buttonCrouch   = 0x80
	buttonReload   = 0x400
	buttonMelee    = 0x800
)

// sweepDeath walks the hero off a drop of the map and waits out its respawn; on a map with no drop the test command kills the
// hero where it stands (server.SelfKiller, a kill volume's death) so the died message and the death graphs still run.
func (r *run) sweepDeath(sr *sweepRun) error {
	g := r.games[0]
	w := &sweepWindow{input: "death_respawn", from: r.tick, logFrom: r.logLen()}
	sr.windows = append(sr.windows, w)
	defer func() { w.to, w.logTo = r.tick, r.logLen() }()
	mode := r.spec.ModeGUID
	world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	where := func() ([3]float64, bool) {
		own, ok := g.ownBody()
		if !ok || g.World[own.ID] == nil || g.World[own.ID].Last == nil {
			return [3]float64{}, false
		}
		return g.World[own.ID].Last.Position, true
	}
	var path [][3]float64
	told, next, died, stand := len(g.Told), 1, 0, false
	for start := r.seconds(); r.seconds() < start+25 && died == 0; {
		for _, m := range g.Told[told:] {
			if m.ID == messages.DeathNoticeID {
				died = r.tick
			}
		}
		told = len(g.Told)
		if p, ok := where(); ok && died == 0 {
			if path == nil {
				found, ok := pathToDrop(world, p)
				if !ok { // no drop (the Practice Range): the test command kills the hero as a kill volume does
					_, err := call(r, func(ctx context.Context) (struct{}, error) { return struct{}{}, r.srv.KillSelf(ctx, g.account) })
					r.note("%s killed by the test command (no path from (%.1f, %.1f, %.1f) to a drop): %v", g.name, p[0], p[1], p[2], err)
					if err != nil {
						w.skipped = "no drop and the kill command refused: " + err.Error()
						g.command = servertest.Command{Yaw: g.command.Yaw}
						return nil
					}
					found, stand = [][3]float64{p}, true
				}
				path = found
			}
			if stand {
				g.command = servertest.Command{Yaw: g.command.Yaw}
				goto step
			}
			for next < len(path)-1 && math.Hypot(path[next][0]-p[0], path[next][2]-p[2]) < fallOnPath {
				next++
			}
			to := path[next]
			g.command.Yaw, g.command.Forward = int(int16(math.Round(math.Atan2(to[0]-p[0], to[2]-p[2])*32768/math.Pi))), 127
		}
	step:
		if err := r.step(); err != nil {
			return err
		}
	}
	g.command = servertest.Command{Yaw: g.command.Yaw}
	if died == 0 {
		w.skipped = "never died: no drop reached in 25 s"
		return nil
	}
	return r.until(r.seconds() + 12) // the respawn
}

// judge puts every failure of the run's rules and of the sweep's own checks in the window of its tick.
func (sr *sweepRun) judge(checker *stockcheck.Checker) {
	rep := sr.report
	r := rep.run
	at := func(tick int) *sweepWindow {
		for _, w := range sr.windows {
			if tick >= w.from && tick < w.to {
				return w
			}
		}
		return sr.windows[len(sr.windows)-1]
	}
	add := func(tick int, rule, detail string) {
		w := at(tick)
		w.failures = append(w.failures, sweepFailure{rule, detail})
	}
	if rep.err != nil {
		add(r.tick, "connected", "the run did not finish: "+rep.err.Error())
	}
	for _, rule := range rep.rules {
		for _, f := range rule.every {
			if strings.HasPrefix(f, "server log:") {
				continue // by the log's windows below
			}
			tick := r.tick
			if m := tickPattern.FindStringSubmatch(f); m != nil {
				tick, _ = strconv.Atoi(m[1])
			}
			add(tick, rule.name, f)
		}
	}
	if r.log != nil {
		r.log.mu.Lock()
		lines := slices.Clone(r.log.lines)
		r.log.mu.Unlock()
		for _, w := range sr.windows {
			for _, l := range lines[min(w.logFrom, len(lines)):min(max(w.logTo, w.logFrom), len(lines))] {
				switch {
				case strings.Contains(l, "dropping the game"):
					w.failures = append(w.failures, sweepFailure{"connected", l})
				case strings.HasPrefix(l, "! ") && strings.Contains(l, statescript.ParentRule):
					w.failures = append(w.failures, sweepFailure{"parent_rule", strings.TrimPrefix(l, "! ")})
				case strings.HasPrefix(l, "! "):
					w.failures = append(w.failures, sweepFailure{"clean_log", strings.TrimPrefix(l, "! ")})
				}
			}
		}
	}
	for _, g := range r.games {
		for _, m := range g.Told {
			if m.ID == messages.InstanceID {
				if err := stockcheck.CheckWorldSetup(m.Value); err != nil {
					add(0, "world_setup", err.Error())
				}
			}
		}
		sr.frames += len(g.frames)
		for _, f := range g.frames {
			for _, m := range f.frame.Reliable {
				if m.ID == messages.LeaveGameID {
					add(f.tick, "connected", fmt.Sprintf("%s, tick %d: the server tells the game to leave (20304)", g.name, f.tick))
				}
			}
			for _, e := range f.frame.Entities {
				if e.Op != world.OpCreate || e.Create == nil {
					continue
				}
				c := e.Create
				sr.creates++
				h := stockcheck.Create{Placeable: c.Placeable, Index: c.Index, Flags: c.Flags}
				if !c.Placeable {
					h.Index = uint32(c.Definition)
				}
				if err := checker.CheckHead(r.spec.MapGUID, h); err != nil {
					add(f.tick, "stock_create", fmt.Sprintf("%s, tick %d: entity %08X (definition %016X): %v", g.name, f.tick, e.Entity, c.Definition, err))
				}
			}
		}
	}
}

var groupDigits = regexp.MustCompile(`\b(0x)?[0-9A-Fa-f]{4,}\b|\d+(\.\d+)?`)

// writeSweep writes heroes.csv (a row per hero and input: the result, the first failing rule and its failure, the count) and
// summary.txt (the counts and the failures grouped by rule and their text without numbers, ranked by the inputs they hit).
func writeSweep(t *testing.T, dir string, runs []*sweepRun) string {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, "heroes.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"hero", "input", "result", "rule", "first_failure", "failures", "note"})
	counts := map[string]int{}
	type group struct {
		rule, text string
		rows       int
		heroes     map[string]bool
		example    string
	}
	groups := map[string]*group{}
	for _, sr := range runs {
		for _, win := range sr.windows {
			result, rule, first := "PASS", "", ""
			switch {
			case win.skipped != "" && len(win.failures) == 0:
				result = "SKIP"
			case len(win.failures) > 0:
				result, rule, first = "FAIL", win.failures[0].rule, win.failures[0].detail
			}
			counts[result]++
			note := strings.TrimSpace(win.skipped + " " + win.ultimateNote)
			_ = w.Write([]string{sr.hero.Name, win.input, result, rule, first, strconv.Itoa(len(win.failures)), note})
			seen := map[string]bool{}
			for _, fl := range win.failures {
				key := fl.rule + "|" + groupDigits.ReplaceAllString(fl.detail, "#")
				if seen[key] {
					continue
				}
				seen[key] = true
				gr := groups[key]
				if gr == nil {
					gr = &group{rule: fl.rule, text: groupDigits.ReplaceAllString(fl.detail, "#"), heroes: map[string]bool{}, example: sr.hero.Name + "/" + win.input + ": " + fl.detail}
					groups[key] = gr
				}
				gr.rows++
				gr.heroes[sr.hero.Name] = true
			}
		}
	}
	w.Flush()
	ranked := make([]*group, 0, len(groups))
	for _, gr := range groups {
		ranked = append(ranked, gr)
	}
	slices.SortFunc(ranked, func(a, b *group) int {
		return cmp.Or(cmp.Compare(len(b.heroes), len(a.heroes)), cmp.Compare(b.rows, a.rows), cmp.Compare(a.text, b.text))
	})
	var sum strings.Builder
	frames, creates, checked := 0, 0, 0
	for _, sr := range runs {
		frames, creates = frames+sr.frames, creates+sr.creates
		for _, rule := range sr.report.rules {
			checked += rule.checked
		}
	}
	fmt.Fprintf(&sum, "Judged: %d world frames, %d creates through the stock create reader check, %d rule checks\n", frames, creates, checked)
	fmt.Fprintf(&sum, "Hero sweep: %d heroes, %d rows: %d PASS, %d FAIL, %d SKIP\n\nFailure groups (rule, text without numbers), by heroes hit:\n",
		len(runs), counts["PASS"]+counts["FAIL"]+counts["SKIP"], counts["PASS"], counts["FAIL"], counts["SKIP"])
	for i, gr := range ranked {
		hs := slices.Sorted(func(yield func(string) bool) {
			for h := range gr.heroes {
				if !yield(h) {
					return
				}
			}
		})
		fmt.Fprintf(&sum, "%3d. [%s] %d heroes, %d rows: %s\n     heroes: %s\n     e.g. %s\n", i+1, gr.rule, len(gr.heroes), gr.rows,
			trimTo(gr.text, 220), strings.Join(hs, ", "), trimTo(gr.example, 300))
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.txt"), []byte(sum.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return sum.String()
}

func trimTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
