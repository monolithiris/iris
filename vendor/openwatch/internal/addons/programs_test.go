// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package addons

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/netowner"
)

func TestNamesThatAreNoAddonsAreRefused(t *testing.T) {
	b := newBench(t)
	l := b.new()
	for _, name := range []string{"Panel", strings.Repeat("a", 33), "a.b", "a/b", `a\b`, "", "..", "-a"} {
		for act, f := range map[string]func(string) (string, error){"Enable": l.Enable, "Disable": l.Disable, "On": l.On, "Off": l.Off} {
			if _, err := f(name); err == nil || !strings.Contains(err.Error(), "not an add-on's name") {
				t.Errorf("%s(%q): %v", act, name, err)
			}
		}
	}
	if err := checkName(strings.Repeat("a", 32)); err != nil {
		t.Error(err)
	}
}

func TestManifestsThatAreRefused(t *testing.T) {
	b := newBench(t)
	dir := filepath.Join(b.cfg.Dir, "one")
	b.must(os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	b.must(os.WriteFile(filepath.Join(dir, toolName), nil, 0o755))
	b.must(os.WriteFile(filepath.Join(b.cfg.Dir, "outside.exe"), nil, 0o755))
	outside := b.TempDir()
	b.must(os.WriteFile(filepath.Join(outside, toolName), nil, 0o755))
	linkFolder(t, outside, filepath.Join(dir, "linked"))
	for why, text := range map[string]string{
		"another name":        `{"name":"two","command":"tool.exe"}`,
		"unknown field":       `{"name":"one","command":"tool.exe","x":1}`,
		"unknown hook field":  `{"name":"one","command":"tool.exe","data":{"command":"tool.exe","x":1}}`,
		"text after it":       `{"name":"one","command":"tool.exe"} {}`,
		"too long":            `{"name":"one","command":"tool.exe","description":"` + strings.Repeat("x", maxConfigBytes) + `"}`,
		"no command":          `{"name":"one"}`,
		"absolute command":    `{"name":"one","command":` + strconv.Quote(filepath.Join(dir, toolName)) + `}`,
		"command leaves":      `{"name":"one","command":"../outside.exe"}`,
		"command by link":     `{"name":"one","command":"linked/tool.exe"}`,
		"command is a folder": `{"name":"one","command":"sub"}`,
		"command missing":     `{"name":"one","command":"none.exe"}`,
		"timeout 0s":          `{"name":"one","command":"tool.exe","data":{"command":"tool.exe","timeout":"0s"}}`,
		"timeout x":           `{"name":"one","command":"tool.exe","data":{"command":"tool.exe","timeout":"x"}}`,
		"legacy install":      `{"name":"one","command":"tool.exe","touches_install":{"modifies":[".build.info"]}}`,
		"legacy package":      `{"name":"one","command":"tool.exe","package":"p"}`,
		"legacy presets":      `{"name":"one","command":"tool.exe","event_presets":"p"}`,
	} {
		b.must(os.WriteFile(filepath.Join(dir, ManifestFile), []byte(text), 0o644))
		if _, err := b.new().Enable("one"); err == nil {
			t.Errorf("%s: accepted", why)
		}
		if rows := b.new().List(); len(rows) != 1 || rows[0].Note == "" {
			t.Errorf("%s: listed as %+v, want a note", why, rows)
		}
	}
}

func TestIconsAreListedOrDropped(t *testing.T) {
	b := newBench(t)
	b.install("one", ordinary("stubborn"))
	dir := filepath.Join(b.cfg.Dir, "one")
	png := func(width, height uint32, more int) []byte {
		raw := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
		raw = append(raw, "IHDR"...)
		raw = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(raw, width), height)
		return append(raw, make([]byte, more)...)
	}
	for _, c := range []struct {
		icon string
		raw  []byte
		good bool
	}{
		{"art/a.PNG", png(512, 512, 9), true},
		{"a.gif", png(64, 64, 9), false},
		{"b.png", png(64, 65, 9), false},
		{"c.png", png(513, 513, 9), false},
		{"d.png", png(64, 64, maxIconBytes), false},
		{"e.png", []byte("GIF89a, or so it says here"), false},
		{"../f.png", png(64, 64, 9), false},
		{"g.png", nil, false},
	} {
		if c.raw != nil {
			b.must(put(dir, c.icon, string(c.raw)))
		}
		m := ordinary("stubborn")
		m.Icon = filepath.FromSlash(c.icon)
		b.install("one", m)
		row := b.new().List()[0]
		if c.good && (row.Icon != c.icon || row.IconNote != "") || !c.good && (row.Icon != "" || row.IconNote == "") {
			t.Errorf("%s: icon %q, note %q", c.icon, row.Icon, row.IconNote)
		}
		if row.Note != "" || row.Command == "" {
			t.Errorf("%s: the icon made the add-on unusable: %+v", c.icon, row)
		}
	}
}

func TestTheListOfEnabledAddons(t *testing.T) {
	b := newBench(t)
	if rows := b.new().List(); rows == nil || len(rows) != 0 {
		t.Fatalf("with nothing installed the list is %#v", rows)
	}
	b.install("two", ordinary("stubborn"))
	b.must(os.WriteFile(b.cfg.File, []byte(" \n"), 0o644))
	b.must(b.new().CheckEnabled())

	b.must(os.WriteFile(b.cfg.File, []byte(`{"enabled":[{"name":"gone","args":["-x","1"]},{"name":"last"},{"name":"gone"}]}`), 0o644))
	if _, err := b.new().Enable("two"); err != nil {
		t.Fatal(err)
	}
	if got := b.enabled(); !slices.Equal(got, []string{"gone", "last", "two"}) {
		t.Fatalf("enabled %q", got)
	}
	if text, err := b.new().Enable("two"); err != nil || !strings.Contains(text, "already") {
		t.Fatalf("enabling twice: %q %v", text, err)
	}
	rows := b.new().List()
	if len(rows) != 3 || rows[0].Name != "gone" || !strings.Contains(rows[0].Note, "not installed") || !rows[2].Enabled || rows[2].Note != "" {
		t.Fatalf("listed %+v", rows)
	}
	if _, err := b.new().Disable("last"); err != nil { // its folder is gone
		t.Fatal(err)
	}
	list, err := b.new().readEnabled()
	b.must(err)
	if len(list) != 2 || !slices.Equal(list[0].Args, []string{"-x", "1"}) {
		t.Fatalf("the other entries became %+v", list)
	}
	for _, name := range []string{"gone", "two"} {
		if _, err := b.new().Disable(name); err != nil {
			t.Fatal(err)
		}
	}
	if raw, _ := os.ReadFile(b.cfg.File); string(raw) != "{\n  \"enabled\": []\n}\n" {
		t.Fatalf("the empty list is %q", raw)
	}
	if _, err := b.new().Disable("two"); err == nil {
		t.Fatal("an add-on that is not enabled was disabled")
	}

	for _, bad := range []string{`{"enabled":`, `{"on":[]}`, `{"enabled":[]} x`, strings.Repeat(" ", maxConfigBytes+1)} {
		b.must(os.WriteFile(b.cfg.File, []byte(bad), 0o644))
		if b.new().CheckEnabled() == nil {
			t.Errorf("%.20q is read", bad)
		}
		_, on := b.new().Enable("two")
		_, off := b.new().Disable("two")
		if raw, _ := os.ReadFile(b.cfg.File); on == nil || off == nil || string(raw) != bad {
			t.Errorf("%.20q: on %v, off %v, and the file is %.40q", bad, on, off, raw)
		}
		if rows := b.new().List(); len(rows) != 1 || !strings.Contains(rows[0].Note, "enabled add-ons") {
			t.Errorf("%.20q: listed %+v", bad, rows)
		}
	}
}

func (b *bench) tell(l *Launcher, name, file string) told {
	b.Helper()
	eventually(b.T, name+" to say what it was given", func() bool { _, err := os.Stat(file); return err == nil })
	raw, err := os.ReadFile(file)
	b.must(err)
	var out told
	b.must(json.Unmarshal(raw, &out))
	return out
}

func TestWhatAProgramIsGiven(t *testing.T) {
	b := newBench(t)
	t.Setenv("OPENWATCH_TEST_TOKEN", "secret")
	out := b.TempDir()
	first := ordinary("tell", filepath.Join(out, "first"), "{game}|{data}", "{gamedata}", "{Game} {}")
	b.install("first", first)
	no := false
	quiet := ordinary("tell", filepath.Join(out, "quiet"))
	quiet.Admin = &no
	b.install("quiet", quiet)
	b.install("wrong", ordinary("tell", filepath.Join(out, "wrong"), "{tanklib}"))
	b.install("own", ordinary("stubborn"))
	b.must(os.WriteFile(b.cfg.File, []byte(`{"enabled":[{"name":"wrong"},{"name":"first"},{"name":"quiet"},{"name":"own","args":["`+standIn+`","tell",`+
		strconv.Quote(filepath.Join(out, "own"))+`]}]}`), 0o644))
	l := b.new()
	l.Start()
	defer l.Stop()
	admin := []string{"--admin", b.cfg.AdminFile}
	got := b.tell(l, "first", filepath.Join(out, "first"))
	want := append(slices.Clone(admin), standIn, "tell", filepath.Join(out, "first"), b.root+"|"+b.cfg.Values["data"], b.root, "{Game} {}")
	if !slices.Equal(got.Args, want) {
		t.Errorf("arguments %q, want %q", got.Args, want)
	}
	if !sameInstall(got.Dir, filepath.Join(b.cfg.Dir, "first")) {
		t.Errorf("it runs in %s", got.Dir)
	}
	path := false
	for _, v := range got.Env {
		name, _, _ := strings.Cut(v, "=")
		path = path || strings.EqualFold(name, "PATH")
		if strings.HasPrefix(name, "OPENWATCH") {
			t.Errorf("the program has %s", v)
		}
	}
	if !path {
		t.Error("the program has no PATH")
	}
	if got := b.tell(l, "quiet", filepath.Join(out, "quiet")); got.Args[0] != standIn {
		t.Errorf("with admin false: %q", got.Args)
	}
	if got := b.tell(l, "own", filepath.Join(out, "own")); !slices.Equal(got.Args[:4], append(slices.Clone(admin), standIn, "tell")) {
		t.Errorf("own arguments: %q", got.Args)
	}
	if !b.log.has("! ", "wrong is not started", "{tanklib}", "{data}, {game}, {gamedata}") {
		t.Errorf("the unknown word is not reported: %q", b.log.all())
	}
	for _, row := range l.List() {
		if row.Running != (row.Name != "wrong") || row.Running != (row.PID != 0) {
			t.Errorf("listed %+v", row)
		}
		if row.Running && !b.log.has("[addons] "+row.Name+" started (process "+strconv.Itoa(row.PID)+")") {
			t.Errorf("the start of %s is not logged", row.Name)
		}
	}
	start := time.Now()
	l.Stop()
	l.Stop()
	if took := time.Since(start); took > 900*time.Millisecond && runtime.GOOS == "windows" {
		t.Errorf("programs that end when their input closes took %v", took)
	}
	if _, err := l.On("first"); err == nil {
		t.Error("started after Stop")
	}
}

func TestSwitchingInARunningServer(t *testing.T) {
	b := newBench(t)
	out := b.TempDir()
	ready := filepath.Join(out, "ready")
	b.install("one", ordinary("stubborn", ready))
	b.install("ends", ordinary("fail"))
	l := b.new()
	defer l.Stop()
	if _, err := l.Off("one"); err == nil {
		t.Error("switched off what was never on")
	}
	if _, err := l.On("one"); err != nil || !slices.Equal(b.enabled(), []string{"one"}) {
		t.Fatalf("on: %v, enabled %q", err, b.enabled())
	}
	pid := l.List()[1].PID
	if text, err := l.On("one"); err != nil || !strings.Contains(text, "already") || l.List()[1].PID != pid {
		t.Fatalf("on twice: %q %v", text, err)
	}
	eventually(t, "the program to ignore the end", func() bool { _, err := os.Stat(ready); return err == nil })
	start := time.Now()
	if _, err := l.Off("one"); err != nil || len(b.enabled()) != 0 || l.List()[1].Running {
		t.Fatalf("off: %v, enabled %q", err, b.enabled())
	}
	if took := time.Since(start); took < stopGrace || took > stopGrace+3*time.Second {
		t.Errorf("a program that ignores the end was killed after %v", took)
	}

	noted := make(chan string, 1)
	b.log.mu.Lock()
	b.log.seen = func(line string) {
		if strings.HasPrefix(line, "! [addons] ends ended by itself") {
			noted <- l.List()[0].Note
		}
	}
	b.log.mu.Unlock()
	if _, err := l.On("ends"); err != nil {
		t.Fatal(err)
	}
	select {
	case note := <-noted:
		if !strings.Contains(note, "exit status 3") {
			t.Errorf("the note is %q", note)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the end is not logged")
	}
	time.Sleep(200 * time.Millisecond)
	if l.List()[0].Running {
		t.Error("it was started again")
	}

	b.install("two", ordinary("tell", filepath.Join(out, "two")))
	b.must(os.Remove(b.cfg.File))
	b.must(os.MkdirAll(filepath.Join(b.cfg.File, "x"), 0o755))
	if _, err := l.On("two"); err == nil {
		t.Fatal("on, though nothing can be read")
	}
	b.must(os.RemoveAll(b.cfg.File))
	b.must(os.RemoveAll(filepath.Join(out, "two")))
	b.cfg.File = filepath.Join(b.cfg.Dir, "..", "no-such-folder", "addons.json")
	l2 := b.new()
	defer l2.Stop()
	_, err := l2.On("two")
	wantError(t, err, "stopped again")
	for _, row := range l2.List() {
		if row.Running {
			t.Errorf("%s runs still", row.Name)
		}
	}
}

func TestWhatAProgramPrints(t *testing.T) {
	b := newBench(t)
	b.install("one", ordinary("print"))
	l := b.new()
	defer l.Stop()
	if _, err := l.On("one"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end", func() bool { return b.log.has("ended by itself") })
	var got []string
	for _, line := range b.log.all() {
		if text, ok := strings.CutPrefix(line, "[addon one] "); ok {
			got = append(got, text)
		}
	}
	slices.Sort(got)
	want := []string{"first", "from stderr", "last", "[31mred\tend1m", strings.Repeat("x", maxLogLine) + " ..."}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("logged %.60q, want %.60q", got, want)
	}
}

func ended(pid int) bool {
	_, err := netowner.Lookup(uint32(pid))
	return err != nil
}

func pids(t *testing.T, file string) (own, child int) {
	t.Helper()
	eventually(t, "the process ids", func() bool { raw, err := os.ReadFile(file); return err == nil && strings.HasSuffix(string(raw), "\n") })
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Fields(string(raw))
	own, _ = strconv.Atoi(parts[0])
	child, _ = strconv.Atoi(parts[1])
	return own, child
}

func TestNothingOutlivesAKilledServerOrAHook(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("job objects are Windows'")
	}
	b := newBench(t)
	file := filepath.Join(b.TempDir(), "pids")
	b.install("one", ordinary("family", file))
	b.must(b.new().setEnabled("one", true))
	self, err := os.Executable()
	b.must(err)
	server := exec.Command(self, standIn, "server", b.cfg.Dir, b.cfg.File)
	b.must(server.Start())
	own, child := pids(t, file)
	if ended(own) || ended(child) {
		t.Fatal("the add-on does not run")
	}
	b.must(server.Process.Kill())
	_ = server.Wait()
	eventually(t, "the add-on and its child to end with the server", func() bool { return ended(own) && ended(child) })

	b.must(os.Remove(file))
	h := hook("family", file)
	h.Timeout = "3s"
	_, err = b.new().runHook("one", "data", h, filepath.Join(b.cfg.Dir, "one"), nil)
	wantError(t, err, "did not end within 3s")
	own, child = pids(t, file)
	eventually(t, "the hook and its child to end", func() bool { return ended(own) && ended(child) })
}
