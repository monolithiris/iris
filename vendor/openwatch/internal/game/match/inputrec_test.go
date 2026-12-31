// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/commands"
	"openwatch/internal/logx"
)

// TestInputRecording: the match line first, then one line per human command with the fields as received (zero ones left
// out), a bot's commands not at all, a pose line at the frames inputPoseEvery divides, and nothing after the match's end.
func TestInputRecording(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on") // TestMain turns it off for the other tests
	dir := t.TempDir()
	m := &Match{deps: &Deps{InputsDir: dir, Log: logx.New(io.Discard)}}
	m.id[0], m.id[1] = 1, 2
	p := &Player{m: m, name: "probe"}
	m.recordCommand(p, commands.Command{Frame: 7, Buttons: 0x40, Forward: 127, Yaw: -300, Pitch: 12})
	m.recordCommand(&Player{m: m, name: "bot", bot: &heroBot{}}, commands.Command{Frame: 8})
	m.recordCommand(p, commands.Command{Frame: 8})
	m.inputs.close()                                           // the match ended
	m.recordCommand(p, commands.Command{Frame: 9, Buttons: 1}) // after the end: dropped
	f, err := os.Open(filepath.Join(dir, "00000000000000010000000000000002-inputs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []map[string]any
	for s := bufio.NewScanner(f); s.Scan(); {
		var v map[string]any
		if err := json.Unmarshal(s.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, v)
	}
	if len(lines) != 3 || lines[0]["t"] != "match" || lines[1]["f"] != 7.0 || lines[1]["b"] != 64.0 || lines[1]["fw"] != 127.0 ||
		lines[1]["y"] != -300.0 || lines[1]["pi"] != 12.0 || lines[1]["r"] != nil || lines[2]["f"] != 8.0 || lines[2]["p"] != "probe" {
		t.Fatalf("lines %v", lines)
	}
}

// A match a restart retires writes the lines it holds to its input file before the new match (same id, same file) writes its own,
// closes the file and reads as ended; a later line, from a leave of one of its old players, is dropped, not written after the new
// match's lines. Catches: the old match's last lines lost or written in the middle of the new match's, or its file kept open.
func TestARetiredMatchClosesItsInputFile(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on")
	m := &Match{deps: &Deps{InputsDir: t.TempDir(), Log: logx.New(io.Discard)}}
	m.writeLine(map[string]any{"t": "a"}, nil) // the match line and this wait in the buffer: no tick flushed them
	path := m.inputs.file.Name()
	m.Retire()
	if !m.Ended() || m.inputs.file != nil {
		t.Fatalf("after Retire: ended %v, file still open %v", m.Ended(), m.inputs.file != nil)
	}
	if m.writeLine(map[string]any{"t": "leave"}, nil) != nil {
		t.Fatal("a line after Retire was written")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lines := slices.DeleteFunc(strings.Split(string(raw), "\n"), func(s string) bool { return s == "" }); len(lines) != 2 ||
		lines[1] != `{"t":"a"}` {
		t.Fatalf("the file holds %q, want the match line and the line the buffer held", lines)
	}
}

// A disk writer runs a goroutine only while writes wait: a recording its match drops without close (a restart's old match) leaves
// no goroutine behind, and a write after it went idle starts one again, in order. Catches: a writer that stays (one goroutine and
// its buffers kept for every restart), or one that never starts again.
func TestADiskWriterLeavesNoGoroutineWhenIdle(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "w"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	d := newDiskWriter(file)
	idle := func(when string) {
		t.Helper()
		d.pending.Wait()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			d.mu.Lock()
			writing := d.writing
			d.mu.Unlock()
			if !writing {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the writer's goroutine still runs with nothing to write", when)
			}
		}
	}
	want := []byte{}
	for round := range 3 {
		for i := range 50 {
			line := []byte(strconv.Itoa(round*100+i) + "\n")
			want = append(want, line...)
			if _, err := d.Write(line); err != nil {
				t.Fatal(err)
			}
		}
		idle("round " + strconv.Itoa(round))
	}
	got, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the file holds %d bytes, want the %d written, in order", len(got), len(want))
	}
}

// A disk that takes nothing for a minute holds no tick up, and the file has every line in order once it goes on. Catches: a queue a stall of
// seconds fills, whose match then waits for the disk in its tick (4.2 s on the live host, 2026-12-27).
func TestADiskWriterHoldsNoTickThroughAMinutesStall(t *testing.T) {
	disk, file, err := os.Pipe() // a write waits once the pipe is full, as one to a stuck disk
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	d := newDiskWriter(file)
	want := []byte{}
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		for i := range 60 * 125 / 2 { // the ticks of a minute
			line := []byte(strconv.Itoa(i) + strings.Repeat(" ", 100) + "\n")
			want = append(want, line...)
			_, _ = d.Write(line)
		}
	}()
	select {
	case <-wrote:
	case <-time.After(10 * time.Second):
		t.Fatal("the ticks wait for the disk")
	}
	go func() { d.pending.Wait(); file.Close() }()
	got, err := io.ReadAll(disk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the file holds %d bytes, want the %d written, in order", len(got), len(want))
	}
}

// The file's writer (diskWriter) writes off the tick: after sync the file holds every line of the ticks that ended (flush) and not
// the lines since, after close every line, in order, as the tick's own writes left them. Many ticks of many lines each, some past
// the buffer, so the writer lags the ticks.
func TestTheInputFileHoldsWhatTheTicksWrote(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on")
	dir := t.TempDir()
	m := &Match{deps: &Deps{InputsDir: dir, Log: logx.New(io.Discard)}}
	m.id[0], m.id[1] = 5, 6
	p := &Player{m: m, name: "probe"}
	path := filepath.Join(dir, "00000000000000050000000000000006-inputs.jsonl")
	rng := rand.New(rand.NewSource(5))
	var want []byte
	for tick := 1; tick <= 400; tick++ {
		m.tick = tick
		for range rng.Intn(1200) { // up to 1200 lines of about 60 bytes: past the 64 KB buffer
			c := commands.Command{Frame: uint32(len(want)), Buttons: rng.Intn(1 << 12), Yaw: rng.Intn(65536)}
			m.recordCommand(p, c)
			want = append(append(want, commandLine(nil, p.recordedName(), c)...), '\n')
		}
		m.inputs.flush()
	}
	head, _ := json.Marshal(m.matchLine())
	if want = append(append(head, '\n'), want...); len(want) < 8<<20 {
		t.Fatalf("only %d bytes written", len(want))
	}
	m.recordCommand(p, commands.Command{Frame: 1, Buttons: 1}) // after the last tick: in the buffer
	m.inputs.sync()
	if got, _ := os.ReadFile(path); string(got) != string(want) {
		t.Fatalf("after sync the file holds %d bytes, want the %d the ticks wrote", len(got), len(want))
	}
	m.inputs.close()
	want = append(append(want, commandLine(nil, p.recordedName(), commands.Command{Frame: 1, Buttons: 1})...), '\n')
	if got, _ := os.ReadFile(path); string(got) != string(want) {
		t.Fatalf("after close the file holds %d bytes, want %d", len(got), len(want))
	}
}

// Catches: lines that share a block and overwrite each other, or a line longer than a block that is cut.
func TestTheHistoryKeepsEveryLinesText(t *testing.T) {
	t.Parallel()
	h := inputHistory{keep: 1 << 20}
	text := func(i int) []byte {
		n := i % 90
		if i == 1500 {
			n = historyText + 1
		}
		return append(bytes.Repeat([]byte{'x'}, n), strconv.Itoa(i)...)
	}
	for i := range 3000 {
		line := text(i)
		h.add(i, map[string]any{"t": "dg"}, line)
		clear(line)
	}
	_ = append(h.kept()[7].json, "over"...)
	for i, l := range h.kept() {
		if !bytes.Equal(l.json, text(i)) {
			t.Fatalf("line %d reads %.40q", i, l.json)
		}
	}
}

// TestTheInputHistoryKeepsTheReelsTicks (history.go): the recorder's lines go into a ring of reelKeep ticks beside the reel
// views, the hero pick stays held past it, and a reel's dump is the match line, the held lines from before its window and
// the ring's lines of its own ticks, in the recording's format (one JSON object a line), even with the file stream off.
func TestTheInputHistoryKeepsTheReelsTicks(t *testing.T) {
	t.Setenv("OW174_INPUT_RECORD", "on")
	dir := t.TempDir()
	m := &Match{deps: &Deps{InputsDir: dir, Log: logx.New(io.Discard)}}
	m.id[0], m.id[1] = 3, 4
	p := &Player{m: m, name: "probe"}
	m.record(map[string]any{"t": "hero", "p": "probe", "hero": "Soldier: 76", "guid": "0x1"})
	for tick := 1; tick <= 2*reelKeep; tick++ {
		m.tick = tick
		m.recordCommand(p, commands.Command{Frame: uint32(tick), Buttons: tick % 2})
	}
	if first := m.history.kept()[0].tick; first != reelKeep+1 {
		t.Fatalf("the ring starts at tick %d, want %d (keep %d)", first, reelKeep+1, reelKeep)
	}
	m.inputs.close() // the stream is closed: the dump still comes from the ring
	from, to := 2*reelKeep-100, 2*reelKeep-50
	m.dumpHistory("potg", from-10, to) // an earlier dump of the name: the later one is the file left
	m.dumpHistory("potg", from, to)
	<-m.historyWritten
	f, err := os.Open(filepath.Join(dir, "00000000000000030000000000000004-potg-inputs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []map[string]any
	for s := bufio.NewScanner(f); s.Scan(); {
		var v map[string]any
		if err := json.Unmarshal(s.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, v)
	}
	if len(lines) != 2+51 || lines[0]["t"] != "match" || lines[1]["t"] != "hero" || lines[2]["f"] != float64(from) ||
		lines[len(lines)-1]["f"] != float64(to) {
		t.Fatalf("%d lines: %v .. %v", len(lines), lines[:3], lines[len(lines)-1])
	}
}

// The input history's ring keeps, after every line, the lines of the last keep ticks in order (inputHistory.add's head).
func TestTheInputHistoryRingKeepsItsLastTicks(t *testing.T) {
	h := inputHistory{keep: 10}
	var all []historyLine
	rng := rand.New(rand.NewSource(3))
	for tick := 1; tick <= 500; tick += rng.Intn(3) {
		for range rng.Intn(4) {
			line := historyLine{tick: tick, json: []byte(strconv.Itoa(len(all)))}
			h.add(tick, nil, line.json)
			all = append(all, line)
			var want []historyLine
			for _, l := range all {
				if l.tick > tick-h.keep {
					want = append(want, l)
				}
			}
			got := h.kept()
			if !slices.EqualFunc(got, want, func(a, b historyLine) bool { return a.tick == b.tick && string(a.json) == string(b.json) }) {
				t.Fatalf("tick %d: the ring holds %d lines from tick %d, want %d from tick %d", tick, len(got), got[0].tick, len(want), want[0].tick)
			}
		}
	}
}

// TestRecordedLinesAreMarshalsBytes: the "dg" and "c" lines the recorder writes by hand (datagramLine, commandLine) are the bytes
// json.Marshal makes of their fields, for names the encoder escapes and for zero, negative and large values.
func TestRecordedLinesAreMarshalsBytes(t *testing.T) {
	names := []string{"probe", "ǆǈȀǄȀǉǇǅ", `a"b\c`, "<&>", "tab\there", "line sep", "bad\xffutf8", ""}
	values := []int{0, 1, -1, 127, -128, 32767, -32768, 65535, 1 << 31, -(1 << 40)}
	rng := rand.New(rand.NewSource(1))
	pick := func() int { return values[rng.Intn(len(values))] }
	for i := range 2000 {
		p := &Player{name: names[i%len(names)]}
		c := commands.Command{Frame: uint32(pick()), Buttons: pick(), Forward: pick(), Right: pick(), Yaw: pick(), Pitch: pick(),
			Action: pick()}
		fields := map[string]any{"t": "c", "p": p.name, "f": c.Frame}
		for k, v := range map[string]int{"b": c.Buttons, "fw": c.Forward, "r": c.Right, "y": c.Yaw, "pi": c.Pitch, "a": c.Action} {
			if v != 0 {
				fields[k] = v
			}
		}
		want, _ := json.Marshal(fields)
		if got := commandLine(nil, p.recordedName(), c); string(got) != string(want) {
			t.Fatalf("c line %s, json.Marshal %s", got, want)
		}
		cs := make([][13]int, 1+i%3)
		for k := range cs {
			for j := range cs[k] {
				cs[k][j] = pick()
			}
		}
		tick, grid, held := pick(), 0, 0
		fields = map[string]any{"t": "dg", "p": p.name, "k": tick, "cs": cs}
		if i%2 == 1 { // a stall's grid tick (recordDatagram)
			grid = tick + 1 + i
			fields["g"] = grid
		}
		if i%3 == 1 { // the newest frame the client acknowledged
			held = 1 + i
			fields["h"] = held
		}
		want, _ = json.Marshal(fields)
		if got := datagramLine(nil, p.recordedName(), tick, grid, held, cs); string(got) != string(want) {
			t.Fatalf("dg line %s, json.Marshal %s", got, want)
		}
	}
}
