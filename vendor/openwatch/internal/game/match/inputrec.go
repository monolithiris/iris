// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"bytes"
	enchex "encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"openwatch/internal/game/commands"
	"openwatch/internal/jamcodec"
)

// The input recorder: every match writes <InputsDir>/<match>-inputs.jsonl, one JSON object a line, for tools/replay.py: the
// shared history's ring (history.go) written through; a reel cut also writes its own ticks' lines (dumpHistory).
// Lines ("t" names the kind):
//
//	{"t":"match","match":ID,"map":NAME,"map_guid":"0x..","mode":"0x..","card":"0x..","mode_name":NAME,"free_for_all":B,
//	    "team_sizes":[N,N],"seed":"N","build":COMMIT,
//	    "switches":{NAME:VALUE,..},"custom":{..}} the first line: the match's seed (OW174_SEED=N replays it), the build, the
//	    switches set when it was made and a custom game room's settings (Custom; left out for any other match) (matchLine);
//	    with "ai":[{"team":N,"level":N},..], "fill":true and "roles":{ROLE:N,..} when bots take seats (catalog.GameMap)
//	{"t":"join","p":NAME,"k":TICK,"account":"N","team":N,"hero":"0x.."} a player given a seat (AddPlayer: the hand-off's spec)
//	{"t":"tick","k":TICK,"now":SECONDS} an Update's tick and the time it was given (recordTick): a replay runs the same
//	    ticks at the same times
//	{"t":"loaded","p":NAME,"k":TICK},{"t":"leave","p":NAME,"k":TICK,"reason":TEXT} its map loaded (MapLoaded), it left (Leave)
//	{"t":"c","p":NAME,"f":FRAME,"b":BUTTONS,"fw":FWD,"r":RIGHT,"y":YAW,"pi":PITCH,"a":ACTION} one command frame of a
//	    human player as received (commands.Command; zero fields left out; yaw/pitch in the wire's s16 units, 65536 a turn)
//	{"t":"pos","p":NAME,"f":FRAME,"x":..,"y":..,"z":..,"yaw":..,"pitch":..} the body's place after that frame's step,
//	    every inputPoseEvery frames and after a hero change or a teleport (where a replay window starts)
//	{"t":"hero","p":NAME,"hero":NAME,"guid":"0x..","k":TICK} a hero pick or swap (k: the match tick)
//	{"t":"pick","k":TICK,"i":INDEX,"n":NUMBER} a random number of the mode graph's picks (STUConfigVarGetFixedRNGInt at table index
//	   INDEX, the place a Control match begins on): OW174_MODE_PICKS=INDEX=NUMBER replays it
//	{"t":"stage","p":NAME,"f":FRAME,"k":TICK,"stage":N} the mode's stage changed before this command frame of the player
//	{"t":"dg","p":NAME,"k":TICK,"cs":[[frame,b,fw,r,y,pi,a,viewdelay,subframe,clickyaw,clickpitch,hasclick,follows],..]}
//	    one TakeCommands call as received, at the match tick it came in (recordDatagram; the replay's exact input); "g":TICK
//	    when the server's grid had passed that tick (a stall: GridTick), the tick the commands' pace was judged against; "h":TICK
//	    the newest frame the client had acknowledged by then (FrameArrived), left out before any
//	{"t":"msg","p":NAME,"k":TICK,"kind":KIND,"e":ENTITY,"body":BODY,"v":JSON} a message of a human player beside its commands, at the match tick it
//	    came in (recordMessage): KIND game (21616, GameMessage), wheel (21608, WheelChoice), setting (21623, ChangeSetting),
//	    options (21604, HeroOptions), camera (21620, SaveCamera), spectate (42700, SpectateOptions); e and body the sender's entity and body then (a replay puts its own in their place);
//	    v the message as JSON text that keeps its types (encodeRecorded, decodeRecorded)
//	{"t":"bot","p":OWNER,"k":TICK,"hero":NAME,"team":"enemy|ally","passive":B,"puppet":B,"at":[x,y,z],"entity":N} a test bot put in
//	{"t":"botpress"...}, {"t":"teleport"...}, {"t":"ult"...}, {"t":"heal"...}, {"t":"cooldown"...}, {"t":"face"...}, {"t":"botsgone"...}
//	    the other test commands, each with its tick "k" (the test commands that change the mode, a kill or a bot's health are not
//	    recorded: the server's log names them)
//	{"t":"lost","p":NAME,"k":TICK,"f":TICK} the records of tick f never reached the player's client (FrameLost): the bodies it
//	    drew over the gap, which its shots and moves meet, are not the ones the server kept
//	{"t":"gamemodestart","k":TICK} a custom game room's owner started its game mode (StartGameMode, a lobby call)
//	{"t":"ai","k":TICK,"ai":[{"id":"0x..","hero":"0x..","team":N,"difficulty":N},..]} the room's AI players from then on (SetAI: Add AI, Remove AI or a move while the match plays)
//	{"t":"team","p":NAME,"k":TICK,"team":N} the lobby put the player on team N (ChangeTeam: a room owner's move, .team1)
//	{"t":"pause","p":NAME,"k":TICK,"on":B}, {"t":"dropped","p":NAME,"k":TICK} a room's pause asked (Pause), the player's game
//	    dropped (Disconnected; a room may pause for it)
//	{"t":"skin","p":NAME,"k":TICK,"hero":"0x..","theme":N,"golden":B}, {"t":"switchhero","p":NAME,"k":TICK,"guid":"0x.."} the
//	    lobby changed the hero's skin (SkinChanged) or the player's hero (SwitchHero)
//	{"t":"every","k":TICK,"n":N} the runner sends a datagram every N ticks from the tick after k (paceSends,
//	    server.EnvSendEvery); none while it is 1
//
// The frame is the command frame, the same number as the DLL desync csv's frame column. On by default;
// OW174_INPUT_RECORD=off turns it off, OW174_INPUT_DIR moves it (tools/autotest.py points it at its run folder).

// inputPoseEvery is how many command frames lie between two pose lines of a player; OW174_INPUT_POSE_EVERY=N (N >= 1)
// sets it, e.g. 1 for a pose every frame to set beside the client's entxf track of the body.
var inputPoseEvery = poseEvery(os.Getenv("OW174_INPUT_POSE_EVERY"))

func poseEvery(v string) uint32 {
	if n, err := strconv.Atoi(v); err == nil && n >= 1 {
		return uint32(n)
	}
	return 60
}

type inputRecorder struct {
	file *os.File
	// out holds the lines until the match's tick ends (flush): written one by one, a match of 12 made a few thousand writes a
	// second on its tick, and one of them now and then held the tick for ms (up to 7 ms measured). What it flushes goes to disk,
	// which writes it to the file off the tick.
	out    *bufio.Writer
	disk   *diskWriter
	failed bool
	line   []byte // the room of the "dg" and "c" lines: out and the history copy what they take of one (recordLine)
}

// diskWriter writes what the recording's buffer flushes to the file off the tick, in order: the flush's write on the tick took
// p50 0.017 ms, p99 0.057 ms (live trace, 2026-11-30), and nothing bounded it when the disk or a virus scan held it. The match
// never reads the file back; sync and close wait for every write handed over. A goroutine runs only while writes wait, so a
// recording dropped without close (a restart's old match: its players move on and never leave it) leaves none behind. A full
// queue makes the tick wait: no line is lost to a slow disk.
type diskWriter struct {
	file    *os.File
	mu      sync.Mutex
	queue   [][]byte       // the flushes handed over and not written, oldest first
	free    [][]byte       // the buffers the writer is through with, for Write to fill again
	writing bool           // a goroutine writes queue (run)
	pending sync.WaitGroup // the writes handed over and not done
}

// diskQueue is how many flushes may wait for the disk: two minutes of ticks, about 9 MB in a full match. MEASURED 2026-12-27 (live
// host, the slow-tick-worst trace): one write of a few lines took 4.2 s, 256 flushes filled the queue behind it, and the tick waited
// 104 ms. Every match writes to the same disk, so all of them would have waited at once.
const diskQueue = 1 << 13

func newDiskWriter(file *os.File) *diskWriter { return &diskWriter{file: file} }

// Write implements io.Writer for the bufio.Writer before it: p is copied, as bufio reuses it, into a buffer the writer is through
// with, so a flush makes no garbage.
func (d *diskWriter) Write(p []byte) (int, error) {
	d.mu.Lock()
	if len(d.queue) >= diskQueue { // the disk is minutes behind: the tick waits for it
		d.mu.Unlock()
		d.pending.Wait()
		d.mu.Lock()
	}
	var b []byte
	if n := len(d.free); n > 0 {
		b, d.free = d.free[n-1], d.free[:n-1]
	}
	d.queue = append(d.queue, append(b[:0], p...))
	d.pending.Add(1)
	if !d.writing {
		d.writing = true
		go d.run()
	}
	d.mu.Unlock()
	return len(p), nil
}

// run writes the queue to the file and ends when it is empty.
func (d *diskWriter) run() {
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.queue, d.writing = d.queue[:0], false
			d.mu.Unlock()
			return
		}
		p := d.queue[0]
		d.queue[0], d.queue = nil, d.queue[1:]
		d.mu.Unlock()
		_, _ = d.file.Write(p) // a failed write loses its lines, not every later one, as bufio's Reset did on the tick
		d.mu.Lock()
		if len(d.free) < diskQueue {
			d.free = append(d.free, p)
		}
		d.mu.Unlock()
		d.pending.Done()
	}
}

// inputsDir is where the input recordings go: OW174_INPUT_DIR, else the logs folder.
func inputsDir(logs string) string {
	if d := os.Getenv("OW174_INPUT_DIR"); d != "" {
		return d
	}
	return logs
}

// recordTick writes a "tick" line: the tick an Update runs and the time it is given. A live match's ticks are the server's,
// which began long before the match, and its time is the wall clock's, which a late or skipped tick moves off 16 ms a tick; a
// replay that counted its own from 1000 drew the first tick's pick 192 thousand ticks early and ended the assembly at
// another tick (CC39 of 2026-11-30).
func (m *Match) recordTick(now float64, tick int) {
	if !m.recording() {
		return
	}
	line := strconv.AppendInt([]byte(`{"k":`), int64(tick), 10)
	line = strconv.AppendFloat(append(line, `,"now":`...), now, 'g', -1, 64)
	line = append(line, `,"t":"tick"}`...)
	m.recordLine(map[string]any{"t": "tick", "k": tick, "now": now}, line)
}

// record keeps one line in the history and writes it.
func (m *Match) record(fields map[string]any) { m.recordLine(fields, nil) }

// recordLine is record with the line's JSON made by the caller, the bytes json.Marshal makes of fields (nil: it marshals them).
func (m *Match) recordLine(fields map[string]any, line []byte) {
	m.history.add(m.tick, fields, m.writeLine(fields, line))
}

// recording reports whether writeLine may write a line: a caller makes its JSON only then.
func (m *Match) recording() bool {
	return !m.inputs.failed && m.deps != nil && m.deps.InputsDir != ""
}

// writeLine writes one line (line, else fields marshalled) and answers its JSON, nil when none was written; the first opens the file
// and writes the match line.
func (m *Match) writeLine(fields map[string]any, line []byte) []byte {
	r := &m.inputs
	if !m.recording() {
		return nil
	}
	if r.file == nil {
		if os.Getenv("OW174_INPUT_RECORD") == "off" {
			r.failed = true
			return nil
		}
		path := filepath.Join(m.deps.InputsDir, m.recordingName()+"-inputs.jsonl")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			r.failed = true
			m.logf("input recording: %v", err)
			return nil
		}
		r.file, r.disk = file, newDiskWriter(file)
		r.out = bufio.NewWriterSize(r.disk, 64<<10)
		m.logf("input recording: %s", path)
		r.write(m.matchLine(), nil)
	}
	return r.write(fields, line)
}

// close ends the recording at the match's end (the last human left); later lines are dropped, not reopened. The file holds every
// line once it returns.
func (r *inputRecorder) close() {
	if r.file != nil {
		r.flush()
		r.disk.pending.Wait()
		_ = r.file.Close()
		r.file, r.out, r.disk = nil, nil, nil
	}
	r.failed = true
}

// flush hands the lines that wait to the file's writer (diskWriter): at the end of every tick (Match.Update), so the file holds every
// tick that ended once the writer is through (sync).
func (r *inputRecorder) flush() {
	if r.out != nil {
		_ = r.out.Flush()
	}
}

// sync waits until the file holds every line flush handed over: the match is over for the server (EndReplay), which may stop.
func (r *inputRecorder) sync() {
	if r.disk != nil {
		r.disk.pending.Wait()
	}
}

func (r *inputRecorder) write(fields map[string]any, line []byte) []byte {
	if line == nil {
		var err error
		if line, err = json.Marshal(fields); err != nil {
			return nil
		}
	}
	_, _ = r.out.Write(line)
	_ = r.out.WriteByte('\n')
	return line
}

// recordCommand writes a human player's command and, every inputPoseEvery frames or when posed is set, its pose.
// recordDatagram writes one "dg" line per TakeCommands call of a human player, before the queue: the match tick it came in
// (the last Update's), every command whole as received ([frame, buttons, fwd, right, yaw, pitch, action, view delay ms,
// subframe, click yaw, click pitch, has click 0/1, follows]). Commands run when they arrive, between the match's ticks, so
// a replay that hands each line to TakeCommands at its tick runs the same commands against the same carriers and holds.
func (m *Match) recordDatagram(p *Player, input []commands.Command) {
	if p.bot != nil || len(input) == 0 {
		return
	}
	p.ackedFrame = max(p.ackedFrame, p.ackedNext) // the acknowledgements so far count from this line on (FrameArrived)
	// on the stack: a datagram carries a few commands
	var room [8][13]int
	cs := room[:0]
	for _, c := range input {
		click := 0
		if c.HasClick {
			click = 1
		}
		cs = append(cs, [13]int{int(c.Frame), c.Buttons, c.Forward, c.Right, c.Yaw, c.Pitch, c.Action, c.Extra, c.Subframe, c.ClickYaw,
			c.ClickPitch, click, int(c.Follows)})
	}
	var grid int             // 0: no "g"
	if m.gridTick > m.tick { // a stall held the match's tick back: the pace judged against the grid's (GridTick)
		grid = m.gridTick
	}
	var line map[string]any
	var text []byte
	if m.writesLines() {
		text = datagramLine(m.inputs.line[:0], p.recordedName(), m.tick, grid, p.ackedFrame, cs)
		m.inputs.line = text
	} else {
		line = map[string]any{"t": "dg", "p": p.name, "k": m.tick, "cs": slices.Clone(cs)}
		if grid != 0 {
			line["g"] = grid
		}
		if p.ackedFrame != 0 {
			line["h"] = p.ackedFrame
		}
	}
	m.recordLine(line, text)
}

// writesLines reports whether the recording file is open, so a line given its JSON is written and the history keeps that
// JSON: a "c" or "dg" line then needs no fields (the history reads only a held kind's, history.go).
func (m *Match) writesLines() bool { return m.recording() && m.inputs.file != nil }

// The "dg" and "c" lines are a match's most (a few per command of every human), and json.Marshal of their maps was most of their
// cost; datagramLine and commandLine write the same bytes: the keys in sorted order, integers in decimal (strconv, as the encoder),
// the name as the encoder quotes it (recordedName). TestRecordedLinesAreMarshalsBytes holds them to json.Marshal.

// recordedName is the player's name as json.Marshal quotes it, made once a name.
func (p *Player) recordedName() []byte {
	if p.nameJSON == nil || p.nameJSONOf != p.name {
		p.nameJSON, _ = json.Marshal(p.name)
		p.nameJSONOf = p.name
	}
	return p.nameJSON
}

// datagramLine is json.Marshal of a "dg" line's fields: {"cs":[[..],..],"g":grid,"h":held,"k":tick,"p":name,"t":"dg"}, "g" and
// "h" only when not 0. It is appended to b.
func datagramLine(b, name []byte, tick, grid, held int, cs [][13]int) []byte {
	b = append(b, `{"cs":[`...)
	for i, c := range cs {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '[')
		for j, v := range c {
			if j > 0 {
				b = append(b, ',')
			}
			b = strconv.AppendInt(b, int64(v), 10)
		}
		b = append(b, ']')
	}
	b = append(b, ']')
	if grid != 0 {
		b = append(b, `,"g":`...)
		b = strconv.AppendInt(b, int64(grid), 10)
	}
	if held != 0 {
		b = append(b, `,"h":`...)
		b = strconv.AppendInt(b, int64(held), 10)
	}
	b = append(b, `,"k":`...)
	b = strconv.AppendInt(b, int64(tick), 10)
	b = append(b, `,"p":`...)
	b = append(b, name...)
	return append(b, `,"t":"dg"}`...)
}

// commandLine is json.Marshal of a "c" line's fields: the frame, the name and the command's fields that are not zero, in the keys'
// sorted order a, b, f, fw, p, pi, r, t, y. It is appended to b.
func commandLine(b, name []byte, c commands.Command) []byte {
	b = append(b, '{')
	field := func(key string, v int) {
		if v != 0 {
			b = append(b, key...)
			b = strconv.AppendInt(b, int64(v), 10)
			b = append(b, ',')
		}
	}
	field(`"a":`, c.Action)
	field(`"b":`, c.Buttons)
	b = append(b, `"f":`...)
	b = strconv.AppendUint(b, uint64(c.Frame), 10)
	b = append(b, ',')
	field(`"fw":`, c.Forward)
	b = append(b, `"p":`...)
	b = append(b, name...)
	b = append(b, ',')
	field(`"pi":`, c.Pitch)
	field(`"r":`, c.Right)
	b = append(b, `"t":"c"`...)
	if c.Yaw != 0 {
		b = append(b, `,"y":`...)
		b = strconv.AppendInt(b, int64(c.Yaw), 10)
	}
	return append(b, '}')
}

func (m *Match) recordCommand(p *Player, c commands.Command) {
	if p.bot != nil {
		return
	}
	var line map[string]any
	var text []byte
	if m.writesLines() {
		text = commandLine(m.inputs.line[:0], p.recordedName(), c)
		m.inputs.line = text
	} else {
		line = map[string]any{"t": "c", "p": p.name, "f": c.Frame}
		for k, v := range map[string]int{"b": c.Buttons, "fw": c.Forward, "r": c.Right, "y": c.Yaw, "pi": c.Pitch, "a": c.Action} {
			if v != 0 {
				line[k] = v
			}
		}
	}
	m.recordLine(line, text)
	if r := m.modePlay.mode; r != nil { // the mode's stage changes at their command frame: a replay holds its own timeline to them
		if st, ok := r.Stage(); ok && st+1 != p.inputStage {
			p.inputStage = st + 1
			m.record(map[string]any{"t": "stage", "p": p.name, "f": c.Frame, "k": m.tick, "stage": st})
		}
	}
	if p.inputPosed || c.Frame%inputPoseEvery == 0 {
		p.inputPosed = false
		m.recordPose(p, c.Frame)
	}
}

func (m *Match) recordPose(p *Player, frame uint32) {
	if p.mover == nil {
		return
	}
	at := p.mover.Position
	m.record(map[string]any{"t": "pos", "p": p.name, "f": frame, "x": round3(at[0]), "y": round3(at[1]), "z": round3(at[2]),
		"yaw": p.mover.Yaw, "pitch": p.mover.Pitch})
}

func round3(v float64) float64 { return float64(int64(v*1000+copysignHalf(v))) / 1000 }

func copysignHalf(v float64) float64 {
	if v < 0 {
		return -0.5
	}
	return 0.5
}

// The kinds of "msg" lines (recordMessage) and the Match methods that take them.
const (
	recordedGame     = "game"
	recordedWheel    = "wheel"
	recordedSetting  = "setting"
	recordedOptions  = "options"
	recordedCamera   = "camera"
	recordedSpectate = "spectate"
)

// recordMessage writes a "msg" line for a message of a human player that is not a command (a game message, a wheel choice,
// a setting, the hero options) as it came in, at the match tick, so a replay hands it to the same method between the same
// ticks: an emote or a voice line then runs in the replay as it ran live.
func (m *Match) recordMessage(p *Player, kind string, value jamcodec.Message) {
	if p == nil || p.bot != nil {
		return
	}
	line := map[string]any{"t": "msg", "p": p.name, "k": m.tick, "kind": kind, "e": p.entity, "v": encodeRecorded(value)}
	if p.hasBody {
		line["body"] = p.body
	}
	m.record(line)
}

// encodeRecorded writes a codec message as JSON text that decodeRecorded reads back with its types: integers as exact JSON
// numbers, floats as {"$f32": x} or {"$f64": x}, bytes as {"$b": hex}, messages as objects, lists as arrays.
func encodeRecorded(value jamcodec.Message) string {
	line, err := json.Marshal(recordedValue(value))
	if err != nil {
		return "{}"
	}
	return string(line)
}

func recordedValue(v any) any {
	switch x := v.(type) {
	case jamcodec.Message:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = recordedValue(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = recordedValue(item)
		}
		return out
	case []byte:
		return map[string]any{"$b": enchex.EncodeToString(x)}
	case float32:
		return map[string]any{"$f32": x}
	case float64:
		return map[string]any{"$f64": x}
	}
	return v
}

// decodeRecorded reads a message encodeRecorded wrote: integers come back as json.Number (jamcodec.Int and Uint read them),
// floats as float32/float64, bytes as []byte.
func decodeRecorded(text string) (jamcodec.Message, error) {
	d := json.NewDecoder(bytes.NewReader([]byte(text)))
	d.UseNumber()
	var raw map[string]any
	if err := d.Decode(&raw); err != nil {
		return nil, err
	}
	v, err := decodedValue(raw)
	if err != nil {
		return nil, err
	}
	msg, _ := v.(jamcodec.Message)
	return msg, nil
}

func decodedValue(v any) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 1 {
			if s, ok := x["$b"].(string); ok {
				return enchex.DecodeString(s)
			}
			if n, ok := x["$f32"].(json.Number); ok {
				f, err := strconv.ParseFloat(n.String(), 32)
				return float32(f), err
			}
			if n, ok := x["$f64"].(json.Number); ok {
				return strconv.ParseFloat(n.String(), 64)
			}
		}
		out := make(jamcodec.Message, len(x))
		for k, item := range x {
			d, err := decodedValue(item)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			out[k] = d
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			d, err := decodedValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = d
		}
		return out, nil
	}
	return v, nil
}

// modePick logs and records a random number the mode graph's picks first took (modescript.Config.OnPick), so a replay
// can pin it (OW174_MODE_PICKS).
func (m *Match) modePick(index int, number uint32) {
	m.logf("mode graph: pick number %d at table index %d (OW174_MODE_PICKS=%d=%d replays it)", number, index, index, number)
	m.record(map[string]any{"t": "pick", "k": m.tick, "i": index, "n": number})
}
