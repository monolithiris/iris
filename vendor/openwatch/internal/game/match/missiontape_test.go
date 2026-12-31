// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// The mission snapshots (docs/ARCHIVES-SNAPSHOTS.md): a headless mission run that writes down, at each of its key moments, what
// the server has set and what one player's client was sent, and compares each with a golden file under
// testdata/snapshots/<mission>/. They record what the server does now, wrong things included; a change of one is a change of
// what the client is shown, which a later batch makes only with its reason. OPENWATCH_UPDATE_GOLDEN=1 rewrites them.
//
// The tape reads the wire with the tree's own model of a client (package clientview, viewOf): the entity updates the viewer's
// outbox was given, applied in order; the creates' records are built when they are queued, for their components. The reliable
// messages are the outbox's, with the fields the codec gives them.

// snapshotHeader says how a snapshot is normalised; every file begins with it.
const snapshotHeader = `# Normalised: an entity is named by what it is, not by its id: "mode" (the game mode entity), "player:<name>" (a player's
# own entity), "body:<name>" (a player's body), else "<definition>#<n>" (the n-th entity of that 003 definition, by the low 32
# bits of its GUID in hex, the run made or sent, from 1) or "placeable:<index>" (a map placeable); an id the run never named is
# "?". Ticks, times and the command frame a message carries are left out (the order of the moments is the index's); a graph
# instance is named by its graph and the order of its instance id among the entity's instances of that graph; a state by its
# m_states index and its node's class; a component by its index and the client's component classes of it; a message by its
# id in decimal; an integer above 0xFFFF is in hex, floats have six significant digits, places two decimals.
`

// tapeDelay is how many ticks after its moment a snapshot is taken: the frames the moment made have reached the client by then.
// An arrival's is shorter (arrivalDelay): some made entities are gone within half a second.
const (
	tapeDelay    = 31
	arrivalDelay = 4
)

// tapeMission is what a mission's snapshot run asks of its mission.
type tapeMission struct {
	name string
	// phase is the mission's own phase number (its objective director's or flow's variable), -1 before it has one.
	phase func(a *bench) int
	// special reports whether a unit of the definition is the mission's special unit, for the kill feed's second moment.
	special func(definition uint64) bool
	// keep, when set, takes only the moments whose key it accepts (a defeat run keeps its own few).
	keep func(key string) bool
}

// tapeMoment is a moment waiting for its snapshot.
type tapeMoment struct {
	key, what string
	at, due   int    // the tick it happened in, and the tick its snapshot is taken in
	subject   uint32 // the entity it is of (0: none)
	sent      int    // the first message of its window
}

// tape is one mission run's snapshots.
type tape struct {
	possessed possessorModel // the client's possessor table (possessors)
	t         *testing.T
	a         *bench
	viewer    *Player
	view      *clientview.Client
	box       *testBox
	mission   tapeMission

	read     int // the outbox's entity updates seen
	labels   map[uint32]string
	counts   map[uint64]int
	creates  map[uint32]*servertest.Create // each entity's last create, as the end-to-end check's reader reads it
	arrived  map[uint64]bool               // the definitions whose first create was seen
	modeSeen map[int]bool                  // the mode entity's graphs the client has had an instance of

	stage, phase int
	down         map[*Player]bool
	downed       bool
	raised       bool
	killed       map[bool]bool // ordinary (false) and special (true) kills seen
	dead         map[uint32]bool
	over, played bool

	pending  []tapeMoment
	index    []string
	lastSent int // the first message since the last snapshot, for the index's counts
	files    map[string]bool
	acked    map[*testBox]int // how much of each player's outbox its client has acknowledged
	// tickSent is how many messages the viewer had been sent when this tick began: a moment's window opens there, so that the
	// messages of the tick it happened in (a kill's notice) are in it.
	tickSent int
}

// newTape starts the snapshots of a bench whose viewer has an outbox; call it before the match runs.
func newTape(t *testing.T, a *bench, viewer *Player, mission tapeMission) *tape {
	tp := &tape{t: t, a: a, viewer: viewer, box: a.boxes[viewer], mission: mission, labels: map[uint32]string{},
		counts: map[uint64]int{}, creates: map[uint32]*servertest.Create{}, arrived: map[uint64]bool{}, modeSeen: map[int]bool{},
		stage: -2, phase: -2, down: map[*Player]bool{}, killed: map[bool]bool{}, dead: map[uint32]bool{}, files: map[string]bool{}, acked: map[*testBox]int{}}
	tp.view = viewOf(t, a, viewer)
	tp.labels[GameModeEntity] = "mode"
	before := a.onTick
	a.onTick = func() {
		if before != nil {
			before()
		}
		tp.tick()
	}
	return tp
}

// tick notes this tick's moments and writes the snapshots that are due.
func (tp *tape) tick() {
	a := tp.a
	tp.acknowledge()
	tp.nameServerEntities()
	for ; tp.read < len(tp.box.entities); tp.read++ {
		u := tp.box.entities[tp.read]
		if u.Op != world.OpCreate || u.Build == nil {
			continue
		}
		record, err := u.Build(0)
		if err != nil {
			continue
		}
		raw, err := record.Bytes()
		if err != nil {
			continue
		}
		created, err := servertest.ReadCreate(raw)
		if err != nil {
			tp.t.Fatalf("the create of entity %08X does not read: %v", u.Entity, err)
		}
		tp.creates[u.Entity] = created
		if record.Definition == 0 {
			continue
		}
		tp.nameDefinition(u.Entity, record.Definition)
		if !tp.arrived[record.Definition] {
			tp.arrived[record.Definition] = true
			tp.noteAfter(fmt.Sprintf("arrival-%X", uint32(record.Definition)), "the first create of definition "+tapeHex(record.Definition)+" sent", u.Entity, arrivalDelay)
		}
	}
	if s := a.m.stage(); s != tp.stage {
		tp.stage = s
		key := fmt.Sprintf("stage-%d", s)
		if s < 0 {
			key = "stage-none"
		}
		tp.note(key, fmt.Sprintf("the mode graph's stage becomes %d", s), 0)
	}
	if p := tp.mission.phase(a); p != tp.phase {
		tp.phase = p
		if p >= 0 {
			tp.note(fmt.Sprintf("phase-%d", p), fmt.Sprintf("the mission's phase becomes %d", p), 0)
		}
	}
	if tp.view.Exists(GameModeEntity) {
		if e := tp.view.Entity(GameModeEntity); e.Body != nil {
			for _, g := range slices.Sorted(maps.Values(e.Body.Instances)) {
				if !tp.modeSeen[g] {
					tp.modeSeen[g] = true
					tp.note(fmt.Sprintf("mode-graph-%X", g), fmt.Sprintf("the client is sent the mode entity's first instance of graph 0x%X", g), 0)
				}
			}
		}
	}
	for _, p := range a.m.players {
		if p.gone || !p.hasBody || p.team != tp.viewer.team { // the players, not the mission's units
			continue
		}
		dead := a.m.combat.IsDead(p)
		if dead && !tp.down[p] && !tp.downed {
			tp.downed = true
			tp.note("down", "a player goes down: "+p.name, p.body)
		}
		if !dead && tp.down[p] && !tp.raised {
			tp.raised = true
			tp.note("raised", "a downed player is raised: "+p.name, p.body)
		}
		tp.down[p] = dead
	}
	tp.noteKills()
	if a.m.over() && !tp.over {
		tp.over = true
		what := "defeat"
		if team, named := a.m.wonBy(); named && team == tp.viewer.team {
			what = "victory"
		}
		tp.note(what, "the match is over: "+what, 0)
	}
	if a.m.played && !tp.played {
		tp.played = true
		tp.note("end-board", "the mode's sequencer plays the end of the match (the end board)", 0)
	}
	var waiting []tapeMoment
	for _, m := range tp.pending {
		if a.tick >= m.due {
			tp.write(m)
		} else {
			waiting = append(waiting, m)
		}
	}
	tp.pending = waiting
	tp.tickSent = len(tp.box.sent)
}

// tapeTrip is the round trip of every client of a snapshot run, in ticks: each acknowledges what it is sent this long after it
// was queued (the transport's acks, server.Client.acked), as a client on the same machine does (about 16 ms, the server log's
// round trips of a local run). Without acks the server builds no body or mode frames past the first.
const tapeTrip = 1

// acknowledge tells the streams of what every player's client was sent tapeTrip ticks ago that it arrived (bench.ackDelay).
func (tp *tape) acknowledge() {
	for _, p := range tp.a.m.players {
		box := tp.a.boxes[p]
		if box == nil {
			continue
		}
		n := tp.acked[box]
		for ; n < len(box.entities) && box.ticks[n] <= tp.a.tick-tapeTrip; n++ {
			if s, ok := box.entities[n].Stream.(interface{ Arrived(int) }); ok && box.entities[n].Stream != nil {
				s.Arrived(box.entities[n].ChunkLast)
			}
		}
		tp.acked[box] = n
	}
}

// noteKills notes the first death of an ordinary unit and of a special one: the made bodies of the other team.
func (tp *tape) noteKills() {
	a := tp.a
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			if !e.Body || a.m.madeTeam(e) == tp.viewer.team || !e.Died() || tp.dead[e.ID] {
				continue
			}
			tp.dead[e.ID] = true
			tp.noteKill(e.ID, e.Definition)
		}
	}
}

func (tp *tape) noteKill(entity uint32, kind uint64) {
	special := tp.mission.special(kind)
	if tp.killed[special] {
		return
	}
	tp.killed[special] = true
	key, what := "kill-ordinary", "the first death of an ordinary unit"
	if special {
		key, what = "kill-special", "the first death of the mission's special unit"
	}
	tp.note(key, what+" ("+tapeHex(kind)+")", entity)
}

// note queues a moment's snapshot, taken tapeDelay ticks on; a moment of a key already written is not taken again.
func (tp *tape) note(key, what string, subject uint32) { tp.noteAfter(key, what, subject, tapeDelay) }

func (tp *tape) noteAfter(key, what string, subject uint32, delay int) {
	if tp.files[key] || tp.mission.keep != nil && !tp.mission.keep(key) {
		return
	}
	tp.files[key] = true
	tp.pending = append(tp.pending, tapeMoment{key: key, what: what, at: tp.a.tick, due: tp.a.tick + delay, subject: subject, sent: tp.tickSent})
}

// finish writes the moments still waiting and the index, and compares the index with its golden.
func (tp *tape) finish(unreached ...string) {
	for _, m := range tp.pending {
		tp.write(m)
	}
	tp.pending = nil
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: the moments of the snapshot run, in the order they came, with the reliable messages sent to the viewer\n", tp.mission.name)
	b.WriteString("# between the moment before and this one (message id x count).\n")
	b.WriteString(snapshotHeader)
	for _, line := range tp.index {
		b.WriteString(line + "\n")
	}
	for _, u := range unreached {
		b.WriteString("not reached: " + u + "\n")
	}
	tp.check("index.txt", b.String())
}

// check compares one snapshot with its golden file.
func (tp *tape) check(name, text string) {
	dir := filepath.Join("testdata", "snapshots", tp.mission.name)
	if os.Getenv(testutil.UpdateGoldenEnv) == "1" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			tp.t.Fatal(err)
		}
	}
	testutil.CheckGolden(tp.t, filepath.Join("snapshots", tp.mission.name, name), []byte(text))
}

// write takes a moment's snapshot now.
func (tp *tape) write(m tapeMoment) {
	a := tp.a
	var b strings.Builder
	fmt.Fprintf(&b, "# %s, %s: %s\n", tp.mission.name, m.key, m.what)
	b.WriteString(snapshotHeader)
	fmt.Fprintf(&b, "\nserver: stage %d, phase %d, over %v\n", a.m.stage(), tp.mission.phase(a), a.m.over())
	for _, p := range a.m.players {
		if p.gone || p.team != tp.viewer.team {
			continue
		}
		health := "none"
		if v := a.m.combat.VitalsOf(p); p.hasBody && v != nil {
			health = tapeNum(v.Total())
		}
		fmt.Fprintf(&b, "  player %s: hero %s, team %d, body %v, dead %v, health %s\n", p.name, tapeHex(p.hero.GUID), p.team, p.hasBody,
			p.hasBody && a.m.combat.IsDead(p), health)
	}
	b.WriteString(tp.units())
	b.WriteString("\nclient: entities it has, by kind\n")
	b.WriteString(tp.census())
	if m.subject != 0 {
		fmt.Fprintf(&b, "\nclient: the moment's entity\n")
		b.WriteString(tp.entity(m.subject, true))
		b.WriteString(tp.possessors(m.subject))
	}
	b.WriteString("\nclient: the mode entity\n")
	b.WriteString(tp.entity(GameModeEntity, true))
	b.WriteString("\nclient: the map objects that have a state on or a health bar (doors, terminals, the payload)\n")
	b.WriteString(tp.objects())
	b.WriteString("\nclient: the viewer's own entity (its controller: the hero select, the line-up, the HUD)\n")
	b.WriteString(tp.entity(tp.viewer.entity, true))
	if tp.viewer.hasBody && m.subject != tp.viewer.body {
		b.WriteString("\nclient: the viewer's body\n")
		b.WriteString(tp.entity(tp.viewer.body, false))
	}
	fmt.Fprintf(&b, "\nmessages sent to the viewer in the moment's tick and the %d ticks after it\n", m.due-m.at)
	ids := map[uint32]int{}
	for _, s := range tp.box.sent[m.sent:] {
		fmt.Fprintf(&b, "  %s %s\n", messageName(s.id), tp.message(s.id, s.value))
	}
	for _, s := range tp.box.sent[tp.lastSent:] {
		ids[s.id]++
	}
	var counts []string
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		counts = append(counts, fmt.Sprintf("%d x%d", id, ids[id]))
	}
	tp.lastSent = len(tp.box.sent)
	tp.index = append(tp.index, fmt.Sprintf("%s.txt: %s; messages %s", m.key, m.what, strings.Join(counts, ", ")))
	tp.check(m.key+".txt", b.String())
	tp.t.Logf("snapshot %s at %.1f s", m.key, a.now-1000)
}

// possessors is the entity's entry in the client's possessor table (clientPossessors: body -> controller, filed by an update
// of 44 alone), which the kill feed's victim and a body's graphs read through DB742151: its controller when it is a body. (The
// other way, a controller's bodies, would list the gone bodies of the units that held the same entity before it.)
func (tp *tape) possessors(id uint32) string {
	link, ok := tp.possessed.take(tp.t, tp.box)[id]
	if !ok {
		return ""
	}
	return "    possessor (the client's table, 44 by an update): " + tp.label(link.controller) + "\n"
}

// units is the server's units: the made bodies of the other team, living, by kind.
func (tp *tape) units() string {
	a := tp.a
	alive := map[string]int{}
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			if e.Body && a.m.madeTeam(e) != tp.viewer.team && !e.Died() {
				alive["made "+tapeHex(e.Definition)]++
			}
		}
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(alive)) {
		fmt.Fprintf(&b, "  living %s: %d\n", k, alive[k])
	}
	return b.String()
}

// objects is each map placeable the client has with a state on or a health bar: its health and its states on, by graph.
func (tp *tape) objects() string {
	var lines []string
	for _, id := range tp.view.IDs() {
		e := tp.view.Entity(id)
		if !e.Created || e.Placeable == 0 {
			continue
		}
		var parts []string
		if now, most, known := tp.view.Health(id); known {
			parts = append(parts, fmt.Sprintf("health bar %s of %s", tapeNum(now), tapeNum(most)))
		}
		if e.Body != nil {
			byGraph := map[int][]string{}
			for key, active := range e.Body.States {
				if g, ok := e.Body.Instances[key[0]]; ok && active {
					byGraph[g] = append(byGraph[g], tp.stateName(g, key[1]))
				}
			}
			for _, g := range slices.Sorted(maps.Keys(byGraph)) {
				slices.Sort(byGraph[g])
				parts = append(parts, fmt.Sprintf("graph 0x%X on %v", g, byGraph[g]))
			}
		}
		if len(parts) > 0 {
			lines = append(lines, fmt.Sprintf("  placeable:%d: %s\n", e.Placeable, strings.Join(parts, "; ")))
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "")
}

// census is how many entities the client has of each definition (placeables together).
func (tp *tape) census() string {
	have := map[string]int{}
	for _, id := range tp.view.IDs() {
		e := tp.view.Entity(id)
		if !e.Created {
			continue
		}
		switch {
		case e.Placeable != 0:
			have["placeables"]++
		default:
			have[fmt.Sprintf("%X", e.Definition)]++
		}
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(have)) {
		fmt.Fprintf(&b, "  %s: %d\n", k, have[k])
	}
	return b.String()
}

// entity is the client's entity: its create, its health, its graph instances with their states and variables, and the server's
// team for it.
func (tp *tape) entity(id uint32, vars bool) string {
	var b strings.Builder
	e := tp.view.Entity(id)
	fmt.Fprintf(&b, "  %s:", tp.label(id))
	if e == nil {
		b.WriteString(" never sent\n")
		return b.String()
	}
	if !e.Created {
		b.WriteString(" not created on the client;")
	}
	fmt.Fprintf(&b, " at %s\n", tapePlace(e.Position))
	if c := tp.creates[id]; c != nil {
		b.WriteString(tp.create(c))
	}
	if team, ok := tp.serverTeam(id); ok {
		fmt.Fprintf(&b, "    team (server) %d\n", team)
	}
	if now, most, known := tp.view.Health(id); known {
		fmt.Fprintf(&b, "    health bar %s of %s\n", tapeNum(now), tapeNum(most))
	}
	if e.Body == nil {
		return b.String()
	}
	byGraph := map[int][]int{}
	for inst, g := range e.Body.Instances {
		byGraph[g] = append(byGraph[g], inst)
	}
	names := map[int]string{0: "entity"}
	for _, g := range slices.Sorted(maps.Keys(byGraph)) {
		insts := byGraph[g]
		slices.Sort(insts)
		for k, inst := range insts {
			names[inst] = fmt.Sprintf("0x%X#%d", g, k+1)
		}
	}
	for _, g := range slices.Sorted(maps.Keys(byGraph)) {
		for _, inst := range byGraph[g] {
			var on []string
			for key, active := range e.Body.States {
				if key[0] == inst && active {
					on = append(on, tp.stateName(g, key[1]))
				}
			}
			slices.Sort(on)
			fmt.Fprintf(&b, "    graph %s: on %v\n", names[inst], on)
		}
	}
	if !vars {
		return b.String()
	}
	var lines []string
	for key, v := range e.Body.Vars {
		owner, ok := names[key[0]]
		if !ok {
			owner = "?"
		}
		lines = append(lines, fmt.Sprintf("    var %s #%d = %s", owner, key[1], tp.value(v)))
	}
	slices.Sort(lines)
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	return b.String()
}

// create is a create record as the client reads it: what it makes, its flags, skin and place, and every component it carries
// with the fields it sets, each component named by the client's component classes of its index (clientcomp.ClassComponent).
func (tp *tape) create(c *servertest.Create) string {
	var b strings.Builder
	if c.Placeable {
		fmt.Fprintf(&b, "    create: placeable %d", c.Index)
	} else {
		fmt.Fprintf(&b, "    create: definition %X", c.Definition)
	}
	fmt.Fprintf(&b, ", flags 0x%02X, skin theme 0x%X golden %v, at %s\n", c.Flags, c.SkinTheme, c.Golden,
		tapePlace([3]float64{float64(c.Position[0]), float64(c.Position[1]), float64(c.Position[2])}))
	for _, index := range slices.Sorted(maps.Keys(c.Components)) {
		fields := c.Components[index]
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			parts = append(parts, fmt.Sprintf("%d:%s", k, tp.value(fields[k])))
		}
		fmt.Fprintf(&b, "    component %d %s: %s\n", index, componentName(index), strings.Join(parts, " "))
	}
	return b.String()
}

// componentName is the client's component classes of a component index, by name.
func componentName(index int) string {
	var names []string
	for class, i := range clientcomp.ClassComponent {
		if int(i) == index {
			names = append(names, strings.TrimPrefix(class, "STU"))
		}
	}
	if len(names) == 0 {
		return "(no class)"
	}
	slices.Sort(names)
	return "(" + strings.Join(names, ", ") + ")"
}

// stateName is a state of a graph by its m_states index and its node's class.
func (tp *tape) stateName(graphIndex, state int) string {
	if g := tp.a.m.deps.Graphs.Graph(graphIndex); g != nil && state < len(g.States) && g.States[state] != nil {
		return fmt.Sprintf("s%d:%s", state, strings.TrimPrefix(g.States[state].Class, "STUStatescriptState"))
	}
	return fmt.Sprintf("s%d", state)
}

// serverTeam is the team the server has for a player's body or a made entity.
func (tp *tape) serverTeam(id uint32) (int, bool) {
	a := tp.a
	for _, p := range a.m.players {
		if p.hasBody && p.body == id {
			return p.team, true
		}
	}
	if a.m.made != nil {
		if e := a.m.made.Get(id); e != nil {
			return a.m.madeTeam(e), true
		}
	}
	return 0, false
}

// nameServerEntities names the players' entities and bodies and the made entities the run has made.
func (tp *tape) nameServerEntities() {
	a := tp.a
	for _, p := range a.m.players {
		if _, ok := tp.labels[p.entity]; !ok && p.entity != 0 {
			tp.labels[p.entity] = "player:" + p.name
		}
		if p.hasBody {
			if l, ok := tp.labels[p.body]; !ok || !strings.HasPrefix(l, "body:") {
				tp.labels[p.body] = "body:" + p.name
			}
		}
	}
	if a.m.made != nil {
		for e := range a.m.made.Each() {
			tp.nameDefinition(e.ID, e.Definition)
		}
	}
}

func (tp *tape) nameDefinition(id uint32, definition uint64) {
	if _, ok := tp.labels[id]; ok {
		return
	}
	tp.counts[definition]++
	tp.labels[id] = fmt.Sprintf("%X#%d", uint32(definition), tp.counts[definition])
}

// label is an entity's name in a snapshot.
func (tp *tape) label(id uint32) string {
	if l, ok := tp.labels[id]; ok {
		return l
	}
	if e := tp.view.Entity(id); e != nil && e.Placeable != 0 {
		return fmt.Sprintf("placeable:%d", e.Placeable)
	}
	return "?"
}

// value is a variable's or a message field's value with its entities named.
func (tp *tape) value(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case expr.Entity:
		return "entity " + tp.label(x.ID)
	case expr.Array:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = tp.value(e)
		}
		return "[" + strings.Join(parts, " ") + "]"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = tp.value(e)
		}
		return "[" + strings.Join(parts, " ") + "]"
	case map[string]any:
		parts := make([]string, 0, len(x))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			parts = append(parts, k+":"+tp.value(x[k]))
		}
		return "{" + strings.Join(parts, " ") + "}"
	case expr.Vec3:
		return "(" + tapeNum(x.X) + " " + tapeNum(x.Y) + " " + tapeNum(x.Z) + ")"
	case float64:
		return tapeNum(x)
	case float32:
		return tapeNum(float64(x))
	case expr.Asset:
		return "asset " + tapeHex(x.GUID)
	case uint64:
		return tp.idOrNumber(x)
	case uint32:
		return tp.idOrNumber(uint64(x))
	case int64:
		return tp.idOrNumber(uint64(x))
	case int:
		return tp.idOrNumber(uint64(x))
	}
	return fmt.Sprint(v)
}

// idOrNumber names an integer that is the id of an entity the run named (a message's entity field), else writes the number
// (in hex above 0xFFFF: a GUID, a filter word, a hash).
func (tp *tape) idOrNumber(n uint64) string {
	if n > 0xFFFF && n <= math.MaxUint32 {
		if l, ok := tp.labels[uint32(n)]; ok {
			return "entity " + l
		}
	}
	if n > 0xFFFF {
		return fmt.Sprintf("0x%X", n)
	}
	return strconv.FormatUint(n, 10)
}

// messageNames are the reliable messages the tree documents (package combat's and comms' notes, the end-to-end check's rules), by
// their ids.
var messageNames = map[uint32]string{
	20308: "player card",
	25000: "hit taken",
	25001: "hit made (ClientInCombat)",
	25004: "death notice",
	25005: "kill notice",
	27500: "voice line",
}

// messageFrames are the fields of a message that hold a command frame, which the snapshots leave out (25001's u32 frame).
var messageFrames = map[uint32]string{25001: "+0x84"}

// defeatMoments are the moments a defeat run keeps: the stages, the downs, the defeat and the end board.
func defeatMoments(key string) bool {
	return strings.HasPrefix(key, "stage-") || key == "down" || key == "defeat" || key == "victory" || key == "end-board"
}

// tapeDefeat is a mission's defeat run: the same mission under another name, with its own few moments.
func tapeDefeat(m tapeMission) tapeMission {
	m.name += "-defeat"
	m.keep = defeatMoments
	return m
}

func messageName(id uint32) string {
	if name, ok := messageNames[id]; ok {
		return fmt.Sprintf("%d %s", id, name)
	}
	return strconv.Itoa(int(id))
}

// message is a message's fields with its entities named and its frame left out.
func (tp *tape) message(id uint32, value map[string]any) string {
	if frame, ok := messageFrames[id]; ok {
		if _, has := value[frame]; has {
			value = maps.Clone(value)
			value[frame] = "frame"
		}
	}
	return tp.value(value)
}

func tapeHex(n uint64) string { return fmt.Sprintf("%X", n) }

func tapeNum(x float64) string { return strconv.FormatFloat(x, 'g', 6, 64) }

func tapePlace(at [3]float64) string { return fmt.Sprintf("(%.2f %.2f %.2f)", at[0], at[1], at[2]) }

// snapshotDefeat is a defeat run's drive: five seconds into play every player is killed (combat.Kill), and the match runs on,
// nobody raising anybody, until its end board or 180 s.
func snapshotDefeat(t *testing.T, a *bench, players []*Player) {
	t.Helper()
	a.run(5)
	for _, p := range players {
		a.m.combat.Kill(p, nil)
	}
	for deadline := a.now + 180; a.now < deadline && !a.m.played; {
		a.step()
	}
	if !a.m.played {
		t.Fatalf("no end board 180 s after the squad was killed: over %v, stage %d", a.m.over(), a.m.stage())
	}
	a.run(1)
}
