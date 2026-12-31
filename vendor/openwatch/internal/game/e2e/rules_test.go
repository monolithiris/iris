// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	mathbits "math/bits"
	"openwatch/internal/game/clientcomp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/catalog"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// A rule fails only where the client refuses what it was sent; where the data to judge it is missing it says unknown.
const (
	datagramLimit = 0x4F0 // the client's receive buffer
	headerAndTag  = 34    // what a datagram's header and tag take of it
	frameLimit    = datagramLimit - headerAndTag

	movementComponent = 0x1C
	heroComponent     = 123
	maxMore           = 9 // failures a report prints after the first
)

// maxEvery is how many failures a rule keeps for the hero sweep.
const maxEvery = 400

// rule is one client rule and how what was sent fared against it.
type rule struct {
	name, client             string
	checked, failed, unknown int
	first, firstUnknown      string
	more                     []string
	every                    []string // every failure, up to maxEvery (the hero sweep attributes each to its input: sweep_test.go)
	unknowns                 map[string]int
}

func (r *rule) fail(format string, args ...any) {
	r.failed++
	if len(r.every) < maxEvery {
		r.every = append(r.every, fmt.Sprintf(format, args...))
	}
	text := fmt.Sprintf(format, args...)
	if r.first == "" {
		r.first = text
	} else if len(r.more) < maxMore {
		r.more = append(r.more, text)
	}
}

// cannot counts what could not be judged, under a key.
func (r *rule) cannot(key, format string, args ...any) {
	if r.firstUnknown == "" {
		r.firstUnknown = fmt.Sprintf(format, args...)
	}
	if r.unknown == 0 {
		r.unknowns = make(map[string]int)
	}
	r.unknown++
	r.unknowns[key]++
}

func (r *rule) verdict() string {
	if r.failed > 0 {
		return "FAIL"
	}
	if r.unknown == 0 {
		return "pass"
	}
	return "pass (with unknowns)"
}

// definitions is what the client builds an entity with: from the install and from recorded matches.
type definitions struct {
	mu      sync.Mutex
	res     *gamedata.Source
	mapper  *graphmap.Mapper
	classes map[uint64][]string            // a definition's component classes, nil where it cannot be read
	voices  map[uint64]map[uint64][]uint64 // a voice set's lines by stimulus (linesOf), nil for none
	bodies  map[uint64]bool
	union   map[uint64]map[int]bool // the components the client's own worlds held, by definition
	from    string                  // where union came from
}

func newDefinitions(t *testing.T, s setup) *definitions {
	t.Helper()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	d := &definitions{res: gamedatatest.Source(t), mapper: graphmap.NewMapper(reg), classes: map[uint64][]string{},
		voices: map[uint64]map[uint64][]uint64{}, bodies: map[uint64]bool{}}
	for guid := range s.deps.Graphs.Bodies() {
		d.bodies[guid] = true
	}
	d.union, d.from = recordedComponents(t)
	return d
}

func (d *definitions) classesOf(definition uint64) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.classes[definition]; ok {
		return c
	}
	c, err := d.mapper.ComponentClasses(d.res, definition)
	if err != nil {
		c = nil
	}
	d.classes[definition] = c
	return c
}

// linesOf are the lines a voice set has, by stimulus, read from the install (graphmap.SetLines); nil for none.
func (d *definitions) linesOf(set uint64) map[uint64][]uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if l, ok := d.voices[set]; ok {
		return l
	}
	l, err := d.mapper.SetLines(d.res, set)
	if err != nil {
		l = nil
	}
	d.voices[set] = l
	return l
}

// speakerSet is the voice set an entity of the definition created with the skin theme (its create's, 0 for none) speaks with:
// the theme's replacement of the definition's set (graphmap.ThemeSet), else the definition's own; 0 for none.
func (d *definitions) speakerSet(definition uint64, theme uint32) uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	set, err := d.mapper.SpeakerSet(d.res, definition)
	if err != nil || set == 0 || theme == 0 {
		return set
	}
	return d.mapper.ThemeSet(d.res, 0x0A50000000000000|uint64(theme), set) // a create's theme is its GUID's index (world.Create)
}

// pushedSet reports the speaker's active voice override before this tick's entity updates.
func (rep *report) pushedSet(g *game, entity uint32, definition uint64, tick int) uint64 {
	key := pushedKey{g, entity}
	timeline, ok := rep.pushed[key]
	if !ok {
		timeline = rep.voiceChanges(g, entity, definition)
		if rep.pushed == nil {
			rep.pushed = map[pushedKey][]voiceChange{}
		}
		rep.pushed[key] = timeline
	}
	return overrideAt(timeline, tick)
}

type pushedKey struct {
	g      *game
	entity uint32
}

// entityOf is the entity id in a message's field: a message with "+0x0", or the number itself.
func entityOf(v any) uint32 {
	if m, ok := v.(jamcodec.Message); ok {
		v = m["+0x0"]
	}
	id, _ := jamcodec.Uint(v)
	return uint32(id)
}

// hasMover says whether the client builds the definition with its movement component 0x1C: yes when one of its install
// definition's classes gives it (clientcomp.Builds: the client's class switch and dependency masks); else what the
// recordings saw; known false when neither source has it.
func (d *definitions) hasMover(definition uint64) (has, known bool) {
	c := d.classesOf(definition)
	for _, class := range c {
		if clientcomp.Builds(class, clientcomp.Movement) {
			return true, true
		}
	}
	return d.builds(definition, movementComponent)
}

// builds says whether the client builds the definition with the component: what the recordings saw on it, unknown for a
// definition no recording has.
func (d *definitions) builds(definition uint64, component int) (has, known bool) {
	seen, ok := d.union[definition]
	if !ok {
		return false, false
	}
	return seen[component], true
}

// createBuilds is builds for a create's components: for a definition no recording has, whether its install definition holds
// the STU class the client's component mapper (hash switch 0xF525E0) needs for a judged index (stockcheck.ComponentClasses:
// 72 needs STUPetComponent; the Tutorial guide 003:350B holds none and its create with 72 crashed the client, 2026-10-30,
// 80d73551); unknown otherwise (a body the store keeps by its graphs only, an index no class is judged for). Not for
// updates: the training bot body 003:143E holds no STUPlayerControllerComponent, takes component 29 by an update (showBotNames) and the
// 2026-10-15 Range session did not fail on it, so a body gets components its definition's classes do not name (open: where).
func (d *definitions) createBuilds(definition uint64, component int) (has, known bool) {
	if has, known := d.builds(definition, component); known {
		return has, true
	}
	class, judged := stockcheck.ComponentClasses[component]
	if !judged {
		return false, false
	}
	c := d.classesOf(definition)
	if c == nil {
		return false, false
	}
	return slices.Contains(c, class), true
}

// recordedComponents are the components each definition had in the client's own world in the recorded matches, and where
// that came from. They are kept in the graph cache, since the recordings are large.
func recordedComponents(t *testing.T) (map[uint64]map[int]bool, string) {
	t.Helper()
	root := os.Getenv("OPENWATCH_RECORDINGS")
	if root == "" {
		return nil, "none: OPENWATCH_RECORDINGS is not set"
	}
	files, err := filepath.Glob(filepath.Join(root, "matches", "*", "client-*.statescript.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		return nil, "none: no recording under " + root
	}
	total := int64(0)
	for _, name := range files {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	from := fmt.Sprintf("%d recordings under %s", len(files), root)
	kept := filepath.Join(gamedatatest.Cache(t), fmt.Sprintf("e2e-entity-components-%d-%d.json", len(files), total))
	union := map[uint64]map[int]bool{}
	built := func(definition uint64) map[int]bool { // a definition seen with no component is known too
		if union[definition] == nil {
			union[definition] = map[int]bool{}
		}
		return union[definition]
	}
	if text, err := os.ReadFile(kept); err == nil {
		var saved map[string][]int
		if json.Unmarshal(text, &saved) == nil { // else the recordings are read again
			for key, components := range saved {
				definition, _ := strconv.ParseUint(key, 16, 64)
				set := built(definition)
				for _, c := range components {
					set[c] = true
				}
			}
			return union, from
		}
	}
	hex := func(s string) (uint64, error) { return strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64) }
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(f)
		lines.Buffer(nil, 64<<20)
		for lines.Scan() {
			var line struct {
				Type, Def  string
				Components []string
			}
			if !bytes.Contains(lines.Bytes(), []byte(`"world_entity_added"`)) || json.Unmarshal(lines.Bytes(), &line) != nil ||
				line.Type != "world_entity_added" {
				continue
			}
			definition, err := hex(line.Def)
			if err != nil {
				continue
			}
			set := built(definition)
			for _, text := range line.Components {
				if c, err := hex(text); err == nil {
					set[int(c)] = true
				}
			}
		}
		err = lines.Err()
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	saved := map[string][]int{}
	for definition, components := range union {
		saved[fmt.Sprintf("%016X", definition)] = slices.Sorted(maps.Keys(components))
	}
	text, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(kept, text, 0o644) // without it the next run reads the recordings again
	return union, from
}

// report is one run judged.
type report struct {
	*run
	err    error
	rules  []*rule
	voices []string
	// pushed are the voice sets graphs pushed on a speaker in a game's copy, by tick (pushedSet).
	pushed                                                                              map[pushedKey][]voiceChange
	sideLines, barLines, deathLines, concealLines, mechanismLines, joinLines, hackLines []string
}

func (rep *report) passed() bool {
	return rep.err == nil && !slices.ContainsFunc(rep.rules, func(r *rule) bool { return r.failed > 0 })
}

func (rep *report) firstFailure() string {
	if rep.err != nil {
		return rep.err.Error()
	}
	i := slices.IndexFunc(rep.rules, func(r *rule) bool { return r.failed != 0 })
	if i < 0 {
		return ""
	}
	return fmt.Sprintf("%s: %s", rep.rules[i].name, rep.rules[i].first)
}

func (rep *report) check(defs *definitions) {
	if rep.net == nil {
		return
	}
	datagrams := &rule{name: "datagram_limit", client: "a datagram fits the client's receive buffer of 0x4F0 bytes, of which header and tag take 34: a world frame has at most 1230"}
	readable := &rule{name: "frame_readable", client: "every datagram opens and every frame and statescript chunk reads to its end: the chunk header reader 0x996450, the record header 0x9b4160 and body 0xa0ee10, the run items 0xa0cca0"}
	dropped := &rule{name: "nothing_dropped", client: "the server gives up nothing it owes the client for want of room: a full frame it cannot send is never sent again (the mode entity's 17499-bit frame, King's Row, 2026-10-15)"}
	movement := &rule{name: "movement_without_mover", client: "a create with a movement state is of a definition the client builds with its mover, component 0x1C (the create reader 0x78c360, the test 0x78d553, error 0x40135)"}
	components := &rule{name: "component_not_in_definition", client: "a create or update carries only components the client builds the entity with (assert 0xD62712AE: the bot body 0x143E with component 123)"}
	voice := &rule{name: "voice_line", client: "a 27500 names a speaker the client has, and a line of that speaker's own voice set that answers the stimulus it names: the client takes the line's voice and sound from the speaker entity's voice set component (VoiceLine_entry_decide 0xb14c80 -> Component78_VoiceSet 0xbe67f0, the C++ server's notes on sounds) and looks the key up there; a speaker it lacks or a key its set has not plays nothing. The set is the one a graph's STUStatescriptStateOverrideVoiceDef pushed while it is on in the client's copy of the speaker (begin 0xD43390 -> 0xD529E0 -> 0xBE6830 writes +56 and sets +64, which the getter 0xBE67F0 returns over +48; end 0xD433A0 -> 0xBE67A0), else the definition's set as the speaker's create's skin theme replaces it (component 78's init 0xBE68D0 resolves its m_voiceDefinition through the entity's GUID remap 0x17D2B30 into +48; the theme's m_runtimeOverrides, graphmap.ThemeSet: INFERRED that the remap holds them), read from the install (graphmap.SetLines)"}
	rep.rules = append(rep.rules, datagrams, readable, dropped, movement, components, voice)
	when := func(played bool, checks ...func() *rule) {
		for _, judge := range checks {
			if !played {
				return
			}
			if r := judge(); r != nil {
				rep.rules = append(rep.rules, r)
			}
		}
	}
	when(rep.sides, rep.checkSides)
	when(rep.fall, rep.checkDeathView)
	when(true, rep.checkBotAllies)
	when(len(rep.commands) != 0, rep.checkHeroCommand)
	when(rep.stealthy != nil, rep.checkConcealed)
	when(rep.hack != nil, rep.checkHack, rep.checkDetection)
	when(rep.mechanisms, rep.checkDirectedPushes, rep.checkReentry)
	bars := rep.payloads()
	when(len(bars) != 0, func() *rule { return rep.checkPayloadBar(bars) })
	empty := rep.checkControllerFrames()
	rep.rules = append(rep.rules, empty, rep.checkOwnRecords(), rep.checkRanFrames(), rep.checkNothingLeftBehind(), rep.checkCleanLog(),
		rep.checkLoadOrder(), rep.checkCombatNotices(), rep.checkShotRecords(), rep.checkLinkControl(), rep.checkBodies(), rep.checkJoins(), rep.checkRefs(defs))

	for _, d := range rep.net.log {
		datagrams.checked++
		if len(d.data) > datagramLimit {
			datagrams.fail("tick %d: a datagram of %d bytes to %s", d.tick, len(d.data), d.to)
		}
	}
	for _, line := range rep.log.lines {
		dropped.checked++
		if slices.ContainsFunc([]string{"fits no datagram", "cannot go in parts", "dropping the game", "cannot build the frame"},
			func(s string) bool { return strings.Contains(line, s) }) {
			dropped.fail("server log: %s", line)
		}
	}
	for _, g := range rep.games {
		for _, u := range g.unreadable {
			readable.checked++
			readable.fail("%s, %s", g.name, u)
		}
		for _, f := range g.frames {
			readable.checked++
			datagrams.checked++
			if f.size > frameLimit {
				datagrams.fail("%s, tick %d: a world frame of %d bytes", g.name, f.tick, f.size)
			}
		}
		rep.readChunks(g, readable)
		themes := map[uint32]uint32{} // entity -> the skin theme of its create (0: none)
		alive := map[uint32]uint64{}  // entity -> its definition; a placeable's is the map's, so it is not here
		present := map[uint32]bool{}
		stock := &stockcheck.Components{Builds: defs.builds}
		told := map[uint32]bool{}
		said := func(tick int, m messages.ReliableIn) {
			voice.checked++
			speaker := entityOf(m.Value["+0x78"])
			stimulus, key := jamcodec.UintAt(m.Value, "+0x88"), jamcodec.UintAt(m.Value, "+0x90")
			definition, known := alive[speaker]
			rep.voices = append(rep.voices, fmt.Sprintf("%7.2f s  %s: speaker %08X of definition %016X, stimulus %016X, key %016X",
				float64(tick)*server.TickSeconds, g.name, speaker, definition, stimulus, key))
			if !present[speaker] {
				voice.fail("%s, tick %d: a voice line of speaker %08X, which the client does not have", g.name, tick, speaker)
				return
			}
			if !known {
				voice.cannot("placeable speaker", "%s, tick %d: speaker %08X is a placeable, whose definition is the map's", g.name, tick, speaker)
				return
			}
			set := defs.speakerSet(definition, themes[speaker])
			// STUStatescriptStateOverrideVoiceDef is a presentation state (nodes/presentation.go): the client pushes the set on its voice
			// component, the server does not. The server uses the pushed set only when it is a mission's (graphVoice),
			// whose sets are in the comms tables (graphVoiceSets); a body graph's own push (0x0109 n22, 0x1131 n24)
			// puts a set a skin theme also overrides the definition's own to: client audio only, not a mission set.
			if pushed := rep.pushedSet(g, speaker, definition, tick); pushed != 0 && pushed != set && rep.s.deps.Comms != nil {
				mission := len(rep.s.deps.Comms.Sets[pushed]) > 0
				if base := defs.speakerSet(definition, 0); mission && base != 0 {
					for _, by := range rep.s.deps.Comms.Overrides {
						if by[base] == pushed {
							mission = false
							break
						}
					}
				}
				if mission {
					set = pushed
				}
			}
			if !slices.Contains(defs.linesOf(set)[stimulus], key) {
				voice.fail("%s, tick %d: entity %08X of definition %016X says key %016X for stimulus %016X, which its voice set %016X has not for that stimulus",
					g.name, tick, speaker, definition, key, stimulus, set)
			}
		}
		walk := func(tick int, e servertest.EntityBlock, op string, definition uint64, sent servertest.Components) {
			for _, index := range slices.Sorted(maps.Keys(sent)) {
				components.checked++
				has, known := defs.builds(definition, index)
				if op == "create" {
					has, known = defs.createBuilds(definition, index)
				}
				switch {
				case op == "update":
					// The update body reader 0x78E5D0 refuses a component the entity lacks (0x40134, stockcheck.Components).
					if err := stock.Update(e.Entity, []int{index}); err != nil {
						components.fail("%s, tick %d: %v", g.name, tick, err)
					}
				case known && !has:
					components.fail("%s, tick %d: entity %08X of definition %016X has component %d, which the client does not build it with",
						g.name, tick, e.Entity, definition, index)
				case !known && index == heroComponent && !defs.bodies[definition]:
					components.fail("%s, tick %d: entity %08X of definition %016X, no hero's body, has component %d", g.name, tick, e.Entity, definition, index)
				case !known:
					components.cannot(fmt.Sprintf("%016X", definition), "%s, tick %d: what the client builds definition %016X with is not known", g.name, tick, definition)
				}
			}
		}
		for _, f := range g.frames {
			for _, m := range f.frame.Reliable {
				if told[m.Seq] {
					continue
				}
				told[m.Seq] = true
				if m.ID == messages.VoiceLineID {
					said(f.tick, m)
				}
			}
			for _, e := range f.frame.Entities {
				switch e.Op {
				case world.OpCreate:
					c := e.Create
					present[e.Entity] = true
					if c.Placeable {
						delete(alive, e.Entity)
						delete(themes, e.Entity)
						continue
					}
					alive[e.Entity], themes[e.Entity] = c.Definition, c.SkinTheme
					if c.Movement != nil {
						movement.checked++
						if has, known := defs.hasMover(c.Definition); !known {
							movement.cannot(fmt.Sprintf("%016X", c.Definition), "%s, tick %d: whether definition %016X has a mover is not known", g.name, f.tick, c.Definition)
						} else if !has {
							movement.fail("%s, tick %d: entity %08X of definition %016X is created with a movement state and has no mover", g.name, f.tick, e.Entity, c.Definition)
						}
					}
					walk(f.tick, e, "create", c.Definition, c.Components)
					stock.Create(e.Entity, c.Definition, c.Flags, slices.Collect(maps.Keys(c.Components)))
				case world.OpUpdate:
					if definition, ok := alive[e.Entity]; ok {
						walk(f.tick, e, "update", definition, e.Update)
					}
				case world.OpDestroy:
					delete(alive, e.Entity)
					delete(themes, e.Entity)
					delete(present, e.Entity)
					stock.Destroy(e.Entity)
				}
			}
		}
	}
}

// teamOfWord is the team a filter word names: the one set bit of 23 to 27; false for none or several.
func teamOfWord(word uint64) (int, bool) {
	teams := word >> 23 & 0x1F
	if mathbits.OnesCount64(teams) != 1 {
		return 0, false
	}
	return mathbits.TrailingZeros64(teams), true
}

// structTeamOf is the team of a game struct (20301 "+0x78") that lists the entity.
func structTeamOf(gameStruct jamcodec.Message, entity uint32) (int, bool) {
	setup := jamcodec.MessageAt(jamcodec.MessageAt(gameStruct, "+0x0"), "+0x0")
	for _, item := range jamcodec.ListAt(setup, "+0xC0") {
		team, _ := item.(jamcodec.Message)
		for _, slot := range jamcodec.ListAt(team, "+0x18") {
			if entityOf(slot) == entity {
				return int(jamcodec.UintAt(team, "+0x60")), true
			}
		}
	}
	return 0, false
}

// checkSides follows the one player's team through his two choices of a side.
func (rep *report) checkSides() *rule {
	r := &rule{name: "team_choice", client: "after each side choice the client holds its player on the team the mode names for that side: its entity's filter word (component 26: the team GetTeam reads, client routine) names it, a game struct (20301, which the client's 0x7d90f0 hands to 0x587e10, which replaces the world's copy) lists the player in it, and the player's next body carries that team's bit and stands at a spawn point of that team, nearer than to any of the other team's (catalog.GameMaps.Find, the install's first-phase points); a living hero that changes team is made again there within 8 s (the mode's come-back, 0x5D1); the account's side asked before the match (attack) is the team the match's attack choice names"}
	if len(rep.games) != 1 || len(rep.choices) != 2 {
		r.fail("the run made %d choices with %d games, not two with one", len(rep.choices), len(rep.games))
		return r
	}
	g := rep.games[0]
	for _, c := range rep.choices {
		r.checked++
		if c.err != nil || !c.result.Moved {
			r.fail("tick %d: the choice to %s did not move the player: %+v, error %v", c.tick, c.side, c.result, c.err)
		}
	}
	defend, attack := rep.choices[0].result.Team-1, rep.choices[1].result.Team-1
	if defend == attack {
		r.fail("both sides are team %d", attack)
		return r
	}
	var spawns []catalog.Spawn
	if m, ok := rep.s.deps.Maps.Find(rep.spec.MapGUID, rep.spec.ModeGUID, rep.spec.ModeName, rep.spec.FreeForAll, rep.spec.TeamSizes[:]); ok {
		spawns = m.Spawns
	}
	type at struct{ tick, team int }
	var teams, structs, bodies []at
	var player uint32
	event := func(tick int, format string, args ...any) {
		rep.sideLines = append(rep.sideLines, fmt.Sprintf("%7.2f s  %s", float64(tick)*server.TickSeconds, fmt.Sprintf(format, args...)))
	}
	current := func() int {
		if len(teams) == 0 {
			return -1
		}
		return teams[len(teams)-1].team
	}
	for _, f := range g.frames {
		for _, m := range f.frame.Reliable {
			switch m.ID {
			case messages.OwnEntityID:
				player = entityOf(m.Value["+0x78"])
			case messages.GameStructID:
				if team, ok := structTeamOf(jamcodec.MessageAt(m.Value, "+0x78"), player); ok && player != 0 {
					structs = append(structs, at{f.tick, team})
					event(f.tick, "the game struct lists the player in team %d", team)
				}
			}
		}
		for _, e := range f.frame.Entities { // before the bodies: a body's block may come ahead of the player's in the frame
			components := e.Update
			if e.Op == world.OpCreate {
				components = e.Create.Components
			}
			word, ok := components.Uint(filterComponent, 0)
			if player == 0 || e.Entity != player || !ok {
				continue
			}
			r.checked++
			switch team, one := teamOfWord(word); {
			case !one:
				r.fail("tick %d: the player's word %016X names no one team", f.tick, word)
			case team != current():
				teams = append(teams, at{f.tick, team})
				event(f.tick, "the player's word names team %d", team)
			}
		}
		for _, e := range f.frame.Entities {
			if e.Op != world.OpCreate || !isBodyOf(e.Entity, player) {
				continue
			}
			word, _ := e.Create.Components.Uint(filterComponent, 0)
			team, one := teamOfWord(word)
			r.checked++
			p := e.Create.Position
			event(f.tick, "body %08X of team %d is made at (%.1f, %.1f, %.1f)", e.Entity, team, p[0], p[1], p[2])
			if !one || team != current() {
				r.fail("tick %d: body %08X carries the word %016X, and the player's team is %d", f.tick, e.Entity, word, current())
				continue
			}
			bodies = append(bodies, at{f.tick, team})
			nearest, best := -1, math.MaxFloat64
			for _, s := range spawns {
				d := math.Hypot(math.Hypot(s.Position[0]-float64(p[0]), s.Position[1]-float64(p[1])), s.Position[2]-float64(p[2]))
				if s.Team >= 0 && d < best {
					nearest, best = s.Team, d
				}
			}
			if nearest != team {
				r.fail("tick %d: body %08X of team %d stands nearest to a spawn point of team %d", f.tick, e.Entity, team, nearest)
			}
		}
	}
	var seen []int
	for _, t := range teams {
		seen = append(seen, t.team)
	}
	r.checked++
	if !slices.Equal(seen, []int{attack, defend, attack}) && !slices.Equal(seen, []int{0, attack, defend, attack}) {
		r.fail("the player's teams were %v, not %d, %d, %d", seen, attack, defend, attack)
	}
	for _, t := range teams {
		r.checked++
		if !slices.ContainsFunc(structs, func(s at) bool { return s.team == t.team && max(s.tick-t.tick, t.tick-s.tick) <= ticksOf(1) }) {
			r.fail("tick %d: no game struct lists the player in team %d within 1 s", t.tick, t.team)
		}
	}
	for _, c := range rep.choices {
		r.checked++
		if !slices.ContainsFunc(bodies, func(b at) bool {
			return b.team == c.result.Team-1 && b.tick > c.tick && b.tick-c.tick <= 8*ticksOf(1)
		}) {
			r.fail("tick %d: no body of team %d is made within 8 s of the choice", c.tick, c.result.Team-1)
		}
	}
	r.checked++
	if len(bodies) == 0 || bodies[0].team != attack {
		r.fail("the first body is not on the attacking team %d", attack)
	}
	return r
}

// checkHeroCommand judges the bodies that follow each use of the chat command.
func (rep *report) checkHeroCommand() *rule {
	r := &rule{name: "hero_command", client: "the chat command's hero makes one body of that hero (component 123), and the body after a death is that hero's too: the controller's stored pick follows the command (game message 1361, respawn order 0x0C90 pos 3)"}
	for _, c := range rep.commands {
		r.checked++
		if c.err != nil || !c.switched {
			r.fail("tick %d: %s's command for %s: switched %v, error %v", c.tick, c.game.name, c.hero, c.switched, c.err)
			continue
		}
		end := math.MaxInt
		for _, p := range rep.picks {
			if p.game == c.game && p.tick > c.tick {
				end = min(end, p.tick)
			}
		}
		hero := rep.hero(c.hero)
		var player uint32
		before, after, died := false, 0, false
		for _, f := range c.game.frames {
			if f.tick >= end {
				break
			}
			for _, m := range f.frame.Reliable {
				switch {
				case m.ID == messages.OwnEntityID:
					player = entityOf(m.Value["+0x78"])
				case m.ID == messages.DeathNoticeID && after > 0: // a death before the command's body ends no life of it
					died = true
				}
			}
			for _, e := range f.frame.Entities {
				if e.Op != world.OpCreate || !isBodyOf(e.Entity, player) || f.tick < c.pickedAt {
					continue
				}
				if f.tick <= c.tick {
					before = true
					continue
				}
				if !died {
					after++
				}
				if got, _ := e.Create.Components.Uint(heroComponent, 0); got != hero {
					r.fail("tick %d: after the command for %s, %s is given a body of hero %016X", f.tick, c.hero, c.game.name, got)
				}
				died = false
			}
		}
		switch {
		case !before && after == 0:
			r.cannot(c.hero, "tick %d: %s has no body before or after the command for %s (the mode may allow neither hero)", c.tick, c.game.name, c.hero)
		case after == 0:
			r.fail("tick %d: the command for %s made %s no body", c.tick, c.hero, c.game.name)
		case after > 1:
			r.fail("tick %d: the command for %s made %s %d bodies with no death between", c.tick, c.hero, c.game.name, after)
		}
	}
	return r
}

// checkOwnRecords holds the movement records of a game's own bodies to the order the client takes them in.
func (rep *report) checkOwnRecords() *rule {
	r := &rule{name: "own_record_newer", client: "the client takes a movement record of its own body only when its frame is above the newest it has (0x7ca7cf to 0x7ca7e7 over 0x7947e0), which begins with the create's state (the create push 0x64a970): a create at frame 0xFFFFFFFE left out every record and Reinhardt's Charge was drawn at the spawn (2026-10-17)"}
	for _, g := range rep.games {
		var player uint32
		newest := map[uint32]uint32{} // the bodies created, and the newest frame each has
		for _, f := range g.frames {
			for _, m := range f.frame.Reliable {
				if m.ID == messages.OwnEntityID {
					player = entityOf(m.Value["+0x78"])
				}
			}
			for _, e := range f.frame.Entities {
				if !isBodyOf(e.Entity, player) {
					continue
				}
				switch {
				case e.Op == world.OpDestroy:
					delete(newest, e.Entity)
				case e.Op == world.OpCreate:
					newest[e.Entity] = 0
					if m := e.Create.Movement; m != nil {
						newest[e.Entity] = m.FrameOf(uint32(world.CreateBase))
					}
				case e.Movement != nil:
					r.checked++
					frame := e.Movement.FrameOf(f.frame.Tick)
					last, created := newest[e.Entity]
					switch {
					case !created:
						r.fail("%s, tick %d: a record of body %08X before its create", g.name, f.tick, e.Entity)
					case frame > f.frame.Tick:
						r.fail("%s, tick %d: body %08X's record of frame %d is past packet frame %d", g.name, f.tick, e.Entity, frame, f.frame.Tick)
					case frame <= last:
						r.fail("%s, tick %d: body %08X's record of frame %d is not above frame %d", g.name, f.tick, e.Entity, frame, last)
					default:
						newest[e.Entity] = frame
					}
				}
			}
		}
	}
	return r
}

// frameWalk visits a game's frames with the entities it has before each frame's own blocks and the reliable messages it had
// not yet had.
func frameWalk(g *game, visit func(f takenFrame, present map[uint32]bool, fresh []messages.ReliableIn)) {
	present, told := map[uint32]bool{}, map[uint32]bool{}
	for _, f := range g.frames {
		repeated := func(m messages.ReliableIn) bool {
			before := told[m.Seq]
			told[m.Seq] = true
			return before
		}
		visit(f, present, slices.DeleteFunc(slices.Clone(f.frame.Reliable), repeated))
		for _, e := range f.frame.Entities {
			switch e.Op {
			case world.OpCreate:
				present[e.Entity] = true
			case world.OpDestroy:
				delete(present, e.Entity)
			}
		}
	}
}

func (rep *report) checkNothingLeftBehind() *rule {
	r := &rule{name: "nothing_left_behind", client: "no block names an entity the client does not have, and no create one it has (what the client does with such a block is not measured)"}
	for _, played := range rep.games {
		for i := range played.Strays {
			r.fail("%s: %s", played.name, played.Strays[i])
		}
		for i := range played.frames {
			r.checked += len(played.frames[i].frame.Entities)
		}
	}
	return r
}

func (rep *report) checkCleanLog() *rule {
	r := &rule{name: "clean_log", client: "the server warns of nothing, and every position and velocity it sends is a finite number"}
	for _, line := range rep.log.lines {
		r.checked++
		if strings.HasPrefix(line, "! ") {
			r.fail("server log: %s", line)
		}
	}
	finite := func(v ...float64) bool {
		return !slices.ContainsFunc(v, func(x float64) bool { return math.IsNaN(x) || math.IsInf(x, 0) })
	}
	for _, g := range rep.games {
		for _, f := range g.frames {
			for _, e := range f.frame.Entities {
				var moves []*servertest.Moved
				if e.Movement != nil {
					moves = append(moves, e.Movement)
				}
				if e.Op == world.OpCreate {
					r.checked++
					for _, x := range e.Create.Position {
						if !finite(float64(x)) {
							r.fail("%s, tick %d: entity %08X is created at %v", g.name, f.tick, e.Entity, e.Create.Position)
						}
					}
					if e.Create.Movement != nil {
						moves = append(moves, e.Create.Movement)
					}
				}
				for _, m := range moves {
					r.checked++
					if !finite(m.Position[:]...) || !finite(m.Velocity[:]...) {
						r.fail("%s, tick %d: entity %08X moves at %v with velocity %v", g.name, f.tick, e.Entity, m.Position, m.Velocity)
					}
				}
			}
		}
	}
	return r
}

func (rep *report) checkLoadOrder() *rule {
	r := &rule{name: "load_order", client: "the client gets its own entity (20302), then the game struct (20301), and no entity of a definition before both"}
	for _, g := range rep.games {
		r.checked++
		position := func(id uint32) int {
			return slices.IndexFunc(g.Told, func(t servertest.Told) bool { return t.ID == id })
		}
		own, gameStruct := position(messages.OwnEntityID), position(messages.GameStructID)
		if own < 0 || gameStruct < 0 {
			r.fail("%s never got both 20302 and 20301", g.name)
			continue
		}
		if own > gameStruct {
			r.fail("%s got 20301 before 20302", g.name)
		}
		both := g.Told[max(own, gameStruct)].Tick // by the server's tick: one tick's frame can come in several datagrams
		for _, f := range g.frames {
			for _, e := range f.frame.Entities {
				if f.frame.Tick < both && e.Op == world.OpCreate && !e.Create.Placeable {
					r.fail("%s, tick %d: entity %08X is created before the client has both 20302 and 20301", g.name, f.tick, e.Entity)
				}
			}
		}
	}
	return r
}

func (rep *report) checkCombatNotices() *rule {
	r := &rule{name: "combat_notices", client: "a combat notice names entities the client has: 25000 its shooter and target, 25001 its target, 25004 its killer, 25005 its victim, and 25005's killer is a body of the receiver"}
	for _, g := range rep.games {
		var player uint32
		frameWalk(g, func(f takenFrame, present map[uint32]bool, fresh []messages.ReliableIn) {
			for _, m := range fresh {
				var keys []string
				switch m.ID {
				case messages.OwnEntityID:
					player = entityOf(m.Value["+0x78"])
				case messages.DamageTakenID:
					keys = []string{"+0x7C", "+0x80"}
				case messages.HitMessageID:
					keys = []string{"+0x78"}
				case messages.DeathNoticeID:
					keys = []string{"+0x7C"}
				case messages.KillNoticeID:
					keys = []string{"+0x84"}
					r.checked++
					if killer := entityOf(m.Value["+0x80"]); !isBodyOf(killer, player) {
						r.fail("%s, tick %d: 25005 names the killer %08X, no body of the receiver", g.name, f.tick, killer)
					}
				}
				for _, key := range keys {
					r.checked++
					field := m.Value[key]
					if m.ID == messages.HitMessageID {
						field = jamcodec.MessageAt(m.Value, key)["+0x0"]
					}
					if id := entityOf(field); !present[id] {
						r.fail("%s, tick %d: %d names at %s the entity %08X, which the client does not have", g.name, f.tick, m.ID, key, id)
					}
				}
			}
		})
	}
	return r
}

// checkShotRecords: every shot record (ch2) rides on the block of an entity the client has, and names its volley by an
// instance and state that fit the client's key. The reader 0xD81F80 only deserializes (called once, 0xB40375, which queues
// the record with a 600 ms life, +0xA0 = 0x258); the volley update 0xAE5D90 calls 0xB404B0 on every client whatever the sync
// or prediction (0xAE5E39), which applies a queued record (0xAE7570) only when its key (0xD85180: entity, instance & 0x1FFF,
// state & 0x7FF, activation byte) equals the running volley's (+0x1C0) and its shot index its +0x44: a record that matches no
// volley is never applied, and its id list is optional (absent bit -> list cleared, 0xD821E1). So a record is safe when its
// entity exists and its fields fit the key; a wider instance or state would alias another volley's key.
func (rep *report) checkShotRecords() *rule {
	r := &rule{name: "shot_record", client: "a shot record (ch2) is on the block of an entity the client has, and its instance fits 13 bits and its state 11 (the key 0xD85180 the volley update 0xB404B0 matches queued records with; an unmatched record is never applied)"}
	for _, g := range rep.games {
		frameWalk(g, func(f takenFrame, present map[uint32]bool, _ []messages.ReliableIn) {
			for _, e := range f.frame.Entities {
				if e.Ch2 == nil {
					continue
				}
				for _, s := range e.Ch2.Shots {
					r.checked++
					switch {
					case !present[e.Entity] && e.Op != world.OpCreate:
						r.fail("%s, tick %d: a shot record on entity %08X, which the client does not have", g.name, f.tick, e.Entity)
					case s.Instance >= 1<<13 || s.State >= 1<<11:
						r.fail("%s, tick %d: a shot record on entity %08X names instance %d state %d, wider than the client's key", g.name, f.tick, e.Entity, s.Instance, s.State)
					}
				}
			}
		})
	}
	return r
}

// pingSent is a ping as the game sent it.
type pingSent struct {
	index  uint64
	stamps [2]uint64
	tick   int
}

// finished is a game that left, and what came of its FIN.
type finished struct {
	game     *game
	tick     int
	answered bool
	after    int // datagrams sent to it after the FIN
}

func (rep *report) checkLinkControl() *rule {
	r := &rule{name: "link_control", client: "a ping is answered by a pong (20306) with its index and five stamps, the first two the game's and the fifth not before the third (the handler client routine shows (last - second) - (fifth - third)); a FIN is answered FIN|ACK and nothing follows"}
	for _, g := range rep.games {
		for _, p := range g.pings {
			r.checked++
			var stamps []uint64
			found := false
			for _, t := range g.Messages(messages.PongID) {
				if jamcodec.UintAt(t.Value, "+0x78") != p.index {
					continue
				}
				found = true
				for _, v := range jamcodec.ListAt(t.Value, "+0x80") {
					n, _ := jamcodec.Uint(v)
					stamps = append(stamps, n)
				}
				break
			}
			switch {
			case !found:
				r.fail("%s, tick %d: ping %d has no pong", g.name, p.tick, p.index)
			case len(stamps) != 5 || stamps[0] != p.stamps[0] || stamps[1] != p.stamps[1] || stamps[4] < stamps[2]:
				r.fail("%s, tick %d: ping %d with stamps %v has a pong with %v", g.name, p.tick, p.index, p.stamps, stamps)
			}
		}
	}
	if end := rep.finished; end != nil {
		r.checked++
		if !end.answered {
			r.fail("%s, tick %d: the FIN is not answered FIN|ACK", end.game.name, end.tick)
		}
		if end.after > 0 {
			r.fail("%s: %d datagrams were sent after its FIN of tick %d", end.game.name, end.after, end.tick)
		}
	}
	return r
}

// The death script, graph 0x1CB: n64 asks whether the kill cam is skipped, state 2 plays the replay whose id is in 0x55E.
const (
	deathGraph  = 0x1CB
	skipNode    = 64 // by its m_nodes index (graph.ByRID)
	replayState = 2
	replayIDVar = 0x55E
	noReplayID  = -1
)

// spectateStates are the remote-synced states of the spectating that follows a death without a kill cam.
var spectateStates = [...]int{72, 117, 139}

// chunkQueue is the client's queue of one entity's statescript chunks as it takes them (the parts of a chunk in one
// range are joined when the last arrives; the queue's update 0xa0e630 frees a chunk whose last frame is at or below the last
// applied, a full frame too (0xa0e6ca: cmp last, [queue+0x908]; jbe free), and applies a chunk that starts at most one past
// it, so a full frame (first 0) applies whenever it is newer), applied to the ClientBody the entity's create made.
type chunkQueue struct {
	body    *decode.ClientBody
	applied int
	parts   map[[2]int]map[int]*servertest.Chunk // by range, then part number
}

func (q *chunkQueue) reset(body *decode.ClientBody) { *q = chunkQueue{body: body} }

// take gives the queue a chunk, and reports whether one was applied to the body.
func (q *chunkQueue) take(c *servertest.Chunk) (bool, error) {
	if c.Part >= 0 {
		key := [2]int{c.First, c.Span}
		if q.parts == nil {
			q.parts = map[[2]int]map[int]*servertest.Chunk{}
		}
		if q.parts[key] == nil {
			q.parts[key] = map[int]*servertest.Chunk{}
		}
		q.parts[key][c.Part] = c
		if !c.LastPart {
			return false, nil
		}
		held := q.parts[key] // kept while a part is missing: it may be sent again
		whole := &bits.Writer{}
		for part := 0; part <= c.Part; part++ {
			if held[part] == nil {
				return false, nil
			}
			whole.Append(held[part].Payload)
		}
		delete(q.parts, key)
		c = &servertest.Chunk{First: c.First, Span: c.Span, Part: -1, Payload: whole}
	}
	if c.Last() <= q.applied || c.First > q.applied+1 {
		return false, nil
	}
	w := &bits.Writer{}
	w.WU32(uint64(c.First))
	w.VarB(uint64(c.Span))
	w.Bit(false)
	w.VarB(uint64(c.Payload.Len()))
	w.Append(c.Payload)
	text, err := w.Bytes()
	if err != nil {
		return false, err
	}
	q.applied = c.Last()
	_, err = q.body.Apply(text, w.Len())
	return err == nil, err
}

// bodyChunks runs one entity's chunks of a game through a queue, with a new body at each create, and calls each after every
// chunk applied.
func (rep *report) bodyChunks(g *game, entity uint32, fresh func(d *decode.Decoder) (*decode.ClientBody, error), each func(tick int, b *decode.ClientBody)) error {
	d := &decode.Decoder{Codecs: rep.s.deps.Encoder.Codecs, Graphs: rep.s.deps.Graphs}
	var q *chunkQueue
	for _, f := range g.frames {
		for _, e := range f.frame.Entities {
			if e.Entity != entity {
				continue
			}
			switch e.Op {
			case world.OpCreate:
				body, err := fresh(d)
				if err != nil {
					return fmt.Errorf("tick %d: %w", f.tick, err)
				}
				q = &chunkQueue{}
				q.reset(body)
			case world.OpDestroy:
				q = nil
			}
			if e.Chunk == nil || q == nil {
				continue
			}
			applied, err := q.take(e.Chunk)
			if err != nil {
				return fmt.Errorf("tick %d: %w", f.tick, err)
			}
			if applied {
				each(f.tick, q.body)
			}
		}
	}
	return nil
}

// forHero makes the body the client builds for a hero.
func forHero(hero uint64) func(d *decode.Decoder) (*decode.ClientBody, error) {
	return func(d *decode.Decoder) (*decode.ClientBody, error) { return d.BodyForHero(hero) }
}

// deathState is what a body's death script holds: whether state 2 and any spectating state are on, and the replay id.
type deathState struct {
	replaying, spectating bool
	id                    float64
}

func deathStateOf(b *decode.ClientBody) deathState {
	var out deathState
	for instance, index := range b.Instances {
		if index != deathGraph {
			continue
		}
		out.replaying = out.replaying || b.States[[2]int{instance, replayState}]
		for _, state := range spectateStates {
			out.spectating = out.spectating || b.States[[2]int{instance, state}]
		}
		if v, ok := b.Vars[[2]int{instance, replayIDVar}]; ok {
			out.id = expr.ToFloat(v, noReplayID)
		}
	}
	return out
}

// checkDeathView follows the dead player's death script from the death to the spectating.
func (rep *report) checkDeathView() *rule {
	r := &rule{name: "death_view", client: "after a death without a kill cam the view leaves the death camera by itself: state 2 (PlayReplay of 0x55E, which the handler 0x9bf220 ignores for the id -1) is never on without a replay, and the spectating states 72, 117 and 139 begin when the Wait after the true plug of graph 0x1CB n64 times out (live 2026-10-16: the view stayed until a button)"}
	if len(rep.games) != 2 || rep.fell == 0 {
		r.fail("the run has no death to judge")
		return r
	}
	timeout := 0.0
	if g := rep.s.deps.Graphs.Graph(deathGraph); g != nil {
		if ask := g.ByRID(skipNode); ask != nil {
			if links := ask.Links("m_truePlug"); len(links) > 0 {
				if wait := g.Node(links[0].Pos); wait != nil {
					timeout = data.Float(wait.Field("m_timeout.m_value"))
				}
			}
		}
	}
	if timeout <= 0 {
		r.fail("graph %04X has no Wait with a timeout after n%d", deathGraph, skipNode)
		return r
	}
	for i, g := range rep.games {
		body, _ := rep.games[0].bodyAt(rep.fell) // for its hero
		spectated := -1
		var last deathState
		err := rep.bodyChunks(g, rep.dead, forHero(body.hero), func(tick int, b *decode.ClientBody) {
			now := deathStateOf(b)
			if now != last {
				rep.deathLines = append(rep.deathLines, fmt.Sprintf("%7.2f s  %s: state 2 %v, spectating %v, replay id %.0f",
					float64(tick)*server.TickSeconds, g.name, now.replaying, now.spectating, now.id))
				last = now
			}
			if i != 0 || tick < rep.fell {
				return
			}
			r.checked++
			if now.replaying && now.id == noReplayID {
				r.fail("tick %d: state 2 is on without a replay", tick)
			}
			if now.spectating && spectated < 0 {
				spectated = tick
			}
		})
		if i != 0 { // the other game's copy is listed, not judged
			if err != nil {
				rep.deathLines = append(rep.deathLines, fmt.Sprintf("%s's copy of body %08X cannot be read: %v", g.name, rep.dead, err))
			}
			continue
		}
		if err != nil {
			r.fail("%s's body %08X cannot be read: %v", g.name, rep.dead, err)
			continue
		}
		r.checked++
		after := float64(spectated-rep.fell) * server.TickSeconds
		switch {
		case spectated < 0:
			r.fail("%s's spectating never began after the death of tick %d", g.name, rep.fell)
		case after < timeout-0.05 || after > timeout+0.3:
			r.fail("tick %d: the spectating began %.2f s after the death, not %.2f s", spectated, after, timeout)
		}
	}
	return r
}

// reportDir is where the reports are written: OPENWATCH_E2E_REPORT, else local/e2e of the repository.
func reportDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("OPENWATCH_E2E_REPORT")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "e2e")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeReports writes a file per run and summary.txt, and returns the summary.
func writeReports(t *testing.T, dir string, reports []*report) string {
	t.Helper()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var runs, rules strings.Builder
	fmt.Fprintf(&runs, "%d runs\n", len(reports))
	for _, rep := range reports {
		result := "PASS"
		if !rep.passed() {
			result = "FAIL"
		}
		fmt.Fprintf(&runs, "%s  %s  %s\n", result, rep.name, rep.firstFailure())
		var b strings.Builder
		fmt.Fprintf(&b, "%s\nmap %016X, mode %016X\n%s\n", rep.name, rep.spec.MapGUID, rep.spec.ModeGUID, result)
		if rep.err != nil {
			fmt.Fprintf(&b, "the run's error: %v\n", rep.err)
		}
		fmt.Fprintf(&b, "%d ticks, %.1f s, %d players\n", rep.tick, rep.seconds(), len(rep.games))
		for _, r := range rep.rules {
			fmt.Fprintf(&rules, "%s: %s  %s (%d checked, %d failed, %d unknown)\n", rep.name, r.verdict(), r.name, r.checked, r.failed, r.unknown)
			fmt.Fprintf(&b, "\n%s  %s: %d checked, %d failed, %d unknown\n  %s\n", r.verdict(), r.name, r.checked, r.failed, r.unknown, r.client)
			if r.first != "" {
				fmt.Fprintf(&b, "  first: %s\n", r.first)
			}
			for _, more := range r.more {
				fmt.Fprintf(&b, "  also: %s\n", more)
			}
			if r.firstUnknown != "" {
				fmt.Fprintf(&b, "  first unknown: %s\n  unknown: %s\n", r.firstUnknown, strings.Join(slices.Sorted(maps.Keys(r.unknowns)), ", "))
			}
		}
		var warnings []string
		if rep.log != nil {
			for _, line := range rep.log.lines {
				if strings.HasPrefix(line, "! ") {
					warnings = append(warnings, line)
				}
			}
		}
		for _, section := range []struct {
			heading string
			lines   []string
		}{
			{"the script", rep.done},
			{"voice lines (voice_line)", rep.voices},
			{"the payload's bar (payload_bar)", rep.barLines},
			{"the team (team_choice)", rep.sideLines},
			{"the death script (death_view)", rep.deathLines},
			{"concealment (body_concealed)", rep.concealLines},
			{"mechanisms (directed_push, button_reentry)", rep.mechanismLines},
			{"joins (join_waits)", rep.joinLines},
			{"the hack (emp_hacks_pack, detection_takes_no_pad)", rep.hackLines},
			{"the server's warnings", warnings},
		} {
			if len(section.lines) > 0 {
				fmt.Fprintf(&b, "\n%s:\n%s\n", section.heading, strings.Join(section.lines, "\n"))
			}
		}
		write(strings.NewReplacer(" ", "-", ":", "-", "/", "-", "'", "-").Replace(rep.name)+".txt", b.String())
	}
	summary := runs.String() + "\n" + rules.String()
	write("summary.txt", summary)
	return summary
}
